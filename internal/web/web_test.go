package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/laravel"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

type browser struct {
	t      *testing.T
	server *Server
	base   string
	prefix string // of the live pages
	http   *http.Client
	now    time.Time
	docker *engine
	apps   *appNet
	queue  *tasks.Queue
}

func start(t *testing.T, env map[string]string) *browser {
	t.Helper()
	return startWith(t, env, connect)
}

// startWith takes what Core is connected to: connect, or the sample data of the demo.
func startWith(t *testing.T, env map[string]string,
	connect func(*testing.T, *config.Config, *store.Store, *engine, *appNet) (Services, *tasks.Queue)) *browser {
	t.Helper()
	wrongPasswordDelay = 0
	dir := t.TempDir()
	cfg, err := config.Load(func(key string) string {
		if key == "PK95_STORAGE" {
			return dir
		}
		return env[key]
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir = t.TempDir()
	crypt, err := laravel.NewCrypt(cfg.AppKey)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.Database, crypt, map[string]any{
		"maintenance_time": "03:30", "backup_keep": 7, "idle_logout_minutes": 60, "proxy_certs_gid": 2001, "maintenance_last_run": "",
		"automation_base_domain": "", "automation_proxy": true, "automation_uptime": true, "automation_dns": true,
		"automation_public_ip": "", "automation_lan_ip": "192.0.2.10", "app_update_policy": "notify", "core_update_policy": "notify", "uptime_public_url": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	public := fstest.MapFS{"build/manifest.json": {Data: []byte(`{"resources/css/app.css":{"file":"a.css"},"resources/js/app.js":{"file":"a.js"}}`)},
		"pk95/logos/uptime.svg": {Data: []byte(`<svg viewBox="0 0 1 1"/>`)}}
	d, net := &engine{}, &appNet{}
	services, queue := connect(t, cfg, st, d, net)
	s, err := New(cfg, st, public, services)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{t: t, server: s, now: time.Now(), docker: d, apps: net, queue: queue}
	s.now = func() time.Time { return b.now }
	st.SetClock(s.now)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); st.Close() })
	b.base, b.prefix = ts.URL, s.live.Prefix
	b.clean()
	return b
}

// clean is another browser without cookies.
func (b *browser) clean() {
	jar, _ := cookiejar.New(nil)
	b.http = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (b *browser) user(name, password string) *store.User {
	b.t.Helper()
	u, err := b.server.store.CreateFirstUser(context.Background(), name, password)
	if err != nil {
		b.t.Fatal(err)
	}
	return u
}

func (b *browser) do(r *http.Request, err error) (*http.Response, string) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	res, err := b.http.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return res, string(body)
}

func (b *browser) get(path string) (*http.Response, string) {
	b.t.Helper()
	return b.do(http.NewRequest(http.MethodGet, b.base+path, nil))
}

var csrf = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)

// post sends a form with the token of the page before.
func (b *browser) post(page, path string, form url.Values) (*http.Response, string) {
	b.t.Helper()
	_, body := b.get(page)
	m := csrf.FindStringSubmatch(body)
	if m == nil {
		b.t.Fatalf("%s hat kein Formular-Merkmal", page)
	}
	form.Set("_token", m[1])
	r, err := http.NewRequest(http.MethodPost, b.base+path, strings.NewReader(form.Encode()))
	if err == nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return b.do(r, err)
}

func (b *browser) login(name, password string, more ...string) *http.Response {
	b.t.Helper()
	form := url.Values{"username": {name}, "password": {password}}
	for _, m := range more {
		form.Set(m, "on")
	}
	res, _ := b.post("/login", "/login", form)
	return res
}

func (b *browser) leads(res *http.Response, to string) {
	b.t.Helper()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != to {
		b.t.Fatalf("%s: %d nach %q statt %q", res.Request.URL.Path, res.StatusCode, res.Header.Get("Location"), to)
	}
}

func TestSignInLeadsToTheWantedPage(t *testing.T) {
	b := start(t, nil)
	b.user("admin", "lang-genug-1")

	res, _ := b.get("/settings")
	b.leads(res, "/login")
	before := b.cookie(sessionCookie)
	b.leads(b.login("admin", "falsch"), "/login")
	if _, body := b.get("/login"); !strings.Contains(body, "Benutzername oder Passwort ist falsch.") || !strings.Contains(body, `value="admin"`) {
		t.Fatal("keine Meldung nach dem falschen Passwort")
	}
	b.leads(b.login("admin", "lang-genug-1"), "/settings")
	if b.cookie(sessionCookie) == before {
		t.Fatal("die Sitzung von vor der Anmeldung gilt weiter")
	}
	res, body := b.get("/settings")
	if res.StatusCode != 200 || !strings.Contains(body, "Wartungsfenster") || !strings.Contains(body, `data-idle="60"`) {
		t.Fatalf("Einstellungen: %d", res.StatusCode)
	}
	if res.Header.Get("X-Frame-Options") != "DENY" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("Schutz-Kopfzeilen fehlen")
	}
	res, _ = b.get("/login")
	b.leads(res, "/")
	if res, body := b.get("/gibt-es-nicht"); res.StatusCode != 404 || !strings.Contains(body, "Seite nicht gefunden") {
		t.Fatalf("unbekannte Seite: %d", res.StatusCode)
	}
}

func (b *browser) cookie(name string) string {
	u, _ := url.Parse(b.base)
	for _, c := range b.http.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// wire:navigate swaps the page inside the same window: the script may not start again, and new files of an
// update load the page anew.
func TestPagesCanBeSwapped(t *testing.T) {
	_, body := signedInAt(t, noon).get("/apps")
	for _, want := range []string{`<script [^>]*livewire\.min\.js[^>]* data-navigate-once="true">`, `<script type="module" [^>]*data-navigate-track="reload">`, `<link rel="stylesheet" [^>]*data-navigate-track="reload">`} {
		if !regexp.MustCompile(want).MatchString(body) {
			t.Errorf("es fehlt %s", want)
		}
	}
}

// Only X and "Abbrechen" close a window, not Esc and not a click beside it.
func TestWindowsCloseOnlyWithTheirButtons(t *testing.T) {
	p := uptimePages(t, nil).page("uptime", "monitors").call("create")
	if n := strings.Count(p.html, "requestClose()"); n != 2 || len(regexp.MustCompile(`<button[^>]*requestClose\(\)`).FindAllString(p.html, -1)) != 2 {
		t.Errorf("das Formular schließt auf %d Wegen", n)
	}
	_, page := p.b.get("/apps")
	// the question comes from the script of the design: Esc does nothing there, and nothing listens for a click beside it
	script, err := os.ReadFile("../../public/pk95/pk95-ui.js")
	if err != nil || !regexp.MustCompile(`(?s)addEventListener\('cancel'.{0,120}'\.pk-dialog'\)\) event\.preventDefault\(\)`).Match(script) {
		t.Errorf("Esc schließt die Rückfrage (%v)", err)
	}
	for _, html := range []string{p.html, page} {
		for _, tag := range regexp.MustCompile(`<[^>]*keydown\.escape[^>]*>`).FindAllString(html, -1) {
			if strings.Contains(tag, "requestClose") || strings.Contains(tag, "confirm") {
				t.Errorf("Esc schließt: %s", tag)
			}
		}
	}
}

func TestWrongPasswordsAreLimited(t *testing.T) {
	b := start(t, map[string]string{"TRUSTED_PROXIES": "127.0.0.1"})
	b.user("admin", "lang-genug-1")
	for range 8 {
		b.login("admin", "falsch")
	}
	b.leads(b.login("admin", "lang-genug-1"), "/login")
	if _, body := b.get("/login"); !strings.Contains(body, "Zu viele Fehlversuche") {
		t.Fatal("keine Meldung nach zu vielen Versuchen")
	}
	b.now = b.now.Add(11 * time.Minute)
	b.leads(b.login("admin", "lang-genug-1"), "/")
}

func TestWrongPasswordsAreCountedPerName(t *testing.T) {
	b := start(t, map[string]string{"TRUSTED_PROXIES": "127.0.0.1"})
	b.user("admin", "lang-genug-1")
	from := func(address, name, password string) *http.Response {
		_, body := b.get("/login")
		form := url.Values{"_token": {csrf.FindStringSubmatch(body)[1]}, "username": {name}, "password": {password}}
		r, err := http.NewRequest(http.MethodPost, b.base+"/login", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Forwarded-For", address)
		res, _ := b.do(r, err)
		return res
	}
	for i := range 8 {
		from(fmt.Sprintf("203.0.113.%d", i+1), []string{"admin", "ADMIN"}[i%2], "falsch")
	}
	b.leads(from("203.0.113.99", "Admin", "lang-genug-1"), "/login")
	if _, body := b.get("/login"); !strings.Contains(body, "Zu viele Fehlversuche") {
		t.Error("eine neue Adresse hilft gegen die Sperre")
	}
}

func TestFormsNeedTheirToken(t *testing.T) {
	b := start(t, nil)
	b.user("admin", "lang-genug-1")
	b.login("admin", "lang-genug-1")
	for _, path := range []string{"/logout", "/activity", "/logout/idle"} {
		if res, _ := b.do(http.NewRequest(http.MethodPost, b.base+path, nil)); res.StatusCode != 419 {
			t.Fatalf("%s ohne Merkmal: %d", path, res.StatusCode)
		}
	}
	r, err := http.NewRequest(http.MethodPost, b.base+b.server.live.Prefix+"/update", strings.NewReader(`{"_token":"x","components":[{"snapshot":"{}"}]}`))
	r.Header.Set("X-Livewire", "1")
	r.Header.Set("Content-Type", "application/json")
	if res, _ := b.do(r, err); res.StatusCode != 419 {
		t.Fatalf("Aktualisierung ohne Merkmal: %d", res.StatusCode)
	}
}

func TestUnusedBrowserIsSignedOut(t *testing.T) {
	b := start(t, nil)
	b.user("admin", "lang-genug-1")
	b.login("admin", "lang-genug-1")
	b.get("/settings")

	b.now = b.now.Add(50 * time.Minute)
	r, err := http.NewRequest(http.MethodPost, b.base+b.server.live.Prefix+"/update", strings.NewReader(`{}`))
	r.Header.Set("X-Livewire", "1") // reloading by itself is no use
	b.do(r, err)
	b.get("/apps/proxapps/icon/nextcloud") // nor are the pictures a page loads
	b.now = b.now.Add(11 * time.Minute)
	res, _ := b.get("/events")
	b.leads(res, "/login")
	if _, body := b.get("/login"); !strings.Contains(body, "länger nicht bedient") {
		t.Fatal("die Anmeldeseite sagt nicht, warum")
	}
	if _, body := b.get("/login"); strings.Contains(body, "länger nicht bedient") {
		t.Error("der Hinweis kommt ein zweites Mal")
	}
	b.leads(b.login("admin", "lang-genug-1"), "/events") // back to the page that was wanted
	_, body := b.get("/settings")
	b.now = b.now.Add(50 * time.Minute)
	r, err = http.NewRequest(http.MethodPost, b.base+"/activity", nil) // a click or a key
	r.Header.Set("X-CSRF-TOKEN", csrf.FindStringSubmatch(body)[1])
	if res, _ := b.do(r, err); res.StatusCode >= 400 {
		t.Error("Benutzung melden:", res.StatusCode)
	}
	b.now = b.now.Add(50 * time.Minute)
	if res, _ := b.get("/settings"); res.StatusCode != 200 {
		t.Error("trotz Benutzung abgemeldet")
	}

	b.clean()
	b.login("admin", "lang-genug-1", "remember")
	b.now = b.now.Add(5 * time.Hour)
	if res, body := b.get("/settings"); res.StatusCode != 200 || !strings.Contains(body, `data-idle="0"`) {
		t.Fatalf("„Angemeldet bleiben“ wurde abgemeldet: %d", res.StatusCode)
	}
}

func TestStaySignedIn(t *testing.T) {
	b := start(t, nil)
	b.user("admin", "lang-genug-1")
	b.login("admin", "lang-genug-1", "remember")
	remember := b.cookie(laravel.RememberCookie)
	if remember == "" {
		t.Fatal("kein Cookie")
	}
	with := func(value string) int {
		b.clean()
		u, _ := url.Parse(b.base)
		b.http.Jar.SetCookies(u, []*http.Cookie{{Name: laravel.RememberCookie, Value: value, Path: "/"}})
		res, _ := b.get("/settings")
		return res.StatusCode
	}
	if code := with(remember); code != 200 {
		t.Fatalf("mit Cookie: %d", code)
	}
	if code := with(url.QueryEscape(remember)); code != 200 { // how Laravel writes it
		t.Fatalf("mit Cookie von 1.x: %d", code)
	}
	if res, _ := b.post("/settings", "/logout", url.Values{}); res.Header.Get("Location") != "/login" {
		t.Fatal("Abmelden geht nicht")
	}
	if res, _ := b.get("/settings"); res.StatusCode != 302 {
		t.Fatal("nach dem Abmelden noch angemeldet")
	}
	if code := with(remember); code != 302 {
		t.Fatalf("der Cookie gilt nach dem Abmelden weiter: %d", code)
	}
}

func TestFirstAccountNeedsTheCode(t *testing.T) {
	b := start(t, nil)
	code, err := EnsureSetupCode(context.Background(), b.server.cfg, b.server.store)
	if err != nil || len(code) != 23 {
		t.Fatalf("Code %q, %v", code, err)
	}
	res, _ := b.get("/")
	b.leads(res, "/setup")

	form := url.Values{"username": {"admin"}, "password": {"lang-genug-1"}, "password2": {"lang-genug-1"}, "code": {"falsch"}}
	res, _ = b.post("/setup", "/setup", form)
	b.leads(res, "/setup")
	if _, body := b.get("/setup"); !strings.Contains(body, "Der Einrichtungscode stimmt nicht") {
		t.Fatal("falscher Code ohne Meldung")
	}
	form.Set("code", " "+strings.ToLower(code))
	res, _ = b.post("/setup", "/setup", form)
	b.leads(res, "/apps")
	if _, err := os.Stat(filepath.Join(b.server.cfg.Storage, "app", "private", "setup.token")); !os.IsNotExist(err) {
		t.Fatal("der Code liegt noch da")
	}
	b.clean()
	res, _ = b.get("/setup")
	b.leads(res, "/login")
}

func TestSetupCode(t *testing.T) {
	b := start(t, nil)
	cfg, ctx := b.server.cfg, context.Background()
	file := filepath.Join(cfg.Storage, "app", "private", "setup.token")
	code, err := EnsureSetupCode(ctx, cfg, b.server.store)
	if err != nil || !regexp.MustCompile(`^[A-HJKMNP-Z2-9]{5}(-[A-HJKMNP-Z2-9]{5}){3}$`).MatchString(code) {
		t.Fatalf("Code %q, %v", code, err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Error("Rechte:", info, err)
	}
	if again, err := EnsureSetupCode(ctx, cfg, b.server.store); err != nil || again != code {
		t.Errorf("nach einem Neustart %q statt %q, %v", again, code, err)
	}

	// what is wrong stands at its field, and nothing is created
	_, page := b.post("/setup", "/setup", url.Values{"username": {"a!"}, "password": {"kurz"}, "password2": {"kurz"}, "code": {code}})
	_, page = b.get("/setup")
	if !strings.Contains(page, "mindestens 10") && !strings.Contains(page, "10 Zeichen") {
		t.Error("ein kurzes Passwort ohne Meldung")
	}
	form := url.Values{"username": {"admin"}, "password": {"lang-genug-1"}, "password2": {"anders-genug-1"}, "code": {code}}
	res, _ := b.post("/setup", "/setup", form)
	b.leads(res, "/setup")

	// an emptied file opens nothing
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	form.Set("password2", "lang-genug-1")
	form.Set("code", "")
	res, _ = b.post("/setup", "/setup", form)
	b.leads(res, "/setup")
	if has, err := b.server.store.HasUsers(ctx); has || err != nil {
		t.Fatal("ein Konto ohne gültigen Code:", err)
	}

	b.user("admin", "lang-genug-1")
	if code, err := EnsureSetupCode(ctx, cfg, b.server.store); code != "" || err != nil {
		t.Errorf("mit Konto noch ein Code: %q, %v", code, err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("der Code liegt noch da")
	}
}

func TestAddressBehindAProxy(t *testing.T) {
	b := start(t, map[string]string{"TRUSTED_PROXIES": "10.0.0.0/8"})
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 198.51.100.4, 10.0.0.2")
	r.Header.Set("X-Forwarded-Proto", "https")

	r.RemoteAddr = "192.0.2.1:1234" // not trusted: what it says does not count
	if ip := b.server.clientIP(r); ip != "192.0.2.1" || b.server.secure(r) {
		t.Fatalf("fremder Absender: %s", ip)
	}
	r.RemoteAddr = "10.0.0.1:1234"
	if ip := b.server.clientIP(r); ip != "198.51.100.4" || !b.server.secure(r) {
		t.Fatalf("hinter dem Proxy: %s", ip)
	}
}

func TestFilesAreServedButFoldersAreNot(t *testing.T) {
	b := start(t, nil)
	for path, want := range map[string]int{"/pk95/logos/uptime.svg": 200, "/pk95/logos/": 404, "/build/manifest.json": 200, "/up": 200, "/pk95/fehlt.svg": 404} {
		if res, _ := b.get(path); res.StatusCode != want {
			t.Errorf("%s: %d statt %d", path, res.StatusCode, want)
		}
	}
}
