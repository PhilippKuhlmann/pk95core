package notify

import (
	"strings"
	"testing"
	"time"

	"pk95core/internal/events"
	"pk95core/internal/store"
)

func (b *bench) at(after time.Duration) {
	b.t.Helper()
	b.store.SetClock(func() time.Time { return time.Date(2026, 11, 8, 10, 41, 0, 0, time.UTC).Add(after) })
	if err := b.Retry(b.t.Context()); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) left() (n int) {
	b.t.Helper()
	if err := b.store.DB.QueryRow(`SELECT count(*) FROM outbox`).Scan(&n); err != nil {
		b.t.Fatal(err)
	}
	return n
}

func alarm(title string) events.Event {
	return events.Event{App: "demo", Type: "monitor.down", Severity: events.Critical, Title: title, Body: "HTTP 502"}
}

func TestAMessageSurvivesAnOutage(t *testing.T) {
	b := setup(t)
	b.channel(Channel{Name: "Telegram"})
	b.channel(Channel{Name: "Hook", Type: "webhook", Config: Config{"url": "https://hooks.example/x"}})
	b.down = true
	b.events.Record(t.Context(), alarm("Webseite ist ausgefallen"))
	eq(t, "warten", b.left(), 2)
	b.at(59 * time.Second)
	b.at(time.Minute)     // second attempt, then two minutes of rest
	b.at(2 * time.Minute) // too early
	b.down = false
	b.at(2 * time.Minute)
	eq(t, "zu früh", len(b.sent), 0)
	b.at(3 * time.Minute)
	eq(t, "zugestellt", len(b.sent), 2)
	eq(t, "nichts mehr übrig", b.left(), 0)
	for _, m := range b.sent {
		late := strings.Contains(m.body, "Verspätet zugestellt, Ereignis vom 08.11.2026")
		eq(t, "Hinweis bei "+m.url, late, !strings.Contains(m.url, "hooks"))
	}
	b.at(time.Hour)
	eq(t, "nur einmal", len(b.sent), 2)
}

func TestMessagesAreGivenUpAfterADay(t *testing.T) {
	b := setup(t)
	b.channel(Channel{Name: "Telegram"})
	b.down = true
	b.events.Record(t.Context(), alarm("Webseite ist ausgefallen"))
	for h := range 24 {
		b.at(time.Duration(h) * time.Hour)
	}
	eq(t, "wartet noch", b.left(), 1)
	b.at(26 * time.Hour)
	eq(t, "aufgegeben", b.left(), 0)
}

// One message a channel refuses for ever does not stop the others.
func TestOneBadMessageDoesNotBlock(t *testing.T) {
	b := setup(t)
	c := b.channel(Channel{Name: "Telegram", Type: "telegram", Config: Config{"bot_token": token, "chat_id": "1"}})
	b.down = true
	b.events.Record(t.Context(), alarm("Erste"))
	b.events.Record(t.Context(), alarm("Zweite"))
	b.refuse = "Erste"
	b.down = false
	for m := range 30 {
		b.at(time.Duration(m) * time.Minute)
	}
	eq(t, "nur die abgelehnte bleibt", b.left(), 1)
	eq(t, "zugestellt", len(b.sent), 1)
	contains := strings.Contains(b.sent[0].body, "Zweite")
	eq(t, "die zweite", contains, true)

	if err := b.Enable(t.Context(), c.ID, false); err != nil {
		t.Fatal(err)
	}
	b.at(5 * time.Hour)
	eq(t, "ausgeschaltet", b.left(), 0)
}

// Core stopped while it was sending: the message goes out after the restart. A deleted channel takes its own along.
func TestStoppedWhileSending(t *testing.T) {
	b := setup(t)
	c := b.channel(Channel{Name: "Telegram"})
	id, err := b.events.Add(t.Context(), events.Event{App: "demo", Type: "x", Severity: events.Info, Title: "Unwichtig"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.DB.Exec(`UPDATE app_events SET severity = 'critical' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	found, err := b.events.Find(t.Context(), `WHERE id = ?`, id)
	if err != nil {
		t.Fatal(err)
	}
	b.note(t.Context(), c, found[0])
	b.at(4 * time.Minute)
	eq(t, "noch beim Senden", len(b.sent), 0)
	b.at(5 * time.Minute)
	eq(t, "nachgeholt", len(b.sent), 1)

	b.note(t.Context(), c, found[0])
	if err := b.Delete(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	eq(t, "mit dem Kanal gelöscht", b.left(), 0)
	b.at(time.Hour)
	if _, err := b.Channel(t.Context(), c.ID); err != store.ErrNotFound {
		t.Error(err)
	}
}
