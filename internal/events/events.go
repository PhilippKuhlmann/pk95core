// Package events keeps what happened in the apps and in Core itself: "monitor.down" from PK95
// Uptime, "core.app.unhealthy", "core.update.failed" and so on.
package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"time"

	"pk95core/internal/store"
)

// Core is the app id of events Core reports about itself.
const Core = "core"

// Severities, from harmless to urgent.
const (
	Info     = "info"
	Warning  = "warning"
	Critical = "critical"
)

// Rank orders the severities; an unknown one counts as info.
func Rank(severity string) int {
	switch severity {
	case Critical:
		return 2
	case Warning:
		return 1
	}
	return 0
}

type Event struct {
	ID       int64
	App      string
	Type     string
	Severity string
	Title    string
	Body     string
	Data     map[string]any
	Occurred time.Time // zero = now
	Created  time.Time
}

type Log struct {
	store *store.Store
	// Deliver hands a new event to the notification channels.
	Deliver func(ctx context.Context, id int64) error
}

func New(st *store.Store) *Log { return &Log{store: st} }

// Record stores an event and has it delivered. Events report on other work, so a failure here is
// only logged and never stops that work.
func (l *Log) Record(ctx context.Context, e Event) int64 {
	id, err := l.Add(ctx, e)
	if err != nil {
		slog.Error("Ereignis nicht gespeichert", "type", e.Type, "app", e.App, "err", err)
	}
	return id
}

// Add is Record for callers that want to know whether it worked.
func (l *Log) Add(ctx context.Context, e Event) (int64, error) {
	if e.Severity != Warning && e.Severity != Critical {
		e.Severity = Info
	}
	if r := []rune(e.Title); len(r) > 255 {
		e.Title = string(r[:255])
	}
	now := l.store.Now()
	if e.Occurred.IsZero() {
		e.Occurred = now
	}
	var data any
	if len(e.Data) > 0 {
		raw, err := json.Marshal(e.Data)
		if err != nil {
			return 0, err
		}
		data = string(raw)
	}
	res, err := l.store.DB.ExecContext(ctx, `INSERT INTO app_events (app_id, type, severity, title, body, data, occurred_at, created_at)
		VALUES (?, ?, ?, ?, nullif(?, ''), ?, ?, ?)`, e.App, e.Type, e.Severity, e.Title, e.Body, data, store.DBTime(e.Occurred), store.DBTime(now))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err == nil && l.Deliver != nil {
		err = l.Deliver(ctx, id)
	}
	return id, err
}

const columns = `id, app_id, type, severity, title, coalesce(body, ''), data, occurred_at, created_at`

// Find returns events; where is the part of the query after SELECT … FROM app_events.
func (l *Log) Find(ctx context.Context, where string, args ...any) ([]Event, error) {
	rows, err := l.store.DB.QueryContext(ctx, `SELECT `+columns+` FROM app_events `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var data sql.NullString
		var occurred, created store.Time
		if err := rows.Scan(&e.ID, &e.App, &e.Type, &e.Severity, &e.Title, &e.Body, &data, &occurred, &created); err != nil {
			return nil, err
		}
		e.Occurred, e.Created = occurred.Time, created.Time
		if data.Valid {
			json.Unmarshal([]byte(data.String), &e.Data) // only shown: without it the event still counts
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Apps returns the ids of all senders, also of apps that are no longer installed.
func (l *Log) Apps(ctx context.Context) ([]string, error) {
	rows, err := l.store.DB.QueryContext(ctx, `SELECT DISTINCT app_id FROM app_events ORDER BY app_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
