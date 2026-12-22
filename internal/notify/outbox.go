package notify

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"pk95core/internal/events"
	"pk95core/internal/format"
)

// A message a channel does not take stays in the table "outbox" and is sent again, with growing pauses. So an
// alarm does not get lost while the internet or the mail server is down.

// pauses between the attempts, the last one repeats.
var pauses = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour}

const (
	giveUp = 24 * time.Hour
	// claim is how long a message belongs to the one sending it. When Core stops meanwhile, it goes out after that.
	claim = 5 * time.Minute
)

// letter is an event on its way to one channel.
type letter struct {
	id       int64 // 0 = it could not be stored and is sent only once
	channel  *Channel
	event    events.Event
	attempts int // so far
}

// note stores a message before it is sent for the first time.
func (s *Service) note(ctx context.Context, c *Channel, e events.Event) *letter {
	m := &letter{channel: c, event: e}
	now := s.store.Now()
	res, err := s.store.DB.ExecContext(ctx, `INSERT INTO outbox (channel_id, event_id, next_at, created_at) VALUES (?, ?, ?, ?)`,
		c.ID, e.ID, now.Add(claim).Unix(), now.Unix())
	if err == nil {
		m.id, err = res.LastInsertId()
	}
	if err != nil {
		slog.Error("Benachrichtigung nicht vorgemerkt", "kanal", c.ID, "ereignis", e.ID, "err", err)
	}
	return m
}

// attempt sends a message and says whether it arrived. If not, all that waits for this channel has a pause.
func (s *Service) attempt(ctx context.Context, m *letter) bool {
	err := s.Send(ctx, m.channel, m.event) // its failure is kept with the channel
	if m.id == 0 {
		return err == nil
	}
	if err == nil {
		s.forget(ctx, m.id)
		return true
	}
	next := s.store.Now().Add(pauses[min(m.attempts, len(pauses)-1)]).Unix()
	if _, dberr := s.store.DB.ExecContext(ctx, `UPDATE outbox SET attempts = attempts + (id = ?1),
		next_at = CASE WHEN id = ?1 THEN ?2 ELSE max(next_at, ?2) END WHERE channel_id = ?3`, m.id, next, m.channel.ID); dberr != nil {
		slog.Error("Benachrichtigung nicht erneut vorgemerkt", "kanal", m.channel.ID, "err", dberr)
	}
	return false
}

func (s *Service) forget(ctx context.Context, id int64) {
	if _, err := s.store.DB.ExecContext(ctx, `DELETE FROM outbox WHERE id = ?`, id); err != nil {
		slog.Error("Benachrichtigung nicht abgehakt", "err", err)
	}
}

type waiting struct {
	id, channel, event int64
	attempts           int
}

// due returns the messages whose pause is over. The least tried come first: one that a channel never takes
// must not hold up the others.
func (s *Service) due(ctx context.Context) ([]waiting, error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT id, channel_id, event_id, attempts FROM outbox WHERE next_at <= ? ORDER BY attempts, id`,
		s.store.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []waiting
	for rows.Next() {
		var w waiting
		if err := rows.Scan(&w.id, &w.channel, &w.event, &w.attempts); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Retry sends the messages whose pause is over. Call it every minute.
func (s *Service) Retry(ctx context.Context) error {
	now := s.store.Now()
	res, err := s.store.DB.ExecContext(ctx, `DELETE FROM outbox WHERE created_at < ? AND next_at <= ?`, now.Add(-giveUp).Unix(), now.Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		slog.Warn("Benachrichtigungen nach einem Tag aufgegeben", "anzahl", n)
	}
	list, err := s.due(ctx)
	if err != nil {
		return err
	}
	down := map[int64]bool{}
	for _, w := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if down[w.channel] {
			continue
		}
		c, err := s.Channel(ctx, w.channel)
		if err != nil {
			return err
		}
		found, err := s.events.Find(ctx, `WHERE id = ?`, w.event)
		if err != nil {
			return err
		}
		if len(found) == 0 || !c.Matches(found[0]) { // switched off or no longer wanted
			s.forget(ctx, w.id)
			continue
		}
		e := found[0]
		if c.Type != "webhook" { // that one gets the time anyway
			e.Body = strings.TrimSpace(e.Body + "\n(Verspätet zugestellt, Ereignis vom " + format.DateTime(e.Occurred) + ")")
		}
		if _, err := s.store.DB.ExecContext(ctx, `UPDATE outbox SET next_at = ? WHERE id = ?`, s.store.Now().Add(claim).Unix(), w.id); err != nil {
			return err // without the mark it could go out twice
		}
		down[w.channel] = !s.attempt(ctx, &letter{id: w.id, channel: c, event: e, attempts: w.attempts})
	}
	return nil
}
