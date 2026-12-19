package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/automation"
	"pk95core/internal/catalog"
	"pk95core/internal/certsync"
	"pk95core/internal/config"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/notify"
	"pk95core/internal/registry"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("kein Netz")
}

// appNet are the apps on the network: answers by "dns /api/stats" or, for changes, "dns PUT /api/settings",
// as JSON, as the code of an error, a refusal, an error of the network or a function of what was sent or asked. An app without any answer does not react at all.
type appNet struct {
	mu      sync.Mutex
	list    *catalog.Catalog
	answers map[string]any
	asked   []string
	auth    string // of the latest request
	sent    []sent // the changes, in order
}

// sent is a change an app was asked for.
type sent struct {
	what string // "uptime POST /api/monitors"
	body map[string]any
}

// nothing is an answer without content.
var nothing = refusal{status: 204}

// refusal is an error of an app with its text and the fields it names.
type refusal struct {
	status int
	body   map[string]any
}

func (n *appNet) RoundTrip(r *http.Request) (*http.Response, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, a := range n.list.All() {
		if a.BaseURL() != r.URL.Scheme+"://"+r.URL.Host {
			continue
		}
		there := false
		for k := range n.answers {
			there = there || strings.HasPrefix(k, a.ID+" ")
		}
		if !there {
			break
		}
		n.asked, n.auth = append(n.asked, a.ID+" "+r.URL.RequestURI()), r.Header.Get("Authorization")
		status, answer := 200, n.answers[a.ID+" "+r.URL.Path]
		if r.Method != http.MethodGet {
			what := a.ID + " " + r.Method + " " + r.URL.Path
			if v, ok := n.answers[what]; ok {
				answer = v
			}
			body := map[string]any{}
			if r.Body != nil {
				json.NewDecoder(r.Body).Decode(&body)
			}
			n.sent = append(n.sent, sent{what, body})
			if reply, ok := answer.(func(map[string]any) any); ok {
				answer = reply(body)
			}
		}
		if reply, ok := answer.(func(*http.Request) any); ok {
			answer = reply(r)
		}
		switch v := answer.(type) {
		case error:
			return nil, v
		case nil:
			status, answer = 404, map[string]any{"error": "unbekannt"}
		case int:
			status, answer = v, map[string]any{"error": "unbekannt"}
		case refusal:
			status, answer = v.status, v.body
		case file:
			return &http.Response{StatusCode: status, Header: v.header, Body: io.NopCloser(strings.NewReader(v.content)), Request: r}, nil
		}
		raw, err := json.Marshal(answer)
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, err
	}
	return noNetwork{}.RoundTrip(r)
}

// last is the latest change of that kind an app was asked for, nil without one.
func (n *appNet) last(what string) map[string]any {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i := len(n.sent) - 1; i >= 0; i-- {
		if n.sent[i].what == what {
			return n.sent[i].body
		}
	}
	return nil
}

// connect gives the server its services, with apps that do not answer until a test says so.
func connect(t *testing.T, cfg *config.Config, st *store.Store, d *engine, net *appNet) (Services, *tasks.Queue) {
	t.Helper()
	list, err := catalog.Load(os.DirFS("../../catalog"), catalog.Options{BindRoot: cfg.BindRoot, HostAddress: cfg.HostAddress})
	if err != nil {
		t.Fatal(err)
	}
	net.list, net.answers = list, map[string]any{}
	q := tasks.New(st)
	q.Direct = true
	log := events.New(st)
	engine := docker.New("/var/run/docker.sock", "v1.44", time.Minute, d)
	s := Services{Events: log, Certsync: certsync.New(cfg.DataDir, engine, "alpine:3.21"), Apps: apps.New(apps.Options{Config: cfg, Store: st, Catalog: list, Events: log, Tasks: q, Modules: apps.Modules, Transport: net,
		Docker: engine, Registry: registry.New(noNetwork{})})}
	s.Notify = notify.New(st, log, q, s.Apps.NameOf, noNetwork{})
	s.Automation = automation.New(automation.Options{Store: st, Apps: s.Apps, Events: log, Tasks: q, Transport: noNetwork{}})
	return s, q
}

// app installs an app and returns its token.
func (b *browser) app(id string) string {
	b.t.Helper()
	token := strings.Repeat(id, 48)[:48]
	secret, err := b.server.store.Crypt.Encrypt(token)
	if err == nil {
		_, err = b.server.store.DB.Exec(`INSERT INTO installed_apps (app_id, status, tag, token) VALUES (?, 'running', '1.0.0', ?)`, id, secret)
	}
	if err != nil {
		b.t.Fatal(err)
	}
	return token
}

func (b *browser) api(method, path, token, body string) (int, map[string]any) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.base+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		b.t.Fatalf("%s: %v", path, err)
	}
	return res.StatusCode, out
}

func (b *browser) lastEvent() events.Event {
	b.t.Helper()
	list, err := b.server.Events.Find(b.t.Context(), `ORDER BY id DESC LIMIT 1`)
	if err != nil || len(list) == 0 {
		b.t.Fatal("kein Ereignis", err)
	}
	return list[0]
}

func TestAppsReportEventsWithTheirToken(t *testing.T) {
	b := start(t, nil)
	b.now = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	token := b.app("uptime")
	b.app("dns")
	good := `{"type":"x","severity":"info","title":"x"}`
	for _, wrong := range []string{"", "kurz", strings.Repeat("a", 48)} {
		if code, out := b.api("POST", "/api/v1/events", wrong, good); code != 401 || out["error"] != "Ungültiger Service-Token" {
			t.Errorf("Schlüssel %q: %d %v", wrong, code, out)
		}
	}
	code, out := b.api("POST", "/api/v1/events", token, `{"type":"Bad Type","severity":"loud","title":" ","body":5,"occurred_at":"gestern"}`)
	fields, _ := out["fields"].(map[string]any)
	if code != 422 || len(fields) != 5 {
		t.Errorf("ungültiges Ereignis: %d %v", code, out)
	}
	if code, _ := b.api("POST", "/api/v1/events", token, `kein JSON`); code != 422 {
		t.Errorf("kein JSON: %d", code)
	}

	code, out = b.api("POST", "/api/v1/events", token, `{"type":"monitor.down","severity":"critical","title":"Webseite ist ausgefallen","body":"HTTP 502",
		"data":{"monitorId":"m1"},"occurred_at":"2026-11-08T11:41:00+01:00"}`)
	e := b.lastEvent()
	if code != 202 || out["id"] != float64(e.ID) {
		t.Errorf("Antwort %d %v", code, out)
	}
	if e.App != "uptime" || e.Severity != events.Critical || e.Body != "HTTP 502" || e.Data["monitorId"] != "m1" ||
		!e.Occurred.Equal(time.Date(2026, 11, 8, 10, 41, 0, 0, time.UTC)) {
		t.Errorf("gespeichert: %+v", e)
	}

	// a clock that is ahead, an empty list as PHP writes an empty object, no time at all
	b.api("POST", "/api/v1/events", token, `{"type":"x","severity":"info","title":"x","data":[],"occurred_at":"2030-01-01T00:00:00Z"}`)
	if e := b.lastEvent(); !e.Occurred.Equal(b.now) || e.Data != nil {
		t.Errorf("gespeichert: %+v", e)
	}
	for range 120 {
		code, _ = b.api("POST", "/api/v1/events", token, good)
	}
	if code != 429 {
		t.Errorf("nach 120 Ereignissen: %d", code)
	}
	b.now = b.now.Add(2 * time.Minute)
	if code, _ = b.api("POST", "/api/v1/events", token, good); code != 202 {
		t.Errorf("eine Minute später: %d", code)
	}
}

func TestAnEventStartsTheAutomation(t *testing.T) {
	b := start(t, nil)
	code, _ := b.api("POST", "/api/v1/events", b.app("proxapps"), `{"type":"deployment.succeeded","severity":"info","title":"x",
		"data":{"deploymentId":7,"appName":"Nextcloud","hostname":"nextcloud","domain":"","proxyUrl":"http://10.0.0.60:11000"}}`)
	links, err := b.server.Automation.Links(t.Context())
	if code != 202 || err != nil || len(links) != 1 || links[0].Name != "Nextcloud" || links[0].State != automation.Failed {
		t.Errorf("%d %v %v", code, links, err)
	}
}

func TestContext(t *testing.T) {
	b := start(t, nil)
	token := b.app("proxapps")
	b.app("proxy")
	if err := b.server.store.PutSetting(t.Context(), "automation_base_domain", "example.de"); err != nil {
		t.Fatal(err)
	}
	if code, _ := b.api("GET", "/api/v1/context", "", ""); code != 401 {
		t.Errorf("ohne Schlüssel: %d", code)
	}
	code, out := b.api("GET", "/api/v1/context", token, "")
	if code != 200 || len(out) != 3 || out["base_domain"] != "example.de" || out["proxy"] != true || out["uptime"] != false {
		t.Errorf("%d %v", code, out)
	}
	if code, out := b.api("GET", "/api/v2/anderes", token, ""); code != 404 || out["error"] == nil {
		t.Errorf("unbekannt: %d %v", code, out)
	}
}
