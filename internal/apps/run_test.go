package apps

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/docker"
	"pk95core/internal/registry"
)

const coreImage = "ghcr.io/philippkuhlmann/pk95core:latest"

// withCore puts Core's own container into Docker; the registry has version 1.14.1 of it.
func withCore(b *bench) {
	b.containers["pk95core"] = &box{name: "pk95core", running: true, spec: docker.M{"Image": coreImage, "Labels": docker.M{
		"com.docker.compose.project": "pk95", "com.docker.compose.project.working_dir": "/opt/pk95",
		"com.docker.compose.project.config_files": "/opt/pk95/docker-compose.yml,/opt/extra/mehr.yml", "com.docker.compose.service": "pk95core",
	}}}
	b.images[coreImage] = &image{id: "sha256:old"}
	b.images["sha256:old"] = &image{digests: []string{"ghcr.io/philippkuhlmann/pk95core@sha256:old"},
		labels: map[string]string{registry.LabelRevision: "abcdef1234567", registry.LabelCreated: "2026-11-01T10:00:00Z"}}
	b.labels = map[string]string{registry.LabelVersion: "v1.14.1", registry.LabelRevision: "9876543210fed", registry.LabelCreated: "2026-11-09T08:30:00Z"}
}

// helperSays ends Core's update helper with these lines in its log.
func (b *bench) helperSays(lines ...string) {
	c := b.containers[updater]
	if c == nil {
		c = &box{name: updater}
		b.containers[updater] = c
	}
	c.running = false
	for _, l := range lines {
		c.log = append(c.log, "2026-11-09T10:00:00.000Z "+l)
	}
}

func (b *bench) finish() string {
	b.t.Helper()
	r, err := b.FinishCoreUpdate(b.ctx)
	b.must(err)
	return r
}

func (b *bench) tick() string {
	b.t.Helper()
	r, err := b.Tick(b.ctx)
	b.must(err)
	return r
}

func TestCoreCheck(t *testing.T) {
	b := setup(t)
	if _, err := b.CheckCore(b.ctx); !errors.Is(err, errNotInDocker) {
		t.Error(err)
	}
	b.must(b.CheckAll(b.ctx)) // Core outside of Docker is no problem
	withCore(b)
	found, err := b.CheckCore(b.ctx)
	b.must(err)
	eq(t, "gefunden", *found, CoreBuild{"sha256:remote", "1.14.1", "9876543", "2026-11-09T08:30:00Z"})
	eq(t, "Worte", found.Describe(), "Version 1.14.1 · Build 9876543 vom 09.11.2026, 09:30 Uhr")
	b.must(b.CheckAll(b.ctx))
	e := b.event("core.update.available")
	eq(t, "Ereignis", e.App+": "+e.Title, "core: Für PK95 Core gibt es Version 1.14.1")

	st, err := b.CoreStatus(b.ctx)
	b.must(err)
	eq(t, "Build", st.Revision, "abcdef1")
	eq(t, "bereit", st.Updatable(), true)
	eq(t, "gesucht", st.Checked.Equal(b.now), true)

	b.digest = "sha256:old"
	found, err = b.CheckCore(b.ctx)
	b.must(err)
	eq(t, "aktuell", found == nil, true)
	st, err = b.CoreStatus(b.ctx)
	b.must(err)
	eq(t, "nichts mehr angeboten", st.Available == nil, true)
}

func TestCoreUpdateStartsTheHelper(t *testing.T) {
	b := setup(t)
	withCore(b)
	b.must(b.UpdateCore(b.ctx))
	spec := b.containers[updater].spec
	host := spec["HostConfig"].(docker.M)
	eq(t, "Image", spec["Image"].(string), "docker:28-cli")
	eq(t, "Ordner", fmt.Sprint(host["Binds"]), "[/var/run/docker.sock:/var/run/docker.sock /opt/pk95:/opt/pk95 /opt/extra:/opt/extra]")
	eq(t, "Netz", host["NetworkMode"].(string), "pk95")
	script := spec["Cmd"].([]any)[2].(string)
	for _, part := range []string{
		"docker compose -p 'pk95' --project-directory '/opt/pk95' -f '/opt/pk95/docker-compose.yml' -f '/opt/extra/mehr.yml' \"$@\"",
		"dc pull 'pk95core'",
		"wget -q -T 3 -O /dev/null 'http://pk95core:8080/up' 2>/dev/null",
		"docker image inspect -f '{{.Id}}' '" + coreImage + "'",
		"docker tag 'sha256:old' '" + coreImage + "'",
	} {
		contains(t, script, part)
	}
	if err := b.UpdateCore(b.ctx); err == nil || !strings.Contains(err.Error(), "läuft bereits") {
		t.Error(err)
	}

	b = setup(t)
	withCore(b)
	b.containers["pk95core"].spec["Labels"] = docker.M{}
	if err := b.UpdateCore(b.ctx); err == nil || !strings.Contains(err.Error(), "nicht mit docker compose gestartet") {
		t.Error(err)
	}

	b = setup(t)
	withCore(b)
	b.startError = "kaputt"
	if err := b.UpdateCore(b.ctx); err == nil {
		t.Error("kein Fehler")
	}
	st, err := b.CoreStatus(b.ctx)
	b.must(err)
	eq(t, "läuft nicht", st.Running == nil && b.containers[updater] == nil, true)
}

func TestCoreUpdateEnds(t *testing.T) {
	b := setup(t)
	withCore(b)
	_, err := b.CheckCore(b.ctx)
	b.must(err)
	b.must(b.UpdateCore(b.ctx))
	eq(t, "läuft noch", b.finish(), "")
	st, err := b.CoreStatus(b.ctx)
	b.must(err)
	eq(t, "merkt sich das alte Image", st.Running.Image, "sha256:old")
	b.helperSays("10:00:01 Lade das neue Image", "10:00:40 RESULT done")
	b.images[coreImage] = &image{id: "sha256:new"}
	b.images["sha256:new"] = &image{labels: map[string]string{registry.LabelRevision: "9876543210fed"}}
	name, _ := docker.SplitRef(coreImage)
	source := map[string]string{docker.LabelSource: "https://example.com/core"}
	b.stored = []docker.Stored{{ID: "sha256:new", RepoTags: []string{coreImage}, Labels: source}, {ID: "sha256:older", Labels: source},
		{ID: "sha256:old", Labels: source}, {ID: "sha256:1x", RepoTags: []string{name + ":1.43.1"}}}
	second := "nicht gefragt"
	b.onLogs = func() { second, _ = b.FinishCoreUpdate(b.ctx) } // the open page asks at the same moment
	eq(t, "Ergebnis", b.finish(), "done")
	eq(t, "nur einer schreibt auf", second, "")
	eq(t, "Ereignis", b.event("core.update.done").Body, "abcdef1 → 9876543")
	st, err = b.CoreStatus(b.ctx)
	b.must(err)
	eq(t, "fertig", st.Running == nil && st.Available == nil, true)
	eq(t, "Log", st.Last.Log, "10:00:01 Lade das neue Image\n10:00:40 RESULT done")
	eq(t, "Hilfscontainer ist weg", b.containers[updater] == nil, true)
	eq(t, "danach nichts mehr", b.finish(), "")
	eq(t, "alte Images sind weg", b.stored[0].ID+" "+b.stored[1].ID, "sha256:new sha256:old")
}

func TestCoreUpdateFails(t *testing.T) {
	b := setup(t)
	withCore(b)
	_, err := b.CheckCore(b.ctx)
	b.must(err)
	b.must(b.UpdateCore(b.ctx))
	b.helperSays("RESULT rolled_back Die neue Version startete nicht, die vorige läuft wieder.")
	eq(t, "Ergebnis", b.finish(), "rolled_back")
	eq(t, "Ereignis", b.event("core.update.failed").Severity, "critical")
	st, err := b.CoreStatus(b.ctx)
	b.must(err)
	eq(t, "weiter angeboten", st.Available != nil, true)

	// the helper is gone: after a moment this counts as failed
	b.must(b.UpdateCore(b.ctx))
	delete(b.containers, updater)
	eq(t, "gleich danach", b.finish(), "")
	b.now = b.now.Add(2 * time.Minute)
	eq(t, "später", b.finish(), "failed")

	// it hangs
	b.must(b.UpdateCore(b.ctx))
	b.now = b.now.Add(21 * time.Minute)
	eq(t, "hängt", b.finish(), "failed")
}

// State that 1.43 has written: its helper updates Core to this version.
func TestTakesOverTheStateOf1x(t *testing.T) {
	b := setup(t)
	withCore(b)
	b.setting(coreRunning, map[string]any{"started_at": "2026-11-10T11:58:00+00:00", "from": "f65ec9b"})
	b.setting(runState, map[string]any{"started_at": "2026-11-10T11:50:00+00:00", "apps": []string{}, "core": true, "core_started": true, "automatic": true})
	b.helperSays("RESULT done")
	b.must(b.Sync(b.ctx))
	eq(t, "Ereignis", b.event("core.update.done").Body, "f65ec9b → abcdef1")
	eq(t, "Abschluss", b.event("core.update.all").Title, "Automatische Updates abgeschlossen: 1 aktualisiert")
}

func TestCorePolicies(t *testing.T) {
	const rule, major, ask = "außerhalb der Update-Regel", "neue Hauptversion – nur von Hand", "nur melden"
	for v, want := range map[string][4]string{
		"1.14.1": {ask, "", "", ""},
		"1.15.0": {ask, rule, "", ""},
		"2.0.0":  {ask, major, major, major},
		"1.13.9": {ask, rule, rule, rule},
	} {
		for i, policy := range []string{"notify", "patch", "minor", "all"} {
			eq(t, v+" mit "+policy, coreBlocker("1.14.0", &CoreBuild{Version: nullable(v)}, policy), want[i])
		}
	}
	eq(t, "Build", coreBlocker("1.14.0", &CoreBuild{}, "all"), "ohne Versionsnummer – nur von Hand")
	eq(t, "nichts", coreBlocker("1.14.0", nil, "all"), "kein Update")
}

// ---- several updates in a row --------------------------------------------------------------------

func many(ids ...string) func(fstest.MapFS, *config.Config) {
	return func(files fstest.MapFS, _ *config.Config) {
		for _, id := range ids {
			files[id+".yaml"] = &fstest.MapFile{Data: []byte(fmt.Sprintf("id: %s\nname: %s\nimage: example/%s\ntag: 1.0.0\nport: 80\nmodule: ~\n", id, id, id))}
		}
	}
}

func (b *bench) installed(id, available, policy, status string) {
	b.t.Helper()
	b.put(App{AppID: id, Status: status, Tag: "1.0.0", Version: "1.0.0", Available: available, Policy: policy})
}

func (b *bench) offerCore() {
	b.t.Helper()
	withCore(b)
	_, err := b.CheckCore(b.ctx)
	b.must(err)
}

// updated returns the apps in the order their updates ended.
func (b *bench) updated() []string {
	b.t.Helper()
	list, err := b.events.Find(b.ctx, `WHERE type IN ('core.update.done', 'core.update.failed') ORDER BY id`)
	b.must(err)
	var out []string
	for _, e := range list {
		out = append(out, e.App)
	}
	return out
}

func TestUpdateAll(t *testing.T) {
	b := setup(t, many("dns", "zeta", "uptime", "proxy", "proxapps", "quiet", "broken"))
	b.version, b.broken = "", "example/proxy:1.1.0"
	if _, err := b.UpdateAll(b.ctx); err == nil || err.Error() != "Es gibt keine Updates. Such zuerst nach Updates." {
		t.Error(err)
	}
	for _, id := range []string{"dns", "zeta", "uptime", "proxy", "proxapps"} {
		b.installed(id, "1.1.0", "notify", Running)
	}
	b.installed("quiet", "", "notify", Running)
	b.installed("broken", "2.0.0", "notify", Failed)
	b.offerCore()
	_, err := b.UpdateAll(b.ctx)
	b.must(err)
	if got := b.updated(); !slices.Equal(got, []string{"proxapps", "uptime", "proxy", "dns", "zeta"}) {
		t.Error(got)
	}
	if _, err := b.UpdateAll(b.ctx); err == nil || err.Error() != "Die Updates laufen bereits." {
		t.Error(err)
	}
	eq(t, "dann Core", b.tick(), "core")
	eq(t, "wartet auf das neue Core", b.tick(), "")
	run, err := b.Run(b.ctx)
	b.must(err)
	progress, err := b.Progress(b.ctx, run)
	b.must(err)
	eq(t, "Fortschritt", fmt.Sprint(progress), "[{App proxapps done} {App uptime done} {App proxy failed} {App dns done} {App zeta done} {PK95 Core running}]")

	b.helperSays("RESULT done")
	b.must(b.Sync(b.ctx))
	e := b.event("core.update.all")
	eq(t, "Ereignis", e.Severity+": "+e.Title, "warning: Alle Updates abgeschlossen: 5 aktualisiert, 1 fehlgeschlagen")
	contains(t, e.Body, "Aktualisiert: App proxapps, App uptime, App dns, App zeta, PK95 Core\n")
	contains(t, e.Body, "Fehlgeschlagen: App proxy. Die vorige")
	eq(t, "zu Ende", b.tick(), "")
	last, err := b.LastRun(b.ctx)
	b.must(err)
	eq(t, "Zusammenfassung", last.Title, e.Title)
	b.now = b.now.Add(25 * time.Hour)
	last, err = b.LastRun(b.ctx)
	b.must(err)
	eq(t, "einen Tag lang", last == nil, true)
}

func TestCoreWaitsForEverythingElse(t *testing.T) {
	b := setup(t, many("uptime"))
	b.version = ""
	b.installed("uptime", "1.1.0", "notify", Running)
	b.offerCore()
	b.tasks.Direct = false
	_, err := b.UpdateAll(b.ctx)
	b.must(err)
	eq(t, "Update wartet", b.tick(), "")
	eq(t, "Schritt", b.app1("uptime").Step, "Update eingeplant")
	b.exec(`UPDATE installed_apps SET step = NULL`)
	eq(t, "Auftrag wartet", b.tick(), "")
	b.exec(`DELETE FROM tasks`)
	b.exec(`INSERT INTO tasks (lane, kind, app_id, options, created_at) VALUES ('quick', 'melden', '', '{}', 0)`)
	eq(t, "auch andere Aufträge", b.tick(), "")
	b.exec(`DELETE FROM tasks`)
	b.runMu.Lock()
	eq(t, "jemand anderes ist dran", b.tick(), "")
	b.runMu.Unlock()
	eq(t, "jetzt", b.tick(), "core")
}

func TestRunThatHangs(t *testing.T) {
	b := setup(t, many("uptime"))
	b.installed("uptime", "1.1.0", "notify", Running)
	b.offerCore()
	b.tasks.Direct = false
	_, err := b.UpdateAll(b.ctx)
	b.must(err)
	b.now = b.now.Add(4 * time.Hour)
	eq(t, "Ende", b.tick(), "done")
	eq(t, "Core bleibt", b.containers[updater] == nil, true)
	eq(t, "Titel", b.event("core.update.all").Title, "Alle Updates abgeschlossen: 2 nicht gelaufen")
}

func TestCoreDoesNotStart(t *testing.T) {
	b := setup(t)
	b.offerCore()
	_, err := b.UpdateAll(b.ctx)
	b.must(err)
	b.startError = "voll"
	eq(t, "Ende", b.tick(), "done")
	contains(t, b.event("core.update.all").Body, "Fehlgeschlagen: PK95 Core (Docker POST /containers/cid-pk95core-updater/start: voll)")
}

func TestMaintenanceUpdatesAppsThenCore(t *testing.T) {
	b := setup(t, many("dns", "uptime", "quiet", "later"))
	b.version = ""
	b.setting("core_update_policy", "minor")
	b.installed("dns", "1.0.1", "patch", Running)
	b.installed("uptime", "1.0.1", "patch", Running)
	b.installed("quiet", "1.0.1", "notify", Running)
	b.installed("later", "1.1.0", "patch", Running)
	b.offerCore()
	b.must(b.Maintain(b.ctx, true))
	if got := b.updated(); !slices.Equal(got, []string{"uptime", "dns"}) {
		t.Error(got)
	}
	eq(t, "dann Core", b.tick(), "core")
	b.helperSays("RESULT done")
	b.must(b.Sync(b.ctx))
	eq(t, "Titel", b.event("core.update.all").Title, "Automatische Updates abgeschlossen: 3 aktualisiert")
}

func TestCorePolicyIsCheckedAgain(t *testing.T) {
	b := setup(t)
	b.setting("core_update_policy", "all")
	b.offerCore()
	b.must(b.Maintain(b.ctx, true))
	b.setting("core_update_policy", "notify")
	eq(t, "Ende", b.tick(), "done")
	eq(t, "Core bleibt", b.containers[updater] == nil, true)
	contains(t, b.event("core.update.all").Body, "PK95 Core nicht aktualisiert: nur melden.")

	// a new major version never installs itself
	b = setup(t)
	b.setting("core_update_policy", "all")
	withCore(b)
	b.labels[registry.LabelVersion] = "2.0.0"
	_, err := b.CheckCore(b.ctx)
	b.must(err)
	b.must(b.Maintain(b.ctx, true))
	run, err := b.Run(b.ctx)
	b.must(err)
	eq(t, "kein Lauf", run == nil, true)
}
