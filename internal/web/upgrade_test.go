package web

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// The way from 1.43 to 2.0 and back, with both programs on the same data. PK95_UPGRADE is a command that runs
// them: "old" and "new" start that version, "php …" runs tools/upgrade/old.php in 1.43 and prints JSON, "file …"
// prints the mode and owner of a file in the storage volume. tools/upgrade/docker.sh does it with the images.
type crossing struct {
	*browser
	command string
	address string
	docker  bool
}

func (x *crossing) run(args ...string) string {
	x.t.Helper()
	cmd := exec.Command("sh", append([]string{x.command}, args...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		x.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (x *crossing) php(args ...string) (out step) {
	x.t.Helper()
	text := x.run(append([]string{"php"}, args...)...)
	if err := json.Unmarshal([]byte(text[strings.LastIndex(text, "\n")+1:]), &out); err != nil {
		x.t.Fatalf("%v: %v\n%s", args, err, text)
	}
	return out
}

// start changes the version that runs and waits until it answers.
func (x *crossing) start(which string) {
	x.t.Helper()
	x.t.Log("== ", which)
	x.run(which)
	for range 90 {
		if res, err := http.Get(x.base + "/up"); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(time.Second)
	}
	x.t.Fatal(which, "antwortet nicht")
}

// remembered is a browser that was closed: only the cookie of "Angemeldet bleiben" is left.
func (x *crossing) remembered(name, value string) {
	x.clean()
	at, _ := url.Parse(x.base)
	x.http.Jar.SetCookies(at, []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}

// cookie of "Angemeldet bleiben" as this browser has it now.
func (x *crossing) cookie(name string) string {
	x.t.Helper()
	at, _ := url.Parse(x.base)
	for _, c := range x.http.Jar.Cookies(at) {
		if c.Name == name {
			return c.Value
		}
	}
	x.t.Fatal("kein Cookie", name)
	return ""
}

func (x *crossing) passkey(d *device, who string) {
	x.t.Helper()
	x.clean()
	if code, out := x.json("POST", "/passkeys/login", step{"credential": d.get(x.options("/passkeys/login/options"))}); code != 200 || !x.signedIn() {
		x.t.Errorf("Anmeldung mit dem Passkey %s: %d %v", who, code, out)
	}
}

var (
	endpoint = regexp.MustCompile(`data-update-uri="(?:https?://[^/"]+)?([^"]+)"`)
	links    = regexp.MustCompile(`href="(?:https?://[^/"]+)?(/[^"#]*)"`)
)

// stale is a page that stayed open while the version changed: its next request must ask to reload.
func (x *crossing) stale(address string) {
	x.t.Helper()
	r, err := http.NewRequest("POST", x.base+address, strings.NewReader(`{"_token":"alt","components":[{"snapshot":"{}","updates":{},"calls":[]}]}`))
	if err == nil {
		r.Header.Set("X-Livewire", "1")
		r.Header.Set("Content-Type", "application/json")
	}
	if res, _ := x.do(r, err); res.StatusCode != 419 {
		x.t.Errorf("eine noch offene Seite bekommt %d statt 419", res.StatusCode)
	}
}

func (x *crossing) endpoint() string {
	x.t.Helper()
	_, page := x.get("/settings")
	m := endpoint.FindStringSubmatch(page)
	if m == nil {
		x.t.Fatal("die Seite nennt ihre Adresse nicht")
	}
	return m[1]
}

// tour opens every page the menu leads to.
func (x *crossing) tour() {
	x.t.Helper()
	_, home := x.get("/")
	seen := []string{}
	for _, m := range links.FindAllStringSubmatch(home, -1) {
		path := strings.ReplaceAll(m[1], "&amp;", "&")
		if slices.Contains(seen, path) || regexp.MustCompile(`^/(build|img|fonts|livewire|favicon|logout)`).MatchString(path) {
			continue
		}
		seen = append(seen, path)
		if res, _ := x.get(path); res.StatusCode != 200 {
			x.t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	for _, must := range []string{"/apps", "/events", "/notifications", "/automation", "/settings", "/settings/updates"} {
		if !slices.Contains(seen, must) {
			x.t.Errorf("%s fehlt im Menü: %v", must, seen)
		}
	}
	x.t.Log(len(seen), "Seiten geöffnet")
}

func rows(dump step, table string) (out []step) {
	list, _ := dump[table].([]any)
	for _, r := range list {
		out = append(out, r.(step))
	}
	return out
}

func row(t *testing.T, dump step, table, field string, value any) step {
	t.Helper()
	for _, r := range rows(dump, table) {
		if fmt.Sprint(r[field]) == fmt.Sprint(value) {
			return r
		}
	}
	t.Errorf("%s: %s %v fehlt", table, field, value)
	return step{}
}

// kept compares what 1.43 read before with what it reads now; names in but may have changed.
func kept(t *testing.T, what string, before, after step, but ...string) {
	t.Helper()
	for field, old := range before {
		was, _ := json.Marshal(old)
		is, _ := json.Marshal(after[field])
		if string(was) != string(is) && !slices.Contains(but, field) {
			t.Errorf("%s, %s: vorher %s, jetzt %s", what, field, was, is)
		}
	}
}

func TestUpgradeAndBack(t *testing.T) {
	command := os.Getenv("PK95_UPGRADE")
	if command == "" {
		t.Skip("braucht PK95 Core 1.43, siehe tools/upgrade")
	}
	x := &crossing{browser: &browser{t: t, base: os.Getenv("PK95_UPGRADE_URL")}, command: command, docker: os.Getenv("PK95_UPGRADE_DOCKER") != ""}
	x.clean()
	const name, first, second = "beispiel", "beispiel-passwort-1", "beispiel-passwort-2"
	laptop, phone := newDevice(t), newDevice(t)
	add := func(d *device, label, password string) {
		t.Helper()
		x.wants(204, "POST", "/profile/confirm", step{"password": password})
		if code, out := x.json("POST", "/user/passkeys", step{"name": label, "credential": d.create(x.options("/user/passkeys/options"))}); code >= 300 {
			t.Fatalf("Passkey %s: %d %v", label, code, out)
		}
	}

	// ---- 1.43: somebody has used it for a while
	x.start("old")
	cookie := x.php("seed")["cookie"].(string)
	if x.docker {
		if got := x.php("install", "uptime"); got["status"] != "running" {
			t.Fatal("PK95 Uptime in 1.43:", got)
		}
	}
	x.login(name, first, "remember")
	remember := x.cookie(cookie)
	add(laptop, "Laptop", first)
	x.passkey(laptop, "Laptop in 1.43")
	open := x.endpoint()
	before := x.php("dump")

	// ---- 2.0 takes over
	x.start("new")
	if x.docker {
		x.settled()
	}
	x.remembered(cookie, remember)
	if !x.signedIn() {
		t.Fatal("„Angemeldet bleiben“ von 1.43 gilt nicht mehr")
	}
	x.stale(open)
	x.prefix = strings.TrimSuffix(x.endpoint(), "/update")
	x.tour()
	x.open("/notifications", "notifications").sees("Kanal telegram", "Kanal email", "Kanal ntfy", "Kanal webhook")
	x.open("/events", "events").sees("nas ist ausgefallen", "Sicherung „fertig“", "Text mit Umlauten äöü")
	p := x.open("/settings", "settings")
	p.want("maintenanceTime", "04:15")
	p.want("backupKeep", "5")
	p.want("idleMinutes", "240")
	p.want("proxyCertsGid", "2105")
	p = x.open("/automation", "automation")
	p.want("baseDomain", "apps.example.com")
	p.want("proxy", false)
	p.want("lanIp", "192.0.2.10")
	p.sees("wiki.apps.example.com")
	if x.docker { // both versions look for the containers, and these two apps have none
		x.open("/apps", "apps").sees("Der Container existiert nicht mehr. App neu aktivieren.")
	} else {
		x.open("/apps", "apps").sees("Port 53 ist belegt: „systemd-resolved“", "Unterbrochen durch einen Neustart von Core")
	}
	x.passkey(laptop, "Laptop in 2.0")

	// ---- and it is used
	x.remembered(cookie, remember)
	x.open("/settings", "settings").send(step{"maintenanceTime": "05:45", "backupKeep": "9", "idleMinutes": "120"}, call("save")).notice("success", "Einstellungen gespeichert.")
	p = x.open("/automation", "automation").send(step{"baseDomain": "neu.example.com", "proxy": true, "dns": true}, call("save"))
	p.notice("success", "")
	x.open("/settings/updates", "updates").set("corePolicy", "all").notice("success", "")
	x.open("/settings/updates", "updates").set("policyOf.dns", "patch").notice("success", "")
	p = x.open("/notifications", "notifications").call("create")
	p.send(step{"form.name": "Neu aus 2.0", "form.type": "ntfy"})
	p.send(step{"form.url": "http://127.0.0.1:9", "form.topic": "neu", "form.token": "tk_neu-äöü", "form.types": "core.*"}, call("save")).notice("success", "Kanal angelegt.")
	email := row(t, before, "channels", "type", "email")["id"]
	p = x.open("/notifications", "notifications").call("edit", email)
	p.send(step{"form.to": "neu@example.com"}, call("save")).notice("success", "Kanal gespeichert.")
	add(phone, "Telefon", first)
	var backup bool
	if x.docker {
		backup = x.realApps()
	}
	if res, _ := x.post("/profile", "/profile", url.Values{"current": {first}, "password": {second}, "password2": {second}}); res.StatusCode != http.StatusFound {
		t.Error("neues Passwort:", res.StatusCode)
	}
	x.clean()
	x.login(name, second, "remember")
	if !x.signedIn() {
		t.Fatal("Anmeldung mit dem neuen Passwort in 2.0")
	}
	since := x.cookie(cookie)
	open = x.endpoint()
	if x.docker {
		for file, want := range map[string]string{"app/private/app.key": "600 82", "database.sqlite": "640 82", "database-vor-2.0.sqlite": "640 82"} {
			if got := x.run("file", file); got != want {
				t.Errorf("%s: %s statt %s", file, got, want)
			}
		}
		if got := x.run("backups", "file"); got != "750 82" {
			t.Errorf("der Ordner der Sicherungen von PK95 File: %s statt 750 82", got)
		}
	}

	// ---- back to 1.43
	x.start("old")
	after := x.php("dump")
	x.remembered(cookie, since)
	if !x.signedIn() {
		t.Error("„Angemeldet bleiben“ von 2.0 gilt in 1.43 nicht")
	}
	x.stale(open)
	x.tour()
	x.passkey(laptop, "Laptop zurück in 1.43")
	x.passkey(phone, "Telefon, angelegt in 2.0, in 1.43")
	x.clean()
	if x.login(name, first); x.signedIn() {
		t.Error("das alte Passwort gilt noch")
	}
	x.clean()
	if x.login(name, second); !x.signedIn() {
		t.Error("das neue Passwort gilt in 1.43 nicht")
	}
	x.compare(before, after)
	if x.docker {
		was, is := before["answers"].(step)["uptime"].(step), after["answers"].(step)["uptime"].(step)
		if is["healthy"] != true || was["manifest"] != is["manifest"] {
			t.Error("PK95 Uptime nach dem Rückweg:", is)
		}
		if list, _ := json.Marshal(is["monitors"]); !strings.Contains(string(list), "Aus Core 2.0") {
			t.Errorf("der Monitor aus 2.0 fehlt: %s", list)
		}
		if backup {
			b := row(t, after, "backups", "app_id", "uptime")
			if b["status"] != "done" || b["size"].(float64) == 0 || b["files"].(step)["data"] == nil {
				t.Error("die Sicherung aus 2.0 in 1.43:", b)
			}
		}
	}

	// ---- and forward again
	x.start("new")
	x.clean()
	x.login(name, second)
	if !x.signedIn() {
		t.Fatal("Anmeldung nach dem zweiten Umstieg")
	}
	x.prefix = strings.TrimSuffix(x.endpoint(), "/update")
	x.tour()
	x.open("/settings", "settings").want("maintenanceTime", "05:45")
	x.open("/notifications", "notifications").sees("Neu aus 2.0")
	x.passkey(phone, "Telefon nach dem zweiten Umstieg")
}

// compare checks every record 1.43 wrote: 2.0 may only have changed what was changed on purpose.
func (x *crossing) compare(before, after step) {
	t := x.t
	t.Helper()
	settings := after["settings"].(step)
	kept(t, "Einstellungen", before["settings"].(step), settings, "maintenance_time", "backup_keep", "idle_logout_minutes", "automation_base_domain",
		"automation_proxy", "automation_dns", "core_update_policy", "core_update", "core_update_checked_at", "core_self_update", "core_self_update_result", "maintenance_last_run")
	changed := step{"maintenance_time": "05:45", "backup_keep": 9.0, "idle_logout_minutes": 120.0, "automation_base_domain": "neu.example.com",
		"automation_proxy": true, "automation_dns": true, "core_update_policy": "all"}
	for key, want := range changed {
		if settings[key] != want {
			t.Errorf("Einstellung %s: %#v statt %#v", key, settings[key], want)
		}
	}
	// whatever sorts by it or shows it expects the same kind of time
	times := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.000000Z$`)
	for _, table := range []string{"users", "apps", "channels", "events", "links", "backups"} {
		for _, r := range rows(after, table) {
			for _, field := range []string{"created_at", "updated_at", "occurred_at", "checked_at", "last_seen_at", "update_checked_at"} {
				if v, ok := r[field].(string); ok && !times.MatchString(v) {
					t.Errorf("%s %v, %s: %q", table, r["id"], field, v)
				}
			}
		}
	}

	kept(t, "Konto", rows(before, "users")[0], rows(after, "users")[0], "password", "remember_token", "updated_at")
	for _, r := range rows(before, "apps") {
		now := row(t, after, "apps", "app_id", r["app_id"])
		switch r["app_id"] {
		case "dns":
			if x.docker {
				r["error"] = "Der Container existiert nicht mehr. App neu aktivieren."
			}
			kept(t, "PK95 DNS", r, now, "update_policy", "updated_at", "available_version", "available_build", "update_checked_at")
			if now["update_policy"] != "patch" {
				t.Error("Update-Regel von PK95 DNS:", now["update_policy"])
			}
		case "dyndns":
			kept(t, "PK95 DynDNS", r, now, "status", "step", "error", "updated_at")
			if now["status"] != "failed" || now["step"] != nil || now["error"] == nil {
				t.Error("die unterbrochene Aktivierung:", now["status"], now["step"], now["error"])
			}
		default:
			kept(t, fmt.Sprint(r["app_id"]), r, now, "updated_at", "last_seen_at", "available_version", "available_build", "update_checked_at", "manifest")
		}
	}
	for _, r := range rows(before, "channels") {
		now := row(t, after, "channels", "id", r["id"])
		if r["type"] != "email" {
			kept(t, "Kanal "+r["type"].(string), r, now)
			continue
		}
		kept(t, "Kanal E-Mail", r, now, "config", "updated_at")
		kept(t, "Zugang des Kanals E-Mail", r["config"].(step), now["config"].(step), "to")
		if now["config"].(step)["to"] != "neu@example.com" {
			t.Error("geänderter Empfänger:", now["config"].(step)["to"])
		}
	}
	made := row(t, after, "channels", "name", "Neu aus 2.0")
	if c, _ := made["config"].(step); made["type"] != "ntfy" || made["enabled"] != true || c["token"] != "tk_neu-äöü" || c["topic"] != "neu" ||
		fmt.Sprint(made["types"]) != "[core.*]" {
		t.Error("der Kanal aus 2.0 in 1.43:", made["type"], made["enabled"], made["types"])
	}
	for _, table := range []string{"events", "links", "logs"} {
		for _, r := range rows(before, table) {
			var own []string
			if table == "links" { // the automation is on since 2.0 and runs every five minutes, perhaps just now
				own = []string{"updated_at", "dns_message"}
			}
			kept(t, table, r, row(t, after, table, "id", r["id"]), own...)
		}
	}
	for _, r := range rows(before, "backups") {
		now := row(t, after, "backups", "id", r["id"])
		if r["status"] == "running" {
			kept(t, "unterbrochene Sicherung", r, now, "status", "error", "updated_at")
			if now["status"] != "failed" {
				t.Error("die unterbrochene Sicherung läuft noch:", now["status"])
			}
			continue
		}
		kept(t, "Sicherung", r, now)
	}
	old := rows(before, "passkeys")[0]
	now := row(t, after, "passkeys", "id", old["id"])
	kept(t, "Passkey", old, now, "credential", "last_used_at", "updated_at")
	was, is := old["credential"].(step), now["credential"].(step)
	kept(t, "Passkey", was, is, "counter")
	if fresh, _ := row(t, after, "passkeys", "name", "Telefon")["credential"].(step); len(fresh) < len(was)-1 {
		t.Errorf("ein Passkey aus 2.0 hat andere Felder: %v statt %v", fresh, was)
	}
}

// settled waits for Core's own update to be recorded.
func (x *crossing) settled() {
	x.t.Helper()
	x.login("beispiel", "beispiel-passwort-1")
	for range 80 {
		_, page := x.get("/events")
		if strings.Contains(page, "PK95 Core wurde aktualisiert") {
			return
		}
		if strings.Contains(page, "Update von PK95 Core fehlgeschlagen") {
			break
		}
		time.Sleep(2 * time.Second)
	}
	x.t.Error("das Update von Core ist nicht als fertig vermerkt")
}

// realApps uses the app 1.43 installed, with its token, through 2.0: pages, stop and start, a backup.
func (x *crossing) realApps() bool {
	x.t.Helper()
	p := x.open("/apps/uptime/monitors", "uptime.monitors").works().call("create")
	p.send(step{"form.name": "Aus Core 2.0", "form.url": "http://pk95core:8080/up"}, call("save")).refuses()
	x.open("/apps/uptime/monitors", "uptime.monitors").sees("Aus Core 2.0")
	wait := func(what, text string) string {
		x.t.Helper()
		page := ""
		for range 60 {
			if page = html.UnescapeString(x.open("/apps/uptime", "app").html); strings.Contains(page, text) {
				return page
			}
			time.Sleep(2 * time.Second)
		}
		x.t.Errorf("%s: %q erscheint nicht", what, text)
		return ""
	}
	x.open("/apps", "apps").call("stop", "uptime").notice("success", "Gestoppt.")
	wait("Stopp", "Gestoppt")
	x.open("/apps", "apps").call("start", "uptime").notice("success", "Gestartet.")
	wait("Start", "Läuft")
	x.open("/apps/uptime", "app").call("backupNow").notice("success", "")
	page := wait("Sicherung", "$wire.restore(")
	_, id, _ := strings.Cut(page, "$wire.restore(")
	id, _, _ = strings.Cut(id, ")")
	if page == "" {
		return false
	}
	x.open("/apps/uptime", "app").call("restore", id).notice("success", "")
	time.Sleep(3 * time.Second)
	wait("Rücksicherung", "$wire.restore(") // the button is back when nothing runs any more
	x.open("/apps/uptime/monitors", "uptime.monitors").sees("Aus Core 2.0")
	return true
}
