package web

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/events"
	"pk95core/internal/store"
)

// engine is a Docker that does what it is told; calls are the changes it was asked for.
type engine struct {
	mu    sync.Mutex
	down  bool
	log   string
	calls []string

	containers map[string]string // name → answer to "inspect"

	helpers []helperRun // the short-lived containers Core has started
	exit    int         // how they end, log is what they write
}

type helperRun struct {
	Cmd        []string
	HostConfig struct{ Mounts []step }
}

func (e *engine) RoundTrip(r *http.Request) (*http.Response, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return noNetwork{}.RoundTrip(r)
	}
	status, body, path := http.StatusNotFound, `{"message":"No such object"}`, r.URL.Path
	_, name, _ := strings.Cut(path, "/containers/")
	container := e.containers[strings.TrimSuffix(name, "/json")]
	switch {
	case strings.HasSuffix(path, "/containers/create"):
		var run helperRun
		if err := json.NewDecoder(r.Body).Decode(&run); err != nil {
			return nil, err
		}
		e.helpers = append(e.helpers, run)
		status, body = 201, `{"Id":"helper"}`
	case strings.HasSuffix(path, "/containers/helper/wait"):
		status, body = 200, fmt.Sprintf(`{"StatusCode":%d}`, e.exit)
	case strings.Contains(path, "/images/alpine"):
		status, body = 200, `{"Id":"sha256:alpine"}`
	case strings.HasSuffix(path, "/_ping"):
		status, body = 200, "OK"
	case strings.HasSuffix(path, "/logs"):
		status, body = 200, "\x02\x00\x00\x00"+string(binary.BigEndian.AppendUint32(nil, uint32(len(e.log))))+e.log
	case r.Method == http.MethodGet && container != "":
		status, body = 200, container
	case r.Method != http.MethodGet:
		status, body = 204, ""
		e.calls = append(e.calls, r.Method+" "+path)
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// screen is a live page the way the browser holds it.
type screen struct {
	b        *browser
	token    string
	snapshot string
	html     string
	effects  map[string]any
	status   int
}

var snapshots = regexp.MustCompile(`wire:snapshot="([^"]*)"`)

// open loads a page and finds its component, not the one of the sidebar. Deferred ones load at once.
func (b *browser) open(path, name string) *screen {
	b.t.Helper()
	res, body := b.get(path)
	if res.StatusCode != 200 {
		b.t.Fatalf("%s: %d", path, res.StatusCode)
	}
	p := &screen{b: b, token: csrf.FindStringSubmatch(body)[1], html: body}
	for _, m := range snapshots.FindAllStringSubmatch(body, -1) {
		if s := html.UnescapeString(m[1]); strings.Contains(s, `"name":"`+name+`"`) {
			p.snapshot = s
		}
	}
	if p.snapshot == "" {
		b.t.Fatalf("%s enthält %s nicht", path, name)
	}
	if strings.Contains(p.snapshot, `"lazyLoaded":false`) {
		p.call("__lazyLoad", "")
	}
	return p
}

type step = map[string]any

func (p *screen) send(updates step, calls ...step) *screen {
	p.b.t.Helper()
	if calls == nil {
		calls = []step{}
	}
	body, err := json.Marshal(step{"_token": p.token, "components": []any{step{"snapshot": p.snapshot, "updates": updates, "calls": calls}}})
	if err != nil {
		p.b.t.Fatal(err)
	}
	r, err := http.NewRequest("POST", p.b.base+p.b.prefix+"/update", strings.NewReader(string(body)))
	if err == nil {
		r.Header.Set("X-Livewire", "1")
		r.Header.Set("Content-Type", "application/json")
	}
	res, answer := p.b.do(r, err)
	p.status, p.effects = res.StatusCode, nil
	if res.StatusCode != 200 {
		return p
	}
	var out struct {
		Components []struct {
			Snapshot string         `json:"snapshot"`
			Effects  map[string]any `json:"effects"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(answer), &out); err != nil || len(out.Components) != 1 {
		p.b.t.Fatalf("%v: %s", err, answer)
	}
	p.snapshot, p.effects = out.Components[0].Snapshot, out.Components[0].Effects
	if h, ok := p.effects["html"].(string); ok {
		p.html = h
	}
	return p
}

func (p *screen) set(field string, value any) *screen {
	p.b.t.Helper()
	return p.send(step{field: value})
}

func call(method string, params ...any) step {
	if params == nil {
		params = []any{}
	}
	return step{"method": method, "params": params}
}

func (p *screen) call(method string, params ...any) *screen {
	p.b.t.Helper()
	return p.send(step{}, call(method, params...))
}

// shows compares with the text a person sees, in this order.
func (p *screen) shows(texts ...string) {
	p.b.t.Helper()
	seen := visible(p.html)
	for _, want := range texts {
		i := strings.Index(seen, want)
		if i < 0 {
			p.b.t.Errorf("Es fehlt (in dieser Reihenfolge): %q", want)
			continue
		}
		seen = seen[i:]
	}
}

func (p *screen) hides(texts ...string) {
	p.b.t.Helper()
	for _, no := range texts {
		if strings.Contains(visible(p.html), no) {
			p.b.t.Errorf("Zu viel: %q", no)
		}
	}
}

// has looks at the markup.
func (p *screen) has(parts ...string) {
	p.b.t.Helper()
	for _, want := range parts {
		if !strings.Contains(html.UnescapeString(p.html), want) {
			p.b.t.Errorf("Im Quelltext fehlt %q", want)
		}
	}
}

func (p *screen) notice(kind, text string) {
	p.b.t.Helper()
	list, _ := p.effects["dispatches"].([]any)
	for _, d := range list {
		d := d.(map[string]any)
		if v, _ := d["params"].(map[string]any); d["name"] == "notice" && v["kind"] == kind && (text == "" || v["text"] == text) {
			return
		}
	}
	p.b.t.Errorf("Meldung %q fehlt: %v", text, list)
}

var (
	tags = regexp.MustCompile(`<[^>]*>`)
	gaps = regexp.MustCompile(`\s+`)
)

// visible is the text of a page. A <wbr> is no gap, only a place to wrap.
func visible(page string) string {
	page = strings.ReplaceAll(page, "<wbr>", "")
	return gaps.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(page, " ")), " ")
}

// logged is what the program wrote into its log during all tests.
var logged = func() *protocol {
	p := &protocol{}
	slog.SetDefault(slog.New(slog.NewTextHandler(p, &slog.HandlerOptions{Level: slog.LevelDebug})))
	return p
}()

type protocol struct {
	sync.Mutex
	text bytes.Buffer
}

func (p *protocol) Write(b []byte) (int, error) {
	p.Lock()
	defer p.Unlock()
	os.Stderr.Write(b)
	return p.text.Write(b)
}

func (p *protocol) String() string {
	p.Lock()
	defer p.Unlock()
	return p.text.String()
}

// forgets checks that a secret stays nowhere: in the pages with their state, in the log or in the database.
func (b *browser) forgets(secret string, pages ...*screen) {
	b.t.Helper()
	clean := func(where, text string) {
		b.t.Helper()
		if strings.Contains(text, secret) {
			b.t.Errorf("das Geheimnis steht in %s", where)
		}
	}
	for _, p := range pages {
		clean("der Seite", p.html+p.snapshot+fmt.Sprint(p.effects))
	}
	clean("dem Protokoll", logged.String())
	table := func(query string) (out [][]any) {
		b.t.Helper()
		rows, err := b.server.store.DB.Query(query)
		if err != nil {
			b.t.Fatal(err)
		}
		defer rows.Close()
		columns, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(columns))
			for i := range values {
				values[i] = new(any)
			}
			rows.Scan(values...)
			out = append(out, values)
		}
		return out
	}
	for _, name := range table(`SELECT name FROM sqlite_master WHERE type = 'table'`) {
		where := fmt.Sprintf("%s", *name[0].(*any))
		for _, row := range table(`SELECT * FROM "` + where + `"`) {
			for _, v := range row {
				clean("der Tabelle "+where, fmt.Sprintf("%s", *v.(*any)))
			}
		}
	}
}

// card returns the markup of one app on the page "Apps".
func (p *screen) card(id string) *screen {
	p.b.t.Helper()
	_, rest, ok := strings.Cut(p.html, `data-app-card="`+id+`"`)
	if !ok {
		p.b.t.Fatalf("keine Karte für %s", id)
	}
	rest, _, _ = strings.Cut(rest, `data-app-card="`)
	return &screen{b: p.b, html: "<p " + rest}
}

func (b *browser) exec(query string, args ...any) {
	b.t.Helper()
	if _, err := b.server.store.DB.Exec(query, args...); err != nil {
		b.t.Fatal(err)
	}
}

func (b *browser) setting(key string, value any) {
	b.t.Helper()
	if err := b.server.store.PutSetting(b.t.Context(), key, value); err != nil {
		b.t.Fatal(err)
	}
}

// install puts an app into the database; columns are changed afterwards.
func (b *browser) install(id, status string, columns map[string]any) {
	b.t.Helper()
	b.app(id)
	manifest := `{"id":"` + id + `","name":"App ` + id + `","version":"1.0.0","protocol":1,"menu":[{"key":"items","label":"Einträge","icon":"list"}]}`
	b.exec(`UPDATE installed_apps SET status = ?, version = '1.0.0', manifest = ?, container_id = ? WHERE app_id = ?`, status, manifest, strings.Repeat("ab12", 16), id)
	for k, v := range columns {
		b.exec(`UPDATE installed_apps SET `+k+` = ? WHERE app_id = ?`, v, id)
	}
}

func (b *browser) installed(id string) *apps.App {
	b.t.Helper()
	a, err := b.server.Apps.App(b.t.Context(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	return a
}

// signedInAt starts a Core with somebody signed in.
func signedInAt(t *testing.T, now time.Time) *browser {
	t.Helper()
	b := start(t, nil)
	b.now = now
	b.user("admin", "lang-genug-1")
	b.login("admin", "lang-genug-1")
	return b
}

var noon = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

// ---- pages -------------------------------------------------------------------------------------

func TestEveryPageOpens(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, nil)
	for _, path := range []string{"/", "/profile", "/events", "/notifications", "/automation", "/settings", "/settings/updates", "/apps", "/apps/uptime"} {
		if res, body := b.get(path); res.StatusCode != 200 || !strings.Contains(body, `data-app-menu="uptime"`) {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	for _, path := range []string{"/apps/nichts", "/apps/uptime/items", "/apps/nichts/items", "/apps/uptime/icon/..%2Fgeheim", "/apps/uptime/icon/cloud"} {
		if res, _ := b.get(path); res.StatusCode != 404 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	b.clean()
	for _, path := range []string{"/events", "/apps", "/apps/uptime", "/apps/uptime/icon/cloud"} {
		res, _ := b.get(path)
		b.leads(res, "/login")
	}
}

func TestEvents(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, nil)
	record := func(app, kind, severity, title, body string, at time.Time) {
		b.exec(`INSERT INTO app_events (app_id, type, severity, title, body, occurred_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			app, kind, severity, title, body, store.DBTime(at), store.DBTime(at))
	}
	for i := range 101 {
		record("uptime", "monitor.up", events.Info, "Prüfung", "", noon.Add(time.Duration(i)*time.Minute))
	}
	record("weg", "x.down", events.Critical, "<b>Ausfall</b>", "HTTP 502", noon.Add(-time.Hour))
	record("core", "core.warn", events.Warning, "Achtung", "", noon.Add(-2*time.Hour))

	p := b.open("/events", "events")
	p.hides("Ausfall")
	p.call("more").shows("Prüfung", "08.11. 13:00:00", "Kritisch", "weg:", "<b>Ausfall</b>", "HTTP 502", "Warnung", "PK95 Core:", "Achtung")
	p.hides("Ältere laden")
	p.set("severity", "warning").shows("Ausfall", "Achtung")
	p.hides("Prüfung")
	p.set("severity", "critical").hides("Achtung")
	p.send(step{"severity": "", "app": "core"}).shows("Achtung")
	p.hides("Ausfall")
	b.open("/events?app=weg&severity=critical", "events").shows("<b>Ausfall</b>")
	b.open("/events?app=dns", "events").shows("Keine Ereignisse.")
}

func TestNotificationChannels(t *testing.T) {
	b := signedInAt(t, noon)
	secret := "123456:" + strings.Repeat("x", 30)
	p := b.open("/notifications", "notifications")
	p.shows("Noch kein Kanal.")
	p.call("create").shows("Neuer Kanal", "Bot-Token")
	p.call("save").shows("Name fehlt.", "Bot-Token fehlt.", "Chat-ID fehlt.")
	p.send(step{"form.name": " Handy ", "form.bot_token": "falsch", "form.chat_id": "42", "form.types": "monitor.*, , core.*", "form.apps": []string{"core"}}, call("save"))
	p.shows("So sieht ein Bot-Token aus")
	p.send(step{"form.bot_token": secret}, call("save")).notice("success", "Kanal angelegt.")
	p.shows("Handy", "Telegram", "ab Warnung · PK95 Core · monitor.*, core.*")
	if strings.Contains(p.snapshot, secret) {
		t.Error("das Formular behält das Geheimnis nach dem Speichern")
	}

	list, err := b.server.Notify.Channels(t.Context())
	if err != nil || len(list) != 1 || list[0].Config["bot_token"] != secret {
		t.Fatalf("%v %d Kanäle", err, len(list))
	}
	n := list[0].ID

	// the stored secret never reaches the browser, an empty field keeps it, the kind stays
	p.call("edit", n).shows("Kanal bearbeiten", "leer lassen, um ihn zu behalten")
	if strings.Contains(p.snapshot+p.html, secret) {
		t.Error("das gespeicherte Geheimnis geht an den Browser")
	}
	p.send(step{"form.chat_id": "43", "form.type": "webhook"}, call("save")).notice("success", "Kanal gespeichert.")
	if ch, _ := b.server.Notify.Channel(t.Context(), n); ch.Type != "telegram" || ch.Config["bot_token"] != secret || ch.Config["chat_id"] != "43" {
		t.Errorf("nach dem Bearbeiten: %s", ch.Type)
	}

	p.call("toggle", n).shows("Aus")
	p.call("test", n).notice("error", "")
	if strings.Contains(p.snapshot+p.html, secret) {
		t.Error("die Meldung des Tests nennt das Geheimnis")
	}
	for _, method := range []string{"edit", "toggle", "test", "delete"} {
		if q := b.open("/notifications", "notifications").call(method, 999); q.status != 404 {
			t.Errorf("%s eines fremden Kanals: %d", method, q.status)
		}
	}
	p.call("delete", n).shows("Noch kein Kanal.")
}

func TestChannelsCheckTheirFields(t *testing.T) {
	b := signedInAt(t, noon)
	for name, c := range map[string]struct {
		form step
		want []string
	}{
		"E-Mail": {step{"type": "email", "port": "70000", "encryption": "x", "from": "Jemand <a@example.de>", "to": "kaputt"},
			[]string{"SMTP-Server fehlt.", "Ein Port von 1", "Bitte eine Verschlüsselung", "Absender: eine E-Mail", "Empfänger: eine E-Mail"}},
		"ntfy":     {step{"type": "ntfy", "url": "ftp://example.de", "topic": "a b"}, []string{"mit http:// oder", "Nur Buchstaben"}},
		"Webhook":  {step{"type": "webhook", "url": "javascript:alert(1)"}, []string{"mit http:// oder"}},
		"Stufe":    {step{"type": "webhook", "url": "https://example.de", "min_severity": "laut"}, []string{"Bitte eine Stufe wählen."}},
		"fremd":    {step{"type": "brief"}, []string{"Bitte eine Art wählen."}},
		"zu lang":  {step{"type": "webhook", "url": "https://example.de/" + strings.Repeat("a", 500)}, []string{"höchstens 500 Zeichen"}},
		"Typen":    {step{"type": "webhook", "url": "https://example.de", "types": strings.Repeat("a", 501)}, []string{"Höchstens 500 Zeichen"}},
		"nur Name": {step{"type": "webhook"}, []string{"URL fehlt."}},
	} {
		updates := step{"form.name": "x"}
		for k, v := range c.form {
			updates["form."+k] = v
		}
		p := b.open("/notifications", "notifications").call("create").send(updates, call("save"))
		for _, w := range c.want {
			if !strings.Contains(visible(p.html), w) {
				t.Errorf("%s: %q fehlt", name, w)
			}
		}
	}
	if list, err := b.server.Notify.Channels(t.Context()); err != nil || len(list) != 0 {
		t.Errorf("gespeichert: %d %v", len(list), err)
	}
}

func TestAutomationSettings(t *testing.T) {
	b := signedInAt(t, noon)
	b.setting("automation_public_ip", "203.0.113.5")
	p := b.open("/automation", "automation")
	p.shows("Keine Basisdomain festgelegt", "Noch keine. Rolle eine App")
	p.send(step{"baseDomain": " https://kaputt ", "publicIp": "2001:db8::1", "lanIp": "x"}, call("save"))
	p.shows("Eine Domain wie example.de", "Eine IPv4-Adresse wie", "Eine IPv4-Adresse aus deinem Netz")
	p.send(step{"baseDomain": "Andere.de.", "publicIp": "", "lanIp": "192.0.2.20", "uptime": false}, call("save"))
	p.notice("success", "Automatik gespeichert.")
	p.hides("Keine Basisdomain festgelegt")
	var domain string
	var uptime bool
	for key, dst := range map[string]any{"automation_base_domain": &domain, "automation_uptime": &uptime} {
		if err := b.server.store.Setting(t.Context(), key, dst); err != nil {
			t.Fatal(err)
		}
	}
	if domain != "andere.de" || uptime {
		t.Errorf("gespeichert: %q %v", domain, uptime)
	}
}

func TestAutomationShowsItsApps(t *testing.T) {
	b := signedInAt(t, noon)
	b.api("POST", "/api/v1/events", b.app("proxapps"), `{"type":"deployment.succeeded","severity":"info","title":"x",
		"data":{"deploymentId":7,"appName":"Nextcloud","hostname":"nextcloud","domain":"","proxyUrl":"http://10.0.0.60:11000"}}`)
	p := b.open("/automation", "automation")
	p.shows("Automatisch eingerichtete Apps", "Nextcloud", "nextcloud", "http://10.0.0.60:11000", "kein Proxy-Host · kein DNS-Eintrag · 0 Monitore")
	for _, method := range []string{"recheck", "forget"} {
		if q := b.open("/automation", "automation").call(method, 999); q.status != 404 && method == "recheck" || q.status >= 500 {
			t.Errorf("%s: %d", method, q.status)
		}
	}
	b.exec(`UPDATE app_links SET state = 'removed'`)
	links, _ := b.server.Automation.Links(t.Context())
	p.call("forget", links[0].ID).hides("Nextcloud")
}

func TestAppsShowEveryState(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, map[string]any{"available_version": "1.1.0"})
	b.install("dns", apps.Stopped, nil)
	b.install("proxy", apps.Failed, map[string]any{"error": "Der Container startet nicht."})
	b.install("ad", apps.Installing, nil) // has run before: an update
	b.install("file", apps.Installing, map[string]any{"version": nil, "container_id": nil})
	b.install("dyndns", apps.Unhealthy, map[string]any{"step": "Sicherung läuft"})
	b.install("elsewhere", apps.Running, nil) // no longer in the catalog: not counted

	if _, body := b.get("/apps"); !strings.Contains(body, "data-skeleton") || strings.Contains(body, "data-core-card") {
		t.Error("die Seite öffnet nicht mit ihrem Gerüst")
	}
	p := b.open("/apps", "apps")
	p.has(`wire:poll.3s="poll"`, `wire:target="activate, start, stop, restart, updateApp" data-loading-area`)
	for name, want := range map[string]string{"installed": "6", "running": "1", "updates": "1"} {
		if m := regexp.MustCompile(`(?s)data-figure="` + name + `".*?leading-none[^"]*">(\d+)</span>`).FindStringSubmatch(p.html); m == nil || m[1] != want {
			t.Errorf("Zahl %s: %v", name, m)
		}
	}
	p.shows("Nach Updates suchen", "Alle aktualisieren (1)", "PK95 Core", "Läuft nicht als Docker-Container", "Installiert", "Verfügbar")

	uptime := p.card("uptime")
	uptime.shows("Läuft", "Version 1.0.0", "Update auf 1.1.0 verfügbar", "installiert Version 1.0.0 → neu Version 1.1.0", "ghcr.io/philippkuhlmann/pk95-uptime",
		"ab12ab12ab12", "Nur melden", "pk95 (intern)")
	uptime.has(`data-app-logo="uptime"`, `width="44"`, `aria-label="Neustart"`, `aria-label="Stoppen"`, `href="/apps/uptime?logs=1#logs"`)
	if strings.Contains(uptime.html, `aria-label="Öffnen"`) {
		t.Error("Öffnen ohne Seite im Core-Modul")
	}
	p.card("dns").shows("Gestoppt", "Host-Netz des LXC", "Starten")
	p.card("proxy").shows("Fehler", "Der Container startet nicht.", "Erneut aktivieren")
	p.card("ad").shows("Wird aktualisiert")
	p.card("file").shows("Wird aktiviert", "„1.0.0“")
	for _, id := range []string{"ad", "file"} {
		if strings.Contains(p.card(id).html, `aria-label="Neustart"`) {
			t.Errorf("%s: Neustart mitten in der Aktivierung", id)
		}
	}
	p.card("dyndns").shows("Gestört", "Sicherung läuft …")
	p.card("proxapps").shows("Installieren")
	p.card("proxapps").has(`activate('proxapps')`)

	b.docker.down = true
	b.open("/apps", "apps").shows("Docker ist nicht erreichbar", "/var/run/docker.sock")
}

func TestAppActions(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, nil)
	p := b.open("/apps", "apps")
	p.call("stop", "uptime").notice("success", "Gestoppt.")
	p.card("uptime").shows("Gestoppt")
	p.call("start", "uptime").notice("success", "Gestartet.")
	p.card("uptime").shows("Startet")
	if c := b.docker.calls; len(c) != 2 || !strings.HasSuffix(c[0], "/stop") || !strings.HasSuffix(c[1], "/start") {
		t.Errorf("an Docker: %v", c)
	}
	if p.call("restart", "nichts").status != 404 {
		t.Errorf("unbekannte App: %d", p.status)
	}
	b.docker.down = true
	b.exec(`UPDATE installed_apps SET status = 'running'`)
	b.open("/apps", "apps").call("stop", "uptime").notice("error", "")
	if got := b.installed("uptime").Status; got != apps.Running {
		t.Errorf("ohne Docker: %s", got)
	}
}

func TestUpdatesFromTheAppsPage(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, nil)
	p := b.open("/apps", "apps")
	p.call("updateAll").notice("error", "Es gibt keine Updates. Such zuerst nach Updates.")
	p.call("checkAll").notice("success", "Alles aktuell.")
	p.call("updateApp", "uptime")
	if a := b.installed("uptime"); a.Step != "" || p.effects["dispatches"] != nil {
		t.Errorf("Update ohne neue Version: %q", a.Step)
	}
	b.queue.Direct = false // the tasks wait
	b.exec(`UPDATE installed_apps SET available_version = '1.3.0'`)
	p = b.open("/apps", "apps").call("updateApp", "uptime")
	p.notice("success", "Update von App uptime gestartet – vorher wird gesichert.")
	p.shows("Update eingeplant …")
	p.hides("installiert Version 1.0.0")

	b.exec(`UPDATE installed_apps SET step = NULL`)
	b.exec(`DELETE FROM tasks`)
	p = b.open("/apps", "apps").call("updateAll")
	p.notice("success", "Update gestartet.")
	p.shows("Alle Updates laufen", "1. App uptime", "wartet")
	b.open("/settings/updates", "updates").shows("Alle Updates laufen", "Fortschritt unter Apps")
}

func TestCoreCard(t *testing.T) {
	b := signedInAt(t, noon)
	view := func(core apps.CoreStatus) *screen {
		core.Version, core.InDocker = "1.0.0", true
		var out strings.Builder
		p := &appsPage{server: b.server, core: &core, canUpdateCore: core.Updatable()}
		if err := coreCard(p).Render(t.Context(), &out); err != nil {
			t.Fatal(err)
		}
		return &screen{b: b, html: out.String()}
	}
	next := &apps.CoreBuild{Digest: "sha256:neu", Version: "1.0.1", Revision: "def5678"}
	compose := &apps.Compose{Project: "pk95"}

	c := view(apps.CoreStatus{Compose: compose, Checked: noon.Add(-3 * time.Hour), Image: "ghcr.io/example/pk95core:latest"})
	c.shows("Version 1.0.0", "Aktuell, zuletzt geprüft vor 3 Stunden.", "ghcr.io/example/pk95core", "mit docker compose")
	c.hides("Update von Hand", "pk95core:latest")
	view(apps.CoreStatus{}).shows("Aktuell.", "ohne docker compose, Updates von Hand", "noch nie")

	c = view(apps.CoreStatus{Available: next})
	c.shows("Update auf 1.0.1 verfügbar", "Update von Hand", "docker compose pull && docker compose up -d")
	if strings.Contains(c.html, "updateCore()") {
		t.Error("Knopf ohne docker compose")
	}
	c = view(apps.CoreStatus{Available: next, Compose: compose})
	c.shows("installiert Version 1.0.0 → neu Version 1.0.1 (Build def5678)")
	c.has("updateCore()")

	c = view(apps.CoreStatus{Available: next, Compose: compose, Running: &apps.CoreRun{Started: noon}})
	c.has("data-running", "coreRestart(true)")
	c.shows("Wird aktualisiert", "Das neue Image wird geladen")
	view(apps.CoreStatus{Last: &apps.CoreResult{Result: "rolled_back", At: noon.Add(-time.Hour), Log: "kaputt"}}).
		shows("Letztes Update fehlgeschlagen.", "Die vorige Version läuft weiter.", "Protokoll", "kaputt")
	view(apps.CoreStatus{Last: &apps.CoreResult{Result: "done", At: noon.Add(-time.Hour)}}).shows("Aktualisiert vor 1 Stunde.")
	view(apps.CoreStatus{Last: &apps.CoreResult{Result: "done", At: noon.AddDate(0, 0, -2)}}).hides("Aktualisiert vor")
}

func TestAppDetails(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, map[string]any{"available_version": "1.1.0", "last_seen_at": store.DBTime(noon.Add(-2 * time.Minute))})
	b.docker.log = "server listening on :8080\n"
	p := b.open("/apps/uptime", "app")
	p.shows("App uptime", "Läuft", "Container", "ghcr.io/philippkuhlmann/pk95-uptime:1.0.0", "pk95-uptime-", "Zuletzt erreichbar", "vor 2 Minuten", "Manifest", "Einträge",
		"Update verfügbar: 1.1.0", "Zuletzt geprüft: noch nie", "Noch keine Sicherung.", "Noch keine Einträge.", "Gefahrenzone")
	p.hides("server listening")
	p.has(`width="28"`)
	p.call("toggleLogs").shows("server listening on :8080", "Entfernen")
	p.has("bg-console")
	b.open("/apps/uptime?logs=1", "app").shows("server listening on :8080")

	p.set("updatePolicy", "minor").notice("success", "Update-Regel gespeichert.")
	p.set("updatePolicy", "unsinn")
	p.set("autoBackup", false).notice("success", "Tägliche Sicherung aus.")
	if a := b.installed("uptime"); a.Policy != "minor" || a.AutoBackup {
		t.Errorf("gespeichert: %s %v", a.Policy, a.AutoBackup)
	}
	if p.set("app", "dns"); p.status != 403 {
		t.Errorf("die App der Seite lässt sich ändern: %d", p.status)
	}
	if q := b.open("/apps/uptime", "app").call("action", "explode"); q.status != 404 {
		t.Errorf("unbekannte Aktion: %d", q.status)
	}
	p = b.open("/apps/uptime", "app").call("checkUpdates")
	p.notice("error", "")
	p.hides("noch nie") // the attempt counts
	p.call("action", "stop").notice("success", "Gestoppt.")
	p.call("remove")
	if p.effects["redirect"] != "/apps" {
		t.Fatalf("nach dem Entfernen: %v", p.effects)
	}
	if _, body := b.get("/apps"); !strings.Contains(body, "App uptime wurde entfernt.") {
		t.Error("die Meldung fehlt auf der nächsten Seite")
	}
	if slices.ContainsFunc(b.docker.calls, func(c string) bool { return strings.Contains(c, "volumes") }) {
		t.Error("Entfernen hat Daten gelöscht")
	}
}

func TestBackupsOfAnApp(t *testing.T) {
	b := signedInAt(t, noon)
	b.queue.Direct = false
	b.install("uptime", apps.Running, nil)
	b.install("dns", apps.Running, nil)
	row := `INSERT INTO backups (id, app_id, reason, status, files, size, version, error, created_at) VALUES (?, ?, ?, ?, '{}', 2048, '1.0.0', ?, '2026-11-08 02:30:00')`
	b.exec(row, 1, "uptime", "scheduled", "done", nil)
	b.exec(row, 2, "uptime", "manual", "failed", "Platte voll")
	b.exec(row, 3, "dns", "manual", "done", nil)

	p := b.open("/apps/uptime", "app")
	p.shows("08.11. 03:30", "Manuell · 1.0.0 · fehlgeschlagen : Platte voll", "Geplant · 1.0.0 · 2,0 KB")
	p.has("Die aktuellen Daten von App uptime werden durch den Stand vom 08.11.2026 03:30 ersetzt.")
	for _, method := range []string{"restore", "deleteBackup"} {
		if q := b.open("/apps/uptime", "app").call(method, 3); q.status != 404 {
			t.Errorf("%s mit der Sicherung einer anderen App: %d", method, q.status)
		}
	}
	p.call("backupNow").notice("success", "Sicherung gestartet.")
	p.shows("Läuft gerade", "Sicherung eingeplant …")
	if p.call("restore", 1).notice("error", ""); b.installed("uptime").Step != "Sicherung eingeplant" {
		t.Error("eine zweite Aufgabe verdrängt die erste")
	}
	p.call("deleteBackup", 2).notice("success", "Sicherung gelöscht.")
	p.hides("Platte voll")
}

func TestUpdateRules(t *testing.T) {
	b := signedInAt(t, time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)) // 01:00 in Berlin
	b.queue.Direct = false
	b.setting("maintenance_time", "03:00")
	b.install("uptime", apps.Running, map[string]any{"available_version": "1.0.1", "update_policy": "patch"})
	b.install("time", apps.Running, map[string]any{"available_version": "2.0.0", "update_policy": "all"}) // needs a newer Core
	b.install("ad", apps.Running, map[string]any{"available_version": "1.0.1", "update_policy": "notify"})

	p := b.open("/settings/updates", "updates")
	p.shows("Jetzt alle installieren (3)", "Nächstes Wartungsfenster: heute 03:00 Uhr", "Geplant:", "App uptime", "Version 1.0.0 → Version 1.0.1",
		"Wartet:", "App time", "Version 1.0.0 → Version 2.0.0", "wartet auf Core-Update", "Vor jedem Update sichert Core die App.", "im nächsten Wartungsfenster")

	p.set("policyOf.ad", "minor").notice("success", "App ad: Automatisch: neue Funktionen (x.Y.z).")
	p.set("policyOf.ad", "unsinn")
	if got := b.installed("ad").Policy; got != "minor" {
		t.Errorf("Regel %q", got)
	}
	if p.set("policyOf.fremd", "all"); p.status >= 500 {
		t.Errorf("Regel einer unbekannten App: %d", p.status)
	}
	p = b.open("/settings/updates", "updates")
	p.call("setAll").shows("Bitte eine Regel wählen.")
	p.send(step{"allPolicy": "notify"}, call("setAll")).notice("success", "3 Apps: Nur melden.")
	p.hides("Wartet:", "Bitte eine Regel wählen.")
	for _, id := range []string{"uptime", "time", "ad"} {
		if got := b.installed(id).Policy; got != "notify" {
			t.Errorf("%s: %q", id, got)
		}
	}
	p.set("corePolicy", "minor").notice("success", "Core-Updates: Automatisch: neue Funktionen (x.Y.z).")
	p.set("corePolicy", "off") // not for Core
	p.set("appPolicy", "patch").notice("success", "Neue Apps starten mit „Automatisch: nur Fehlerbehebungen (x.y.Z)“.")
	core, _ := b.server.Apps.CorePolicy(t.Context())
	fresh, _ := b.server.Apps.AppPolicy(t.Context())
	if core != "minor" || fresh != "patch" {
		t.Errorf("gespeichert: %s %s", core, fresh)
	}

	b.setting("maintenance_last_run", "2026-11-08")
	b.open("/settings/updates", "updates").shows("Nächstes Wartungsfenster: morgen 03:00 Uhr")
	b.setting("maintenance_last_run", "2026-11-07")
	b.now = b.now.Add(30 * time.Minute)
	b.setting("maintenance_time", "01:15")
	p = b.open("/settings/updates", "updates")
	p.shows("Nächstes Wartungsfenster: läuft jetzt")
	if p.call("updateAll"); p.effects["redirect"] != "/apps" || p.effects["redirectUsingNavigate"] != true {
		t.Errorf("nach dem Start: %v", p.effects)
	}
}

func TestSettingsLookForUpdates(t *testing.T) {
	b := signedInAt(t, noon)
	b.install("uptime", apps.Running, nil)
	b.open("/settings", "settings").call("checkUpdates").notice("success", "Nach Updates gesucht. Ergebnisse stehen bei den Apps und unter „Ereignisse“.")
	if b.installed("uptime").Checked.IsZero() {
		t.Error("nicht geprüft")
	}
}
