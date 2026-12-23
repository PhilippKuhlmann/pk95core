package web

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
)

var agoMillis = func(d time.Duration) int64 { return noon.Add(-d).UnixMilli() }

func lxcApp(id, name string, more step) step {
	a := step{"id": id, "name": name, "summary": name + " im Container", "category": "Netzwerk", "version": "1.2.0", "website": "https://" + id + ".example", "tags": list{"dns"}, "has_icon": false,
		"resources": step{"cores": 1, "memory": 1024, "swap": 512, "disk": 8}, "deployed": 0, "template": "debian-13-standard"}
	maps.Copy(a, more)
	return a
}

func lxcDeployment(id int, status string, more step) step {
	d := step{"id": id, "app_id": "adguard-home", "app_name": "AdGuard Home", "has_icon": true, "connection": step{"id": 1, "name": "Homelab"}, "node": "pve1", "vmid": 100050 + id,
		"hostname": fmt.Sprint("dns", id), "net_mode": "static", "ip": fmt.Sprint("192.0.2.", id), "status": status, "step": "done", "error": "", "cancel_requested": false,
		"active": status == "queued" || status == "running" || status == "removing", "managed": status == "success", "app_version": "0.107.1", "latest_version": "0.107.1", "app_update": false,
		"os_updates": nil, "has_updates": false, "updates_checked_at": nil, "update_check_error": "", "created_at": agoMillis(2 * time.Hour), "finished_at": agoMillis(time.Hour)}
	maps.Copy(d, more)
	return d
}

func lxcPage(page, pages, total int, items ...any) step {
	return step{"items": append(list{}, items...), "page": page, "pages": pages, "total": total}
}

// lxcPages installs PK95 ProxApps with its pages.
func lxcPages(t *testing.T, answers step) *browser {
	t.Helper()
	return withPages(t, "proxapps", "2.0.0", answers, "dashboard Start", "apps Katalog", "deployments Deployments", "updates Updates", "connections Verbindungen", "settings Einstellungen")
}

// linked is what Core created for a deployment.
func (b *browser) linked(id int, domain, state string, host any, monitors, message string) {
	b.t.Helper()
	b.exec(`DELETE FROM app_links WHERE source_id = ?`, id)
	b.exec(`INSERT INTO app_links (source_app, source_id, name, hostname, domain, target, proxy_host_id, monitor_ids, state, message) VALUES ('proxapps', ?, 'AdGuard Home', 'dns', ?, 'http://192.0.2.1:80', ?, ?, ?, ?)`,
		id, domain, host, monitors, state, message)
}

var lxcSummary = step{"deployments": step{"queued": 1, "running": 1, "removing": 0, "success": 4, "failed": 1, "cancelled": 0, "removed": 3}, "connections": 1, "profiles": 1, "apps": 2, "updates": 0}

func TestProxAppsStart(t *testing.T) {
	b := lxcPages(t, step{
		"/api/summary": lxcSummary, "/api/connections": step{"connections": list{step{"id": 1, "name": "Homelab", "url": "https://pve.example.com:8006"}}},
		"/api/deployments": step{"list": lxcPage(1, 1, 1, lxcDeployment(1, "success", nil), lxcDeployment(2, "failed", step{"ip": ""})), "active": false},
		"/api/apps":        step{"apps": list{lxcApp("adguard-home", "AdGuard Home", step{"has_icon": true})}, "errors": list{}},
		"/api/connections/1/status": step{"ok": true, "version": "9.0.3", "guests": 12, "error": "", "nodes": list{
			step{"node": "pve1", "status": "online", "cpu": 0.126, "maxcpu": 8, "mem": 12 << 30, "maxmem": 16 << 30}, step{"node": "pve2", "status": "offline"}}},
	})
	b.linked(1, "dns.example.de", "active", 3, `["m1"]`, "")
	p := b.page("proxapps", "dashboard")
	p.shows("1 Verbindungen", "1 Apps im Katalog", "4 Erfolgreich ausgerollt", "2 Laufend", "1 Fehlgeschlagen", "Proxmox-Verbindungen", "Letzte Deployments",
		"dns1 · AdGuard Home", "CT 100051", "· 192.0.2.1 · dns.example.de · pve1", "Erfolgreich", "dns2", "Fehler", "App-Katalog", "AdGuard Home im Container")
	p.has(`"/apps/proxapps/deployment?id=1"`, `"/apps/proxapps/deploy?app=adguard-home"`, "/apps/proxapps/icon/adguard-home")
	p.hides("Noch keine Proxmox-Verbindung", "Netzwerkprofil anlegen")

	// the state of a connection comes by itself: Proxmox may be slow
	child := func() *screen {
		t.Helper()
		for _, m := range snapshots.FindAllStringSubmatch(p.html, -1) {
			if s := strings.ReplaceAll(strings.ReplaceAll(m[1], "&#34;", `"`), "&amp;", "&"); strings.Contains(s, `"proxapps.connection-status"`) {
				return (&screen{b: b, token: p.token, snapshot: s}).call("__lazyLoad", "")
			}
		}
		t.Fatal("der Zustand der Verbindung fehlt")
		return nil
	}
	c := child()
	c.shows("Homelab", "https://pve.example.com:8006", "Proxmox VE 9.0.3 · 2 Node(s) · 12 Gäste", "pve1", "8 CPU · 16,0 GB", "CPU", "13 %", "RAM", "75 %", "pve2", "offline")
	c.has("pk-bar", `aria-label="erreichbar"`)
	b.answer("proxapps", step{"/api/connections/1/status": step{"ok": false, "version": "", "guests": 0, "nodes": list{}, "error": "Anmeldung abgelehnt"}})
	c.call("$refresh").shows("Homelab", "Anmeldung abgelehnt")
	c.has(`aria-label="nicht erreichbar"`)

	// what is missing to begin with
	b.answer("proxapps", step{"/api/connections": step{"connections": list{}}})
	p.call("$refresh").shows("Noch keine Proxmox-Verbindung", "Verbindung anlegen")
	b.answer("proxapps", step{"/api/connections": step{"connections": list{step{"id": 1, "name": "Homelab", "url": "u"}}}, "/api/summary": step{"deployments": step{}, "profiles": 0}})
	p.call("$refresh").shows("Tipp: Netzwerkprofil anlegen")
}

func TestProxAppsCatalog(t *testing.T) {
	b := lxcPages(t, step{"/api/apps": step{"apps": list{lxcApp("adguard-home", "AdGuard Home", step{"deployed": 2}), lxcApp("vaultwarden", "Vaultwarden", step{"category": "Sicherheit", "tags": list{"passwort"},
		"resources": step{"cores": 2, "memory": 2048, "swap": 0, "disk": 10}})}, "errors": list{step{"file": "kaputt/app.yaml", "error": "name fehlt"}}}})
	p := b.page("proxapps", "apps")
	p.shows("App-Katalog", "kaputt/app.yaml name fehlt", "AdGuard Home", "Netzwerk", "1 Kern", "1024 MB RAM", "8 GB Disk", "debian-13-standard", "2× ausgerollt", "Vaultwarden", "2 Kerne", "noch nicht ausgerollt")
	p.set("search", " PASSWORT ").shows("Vaultwarden")
	p.hides("AdGuard Home")
	p.set("search", "xyz").shows("Keine App passt zu „xyz“.")
	b.answer("proxapps", step{"/api/apps": step{"apps": list{}, "errors": list{}}})
	p.set("search", "").shows("Der Katalog ist leer.")
}

func lxcOverview(history step) step {
	return step{"/api/deployments": step{"running": list{lxcDeployment(1, "removing", step{"step": "r_destroy"}), lxcDeployment(4, "queued", step{"step": "validate"})},
		"live": list{lxcDeployment(2, "success", nil)}, "history": history},
		"/api/steps": step{"deploy": list{step{"key": "validate", "label": "Prüfungen"}, step{"key": "verify", "label": "Funktionsprüfung"}},
			"remove": list{step{"key": "r_check", "label": "Prüfungen"}, step{"key": "r_stop", "label": "Container stoppen"}, step{"key": "r_destroy", "label": "Container löschen"}, step{"key": "r_cleanup", "label": "Aufräumen"}}}}
}

func TestProxAppsDeploymentsInThreeParts(t *testing.T) {
	b := lxcPages(t, lxcOverview(lxcPage(1, 1, 1, lxcDeployment(3, "removed", step{"ip": "", "net_mode": "dhcp"}))))
	b.linked(2, "dns.example.de", "active", 3, `[]`, "")
	p := b.page("proxapps", "deployments")
	p.shows("1 App läuft", "· 2 in Arbeit", "Läuft gerade", "dns1", "Wird entfernt", "Container löschen", "(Schritt 3 von 4)", "dns4", "Wartet auf den Start",
		"Aktive Apps (1)", "dns2", "dns.example.de", "192.0.2.2", "CT 100052", "pve1 · Homelab", "Verlauf (fehlgeschlagen, abgebrochen, entfernt)", "Entfernt", "dns3", "DHCP")
	p.has("wire:poll.5s", "width: 63%", "width: 4%", "/apps/proxapps/deployment?id=2", "pk-table__off")

	b.answer("proxapps", step{"/api/deployments": step{"running": list{}, "live": list{}, "history": lxcPage(1, 1, 1, lxcDeployment(3, "failed", nil))}})
	p.call("$refresh").shows("0 Apps laufen", "Gerade läuft keine ausgerollte App.", "Verlauf")
	p.lacks("wire:poll")
	b.answer("proxapps", step{"/api/deployments": step{"running": list{}, "live": list{}, "history": lxcPage(1, 1, 0)}})
	p.call("$refresh").shows("Noch nichts ausgerollt.", "Zum App-Katalog")
}

func TestProxAppsDeploymentsByStatus(t *testing.T) {
	b := lxcPages(t, lxcOverview(lxcPage(1, 3, 120, lxcDeployment(3, "failed", nil))))
	b.linked(3, "dns.example.de", "pending_dns", 3, `[]`, "Die Domain zeigt noch nicht hierher.")
	p := b.page("proxapps", "deployments")
	p.shows("dns.example.de", "Seite 1 von 3 · 120 Deployments")
	b.asked("proxapps")
	p.call("goToPage", 2)
	if got := b.asked("proxapps"); got[0] != "/api/deployments?page=2" {
		t.Errorf("gefragt: %v", got)
	}
	b.answer("proxapps", step{"/api/deployments": step{"list": lxcPage(1, 1, 1, lxcDeployment(3, "failed", nil)), "active": true}})
	p.set("status", "failed").shows("Status", "Fehler", "dns3")
	p.hides("Aktive Apps", "in Arbeit")
	p.has("wire:poll.5s")
	if got := b.asked("proxapps"); got[0] != "/api/deployments?page=1&status=failed" {
		t.Errorf("ein anderer Status beginnt nicht vorn: %v", got)
	}
	b.answer("proxapps", step{"/api/deployments": step{"list": lxcPage(1, 1, 0), "active": false}})
	p.set("status", "cancelled").shows("Keine Deployments mit diesem Status.")
	p.set("status", "erfunden").want("status", "")
}

func TestProxAppsDoesNotAnswer(t *testing.T) {
	b := lxcPages(t, step{"/api/settings": 500})
	for key, name := range map[string]string{"dashboard": "", "apps": "", "deployments": "", "updates": "", "connections": "", "settings": "", "deploy?app=x": "deploy", "deployment?id=6": "deployment",
		"connection-form?id=1": "connection-form", "profile-form?id=1": "profile-form"} {
		if name == "" {
			name = key
		}
		p := b.open("/apps/proxapps/"+key, "proxapps."+name)
		p.shows("Erneut versuchen", "Zur App")
		if key == "deployment?id=6" {
			p.shows("Nicht gefunden")
		}
	}
	b.answer("proxapps", step{"/api/apps": http.ErrServerClosed})
	p := b.page("proxapps", "apps")
	p.shows("PK95 ProxApps antwortet nicht")
	b.answer("proxapps", step{"/api/apps": step{"apps": list{lxcApp("a", "Alpha", nil)}, "errors": list{}}})
	p.call("$refresh").shows("Alpha")
}

// lxcDetail is everything about one deployment.
func lxcDetail(status string, more step) step {
	steps := func(state string, pairs ...string) list {
		var out list
		for _, p := range pairs {
			key, label, _ := strings.Cut(p, " ")
			out = append(out, step{"key": key, "label": label, "state": state})
		}
		return out
	}
	d := lxcDeployment(6, status, step{
		"spec": step{"net": step{"mode": "static", "prefix": 24, "bridge": "vmbr0", "vlan": 20, "gateway": "192.0.2.254", "firewall": true, "dns": "192.0.2.53", "searchdomain": "home.lan"},
			"cores": 2, "memory": 2048, "swap": 0, "disk": 8, "rootfs_storage": "local-zfs", "template": "", "unprivileged": true, "nesting": true, "onboot": false, "apt_upgrade": true, "destroy_on_failure": false,
			"tags": "pk95proxapps;dns", "params": step{"WEB_PORT": 3000, "ADMIN": "chef", "ALT": true}},
		"result":     step{"url": "http://192.0.2.6/", "user": "chef", "notes": "Erst anmelden,\ndann ändern.", "container_created": true},
		"secrets":    step{"root_password": true, "password": true},
		"can_manage": status == "success", "steps": steps("done", "validate Prüfungen", "verify Funktionsprüfung"),
		"remove_steps": steps("pending", "r_check Prüfungen", "r_stop Container stoppen", "r_destroy Container löschen", "r_cleanup Aufräumen"),
		"update_runs":  list{}, "update_active": false, "last_log_id": 7})
	maps.Copy(d, more)
	return d
}

func lxcLog(ids ...int) step {
	lines, last := list{}, 0
	for _, id := range ids {
		lines = append(lines, step{"id": id, "level": "info", "step": "validate", "message": fmt.Sprint("Zeile ", id, " <b>"), "at": noon.UnixMilli(), "update_run_id": nil})
		last = id
	}
	return step{"lines": lines, "last_id": last}
}

func lxcSingle(t *testing.T, status string, more step) (*browser, *screen) {
	b := lxcPages(t, step{"/api/deployments/6": lxcDetail(status, more), "/api/deployments/6/logs": lxcLog(5, 7), "/api/deployments/6/status": step{"status": nil},
		"/api/apps/adguard-home":        lxcApp("adguard-home", "AdGuard Home", step{"parameters": list{step{"key": "ADMIN", "label": "Administrator", "type": "text"}, step{"key": "WEB_PORT", "label": "Port", "type": "number"}}}),
		"/api/deployments/6/secrets":    step{"root_password": "wurzel-Geheim-77", "password": typedSecret},
		"POST /api/deployments/6/check": 202})
	return b, b.open("/apps/proxapps/deployment?id=6", "proxapps.deployment")
}

func TestProxAppsDeploymentShowsEverything(t *testing.T) {
	b, p := lxcSingle(t, "success", nil)
	p.shows("dns6", "Erfolgreich", "AdGuard Home · CT 100056 auf pve1 · Homelab · gestartet", "· beendet", "Erneut ausrollen", "Container entfernen", "Prüfungen", "Funktionsprüfung",
		"AdGuard Home ist bereit", "http://192.0.2.6/", "Adresse", "Benutzer", "chef", "Passwort", "•••", "Anzeigen", "Root-Passwort", "SSH", "ssh root@192.0.2.6", "Erst anmelden, dann ändern.", "Protokoll",
		"Updates", "App-Version", "0.107.1", "Debian-Pakete", "—", "Geprüft", "nie",
		"Container", "192.0.2.6 /24", "2 Kern(e) · 2048 MB RAM · 0 MB Swap · 8 GB", "local-zfs", "vmbr0 · VLAN 20 · GW 192.0.2.254 · Firewall", "DNS 192.0.2.53 · home.lan", "automatisch",
		"unprivilegiert · Nesting · apt upgrade", "pk95proxapps;dns", "App-Einstellungen", "Administrator", "chef", "Port", "3000", "ALT", "1")
	p.hides("Container stoppen", "Proxy & Monitore entfernen", "Ausrollen fehlgeschlagen")
	p.lacks("wire:poll", "wurzel-Geheim-77", typedSecret)
	p.has(`/apps/proxapps/deploy?app=adguard-home&from=6`, `"message":"Zeile 7 \u003cb\u003e"`)

	// the log is only sent once, then what is new
	p.call("$refresh").lacks("Zeile 7")
	b.answer("proxapps", step{"/api/deployments/6/logs": lxcLog(8)})
	b.asked("proxapps")
	p.call("refreshLive")
	if got := b.asked("proxapps"); got[0] != "/api/deployments/6/logs?after=7" {
		t.Errorf("gefragt: %v", got)
	}
	raw, _ := json.Marshal(p.effects["dispatches"])
	if want := `"lines":[{"id":8,"level":"info","message":"Zeile 8 \u003cb\u003e","time":"`; !strings.Contains(string(raw), want) {
		t.Errorf("neue Zeilen: %s", raw)
	}

	// the passwords are only on the page while they are shown, and never in its state
	p.call("toggleReveal").shows("Passwort", typedSecret, "Verbergen", "Root-Passwort", "wurzel-Geheim-77")
	if strings.Contains(p.snapshot, typedSecret) || strings.Contains(p.snapshot, "wurzel") {
		t.Error("ein Passwort steht im Zustand der Seite")
	}
	p.call("toggleReveal")
	b.forgets(typedSecret, p)
	b.forgets("wurzel-Geheim-77", p)
}

func TestProxAppsDeploymentActions(t *testing.T) {
	b, p := lxcSingle(t, "success", nil)
	b.answer("proxapps", step{"POST /api/deployments/6/action": 204, "POST /api/deployments/6/remove": 202, "DELETE /api/deployments/6": 204, "POST /api/deployments/6/update": step{"run_id": 4}})
	p.call("action", "shutdown").notice("success", "Container 100056 wird heruntergefahren.")
	same(t, b.apps.last("proxapps POST /api/deployments/6/action"), step{"action": "shutdown"})
	if raw, _ := json.Marshal(p.effects["dispatches"]); !strings.Contains(string(raw), `"ct-status-refresh"`) {
		t.Errorf("der Live-Status erfährt nichts: %s", raw)
	}
	b.answer("proxapps", step{"POST /api/deployments/6/action": refusal{202, step{"running": true}}, "/api/deployments/6": lxcDetail("success", step{"action_running": "shutdown"})})
	p.call("action", "shutdown").notice("success", "Container 100056 wird heruntergefahren …")
	p.has("wire:poll", "Container wird heruntergefahren …")
	p.lacks("$wire.action('stop')", "$wire.destroyContainer()")
	b.answer("proxapps", step{"/api/deployments/6": lxcDetail("success", nil)})
	p.call("refreshLive")
	if raw, _ := json.Marshal(p.effects["dispatches"]); !strings.Contains(string(raw), `"ct-status-refresh"`) {
		t.Errorf("nach dem Herunterfahren fragt niemand Proxmox: %s", raw)
	}
	p.lacks("wire:poll", "wird heruntergefahren")
	p.has("$wire.action('stop')")
	p.call("action", "format").notice("error", "Aktion nicht möglich.")
	b.answer("proxapps", step{"POST /api/deployments/6/action": refusal{502, step{"error": "Proxmox antwortet nicht."}}})
	p.call("action", "stop").notice("error", "Proxmox antwortet nicht.")
	p.call("checkUpdates").notice("success", "Prüfung gestartet – das Ergebnis erscheint gleich.")
	p.call("startUpdate").notice("success", "Update eingeplant.")
	p.call("destroyContainer").notice("success", "Container 100056 wird entfernt …")
	p.call("deleteEntry")
	if p.effects["redirect"] != "/apps/proxapps/deployments" {
		t.Errorf("nach dem Löschen: %v", p.effects)
	}
	if _, body := b.get("/apps/proxapps/deployments"); !strings.Contains(body, "Eintrag für dns6 gelöscht (der Container selbst bleibt unberührt).") {
		t.Error("die Meldung fehlt auf der nächsten Seite")
	}
}

func TestProxAppsDeploymentWhileItRuns(t *testing.T) {
	b, p := lxcSingle(t, "running", step{"steps": list{step{"key": "validate", "label": "Prüfungen", "state": "done"}, step{"key": "verify", "label": "Funktionsprüfung", "state": "active"}}, "finished_at": nil})
	p.has(`wire:poll.1500ms="refreshLive"`, `aria-current="step"`)
	p.shows("Wird ausgeführt", "Abbrechen")
	p.hides("ist bereit", "beendet", "Live-Status", "Erneut ausrollen")
	b.answer("proxapps", step{"POST /api/deployments/6/cancel": step{"cancelled": false}})
	p.call("cancel").notice("success", "Abbruch angefordert.")
	b.answer("proxapps", step{"POST /api/deployments/6/cancel": step{"cancelled": true}, "/api/deployments/6": lxcDetail("cancelled", step{"error": "Vom Benutzer abgebrochen", "result": step{"container_removed": true}})})
	p.call("cancel").notice("success", "Deployment abgebrochen.")
	p.shows("Ausrollen abgebrochen", "Vom Benutzer abgebrochen", "Container wurde automatisch entfernt.")
	b.answer("proxapps", step{"/api/deployments/6": lxcDetail("running", step{"cancel_requested": true})})
	p.call("$refresh").shows("Abbruch angefordert …")
}

func TestProxAppsDeploymentDomainAndRemoval(t *testing.T) {
	b, p := lxcSingle(t, "success", nil)
	b.linked(6, "dns.example.de", "active", 3, `["m1"]`, "")
	p.call("$refresh").shows("ist bereit", "https://dns.example.de/", "Domain", "Intern", "http://192.0.2.6/")
	p.hides("Container löschen")
	b.linked(6, "dns.example.de", "pending_dns", 3, `["m1"]`, "")
	p.call("$refresh").shows("http://192.0.2.6/", "Domain", "Wartet auf DNS")

	// the container is gone, Core still takes down host and monitors
	done := func(state ...string) list {
		var out list
		for i, label := range []string{"Prüfungen", "Container stoppen", "Container löschen", "Aufräumen"} {
			out = append(out, step{"key": fmt.Sprint("r", i), "label": label, "state": state[i%len(state)]})
		}
		return out
	}
	b.answer("proxapps", step{"/api/deployments/6": lxcDetail("removed", step{"result": step{"container_removed": true}, "remove_steps": done("done")})})
	p.call("$refresh").shows("Container entfernen", "Container löschen", "Proxy & Monitore entfernen", "Container wurde auf Proxmox entfernt.")
	p.has(`wire:key="columns"`, `wire:ignore wire:key="log"`) // else the sections above the log make the browser start it anew, without its lines
	if strings.Count(p.html, `aria-current="step"`) != 1 {
		t.Error("der Schritt von Core läuft nicht")
	}
	p.has("wire:poll")
	b.linked(6, "dns.example.de", "removed", nil, `[]`, "Ein Monitor war schon weg.")
	p.call("$refresh").shows("Ein Monitor war schon weg.")
	p.lacks(`aria-current="step"`, "wire:poll")

	// the removal stopped halfway
	b.linked(6, "dns.example.de", "active", 3, `["m1"]`, "")
	b.answer("proxapps", step{"/api/deployments/6": lxcDetail("success", step{"result": step{"removal_error": "Stoppen fehlgeschlagen: Zeitlimit", "removal_step": "r_stop"}, "remove_steps": done("done", "error", "pending", "pending")})})
	p.call("$refresh").shows("Entfernen fehlgeschlagen", "Stoppen fehlgeschlagen: Zeitlimit")
	p.has(`data-state="error"`)
}

func TestProxAppsUpdatesOfADeployment(t *testing.T) {
	run := step{"id": 9, "deployment_id": 6, "status": "success", "status_label": "Erfolgreich", "trigger": "schedule", "step": "", "step_label": "", "snapshot": "pk95-vorher", "snapshot_exists": true,
		"from_version": "0.107.0", "to_version": "0.107.1", "os_packages": 3, "error": "", "active": false, "created_at": agoMillis(time.Hour), "started_at": nil, "finished_at": agoMillis(50 * time.Minute)}
	failed := maps.Clone(run)
	maps.Copy(failed, step{"id": 8, "status": "failed", "status_label": "Fehlgeschlagen", "trigger": "manual", "error": "Dienst startet nicht", "snapshot_exists": false})
	b, p := lxcSingle(t, "success", step{"latest_version": "0.108.0", "app_update": true, "has_updates": true, "os_updates": 5, "updates_checked_at": noon.UnixMilli(), "update_check_error": "apt: Zeitlimit", "update_runs": list{run, failed}})
	p.shows("Neueste Version", "0.108.0", "Update", "5 ausstehend", "apt: Zeitlimit", "Verlauf", "Erfolgreich", "0.107.0 → 0.107.1", "3 Paket(e)", "· automatisch", "pk95-vorher", "Zurückrollen", "Fehlgeschlagen", "Dienst startet nicht")
	if n := strings.Count(p.html, "$wire.rollback("); n != 1 {
		t.Errorf("%d Wege zurück", n)
	}
	b.answer("proxapps", step{"POST /api/deployments/6/rollback": refusal{202, step{"run_id": 9}}})
	p.call("rollback", 9).notice("success", "Rollback auf pk95-vorher eingeplant.")
	same(t, b.apps.last("proxapps POST /api/deployments/6/rollback"), step{"run_id": 9})

	active := maps.Clone(run)
	maps.Copy(active, step{"status": "running", "status_label": "Läuft", "active": true, "step_label": "Pakete installieren"})
	b.answer("proxapps", step{"/api/deployments/6": lxcDetail("success", step{"update_active": true, "update_runs": list{active}})})
	p.call("$refresh").shows("Pakete installieren …")
	p.lacks("$wire.startUpdate()", "$wire.rollback(")
	p.has("wire:poll.1500ms")
	b.answer("proxapps", step{"/api/deployments/6": lxcDetail("success", step{"update_active": true, "rollback_active": true, "update_runs": list{run}})})
	p.call("$refresh").shows("wird zurückgerollt …")
	p.lacks("$wire.startUpdate()", "$wire.rollback(")
}

func TestProxAppsLiveStateOfAContainer(t *testing.T) {
	b, p := lxcSingle(t, "success", nil)
	var c *screen
	for _, m := range snapshots.FindAllStringSubmatch(p.html, -1) {
		if s := strings.ReplaceAll(strings.ReplaceAll(m[1], "&#34;", `"`), "&amp;", "&"); strings.Contains(s, `"proxapps.container-status"`) {
			c = &screen{b: b, token: p.token, snapshot: s}
		}
	}
	if c == nil {
		t.Fatal("der Live-Status fehlt")
	}
	b.answer("proxapps", step{"/api/deployments/6/status": step{"status": "running", "uptime": 93784, "cpu": 0.5, "cpus": 2, "mem": 1 << 30, "maxmem": 2 << 30}})
	c.call("__lazyLoad", "").shows("Live-Status", "läuft", "seit", "CPU", "50 %", "RAM", "50 %", "1,0 GB von 2,0 GB · 2 vCPU")
	b.answer("proxapps", step{"/api/deployments/6/status": step{"status": "stopped", "uptime": 0}})
	c.call("$refresh").shows("gestoppt")
	c.hides("CPU")
	b.answer("proxapps", step{"/api/deployments/6/status": step{"status": "unbekannt", "error": "Proxmox antwortet nicht."}})
	c.call("$refresh").shows("unbekannt", "Proxmox antwortet nicht.")
	b.answer("proxapps", step{"/api/deployments/6/status": step{"status": nil}})
	c.call("$refresh").shows("Live-Status", "—")
}

func TestProxAppsUpdates(t *testing.T) {
	settings := step{"vmid_min": 100, "auto_update_enabled": true, "auto_update_time": "04:30", "snapshot_before_update": true, "auto_rollback": false, "keep_snapshots": 3}
	last := step{"id": 9, "status": "success", "status_label": "Erfolgreich", "trigger": "schedule", "active": false, "created_at": agoMillis(time.Hour), "finished_at": agoMillis(time.Hour)}
	b := lxcPages(t, step{"/api/settings": settings, "/api/updates": step{"active": false, "pending": 1, "timezone": "Europe/Berlin", "deployments": list{
		lxcDeployment(1, "success", step{"latest_version": "0.108.0", "app_update": true, "has_updates": true, "os_updates": 4, "updates_checked_at": noon.UnixMilli(), "last_run": last}),
		lxcDeployment(2, "success", step{"os_updates": 0, "update_check_error": strings.Repeat("Fehler ", 20), "last_run": nil})}}})
	p := b.page("proxapps", "updates")
	p.shows("Updates", "Jetzt prüfen", "Alle aktualisieren (1)", "dns1", "Neu 0.108.0", "4 Paket(e)", "Erfolgreich", "· automatisch", "dns2", "aktuell", "aktuell", "nie", "...", "Automatische Updates", "Uhrzeit (Europe/Berlin)")
	p.want("form.auto_update_time", "04:30")
	p.want("form.keep_snapshots", "3")
	p.lacks("wire:poll")

	b.answer("proxapps", step{"POST /api/updates/check": 202, "POST /api/deployments/1/check": 202, "POST /api/deployments/1/update": step{"run_id": 1}, "POST /api/updates": step{"queued": 2}})
	p.call("checkAll").notice("success", "Prüfung gestartet – die Ergebnisse erscheinen gleich.")
	p.has("wire:poll.3s")
	b.now = b.now.Add(4 * time.Minute)
	p.call("$refresh").lacks("wire:poll")
	p.call("checkOne", 1).has("wire:poll.3s")
	p.call("update", 1).notice("success", "Update für dns1 eingeplant.")
	p.call("updateAll").notice("success", "2 Update(s) eingeplant.")
	b.answer("proxapps", step{"POST /api/updates": step{"queued": 0}})
	p.call("updateAll").notice("error", "Keine Container mit ausstehenden Updates gefunden – bitte zuerst prüfen.")

	b.answer("proxapps", step{"PUT /api/settings": settings})
	p.set("form.keep_snapshots", "5").call("saveSettings").notice("success", "Update-Einstellungen gespeichert.")
	same(t, b.apps.last("proxapps PUT /api/settings"), step{"auto_update_enabled": true, "auto_update_time": "04:30", "snapshot_before_update": true, "auto_rollback": false, "keep_snapshots": 5})
	b.answer("proxapps", step{"PUT /api/settings": invalid(step{"keep_snapshots": "1 bis 20."})})
	p.set("form.keep_snapshots", "viele").call("saveSettings").refuses("form.keep_snapshots")
	if got := b.apps.last("proxapps PUT /api/settings")["keep_snapshots"]; got != "viele" {
		t.Errorf("gesendet: %v", got)
	}
	p.set("form.keep_snapshots", "4").refuses()
}
