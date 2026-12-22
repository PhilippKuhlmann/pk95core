package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pk95core/internal/events"
	"pk95core/internal/laravel"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

type sent struct {
	url, body string
	header    http.Header
}

type bench struct {
	*Service
	t      *testing.T
	sent   []sent
	down   bool
	refuse string // answers messages with this text with an error
}

func (b *bench) RoundTrip(r *http.Request) (*http.Response, error) {
	if b.down {
		return nil, errors.New("connection refused")
	}
	raw, _ := io.ReadAll(r.Body)
	if b.refuse != "" && strings.Contains(string(raw), b.refuse) {
		return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	}
	b.sent = append(b.sent, sent{r.URL.String(), string(raw), r.Header})
	status, answer := 200, `{"ok":true}`
	if strings.Contains(r.URL.Path, "fail") {
		status, answer = 400, `{"ok":false,"description":"Bad Request: chat not found at `+r.URL.Path+`"}`
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(answer))}, nil
}

func setup(t *testing.T) *bench {
	t.Helper()
	crypt, err := laravel.NewCrypt(laravel.NewAppKey())
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite"), crypt, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.SetClock(func() time.Time { return time.Date(2026, 11, 8, 10, 41, 0, 0, time.UTC) })
	q := tasks.New(st)
	q.Direct = true
	b := &bench{t: t}
	b.Service = New(st, events.New(st), q, func(_ context.Context, id string) string { return map[string]string{"demo": "Demo-App"}[id] }, b)
	return b
}

const token = "123456:ABCDEFGHIJKLMNOPQRSTUV"

func (b *bench) channel(c Channel) *Channel {
	b.t.Helper()
	if c.Type == "" {
		c.Type, c.Config = "telegram", Config{"bot_token": token, "chat_id": "42"}
	}
	if c.MinSeverity == "" {
		c.MinSeverity = events.Warning
	}
	c.Enabled = true
	if err := b.Save(b.t.Context(), &c); err != nil {
		b.t.Fatal(err)
	}
	return &c
}

func (b *bench) reload(c *Channel) *Channel {
	b.t.Helper()
	c, err := b.Channel(b.t.Context(), c.ID)
	if err != nil {
		b.t.Fatal(err)
	}
	return c
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %v statt %v", what, got, want)
	}
}

func TestEventsGoToMatchingChannelsOnly(t *testing.T) {
	b := setup(t)
	tg := b.channel(Channel{Name: "Telegram"})
	b.channel(Channel{Name: "Nur Uptime", Type: "webhook", Config: Config{"url": "https://hooks.example/uptime"}, Apps: []string{"uptime"}})
	b.channel(Channel{Name: "Nur Updates", Type: "webhook", Config: Config{"url": "https://hooks.example/updates"}, Types: []string{"core.update.*"}, MinSeverity: events.Info})
	off := b.channel(Channel{Name: "Aus"})
	if err := b.Enable(t.Context(), off.ID, false); err != nil {
		t.Fatal(err)
	}

	b.events.Record(t.Context(), events.Event{App: "demo", Type: "item.created", Severity: events.Info, Title: "Unwichtig"})
	eq(t, "gesendet", len(b.sent), 0)
	b.events.Record(t.Context(), events.Event{App: "demo", Type: "monitor.down", Severity: events.Critical, Title: "Webseite ist ausgefallen", Body: "HTTP 502"})
	if len(b.sent) != 1 {
		t.Fatalf("%d Nachrichten statt einer", len(b.sent))
	}
	eq(t, "Adresse", b.sent[0].url, "https://api.telegram.org/bot"+token+"/sendMessage")
	var message map[string]any
	json.Unmarshal([]byte(b.sent[0].body), &message)
	eq[any](t, "Empfänger", message["chat_id"], "42")
	eq[any](t, "Text", message["text"], "🔴 Demo-App: Webseite ist ausgefallen\nHTTP 502")
	if b.reload(tg).LastSuccess.IsZero() {
		t.Error("Erfolg nicht festgehalten")
	}

	b.events.Record(t.Context(), events.Event{App: events.Core, Type: "core.update.done", Title: "Uptime wurde aktualisiert"})
	eq(t, "Webhook", b.sent[1].body, `{"app":"core","app_name":"PK95 Core","body":null,"data":null,"occurred_at":"2026-11-08T10:41:00+00:00",`+
		`"severity":"info","title":"Uptime wurde aktualisiert","type":"core.update.done"}`)
}

func TestNtfyAndFailuresWithoutSecrets(t *testing.T) {
	b := setup(t)
	b.channel(Channel{Name: "ntfy", Type: "ntfy", Config: Config{"url": "https://ntfy.example/", "topic": "pk95", "token": "tk_geheim123"}, MinSeverity: events.Info})
	broken := b.channel(Channel{Name: "Kaputt", Type: "telegram", Config: Config{"bot_token": "999:failfailfailfailfailfailfail", "chat_id": "1"}})
	b.events.Record(t.Context(), events.Event{App: events.Core, Type: "core.app.failed", Severity: events.Critical, Title: "Uptime ist gestört", Body: "Exit 1"})

	var ntfy sent
	for _, s := range b.sent {
		if strings.HasPrefix(s.url, "https://ntfy.example") {
			ntfy = s
		}
	}
	eq(t, "Adresse", ntfy.url, "https://ntfy.example/pk95")
	eq(t, "Text", ntfy.body, "Exit 1")
	eq(t, "Titel", ntfy.header.Get("Title"), "=?UTF-8?B?UEs5NSBDb3JlOiBVcHRpbWUgaXN0IGdlc3TDtnJ0?=")
	eq(t, "Dringlichkeit", ntfy.header.Get("Priority"), "5")
	eq(t, "Anmeldung", ntfy.header.Get("Authorization"), "Bearer tk_geheim123")

	broken = b.reload(broken)
	if broken.LastFailure.IsZero() || !strings.Contains(broken.Error, "Telegram antwortet mit HTTP 400: Bad Request: chat not found") {
		t.Errorf("Fehler nicht festgehalten: %q", broken.Error)
	}
	if strings.Contains(broken.Error, "failfail") {
		t.Errorf("das Geheimnis steht in der Meldung: %q", broken.Error)
	}

	b.down = true
	if err := b.Test(t.Context(), broken); err == nil || err.Error() != "Telegram nicht erreichbar: connection refused" {
		t.Errorf("nicht erreichbar: %v", err)
	}
}

func TestChannelsOf1x(t *testing.T) {
	b := setup(t)
	config, err := b.store.Crypt.Encrypt(`{"host":"smtp.example","port":587,"encryption":"tls","username":"u","password":"p","from":"core@example.org","to":"admin@example.org"}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.DB.Exec(`INSERT INTO notification_channels (name, type, config, enabled, min_severity, apps, types, created_at)
		VALUES ('Mail', 'email', ?, 1, 'warning', NULL, '["monitor.*","core.*"]', '2026-11-08 10:00:00')`, config); err != nil {
		t.Fatal(err)
	}
	var used Config
	var subject, text string
	b.mail = func(_ context.Context, c Config, s, body string) error { used, subject, text = c, s, body; return nil }
	b.events.Record(t.Context(), events.Event{App: events.Core, Type: "core.backup.failed", Severity: events.Critical, Title: "Sicherung fehlgeschlagen", Body: "tar: disk full"})
	eq(t, "Port", used["port"], "587")
	eq(t, "Betreff", subject, "[PK95] PK95 Core: Sicherung fehlgeschlagen")
	eq(t, "Text", text, "🔴 PK95 Core: Sicherung fehlgeschlagen\ntar: disk full")

	list, err := b.Channels(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	eq(t, "Filter", strings.Join(list[0].Types, " "), "monitor.* core.*")
	list[0].Name = "Mail privat"
	if err := b.Save(t.Context(), list[0]); err != nil {
		t.Fatal(err)
	}
	eq(t, "Name", b.reload(list[0]).Name, "Mail privat")
	eq(t, "Passwort bleibt", b.reload(list[0]).Config["password"], "p")
	if err := b.Delete(t.Context(), list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Channel(t.Context(), list[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("nach dem Löschen: %v", err)
	}
}

// mailServer takes one mail and returns all it was told.
func mailServer(t *testing.T, features ...string) (Config, <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	out := make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var all strings.Builder
		defer func() { out <- all.String() }()
		say := func(v string) { io.WriteString(conn, v+"\r\n") }
		say("220 bereit")
		lines, data := bufio.NewScanner(conn), false
		for lines.Scan() {
			line := lines.Text()
			all.WriteString(line + "\n")
			switch verb, _, _ := strings.Cut(line, " "); {
			case data && line == ".":
				data = false
				say("250 angenommen")
			case data:
			case verb == "EHLO":
				say("250-smtp.example")
				for _, f := range features {
					say("250-" + f)
				}
				say("250 8BITMIME")
			case verb == "AUTH" && strings.HasPrefix(line, "AUTH LOGIN"):
				say("334 VXNlcm5hbWU6")
			case line == "dQ==":
				say("334 UGFzc3dvcmQ6")
			case line == "cA==" || verb == "AUTH":
				say("235 angemeldet")
			case verb == "DATA":
				data = true
				say("354 los")
			case verb == "QUIT":
				say("221 bis bald")
				return
			default:
				say("250 ok")
			}
		}
	}()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	return Config{"host": host, "port": port, "encryption": "none", "username": "u", "password": "p", "from": "core@example.org", "to": "admin@example.org"}, out
}

func TestMail(t *testing.T) {
	for _, methods := range []string{"PLAIN LOGIN", "LOGIN"} {
		c, told := mailServer(t, "AUTH "+methods)
		if err := sendMail(t.Context(), c, "[PK95] Gerät\r\nBcc: x@example.org", "Zeile 1\n.Zeile 2 — grün"); err != nil {
			t.Fatal(err)
		}
		all := <-told
		if strings.Contains(methods, "PLAIN") && !strings.Contains(all, "AUTH PLAIN AHUAcA==") {
			t.Errorf("keine Anmeldung: %s", all)
		}
		for _, part := range []string{"MAIL FROM:<core@example.org>", "RCPT TO:<admin@example.org>"} {
			if !strings.Contains(all, part) {
				t.Errorf("%s fehlt: %s", part, all)
			}
		}
		_, data, _ := strings.Cut(all, "DATA\n")
		m, err := mail.ReadMessage(strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if m.Header.Get("Bcc") != "" {
			t.Error("eine Kopfzeile ließ sich einschleusen")
		}
		body, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
		if !strings.Contains(string(body), "Zeile 1") || !strings.Contains(string(body), ".Zeile 2 — grün") {
			t.Errorf("Text: %q", body)
		}
	}
}

func TestAPasswordNeverGoesOverAnOpenConnection(t *testing.T) {
	c, told := mailServer(t, "AUTH PLAIN")
	c["encryption"] = "tls"
	if err := sendMail(t.Context(), c, "x", "y"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("Fehler: %v", err)
	}
	if all := <-told; strings.Contains(all, "AUTH") {
		t.Errorf("das Passwort ging hinaus: %s", all)
	}
}
