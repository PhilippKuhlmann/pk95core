// Package tasks runs work in the background. Waiting tasks stand in the database and survive a
// restart; a task that was running when Core stopped is not repeated.
package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"pk95core/internal/store"
)

// Lanes: long work on apps does not hold up quick things such as notifications.
const (
	Apps  = "apps"
	Quick = "quick"
)

const workers = 2 // per lane

type Task struct {
	ID      int64
	Kind    string
	App     string // only one task at a time per app and lane; "" = no such limit
	options []byte
}

// Options reads what was given to Add.
func (t Task) Options(dst any) error { return json.Unmarshal(t.options, dst) }

type Handler func(context.Context, Task)

type Queue struct {
	store    *store.Store
	handlers map[string]Handler
	lanes    map[string]string // kind → lane
	serial   []string          // kinds that run one at a time
	wake     map[string]chan struct{}
	running  sync.WaitGroup // the workers

	// Direct runs every task at once inside Add (demo and tests).
	Direct bool
	// Hold keeps the waiting tasks of the lane Apps back while it says true. Set it before Start.
	Hold func(context.Context) bool
}

func New(st *store.Store) *Queue {
	return &Queue{store: st, handlers: map[string]Handler{}, lanes: map[string]string{},
		wake: map[string]chan struct{}{Apps: make(chan struct{}, 1), Quick: make(chan struct{}, 1)}}
}

// Handle registers the function for a kind of task, before Start.
func (q *Queue) Handle(kind, lane string, h Handler) {
	q.handlers[kind], q.lanes[kind] = h, lane
}

// HandleSerial is Handle for a kind of which only one task runs at a time, whatever the app.
func (q *Queue) HandleSerial(kind, lane string, h Handler) {
	q.Handle(kind, lane, h)
	q.serial = append(q.serial, kind)
}

// Add queues a task.
func (q *Queue) Add(ctx context.Context, kind, app string, options any) error {
	lane, ok := q.lanes[kind]
	if !ok {
		return errors.New("unbekannter Auftrag " + kind)
	}
	raw, err := json.Marshal(options)
	if err != nil {
		return err
	}
	if _, err := q.store.DB.ExecContext(ctx, `INSERT INTO tasks (lane, kind, app_id, options, created_at) VALUES (?, ?, ?, ?, ?)`,
		lane, kind, app, string(raw), time.Now().Unix()); err != nil {
		return err
	}
	if q.Direct {
		q.RunWaiting(ctx)
		return nil
	}
	q.signal(lane)
	return nil
}

// RunWaiting runs all waiting tasks at once, for Direct and tests.
func (q *Queue) RunWaiting(ctx context.Context) {
	for lane := range q.wake {
		for q.next(context.WithoutCancel(ctx), lane) {
		}
	}
}

// Busy says whether any task waits or runs, in one lane or ("") in all.
func (q *Queue) Busy(ctx context.Context, lane string) (bool, error) {
	var busy bool
	err := q.store.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tasks WHERE ? IN ('', lane))`, lane).Scan(&busy)
	return busy, err
}

// Has says whether a task on this app waits or runs in the lane Apps.
func (q *Queue) Has(ctx context.Context, app string) (bool, error) {
	var has bool
	err := q.store.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tasks WHERE lane = ? AND app_id = ?)`, Apps, app).Scan(&has)
	return has, err
}

// Keep replaces the options of a running task, so it knows how far it was when it begins again.
func (q *Queue) Keep(ctx context.Context, t Task, options any) error {
	raw, err := json.Marshal(options)
	if err != nil {
		return err
	}
	_, err = q.store.DB.ExecContext(ctx, `UPDATE tasks SET options = ? WHERE id = ?`, string(raw), t.ID)
	return err
}

// resumes is how often a task begins again: one that takes Core down with it must not do so for ever.
const resumes = 3

// Recover deals with the tasks that were running when Core stopped. Those of the kinds in again wait for
// another turn, their options count it as "Resumed"; the others are forgotten. Call it before Start.
func (q *Queue) Recover(ctx context.Context, again ...string) error {
	kinds, err := json.Marshal(append([]string{}, again...))
	if err != nil {
		return err
	}
	return q.store.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE started_at IS NOT NULL AND (kind NOT IN (SELECT value FROM json_each(?))
			OR coalesce(json_extract(options, '$.Resumed'), 0) >= ?)`, string(kinds), resumes); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE tasks SET started_at = NULL, options = json_set(options, '$.Resumed', coalesce(json_extract(options, '$.Resumed'), 0) + 1)
			WHERE started_at IS NOT NULL`)
		return err
	})
}

// Start runs the workers until ctx ends; tasks already running go on, see Wait.
func (q *Queue) Start(ctx context.Context) {
	for lane, wake := range q.wake {
		for range workers {
			q.running.Go(func() {
				tick := time.NewTicker(5 * time.Second)
				defer tick.Stop()
				for {
					for ctx.Err() == nil && q.next(context.WithoutCancel(ctx), lane) {
					}
					select {
					case <-ctx.Done():
						return
					case <-wake:
					case <-tick.C:
					}
				}
			})
		}
	}
}

func (q *Queue) signal(lane string) {
	select {
	case q.wake[lane] <- struct{}{}:
	default: // a worker is about to look anyway
	}
}

// Wait gives running tasks some time to end after the context of Start has ended; false when some still run.
func (q *Queue) Wait(d time.Duration) bool {
	done := make(chan struct{})
	go func() { q.running.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// next runs the next waiting task of a lane; false when there is none.
func (q *Queue) next(ctx context.Context, lane string) bool {
	if lane == Apps && q.Hold != nil && q.Hold(ctx) {
		return false
	}
	serial, err := json.Marshal(append([]string{}, q.serial...))
	if err != nil {
		return false
	}
	var t Task
	err = q.store.DB.QueryRowContext(ctx, `UPDATE tasks SET started_at = ? WHERE id = (
			SELECT id FROM tasks t WHERE lane = ? AND started_at IS NULL AND (app_id = '' OR NOT EXISTS (
				SELECT 1 FROM tasks r WHERE r.lane = t.lane AND r.app_id = t.app_id AND r.started_at IS NOT NULL))
				AND (kind NOT IN (SELECT value FROM json_each(?)) OR NOT EXISTS (
				SELECT 1 FROM tasks r WHERE r.kind = t.kind AND r.started_at IS NOT NULL))
			ORDER BY id LIMIT 1)
		RETURNING id, kind, app_id, options`, time.Now().Unix(), lane, string(serial)).Scan(&t.ID, &t.Kind, &t.App, &t.options)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		slog.Error("Nächster Auftrag nicht lesbar", "err", err)
		return false
	}
	defer func() {
		if v := recover(); v != nil {
			slog.Error("Auftrag abgebrochen", "kind", t.Kind, "app", t.App, "err", v, "stack", string(debug.Stack()))
		}
		if _, err := q.store.DB.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, t.ID); err != nil {
			slog.Error("Auftrag nicht abgeschlossen", "err", err)
		}
	}()
	q.signal(lane) // the next one may run beside this one
	if h := q.handlers[t.Kind]; h != nil {
		h(ctx, t)
	}
	return true
}
