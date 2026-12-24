package web

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/automation"
	"pk95core/internal/catalog"
	"pk95core/internal/certsync"
	"pk95core/internal/config"
	"pk95core/internal/demo"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/modules"
	"pk95core/internal/notify"
	"pk95core/internal/readonly"
	"pk95core/internal/registry"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

const locked = "In der Demo nicht möglich."

// demoCore is Core with PK95_DEMO=1: the sample data, every app running, and a visitor signed in.
func demoCore(t *testing.T) *browser {
	t.Helper()
	b := startWith(t, map[string]string{"PK95_DEMO": "1"}, func(t *testing.T, cfg *config.Config, st *store.Store, _ *engine, _ *appNet) (Services, *tasks.Queue) {
		list, err := catalog.Load(os.DirFS("../../catalog"), catalog.Options{BindRoot: cfg.BindRoot, HostAddress: cfg.HostAddress})
		if err != nil {
			t.Fatal(err)
		}
		network := demo.New(list)
		if err := network.Seed(context.Background(), st, cfg.DataDir); err != nil {
			t.Fatal(err)
		}
		q, log, engine := tasks.New(st), events.New(st), docker.New("", "v1.44", time.Minute, network)
		s := Services{Events: log, Certsync: certsync.New(cfg.DataDir, engine, "alpine:3.21")}
		s.Apps = apps.New(apps.Options{Config: cfg, Store: st, Catalog: list, Events: log, Tasks: q, Modules: apps.Modules, Docker: engine,
			Registry: registry.New(network), Transport: network})
		s.Notify = notify.New(st, log, q, s.Apps.NameOf, network)
		s.Automation = automation.New(automation.Options{Store: st, Apps: s.Apps, Events: log, Tasks: q, Docker: engine, Transport: network})
		return s, q
	})
	b.leads(b.login(demo.User, demo.Password), "/")
	return b
}

// data is everything a visitor could change.
func (b *browser) data() string {
	b.t.Helper()
	out := ""
	for _, table := range []string{"users", "passkeys", "settings", "installed_apps", "app_links", "notification_channels", "app_events", "backups", "jobs"} {
		rows, err := b.server.store.DB.Query("SELECT * FROM " + table)
		if err != nil {
			b.t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(columns))
			for i := range values {
				values[i] = new(any)
			}
			if err := rows.Scan(values...); err != nil {
				b.t.Fatal(err)
			}
			out += table
			for i := range values {
				if columns[i] != "remember_token" && columns[i] != "updated_at" || table != "users" { // signing in changes these
					out += fmt.Sprintf("|%v", *values[i].(*any))
				}
			}
			out += "\n"
		}
		rows.Close()
	}
	return out
}

// unchanged runs fn and makes sure nothing was stored.
func (b *browser) unchanged(fn func()) {
	b.t.Helper()
	before := b.data()
	fn()
	if b.data() != before {
		b.t.Error("ein Besucher hat etwas verändert")
	}
}

// ---- the lock ----------------------------------------------------------------------------------

var writeRoute = regexp.MustCompile(`(?:member|page)\("(POST|PUT|PATCH|DELETE) ([^"]+)"`)

func TestDemoRefusesEveryWriteRoute(t *testing.T) {
	b := demoCore(t)
	source, err := os.ReadFile("web.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := writeRoute.FindAllStringSubmatch(string(source), -1)
	if len(routes) < 10 {
		t.Fatal("nur", len(routes), "Routen gefunden")
	}
	_, page := b.get("/settings")
	token := csrf.FindStringSubmatch(page)[1]
	b.unchanged(func() {
		for _, m := range append(routes, []string{"", "GET", "/user/passkeys/options"}) {
			path := strings.ReplaceAll(m[2], "{id}", "1")
			if path == "/login" || path == "/logout" {
				continue
			}
			r, err := http.NewRequest(m[1], b.base+path, nil)
			if err == nil {
				r.Header.Set("Accept", "application/json")
				r.Header.Set("X-CSRF-TOKEN", token)
			}
			if res, body := b.do(r, err); res.StatusCode != http.StatusForbidden || strings.TrimSpace(body) != `{"error":"`+locked+`"}` {
				t.Errorf("%s %s: %d %s", m[1], path, res.StatusCode, body)
			}
		}
	})
}

func TestDemoKeepsThePassword(t *testing.T) {
	b := demoCore(t)
	_, page := b.get("/profile")
	form := url.Values{"_token": {csrf.FindStringSubmatch(page)[1]}, "current": {demo.Password}, "password": {"ein-neues-passwort"}, "password2": {"ein-neues-passwort"}}
	r, err := http.NewRequest(http.MethodPost, b.base+"/profile", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Referer", b.base+"/profile")
	res, _ := b.do(r, err)
	b.leads(res, "/profile")
	if _, page := b.get("/profile"); !strings.Contains(page, locked) {
		t.Error("die Seite nennt den Grund nicht")
	}
	b.clean()
	b.leads(b.login(demo.User, demo.Password), "/")
}

// screens are the places where the components of Core's own pages can be found.
var screens = map[string]string{
	"settings": "/settings", "dashboard": "/", "events": "/events", "notifications": "/notifications", "automation": "/automation",
	"updates": "/settings/updates", "apps": "/apps", "app": "/apps/dns",
}

func TestDemoLocksEveryActionOfCore(t *testing.T) {
	b := demoCore(t)
	actions := b.server.live.Actions()
	for name, list := range openActions {
		for _, a := range list {
			if !slices.Contains(actions[name], a) {
				t.Errorf("openActions nennt %s.%s, das gibt es nicht", name, a)
			}
		}
	}
	for name, list := range lockedActions {
		for _, a := range list {
			if !slices.Contains(actions[name], a) {
				t.Errorf("lockedActions nennt %s.%s, das gibt es nicht", name, a)
			}
		}
	}
	checked := 0
	b.unchanged(func() {
		for _, name := range slices.Sorted(maps.Keys(actions)) {
			if strings.Contains(name, ".") && !strings.HasPrefix(name, "dashboard.") {
				continue
			}
			for _, a := range actions[name] {
				if slices.Contains(openActions[name], a) {
					continue
				}
				if screens[name] == "" {
					t.Errorf("%s.%s: wo ist diese Seite? In screens eintragen.", name, a)
					continue
				}
				b.open(screens[name], name).call(a).notice("error", locked)
				checked++
			}
		}
	})
	if checked < 25 {
		t.Error("nur", checked, "Aktionen geprüft")
	}
}

func TestDemoSettingsSpringBack(t *testing.T) {
	b := demoCore(t)
	b.unchanged(func() {
		policy := func() string { return b.installed("dns").Policy }
		was := policy()
		other := "all"
		if was == other {
			other = "notify"
		}
		p := b.open("/settings/updates", "updates").set("policyOf.dns", other)
		p.notice("error", locked)
		p.want("policyOf.dns", was)
		p.set("corePolicy", "something").notice("error", locked)
		p = b.open("/apps/dns", "app").set("updatePolicy", other)
		p.notice("error", locked)
		p.want("updatePolicy", was)
		p.set("autoBackup", false).notice("error", locked)
		p.want("autoBackup", b.installed("dns").AutoBackup)
	})
}

func TestDemoPagesOfTheAppsShowTheRefusal(t *testing.T) {
	b := demoCore(t)
	b.unchanged(func() {
		for _, c := range []struct {
			app, page, action string
			args              []any
		}{
			{"proxy", "hosts", "toggle", []any{1}},
			{"proxy", "log", "hideClient", []any{"Firefox"}},
			{"uptime", "monitors", "pause", []any{"router"}},
			{"uptime", "status-pages", "savePublicUrl", nil},
			{"uptime", "status-pages", "setupPublic", nil},
			{"dns", "settings", "save", []any{"upstreams"}},
			{"proxapps", "updates", "checkAll", nil},
			{"proxapps", "deployment", "action", []any{"reboot"}},
		} {
			path := "/apps/" + c.app + "/" + c.page
			if c.page == "deployment" {
				path += "?id=1"
			}
			b.open(path, c.app+"."+c.page).call(c.action, c.args...).notice("error", locked)
		}
	})
}

func TestDemoLetsVisitorsLookAround(t *testing.T) {
	b := demoCore(t)
	for _, path := range screens {
		if _, page := b.get(path); !strings.Contains(page, "data-demo-banner") || !strings.Contains(page, "Speichern und Ändern ist gesperrt") {
			t.Errorf("%s: der Hinweis auf die Demo fehlt", path)
		}
	}
	p := b.open("/notifications", "notifications").call("create")
	p.want("editing", "new")
	if p.call("cancel"); len(p.effects) == 0 && p.status != http.StatusOK {
		t.Error("Abbrechen geht nicht")
	}
	for _, c := range []struct{ app, page, action, see string }{
		{"time", "sources", "test", "203.0.113.40"}, {"proxy", "hosts", "edit", "nextcloud.muster.example"},
	} {
		p := b.page(c.app, c.page).call(c.action, 1)
		p.sees(c.see)
		if notices := p.effects["dispatches"]; strings.Contains(fmt.Sprint(notices), "error") {
			t.Errorf("%s/%s: %v", c.app, c.page, notices)
		}
	}
}

func TestDemoVisitorsDoNotLockEachOtherOut(t *testing.T) {
	for _, c := range []struct {
		env   map[string]string
		other bool
	}{{map[string]string{"PK95_DEMO": "1"}, true}, {nil, false}} {
		env := map[string]string{"TRUSTED_PROXIES": "*"}
		maps.Copy(env, c.env)
		b := start(t, env)
		b.user(demo.User, demo.Password)
		login := func(ip, password string) bool {
			_, page := b.get("/login")
			form := url.Values{"_token": {csrf.FindStringSubmatch(page)[1]}, "username": {demo.User}, "password": {password}}
			r, err := http.NewRequest(http.MethodPost, b.base+"/login", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-Forwarded-For", ip)
			res, _ := b.do(r, err)
			return res.Header.Get("Location") == "/"
		}
		for range 10 {
			login("192.0.2.1", "falsch")
		}
		if login("192.0.2.1", demo.Password) {
			t.Error("nach zehn falschen Passwörtern kommt diese Adresse noch hinein")
		}
		if got := login("192.0.2.2", demo.Password); got != c.other {
			t.Errorf("andere Adresse mit %v: %v", c.env, got)
		}
	}
}

func TestDemoIsNamedOnTheSignInPage(t *testing.T) {
	b := demoCore(t)
	b.clean()
	if _, page := b.get("/login"); !strings.Contains(page, "data-demo-login") || !strings.Contains(page, `value="`+demo.Password+`"`) ||
		strings.Count(page, "autofocus") != 1 {
		t.Error("die Zugangsdaten der Demo fehlen")
	}
	b = start(t, nil)
	b.user("admin", "geheim-genug")
	if _, page := b.get("/login"); strings.Contains(page, "data-demo-login") || strings.Contains(page, demo.Password) {
		t.Error("außerhalb der Demo steht ein Hinweis auf sie")
	}
	if readonly.On(context.Background()) {
		t.Error("außerhalb der Demo ist etwas gesperrt")
	}
}

// ---- the pages ---------------------------------------------------------------------------------

// failures are what a page shows when an app could not answer.
var failures = []string{"Die App antwortet mit HTTP", "Nicht gefunden (Demo)", "App nicht erreichbar", "Die Antwort der App war nicht lesbar", locked}

// plain is the page as one reads it, plus its markup; names may break at their dots.
func (p *screen) plain() string {
	page := strings.ReplaceAll(p.html, "<wbr>", "")
	return visible(page) + "\n" + page
}

func (p *screen) sees(texts ...string) {
	p.b.t.Helper()
	page := p.plain()
	for _, want := range texts {
		if !strings.Contains(page, want) {
			p.b.t.Errorf("Es fehlt: %q", want)
		}
	}
}

func (p *screen) works() *screen {
	p.b.t.Helper()
	if p.status != http.StatusOK {
		p.b.t.Fatal("HTTP", p.status)
	}
	p.hides(failures...)
	return p
}

// sight is a page of the demo and what is on it; texts after "-" must not be there.
type sight struct {
	page  string // proxy/log?status=4xx
	texts []string
}

func (b *browser) look(list []sight) {
	for _, s := range list {
		b.t.Run(s.page, func(t *testing.T) {
			app, rest, _ := strings.Cut(s.page, "/")
			key, _, _ := strings.Cut(rest, "?")
			was := b.t
			b.t = t
			defer func() { b.t = was }()
			p := b.open("/apps/"+s.page, app+"."+key).works()
			page := p.plain()
			for _, text := range s.texts {
				no, not := strings.CutPrefix(text, "-")
				if not && strings.Contains(page, no) {
					t.Errorf("Zu viel: %q", no)
				} else if !not && !strings.Contains(page, text) {
					t.Errorf("Es fehlt: %q", text)
				}
			}
		})
	}
}

func TestDemoShowsEveryPageOfEveryApp(t *testing.T) {
	b := demoCore(t)
	list, err := b.server.Apps.WithPages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 8 {
		t.Error(len(list), "Apps laufen, es sind 8")
	}
	_, home := b.get("/")
	var all []sight
	for _, a := range list {
		if text := b.server.Apps.Locked(a); text != "" {
			t.Errorf("%s: %s", a.AppID, text)
		}
		pages := slices.Sorted(maps.Keys(b.server.modules.Pages[a.AppID]))
		menu := []string{}
		for _, m := range a.Manifest.Menu {
			menu = append(menu, m.Key)
		}
		for _, key := range pages {
			if !slices.Contains(menu, key) {
				t.Errorf("%s: das Menü nennt %s nicht", a.AppID, key)
			}
		}
		for _, key := range menu {
			if !slices.Contains(pages, key) && b.server.modules.Subs[a.AppID][key].Component == "" {
				t.Errorf("%s: die Seite %s fehlt", a.AppID, key)
			}
			if !strings.Contains(home, `href="`+modules.Link(a.AppID, key)+`"`) {
				t.Errorf("%s: %s fehlt im Menü", a.AppID, key)
			}
		}
		for _, key := range pages {
			all = append(all, sight{page: a.AppID + "/" + key})
		}
	}
	b.look(all)
	for _, a := range list {
		_, page := b.get("/apps/" + a.AppID)
		for _, no := range failures[:4] {
			if strings.Contains(page, no) {
				t.Errorf("Details von %s: %q", a.AppID, no)
			}
		}
		b.tile(a.AppID).works()
	}
}

func TestDemoCorePages(t *testing.T) {
	b := demoCore(t)
	b.open("/events", "events").sees("drucker-eg ist nicht erreichbar")
	b.open("/notifications", "notifications").sees("IT-Bereitschaft (Telegram)")
	b.open("/automation", "automation").sees("muster.example")
	b.open("/apps", "apps").sees("PK95 Proxy")
	_, page := b.get("/events")
	for _, link := range []string{"/apps/proxy/", "/apps/dns/"} {
		if !strings.Contains(page, link) {
			t.Error("das Menü nennt nicht", link)
		}
	}
	// the one problem of the proxy fits the certificate warning of the Uptime sample
	p := b.problems()
	p.sees("Zertifikat für wiki.muster.example läuft in 8 Tagen ab.", "Monitor „drucker-eg“ ist ausgefallen.", "Freigabe „Buchhaltung“: 93 % des Kontingents belegt.")
	p.hides("PK95 DNS")
}

// find asks an app as Core does, not a visitor, for the id of an entry of a list.
func (b *browser) find(app, path, field, value string) string {
	b.t.Helper()
	client, err := b.server.Apps.Client(b.installed(app))
	if err != nil {
		b.t.Fatal(err)
	}
	res, err := client.Get(context.Background(), path, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(res.Body, &v); err != nil {
		b.t.Fatal(err)
	}
	id := ""
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			if v[field] == value && id == "" {
				id = fmt.Sprint(v["id"])
			}
			for _, x := range v {
				walk(x)
			}
		}
	}
	if walk(v); id == "" {
		b.t.Fatalf("%s %s: kein Eintrag mit %s = %s", app, path, field, value)
	}
	return id
}

func TestDemoProxApps(t *testing.T) {
	b := demoCore(t)
	b.look([]sight{
		{"proxapps/dashboard", []string{"Erfolgreich ausgerollt", "Letzte Deployments", "medien", "CT 201", "Paperless-ngx", "-Noch keine Proxmox-Verbindung"}},
		{"proxapps/apps", []string{"Nextcloud", "Vaultwarden", "Gitea", "Home Assistant", "Jellyfin", "1× ausgerollt", "/icon/nextcloud"}},
		{"proxapps/deploy?app=nextcloud&from=1", []string{"Deployment #1", "PHP-Speicherlimit"}},
		{"proxapps/deployment?id=1", []string{"Nextcloud ist bereit", "Kalender, Kontakte, Talk", "Protokoll", "34.0.3", "Zurückgerollt"}},
		{"proxapps/deployment?id=8", []string{"medien", `aria-current="step"`, "Abbrechen"}},
		{"proxapps/deployment?id=7", []string{"Ausrollen fehlgeschlagen", "Container wurde automatisch entfernt."}},
		{"proxapps/deployment?id=6", []string{"Fortschritt beim Entfernen", "Container wurde auf Proxmox entfernt."}},
		{"proxapps/connections", []string{"Proxmox-Cluster Musterstadt", "https://192.168.10.2:8006", "pk95proxapps@pve!pk95", "1 laufend"}},
		{"proxapps/connection-form", nil},
		{"proxapps/profile-form?id=2", []string{"192.168.20.10 in VLAN 20 → VMID 20010"}},
		{"proxapps/profile-form", nil},
		{"proxapps/updates", []string{"Alle aktualisieren (2)", "nextcloud", "1.27.0", "12 Paket(e)", "automatisch"}},
		{"proxapps/settings", []string{"Deployer-Schlüssel", "proxapps-deployer", "Server-LAN", "DMZ (VLAN 20)", "192.168.10.50 – 192.168.10.99"}},
	})
	b.page("proxapps", "deployments").shows("Läuft gerade", "Jellyfin", "App installieren", "Schritt 7 von 8", "Aktive Apps", "Paperless-ngx", "Verlauf", "fotos", "pdf")
	p := b.page("proxapps", "deployments").set("status", "failed")
	p.shows("fotos")
	p.hides("paperless")
	p = b.page("proxapps", "apps").set("search", "medien")
	p.shows("Immich")
	p.hides("Vaultwarden")

	p = b.open("/apps/proxapps/deploy?app=immich", "proxapps.deploy").works()
	p.sees("Immich ausrollen", "Server-LAN", "local-zfs", "Proxmox-Cluster Musterstadt / pve2")
	p.want("v.ip", "192.168.10.57")
	p.set("v.profile_id", "2").works()
	p.want("v.ip", "192.168.20.10")
	p.want("v.vmid", "20010")
	b.unchanged(func() { p.call("submit").sees(locked) })
	b.open("/apps/proxapps/connection-form?id=1", "proxapps.connection-form").works().want("form.name", "Proxmox-Cluster Musterstadt")
	b.open("/apps/proxapps/deployment?id=1", "proxapps.deployment").call("toggleReveal").sees("Verbergen")

	for path, status := range map[string]int{"/apps/proxapps/icon/nextcloud": 200, "/apps/proxapps/icon/unbekannt": 404} {
		if res, _ := b.get(path); res.StatusCode != status || status == 200 && res.Header.Get("Content-Type") != "image/svg+xml" {
			t.Errorf("%s: %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
}

func TestDemoUptime(t *testing.T) {
	b := demoCore(t)
	b.look([]sight{
		{"uptime/monitors", []string{"13 Monitore · 11 online · 1 offline", "Nextcloud (nextcloud.muster.example)", "srv-dc01 (LDAP)", "drucker-eg", "Offline",
			"Warnung", "data-bars24h", "1 Ausfall"}},
		{"uptime/status-pages", []string{"Muster GmbH – Systemstatus", "/status/muster-gmbh", "IT intern", "5 Monitore"}},
	})
	b.page("uptime", "monitors").call("toggle", "paperless").sees("Letzte Vorfälle", "Statuscode 502, erwartet 200-399", "behoben nach 4 Minuten", "Zertifikat bis")
	b.page("uptime", "monitors").call("toggle", "drucker-eg").sees("Keine Antwort von 192.168.10.40", "läuft noch")
	p := b.page("uptime", "monitors").call("edit", "wiki")
	p.sees("Monitor bearbeiten")
	p.want("form.url", "https://wiki.muster.example/status")
	p = b.page("uptime", "monitors").set("search", "muster.example")
	p.sees("Vaultwarden (vault.muster.example)")
	p.hides("srv-file01 (SMB)")
	p = b.page("uptime", "status-pages").call("edit", "sp-muster")
	p.want("form.slug", "muster-gmbh")
	p.want("form.monitors.vault.publicName", "Passwort-Tresor")
}

func TestDemoTime(t *testing.T) {
	b := demoCore(t)
	b.look([]sight{
		{"time/overview", []string{"Synchron", "ptbtime1.ptb.de", "192.168.10.13", "2001:db8:4711:10::123", "Antwortet", "+0,412 ms", "data-clock-note"}},
		{"time/sources", []string{"PTB (amtliche Zeit Deutschlands)", "NTP-Pool Deutschland", "FRITZ!Box (Reserve)", "ptbtime1.ptb.de", "198.51.100.17", "noch keine Antwort"}},
		{"time/clients", []string{"pc-empfang.muster.internal", "srv-dc01.muster.internal", "-nb-koch.muster.internal"}},
		{"time/clients?stunden=720", []string{"nb-koch.muster.internal"}},
		{"time/clients?suche=drucker", []string{"drucker-eg.muster.internal", "-pc-empfang.muster.internal"}},
		{"time/client-setup", []string{"zeit.muster.internal", "192.168.10.13", "w32tm", "data-proxmox-warning", "data-dns"}},
		{"time/settings", []string{"192.168.10.13"}},
	})
	b.page("time", "overview").call("setRange", "7d").works().want("range", "7d")
	b.page("time", "sources").call("test", 1).sees("203.0.113.40")
	b.page("time", "sources").call("edit", 2).works().want("editing", "2")
	p := b.page("time", "settings")
	p.want("dnsName", "zeit.muster.internal")
	p.want("server.allow", "192.168.10.0/24\n2001:db8:4711::/48\nfe80::/10")
}

func TestDemoDyndns(t *testing.T) {
	b := demoCore(t)
	b.look([]sight{
		{"dyndns/overview", []string{"198.51.100.24", "2001:db8:4711:10:be24:11ff:fe4a:1c05", "2001:db8:4711:10::/64", "Quelle: FRITZ!Box", "von 6 aktuell",
			"1 Ausgeschaltet", "home.muster.example", "-data-warnings"}},
		{"dyndns/entries", []string{"home.muster.example", "vpn.muster.example", "nas.muster.example", "pk95.muster.example", "muster-gmbh.dedyn.io",
			"2001:db8:4711:10:5054:ff:fe3c:a160", "Cloudflare (muster.example)"}},
		{"dyndns/entries?state=disabled", []string{"muster-vpn.duckdns.org", "-home.muster.example"}},
		{"dyndns/entries?konto=2", []string{"muster-gmbh.dedyn.io", "-vpn.muster.example"}},
		{"dyndns/accounts", []string{"Cloudflare (muster.example)", "deSEC Ausweichname", "DuckDNS (alt)"}},
		{"dyndns/history", []string{"Neue IPv4-Adresse.", "198.51.100.24", "Aktualisiert."}},
		{"dyndns/history?ergebnis=error", []string{"Störung beim Anbieter (HTTP 502).", "-Neue IPv4-Adresse."}},
		{"dyndns/history?eintrag=3&art=update", []string{"Unverändert (der Anbieter hatte die Adresse schon)."}},
		{"dyndns/settings", []string{"Automatisch (Standardroute: eth0)", "2001:db8:4711:10:be24:11ff:fe4a:1c05/64"}},
	})
	b.page("dyndns", "overview").call("detect").works().sees("Antworten der Quellen", "Webdienst api.ipify.org", "Schnittstelle eth0")
	p := b.page("dyndns", "entries").call("edit", 3).works()
	p.sees("2001:db8:4711:10:211:32ff:fe7b:4c20")
	p.want("form.hostname", "nas.muster.example")
	p = b.page("dyndns", "accounts").call("test", 1, "Cloudflare (muster.example)").works()
	p.sees("Token gültig, 1 Zone sichtbar (muster.example).")
	b.page("dyndns", "settings").call("testFritzbox").works()
	p = b.page("dyndns", "history")
	n := strings.Count(p.html, "<tr")
	if p.call("more").works(); strings.Count(p.html, "<tr") <= n {
		t.Error("„Mehr laden“ bringt nichts")
	}
}

func TestDemoFile(t *testing.T) {
	b := demoCore(t)
	b.look([]sight{
		{"file/server", []string{"srv-file01.ad.muster.example", "192.168.10.12", "Vertrauensstellung in Ordnung", "Speicherplatz", "frei von 2,0 TB",
			"Vorgängerversionen", "Freigabe „Buchhaltung“: 93 % des Kontingents belegt.", "macOS-Unterstützung", "-Einrichtungsassistent", "-Der Beitritt ist nicht gestartet"}},
		{"file/shares", []string{`data-share="Allgemein"`, `data-share="Buchhaltung"`, `data-share="Vertrieb"`, `data-share="Technik"`, `data-share="Scans"`,
			`data-share="Home"`, `\\srv-file01.ad.muster.example\Buchhaltung`, "Buchhaltung: Ändern, Geschäftsführung: Lesen", "Kontingent fast voll", "93,1 GB"}},
		{"file/sessions", []string{`MUSTER\l.fischer`, "PC-BUCHHALTUNG1", "MAC-BECKER", "Grundriss_EG_rev3.dwg", "Bilanz_2025_Entwurf.xlsx"}},
		{"file/sessions?freigabe=Vertrieb", []string{"ANG-2026-0412_Stadtwerke_Musterstadt.docx", "-Bilanz_2025_Entwurf.xlsx"}},
	})
	p := b.page("file", "shares").call("edit", "Technik").works()
	p.sees(`MUSTER\Domain Admins`)
	p.hides("Unbekannt (S-1-5-21")
	p.want("form.description", "CAD-Zeichnungen, Projektordner und Prüfprotokolle")
	p.call("cancel").call("openSnapshots", "Technik").works()
	p.sees("Vorgängerversionen von Technik", "von Hand", "wöchentlich")
	p.hides("Noch keine Vorgängerversionen.")
}

func TestDemoDNS(t *testing.T) {
	b := demoCore(t)
	b.look([]sight{
		{"dns/overview", []string{"Schutz aktiv", "PK95 DNS 1.4.0", "outlook.office365.com", "self.events.data.microsoft.com", "mac-becker.fritz.box", "PC-EMPFANG",
			"Häufigste Länder blockiert", "Land blockiert", "https://dns.quad9.net/dns-query"}},
		{"dns/overview?hours=168", []string{"Anfragen im Zeitverlauf", "nb-schmidt.fritz.box"}},
		{"dns/overview?hours=720", []string{"Anfragen im Zeitverlauf", "nb-schmidt.fritz.box"}},
		{"dns/log", []string{"Mehr laden", "fritz.box"}},
		{"dns/log?status=blocked", []string{"Blockiert", "0.0.0.0"}},
		{"dns/log?status=country", []string{"Länderfilter"}},
		{"dns/log?client=192.168.10.101", []string{"nb-schmidt.fritz.box", "-pc-technik1.fritz.box"}},
		{"dns/log?search=nextcloud.muster.example", []string{"Eigener Eintrag", "192.168.10.5"}},
		{"dns/log?status=rewritten", []string{"Eigener Eintrag"}},
		{"dns/log?status=failed", []string{"Abgelehnt"}},
		{"dns/lists", []string{"HaGeZi Multi Normal", "248.316", "HaGeZi Allowlist Referral"}},
		{"dns/rules", []string{"12 Regeln aktiv"}},
		{"dns/records", []string{"muster.internal", "von Core", "ad.muster.example", "1:5300"}},
		{"dns/records?zone=1", []string{"drucker-og.muster.internal", "-vault.muster.example"}},
		{"dns/records?zone=0", []string{"vault.muster.example"}},
		{"dns/records?type=CNAME", []string{"drucker.muster.internal"}},
		{"dns/services", []string{"TikTok", "KI-Dienste", "8 Dienste ausgewählt"}},
		{"dns/clients", []string{"PC-EMPFANG", "Proxmox-Hosts", "drucker-eg.fritz.box"}},
		{"dns/settings", []string{"https://cloudflare-dns.com/dns-query"}},
		{"dns/countries", []string{"Deutschland", "China", "blockiert"}},
		{"dns/countries?hours=168&geblockt=1", []string{"Russland"}},
	})
	b.page("dns", "lists").call("create", "block").works().sees("StevenBlack Unified Hosts")
	b.page("dns", "clients").call("edit", 1).works().sees("Client bearbeiten")
	b.page("dns", "settings").call("test").works().sees(" ms")
	for name, want := range map[string]string{"googleads.g.doubleclick.net": "AdGuard DNS filter", "nextcloud.muster.example": "Eigener Eintrag"} {
		b.page("dns", "rules").set("check.name", name).call("runCheck").works().sees(want)
	}
}

func TestDemoProxy(t *testing.T) {
	b := demoCore(t)
	list := []sight{
		{"proxy/overview?range=24h&host=paperless.muster.example&hide_bots=1", []string{"paperless.muster.example", "/api/documents/"}},
		{"proxy/log", []string{"muster.example", "192.168.10."}},
		{"proxy/log?host=vault.muster.example", []string{"vault.muster.example", "-wiki.muster.example/"}},
		{"proxy/log?status=4xx", []string{"404"}},
		{"proxy/log?country=DE&hide_bots=1", []string{"DE"}},
		{"proxy/hosts", []string{"nextcloud.muster.example", "192.168.10.51", "home.muster.example", "cloud.muster.example", "crm.muster.example"}},
		{"proxy/hosts?q=wiki", []string{"wiki.muster.example", "-vault.muster.example"}},
		{"proxy/views", []string{"nextcloud.muster.example", "wiki.muster.example"}},
		{"proxy/views?days=30&metric=visitors", []string{"status.muster.example"}},
		{"proxy/health", []string{"paperless.muster.example", "192.168.10.55"}},
		{"proxy/streams", []string{"Gitea SSH", "Nextcloud Talk (TURN)", "Fernwartung Buchhaltung"}},
		{"proxy/access-lists", []string{"IT-Admins", "Buchhaltung", "192.168.10.0/24"}},
		{"proxy/certificates", []string{"nextcloud.muster.example", "Firmen-CA intern", "pve1.muster.example"}},
		{"proxy/security", []string{"203.0.113.77", "vault.muster.example"}},
		{"proxy/waf", []string{"949110", "4.25.0"}},
		{"proxy/waf?tab=uebersicht&days=30", []string{"930130"}},
		{"proxy/waf?tab=protokoll&days=7", []string{"muster.example", "203.0.113."}},
		{"proxy/waf?tab=protokoll&days=7&action=block&host=1", []string{"nextcloud.muster.example"}},
		{"proxy/waf?tab=ausnahmen", []string{"Volltextsuche in Paperless", "BookStack-Editor speichert HTML"}},
		{"proxy/waf?tab=einstellungen", []string{"Zentrale Einstellungen", "Modus für neue Hosts"}},
		{"proxy/updates", []string{"v2.11.4", "4.25.0"}},
		{"proxy/settings", []string{"Gespeicherte Zugriffe", "Läuft"}},
	}
	for _, r := range []string{"1h", "24h", "7d", "30d"} {
		list = append(list, sight{"proxy/overview?range=" + r, []string{"nextcloud.muster.example", "Uptime-Monitor", "DE"}})
	}
	b.look(list)
	b.page("proxy", "views").call("showVisitors", "wiki.muster.example", time.Now().AddDate(0, 0, -1).Format("2006-01-02")).works().sees("192.168.10.")
	b.page("proxy", "error-pages").want("pages.unavailable.title", "Dienst kurz nicht verfügbar")
	b.page("proxy", "settings").want("acmeEmail", "it@muster.example")
}

func TestDemoAD(t *testing.T) {
	b := demoCore(t)
	ou := func(name string) string { return b.find("ad", "/api/ous", "name", name) }
	gpo := func(name string) string { return b.find("ad", "/api/gpos", "name", name) }
	group := func(name string) string { return b.find("ad", "/api/groups", "name", name) }
	b.look([]sight{
		{"ad/domain", []string{"ad.muster.example", "srv-dc01.ad.muster.example", "192.168.10.10", "NetBIOS MUSTER", "33 Benutzer", "13 Computer",
			"12 Gruppenrichtlinien", "synchron mit de.pool.ntp.org", "ptbtime1.ptb.de", "Ohne Fehler", "-data-ntp-warning", "-data-idmap-warning"}},
		{"ad/users", []string{"Anna Schmidt", "Jonas Weber", "Lea Fischer", "Thomas Becker", "Julia Schäfer", "Felix Neumann", "Administrator",
			"Scanner Drucker EG", "-krbtgt"}},
		{"ad/users?q=weber", []string{"Jonas Weber", "-Anna Schmidt"}},
		{"ad/users?ou=" + ou("Benutzer"), []string{"Sabine Wagner", "-Built-in account for guest access"}},
		{"ad/groups", []string{"Alle Mitarbeiter", "Geschäftsführung", "IT-Admins", "Domain Admins", "Remote Desktop Users"}},
		{"ad/groups?ou=" + ou("Gruppen"), []string{"Buchhaltung", "-Enterprise Admins"}},
		{"ad/groups?scope=universal", []string{"Enterprise Admins", "-Vertrieb"}},
		{"ad/computers", []string{"PC-EMPFANG", "PC-BUCHHALTUNG2", "NB-WEBER", "MAC-BECKER", "SRV-DC01", "SRV-FILE01", "Windows 11 Pro"}},
		{"ad/computers?ou=" + ou("Computer"), []string{"NB-KOCH", "PC-TECHNIK1", "-SRV-FILE01"}},
		{"ad/ous", []string{"Benutzer", "Arbeitsplätze", "Notebooks", "Gruppen", "Server", "Domain Controllers"}},
		{"ad/gpo", []string{"Laufwerke Vertrieb", "Drucker EG", "Kennwortrichtlinie", "Basisschutz Clients", "Default Domain Policy"}},
		{"ad/gpo?target=" + ou("Benutzer"), []string{"Netzlaufwerke", "Desktop und Verknüpfungen"}},
		{"ad/dns", []string{"srv-dc01.ad.muster.example", "srv-file01.ad.muster.example", "192.168.10.12", "pc-empfang.ad.muster.example", "_ldap._tcp.ad.muster.example"}},
		{"ad/dns?zone=_msdcs.ad.muster.example", []string{"gc._msdcs.ad.muster.example"}},
		{"ad/dns?type=CNAME", []string{"intranet.ad.muster.example", "-pc-empfang.ad.muster.example"}},
		{"ad/scripts", []string{"logon.bat", "signatur.ps1", "inventar.ps1", `\\ad.muster.example\NETLOGON`}},
	})
	p := b.page("ad", "domain")
	p.want("policy.min_length", "10")
	p.want("policy.lockout_threshold", "5")

	jonas := b.find("ad", "/api/users", "username", "j.weber")
	p = b.page("ad", "users").call("edit", jonas).works()
	p.sees("S-1-5-21-", "-1114")
	p.want("editing", jonas)
	p.want("form.username", "j.weber")
	p.want("form.group_ids", list{group("Vertrieb")})
	b.page("ad", "groups").call("edit", group("Vertrieb")).works().sees("Sabine Wagner", "Jonas Weber")
	b.page("ad", "computers").call("edit", b.find("ad", "/api/computers", "name", "NB-WEBER")).works().sees("nb-weber.ad.muster.example")
	b.page("ad", "ous").call("inheritance", ou("Notebooks")).works().sees("Energie Notebooks", "Basisschutz Clients", "Kennwortrichtlinie", "Default Domain Policy")
	b.page("ad", "ous").call("edit", ou("Server")).works().want("form.block_inheritance", true)
	b.page("ad", "scripts").call("edit", "logon.bat").works().want("form.name", "logon.bat")

	p = b.page("ad", "gpo")
	for _, c := range [][]string{
		{"Laufwerke Vertrieb", "user", `\\srv-file01\Vertrieb`, "Preislisten", "Mitglieder von Vertrieb"},
		{"Drucker EG", "", `\\srv-file01\Drucker-EG`, "Alle außer Mitgliedern von Technik"},
		{"Desktop und Verknüpfungen", "", "https://wiki.muster.example", "Passwort-Tresor"},
		{"Basisschutz Clients", "computer", "Windows-Firewall einschalten", "IT-Admins"},
	} {
		p.call("openSettings", gpo(c[0])).works().sees(c[2:]...)
		if c[1] != "" {
			p.want("settingsTab", c[1])
		}
	}
	p = b.open(`/apps/ad/gpo?laufwerk=`+url.QueryEscape(`\\srv-file01.ad.muster.example\Technik`), "ad.gpo").call("openSettings", gpo("Netzlaufwerke")).works()
	b.unchanged(func() { p.set("gpp.drives.4.letter", "X").call("saveSettings").notice("error", locked) })
}
