// Package automation connects the apps with each other. An app PK95 ProxApps deployed gets a public
// host in PK95 Proxy (switched on once its domain points here), a local record in PK95 DNS (the same
// domain → LAN address of the proxy) and monitors in PK95 Uptime; removing the app removes all of it.
// Each part fails on its own: a missing app only leaves a note, and DNS is caught up later.
package automation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

const (
	proxApps    = "proxapps"
	statusPages = "uptime-status" // source of the link of PK95 Uptime's public pages, with id 1

	dnsWait = 7 * 24 * time.Hour // how long Core waits for the domain of a disabled host
)

const (
	taskLink    = "link"
	taskForward = "ad-forward"
)

// Service makes the connections.
type Service struct {
	store  *store.Store
	apps   *apps.Service
	events *events.Log
	tasks  *tasks.Queue
	docker *docker.Client
	helper string // image of the helper container
	http   *http.Client

	mu sync.Mutex // one change at a time: tasks, the schedule and the buttons work on the same links

	address struct { // what was found out about the own network
		sync.Mutex
		public   string
		publicAt time.Time
		lan      Detection
	}
	detecting sync.Mutex

	adRule struct { // what ADRule found
		sync.Mutex
		rule *Rule
		at   time.Time
	}
}

// Options are the parts of a Service. Transport replaces the network to the outside in tests, normally nil.
type Options struct {
	Store       *store.Store
	Apps        *apps.Service
	Events      *events.Log
	Tasks       *tasks.Queue
	Docker      *docker.Client
	HelperImage string
	Transport   http.RoundTripper
}

// New returns the service and registers its tasks.
func New(o Options) *Service {
	s := &Service{store: o.Store, apps: o.Apps, events: o.Events, tasks: o.Tasks, docker: o.Docker, helper: o.HelperImage,
		http: &http.Client{Transport: o.Transport, Timeout: 5 * time.Second}}
	s.tasks.Handle(taskLink, tasks.Quick, s.runLink)
	s.tasks.Handle(taskForward, tasks.Quick, s.runForward)
	return s
}

// React starts what an event of an app sets off.
func (s *Service) React(ctx context.Context, e events.Event) error {
	switch {
	case e.App == proxApps && (e.Type == "deployment.succeeded" || e.Type == "deployment.removed"):
		return s.tasks.Add(ctx, taskLink, e.App, linkTask{Removed: e.Type == "deployment.removed", Data: e.Data})
	case e.App == "ad" && e.Type == "ad.setup.done":
		return s.tasks.Add(ctx, taskForward, e.App, e.Data)
	}
	return nil
}

// Run is the regular check: hosts that wait for DNS, the local records and those of PK95 Time.
func (s *Service) Run(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting, err := s.links(ctx, `WHERE state = ?`, PendingDNS)
	if err != nil {
		return err
	}
	for _, l := range waiting {
		if err := s.recheck(ctx, l); err != nil {
			return err
		}
	}
	_, _, err = s.syncDNS(ctx)
	return cmp.Or(err, s.recordTimeDNS(ctx, s.syncTimeDNS(ctx, true)))
}

type linkTask struct {
	Removed bool
	Data    map[string]any
}

func (s *Service) runLink(ctx context.Context, t tasks.Task) {
	var o struct {
		Removed bool
		Data    Deployment
	}
	err := t.Options(&o)
	if err == nil {
		if o.Removed {
			err = s.Unlink(ctx, t.App, o.Data.ID)
		} else {
			err = s.Link(ctx, t.App, o.Data)
		}
	}
	if err != nil {
		slog.Error("Ausgerollte App nicht verbunden", "app", t.App, "err", err)
	}
}

// Deployment is the data of deployment.succeeded and deployment.removed.
type Deployment struct {
	ID       int64  `json:"deploymentId"`
	Name     string `json:"appName"`
	Hostname string `json:"hostname"`
	Domain   string `json:"domain"`
	Target   string `json:"proxyUrl"`
	Proxy    *bool  `json:"proxy"` // false = the user wants no public host
}

// Link connects a deployed app.
func (s *Service) Link(ctx context.Context, source string, d Deployment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Target = strings.TrimSpace(d.Target)
	if _, err := parseTarget(d.Target); err != nil || d.ID <= 0 {
		return nil // nothing that could be reached
	}
	l, err := s.link(ctx, source, d.ID)
	if err != nil {
		return err
	}
	l.Name, l.Hostname, l.Target = cmp.Or(d.Name, source), d.Hostname, d.Target
	l.Domain, l.Checked = strings.ToLower(strings.TrimSpace(d.Domain)), s.store.Now()
	if l.State == Removed {
		l.Created = l.Checked // the waiting for DNS begins again
	}
	var notes []string
	enabled := l.HostID != 0 && l.State == Active

	if d.Proxy != nil && !*d.Proxy {
		notes = append(notes, "Proxy-Eintrag beim Ausrollen abgewählt.")
	} else if l.Domain == "" {
		notes = append(notes, "Keine Domain angegeben: kein Proxy-Host.")
	} else if l.HostID == 0 {
		proxy, err := s.app(ctx, "proxy", "automation_proxy")
		if err != nil {
			return err
		}
		if proxy != nil {
			notes, enabled = s.openHost(ctx, proxy, l, notes)
		}
	}
	if err := s.ensureRecord(ctx, l); err != nil {
		return err
	}
	if len(l.Monitors) == 0 {
		uptime, err := s.app(ctx, "uptime", "automation_uptime")
		if err != nil {
			return err
		}
		if uptime != nil {
			wanted := []map[string]any{internalMonitor(l)}
			if enabled {
				wanted = append(wanted, domainMonitor(l))
			}
			for _, m := range wanted {
				id, err := createMonitor(ctx, uptime, m)
				if err != nil {
					notes = append(notes, "Monitore nicht angelegt: "+err.Error())
					break
				}
				l.Monitors = append(l.Monitors, id)
			}
		}
	}

	switch {
	case l.HostID != 0 && !enabled:
		l.State = PendingDNS
	case l.HostID != 0 || len(l.Monitors) > 0:
		l.State = Active
	default:
		l.State = Failed
	}
	l.Message = strings.Join(notes, " ")
	if err := s.save(ctx, l); err != nil {
		return err
	}
	title := l.Name + " konnte nicht automatisch eingerichtet werden"
	switch l.State {
	case Active:
		where := l.Target
		if l.PublicDomain() != "" {
			where = "https://" + l.Domain
		}
		title = l.Name + " ist unter " + where + " eingerichtet"
	case PendingDNS:
		title = l.Name + ": " + l.Domain + " wartet auf DNS"
	}
	s.recordState(ctx, l, title)
	return nil
}

// recordState reports the state of a link with all that went wrong.
func (s *Service) recordState(ctx context.Context, l *Link, title string) {
	severity := events.Warning
	if l.State == Active && l.DNSMessage == "" {
		severity = events.Info
	}
	s.record(ctx, l, "core.link."+l.State, severity, title, strings.TrimSpace(l.Message+" "+l.DNSMessage))
}

func (s *Service) record(ctx context.Context, l *Link, kind, severity, title, body string) {
	s.events.Record(ctx, events.Event{App: events.Core, Type: kind, Severity: severity, Title: title, Body: body,
		Data: map[string]any{"link": l.ID, "domain": l.Domain}})
}

// openHost creates the public host of a link, switched off while its domain does not point here.
func (s *Service) openHost(ctx context.Context, proxy *apps.Client, l *Link, notes []string) (_ []string, enabled bool) {
	check := s.checkDomain(ctx, l.Domain)
	id, err := createHost(ctx, proxy, l, check == "")
	switch {
	case errors.Is(err, errHostExists):
		return append(notes, "Für "+l.Domain+" gibt es schon einen Host, er bleibt unverändert."), false
	case err != nil:
		return append(notes, "Proxy-Host nicht angelegt: "+err.Error()), false
	}
	if l.HostID = id; check != "" {
		notes = append(notes, "Host deaktiviert angelegt: "+check+" Core schaltet ihn ein, sobald DNS passt.")
	}
	return notes, check == ""
}

// Recheck looks at once whether the domain of a link points here.
func (s *Service) Recheck(ctx context.Context, id int64) (*Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, err := s.links(ctx, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, store.ErrNotFound
	}
	return found[0], s.recheck(ctx, found[0])
}

// recheck switches a waiting host on (and adds its monitor) once the domain points here.
func (s *Service) recheck(ctx context.Context, l *Link) error {
	if l.State != PendingDNS || l.HostID == 0 {
		return nil
	}
	proxy, err := s.app(ctx, "proxy", "")
	if err != nil || proxy == nil {
		return err
	}
	l.Checked = s.store.Now()
	if reason := s.checkDomain(ctx, l.Domain); reason != "" {
		l.Message = "Host deaktiviert: " + reason + " Core schaltet ihn ein, sobald DNS passt."
		if l.Created.Before(s.store.Now().Add(-dnsWait)) {
			l.State, l.Message = Failed, "Nach 7 Tagen zeigt die Domain noch nicht hierher: "+reason
		}
		if err := s.save(ctx, l); err != nil {
			return err
		}
		if l.State == Failed {
			s.record(ctx, l, "core.link.failed", events.Warning, l.Name+": "+l.Domain+" zeigt nicht hierher", l.Message)
		}
		return nil
	}

	host, err := findHost(ctx, proxy, l.HostID)
	if err == nil && host == nil {
		l.State, l.Message = Failed, "Der Proxy-Host wurde inzwischen gelöscht."
		return s.save(ctx, l)
	}
	if err == nil {
		err = changeHost(ctx, proxy, l.HostID, host, map[string]any{"enabled": true})
	}
	// deployments: internal + domain monitor; status pages: one
	monitor, wanted := domainMonitor(l), 2
	if l.Source == statusPages {
		monitor, wanted = statusMonitor(l), 1
	}
	if err == nil && len(l.Monitors) < wanted {
		var uptime *apps.Client
		if uptime, err = s.app(ctx, "uptime", "automation_uptime"); err != nil {
			return err
		}
		if uptime != nil {
			var id string
			if id, err = createMonitor(ctx, uptime, monitor); err == nil {
				l.Monitors = append(l.Monitors, id)
			}
		}
	}
	if err != nil {
		l.Message = "Einschalten fehlgeschlagen: " + err.Error()
		return s.save(ctx, l)
	}
	l.State, l.Message = Active, ""
	if err := s.save(ctx, l); err != nil {
		return err
	}
	s.record(ctx, l, "core.link.active", events.Info, l.Name+" ist unter https://"+l.Domain+" erreichbar",
		"DNS zeigt jetzt hierher, der Proxy-Host ist eingeschaltet.")
	return nil
}

// Unlink removes what Core created for a deployment.
func (s *Service) Unlink(ctx context.Context, source string, sourceID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, err := s.link(ctx, source, sourceID)
	if err != nil {
		return err
	}
	return s.unlink(ctx, l)
}

func (s *Service) unlink(ctx context.Context, l *Link) error {
	if l.ID == 0 || l.State == Removed {
		return nil
	}
	var notes []string
	remove := func(appID, appName, what string, paths ...string) error {
		app, err := s.app(ctx, appID, "")
		if err != nil || len(paths) == 0 {
			return err
		}
		if app == nil {
			notes = append(notes, what+" nicht gelöscht: "+appName+" läuft nicht. Bitte dort von Hand löschen.")
			return nil
		}
		for _, path := range paths {
			res, err := app.Delete(ctx, path)
			if err == nil && !res.OK() && res.Status != http.StatusNotFound {
				err = fmt.Errorf("HTTP %d.", res.Status)
			}
			if err != nil {
				notes = append(notes, what+" nicht gelöscht: "+err.Error())
			}
		}
		return nil
	}
	if l.HostID != 0 {
		if err := remove("proxy", "PK95 Proxy", "Proxy-Host", "/api/hosts/"+strconv.FormatInt(l.HostID, 10)); err != nil {
			return err
		}
	}
	var monitors []string
	for _, id := range l.Monitors {
		monitors = append(monitors, "/api/monitors/"+url.PathEscape(id))
	}
	if err := remove("uptime", "PK95 Uptime", "Monitor", monitors...); err != nil {
		return err
	}
	if l.RecordID != 0 {
		dns, err := s.app(ctx, "dns", "")
		if err != nil {
			return err
		}
		if dns == nil {
			notes = append(notes, "DNS-Eintrag "+l.Domain+" nicht gelöscht: PK95 DNS läuft nicht. Lösche ihn dort von Hand.")
		} else if note := deleteRecord(ctx, dns, l); note != "" {
			notes = append(notes, note)
		}
	}
	l.State, l.Message = Removed, strings.Join(notes, " ")
	l.HostID, l.Monitors, l.RecordID, l.Answer, l.DNSMessage = 0, nil, 0, "", ""
	if err := s.save(ctx, l); err != nil {
		return err
	}
	severity := events.Info
	if l.Message != "" {
		severity = events.Warning
	}
	s.record(ctx, l, "core.link.removed", severity, l.Name+": Proxy-Host, DNS-Eintrag und Monitore entfernt", l.Message)
	return nil
}

// LinkStatusPages gives PK95 Uptime's public status pages a host for the domain of uptime_public_url to
// the port Uptime publishes for them, and the local DNS record. It runs after each start of a new Uptime
// container and changes nothing when all is in place. What goes wrong stands in the link's message; the
// returned link is nil when no address was ever set up.
func (s *Service) LinkStatusPages(ctx context.Context) (*Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var address string
	if err := s.store.Setting(ctx, "uptime_public_url", &address); err != nil {
		return nil, err
	}
	domain := ""
	if u, err := url.Parse(strings.TrimSpace(address)); err == nil {
		domain = strings.ToLower(u.Hostname())
	}
	l, err := s.link(ctx, statusPages, 1)
	if err != nil {
		return nil, err
	}
	if domain == "" {
		// only an address cleared on the status pages page takes down what is there, not a missing default
		cleared, err := s.store.SettingStored(ctx, "uptime_public_url")
		if err == nil && cleared {
			err = s.unlink(ctx, l)
		}
		if l.ID == 0 {
			l = nil
		}
		return l, err
	}
	if l.State != Removed && l.Domain != domain {
		if err := s.unlink(ctx, l); err != nil {
			return l, err
		}
	}
	isNew, state, message := l.ID == 0, l.State, l.Message
	l.Name, l.Hostname, l.Domain, l.Checked = "Statusseiten", "PK95 Uptime", domain, s.store.Now()
	if state == Removed {
		l.Created = l.Checked // the waiting for DNS begins again
	}
	var notes []string
	ip, err := s.LANAddress(ctx)
	if err != nil {
		return l, err
	}
	if ip != "" {
		l.Target = "http://" + net.JoinHostPort(ip, strconv.Itoa(s.StatusPort()))
	}
	enabled, waiting := false, false
	proxy, err := s.app(ctx, "proxy", "automation_proxy")
	if err != nil {
		return l, err
	}
	switch {
	case ip == "":
		notes = append(notes, "Die LAN-IP des Proxy ist nicht bekannt: kein Proxy-Host. Trag sie unter Automatik ein.")
	case proxy == nil:
		note, err := s.whyNoProxy(ctx)
		if err != nil {
			return l, err
		}
		notes = append(notes, note)
	default:
		var host map[string]any
		if l.HostID != 0 {
			host, err = findHost(ctx, proxy, l.HostID)
		}
		if err == nil && host == nil { // new, or deleted in PK95 Proxy
			l.HostID = 0
			notes, enabled = s.openHost(ctx, proxy, l, notes)
		} else if err == nil {
			enabled, _ = host["enabled"].(bool)
			waiting = !enabled
			if fmt.Sprint(host["upstream_host"]) != ip || fmt.Sprint(host["upstream_port"]) != strconv.Itoa(s.StatusPort()) {
				err = changeHost(ctx, proxy, l.HostID, host, map[string]any{"scheme": "http", "upstream_host": ip, "upstream_port": s.StatusPort()})
			}
		}
		if err != nil {
			notes = append(notes, "Proxy-Host nicht eingerichtet: "+err.Error())
		}
	}
	if err := s.ensureRecord(ctx, l); err != nil {
		return l, err
	}

	switch {
	case l.HostID == 0:
		l.State = Failed
	case ip == "" || proxy == nil || err != nil: // not reached this time: the host keeps its state
		if l.State != Active && l.State != PendingDNS {
			l.State = Failed
		}
		waiting = false
	case enabled:
		l.State = Active
	default:
		l.State = PendingDNS
	}
	l.Message = strings.Join(notes, " ")
	if err := s.save(ctx, l); err != nil {
		return l, err
	}
	if waiting {
		if err := s.recheck(ctx, l); err != nil {
			return l, err
		}
	}
	if l.State == Active && len(l.Monitors) == 0 {
		uptime, err := s.app(ctx, "uptime", "automation_uptime")
		if err != nil {
			return l, err
		}
		if uptime != nil {
			if id, err := createMonitor(ctx, uptime, statusMonitor(l)); err != nil {
				l.Message = strings.TrimSpace(l.Message + " Monitor nicht angelegt: " + err.Error())
			} else {
				l.Monitors = []string{id}
			}
			if err := s.save(ctx, l); err != nil {
				return l, err
			}
		}
	}
	if isNew || state != l.State || message != l.Message {
		title := "Statusseiten konnten nicht eingerichtet werden"
		switch l.State {
		case Active:
			title = "Statusseiten sind unter https://" + domain + " eingerichtet"
		case PendingDNS:
			title = "Statusseiten: " + domain + " wartet auf DNS"
		}
		s.recordState(ctx, l, title)
	}
	return l, nil
}

func (s *Service) whyNoProxy(ctx context.Context) (string, error) {
	installed, err := s.installed(ctx, "proxy")
	if err != nil {
		return "", err
	}
	var on bool
	if err := s.store.Setting(ctx, "automation_proxy", &on); err != nil {
		return "", err
	}
	if installed && on {
		return "PK95 Proxy läuft gerade nicht: noch kein Proxy-Host.", nil
	}
	return "Ohne PK95 Proxy (oder mit abgeschalteter Automatik) gibt es keinen Proxy-Host.", nil
}

// StatusPort is the port Uptime publishes for its status pages.
func (s *Service) StatusPort() int {
	if app := s.apps.Catalog().Find("uptime"); app != nil {
		if port, _ := strconv.Atoi(app.Env["PUBLIC_PORT"]); port > 0 {
			return port
		}
	}
	return 3002
}

// ---- the other apps ------------------------------------------------------------------------------------

// app returns the API of an app, nil when it does not run or the setting for it is off.
func (s *Service) app(ctx context.Context, id, setting string) (*apps.Client, error) {
	if setting != "" {
		on := false
		if err := s.store.Setting(ctx, setting, &on); err != nil || !on {
			return nil, err
		}
	}
	found, err := s.apps.Find(ctx, `WHERE app_id = ? AND status = ?`, id, apps.Running)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return s.apps.Client(found[0])
}

func (s *Service) installed(ctx context.Context, id string) (bool, error) {
	found, err := s.apps.Find(ctx, `WHERE app_id = ?`, id)
	return len(found) > 0, err
}

// ok turns a refusal of an app into an error with its reason.
func ok(res *apps.Response, err error) (*apps.Response, error) {
	if err != nil || res.OK() {
		return res, err
	}
	var refusal struct {
		Error  string
		Fields map[string]string
	}
	json.Unmarshal(res.Body, &refusal)
	for _, field := range slices.Sorted(maps.Keys(refusal.Fields)) {
		if reason := refusal.Fields[field]; reason != "" {
			return res, errors.New(reason)
		}
	}
	return res, errors.New(cmp.Or(refusal.Error, fmt.Sprintf("HTTP %d", res.Status)))
}

// read is ok with the answer read into dst.
func read(res *apps.Response, err error, dst any) error {
	if _, err := ok(res, err); err != nil {
		return err
	}
	return res.JSON(dst)
}

// target is the address of a deployed app.
type target struct {
	scheme, host string
	port         int
}

func parseTarget(address string) (target, error) {
	u, err := url.Parse(address)
	if err != nil {
		return target{}, err
	}
	t := target{scheme: u.Scheme, host: u.Hostname(), port: 80}
	if t.host == "" || t.scheme != "http" && t.scheme != "https" {
		return target{}, errors.New("keine Webadresse")
	}
	if t.scheme == "https" {
		t.port = 443
	}
	if p := u.Port(); p != "" {
		t.port, err = strconv.Atoi(p)
	}
	return t, err
}

// HostFields are the fields of a host PK95 Proxy accepts; it refuses others.
var HostFields = []string{
	"access_list_id", "tls_min", "tls_bsi", "allow_http", "block_exploits", "maintenance", "maintenance_bypass",
	"maintenance_text", "kind", "redirect_url", "redirect_code", "redirect_keep_path", "status_title", "status_hosts",
	"domains", "scheme", "upstream_host", "upstream_port", "skip_verify", "upstream_host_header", "hsts",
	"security_headers", "enabled", "notes",
}

var errHostExists = errors.New("es gibt schon einen Host")

func hosts(ctx context.Context, proxy *apps.Client) ([]map[string]any, error) {
	var list []map[string]any
	res, err := proxy.Get(ctx, "/api/hosts", nil)
	return list, read(res, err, &list)
}

// findHost returns nil when the host is gone.
func findHost(ctx context.Context, proxy *apps.Client, id int64) (map[string]any, error) {
	list, err := hosts(ctx, proxy)
	for _, h := range list {
		if n, _ := h["id"].(float64); int64(n) == id {
			return h, nil
		}
	}
	return nil, err
}

func changeHost(ctx context.Context, proxy *apps.Client, id int64, host, changes map[string]any) error {
	body := map[string]any{}
	for _, f := range HostFields {
		if v, has := changes[f]; has {
			body[f] = v
		} else if v, has := host[f]; has {
			body[f] = v
		}
	}
	_, err := ok(proxy.Put(ctx, "/api/hosts/"+strconv.FormatInt(id, 10), body))
	return err
}

func createHost(ctx context.Context, proxy *apps.Client, l *Link, enabled bool) (int64, error) {
	list, err := hosts(ctx, proxy)
	if err != nil {
		return 0, err
	}
	for _, h := range list {
		if domains, _ := h["domains"].([]any); slices.Contains(domains, any(l.Domain)) {
			return 0, errHostExists
		}
	}
	t, err := parseTarget(l.Target)
	if err != nil {
		return 0, err
	}
	var created struct{ ID int64 }
	res, err := proxy.Post(ctx, "/api/hosts", map[string]any{
		"kind": "proxy", "domains": []string{l.Domain}, "enabled": enabled,
		"scheme": t.scheme, "upstream_host": t.host, "upstream_port": t.port,
		"skip_verify":          t.scheme == "https", // deployed apps with HTTPS use self-signed certificates
		"upstream_host_header": false, "allow_http": false, "hsts": false, "tls_min": "1.2", "tls_bsi": false,
		"security_headers": "basic", "block_exploits": true, "access_list_id": 0,
		"redirect_url": "", "redirect_code": 302, "redirect_keep_path": true, "status_title": "", "status_hosts": []int{},
		"maintenance": false, "maintenance_bypass": false, "maintenance_text": "",
		"notes": "Automatisch: " + l.Name + " (" + l.Hostname + ")",
	})
	if err := read(res, err, &created); err != nil {
		return 0, err
	}
	if created.ID == 0 {
		return 0, errors.New("PK95 Proxy hat keine Kennung genannt.")
	}
	return created.ID, nil
}

func createMonitor(ctx context.Context, uptime *apps.Client, m map[string]any) (string, error) {
	var created struct{ ID any }
	res, err := uptime.Post(ctx, "/api/monitors", m)
	if err := read(res, err, &created); err != nil {
		return "", err
	}
	if created.ID == nil {
		return "", errors.New("PK95 Uptime hat keine Kennung genannt.")
	}
	return fmt.Sprint(created.ID), nil
}

// internalMonitor watches the app itself. Any answer below 500 counts: a sign-in page or "not set up
// yet" still means that it runs.
func internalMonitor(l *Link) map[string]any {
	return monitor(l.Name+" intern ("+l.Hostname+")", l.Target, "200-499", false, true, 0)
}

// domainMonitor watches the public address and its certificate.
func domainMonitor(l *Link) map[string]any {
	return monitor(l.Name+" ("+l.Domain+")", "https://"+l.Domain+"/", "200-399", true, false, 14)
}

// statusMonitor watches the list of status pages; the public port answers nothing else with 200.
func statusMonitor(l *Link) map[string]any {
	return monitor("Statusseiten ("+l.Domain+")", "https://"+l.Domain+"/api/public/status", "200-299", true, false, 14)
}

func monitor(name, address, accepted string, follow, anyCertificate bool, warnDays int) map[string]any {
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	return map[string]any{
		"name": name, "group": "Apps", "intervalSeconds": 60, "timeoutSeconds": 10, "retries": 1, "retryIntervalSeconds": 30,
		"channelIds": []string{},
		"config": map[string]any{"type": "http", "url": address, "method": "GET", "acceptedStatus": accepted, "keyword": "",
			"keywordInverted": false, "followRedirects": follow, "ignoreTlsErrors": anyCertificate, "certWarnDays": warnDays},
	}
}
