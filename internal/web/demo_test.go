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
			{"proxapps", "deployment", "start", nil},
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
	if _, page := b.get("/login"); !strings.Contains(page, "Demo-Modus") || !strings.Contains(page, demo.Password) {
		t.Error("die Zugangsdaten der Demo fehlen")
	}
	b = start(t, nil)
	b.user("admin", "geheim-genug")
	if _, page := b.get("/login"); strings.Contains(page, "Demo-Modus") {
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
		if slices.Sort(menu); !slices.Equal(menu, pages) {
			t.Errorf("%s: das Menü nennt %v, Seiten sind %v", a.AppID, menu, pages)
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

// asks is a request to an app as Core sends it, not a visitor.
func (b *browser) asks(app, path string) any {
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
	return v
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
