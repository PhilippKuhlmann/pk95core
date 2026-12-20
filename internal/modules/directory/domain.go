package directory

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/figures"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// domainPage sets the domain up, and afterwards shows it: its services, its clock, the forwarding in PK95
// DNS, the password policy and the check of the database.
type domainPage struct {
	modules.Page
	Form          setupForm     `live:"setupForm"`
	Opened        bool          `live:"opened,locked"`   // the form has its suggestions
	Watching      bool          `live:"watching,locked"` // a setup runs: the forwarding follows when it is done
	Forwarder     string        `live:"forwarder"`
	Policy        passwordRules `live:"policy"`
	PolicyLoaded  bool          `live:"policyLoaded,locked"`
	Servers       []string      `live:"servers"` // what the clock is compared with, as rows
	ServersLoaded bool          `live:"serversLoaded,locked"`

	failed   *modules.Failure
	setup    *setupState
	domain   *domain
	status   *domainStatus
	check    dbcheck
	forward  automation.Forward
	rules    string // where PK95 DNS shows the forwarding
	time     *timeState
	clock    *figures.ADClock
	timeless *modules.Failure // why there is no time
	ntpHost  string           // the address of PK95 Time
}

// states of the setup
const (
	ready        = "ready"
	provisioning = "provisioning"
	setupFailed  = "failed"
)

type setupState struct {
	State    string   `json:"state"`
	Error    string   `json:"error"`
	Log      []string `json:"log"`
	Defaults struct {
		Hostname  string   `json:"hostname"`
		HostIPs   []string `json:"host_ips"`
		Forwarder string   `json:"dns_forwarder"`
	} `json:"defaults"`
}

func (s *setupState) addresses() []ui.Option {
	var out []ui.Option
	for _, ip := range s.Defaults.HostIPs {
		out = append(out, ui.Option{Value: ip, Label: ip})
	}
	return out
}

// setupForm has no password: that one comes as the argument of startSetup.
type setupForm struct {
	Realm     string `json:"realm"`
	NetBIOS   string `json:"netbios_domain"`
	Hostname  string `json:"hostname"`
	HostIP    string `json:"host_ip"`
	Forwarder string `json:"dns_forwarder"`
}

type domain struct {
	Realm         string `json:"realm"`
	KerberosRealm string `json:"kerberos_realm"`
	NetBIOS       string `json:"netbios_domain"`
	DC            struct {
		FQDN string `json:"fqdn"`
		IP   string `json:"ip"`
	} `json:"dc"`
	DomainLevel string            `json:"domain_level"`
	ForestLevel string            `json:"forest_level"`
	Samba       string            `json:"samba_version"`
	FSMO        map[string]string `json:"fsmo"`
	Counts      struct {
		Users     int64 `json:"users"`
		Groups    int64 `json:"groups"`
		Computers int64 `json:"computers"`
		OUs       int64 `json:"ous"`
		GPOs      int64 `json:"gpos"`
	} `json:"counts"`
	Forwarder string    `json:"dns_forwarder"`
	DNSPort   int       `json:"dns_port"`
	NTP       *ntpState `json:"ntp"`
	IDMap     *idmap    `json:"idmap"` // nil before 1.0.1
}

// masters are the servers with the FSMO roles.
func (d *domain) masters() string {
	return strings.Join(slices.Compact(slices.Sorted(maps.Values(d.FSMO))), ", ")
}

// idmap are the Unix IDs of the domain: an unprivileged LXC only has 0 to 65535.
type idmap struct {
	OK        *bool   `json:"ok"`
	Message   string  `json:"message"`
	Range     []int64 `json:"xid_range"`
	Allocated int64   `json:"allocated"`
	Next      int64   `json:"next_xid"`
}

func (i *idmap) bad() bool { return i != nil && no(i.OK) }

func (i *idmap) figures() string {
	if len(i.Range) != 2 {
		return ""
	}
	return "Bereich " + format.Count(i.Range[0]) + " bis " + format.Count(i.Range[1]) + ", vergeben " + format.Count(i.Allocated) + ", nächste ID " + format.Count(i.Next) + "."
}

// no: the app says so. One that does not know the field has no problem with it.
func no(v *bool) bool { return v != nil && !*v }

type domainStatus struct {
	Samba struct {
		State    string          `json:"state"`
		LastExit string          `json:"last_exit"`
		Services map[string]bool `json:"services"`
	} `json:"samba"`
	NTP *ntpState `json:"ntp"`
}

var (
	sambaStates = []ui.Option{{Value: "running", Label: "läuft"}, {Value: "starting", Label: "startet"}, {Value: "restarting", Label: "startet neu"},
		{Value: "backup", Label: "angehalten (Sicherung)"}, {Value: "stopped", Label: "gestoppt"}, {Value: "", Label: "–"}}
	sambaServices = []ui.Option{{Value: "ldap", Label: "LDAP"}, {Value: "kerberos", Label: "Kerberos"}, {Value: "smb", Label: "SMB"}, {Value: "dns", Label: "DNS"}}
)

type dbcheck struct {
	Running    bool   `json:"running"`
	Fix        bool   `json:"fix"`
	FinishedAt int64  `json:"finished_at"`
	OK         *bool  `json:"ok"` // nil: it has not run yet
	Errors     int64  `json:"errors"`
	Output     string `json:"output"`
}

func (d *dbcheck) result() string {
	switch {
	case d.Running:
		return "Läuft …"
	case d.OK == nil:
		return "Noch nicht gelaufen. Täglich um 03:30 prüft PK95 AD selbst."
	}
	return ui.When(*d.OK, "Ohne Fehler", format.Count(d.Errors)+" Fehler") + ", " + modules.When(d.FinishedAt) + ui.When(d.Fix, " (mit Reparatur)", "")
}

type passwordRules struct {
	MinLength       modules.Num `json:"min_length"`
	History         modules.Num `json:"history_length"`
	MaxAge          modules.Num `json:"max_age_days"`
	MinAge          modules.Num `json:"min_age_days"`
	Threshold       modules.Num `json:"lockout_threshold"`
	LockoutDuration modules.Num `json:"lockout_duration_minutes"`
	LockoutWindow   modules.Num `json:"lockout_window_minutes"`
	Complexity      bool        `json:"complexity"`
}

// body has the numbers as they were typed: the app says which is none.
func (f *passwordRules) body() map[string]any {
	return map[string]any{"min_length": f.MinLength.Typed(), "history_length": f.History.Typed(), "max_age_days": f.MaxAge.Typed(), "min_age_days": f.MinAge.Typed(),
		"lockout_threshold": f.Threshold.Typed(), "lockout_duration_minutes": f.LockoutDuration.Typed(), "lockout_window_minutes": f.LockoutWindow.Typed(), "complexity": f.Complexity}
}

// policyFields are the numbers of the form, each with its explanation.
var policyFields = []ui.Option{
	{Value: "min_length", Label: "Mindestlänge", Hint: "Zeichen, 0 bis 255"},
	{Value: "history_length", Label: "Kennwortchronik", Hint: "gemerkte Kennwörter, 0 bis 24"},
	{Value: "max_age_days", Label: "Höchstalter", Hint: "Tage, 0 = läuft nie ab"},
	{Value: "min_age_days", Label: "Mindestalter", Hint: "Tage"},
	{Value: "lockout_threshold", Label: "Kontosperre nach", Hint: "Fehlversuchen, 0 = nie sperren"},
	{Value: "lockout_duration_minutes", Label: "Sperrdauer", Hint: "Minuten, 0 = bis ein Admin entsperrt"},
	{Value: "lockout_window_minutes", Label: "Zähler zurücksetzen nach", Hint: "Minuten"},
}

func (p *domainPage) state() string {
	if p.setup == nil {
		return ""
	}
	return p.setup.State
}

func (p *domainPage) subtitle() string {
	switch {
	case p.domain != nil:
		return p.domain.Realm + " · " + p.domain.DC.FQDN
	case p.state() == provisioning:
		return "Wird eingerichtet …"
	}
	return "Noch nicht eingerichtet"
}

// ntp is the time service for the members of the domain.
func (p *domainPage) ntp() ntpState {
	switch {
	case p.domain.NTP != nil:
		return *p.domain.NTP
	case p.status != nil && p.status.NTP != nil:
		return *p.status.NTP
	}
	return ntpState{}
}

func (p *domainPage) Render(c *live.Ctx) (templ.Component, error) {
	var setup setupState
	if p.failed = p.Load(c, "/api/setup", nil, &setup); p.failed != nil {
		return domainView(p), nil
	}
	p.setup = &setup
	if setup.State != ready {
		p.suggest()
		return domainView(p), nil
	}
	d := domain{DNSPort: 5300}
	if p.failed = p.Load(c, "/api/domain", nil, &d); p.failed != nil {
		return domainView(p), nil
	}
	p.domain = &d
	if p.Forwarder == "" {
		p.Forwarder = d.Forwarder
	}
	var s domainStatus
	if p.Load(c, "/api/status", nil, &s) == nil {
		p.status = &s
	}
	p.Load(c, "/api/domain/dbcheck", nil, &p.check) // "Noch nicht gelaufen" without an answer
	if !p.PolicyLoaded {
		p.PolicyLoaded = p.Load(c, "/api/domain/password-policy", nil, &p.Policy) == nil
	}
	p.readTime(c)
	if p.Running(c, "dns") != nil {
		p.rules = modules.Link("dns", "records") + "#weiterleitungen"
	}
	// right after the setup PK95 DNS gets the rule, later only the button adds it
	var err error
	p.forward, err = p.Automation.Forward(c, d.Realm, d.DNSPort, p.Watching)
	p.Watching = false
	return domainView(p), err
}

// suggest fills the form once, and notices a setup that runs.
func (p *domainPage) suggest() {
	if p.setup.State == provisioning {
		p.Watching = true
	}
	if p.Opened {
		return
	}
	p.Opened = true
	d := p.setup.Defaults
	p.Form.Hostname, p.Form.Forwarder = d.Hostname, d.Forwarder
	if p.Form.Hostname == "" {
		p.Form.Hostname = "dc1"
	}
	if p.Form.Forwarder == "" {
		p.Form.Forwarder = "127.0.0.1"
	}
	if len(d.HostIPs) > 0 {
		p.Form.HostIP = d.HostIPs[0]
	}
}

// Updated suggests the NetBIOS name from the first label of the realm, while there is none.
func (p *domainPage) Updated(_ *live.Ctx, path string) error {
	if path != "setupForm.realm" {
		return nil
	}
	p.Form.Realm = strings.ToLower(strings.TrimSpace(p.Form.Realm))
	if p.Form.NetBIOS == "" {
		label, _, _ := strings.Cut(p.Form.Realm, ".")
		runes := []rune(strings.ToUpper(label))
		p.Form.NetBIOS = string(runes[:min(len(runes), 15)])
	}
	return nil
}

// startSetup gets the typed password of the administrator as its argument.
func (p *domainPage) startSetup(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	password, _ := modules.Typed(args, 0)["admin_password"].(string)
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/setup", Field: modules.Under("setupForm."), Done: "Die Domäne wird eingerichtet. Das dauert etwa eine Minute.",
		Body: map[string]any{"realm": strings.ToLower(strings.TrimSpace(p.Form.Realm)), "netbios_domain": strings.ToUpper(strings.TrimSpace(p.Form.NetBIOS)),
			"hostname": strings.ToLower(strings.TrimSpace(p.Form.Hostname)), "host_ip": p.Form.HostIP, "dns_forwarder": p.Form.Forwarder, "admin_password": password}})
	if res != nil {
		p.Watching = true
	}
	return err
}

func (p *domainPage) saveForwarder(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/domain/settings", Field: modules.Under(""), Done: "Gespeichert. Samba startet kurz neu.",
		Body: map[string]any{"dns_forwarder": strings.TrimSpace(p.Forwarder)}})
	return err
}

func (p *domainPage) savePolicy(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/domain/password-policy", Field: modules.Under("policy."), Done: "Kennwortrichtlinie gespeichert.", Body: p.Policy.body()})
	if res != nil {
		err = res.JSON(&p.Policy)
	}
	return err
}

func (p *domainPage) runDbcheck(c *live.Ctx, args live.Args) error {
	fix := args.Bool(0)
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/domain/dbcheck", Body: map[string]any{"fix": fix},
		Done: ui.When(fix, "Datenbankprüfung mit Reparatur läuft.", "Datenbankprüfung läuft.")})
	return err
}

func (p *domainPage) addDNSForward(c *live.Ctx, _ live.Args) error {
	d := domain{DNSPort: 5300}
	if p.Load(c, "/api/domain", nil, &d) != nil {
		return nil // the page says so
	}
	f, err := p.Automation.Forward(c, d.Realm, d.DNSPort, true)
	switch {
	case err != nil:
		return err
	case f.State == automation.ForwardPresent:
		c.Notice("success", "In PK95 DNS eingetragen: "+d.Realm+" → "+f.Upstream)
	case f.Error != "":
		c.Notice("error", f.Error)
	default:
		c.Notice("error", "Die Weiterleitung ließ sich nicht anlegen.")
	}
	return nil
}

// readTime reads the clock of the domain controller, and whether PK95 Time could be its reference.
func (p *domainPage) readTime(ctx context.Context) {
	var t timeState
	if p.timeless = p.Load(ctx, "/api/time", nil, &t); p.timeless != nil {
		return
	}
	p.time, p.clock = &t, figures.ClockOf(&t.ADTime, p.Now())
	p.ntpHost = p.timeServer(ctx)
	if !p.ServersLoaded { // later the rows are being edited
		p.Servers, p.ServersLoaded = append([]string{}, t.Servers...), true
	}
}
