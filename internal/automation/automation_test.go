package automation

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/catalog"
	"pk95core/internal/config"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/laravel"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

type obj = map[string]any

type call struct {
	method, app, path string
	body              obj
}

// world is Core with its apps, the Docker host and the internet around it.
type world struct {
	*Service
	t     *testing.T
	ctx   context.Context
	now   time.Time
	queue *tasks.Queue
	calls []call

	dnsAnswer []string // public DNS
	noDoH     bool
	route     string // what the helper container prints
	routeExit int
	helpers   []obj

	hosts      map[int]obj
	monitors   int
	noMonitors bool
	records    map[int]obj
	rewrites   map[int]obj
	legacy     bool // PK95 DNS 1.0
	dnsBroken  bool
	rules      []any // conditional forwarding
	rulesError string
	network    obj
	adDown     bool
}

func setup(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, ctx: t.Context(), now: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC), hosts: map[int]obj{}, records: map[int]obj{},
		rewrites: map[int]obj{}, dnsAnswer: []string{"203.0.113.10"}, rules: []any{obj{"domain": "fritz.box", "upstream": "192.168.178.1"}},
		network: obj{"dns_name": "Zeit.muster.internal.", "ipv4": "192.0.2.123", "ipv6": "2001:db8:5:1::123"}}
	crypt, err := laravel.NewCrypt(laravel.NewAppKey())
	w.must(err)
	st, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite"), crypt, map[string]any{"automation_proxy": true, "automation_uptime": true,
		"automation_dns": true, "automation_public_ip": "", "automation_lan_ip": "", "uptime_public_url": "https://status.example.com"})
	w.must(err)
	t.Cleanup(func() { st.Close() })
	st.SetClock(func() time.Time { return w.now })
	cfg := &config.Config{BindRoot: "/srv/pk95", HostAddress: "host.docker.internal", HelperImage: "alpine:3.21", AppTimeout: time.Second}
	list, err := catalog.Load(os.DirFS("../../catalog"), catalog.Options{BindRoot: cfg.BindRoot, HostAddress: cfg.HostAddress})
	w.must(err)
	w.queue = tasks.New(st)
	w.queue.Direct = true
	engine := docker.New("/var/run/docker.sock", "v1.44", time.Minute, w)
	log := events.New(st)
	service := apps.New(apps.Options{Config: cfg, Store: st, Catalog: list, Events: log, Tasks: w.queue, Docker: engine, Transport: w})
	w.Service = New(Options{Store: st, Apps: service, Events: log, Tasks: w.queue, Docker: engine, HelperImage: cfg.HelperImage, Transport: w})
	for _, id := range []string{"proxapps", "proxy", "uptime", "dns"} {
		w.install(id, apps.Running)
	}
	w.set("automation_public_ip", "203.0.113.10")
	w.set("automation_lan_ip", "192.168.10.50")
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) install(id, status string) {
	w.t.Helper()
	token, err := w.store.Crypt.Encrypt("geheim")
	w.must(err)
	_, err = w.store.DB.Exec(`INSERT INTO installed_apps (app_id, status, tag, token) VALUES (?, ?, '1.0.0', ?)
		ON CONFLICT (app_id) DO UPDATE SET status = excluded.status`, id, status, token)
	w.must(err)
}

func (w *world) uninstall(id string) {
	w.t.Helper()
	_, err := w.store.DB.Exec(`DELETE FROM installed_apps WHERE app_id = ?`, id)
	w.must(err)
}

func (w *world) set(key string, v any) { w.t.Helper(); w.must(w.store.PutSetting(w.ctx, key, v)) }

func answer(status int, body any) (*http.Response, error) {
	var raw []byte
	if text, ok := body.([]byte); ok {
		raw = text
	} else if body != nil {
		raw, _ = json.Marshal(body)
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
}

func sorted(m map[int]obj) []obj {
	out := []obj{}
	for _, id := range slices.Sorted(maps.Keys(m)) {
		out = append(out, m[id])
	}
	return out
}

func (w *world) RoundTrip(r *http.Request) (*http.Response, error) {
	body := obj{}
	if r.Body != nil {
		json.NewDecoder(r.Body).Decode(&body)
	}
	app := map[string]string{"pk95-uptime:3001": "uptime", "host.docker.internal:8090": "proxy", "host.docker.internal:8053": "dns",
		"host.docker.internal:8123": "time", "host.docker.internal:8389": "ad"}[r.URL.Host]
	path := r.URL.Path
	if app != "" {
		w.calls = append(w.calls, call{r.Method, app, path, body})
		if r.Header.Get("Authorization") != "Bearer geheim" || r.Method != "GET" && r.Header.Get("Content-Type") != "application/json" {
			return answer(401, nil)
		}
	}
	switch {
	case r.URL.Host == "cloudflare-dns.com":
		var list []obj
		for _, ip := range w.dnsAnswer {
			list = append(list, obj{"type": 1, "data": ip})
		}
		if w.noDoH {
			return nil, fmt.Errorf("kein Netz")
		}
		return answer(200, obj{"Status": 0, "Answer": append(list, obj{"type": 5, "data": "cname.example."})})
	case r.URL.Host == "1.1.1.1":
		return answer(200, []byte("fl=1\nip=198.51.100.7\nts=1\n"))
	case r.URL.Hostname() == "docker":
		return w.container(r, body)
	case app == "time" && path == "/api/network":
		return answer(200, w.network)
	case app == "ad" && path == "/api/domain" && !w.adDown:
		return answer(200, obj{"realm": "ad.example.com", "dns_port": 5353})
	case app == "ad":
		return nil, fmt.Errorf("connection refused")
	case app == "uptime" && r.Method == "POST":
		if w.noMonitors {
			return answer(409, obj{"error": "Zu viele Monitore"})
		}
		w.monitors++
		body["id"] = fmt.Sprintf("m%d", w.monitors)
		return answer(201, body)
	case app == "uptime":
		return answer(200, obj{"ok": true})
	case app == "proxy":
		return w.table(r, "/api/hosts", w.hosts, body)
	case app == "dns" && w.dnsBroken:
		return answer(500, obj{"error": "Datenbank gesperrt"})
	case app == "dns" && path == "/api/settings":
		if r.Method == "PUT" {
			if w.rulesError != "" {
				return answer(422, obj{"error": "Bitte Eingaben prüfen.", "fields": obj{"conditional.1.upstream": w.rulesError}})
			}
			w.rules = body["conditional"].([]any)
		}
		return answer(200, obj{"conditional": w.rules})
	case app == "dns" && w.legacy && strings.HasPrefix(path, "/api/rewrites"):
		return w.table(r, "/api/rewrites", w.rewrites, body)
	case app == "dns" && !w.legacy && strings.HasPrefix(path, "/api/records"):
		if body["managed_by"] != nil && body["ptr"] == nil {
			body["ptr"] = false
		}
		return w.table(r, "/api/records", w.records, body)
	case app == "dns":
		return answer(404, obj{"error": "Nicht gefunden."})
	}
	w.t.Errorf("unerwartete Anfrage %s %s", r.Method, r.URL)
	return answer(500, nil)
}

// table is a list of things with ids behind a path.
func (w *world) table(r *http.Request, path string, rows map[int]obj, body obj) (*http.Response, error) {
	if r.URL.Path == path {
		if r.Method == "GET" {
			list := sorted(rows)
			if name := r.URL.Query().Get("name"); name != "" {
				list = slices.DeleteFunc(list, func(o obj) bool { return o["name"] != name })
			}
			return answer(200, list)
		}
		id := 1
		if len(rows) > 0 {
			id = slices.Max(slices.Collect(maps.Keys(rows))) + 1
		}
		body["id"] = id
		rows[id] = body
		return answer(201, body)
	}
	id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, path+"/"))
	if rows[id] == nil {
		return answer(404, obj{"error": "Nicht gefunden."})
	}
	if r.Method == "DELETE" {
		delete(rows, id)
		return answer(204, nil)
	}
	body["id"] = id
	rows[id] = body
	return answer(200, body)
}

// container is the Docker Engine as far as a helper container needs it.
func (w *world) container(r *http.Request, body obj) (*http.Response, error) {
	switch path := strings.TrimPrefix(r.URL.Path, "/v1.44"); {
	case strings.HasPrefix(path, "/images/"):
		return answer(200, obj{"Id": "sha256:1"})
	case path == "/containers/create":
		w.helpers = append(w.helpers, body)
		return answer(201, obj{"Id": "helfer"})
	case strings.HasSuffix(path, "/wait"):
		return answer(200, obj{"StatusCode": w.routeExit})
	case strings.HasSuffix(path, "/logs"):
		frame := binary.BigEndian.AppendUint32([]byte{1, 0, 0, 0}, uint32(len(w.route)))
		return answer(200, append(frame, w.route...))
	}
	return answer(204, nil)
}

// sent returns the bodies of the requests to an app.
func (w *world) sent(method, app, path string) []obj {
	var out []obj
	for _, c := range w.calls {
		if c.method == method && c.app == app && strings.HasPrefix(c.path, path) {
			out = append(out, c.body)
		}
	}
	return out
}

func (w *world) deployment(id int64, domain string) Deployment {
	return Deployment{ID: id, Name: "Nextcloud AIO", Hostname: "nextcloud", Domain: domain, Target: "http://10.0.0.60:11000"}
}

func (w *world) deploy(d Deployment) *Link {
	w.t.Helper()
	w.must(w.Link(w.ctx, proxApps, d))
	return w.linkOf(proxApps, d.ID)
}

func (w *world) linkOf(source string, id int64) *Link {
	w.t.Helper()
	l, err := w.link(w.ctx, source, id)
	w.must(err)
	return l
}

func (w *world) status() *Link {
	w.t.Helper()
	l, err := w.LinkStatusPages(w.ctx)
	w.must(err)
	if l != nil {
		return w.linkOf(statusPages, 1)
	}
	return nil
}

func (w *world) synced(changed int, open ...string) {
	w.t.Helper()
	n, still, err := w.SyncDNS(w.ctx)
	w.must(err)
	eq(w.t, "geändert", n, changed)
	same(w.t, "noch offen", still, open)
}

func (w *world) events(kind string) []events.Event {
	w.t.Helper()
	list, err := w.Service.events.Find(w.ctx, `WHERE type = ? ORDER BY id`, kind)
	w.must(err)
	return list
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %v statt %v", what, got, want)
	}
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	x, _ := json.Marshal(want)
	if string(g) != string(x) && !(reflect.ValueOf(got).Len() == 0 && reflect.ValueOf(want).Len() == 0) {
		t.Errorf("%s:\n  %s\nstatt\n  %s", what, g, x)
	}
}

func contains(t *testing.T, got, part string) {
	t.Helper()
	if !strings.Contains(got, part) {
		t.Errorf("%q enthält nicht %q", got, part)
	}
}

func TestDeploymentEventsStartTheLinking(t *testing.T) {
	w := setup(t)
	data := obj{"deploymentId": 7, "appId": "nextcloud-aio", "appName": "Nextcloud AIO", "hostname": "nextcloud", "vmid": 250060,
		"ip": "10.0.0.60", "domain": "cloud.example.de", "proxyUrl": "http://10.0.0.60:11000"}
	w.must(w.React(w.ctx, events.Event{App: "uptime", Type: "deployment.succeeded", Data: data}))
	eq(t, "andere Apps lösen nichts aus", len(w.calls), 0)

	w.must(w.React(w.ctx, events.Event{App: "proxapps", Type: "deployment.succeeded", Data: data}))
	eq(t, "Zustand", w.linkOf(proxApps, 7).State, Active)
	w.must(w.React(w.ctx, events.Event{App: "proxapps", Type: "deployment.removed", Data: obj{"deploymentId": 7}}))
	eq(t, "Zustand", w.linkOf(proxApps, 7).State, Removed)
	eq(t, "Hosts", len(w.hosts), 0)

	w.must(w.Link(w.ctx, proxApps, Deployment{ID: 8, Target: "keine Adresse"}))
	eq(t, "ohne Ziel kein Eintrag", w.linkOf(proxApps, 8).ID, 0)
}

func TestDomainPointingHereGivesAnActiveHostAndTwoMonitors(t *testing.T) {
	w := setup(t)
	l := w.deploy(w.deployment(7, "Cloud.example.de "))
	eq(t, "Zustand", l.State, Active)
	host := w.sent("POST", "proxy", "/api/hosts")[0]
	same(t, "Host", host, obj{"id": 1, "domains": []string{"cloud.example.de"}, "scheme": "http", "upstream_host": "10.0.0.60", "upstream_port": 11000,
		"skip_verify": false, "upstream_host_header": false, "hsts": false, "tls_min": "1.2", "tls_bsi": false, "allow_http": false,
		"block_exploits": true, "security_headers": "basic", "enabled": true, "notes": "Automatisch: Nextcloud AIO (nextcloud)",
		"access_list_id": 0, "kind": "proxy", "redirect_url": "", "redirect_code": 302, "redirect_keep_path": true, "status_title": "",
		"status_hosts": []int{}, "maintenance": false, "maintenance_bypass": false, "maintenance_text": ""})
	delete(host, "id")
	same(t, "alle Felder und keine anderen", slices.Sorted(maps.Keys(host)), slices.Sorted(slices.Values(HostFields)))

	monitors := w.sent("POST", "uptime", "/api/monitors")
	eq(t, "Monitore", len(monitors), 2)
	inside, outside := monitors[0]["config"].(obj), monitors[1]["config"].(obj)
	eq[any](t, "intern", inside["url"], "http://10.0.0.60:11000")
	eq[any](t, "keine Zertifikatswarnung", inside["certWarnDays"], 0.0)
	eq[any](t, "außen", outside["url"], "https://cloud.example.de/")
	eq[any](t, "Zertifikatswarnung", outside["certWarnDays"], 14.0)
	same(t, "gemerkt", l.Monitors, []string{"m1", "m2"})
	e := w.events("core.link.active")
	eq(t, "Ereignisse", len(e), 1)
	eq(t, "Schwere", e[0].Severity, events.Info)
	eq(t, "Titel", e[0].Title, "Nextcloud AIO ist unter https://cloud.example.de eingerichtet")

	// reported again: all stays as it is
	l = w.deploy(w.deployment(7, "cloud.example.de"))
	eq(t, "Zustand", l.State, Active)
	eq(t, "Hosts", len(w.hosts), 1)
	eq(t, "Monitore", w.monitors, 2)

	// HTTPS behind the proxy: self-signed certificates
	w.deploy(Deployment{ID: 9, Name: "PBS", Domain: "pbs.example.de", Target: "https://10.0.0.9:8007"})
	eq[any](t, "Zertifikat egal", w.hosts[2]["skip_verify"], true)
}

func TestStatusPagesGetAHostARecordAndAMonitor(t *testing.T) {
	w := setup(t)
	l := w.status()
	eq(t, "Zustand", l.State, Active)
	eq(t, "Domain", l.Domain, "status.example.com")
	same(t, "Ziel", []any{w.hosts[1]["scheme"], w.hosts[1]["upstream_host"], w.hosts[1]["upstream_port"], w.hosts[1]["enabled"]},
		[]any{"http", "192.168.10.50", 3002, true})
	eq[any](t, "DNS-Eintrag", w.records[1]["value"], "192.168.10.50")
	monitors := w.sent("POST", "uptime", "")
	eq(t, "Monitore", len(monitors), 1)
	eq[any](t, "Monitor", monitors[0]["config"].(obj)["url"], "https://status.example.com/api/public/status")
	same(t, "gemerkt", l.Monitors, []string{"m1"})
	eq(t, "Ereignisse", len(w.events("core.link.active")), 1)

	again := w.status()
	eq(t, "derselbe Eintrag", again.ID, l.ID)
	eq(t, "geschrieben", len(w.sent("POST", "proxy", ""))+len(w.sent("PUT", "proxy", ""))+len(w.sent("POST", "uptime", "")), 2)
	eq(t, "Einträge", len(w.records), 1)
	eq(t, "Ereignisse", len(w.events("core.link.active")), 1)
}

func TestStatusPagesFollowDNSTheLANAddressAndANewDomain(t *testing.T) {
	w := setup(t)
	w.dnsAnswer = nil
	l := w.status()
	eq(t, "Zustand", l.State, PendingDNS)
	eq[any](t, "Host aus", w.hosts[1]["enabled"], false)
	eq(t, "noch kein Monitor", w.monitors, 0)

	w.dnsAnswer = []string{"203.0.113.10"}
	w.must(w.Run(w.ctx))
	eq(t, "Zustand", w.status().State, Active)
	eq[any](t, "Host an", w.hosts[1]["enabled"], true)
	eq(t, "Monitor", w.monitors, 1)

	w.set("automation_lan_ip", "192.168.10.60")
	w.status()
	eq[any](t, "Ziel zieht mit", w.hosts[1]["upstream_host"], "192.168.10.60")
	eq[any](t, "bleibt an", w.hosts[1]["enabled"], true)
	for _, put := range w.sent("PUT", "proxy", "") {
		for f := range put {
			if f != "id" && !slices.Contains(HostFields, f) {
				t.Errorf("Feld %s kennt PK95 Proxy nicht", f)
			}
		}
	}

	w.now = w.now.Add(30 * 24 * time.Hour)
	w.dnsAnswer = nil
	w.set("uptime_public_url", "https://status.example.de")
	l = w.status()
	eq(t, "Domain", l.Domain, "status.example.de")
	eq(t, "Hosts", len(w.hosts), 1)
	same(t, "Domain des Hosts", sorted(w.hosts)[0]["domains"], []string{"status.example.de"})
	eq[any](t, "DNS-Eintrag", sorted(w.records)[0]["name"], "status.example.de")
	eq(t, "alter Monitor gelöscht", len(w.sent("DELETE", "uptime", "/api/monitors/m1")), 1)
	w.must(w.Run(w.ctx))
	eq(t, "die Wartezeit beginnt neu", w.linkOf(statusPages, 1).State, PendingDNS)
}

func TestStatusPagesWithoutAddressOrProxy(t *testing.T) {
	w := setup(t)
	w.set("uptime_public_url", "")
	if w.status() != nil || len(w.hosts) > 0 {
		t.Error("ohne Adresse eingerichtet")
	}
	w.set("uptime_public_url", "https://status.example.com")
	w.install("proxy", apps.Stopped)
	l := w.status()
	eq(t, "Zustand", l.State, Failed)
	contains(t, l.Message, "PK95 Proxy läuft gerade nicht")
	eq(t, "Ereignis", w.events("core.link.failed")[0].Severity, events.Warning)

	w.install("proxy", apps.Running)
	eq(t, "nachgeholt", w.status().State, Active)
	// not reached this time: the host keeps its state
	w.install("proxy", apps.Stopped)
	eq(t, "bleibt", w.status().State, Active)
}

func TestAMissingDefaultNeverTakesDownStatusPages(t *testing.T) {
	w := setup(t)
	w.set("uptime_public_url", "https://status.example.com")
	w.status()
	_, err := w.store.DB.Exec(`DELETE FROM settings WHERE key = 'uptime_public_url'`)
	w.must(err)
	w.set("automation_lan_ip", "192.168.10.50")
	w.status() // the default of this test names the same domain
	eq(t, "Hosts", len(w.hosts), 1)

	w.set("uptime_public_url", "") // cleared on the page
	eq(t, "Zustand", w.status().State, Removed)
	eq(t, "Hosts", len(w.hosts)+len(w.records), 0)
}

func TestAHostWaitsForDNS(t *testing.T) {
	w := setup(t)
	w.dnsAnswer = nil
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	eq(t, "Zustand", l.State, PendingDNS)
	eq[any](t, "Host aus", w.hosts[1]["enabled"], false)
	eq(t, "nur der interne Monitor", w.monitors, 1)
	contains(t, l.Message, "A-Eintrag auf 203.0.113.10")
	eq(t, "Titel", w.events("core.link.pending_dns")[0].Title, "Nextcloud AIO: cloud.example.de wartet auf DNS")

	w.dnsAnswer = []string{"198.51.100.1"}
	l, err := w.Recheck(w.ctx, l.ID)
	w.must(err)
	eq(t, "Zustand", l.State, PendingDNS)
	contains(t, l.Message, "cloud.example.de zeigt auf 198.51.100.1, nicht auf 203.0.113.10.")
	w.noDoH = true
	l, _ = w.Recheck(w.ctx, l.ID)
	contains(t, l.Message, "Die DNS-Abfrage ist fehlgeschlagen.")
	w.noDoH = false

	w.hosts[1]["cert_state"] = "ok" // a field the proxy reports but does not accept
	w.dnsAnswer = []string{"203.0.113.10"}
	w.must(w.Run(w.ctx))
	l = w.linkOf(proxApps, 7)
	eq(t, "Zustand", l.State, Active)
	put := w.sent("PUT", "proxy", "/api/hosts/1")[0]
	eq[any](t, "eingeschaltet", put["enabled"], true)
	if _, has := put["cert_state"]; has {
		t.Error("ein Feld mitgeschickt, das PK95 Proxy ablehnt")
	}
	same(t, "Monitore", l.Monitors, []string{"m1", "m2"})
	eq(t, "Ereignis", w.events("core.link.active")[0].Title, "Nextcloud AIO ist unter https://cloud.example.de erreichbar")
}

func TestWaitingForDNSEnds(t *testing.T) {
	w := setup(t)
	w.dnsAnswer = nil
	w.deploy(w.deployment(7, "cloud.example.de"))
	w.now = w.now.Add(8 * 24 * time.Hour)
	w.must(w.Run(w.ctx))
	l := w.linkOf(proxApps, 7)
	eq(t, "Zustand", l.State, Failed)
	contains(t, l.Message, "Nach 7 Tagen zeigt die Domain noch nicht hierher")
	eq(t, "Ereignisse", len(w.events("core.link.failed")), 1)

	w.deploy(w.deployment(8, "vault.example.de"))
	delete(w.hosts, 2)
	w.dnsAnswer = []string{"203.0.113.10"}
	w.must(w.Run(w.ctx))
	eq(t, "Meldung", w.linkOf(proxApps, 8).Message, "Der Proxy-Host wurde inzwischen gelöscht.")
}

func TestWithoutAPublicHostOnlyTheAppIsWatched(t *testing.T) {
	w := setup(t)
	d, no := w.deployment(7, ""), false
	d.Proxy = &no
	l := w.deploy(d)
	eq(t, "Hosts", len(w.hosts), 0)
	eq(t, "Monitore", w.monitors, 1)
	eq(t, "Zustand", l.State, Active)
	eq(t, "Meldung", l.Message, "Proxy-Eintrag beim Ausrollen abgewählt.")
	eq(t, "Domain", l.PublicDomain(), "")

	// nothing at all worked
	w.noMonitors = true
	l = w.deploy(Deployment{ID: 8, Name: "Vault", Target: "http://10.0.0.8"})
	eq(t, "Zustand", l.State, Failed)
	eq(t, "Meldung", l.Message, "Keine Domain angegeben: kein Proxy-Host. Monitore nicht angelegt: Zu viele Monitore")
}

func TestAnExistingHostStaysAndRemovalCleansUp(t *testing.T) {
	w := setup(t)
	w.hosts[1] = obj{"id": 1, "domains": []string{"cloud.example.de"}}
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	eq(t, "Host", l.HostID, 0)
	contains(t, l.Message, "gibt es schon einen Host")
	eq(t, "angelegt", len(w.sent("POST", "proxy", "")), 0)

	delete(w.hosts, 1)
	w.deploy(w.deployment(8, "vault.example.de"))
	w.must(w.Unlink(w.ctx, proxApps, 8))
	l = w.linkOf(proxApps, 8)
	eq(t, "Zustand", l.State, Removed)
	eq(t, "alles gelöscht", l.Message, "")
	eq(t, "übrig", len(w.hosts)+len(w.records), 0)
	eq(t, "gelöscht", len(w.sent("DELETE", "proxy", ""))+len(w.sent("DELETE", "dns", ""))+len(w.sent("DELETE", "uptime", "")), 4)
	eq(t, "Ereignis", w.events("core.link.removed")[0].Severity, events.Info)

	// what could not be deleted is said
	w.deploy(w.deployment(9, "mail.example.de"))
	for _, id := range []string{"proxy", "uptime", "dns"} {
		w.install(id, apps.Stopped)
	}
	w.must(w.Unlink(w.ctx, proxApps, 9))
	l = w.linkOf(proxApps, 9)
	for _, part := range []string{"Proxy-Host nicht gelöscht: PK95 Proxy läuft nicht.", "Monitor nicht gelöscht: PK95 Uptime läuft nicht.",
		"DNS-Eintrag mail.example.de nicht gelöscht: PK95 DNS läuft nicht."} {
		contains(t, l.Message, part)
	}
	w.must(w.Forget(w.ctx, l.ID))
	eq(t, "vergessen", w.linkOf(proxApps, 9).ID, 0)
	w.must(w.Forget(w.ctx, w.linkOf(proxApps, 7).ID))
	if w.linkOf(proxApps, 7).ID == 0 {
		t.Error("ein aktiver Eintrag wurde vergessen")
	}
}

func TestLocalRecordOfADeployment(t *testing.T) {
	w := setup(t)
	w.dnsAnswer = nil // the local record does not wait for public DNS
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	same(t, "Eintrag", w.sent("POST", "dns", "/api/records"), []obj{{"id": 1, "name": "cloud.example.de", "type": "A", "value": "192.168.10.50",
		"ttl": 300, "enabled": true, "managed_by": "core", "ptr": false}})
	eq(t, "gemerkt", l.RecordID, 1)
	eq(t, "Adresse", l.Answer, "192.168.10.50")
	eq(t, "Meldung", l.DNSMessage, "")
	w.must(w.Unlink(w.ctx, proxApps, 7))
	eq(t, "Einträge", len(w.records), 0)
	eq(t, "alte Schnittstelle", len(w.sent("DELETE", "dns", "/api/rewrites")), 0)

	w.set("automation_lan_ip", "fd00::50")
	w.deploy(w.deployment(8, "sechs.example.de"))
	eq[any](t, "IPv6", w.records[1]["type"], "AAAA")
}

func TestForeignRecordsStay(t *testing.T) {
	w := setup(t)
	w.records[5] = obj{"id": 5, "name": "cloud.example.de", "type": "A", "value": "192.168.1.5", "enabled": true, "managed_by": ""}
	w.records[6] = obj{"id": 6, "name": "cloud.example.de", "type": "TXT", "value": "v=spf1 -all", "enabled": true, "managed_by": ""}
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	eq(t, "Zustand", l.State, Active)
	eq(t, "Eintrag", l.RecordID, 0)
	contains(t, l.DNSMessage, "schon einen Eintrag (A → 192.168.1.5)")
	eq(t, "Schwere", w.events("core.link.active")[0].Severity, events.Warning)
	w.must(w.Unlink(w.ctx, proxApps, 7))
	eq(t, "Einträge", len(w.records), 2)

	// TXT does not stand in the way, a record of Core with another id does
	delete(w.records, 5)
	w.records[9] = obj{"id": 9, "name": "vault.example.de", "type": "CNAME", "value": "nas.home.lan", "enabled": true, "managed_by": "core"}
	l = w.deploy(w.deployment(8, "cloud.example.de"))
	eq[any](t, "Adresse", w.records[int(l.RecordID)]["value"], "192.168.10.50")
	l = w.deploy(w.deployment(9, "vault.example.de"))
	contains(t, l.DNSMessage, "schon einen Eintrag (CNAME → nas.home.lan)")
}

func TestRecordsFollowTheLANAddressUnlessTakenOver(t *testing.T) {
	w := setup(t)
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	delete(w.records, int(l.RecordID)) // deleted in PK95 DNS: comes back with the next address
	w.set("automation_lan_ip", "192.168.10.60")
	w.synced(1)
	l = w.linkOf(proxApps, 7)
	eq[any](t, "Adresse", w.records[int(l.RecordID)]["value"], "192.168.10.60")

	w.set("automation_lan_ip", "192.168.10.70")
	w.synced(1)
	eq(t, "geändert statt neu", len(w.sent("PUT", "dns", "/api/records/")), 1)
	eq(t, "Ereignisse", len(w.events("core.link.dns")), 2)
	w.synced(0)

	id := int(l.RecordID)
	w.records[id]["managed_by"], w.records[id]["value"] = "", "192.168.10.99"
	w.set("automation_lan_ip", "192.168.10.80")
	w.synced(0, "cloud.example.de")
	eq[any](t, "unverändert", w.records[id]["value"], "192.168.10.99")
	w.must(w.Unlink(w.ctx, proxApps, 7))
	eq(t, "bleibt", len(w.records), 1)
}

func TestRecordsFromDNS10AreClaimedAfterItsUpdate(t *testing.T) {
	w := setup(t)
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	id := int(l.RecordID)
	w.records[id]["managed_by"] = "" // PK95 DNS 1.1 took the rewrite over without a mark
	w.set("automation_lan_ip", "192.168.10.60")
	w.synced(1)
	eq[any](t, "Adresse", w.records[id]["value"], "192.168.10.60")
	eq[any](t, "Kennzeichen", w.records[id]["managed_by"], "core")
	w.records[id]["managed_by"] = ""
	w.must(w.Unlink(w.ctx, proxApps, 7))
	eq(t, "Einträge", len(w.records), 0)
}

func TestDNS10(t *testing.T) {
	w := setup(t)
	w.legacy = true
	w.rewrites[5] = obj{"id": 5, "domain": "Vault.example.de", "answer": "192.168.1.5", "enabled": true}
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	eq(t, "Eintrag", l.RecordID, 6)
	eq(t, "Meldung", l.DNSMessage, "")
	w.set("automation_lan_ip", "192.168.10.60")
	w.synced(1)
	eq[any](t, "Adresse", w.rewrites[6]["answer"], "192.168.10.60")
	contains(t, w.deploy(w.deployment(8, "vault.example.de")).DNSMessage, "schon einen lokalen Eintrag (→ 192.168.1.5)")
	w.must(w.Unlink(w.ctx, proxApps, 7))
	eq(t, "gelöscht", len(w.sent("DELETE", "dns", "/api/rewrites/6")), 1)
	eq(t, "Einträge", len(w.rewrites), 1)
	eq(t, "Meldung", w.linkOf(proxApps, 7).Message, "")
}

func TestTheRecordIsCaughtUpLater(t *testing.T) {
	w := setup(t)
	w.uninstall("dns")
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	eq(t, "Zustand", l.State, Active)
	contains(t, l.DNSMessage, "nicht installiert")

	w.install("dns", apps.Stopped)
	w.synced(0, "cloud.example.de")
	contains(t, w.linkOf(proxApps, 7).DNSMessage, "läuft gerade nicht")

	w.install("dns", apps.Running)
	w.dnsBroken = true
	w.synced(0, "cloud.example.de")
	contains(t, w.linkOf(proxApps, 7).DNSMessage, "nicht angelegt: Datenbank gesperrt")

	w.dnsBroken = false
	w.synced(1)
	l = w.linkOf(proxApps, 7)
	eq(t, "Meldung", l.DNSMessage, "")
	eq(t, "Ereignisse", len(w.events("core.link.dns")), 1)
	w.synced(0)

	w.set("automation_lan_ip", "192.168.10.60")
	w.must(w.Run(w.ctx))
	eq(t, "Adresse", w.linkOf(proxApps, 7).Answer, "192.168.10.60")
}

func TestLocalRecordsSwitchedOffOrWithoutHost(t *testing.T) {
	w := setup(t)
	w.set("automation_dns", false)
	l := w.deploy(w.deployment(7, "cloud.example.de"))
	if l.HostID == 0 || l.RecordID != 0 || l.DNSMessage != "" {
		t.Errorf("abgeschaltet: %+v", l)
	}
	w.set("automation_dns", true)
	d, no := w.deployment(9, "mail.example.de"), false
	d.Proxy = &no
	w.deploy(d)
	eq(t, "Einträge", len(w.records), 0)
}

func TestTheLANAddressIsDetected(t *testing.T) {
	w := setup(t)
	w.set("automation_lan_ip", "")
	w.route = "1.1.1.1 via 192.168.10.1 dev eth0  src 192.168.10.50 "
	address := func() string { ip, err := w.LANAddress(w.ctx); w.must(err); return ip }
	eq(t, "erkannt", address(), "192.168.10.50")
	same(t, "Befehl", w.helpers[0]["Cmd"], []string{"ip", "-4", "route", "get", "1.1.1.1"})
	eq[any](t, "Netz", w.helpers[0]["HostConfig"].(obj)["NetworkMode"], "host")
	address()
	eq(t, "gemerkt", len(w.helpers), 1)
	w.set("automation_lan_ip", "192.168.1.9")
	eq(t, "Einstellung gewinnt", address(), "192.168.1.9")

	w.set("automation_lan_ip", "")
	w.route, w.routeExit = "RTNETLINK answers: Network unreachable.", 2
	d := w.DetectLAN(w.ctx, true)
	eq(t, "Fehler", d.Error, "Keine Route ins Internet gefunden: RTNETLINK answers: Network unreachable.")
	eq(t, "unbekannt", address(), "")
	contains(t, w.deploy(w.deployment(7, "cloud.example.de")).DNSMessage, "Die LAN-IP des Proxy ist nicht bekannt")
	eq(t, "nicht sofort noch einmal", len(w.helpers), 2)
	w.now = w.now.Add(6 * time.Minute)
	address()
	eq(t, "später schon", len(w.helpers), 3)
}

func TestThePublicAddressIsAskedOutside(t *testing.T) {
	w := setup(t)
	w.set("automation_public_ip", "")
	ip, err := w.PublicAddress(w.ctx)
	w.must(err)
	eq(t, "Adresse", ip, "198.51.100.7")
}

// ---- PK95 Time ---------------------------------------------------------------------------------------

func (w *world) recordList() []string {
	var out []string
	for _, r := range sorted(w.records) {
		out = append(out, fmt.Sprintf("%v %v → %v [%v]", r["type"], r["name"], r["value"], r["managed_by"]))
	}
	return out
}

func (w *world) timeSync(state string) TimeDNS {
	w.t.Helper()
	r, err := w.SyncTimeDNS(w.ctx)
	w.must(err)
	eq(w.t, "Zustand", r.State, state)
	return r
}

func TestTimeRecordsAreCreatedMovedRenamedAndRemoved(t *testing.T) {
	w := setup(t)
	w.install("time", apps.Running)
	eq(t, "vorher", w.CheckTimeDNS(w.ctx).State, TimeMissing)
	eq(t, "nur geschaut", len(w.records), 0)
	w.timeSync(TimeOK)
	same(t, "Einträge", w.recordList(), []string{"A zeit.muster.internal → 192.0.2.123 [core]", "AAAA zeit.muster.internal → 2001:db8:5:1::123 [core]"})
	eq(t, "Ereignis", w.events("core.time.dns")[0].App, "time")
	same(t, "beim zweiten Mal nichts", w.timeSync(TimeOK).Changed, []string{})

	w.network["ipv4"] = "192.0.2.125"
	r := w.timeSync(TimeOK)
	_, text := r.Notice()
	eq(t, "Meldung", text, "In PK95 DNS geändert: A zeit.muster.internal → 192.0.2.125.")
	eq(t, "geändert", len(w.sent("PUT", "dns", "/api/records/1")), 1)

	w.network["dns_name"] = "ntp.muster.internal"
	w.timeSync(TimeOK)
	same(t, "umbenannt", w.recordList(), []string{"A ntp.muster.internal → 192.0.2.125 [core]", "AAAA ntp.muster.internal → 2001:db8:5:1::123 [core]"})

	w.network["ipv6"] = nil
	w.timeSync(TimeOK)
	same(t, "ohne IPv6", w.recordList(), []string{"A ntp.muster.internal → 192.0.2.125 [core]"})

	w.network["ipv4"] = ""
	w.timeSync(TimeNoName)
	eq(t, "Einträge", len(w.records), 0)
	var stored timeRecords
	_, err := w.store.State(w.ctx, timeSetting, &stored)
	w.must(err)
	eq(t, "vergessen", stored.Name, "")
}

func TestForeignTimeRecordsStayUntilHandedOver(t *testing.T) {
	w := setup(t)
	w.install("time", apps.Running)
	w.records[7] = obj{"id": 7, "name": "zeit.muster.internal", "type": "A", "value": "192.0.2.99", "ttl": 600, "ptr": true, "enabled": true, "managed_by": ""}
	r := w.timeSync(TimeConflict)
	eq(t, "übernehmbar", r.Records[0].Adoptable, true)
	same(t, "Einträge", w.recordList(), []string{"A zeit.muster.internal → 192.0.2.99 []", "AAAA zeit.muster.internal → 2001:db8:5:1::123 [core]"})
	_, open, err := w.SyncDNS(w.ctx)
	w.must(err)
	same(t, "offen", open, []string{"zeit.muster.internal"})

	r, err = w.AdoptTimeDNS(w.ctx)
	w.must(err)
	success, text := r.Notice()
	eq(t, "Erfolg", success, true)
	eq(t, "Meldung", text, "In PK95 DNS geändert: A zeit.muster.internal → 192.0.2.123.")
	same(t, "TTL und PTR bleiben", w.records[7], obj{"id": 7, "name": "zeit.muster.internal", "type": "A", "value": "192.0.2.123", "ttl": 600,
		"ptr": true, "enabled": true, "managed_by": "core"})
	eq(t, "danach", w.CheckTimeDNS(w.ctx).State, TimeOK)
}

func TestTimeRecordsWithCNAMEOrSwitchedOff(t *testing.T) {
	w := setup(t)
	w.install("time", apps.Running)
	w.set("automation_dns", false)
	w.timeSync(TimeOff)
	w.set("automation_dns", true)
	w.records[3] = obj{"id": 3, "name": "zeit.muster.internal", "type": "CNAME", "value": "ntp.muster.internal", "managed_by": ""}
	r := w.timeSync(TimeConflict)
	eq(t, "übernehmbar", r.Records[0].Adoptable, false)
	eq(t, "gefunden", r.Records[0].Found, "CNAME → ntp.muster.internal")
	eq(t, "Einträge", len(w.records), 1)
	w.legacy = true
	contains(t, w.timeSync(TimeError).Message, "Bitte PK95 DNS aktualisieren.")
	w.install("dns", apps.Stopped)
	w.timeSync(TimeDNSStopped)
	w.uninstall("dns")
	w.timeSync(TimeNoDNS)
}

func TestRemovingTimeRemovesOnlyCoresRecords(t *testing.T) {
	w := setup(t)
	w.install("time", apps.Running)
	w.timeSync(TimeOK)
	w.records[2]["managed_by"] = "" // taken over
	w.install("time", apps.Stopped)
	w.timeSync(TimeNotRunning)
	eq(t, "angehalten: bleibt", len(w.records), 2)
	w.uninstall("time")
	w.timeSync(TimeNotRunning)
	same(t, "Einträge", w.recordList(), []string{"AAAA zeit.muster.internal → 2001:db8:5:1::123 []"})
}

func TestTimeRecordsOf1x(t *testing.T) {
	w := setup(t)
	w.install("time", apps.Running)
	for _, raw := range []string{`{"name":"","ids":[]}`, `{"name":"zeit.muster.internal","ids":{"A":1,"AAAA":2}}`} {
		_, err := w.store.DB.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, timeSetting, raw)
		w.must(err)
		w.timeSync(TimeOK)
		eq(t, "Einträge", len(w.records), 2)
	}
	eq(t, "nichts doppelt", len(w.sent("POST", "dns", "/api/records")), 2)
}

// ---- PK95 AD -------------------------------------------------------------------------------------------

func TestANewDomainIsForwardedOnce(t *testing.T) {
	w := setup(t)
	w.install("ad", apps.Running)
	done := events.Event{App: "ad", Type: "ad.setup.done", Data: obj{"realm": "ad.example.com", "netbios_domain": "EXAMPLE", "dc": "dc1"}}
	w.install("dns", apps.Stopped)
	w.must(w.React(w.ctx, done))
	eq(t, "ohne DNS nichts", len(w.sent("PUT", "dns", "")), 0)

	w.install("dns", apps.Running)
	w.must(w.React(w.ctx, done))
	w.must(w.React(w.ctx, done))
	eq(t, "einmal", len(w.sent("PUT", "dns", "/api/settings")), 1)
	same(t, "Regeln", w.rules, []obj{{"domain": "fritz.box", "upstream": "192.168.178.1"}, {"domain": "ad.example.com", "upstream": "127.0.0.1:5353"}})

	w.rules = []any{obj{"domain": "AD.example.com.", "upstream": "192.168.1.10:5300"}}
	f, err := w.Forward(w.ctx, "ad.example.com", 5300, true)
	w.must(err)
	eq(t, "eine andere Regel bleibt", f.State, ForwardOther)
}

func TestARefusedForwardIsReported(t *testing.T) {
	w := setup(t)
	w.install("ad", apps.Running)
	w.adDown, w.rulesError = true, "Upstream nicht erlaubt."
	w.must(w.React(w.ctx, events.Event{App: "ad", Type: "ad.setup.done", Data: obj{"realm": "AD.example.com"}}))
	put := w.sent("PUT", "dns", "/api/settings")[0]["conditional"].([]any)
	same(t, "Bereich aus dem Ereignis", put[1], obj{"domain": "ad.example.com", "upstream": "127.0.0.1:5300"})
	e := w.events("core.dns_forward.failed")[0]
	eq(t, "App", e.App, "ad")
	contains(t, e.Body, "Upstream nicht erlaubt. Auf der Seite Domäne")
}

// TestLive asks the real services: PK95_LIVE=1 go test -run Live ./internal/automation
func TestLive(t *testing.T) {
	if os.Getenv("PK95_LIVE") == "" {
		t.Skip("nur mit PK95_LIVE=1")
	}
	w := setup(t)
	w.set("automation_public_ip", "")
	w.http.Transport = nil
	if ip, err := w.PublicAddress(w.ctx); ip == "" || err != nil {
		t.Error("öffentliche Adresse nicht erkannt", err)
	}
	if found, ok := w.resolve(w.ctx, "one.one.one.one"); !ok || !slices.Contains(found, "1.1.1.1") {
		t.Error("öffentliches DNS", found, ok)
	}
	if found, ok := w.resolve(w.ctx, "gibt-es-nicht.example.com"); !ok || len(found) != 0 {
		t.Error("unbekannte Domain", found, ok)
	}
}
