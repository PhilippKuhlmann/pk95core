// Package notify sends events to the channels the user set up: Telegram, e-mail, ntfy and webhook.
package notify

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"pk95core/internal/events"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

// Type is a kind of channel with its name for people.
type Type struct{ Key, Name string }

var Types = []Type{{"telegram", "Telegram"}, {"email", "E-Mail"}, {"ntfy", "ntfy"}, {"webhook", "Webhook"}}

// Secrets are the keys of a Config that are never shown again.
var Secrets = []string{"bot_token", "password", "token"}

// Config holds what a channel needs, by key:
//
//	telegram  bot_token, chat_id
//	email     host, port, encryption (tls, ssl, none), username, password, from, to
//	ntfy      url, topic, token
//	webhook   url
type Config map[string]string

// UnmarshalJSON also takes numbers, 1.x stores the port as one.
func (c *Config) UnmarshalJSON(raw []byte) error {
	var values map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&values); err != nil {
		return err
	}
	*c = Config{}
	for k, v := range values {
		if v != nil {
			(*c)[k] = fmt.Sprint(v)
		}
	}
	return nil
}

// Channel is a way to reach the user, with a filter for the events it gets.
type Channel struct {
	ID          int64
	Name, Type  string
	Config      Config
	Enabled     bool
	MinSeverity string
	Apps        []string // empty = all
	Types       []string // empty = all, "monitor.*" is possible
	LastSuccess time.Time
	LastFailure time.Time
	Error       string // of the last failure
}

// Matches says whether the channel wants an event.
func (c *Channel) Matches(e events.Event) bool {
	if !c.Enabled || events.Rank(e.Severity) < events.Rank(c.MinSeverity) {
		return false
	}
	if len(c.Apps) > 0 && !slices.Contains(c.Apps, e.App) {
		return false
	}
	return len(c.Types) == 0 || slices.ContainsFunc(c.Types, func(pattern string) bool {
		ok, _ := path.Match(pattern, e.Type)
		return ok
	})
}

const task = "notify"

// Service knows the channels.
type Service struct {
	store  *store.Store
	events *events.Log
	name   func(ctx context.Context, appID string) string
	http   *http.Client
	mail   func(ctx context.Context, c Config, subject, text string) error // replaced in tests
}

// New returns the service and lets it deliver every new event. name gives an app's name for people,
// transport replaces the network in tests (normally nil).
func New(st *store.Store, log *events.Log, queue *tasks.Queue, name func(context.Context, string) string, transport http.RoundTripper) *Service {
	s := &Service{store: st, events: log, name: name, http: &http.Client{Transport: transport, Timeout: 15 * time.Second}, mail: sendMail}
	queue.Handle(task, tasks.Quick, func(ctx context.Context, t tasks.Task) {
		var id int64
		err := t.Options(&id)
		if err == nil {
			err = s.deliver(ctx, id)
		}
		if err != nil {
			slog.Error("Ereignis nicht zugestellt", "id", id, "err", err)
		}
	})
	log.Deliver = func(ctx context.Context, id int64) error { return queue.Add(ctx, task, "", id) }
	return s
}

// deliver sends an event to all channels that want it.
func (s *Service) deliver(ctx context.Context, id int64) error {
	found, err := s.events.Find(ctx, `WHERE id = ?`, id)
	if err != nil || len(found) == 0 {
		return err
	}
	channels, err := s.Channels(ctx)
	if err != nil {
		return err
	}
	// all of them are noted before the first is sent: Core may stop at any moment
	var letters []*letter
	for _, c := range channels {
		if c.Matches(found[0]) {
			letters = append(letters, s.note(ctx, c, found[0]))
		}
	}
	for _, m := range letters {
		s.attempt(ctx, m)
	}
	return nil
}

// Test sends a message that shows whether the channel works.
func (s *Service) Test(ctx context.Context, c *Channel) error {
	return s.Send(ctx, c, events.Event{App: events.Core, Type: "core.test", Severity: events.Info, Title: "Testnachricht",
		Body: "Der Kanal „" + c.Name + "“ funktioniert.", Occurred: s.store.Now()})
}

// Send sends one event to one channel and keeps the result with the channel. The error holds no secrets.
func (s *Service) Send(ctx context.Context, c *Channel, e events.Event) error {
	err := s.send(ctx, c, e)
	now := s.store.Now()
	set, args := `last_success_at = ?`, []any{store.DBTime(now)}
	if err != nil {
		message := strings.ToValidUTF8(err.Error(), "")
		for _, key := range Secrets {
			if secret := c.Config[key]; len(secret) >= 4 {
				message = strings.ReplaceAll(message, secret, "***")
			}
		}
		err = errors.New(cut(message, 500))
		set, args = `last_error_at = ?, last_error = ?`, append(args, err.Error())
	}
	if _, dberr := s.store.DB.ExecContext(ctx, `UPDATE notification_channels SET `+set+`, updated_at = ? WHERE id = ?`,
		append(args, store.DBTime(now), c.ID)...); dberr != nil {
		slog.Error("Ergebnis des Kanals nicht gespeichert", "kanal", c.ID, "err", dberr)
	}
	return err
}

var icons = map[string]string{events.Info: "ℹ️", events.Warning: "🟠", events.Critical: "🔴"}

func (s *Service) send(ctx context.Context, c *Channel, e events.Event) error {
	app := "PK95 Core"
	if e.App != events.Core {
		app = s.name(ctx, e.App)
	}
	title := app + ": " + e.Title
	text := strings.TrimSpace(icons[e.Severity] + " " + title + "\n" + e.Body)

	switch c.Type {
	case "telegram":
		return s.postJSON(ctx, "Telegram", "https://api.telegram.org/bot"+c.Config["bot_token"]+"/sendMessage",
			map[string]any{"chat_id": c.Config["chat_id"], "text": text, "disable_web_page_preview": true})
	case "ntfy":
		server := strings.TrimRight(c.Config["url"], "/")
		if server == "" {
			server = "https://ntfy.sh"
		}
		body := e.Body
		if body == "" {
			body = e.Title
		}
		h := http.Header{"Content-Type": {"text/plain"}, "Title": {header(title)}, "Priority": {"3"}, "Tags": {"information_source"}}
		switch e.Severity {
		case events.Warning:
			h["Priority"], h["Tags"] = []string{"4"}, []string{"warning"}
		case events.Critical:
			h["Priority"], h["Tags"] = []string{"5"}, []string{"rotating_light"}
		}
		if token := c.Config["token"]; token != "" {
			h.Set("Authorization", "Bearer "+token)
		}
		return s.post(ctx, "ntfy", server+"/"+url.PathEscape(c.Config["topic"]), h, []byte(body))
	case "webhook":
		payload := map[string]any{"app": e.App, "app_name": app, "type": e.Type, "severity": e.Severity, "title": e.Title,
			"body": nil, "data": nil, "occurred_at": e.Occurred.UTC().Format("2006-01-02T15:04:05-07:00")}
		if e.Body != "" {
			payload["body"] = e.Body
		}
		if len(e.Data) > 0 {
			payload["data"] = e.Data
		}
		return s.postJSON(ctx, "Webhook", c.Config["url"], payload)
	case "email":
		return s.mail(ctx, c.Config, "[PK95] "+title, text)
	}
	return fmt.Errorf("Unbekannter Kanaltyp %s", c.Type)
}

func (s *Service) postJSON(ctx context.Context, what, address string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return s.post(ctx, what, address, http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}}, raw)
}

func (s *Service) post(ctx context.Context, what, address string, h http.Header, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("Die Adresse für %s ist ungültig.", what)
	}
	req.Header = h
	req.Header.Set("User-Agent", "PK95-Core")
	res, err := s.http.Do(req)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err // without the address, it can hold secrets
		}
		return fmt.Errorf("%s nicht erreichbar: %w", what, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10)) // only for the message
	if res.StatusCode/100 == 2 {
		return nil
	}
	var answer struct{ Description, Error any }
	json.Unmarshal(raw, &answer)
	detail, ok := answer.Description.(string)
	if !ok {
		detail, ok = answer.Error.(string)
	}
	if !ok {
		detail = cut(strings.TrimSpace(string(raw)), 200)
	}
	if detail != "" {
		detail = ": " + detail
	}
	return fmt.Errorf("%s antwortet mit HTTP %d%s", what, res.StatusCode, detail)
}

// header makes a text fit for a header: one line, other than ASCII as RFC 2047 says.
func header(v string) string {
	v = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, v)
	if strings.ContainsFunc(v, func(r rune) bool { return r > 0x7f }) {
		return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(v)) + "?="
	}
	return v
}

func cut(v string, max int) string {
	if r := []rune(v); len(r) > max {
		return string(r[:max])
	}
	return v
}

// ---- table notification_channels ---------------------------------------------------------------------

// Channels returns all channels by name.
func (s *Service) Channels(ctx context.Context) ([]*Channel, error) {
	return s.find(ctx, `ORDER BY name`)
}

// Channel returns store.ErrNotFound when there is none.
func (s *Service) Channel(ctx context.Context, id int64) (*Channel, error) {
	found, err := s.find(ctx, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, store.ErrNotFound
	}
	return found[0], nil
}

func (s *Service) find(ctx context.Context, where string, args ...any) ([]*Channel, error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT id, name, type, config, enabled, min_severity, apps, types,
		last_success_at, last_error_at, coalesce(last_error, '') FROM notification_channels `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Channel
	for rows.Next() {
		c := &Channel{}
		var config string
		var apps, types sql.NullString
		var success, failure store.Time
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &config, &c.Enabled, &c.MinSeverity, &apps, &types, &success, &failure, &c.Error); err != nil {
			return nil, err
		}
		c.LastSuccess, c.LastFailure = success.Time, failure.Time
		if config, err = s.store.Crypt.Decrypt(config); err == nil {
			err = json.Unmarshal([]byte(config), &c.Config)
		}
		for raw, dst := range map[*sql.NullString]*[]string{&apps: &c.Apps, &types: &c.Types} {
			if err == nil && raw.Valid {
				err = json.Unmarshal([]byte(raw.String), dst)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("Kanal %s: %w", c.Name, err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Save creates the channel (ID 0) or changes it.
func (s *Service) Save(ctx context.Context, c *Channel) error {
	stored := map[string]any{}
	for key, value := range c.Config {
		stored[key] = value
		if n, err := strconv.Atoi(value); key == "port" && err == nil {
			stored[key] = n // a number in 1.x
		}
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	config, err := s.store.Crypt.Encrypt(string(raw))
	if err != nil {
		return err
	}
	list := func(v []string) any {
		if len(v) == 0 {
			return nil
		}
		raw, _ := json.Marshal(v)
		return string(raw)
	}
	now := store.DBTime(s.store.Now())
	values := []any{c.Name, c.Type, config, c.Enabled, c.MinSeverity, list(c.Apps), list(c.Types), now}
	if c.ID != 0 {
		_, err := s.store.DB.ExecContext(ctx, `UPDATE notification_channels SET name = ?, type = ?, config = ?, enabled = ?, min_severity = ?,
			apps = ?, types = ?, updated_at = ? WHERE id = ?`, append(values, c.ID)...)
		return err
	}
	res, err := s.store.DB.ExecContext(ctx, `INSERT INTO notification_channels (name, type, config, enabled, min_severity, apps, types,
		updated_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(values, now)...)
	if err == nil {
		c.ID, err = res.LastInsertId()
	}
	return err
}

// Enable switches a channel on or off.
func (s *Service) Enable(ctx context.Context, id int64, on bool) error {
	_, err := s.store.DB.ExecContext(ctx, `UPDATE notification_channels SET enabled = ?, updated_at = ? WHERE id = ?`, on, store.DBTime(s.store.Now()), id)
	return err
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	_, err := s.store.DB.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	return err
}
