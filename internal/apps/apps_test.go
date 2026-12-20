package apps

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/docker"
	"pk95core/internal/store"
)

func TestActivation(t *testing.T) {
	b := setup(t)
	a := b.activate("demo")
	eq(t, "Status", a.Status, Running)
	eq(t, "Schritt", a.Step, "")
	eq(t, "Version", a.Version, "1.2.0")
	eq(t, "Name", b.Name(a), "App demo")
	eq(t, "Container", a.ContainerID, "cid-pk95-demo")
	eq(t, "Netzwerk", b.networks["pk95"], true)
	eq(t, "Volume", b.volumes["pk95-demo-data"], true)
	c := b.containers["pk95-demo"]
	eq(t, "läuft", c.running, true)
	eq(t, "Image", c.spec["Image"].(string), "example/demo:1.0.0")
	for _, v := range []string{"PK95_CORE_TOKEN=" + a.Token, "PK95_CORE_MODE=1", "LOG_LEVEL=info", "TZ=Europe/Berlin"} {
		if !slices.Contains(b.env("pk95-demo"), v) {
			t.Errorf("%s fehlt", v)
		}
	}
	eq(t, "Länge des Schlüssels", len(a.Token), 48)
	for _, auth := range b.tokens {
		eq(t, "Anmeldung bei der App", auth, "Bearer "+a.Token)
	}
	eq(t, "Log", b.logged("App demo 1.2.0 läuft"), true)

	var stored string
	b.must(b.store.DB.QueryRow(`SELECT token FROM installed_apps`).Scan(&stored))
	if strings.Contains(stored, a.Token) {
		t.Error("der Schlüssel steht im Klartext in der Datenbank")
	}
}

func TestActivationIsQueued(t *testing.T) {
	b := setup(t)
	b.tasks.Direct = false
	a, err := b.Activate(b.ctx, "demo", "1.1.0")
	b.must(err)
	eq(t, "Status", a.Status, Installing)
	eq(t, "Schritt", a.Step, "Eingeplant")
	eq(t, "Tag", a.Tag, "1.1.0")
	busy, err := b.tasks.Busy(b.ctx, "")
	b.must(err)
	eq(t, "Auftrag wartet", busy, true)
	if _, err := b.Activate(b.ctx, "demo", ""); err == nil || err.Error() != "Demo-App wird gerade bearbeitet." {
		t.Error(err)
	}
	if err := b.Stop(b.ctx, a); err == nil {
		t.Error("Stoppen während der Installation")
	}
	if _, err := b.Activate(b.ctx, "nix", ""); err == nil {
		t.Error("unbekannte App")
	}
}

func TestFailedPull(t *testing.T) {
	b := setup(t)
	b.pullError = "manifest unknown"
	a := b.activate("demo")
	eq(t, "Status", a.Status, Failed)
	for _, part := range []string{"Image example/demo:1.0.0 konnte nicht geladen werden", "nicht öffentlich", "manifest unknown"} {
		contains(t, a.Error, part)
	}
	eq(t, "Container", len(b.containers), 0)
	eq(t, "Ereignis", b.event("core.app.failed").Severity, "critical")

	b.images["example/demo:1.0.0"] = &image{}
	eq(t, "mit lokaler Kopie", b.activate("demo").Status, Running)
	eq(t, "Log", b.logged("lokale Kopie"), true)
}

func TestAppsThatDoNotStart(t *testing.T) {
	b := setup(t)
	b.unhealthy = true
	contains(t, b.activate("demo").Error, "Zeitlimit")
	b.unhealthy, b.otherID = false, "other"
	contains(t, b.activate("demo").Error, "erwartet „demo“")
	b.otherID, b.startError = "", "port is already allocated"
	contains(t, b.activate("demo").Error, "port is already allocated")
	eq(t, "Status", b.app1("demo").Status, Failed)
}

func TestReactivationKeepsTheData(t *testing.T) {
	b := setup(t)
	first := b.activate("demo")
	second := b.activate("demo")
	eq(t, "Status", second.Status, Running)
	if first.Token == second.Token {
		t.Error("der Schlüssel ist derselbe")
	}
	eq(t, "Container", len(b.containers), 1)
	eq(t, "neuer Schlüssel", slices.Contains(b.env("pk95-demo"), "PK95_CORE_TOKEN="+second.Token), true)
	eq(t, "Volume", b.volumes["pk95-demo-data"], true)
}

func TestStopStartAndRefresh(t *testing.T) {
	b := setup(t)
	a := b.activate("demo")
	b.must(b.Stop(b.ctx, a))
	eq(t, "läuft", b.containers["pk95-demo"].running, false)
	eq(t, "Status", b.app1("demo").Status, Stopped)
	b.must(b.Start(b.ctx, a))
	eq(t, "Status", b.app1("demo").Status, Starting)
	b.must(b.Sync(b.ctx))
	a = b.app1("demo")
	eq(t, "Status", a.Status, Running)
	eq(t, "gewollte Änderungen melden nichts", b.eventCount("core.app.stopped")+b.eventCount("core.app.recovered"), 0)

	b.containers["pk95-demo"].running = false // behind Core's back
	b.must(b.Sync(b.ctx))
	eq(t, "Status", b.app1("demo").Status, Stopped)
	contains(t, b.event("core.app.stopped").Title, "außerhalb von Core")
	b.containers["pk95-demo"].running = true
	b.must(b.Sync(b.ctx))
	eq(t, "Status", b.app1("demo").Status, Running)
	b.event("core.app.recovered")
}

func TestRefreshFindsProblems(t *testing.T) {
	b := setup(t)
	a := b.activate("demo")
	b.unhealthy = true
	b.must(b.Sync(b.ctx))
	b.must(b.Sync(b.ctx)) // reported once
	eq(t, "Status", b.app1("demo").Status, Unhealthy)
	eq(t, "Ereignis", b.event("core.app.unhealthy").Severity, "warning")

	b.unhealthy, b.version = false, "1.3.0"
	b.must(b.Sync(b.ctx))
	eq(t, "Version", b.app1("demo").Version, "1.3.0")
	eq(t, "Log", b.logged("Version 1.2.0 → 1.3.0"), true)

	// a container that was just started gets time
	b.must(b.Restart(b.ctx, b.app1("demo")))
	b.unhealthy = true
	b.must(b.Sync(b.ctx))
	eq(t, "Status", b.app1("demo").Status, Starting)
	b.now = b.now.Add(time.Minute)
	b.must(b.Sync(b.ctx))
	eq(t, "Status", b.app1("demo").Status, Unhealthy)

	clear(b.containers)
	b.must(b.Sync(b.ctx))
	eq(t, "Status", b.app1("demo").Status, Failed)

	b.dockerDown = true
	if err := b.Sync(b.ctx); err == nil || err.Error() != "Docker ist nicht erreichbar." {
		t.Error(err)
	}
	_ = a
}

// What the check saw is void when somebody did something with the app meanwhile.
func TestRefreshDoesNotOverwrite(t *testing.T) {
	b := setup(t)
	old := b.activate("demo")
	b.containers["pk95-demo"].running = false
	b.exec(`UPDATE installed_apps SET step = 'Sicherung'`)
	b.must(b.Refresh(b.ctx, old))
	eq(t, "während einer Sicherung", b.app1("demo").Status, Running)
	b.exec(`UPDATE installed_apps SET step = NULL, status = 'stopped'`)
	b.must(b.Refresh(b.ctx, old))
	eq(t, "nach dem Stoppen", b.eventCount("core.app.stopped"), 0)
}

func TestRemove(t *testing.T) {
	b := setup(t)
	b.must(b.Remove(b.ctx, b.activate("demo"), true))
	if _, err := b.App(b.ctx, "demo"); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
	eq(t, "Container", len(b.containers), 0)
	eq(t, "Volume", b.volumes["pk95-demo-data"], true)
	b.must(b.Remove(b.ctx, b.activate("demo"), false))
	eq(t, "Volume", b.volumes["pk95-demo-data"], false)

	a := b.activate("demo")
	b.dockerDown = true
	if err := b.Remove(b.ctx, a, true); err == nil {
		t.Error("Docker war weg")
	}
	eq(t, "Status", b.app1("demo").Status, Failed)
}

func TestRecover(t *testing.T) {
	b := setup(t)
	a := b.activate("demo")
	b.tasks.Direct = false

	// stopped in the middle of a backup: the container stands still
	b.containers["pk95-demo"].running = false
	b.exec(`UPDATE installed_apps SET step = 'Sicherung'`)
	b.exec(`INSERT INTO backups (app_id, reason, status) VALUES ('demo', 'manual', 'running')`)
	b.must(b.Recover(b.ctx))
	eq(t, "läuft wieder", b.containers["pk95-demo"].running, true)
	eq(t, "Schritt", b.app1("demo").Step, "")
	list, err := b.FindBackups(b.ctx, ``)
	b.must(err)
	eq(t, "Sicherung", list[0].Status, "failed")

	// in the middle of an installation
	b.exec(`UPDATE installed_apps SET status = 'installing', step = 'Image laden'`)
	b.must(b.Recover(b.ctx))
	a = b.app1("demo")
	eq(t, "Status", a.Status+a.Step, Failed)
	contains(t, a.Error, "Neustart von Core")

	// one that has not begun yet goes on
	_, err = b.Activate(b.ctx, "demo", "")
	b.must(err)
	b.must(b.Recover(b.ctx))
	eq(t, "Status", b.app1("demo").Status, Installing)
}

func shipped(files fstest.MapFS, _ *config.Config) {
	dir := os.DirFS("../../catalog")
	names, _ := fs.Glob(dir, "*.yaml")
	for _, n := range names {
		raw, _ := fs.ReadFile(dir, n)
		files[n] = &fstest.MapFile{Data: raw}
	}
}

func TestUptimeAndItsStatusPages(t *testing.T) {
	b := setup(t, shipped)
	b.labels = map[string]string{"org.opencontainers.image.version": "1.1.0"}
	calls := 0
	b.LinkStatusPages = func(contextT) error { calls++; return errors.New("geht gerade nicht") }
	a := b.activate("uptime")
	eq(t, "Status", a.Status, Running)
	eq(t, "Tag", a.Tag, "1.1.0")
	eq(t, "Aufrufe", calls, 1)
	host := b.containers["pk95-uptime"].spec["HostConfig"].(docker.M)
	ports := host["PortBindings"].(docker.M)
	eq(t, "Port der Statusseiten", ports["3002/tcp"].([]any)[0].(docker.M)["HostPort"].(string), "3002")
	eq(t, "nur dieser", len(ports), 1)
	eq(t, "Umgebung", slices.Contains(b.env("pk95-uptime"), "PUBLIC_PORT=3002"), true)
	b.activate("demo")
	eq(t, "andere Apps", calls, 1)
}

func TestContainerSpec(t *testing.T) {
	b := setup(t, shipped, func(files fstest.MapFS, _ *config.Config) {
		files["tool.yaml"] = &fstest.MapFile{Data: []byte("id: tool\nname: Tool\nimage: x/tool\nport: 80\nvolumes: [{name: data, target: /data}]\n" +
			"ports: ['8443:443', '53:53/udp']\nsysctls: {net.ipv4.ping_group_range: '0 65535'}\n")}
	})
	spec := b.spec(b.ctx, b.catalog.Find("tool"), "geheim", "x/tool:1.4.0")
	host := spec["HostConfig"].(docker.M)
	eq(t, "Image", spec["Image"].(string), "x/tool:1.4.0")
	eq(t, "Netz", host["NetworkMode"].(string), "pk95")
	for _, want := range []string{"PK95_CORE_MODE=1", "PK95_CORE_URL=http://pk95core:8080", "PK95_CORE_TOKEN=geheim"} {
		eq(t, want, slices.Contains(spec["Env"].([]string), want), true)
	}
	eq(t, "Merkmal", fmt.Sprint(spec["Labels"]), "map[pk95.app:tool pk95.managed:1]")
	eq(t, "Neustart", host["RestartPolicy"].(docker.M)["Name"].(string), "unless-stopped")
	eq(t, "Sysctl", host["Sysctls"].(map[string]string)["net.ipv4.ping_group_range"], "0 65535")
	eq(t, "Name im Netz", spec["NetworkingConfig"].(docker.M)["EndpointsConfig"].(docker.M)["pk95"].(docker.M)["Aliases"].([]string)[0], "pk95-tool")
	eq(t, "Port", host["PortBindings"].(docker.M)["443/tcp"].([]docker.M)[0]["HostPort"].(string), "8443")
	eq(t, "Port", host["PortBindings"].(docker.M)["53/udp"].([]docker.M)[0]["HostPort"].(string), "53")

	// PK95 Proxy: on the host's network, with a folder of the host on top of its volume
	proxy := b.catalog.Find("proxy")
	spec = b.spec(b.ctx, proxy, "geheim", "x")
	host = spec["HostConfig"].(docker.M)
	eq(t, "Netz", host["NetworkMode"].(string), "host")
	eq(t, "kein eigenes Netz", spec["NetworkingConfig"] == nil && host["PortBindings"] == nil, true)
	eq(t, "Rechte", slices.Contains(host["CapAdd"].([]string), "NET_ADMIN"), true)
	eq(t, "Core", slices.Contains(spec["Env"].([]string), "PK95_CORE_URL=http://127.0.0.1:8080"), true)
	mounts := host["Mounts"].([]docker.M)
	eq(t, "Volume", mounts[0]["Source"].(string)+mounts[0]["Target"].(string), "pk95-proxy-data/var/lib/pk95proxy")
	last := mounts[len(mounts)-1]
	eq(t, "Ordner", last["Type"].(string)+last["Source"].(string)+last["Target"].(string), "bind/srv/pk95/certs/var/lib/pk95proxy/acme-export")

	for _, c := range []struct {
		stored any
		want   string
	}{{nil, "2001"}, {3005, "3005"}, {"3006", "3006"}, {"", "2001"}, {500, "2001"}, {"abc", "2001"}, {70000, "2001"}} {
		if c.stored != nil {
			b.setting("proxy_certs_gid", c.stored)
		}
		if env := b.spec(b.ctx, proxy, "geheim", "x")["Env"].([]string); !slices.Contains(env, "PK95PROXY_CERTS_GID="+c.want) {
			t.Errorf("%v: nicht %s", c.stored, c.want)
		}
	}
}

func TestContainerSpecsOfDnsAndFile(t *testing.T) {
	b := setup(t, shipped)
	env := func(id string) []string {
		return b.spec(b.ctx, b.catalog.Find(id), "geheim", "x")["Env"].([]string)
	}
	dns := b.spec(b.ctx, b.catalog.Find("dns"), "geheim", "x")
	host := dns["HostConfig"].(docker.M)
	eq(t, "Adresse", b.catalog.Find("dns").BaseURL(), "http://host.docker.internal:8053")
	eq(t, "Netz", host["NetworkMode"].(string), "host")
	eq(t, "Rechte", host["CapAdd"] == nil && dns["NetworkingConfig"] == nil, true)
	eq(t, "Volume", host["Mounts"].([]docker.M)[0]["Target"].(string), "/var/lib/pk95dns")
	for _, want := range []string{"PK95DNS_LISTEN=0.0.0.0:8053", "PK95_CORE_URL=http://127.0.0.1:8080"} {
		eq(t, want, slices.Contains(env("dns"), want), true)
	}

	host = b.spec(b.ctx, b.catalog.Find("file"), "geheim", "x")["HostConfig"].(docker.M)
	eq(t, "Adresse", b.catalog.Find("file").BaseURL(), "http://host.docker.internal:8445")
	eq(t, "Netz", host["NetworkMode"].(string), "host")
	eq(t, "Rechte", strings.Join(host["CapAdd"].([]string), " "), "NET_ADMIN NET_RAW")
	var targets []string
	for _, m := range host["Mounts"].([]docker.M) {
		targets = append(targets, m["Target"].(string))
	}
	eq(t, "Ordner", strings.Join(targets, " "), "/var/lib/samba /etc/samba /var/lib/pk95file /srv/files")
	eq(t, "Datenordner", slices.Contains(env("file"), "PK95FILE_DATA_ROOT=/srv/files"), true)

	// the suggested address comes from the setting, an invalid one is no suggestion
	eq(t, "ohne Vorschlag", slices.Contains(env("file"), "PK95FILE_DEFAULT_IP="), true)
	b.setting("file_default_ip", "192.168.1.21")
	eq(t, "Vorschlag", slices.Contains(env("file"), "PK95FILE_DEFAULT_IP=192.168.1.21"), true)
	b.setting("file_default_ip", "files.example.com")
	eq(t, "kein Name", slices.Contains(env("file"), "PK95FILE_DEFAULT_IP="), true)
}

func TestContainerSpecsOfTimeDyndnsAndUptime(t *testing.T) {
	b := setup(t, shipped)
	for _, c := range []struct{ id, base, network, rights, target, env string }{
		{"time", "http://host.docker.internal:8123", "host", "[NET_ADMIN NET_RAW]", "/var/lib/pk95time", "PK95TIME_LISTEN=0.0.0.0:8123"},
		{"dyndns", "http://host.docker.internal:8470", "host", "[]", "/var/lib/pk95dyndns", "PK95DYNDNS_LISTEN=0.0.0.0:8470"},
		{"ad", "http://host.docker.internal:8389", "host", "[]", "/var/lib/samba", "PK95AD_DNS_PORT=5300"},
		{"uptime", "http://pk95-uptime:3001", "pk95", "[]", "/data", "DATA_DIR=/data"},
	} {
		app := b.catalog.Find(c.id)
		spec := b.spec(b.ctx, app, "geheim", "x")
		host := spec["HostConfig"].(docker.M)
		rights, _ := host["CapAdd"].([]string)
		eq(t, c.id+", Adresse", app.BaseURL(), c.base)
		eq(t, c.id+", Netz", host["NetworkMode"].(string), c.network)
		eq(t, c.id+", Rechte", fmt.Sprint(rights), c.rights)
		eq(t, c.id+", Volume", host["Mounts"].([]docker.M)[0]["Target"].(string), c.target)
		eq(t, c.id+", Umgebung", slices.Contains(spec["Env"].([]string), c.env), true)
		for _, e := range spec["Env"].([]string) {
			if strings.HasPrefix(e, "PK95DYNDNS_SECRET_KEY") {
				t.Error("den Schlüssel seiner Zugangsdaten macht DynDNS selbst")
			}
		}
	}
	time := func() []string { return b.spec(b.ctx, b.catalog.Find("time"), "geheim", "x")["Env"].([]string) }
	b.setting("time_default_ip", "192.168.1.22")
	eq(t, "Vorschlag", slices.Contains(time(), "PK95TIME_DEFAULT_IP=192.168.1.22"), true)
	b.setting("time_default_ip", "ntp.example.com")
	eq(t, "kein Name", slices.Contains(time(), "PK95TIME_DEFAULT_IP="), true)
}

func TestManifest(t *testing.T) {
	const good = `{"id": "demo", "name": " Demo ", "version": "1.0.0", "protocol": 1, "menu": [{"key": "host-list", "label": "Hosts"}], "neu": true}`
	m, err := parseManifest([]byte(good))
	if err != nil || m.Name != "Demo" || m.Icon != "box" || m.Menu[0].Icon != "box" || m.Capabilities == nil || m.Events == nil {
		t.Errorf("%+v, %v", m, err)
	}
	for _, c := range [][2]string{{`"demo"`, `""`}, {`" Demo "`, `" "`}, {`"1.0.0"`, `""`}, {`1,`, `"eins",`}, {`1,`, `0,`}, {`host-list`, `../geheim`}, {`host-list`, `Host`}, {`"Hosts"`, `""`}, {`}`, `]`}} {
		if m, err := parseManifest([]byte(strings.Replace(good, c[0], c[1], 1))); err == nil {
			t.Errorf("%s als %s wird angenommen: %+v", c[0], c[1], m)
		}
	}
}

// ---- backups -------------------------------------------------------------------------------------

func (b *bench) backups() []*Backup {
	b.t.Helper()
	list, err := b.FindBackups(b.ctx, `ORDER BY id`)
	b.must(err)
	return list
}

func TestBackup(t *testing.T) {
	b := setup(t)
	b.prepares = true
	b.activate("demo")
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	list := b.backups()
	eq(t, "Status", list[0].Status, "done")
	eq(t, "Größe", list[0].Size, 2048)
	eq(t, "Version", list[0].Version, "1.2.0")
	file := list[0].Files["data"]
	eq(t, "Ordner", filepath.Dir(file), filepath.Join(b.cfg.DataDir, "backups", "demo"))
	if _, err := os.Stat(file); err != nil {
		t.Error(err)
	}
	run := b.runs[0]
	eq(t, "Befehl", run.script, "umask 027 && tar czf '/backups/"+filepath.Base(file)+"' -C /source .")
	source := run.mounts[0].(docker.M)
	eq(t, "Quelle", source["Source"].(string), "pk95-demo-data")
	eq(t, "nur lesen", source["ReadOnly"].(bool), true)
	eq(t, "läuft wieder", b.containers["pk95-demo"].running, true)
	eq(t, "App schreibt vorher alles weg", slices.Contains(b.requests, "/core/backup/prepare"), true)
	eq(t, "Hilfscontainer ist weg", len(b.containers), 1)
	eq(t, "Schritt", b.app1("demo").Step, "")
	eq(t, "Log", b.logged("Sicherung erstellt (2,0 KB)"), true)
}

func TestFailedBackup(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	b.helperExit, b.helperOutput = 2, "kein Platz"
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	eq(t, "Status", b.backups()[0].Status, "failed")
	contains(t, b.backups()[0].Error, "Code 2: kein Platz")
	eq(t, "läuft wieder", b.containers["pk95-demo"].running, true)
	eq(t, "Ereignis", b.event("core.backup.failed").Severity, "critical")
	eq(t, "nicht angekündigt, nicht gefragt", slices.Contains(b.requests, "/core/backup/prepare"), false)
	if err := b.restore(b.ctx, b.backups()[0], b.app1("demo")); err == nil {
		t.Error("eine halbe Sicherung lässt sich nicht zurückspielen")
	}
}

func TestRestore(t *testing.T) {
	b := setup(t)
	b.activate("demo")
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	k := b.backups()[0]
	b.must(b.QueueRestore(b.ctx, k))
	run := b.runs[len(b.runs)-1]
	eq(t, "Befehl", run.script, "find /target -mindepth 1 -delete && tar xzf /backups/'"+filepath.Base(k.Files["data"])+"' -C /target")
	eq(t, "Ziel", run.mounts[0].(docker.M)["Source"].(string), "pk95-demo-data")
	eq(t, "läuft wieder", b.containers["pk95-demo"].running, true)

	// without the file nothing is touched
	b.must(os.Remove(k.Files["data"]))
	n := len(b.runs)
	b.must(b.QueueRestore(b.ctx, k))
	eq(t, "Hilfscontainer", len(b.runs), n)
	contains(t, b.event("core.backup.restore_failed").Body, "fehlt")
}

func TestOldBackupsGo(t *testing.T) {
	b := setup(t)
	b.setting("backup_keep", 2)
	b.activate("demo")
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	first := b.backups()[0]
	b.exec(`INSERT INTO backups (app_id, reason, status, files, created_at) VALUES ('demo', 'manual', 'failed', '[]', '2026-11-01 10:00:00')`)
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	list := b.backups()
	eq(t, "Anzahl", len(list), 2)
	if _, err := os.Stat(first.Files["data"]); !errors.Is(err, os.ErrNotExist) {
		t.Error("die Datei ist noch da")
	}

	outside := filepath.Join(t.TempDir(), "fremd")
	b.must(os.WriteFile(outside, nil, 0o600))
	b.must(b.DeleteBackup(b.ctx, &Backup{ID: list[0].ID, Files: map[string]string{"data": outside}}))
	if _, err := os.Stat(outside); err != nil {
		t.Error("eine Datei außerhalb des Sicherungsordners wurde gelöscht")
	}
}

func TestHostFolders(t *testing.T) {
	bind := func(files fstest.MapFS, _ *config.Config) {
		files["demo.yaml"] = &fstest.MapFile{Data: []byte(demoYAML + "binds:\n  - source: /srv/pk95/demo-export\n    target: /data/export\n    create: true\n")}
	}
	b := setup(t, bind)
	b.activate("demo")
	eq(t, "Vorbereitung", b.runs[0].script, "chmod 0755 /bindroot && mkdir -p '/bindroot/demo-export'")
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	contains(t, b.runs[1].script, "' '--exclude=./export' -C /source .")
	eq(t, "nur das Volume", len(b.backups()[0].Files), 1)

	b = setup(t, bind)
	b.helperExit, b.helperOutput = 1, "Operation not permitted"
	eq(t, "Status", b.activate("demo").Status, Running)
	eq(t, "Log", b.logged("Host-Ordner unter /srv/pk95 vorbereiten endete mit Code 1: Operation not permitted"), true)
}
