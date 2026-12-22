package apps

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pk95core/internal/docker"
)

// What must not cost data: a step of an update or a restore that fails, and a Core that stops in the middle.

func (b *bench) up() bool {
	return b.containers["pk95-demo"] != nil && b.containers["pk95-demo"].running
}

func (b *bench) waiting() (n int) {
	b.t.Helper()
	b.must(b.store.DB.QueryRow(`SELECT count(*) FROM tasks`).Scan(&n))
	return n
}

func TestUpdateWithoutImageTouchesNothing(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	before := b.containers["pk95-demo"]
	b.pullError = "no such host"
	b.must(b.QueueUpdate(b.ctx, "demo", "2.0.0"))
	a := b.app1("demo")
	eq(t, "App", a.Tag+a.Status+a.Step, "1.0.0"+Running)
	eq(t, "derselbe Container", b.containers["pk95-demo"] == before && before.running, true)
	eq(t, "kein Hilfscontainer", len(b.runs), 0)
	contains(t, b.event("core.update.failed").Title, "Image nicht geladen")
}

func TestRestoreThatFails(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	k := b.backups()[0]

	b.onRun, b.helperOutput = func(string) int { return 3 }, "tar: write error: No space left on device"
	b.must(b.QueueRestore(b.ctx, k))
	contains(t, b.event("core.backup.restore_failed").Body, "Der Platz auf der Platte reicht nicht")
	eq(t, "läuft mit den alten Daten", b.up(), true)
	eq(t, "Status", b.app1("demo").Status, Running)

	b.onRun = func(string) int { return 4 }
	b.must(b.QueueRestore(b.ctx, k))
	eq(t, "mit halben Daten bleibt sie aus", b.up(), false)
	contains(t, b.app1("demo").Error, "unvollständig")
}

func TestButtonsWaitForTheTask(t *testing.T) {
	b := setup(t)
	old := b.activate("demo")
	b.tasks.Direct = false
	b.must(b.QueueBackup(b.ctx, "demo", "scheduled"))
	for what, err := range map[string]error{
		"Neustart": b.Restart(b.ctx, old), "Start": b.Start(b.ctx, old), "Stopp": b.Stop(b.ctx, old), "Entfernen": b.Remove(b.ctx, old, false),
	} {
		if err == nil || !strings.Contains(err.Error(), "gerade bearbeitet") {
			t.Errorf("%s während einer Sicherung: %v", what, err)
		}
	}
	if _, err := b.Activate(b.ctx, "demo", ""); err == nil {
		t.Error("neu anlegen während einer Sicherung")
	}
	b.tasks.RunWaiting(b.ctx)
	b.must(b.Restart(b.ctx, old))
}

func TestCoreUpdateWaitsForTasks(t *testing.T) {
	b := setup(t)
	withCore(b)
	b.activate("demo")
	b.tasks.Direct = false
	b.must(b.BackupNow(b.ctx, b.app1("demo")))
	err := b.UpdateCore(b.ctx)
	if err == nil || b.containers[updater] != nil {
		t.Fatal("Core wird während einer Sicherung ersetzt")
	}
	contains(t, err.Error(), "App demo wird gerade bearbeitet (Sicherung eingeplant)")

	// and the other way round: what is asked for during the update waits for the new Core
	b.exec(`DELETE FROM tasks`)
	b.exec(`UPDATE installed_apps SET step = NULL`)
	b.must(b.UpdateCore(b.ctx))
	b.tasks.Direct = true
	b.must(b.BackupNow(b.ctx, b.app1("demo")))
	eq(t, "wartet", b.waiting(), 1)
	b.helperSays("RESULT done")
	eq(t, "Ende", b.finish(), "done")
	b.tasks.RunWaiting(b.ctx)
	eq(t, "danach läuft sie", b.waiting(), 0)
	eq(t, "Sicherungen", len(b.backups()), 1)
}

func TestInterruptedRestoreBeginsAgain(t *testing.T) {
	b := setup(t)
	b.prepares = true // a stopped app cannot be asked to write its data
	b.activate("demo")
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	b.tasks.Direct = false
	b.must(b.RestoreNow(b.ctx, b.app1("demo"), b.backups()[0]))
	interrupt := func() {
		b.exec(`UPDATE tasks SET started_at = 1`)
		b.exec(`UPDATE installed_apps SET step = 'Wiederherstellung'`)
		b.containers["pk95-demo"].running = false
		b.containers["helper-alt"] = &box{name: "helper-alt", running: true, spec: docker.M{"Labels": docker.M{"pk95.run": "1"}}}
		b.must(b.Recover(b.ctx))
	}
	interrupt()
	eq(t, "der alte Hilfscontainer ist weg", b.containers["helper-alt"] == nil, true)
	eq(t, "läuft nicht mit halben Daten", b.up(), false)
	n := len(b.runs)
	b.tasks.RunWaiting(b.ctx)
	eq(t, "noch einmal wiederhergestellt", len(b.runs), n+1)
	eq(t, "läuft wieder", b.up(), true)
	eq(t, "Schritt", b.app1("demo").Step, "")

	// not for ever
	b.must(b.RestoreNow(b.ctx, b.app1("demo"), b.backups()[0]))
	for range 4 {
		interrupt()
	}
	eq(t, "aufgegeben", b.waiting(), 0)
	eq(t, "bleibt aus", b.up(), false)
	contains(t, b.app1("demo").Error, "unvollständig")
	contains(t, b.event("core.backup.restore_failed").Body, "Unterbrochen")
}

func TestInterruptedUpdate(t *testing.T) {
	start := func(t *testing.T) *bench {
		b := setup(t)
		b.version = ""
		b.activate("demo")
		b.tasks.Direct = false
		b.must(b.QueueUpdate(b.ctx, "demo", "2.0.0"))
		b.exec(`UPDATE tasks SET started_at = 1`)
		b.exec(`UPDATE installed_apps SET step = 'Update'`)
		return b
	}
	state := func(b *bench) string {
		a := b.app1("demo")
		return strings.Join([]string{a.Tag, a.Version, a.Status, a.Step}, "|")
	}

	t.Run("während der Sicherung", func(t *testing.T) {
		b := start(t)
		b.containers["pk95-demo"].running = false
		half := filepath.Join(b.backupDir(), "demo", "20261110-120000-7-data.tar.gz")
		b.must(os.MkdirAll(filepath.Dir(half), 0o750))
		b.must(os.WriteFile(half, []byte("halb"), 0o640))
		b.exec(`INSERT INTO backups (id, app_id, reason, status) VALUES (7, 'demo', 'update', 'running')`)
		b.must(b.Recover(b.ctx))
		eq(t, "die alte Version läuft wieder", b.up(), true)
		if _, err := os.Stat(half); !errors.Is(err, os.ErrNotExist) {
			t.Error("die halbe Datei ist noch da")
		}
		b.tasks.RunWaiting(b.ctx)
		eq(t, "App", state(b), "2.0.0|2.0.0|running|")
	})

	cut := func(b *bench, back string) { // the old container is gone, the new one not there yet
		file := filepath.Join(b.backupDir(), "demo", "x.tar.gz")
		b.must(os.MkdirAll(filepath.Dir(file), 0o750))
		b.must(os.WriteFile(file, nil, 0o640))
		b.exec(`INSERT INTO backups (id, app_id, reason, status, files) VALUES (7, 'demo', 'update', 'done', json_object('data', ?))`, file)
		b.exec(`UPDATE tasks SET options = ?`, `{"Tag":"2.0.0","Way":{"Target":"2.0.0","Tag":"1.0.0","Version":"1.0.0",
			"Image":"example/demo:1.0.0","Backup":7,"Back":`+back+`,"Cause":"antwortet nicht"}}`)
		b.exec(`UPDATE installed_apps SET status = 'installing', step = 'Container anlegen', tag = '2.0.0'`)
		delete(b.containers, "pk95-demo")
	}
	t.Run("während des Austauschs", func(t *testing.T) {
		b := start(t)
		b.images["example/demo:2.0.0"] = &image{}
		cut(b, "false")
		b.must(b.Recover(b.ctx))
		b.tasks.RunWaiting(b.ctx)
		eq(t, "App", state(b), "2.0.0|2.0.0|running|")
		eq(t, "läuft", b.up(), true)
		eq(t, "Ereignis", b.event("core.update.done").Body, "1.0.0 → 2.0.0")
	})
	t.Run("auf dem Rückweg", func(t *testing.T) {
		b := start(t)
		cut(b, "true")
		b.must(b.Recover(b.ctx))
		b.tasks.RunWaiting(b.ctx)
		eq(t, "App", state(b), "1.0.0|1.0.0|running|")
		contains(t, b.runs[len(b.runs)-1].script, "MODE=force; ")
		contains(t, b.event("core.update.failed").Body, "antwortet nicht")
	})
}

func TestHelperIsCoresOwnImage(t *testing.T) {
	b := setup(t)
	eq(t, "ohne Container", b.packer(b.ctx), "alpine:3.21")
	withCore(b)
	eq(t, "im Container", b.packer(b.ctx), "sha256:old")
}
