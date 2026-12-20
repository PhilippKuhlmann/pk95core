package tasks

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pk95core/internal/laravel"
	"pk95core/internal/store"
)

func queue(t *testing.T) *Queue {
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
	return New(st)
}

func add(t *testing.T, q *Queue, kind, app string) {
	t.Helper()
	if err := q.Add(context.Background(), kind, app, map[string]string{"von": app}); err != nil {
		t.Fatal(err)
	}
}

func next(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second): // less than the tick: the workers must have been woken
		t.Fatal("kein Auftrag begonnen")
		return ""
	}
}

// Different apps run side by side, tasks of one app and serial kinds one after another.
func TestWhatRunsTogether(t *testing.T) {
	q := queue(t)
	started, release := make(chan string, 9), map[string]chan struct{}{}
	for _, app := range []string{"a", "b", "c", "d"} {
		release[app] = make(chan struct{})
	}
	work := func(_ context.Context, task Task) {
		var o map[string]string
		if err := task.Options(&o); err != nil || o["von"] != task.App {
			t.Errorf("%v %v", o, err)
		}
		started <- task.Kind + task.App
		<-release[task.App]
	}
	q.Handle("sichern", Apps, work)
	q.HandleSerial("update", Apps, work)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)

	add(t, q, "sichern", "a")
	if got := next(t, started); got != "sicherna" {
		t.Fatal(got)
	}
	add(t, q, "sichern", "a") // has to wait
	add(t, q, "sichern", "b")
	if got := next(t, started); got != "sichernb" {
		t.Fatal(got)
	}
	release["b"] <- struct{}{}
	release["a"] <- struct{}{}
	if got := next(t, started); got != "sicherna" {
		t.Fatal(got)
	}
	release["a"] <- struct{}{}

	add(t, q, "update", "c")
	if got := next(t, started); got != "updatec" {
		t.Fatal(got)
	}
	add(t, q, "update", "d")
	select {
	case got := <-started:
		t.Fatal(got, "läuft neben einem anderen Update")
	case <-time.After(50 * time.Millisecond):
	}
	release["c"] <- struct{}{}
	if got := next(t, started); got != "updated" {
		t.Fatal(got)
	}
	release["d"] <- struct{}{}
	cancel()
	if !q.Wait(time.Second) {
		t.Fatal("noch nicht fertig")
	}
	if busy, err := q.Busy(context.Background(), ""); busy || err != nil {
		t.Fatal(busy, err)
	}
}

func TestRestartKeepsWaitingTasksOnly(t *testing.T) {
	q := queue(t)
	var mu sync.Mutex
	var ran []string
	q.Handle("sichern", Apps, func(_ context.Context, task Task) { mu.Lock(); ran = append(ran, task.App); mu.Unlock() })
	add(t, q, "sichern", "lief")
	add(t, q, "sichern", "wartet")
	if _, err := q.store.DB.Exec(`UPDATE tasks SET started_at = 1 WHERE app_id = 'lief'`); err != nil {
		t.Fatal(err)
	}
	if err := q.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if busy, err := q.Busy(context.Background(), Apps); !busy || err != nil {
		t.Fatal(busy, err)
	}
	if busy, err := q.Busy(context.Background(), Quick); busy || err != nil {
		t.Fatal(busy, err)
	}
	for q.next(context.Background(), Apps) {
	}
	if len(ran) != 1 || ran[0] != "wartet" {
		t.Fatal(ran)
	}
}

func TestPanicEndsOnlyTheTask(t *testing.T) {
	q := queue(t)
	q.Direct = true
	q.Handle("kaputt", Quick, func(context.Context, Task) { panic("so ein Pech") })
	add(t, q, "kaputt", "")
	if busy, err := q.Busy(context.Background(), ""); busy || err != nil {
		t.Fatal(busy, err)
	}
	if err := q.Add(context.Background(), "unbekannt", "", nil); err == nil {
		t.Fatal("unbekannte Aufträge gibt es nicht")
	}
}
