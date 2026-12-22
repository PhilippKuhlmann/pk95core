package apps

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/registry"
)

type contextT = context.Context

func release(v string) map[string]string {
	return map[string]string{registry.LabelVersion: v, registry.LabelRevision: "abcdef123456", registry.LabelCreated: "2026-11-10T08:55:00Z"}
}

func (b *bench) check(a *App) string {
	b.t.Helper()
	b.must(b.Check(b.ctx, a))
	return b.app1(a.AppID).Available
}

// onLatest is the demo app on "latest" in version 1.0.0, with a newer build in the registry.
func onLatest(t *testing.T) (*bench, *App) {
	b := setup(t)
	b.version = ""
	b.tags, b.labels = []string{"1.0.0", "1.3.0", "1.4.0", "2.0.0", "latest", "main"}, release("1.4.0")
	b.activate("demo")
	b.exec(`UPDATE installed_apps SET tag = 'latest'`)
	b.images["example/demo:latest"] = &image{digests: []string{"example/demo@sha256:local"}}
	return b, b.app1("demo")
}

func TestCheckVersionTags(t *testing.T) {
	b := setup(t)
	a := b.activate("demo")
	b.must(b.SetPolicy(b.ctx, a, "minor"))
	eq(t, "gefunden", b.check(a), "1.1.0")
	b.check(b.app1("demo"))
	eq(t, "einmal gemeldet", b.event("core.update.available").Title, "Für App demo gibt es Version 1.1.0")
	b.must(b.SetPolicy(b.ctx, a, "off"))
	eq(t, "aus", b.check(a), "")
	if err := b.SetPolicy(b.ctx, a, "Unsinn"); err == nil {
		t.Error("diese Regel gibt es nicht")
	}

	b.noAccess = true
	b.must(b.SetPolicy(b.ctx, a, "all"))
	if err := b.CheckAll(b.ctx); err == nil || !strings.Contains(err.Error(), "Kein Zugriff auf das Image example/demo (HTTP 403): Es ist nicht öffentlich") {
		t.Error(err)
	}
}

func TestCheckMovingTag(t *testing.T) {
	b, a := onLatest(t)
	eq(t, "Version statt latest", b.check(a), "1.4.0")
	from, to := Change(b.app1("demo"))
	eq(t, "Worte", from+" → "+to, "Version 1.0.0 → Version 1.4.0")
	b.must(b.SetPolicy(b.ctx, a, "patch"))
	eq(t, "Regel", b.check(a), "")
	b.must(b.SetPolicy(b.ctx, a, "minor"))
	eq(t, "Regel", b.check(a), "1.4.0")

	b.must(b.QueueUpdate(b.ctx, "demo", ""))
	a = b.app1("demo")
	eq(t, "Tag", a.Tag+" "+a.Version, "1.4.0 1.4.0")
	eq(t, "Ereignis", b.event("core.update.done").Body, "1.0.0 → 1.4.0")
	b.must(b.SetPolicy(b.ctx, a, "all"))
	eq(t, "ab jetzt Versionen", b.check(a), "2.0.0")
}

func TestSameOrOlderRelease(t *testing.T) {
	b, a := onLatest(t)
	a.Version = "1.4.0"
	eq(t, "dieselbe Version", b.check(a), "1.4.0")
	a.Version = "1.6.0"
	eq(t, "nie zurück", b.check(a), "")
	b.images["example/demo:latest"].digests = []string{"example/demo@sha256:remote"}
	a.Version = "1.0.0"
	eq(t, "dasselbe Image", b.check(a), "")
}

func TestBuildWithoutRelease(t *testing.T) {
	b, a := onLatest(t)
	b.labels = release("latest")
	eq(t, "gefunden", b.check(a), "latest")
	a = b.app1("demo")
	_, to := Change(a)
	eq(t, "Worte", to, "Build abcdef1 vom 10.11.2026")
	b.check(a)
	b.event("core.update.available") // the stored build is recognized

	b.labels = release("1.4.0") // published meanwhile
	b.must(b.QueueUpdate(b.ctx, "demo", ""))
	a = b.app1("demo")
	eq(t, "Tag", a.Tag, "1.4.0")
	eq(t, "Build", a.Build == nil, true)
	_, to = Change(&App{Tag: "latest", Available: "latest"})
	eq(t, "Worte", to, "neuer Build von „latest“")
}

func TestNewAppGetsTheRelease(t *testing.T) {
	b := setup(t, func(files fstest.MapFS, _ *config.Config) {
		files["demo.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(demoYAML, "tag: 1.0.0", "tag: latest", 1))}
	})
	b.labels, b.tags = release("v1.3.0"), []string{"v1.3.0"}
	b.setting("app_update_policy", "minor")
	a := b.activate("demo")
	eq(t, "Tag", a.Tag, "v1.3.0")
	eq(t, "Regel", a.Policy, "minor")

	b.must(b.SetPolicy(b.ctx, a, "off"))
	b.exec(`UPDATE installed_apps SET tag = 'latest'`)
	a = b.activate("demo")
	eq(t, "bleibt, was es ist", a.Tag+" "+a.Policy, "latest off")

	b.must(b.Remove(b.ctx, a, true))
	b.labels = release("1.9.0") // no such tag
	eq(t, "ohne Version", b.activate("demo").Tag, "latest")
	b.must(b.Remove(b.ctx, b.app1("demo"), true))
	b.noAccess = true
	eq(t, "ohne Registry", b.activate("demo").Tag, "latest")
}

func TestUpdate(t *testing.T) {
	b := setup(t)
	b.version = ""
	b.activate("demo")
	b.exec(`UPDATE installed_apps SET available_version = '2.0.0'`)
	b.must(b.QueueUpdate(b.ctx, "demo", ""))
	a := b.app1("demo")
	eq(t, "App", strings.Join([]string{a.Tag, a.Version, a.Available, a.Status, a.Step}, "|"), "2.0.0|2.0.0||running|")
	eq(t, "Sicherung", b.backups()[0].Reason, "update")
	eq(t, "Image", b.containers["pk95-demo"].spec["Image"].(string), "example/demo:2.0.0")
	eq(t, "Ereignis", b.event("core.update.done").Body, "1.0.0 → 2.0.0")
}

func TestFailedUpdateRollsBack(t *testing.T) {
	b := setup(t)
	b.version, b.broken = "", "example/demo:2.0.0"
	old := b.activate("demo")
	b.must(b.QueueUpdate(b.ctx, "demo", "2.0.0"))
	a := b.app1("demo")
	eq(t, "App", strings.Join([]string{a.Tag, a.Version, a.Status, a.Step, a.Error}, "|"), "1.0.0|1.0.0|running||")
	eq(t, "Image unter seinem Namen", b.containers["pk95-demo"].spec["Image"].(string), "example/demo:1.0.0")
	eq(t, "Image", a.ImageID, old.ImageID)
	contains(t, b.runs[len(b.runs)-1].script, "MODE=force; ")
	contains(t, b.event("core.update.failed").Title, "vorige Version läuft wieder")
	eq(t, "nur das Update ist ein Ereignis", b.eventCount("core.app.failed"), 0)
}

func TestRollbackAfterTheTagMoved(t *testing.T) {
	b := setup(t)
	old := b.activate("demo")
	b.exec(`UPDATE installed_apps SET tag = 'latest'`)
	b.images["example/demo:latest"] = &image{id: "sha256:neu"}
	b.broken = "example/demo:latest"
	b.must(b.QueueUpdate(b.ctx, "demo", ""))
	eq(t, "Image", b.containers["pk95-demo"].spec["Image"].(string), old.ImageID)
	eq(t, "Status", b.app1("demo").Status, Running)
}

func TestUpdateThatCannotComeBack(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	b.exec(`UPDATE installed_apps SET image_id = 'example/demo:1.0.0'`)
	b.unhealthy = true
	b.must(b.QueueUpdate(b.ctx, "demo", "2.0.0"))
	a := b.app1("demo")
	eq(t, "Status", a.Status+a.Step, Failed)
	contains(t, a.Error, "Rückkehr zur vorigen Version fehlgeschlagen")

	b = setup(t)
	b.activate("demo")
	b.helperExit = 1
	b.must(b.QueueUpdate(b.ctx, "demo", "2.0.0"))
	eq(t, "ohne Sicherung kein Update", b.app1("demo").Tag, "1.0.0")
	contains(t, b.event("core.update.failed").Title, "Sicherung fehlgeschlagen")
}

func TestHints(t *testing.T) {
	b := setup(t) // the module: 1.0 up to, but not 2.0
	for _, c := range []struct {
		version, available string
		warn               bool
		text               string
	}{
		{"0.9.0", "1.4.0", false, "Das Update auf 1.4.0 behebt das."},
		{"0.9.0", "0.9.5", true, "Auch 0.9.5 ist älter"},
		{"0.9.0", "", true, "Eine passende Version ist noch nicht veröffentlicht."},
		{"0.9.0", "latest", false, "Ob dieser Build reicht"},
		{"1.2.0", "2.0.0", true, "Version 2.0.0 braucht ein neueres PK95 Core"},
		{"2.1.0", "", true, "ist neuer, als dieses PK95 Core kennt"},
		{"1.2.0", "1.3.0", false, ""},
	} {
		h := b.UpdateHint(&App{AppID: "demo", Version: c.version, Available: c.available})
		if c.text == "" {
			if h != nil {
				t.Errorf("%+v", h)
			}
			continue
		}
		if h == nil || h.Warn != c.warn || !strings.Contains(h.Text, c.text) {
			t.Errorf("%s → %s: %+v", c.version, c.available, h)
		}
	}
	locked := func(v string, protocol int) string {
		return b.Locked(&App{AppID: "demo", Manifest: &Manifest{Name: "Demo", Version: v, Protocol: protocol}})
	}
	eq(t, "passt", locked("1.2.0", 1), "")
	contains(t, locked("0.9.0", 1), "braucht Demo ab Version 1.0, installiert ist 0.9.0")
	contains(t, locked("2.0.0", 1), "unterstützt Version 2.0.0 (Protokoll 1)")
	contains(t, locked("1.2.0", 9), "(Protokoll 9)")
	contains(t, b.Locked(&App{AppID: "demo"}), "kein Manifest")
}

func TestMaintenanceOnceADay(t *testing.T) {
	b := setup(t)
	b.version = ""
	b.activate("demo")
	b.exec(`UPDATE installed_apps SET update_policy = 'all', available_version = '1.1.0'`)
	at := func(hour, minute int) {
		b.now = time.Date(2026, 11, 11, hour, minute, 0, 0, b.cfg.Location)
		b.must(b.Maintain(b.ctx, false))
	}
	at(3, 29)
	eq(t, "zu früh", b.app1("demo").Tag, "1.0.0")
	at(4, 30)
	eq(t, "zu spät", b.app1("demo").Tag, "1.0.0")
	at(4, 29)
	eq(t, "im Fenster", b.app1("demo").Tag, "1.1.0")
	_, err := b.Tick(b.ctx)
	b.must(err)

	b.exec(`UPDATE installed_apps SET available_version = '1.2.0'`)
	at(4, 10)
	eq(t, "nur einmal am Tag", b.app1("demo").Tag, "1.1.0")

	n := len(b.backups())
	b.exec(`UPDATE installed_apps SET update_policy = 'notify'`)
	b.must(b.Maintain(b.ctx, true))
	eq(t, "nur melden", b.app1("demo").Tag, "1.1.0")
	eq(t, "dafür gesichert", len(b.backups()), n+1)
	eq(t, "Anlass", b.backups()[n].Reason, "scheduled")
	b.must(b.SetAutoBackup(b.ctx, b.app1("demo"), false))
	b.must(b.Maintain(b.ctx, true))
	eq(t, "ohne Sicherung", len(b.backups()), n+1)
}

// The last Sunday of March has no 02:30: the window still opens.
func TestMaintenanceWhenTheClocksChange(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	b.setting("maintenance_time", "02:30")
	for m := range 120 {
		b.now = time.Date(2027, 3, 28, 0, m, 0, 0, time.UTC)
		b.must(b.Maintain(b.ctx, false))
	}
	eq(t, "Sicherungen", len(b.backups()), 1)
}

func TestMaintenanceInstallsOnlyWhatFits(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	b.exec(`UPDATE installed_apps SET update_policy = 'all', available_version = '2.0.0'`)
	rows, core, err := b.Plan(b.ctx)
	b.must(err)
	eq(t, "Grund", rows[0].Reason, "wartet auf Core-Update")
	eq(t, "Core", core == nil, true)
	for want, set := range map[string]string{
		"App ist nicht bereit":       `status = 'failed', available_version = '1.1.0'`,
		"Updates aus":                `status = 'running', update_policy = 'off'`,
		"nur melden":                 `update_policy = 'notify'`,
		"außerhalb der Update-Regel": `status = 'running', update_policy = 'patch', available_version = '1.1.0'`,
	} {
		b.exec(`UPDATE installed_apps SET ` + set)
		eq(t, set, b.blocker(b.app1("demo")), want)
	}
	if !slices.IsSortedFunc(inOrder([]*App{{AppID: "ad"}, {AppID: "dns"}, {AppID: "proxapps"}}), func(a, b *App) int { return strings.Compare(b.AppID, a.AppID) }) {
		t.Error("Reihenfolge")
	}
}
