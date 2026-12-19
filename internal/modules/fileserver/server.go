package fileserver

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/store"
	"pk95core/internal/ui"
)

// server is the assistant that takes the file server into the domain of PK95 AD, and afterwards its state,
// its storage and its settings.
type server struct {
	modules.Page
	Form      setupForm       `live:"setupForm"`
	Opened    bool            `live:"opened,locked"` // the form has its suggestions
	Checked   *ipCheck        `live:"ipCheck,locked"`
	Watching  bool            `live:"watching,locked"`      // a join runs; its end becomes a message
	WithBlob  bool            `live:"joinedWithOdj,locked"` // the last join, not the one with the password
	JoinError string          `live:"joinError,locked"`     // why the file server was not asked to join
	CanReset  bool            `live:"offerReset,locked"`    // PK95 AD has the computer account already
	BlobBad   bool            `live:"odjFailed,locked"`     // offers the password of an admin instead
	JoinUser  string          `live:"joinUser"`
	Tries     int             `live:"tries,locked"` // each gets an empty password field
	Settings  *serverSettings `live:"settings"`
	Notice    string          `live:"settingsNotice,locked"` // what the app has to say about the saved settings

	failed          *modules.Failure
	setup           *setupState
	ad              domainState
	dashboard       *dashboard
	dashboardFailed *modules.Failure
	status          *status
	settingsFailed  *modules.Failure
}

// where the address of the server comes from
const (
	managed  = "managed"
	existing = "existing"
)

type setupForm struct {
	Hostname   string `json:"hostname"`
	IP         string `json:"ip"`
	IPMode     string `json:"ip_mode"`
	SystemDisk bool   `json:"allow_system_disk"`
}

func (f *setupForm) mode() string {
	if f.IPMode == existing {
		return existing
	}
	return managed
}

type ipCheck struct {
	IP      string `json:"ip"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

func (c *ipCheck) text() string {
	switch {
	case c.Message != "":
		return c.Message
	case c.OK:
		return "Die Adresse " + c.IP + " ist frei."
	}
	return "Die Adresse " + c.IP + " ist nicht frei."
}

// setupState is /api/setup.
type setupState struct {
	State    string   `json:"state"` // unconfigured, joining, failed or ready
	Error    string   `json:"error"`
	Log      []string `json:"log"`
	Defaults struct {
		Hostname  string   `json:"hostname"`
		IP        string   `json:"ip"`
		Source    string   `json:"ip_source"` // env, probe or nothing
		Interface string   `json:"interface"`
		Subnet    string   `json:"subnet"`
		HostIPs   []string `json:"host_ips"`
	} `json:"defaults"`
	Storage struct {
		Path       string   `json:"path"`
		FileSystem string   `json:"fs_type"`
		Total      *int64   `json:"total_bytes"`
		Free       *int64   `json:"free_bytes"`
		SystemDisk bool     `json:"on_system_disk"`
		Attributes bool     `json:"xattr"`
		Hardlinks  bool     `json:"hardlinks"`
		Problems   []string `json:"problems"`
		Warnings   []string `json:"warnings"`
	} `json:"storage"`
	Server *identity `json:"server"`
}

// identity is who the server is in the domain.
type identity struct {
	Hostname  string     `json:"hostname"`
	FQDN      string     `json:"fqdn"`
	IP        string     `json:"ip"`
	Realm     string     `json:"realm"`
	Workgroup string     `json:"workgroup"`
	DC        controller `json:"dc"`
}

// status is /api/status.
type status struct {
	Smbd     service `json:"smbd"`
	Winbindd service `json:"winbindd"`
	Trust    struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	} `json:"trust"`
	IP struct {
		Address   string `json:"address"`
		Mode      string `json:"mode"`
		Interface string `json:"interface"`
		Present   *bool  `json:"present"`
		Conflict  bool   `json:"conflict"`
	} `json:"ip"`
	IDMap struct {
		Warning string `json:"warning"`
	} `json:"idmap"`
	Server *identity `json:"server"`
}

type service struct {
	State    string `json:"state"`
	LastExit string `json:"last_exit"`
}

var serviceStates = []ui.Option{{Value: "running", Label: "läuft"}, {Value: "starting", Label: "startet"}, {Value: "restarting", Label: "startet neu"},
	{Value: "backup", Label: "angehalten (Sicherung)"}, {Value: "stopped", Label: "gestoppt"}, {Value: "", Label: "–"}}

// address is how the server got its address, and what is wrong with it.
func (s *status) address() string {
	text := ui.When(s.IP.Mode == existing, "im LXC eingerichtet", "von PK95 File") + ui.When(s.IP.Interface != "", " auf "+s.IP.Interface, "")
	switch {
	case s.IP.Conflict:
		return text + ", im Netz doppelt vergeben"
	case s.IP.Present != nil && !*s.IP.Present:
		return text + ", fehlt"
	}
	return text
}

func (s *status) addressOK() bool { return s.IP.Present != nil && *s.IP.Present && !s.IP.Conflict }

// dashboard is /api/dashboard.
type dashboard struct {
	Shares    int `json:"shares"`
	Sessions  int `json:"sessions"`
	OpenFiles int `json:"open_files"`
	Storage   struct {
		Total       int64    `json:"total_bytes"`
		Free        int64    `json:"free_bytes"`
		FreePercent *float64 `json:"free_percent"`
		Shares      int64    `json:"share_bytes"`
		Snapshots   int64    `json:"snapshot_bytes"`
		Recycle     int64    `json:"recycle_bytes"`
		Scanned     int64    `json:"scanned_at"`
	} `json:"storage"`
	Snapshots struct {
		Count   int   `json:"count"`
		LastRun int64 `json:"last_run_at"`
		LastOK  *bool `json:"last_ok"`
		NextRun int64 `json:"next_run_at"`
	} `json:"snapshots"`
	Warnings []modules.Warning `json:"warnings"`
}

// part is a piece of the storage bar.
type part struct {
	Key, Label string
	Bytes      int64
	Percent    float64
}

// bar is what takes up the storage, and how bad it is ("ok", "warn", "bad").
func (d *dashboard) bar(limits *serverSettings) (parts []part, tone string, freePercent int) {
	s := d.Storage
	add := func(key, label string, bytes int64) {
		parts = append(parts, part{key, label, bytes, float64(bytes) / float64(max(1, s.Total)) * 100})
	}
	used := []int64{max(0, s.Shares), max(0, s.Snapshots), max(0, s.Recycle)}
	add("shares", "Freigaben", used[0])
	add("snapshots", "Vorgängerversionen", used[1])
	add("recycle", "Papierkorb", used[2])
	add("other", "Sonstiges", max(0, s.Total-s.Free-used[0]-used[1]-used[2])) // what the last count does not know
	add("free", "Frei", s.Free)

	freePercent = int(math.Round(parts[4].Percent))
	if s.FreePercent != nil {
		freePercent = int(*s.FreePercent)
	}
	critical, warn := int64(10), int64(20)
	if limits != nil {
		critical, warn = whole(limits.DiskCritical), whole(limits.DiskWarn)
	}
	i := slices.IndexFunc(d.Warnings, func(w modules.Warning) bool { return w.Code == "disk" })
	switch {
	case i >= 0 && d.Warnings[i].Level == "critical", i < 0 && int64(freePercent) < critical:
		return parts, "bad", freePercent
	case i >= 0, int64(freePercent) < warn:
		return parts, "warn", freePercent
	}
	return parts, "ok", freePercent
}

func whole(n modules.Num) int64 {
	if v := n.Int(); v != nil {
		return *v
	}
	return 0
}

func describe(parts []part) string {
	words := make([]string, len(parts))
	for i, p := range parts {
		words[i] = p.Label + " " + format.Size(p.Bytes)
	}
	return "Belegung: " + strings.Join(words, ", ")
}

// domainState is what the assistant needs from PK95 AD.
type domainState struct {
	state string // missing, stopped, error, unconfigured or ready
	realm string
	dc    string // the address of the controller
	text  string
}

func (p *server) domainState(ctx context.Context) domainState {
	a, err := p.Apps.App(ctx, "ad")
	if errors.Is(err, store.ErrNotFound) {
		return domainState{state: "missing"}
	}
	if err != nil {
		return domainState{state: "error", text: err.Error()}
	}
	if a.Status != apps.Running {
		return domainState{state: "stopped"}
	}
	ad, err := p.Apps.Client(a)
	if err != nil {
		return domainState{state: "error", text: err.Error()}
	}
	res, err := ad.Get(ctx, "/api/setup", nil)
	if err != nil {
		return domainState{state: "error", text: err.Error()}
	}
	var setup struct {
		State string `json:"state"`
	}
	if !res.OK() {
		return domainState{state: "error", text: strings.Replace(modules.Refused(res), "Die App", "PK95 AD", 1)}
	}
	if err := res.JSON(&setup); err != nil {
		return domainState{state: "error", text: err.Error()}
	}
	if setup.State != "ready" {
		return domainState{state: "unconfigured"}
	}
	out := domainState{state: "ready"}
	if d, err := domainOf(ctx, ad); err == nil {
		out.realm, out.dc = d.Realm, d.DC.IP
	}
	return out
}

// hostIPs are the addresses of the LXC the file server can take over, that is not the one of PK95 AD.
func (s *setupState) hostIPs(dc string) []string {
	return slices.DeleteFunc(slices.Clone(s.Defaults.HostIPs), func(ip string) bool { return ip == dc })
}

// fqdn is the name the server is going to have.
func (p *server) fqdn() string {
	return cmp.Or(p.Form.Hostname, "files") + "." + cmp.Or(p.ad.realm, "<Domäne>")
}

func (p *server) readSetup(c *live.Ctx) (*setupState, *modules.Failure) {
	var s setupState
	if f := p.Load(c, "/api/setup", nil, &s); f != nil {
		return nil, f
	}
	return &s, nil
}

func (p *server) Render(c *live.Ctx) (templ.Component, error) {
	if p.setup, p.failed = p.readSetup(c); p.failed != nil {
		return serverView(p), nil
	}
	state := p.setup.State
	if p.Watching && (state == "ready" || state == "failed") {
		p.Watching = false
		if state == "ready" {
			c.Notice("success", "Der Dateiserver ist in der Domäne.")
		} else {
			p.BlobBad = p.BlobBad || p.WithBlob
			c.Notice("error", "Der Beitritt ist fehlgeschlagen.")
		}
	}
	if state != "ready" {
		if !p.Opened {
			p.Opened, p.Form.Hostname, p.Form.IP = true, cmp.Or(p.setup.Defaults.Hostname, "files"), p.setup.Defaults.IP
			p.Watching = p.Watching || state == "joining"
			p.BlobBad = p.BlobBad || state == "failed"
		}
		p.ad = p.domainState(c)
		return serverView(p), nil
	}
	var d dashboard
	if p.dashboardFailed = p.Load(c, "/api/dashboard", nil, &d); p.dashboardFailed == nil {
		p.dashboard = &d
	}
	var st status
	if p.Load(c, "/api/status", nil, &st) == nil {
		p.status = &st
	}
	if p.Settings == nil {
		var s serverSettings
		if p.settingsFailed = p.Load(c, "/api/settings", nil, &s); p.settingsFailed == nil {
			p.Settings = &s
		}
	}
	return serverView(p), nil
}

// identity is the server in the domain, nil before.
func (p *server) identity() *identity {
	if p.setup != nil && p.setup.Server != nil {
		return p.setup.Server
	}
	if p.status != nil {
		return p.status.Server
	}
	return nil
}

func (p *server) subtitle() string {
	switch me := p.identity(); {
	case p.setup != nil && p.setup.State == "ready" && me != nil:
		ip := me.IP
		if ip == "" && p.status != nil {
			ip = p.status.IP.Address
		}
		return me.FQDN + " · " + ip
	case p.setup != nil && p.setup.State == "joining":
		return "Tritt der Domäne bei …"
	}
	return "Noch nicht eingerichtet"
}

// ---- into the domain ---------------------------------------------------------------------------

func (p *server) Updated(c *live.Ctx, path string) error {
	switch path {
	case "setupForm.hostname":
		p.Form.Hostname = strings.ToLower(strings.TrimSpace(p.Form.Hostname))
	case "setupForm.ip":
		p.Form.IP, p.Checked = strings.TrimSpace(p.Form.IP), nil
	case "setupForm.ip_mode":
		p.Form.IPMode, p.Form.IP, p.Checked = p.Form.mode(), "", nil
		s, _ := p.readSetup(c)
		if s == nil {
			return nil
		}
		if p.Form.IPMode == managed {
			p.Form.IP = s.Defaults.IP
		} else if ips := s.hostIPs(p.domainState(c).dc); len(ips) > 0 {
			p.Form.IP = ips[0]
		}
	}
	return nil
}

// ask has the app look whether the address is free, or there when the LXC brings it; false = that did not work.
func (p *server) ask(c *live.Ctx, ip string) (bool, error) {
	query := url.Values{"ip": {ip}}
	if p.Form.mode() == existing {
		query.Set("mode", existing)
	}
	p.Checked = nil
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/setup/ip-check?" + query.Encode(), Field: modules.Under("setupForm.")})
	if res == nil {
		return false, err
	}
	var r ipCheck
	if err := res.JSON(&r); err != nil {
		return false, err
	}
	r.IP = ip
	p.Checked = &r
	return true, nil
}

func (p *server) checkIP(c *live.Ctx, _ live.Args) error {
	c.ClearErrors("setupForm.ip")
	ip := strings.TrimSpace(p.Form.IP)
	if ip == "" {
		c.Errors.Add("setupForm.ip", "Bitte eine IP-Adresse angeben.")
		return nil
	}
	_, err := p.ask(c, ip)
	return err
}

// startSetup is the first join; argument true resets a computer account that exists.
func (p *server) startSetup(c *live.Ctx, args live.Args) error { return p.join(c, args.Bool(0), nil) }

// rejoin gives the computer account a new password and joins with it again.
func (p *server) rejoin(c *live.Ctx, _ live.Args) error { return p.join(c, true, nil) }

// joinWithPassword is the other way when the blob does not work. The password of the admin comes as its
// argument and goes on to the file server once.
func (p *server) joinWithPassword(c *live.Ctx, args live.Args) error {
	password, _ := modules.Typed(args, 0)["join_password"].(string)
	p.Tries++
	user := strings.TrimSpace(p.JoinUser)
	if user == "" || password == "" {
		c.ClearErrors("joinPassword")
		c.Errors.Add("joinPassword", "Bitte Benutzer und Kennwort angeben.")
		return nil
	}
	return p.join(c, false, &credentials{user, password})
}

func (p *server) join(c *live.Ctx, reset bool, admin *credentials) error {
	c.ClearErrors()
	p.JoinError, p.CanReset = "", false
	s, failed := p.readSetup(c)
	if failed != nil {
		p.JoinError = failed.Text
		return nil
	}
	if s.State == "joining" {
		p.Watching = true
		return nil
	}
	running := p.Running(c, "ad")
	if running == nil {
		p.JoinError = "PK95 AD läuft nicht. Der Dateiserver tritt der Domäne über PK95 AD bei."
		return nil
	}
	r := joinRequest{Again: s.State == "ready", Reset: reset, Admin: admin}
	if r.Again {
		if s.Server != nil {
			r.Hostname = s.Server.Hostname
		}
		if r.Hostname == "" {
			p.JoinError = "PK95 File nennt keinen Servernamen."
			return nil
		}
	} else if ok, err := p.checked(c, s, &r); !ok {
		return err
	}
	file, err := p.Client(c)
	if err != nil {
		return err
	}
	ad, err := p.Apps.Client(running)
	if err != nil {
		return err
	}

	res, err := join(c, file, ad, r)
	if err != nil {
		p.JoinError = err.Error()
		var stop *stopped
		if errors.As(err, &stop) {
			p.CanReset = stop.why == accountSet
			p.BlobBad = p.BlobBad || admin == nil && stop.why == noBlob
			for field, text := range stop.fields {
				c.Errors.Add("setupForm."+field, text)
			}
		}
		return nil
	}
	if res.OK() {
		p.Watching, p.WithBlob, p.Checked = true, admin == nil, nil
		c.Notice("success", ui.When(r.Again, "Der Dateiserver tritt der Domäne neu bei.", "Der Dateiserver tritt der Domäne bei. Das dauert etwa eine halbe Minute."))
		return nil
	}
	for field, text := range fieldsOf(res) {
		c.Errors.Add("setupForm."+field, text)
		p.BlobBad = p.BlobBad || admin == nil && field == "odj"
	}
	p.JoinError = strings.Replace(modules.Refused(res), "Die App", app, 1)
	return nil
}

var (
	hostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,13}[a-z0-9])?$`)
	letter   = regexp.MustCompile(`[^0-9]`)
)

// checked takes the form into the request once everything in it is right, before PK95 AD gets an account
// and a record for it.
func (p *server) checked(c *live.Ctx, s *setupState, r *joinRequest) (bool, error) {
	r.Hostname, r.IP, r.IPMode, r.SystemDisk = strings.ToLower(strings.TrimSpace(p.Form.Hostname)), strings.TrimSpace(p.Form.IP), p.Form.mode(), p.Form.SystemDisk
	if !hostname.MatchString(r.Hostname) || !letter.MatchString(r.Hostname) {
		c.Errors.Add("setupForm.hostname", "1 bis 15 Zeichen a–z, 0–9 und Bindestrich, nicht nur Ziffern, ohne Bindestrich am Anfang oder Ende.")
	}
	if ip, err := netip.ParseAddr(r.IP); err != nil || !ip.Is4() {
		c.Errors.Add("setupForm.ip", "Bitte eine IPv4-Adresse angeben.")
	}
	if len(s.Storage.Problems) > 0 {
		p.JoinError = "Der Datenordner ist nicht bereit (siehe oben)."
	}
	if s.Storage.SystemDisk && !r.SystemDisk {
		c.Errors.Add("setupForm.allow_system_disk", "Bitte bestätigen oder in Proxmox einen eigenen Mountpoint einhängen.")
	}
	if len(c.Errors) > 0 || p.JoinError != "" {
		return false, nil
	}
	if ok, err := p.ask(c, r.IP); !ok {
		return false, err
	}
	if !p.Checked.OK {
		c.Errors.Add("setupForm.ip", cmp.Or(p.Checked.Message, "Die Adresse ist nicht frei."))
		return false, nil
	}
	return true, nil
}

// ---- settings ----------------------------------------------------------------------------------

type serverSettings struct {
	Scan         modules.Num `json:"scan_interval_minutes"`
	DiskWarn     modules.Num `json:"disk_warn_percent"`
	DiskCritical modules.Num `json:"disk_critical_percent"`
	SnapshotFree modules.Num `json:"snapshot_min_free_percent"`
	Encryption   string      `json:"smb_encryption"`
	Protocol     string      `json:"min_protocol"`
	MacOS        *bool       `json:"macos,omitempty"` // nil: PK95 File before 1.1 does not know it
}

var (
	numbers = []ui.T{
		{Model: "settings.scan_interval_minutes", ID: "fs-scan_interval_minutes", Label: "Belegung prüfen alle", Help: "Minuten, 15 bis 1440"},
		{Model: "settings.disk_warn_percent", ID: "fs-disk_warn_percent", Label: "Warnung ab freiem Platz unter", Help: "Prozent, 1 bis 50"},
		{Model: "settings.disk_critical_percent", ID: "fs-disk_critical_percent", Label: "Kritisch ab freiem Platz unter", Help: "Prozent, kleiner als die Warnung"},
		{Model: "settings.snapshot_min_free_percent", ID: "fs-snapshot_min_free_percent", Label: "Vorgängerversionen aussetzen unter", Help: "Prozent freiem Platz, 5 bis 50"},
	}
	encryptions = []ui.Option{{Value: "if_required", Label: "Wenn der Client es verlangt"}, {Value: "desired", Label: "Bevorzugt"},
		{Value: "required", Label: "Immer (ältere Clients können nicht verbinden)"}}
	protocols = []ui.Option{{Value: "SMB2_10", Label: "SMB 2.1 (Windows 7 und neuer)"}, {Value: "SMB3_00", Label: "SMB 3.0 (Windows 8 und neuer)"},
		{Value: "SMB3_11", Label: "SMB 3.1.1 (Windows 10 und neuer)"}}
	modes = []ui.Option{{Value: managed, Label: "PK95 File legt die Adresse selbst an (empfohlen)"}, {Value: existing, Label: "Adresse ist im LXC schon eingerichtet (z. B. net1)"}}
)

func (p *server) saveSettings(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Settings == nil {
		return nil
	}
	s := p.Settings
	body := map[string]any{"scan_interval_minutes": s.Scan.Typed(), "disk_warn_percent": s.DiskWarn.Typed(), "disk_critical_percent": s.DiskCritical.Typed(),
		"snapshot_min_free_percent": s.SnapshotFree.Typed(), "smb_encryption": cmp.Or(s.Encryption, "if_required"), "min_protocol": cmp.Or(s.Protocol, "SMB2_10")}
	if s.MacOS != nil {
		body["macos"] = *s.MacOS
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Body: body, Field: modules.Under("settings."),
		Done: "Einstellungen gespeichert. Samba lädt sie neu, die Sitzungen bleiben."})
	if res == nil {
		return err
	}
	var saved struct {
		serverSettings
		Notice string `json:"notice"`
	}
	if err := res.JSON(&saved); err != nil {
		return err
	}
	p.Settings, p.Notice = &saved.serverSettings, strings.TrimSpace(saved.Notice)
	return nil
}
