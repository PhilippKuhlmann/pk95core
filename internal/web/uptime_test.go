package web

import (
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
)

// withPages installs an app with these pages in its menu, "key Title", and says what it answers.
func withPages(t *testing.T, id, version string, answers step, pages ...string) *browser {
	t.Helper()
	b := signedInAt(t, noon)
	menu := list{}
	for _, p := range pages {
		key, label, _ := strings.Cut(p, " ")
		menu = append(menu, step{"key": key, "label": label, "icon": "list"})
	}
	manifest, err := json.Marshal(step{"id": id, "name": "PK95 " + names[id], "version": version, "protocol": 1, "menu": menu})
	if err != nil {
		t.Fatal(err)
	}
	b.install(id, apps.Running, map[string]any{"manifest": string(manifest), "version": version})
	b.answer(id, answers)
	return b
}

// page opens a page of an app.
func (b *browser) page(app, key string) *screen {
	b.t.Helper()
	return b.open("/apps/"+app+"/"+key, app+"."+key)
}

// fields are the fields of the page that hold an error.
func (p *screen) fields() map[string]any {
	p.b.t.Helper()
	var s struct {
		Memo struct {
			Errors map[string]any `json:"errors"`
		} `json:"memo"`
	}
	if err := json.Unmarshal([]byte(p.snapshot), &s); err != nil {
		s.Memo.Errors = nil // no error at all is an empty list
	}
	return s.Memo.Errors
}

func (p *screen) refuses(fields ...string) {
	p.b.t.Helper()
	have := p.fields()
	if len(have) != len(fields) {
		p.b.t.Errorf("Fehler an den Feldern %v statt %v", have, fields)
	}
	for _, f := range fields {
		if have[f] == nil {
			p.b.t.Errorf("kein Fehler am Feld %s: %v", f, have)
		}
	}
}

// same compares what an app got, as JSON.
func same(t *testing.T, got, want any) {
	t.Helper()
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("gesendet:\n%s\nerwartet:\n%s", a, b)
	}
}

func monitorAnswer(id, name, status, group string, more step) step {
	address := "https://" + strings.ToLower(name) + ".example"
	day, message := 100.0, "OK"
	if status == "down" {
		day, message = 87.5, "Verbindung abgelehnt"
	}
	m := step{"id": id, "name": name, "type": "http", "target": address, "group": group, "status": status, "statusSince": 1_762_600_000_000,
		"lastCheckAt": 1_762_600_000_000, "lastLatencyMs": 42, "lastMessage": message, "certExpiresAt": nil, "uptime24h": day,
		"beats":           list{step{"at": 1, "status": status, "latencyMs": 42, "message": nil}},
		"intervalSeconds": 60, "timeoutSeconds": 10, "retries": 1, "retryIntervalSeconds": 30,
		"config":     step{"type": "http", "url": address, "method": "GET", "acceptedStatus": "200-299", "followRedirects": true, "ignoreTlsErrors": false, "certWarnDays": 21},
		"channelIds": list{"c1"}, "pushUrl": nil, "uptime7d": 99.9, "uptime30d": 99.5, "avgLatency24hMs": 40.5}
	maps.Copy(m, more)
	return m
}

func uptimePages(t *testing.T, web step) *browser {
	m1, m2 := monitorAnswer("m1", "Webseite", "up", "Extern", web), monitorAnswer("m2", "NAS", "down", "", nil)
	return withPages(t, "uptime", "1.9.0", step{
		"/api/monitors": list{m2, m1}, "/api/monitors/m1": m1, "/api/monitors/m2": m2, "/api/status-pages": list{},
		"/api/monitors/m1/incidents": list{}, "/api/monitors/m2/incidents": list{step{"id": "i1", "startedAt": 1_762_600_000_000, "resolvedAt": nil, "cause": "Verbindung abgelehnt"},
			step{"id": "i0", "startedAt": 1_762_600_000_000, "resolvedAt": 1_762_600_000_000 + 3*time.Hour.Milliseconds(), "cause": "Zeitlimit"}},
	}, "monitors Monitore", "status-pages Statusseiten")
}

func TestMenuOffersThePagesOfAnApp(t *testing.T) {
	b := uptimePages(t, nil)
	_, body := b.get("/")
	if strings.Contains(body, `data-pk-remember="uptime" open`) {
		t.Error("die Gruppe ist auf dem Dashboard offen")
	}
	p := &screen{b: b, html: body}
	p.has(`data-app-menu="uptime"`, `"/apps/uptime/monitors"`, `"/apps/uptime/status-pages"`, `data-pk-remember="uptime"`)

	// the page opens at once with a skeleton, the group of the app is open and the page is marked
	b.asked("uptime")
	_, p.html = b.get("/apps/uptime/monitors")
	p.has(`data-pk-remember="uptime" open`, `aria-current="page"`, "<title>PK95 Core - Uptime - Monitore</title>")
	if asked := b.asked("uptime"); len(asked) > 0 {
		t.Errorf("die Seite wartet auf die App: %v", asked)
	}
}

func TestPagesAreLockedForUnknownVersions(t *testing.T) {
	b := uptimePages(t, nil)
	b.exec(`UPDATE installed_apps SET version = '99.0.0', manifest = replace(manifest, '1.9.0', '99.0.0') WHERE app_id = 'uptime'`)
	if res, _ := b.get("/apps/uptime/monitors"); res.StatusCode != 404 {
		t.Errorf("gesperrte App: %d", res.StatusCode)
	}
	b = uptimePages(t, nil)
	b.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'uptime'`)
	if res, _ := b.get("/apps/uptime/monitors"); res.StatusCode != 404 {
		t.Errorf("gestoppte App: %d", res.StatusCode)
	}
}

func TestMonitors(t *testing.T) {
	b := uptimePages(t, nil)
	p := b.page("uptime", "monitors")
	// monitors without a group come last
	p.shows("2 Monitore · 1 online · 1 offline", "Extern", "Online", "Webseite", "HTTP(S) · https://webseite.example", "100 %", "42 ms", "Offline", "NAS", "87,50 %")
	if want := "Bearer " + strings.Repeat("uptime", 8); b.apps.auth != want {
		t.Errorf("Token der App: %q", b.apps.auth)
	}
	// an older PK95 Uptime sends no sections of the day: the latest checks stand there
	p.has("h-5 w-1.5 rounded-sm bg-green")
	if strings.Contains(p.html, "data-bars24h") {
		t.Error("Balken ohne Daten")
	}
	p.set("search", " nas.EX").shows("1 Monitore · 0 online · 1 offline", "NAS")
	p.hides("Webseite")
	p.set("search", "nichts").shows("Kein Monitor passt zur Suche.")
	b.answer("uptime", step{"/api/monitors": 500})
	p.call("$refresh").shows("PK95 Uptime antwortet nicht", "unbekannt")
	p.hides("Kein Monitor passt")
}

func TestMonitorsShowTheDay(t *testing.T) {
	// 48 half hours: 4 without data, one with a warning, two failed in a row (one outage)
	var bars list
	for i := range 48 {
		up, warn, down := 30, 0, 0
		switch {
		case i < 4:
			up = 0
		case i == 10:
			up, warn = 28, 2
		case i == 20, i == 21:
			up, down = 20, 10
		}
		at := noon.Add(time.Duration(i-48)*30*time.Minute + 10*time.Minute)
		bars = append(bars, step{"at": at.UnixMilli(), "end": at.Add(30 * time.Minute).UnixMilli(), "up": up, "warn": warn, "down": down})
	}
	b := uptimePages(t, step{"bars24h": bars})
	b.now = noon
	p := b.page("uptime", "monitors")
	p.has(`aria-label="24 h: 98,5 % verfügbar, 1 Ausfall"`, "data-pk-tip=\"08.11. 12:40 bis jetzt\n30 OK\"", "data-pk-tip=\"07.11. 18:10 bis 18:40\n28 OK, 2 mit Warnung\"", "bis 23:40\n20 OK, 10 fehlgeschlagen\"")
	for part, want := range map[string]int{
		`data-bars24h`: 1, `class="h-5 w-1 shrink-0 rounded-sm `: 48, `w-1 shrink-0 rounded-sm bg-red`: 2, `w-1 shrink-0 rounded-sm bg-yellow`: 1,
		`w-1 shrink-0 rounded-sm bg-gray-bg`: 4, `class="h-5 w-1 shrink-0 rounded-sm [^"]*max-sm:hidden"`: 24,
	} {
		if got := len(regexp.MustCompile(part).FindAllString(p.html, -1)); got != want {
			t.Errorf("%s: %d statt %d", part, got, want)
		}
	}
}

func TestDetailsOfAMonitor(t *testing.T) {
	b := uptimePages(t, nil)
	p := b.page("uptime", "monitors").call("toggle", "m2")
	p.shows("Status seit", "08.11.2025", "Letzte Prüfung", "vor", "Verbindung abgelehnt", "24 h 87,50 % · 7 T 99,90 % · 30 T 99,50 %", "40.5 ms", "60 s, Zeitlimit 10 s, 1 Wiederholungen",
		"Letzte Vorfälle", "Verbindung abgelehnt – läuft noch", "Zeitlimit – behoben nach 3 Stunden")
	p.call("toggle", "m2").hides("Letzte Vorfälle")
	p.call("toggle", "m1").shows("Keine Vorfälle.")
}

func TestNewMonitor(t *testing.T) {
	b := uptimePages(t, nil)
	b.answer("uptime", step{"POST /api/monitors": step{"id": "m1"}})
	p := b.page("uptime", "monitors").call("create")
	p.shows("Neuer Monitor", "Erwartete Statuscodes")
	p.send(step{"form.name": " Shop ", "form.group": "Extern", "form.url": "https://shop.example", "form.intervalSeconds": "120", "form.retries": ""}, call("save"))
	p.notice("success", "Monitor angelegt.")
	p.refuses()
	p.shows("Letzte Vorfälle") // the new one is open
	p.hides("Neuer Monitor")
	same(t, b.apps.last("uptime POST /api/monitors"), step{"name": "Shop", "group": "Extern", "intervalSeconds": 120, "timeoutSeconds": 10, "retries": nil, "retryIntervalSeconds": 30,
		"channelIds": list{}, "config": step{"type": "http", "url": "https://shop.example", "method": "GET", "acceptedStatus": "200-299", "keyword": "", "keywordInverted": false,
			"followRedirects": true, "ignoreTlsErrors": false, "certWarnDays": 14}})
}

func TestEveryKindOfMonitor(t *testing.T) {
	b := uptimePages(t, nil)
	b.answer("uptime", step{"POST /api/monitors": step{"id": "m1"}})
	p := b.page("uptime", "monitors")
	for kind, want := range map[string]step{
		"tcp": {"host": "nas.lan", "port": 22}, "ping": {"host": "nas.lan"}, "certificate": {"host": "nas.lan", "port": 22, "warnDays": 14}, "push": {"graceSeconds": 60},
		"dns": {"host": "nas.lan", "recordType": "A", "expected": "", "resolver": ""},
	} {
		want["type"] = kind
		p.call("create").set("form.type", kind)
		p.send(step{"form.host": "nas.lan ", "form.port": "22"}, call("save"))
		same(t, b.apps.last("uptime POST /api/monitors")["config"], want)
	}
}

func TestMonitorErrorsStandAtTheirFields(t *testing.T) {
	b := uptimePages(t, nil)
	b.answer("uptime", step{"POST /api/monitors": refusal{400, step{"error": "Bitte die markierten Felder prüfen",
		"fields": step{"config.url": "Bitte eine gültige http- oder https-URL angeben", "name": "Bitte einen Namen angeben"}}}})
	p := b.page("uptime", "monitors").call("create").send(step{"form.url": "kaputt"}, call("save"))
	p.notice("error", "Bitte die markierten Felder prüfen")
	p.refuses("form.url", "form.name")
	p.shows("Neuer Monitor", "Bitte einen Namen angeben", "Bitte eine gültige http- oder https-URL angeben")
	p.call("cancel").refuses()
}

func TestEditingAMonitor(t *testing.T) {
	b := uptimePages(t, nil)
	b.answer("uptime", step{"PUT /api/monitors/m1": step{"id": "m1"}})
	p := b.page("uptime", "monitors").call("edit", "m1")
	p.shows("Monitor bearbeiten")
	p.send(step{"form.name": "Webseite neu"}, call("save")).notice("success", "Monitor gespeichert.")
	// what the form does not show stays: the channels of before
	same(t, b.apps.last("uptime PUT /api/monitors/m1"), step{"name": "Webseite neu", "group": "Extern", "intervalSeconds": 60, "timeoutSeconds": 10, "retries": 1, "retryIntervalSeconds": 30,
		"channelIds": list{"c1"}, "config": step{"type": "http", "url": "https://webseite.example", "method": "GET", "acceptedStatus": "200-299", "keyword": "", "keywordInverted": false,
			"followRedirects": true, "ignoreTlsErrors": false, "certWarnDays": 21}})

	p.call("edit", "weg").notice("error", "unbekannt")
	p.hides("Monitor bearbeiten")
	// without an open form there is nothing to save
	b.apps.sent = nil
	if p.call("save"); len(b.apps.sent) > 0 {
		t.Errorf("gesendet: %v", b.apps.sent)
	}
}

func TestMonitorButtons(t *testing.T) {
	b := uptimePages(t, nil)
	ok := step{"ok": true}
	b.answer("uptime", step{"POST /api/monitors/m1/pause": ok, "POST /api/monitors/m1/resume": ok, "POST /api/monitors/m1/check-now": ok, "DELETE /api/monitors/m2": ok})
	p := b.page("uptime", "monitors")
	p.call("pause", "m1").notice("success", "Monitor pausiert.")
	p.call("resume", "m1").notice("success", "Monitor läuft wieder.")
	p.call("checkNow", "m1").notice("success", "Prüfung ausgeführt.")
	p.call("toggle", "m2").call("delete", "m2").notice("success", "Monitor gelöscht.")
	p.hides("Letzte Vorfälle")
	p.call("pause", "m1/../m2").notice("error", "unbekannt") // ids cannot leave their place in the path
	if last := b.apps.sent[len(b.apps.sent)-1].what; last != "uptime POST /api/monitors/m1/../m2/pause" {
		t.Errorf("gesendet: %s", last)
	}
}

// ---- status pages ------------------------------------------------------------------------------

func statusPage(id, slug string, enabled bool) step {
	return step{"id": id, "slug": slug, "title": "Seite " + slug, "description": "", "enabled": enabled, "range": "30d",
		"monitors": list{step{"monitorId": "m1", "publicName": "Webseite", "group": ""}}}
}

func TestStatusPagesLinkToTheirAddress(t *testing.T) {
	b := uptimePages(t, nil)
	b.setting("uptime_public_url", "https://status.example.com")
	b.answer("uptime", step{"/api/status-pages": list{statusPage("p1", "familie", true), statusPage("p2", "intern", false)}})
	p := b.page("uptime", "status-pages")
	p.shows("Öffentliche Adresse der Statusseiten", "Noch nicht eingerichtet", "Seite familie", "/status/familie · 1 Monitore · 30 Tage", "Nicht öffentlich: In der Seite „Öffentlich erreichbar“ einschalten.")
	p.has(`href="https://status.example.com/status/familie"`, `target="_blank"`, `rel="noopener"`, `data-pk-tip="https://status.example.com/status/familie"`,
		`$kopieren("https://status.example.com/status/familie")`)
	if strings.Contains(p.html, `/status/intern"`) {
		t.Error("Link zu einer ausgeschalteten Seite")
	}

	b.setting("uptime_public_url", "")
	p = b.page("uptime", "status-pages")
	p.shows("Keine öffentliche Adresse eingerichtet")
	p.hides("Einrichten")
	if strings.Contains(p.html, `/status/familie"`) {
		t.Error("Link ohne Adresse")
	}
}

func TestStatusPagesNeedTheirPort(t *testing.T) {
	b := uptimePages(t, nil)
	b.setting("uptime_public_url", "https://status.example.com")
	b.page("uptime", "status-pages").hides("Erstelle Uptime einmal neu") // no container known

	b.docker.containers = map[string]string{"pk95-uptime": `{"Id":"u1","HostConfig":{"NetworkMode":"pk95"}}`}
	p := b.page("uptime", "status-pages")
	p.shows("Erstelle Uptime einmal neu")
	p.has(`href="/apps/uptime"`)

	b.docker.containers["pk95-uptime"] = `{"Id":"u1","HostConfig":{"PortBindings":{"3002/tcp":[{"HostPort":"3002"}]}}}`
	b.page("uptime", "status-pages").hides("Erstelle Uptime einmal neu")
}

func TestPublicAddressOfTheStatusPages(t *testing.T) {
	b := uptimePages(t, nil)
	b.setting("uptime_public_url", "https://status.example.com")
	p := b.page("uptime", "status-pages")
	if !strings.Contains(p.snapshot, `"publicUrl":"https://status.example.com"`) {
		t.Errorf("das Feld ist leer: %s", p.snapshot)
	}
	for _, bad := range []string{"ftp://status.example.de", "status.example.de", "https://", "https://status.example.de/?a=1"} {
		p.send(step{"publicUrl": bad}, call("savePublicUrl")).refuses("publicUrl")
	}
	p.send(step{"publicUrl": "https://status.example.de/"}, call("savePublicUrl")).refuses()
	p.notice("error", "Nicht eingerichtet: Ohne PK95 Proxy (oder mit abgeschalteter Automatik) gibt es keinen Proxy-Host.") // not there in this test
	p.shows("status.example.de → http://192.0.2.10:3002")
	var saved string
	if err := b.server.store.Setting(t.Context(), "uptime_public_url", &saved); err != nil || saved != "https://status.example.de" {
		t.Errorf("gespeichert: %q, %v", saved, err)
	}
	p.send(step{"publicUrl": " "}, call("savePublicUrl")).notice("success", "Keine öffentliche Adresse: Die Statusseiten sind nur intern.")
}

func TestNewStatusPage(t *testing.T) {
	b := uptimePages(t, nil)
	b.answer("uptime", step{"POST /api/status-pages": step{"id": "p1"}})
	p := b.page("uptime", "status-pages")
	p.shows("Noch keine Statusseite.")
	p.call("create").shows("Neue Statusseite", "NAS", "Webseite")
	p.set("form.monitors.m1.selected", true).has(`placeholder="Anzeigename"`)
	p.send(step{"form.title": "Homelab", "form.slug": "homelab", "form.monitors.m1.publicName": "Website", "form.monitors.m2.selected": true}, call("save"))
	p.notice("success", "Statusseite angelegt.")
	p.hides("Neue Statusseite")
	// in the order of PK95 Uptime
	same(t, b.apps.last("uptime POST /api/status-pages"), step{"title": "Homelab", "slug": "homelab", "description": "", "enabled": true, "range": "90d",
		"monitors": list{step{"monitorId": "m2", "publicName": "NAS", "group": ""}, step{"monitorId": "m1", "publicName": "Website", "group": "Extern"}}})
}

func TestEditingAStatusPage(t *testing.T) {
	b := uptimePages(t, nil)
	b.answer("uptime", step{"/api/status-pages": list{statusPage("p1", "familie", true)}, "/api/status-pages/p1": statusPage("p1", "familie", true), "DELETE /api/status-pages/p1": step{"ok": true},
		"PUT /api/status-pages/p1": refusal{422, step{"error": "Ungültig", "fields": step{"slug": "vergeben", "monitors.0.publicName": "zu lang"}}}})
	p := b.page("uptime", "status-pages").call("edit", "p1")
	p.shows("Statusseite bearbeiten")
	p.set("form.enabled", false).call("save").refuses("form.slug", "form.monitors")
	same(t, b.apps.last("uptime PUT /api/status-pages/p1"), step{"title": "Seite familie", "slug": "familie", "description": "", "enabled": false, "range": "30d",
		"monitors": list{step{"monitorId": "m1", "publicName": "Webseite", "group": ""}}})
	p.call("cancel").call("delete", "p1").notice("success", "Statusseite gelöscht.")
}
