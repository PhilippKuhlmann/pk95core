package web

import (
	"bytes"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"

	"pk95core/internal/apps"
)

// blob is what a server joins the domain with: it carries the password of the new account.
const blob = "T0RKLVBST1ZJU0lPTi1zZW50aW5lbA=="

// files is PK95 File next to PK95 AD, as the pages see them.
type files struct {
	*browser
	setup, storage, defaults, settings, dashboard step
	share                                         step
}

func filesShare(name string, more step) step {
	s := step{"name": name, "description": "Rechnungen und Belege", "enabled": true, "hidden": strings.HasSuffix(name, "$"), "unc": `\\files.ad.example.com\` + name,
		"permissions": list{step{"sid": "S-1-5-21-1-1107", "name": `EXAMPLE\Buchhaltung`, "type": "group", "access": "change"},
			step{"sid": "S-1-5-21-1-1110", "name": `EXAMPLE\Geschäftsführung`, "type": "group", "access": "read"}},
		"fixed_permissions": list{step{"sid": "S-1-5-21-1-512", "name": `EXAMPLE\Domain Admins`, "access": "full"}, step{"sid": "S-1-5-18", "name": `NT AUTHORITY\SYSTEM`, "access": "full"}},
		"abe":               true, "recycle": step{"enabled": true, "keep_days": 30, "max_file_mb": 0, "exclude": list{"*.tmp", "~$*"}},
		"snapshots": step{"enabled": true, "schedule": step{"times": list{"07:00", "12:00"}, "weekdays": list{1, 2, 3, 4, 5}}, "keep": step{"recent": 12, "daily": 14, "weekly": 8},
			"estimate_bytes": 62914560000},
		"soft_quota": step{"size_bytes": 107374182400, "warn_percent": 90, "lock_when_exceeded": false}, "usage": step{"bytes": 99857989632, "files": 81234}, "status": "soft_quota_warning"}
	maps.Copy(s, more)
	return s
}

// filesPages installs PK95 File, in the domain or not, and PK95 AD.
func filesPages(t *testing.T, state string) *files {
	dc := step{"hostname": "dc1", "ip": "192.168.1.10"}
	me := step{"hostname": "files", "fqdn": "files.ad.example.com", "netbios_name": "FILES", "ip": "192.168.1.20", "realm": "ad.example.com", "workgroup": "EXAMPLE", "dc": dc}
	w := &files{
		defaults: step{"hostname": "files", "ip": "192.168.1.20", "ip_source": "probe", "interface": "eth0", "subnet": "192.168.1.0/24", "host_ips": list{"192.168.1.10"}},
		storage: step{"path": "/srv/files", "fs_type": "zfs", "total_bytes": 53687091200, "free_bytes": 50000000000, "on_system_disk": false, "xattr": true, "hardlinks": true,
			"problems": list{}, "warnings": list{}},
		settings: step{"scan_interval_minutes": 60, "disk_warn_percent": 20, "disk_critical_percent": 10, "snapshot_min_free_percent": 15, "smb_encryption": "if_required", "min_protocol": "SMB2_10"},
		dashboard: step{"shares": 1, "sessions": 1, "open_files": 2, "storage": step{"total_bytes": 53687091200, "free_bytes": 32212254720, "free_percent": 60, "share_bytes": 10737418240,
			"snapshot_bytes": 5368709120, "recycle_bytes": 1073741824, "scanned_at": noon.UnixMilli()},
			"snapshots": step{"last_run_at": noon.UnixMilli(), "last_ok": true, "next_run_at": noon.UnixMilli(), "count": 214},
			"warnings":  list{step{"level": "warning", "code": "soft_quota", "message": "Freigabe „Buchhaltung“: 93 % des Kontingents belegt."}}},
		share: filesShare("Buchhaltung", nil),
	}
	w.setup = step{"state": state, "error": "", "log": list{}, "defaults": w.defaults, "storage": w.storage, "server": nil}
	if state == "ready" {
		w.setup["server"] = me
	}
	joining := func(log ...any) refusal {
		w.setup["state"], w.setup["log"] = "joining", list(log)
		return refusal{202, step{"state": "joining"}}
	}
	w.browser = withPages(t, "file", "1.0.0", step{
		"/api/setup": w.setup, "POST /api/setup": func(map[string]any) any { return joining("preflight ok", "net offlinejoin requestodj") },
		"POST /api/join": func(map[string]any) any { return joining("rejoin") }, "/api/setup/ip-check": step{"ok": true, "message": ""},
		"/api/status": step{"smbd": step{"state": "running", "last_exit": ""}, "winbindd": step{"state": "running", "last_exit": ""}, "trust": step{"ok": true, "message": ""},
			"ip": step{"address": "192.168.1.20", "mode": "managed", "interface": "eth0", "present": true, "conflict": false}, "idmap": step{"warning": ""},
			"server": step{"hostname": "files", "fqdn": "files.ad.example.com", "realm": "ad.example.com", "workgroup": "EXAMPLE", "dc": "dc1.ad.example.com"}},
		"/api/dashboard": w.dashboard, "/api/settings": w.settings, "PUT /api/settings": func(body map[string]any) any {
			answer := maps.Clone(body)
			if before, known := w.settings["macos"]; known {
				answer["notice"] = map[bool]string{true: "Bereits verbundene Macs behalten das bisherige Verhalten.", false: ""}[body["macos"] != before]
			}
			maps.Copy(w.settings, body)
			return answer
		},
		"/api/shares": step{"items": list{w.share}}, "/api/shares/Buchhaltung": w.share, "PUT /api/shares/Buchhaltung": w.share, "PUT /api/shares/Buchhaltung/permissions": w.share,
		"DELETE /api/shares/Buchhaltung": nothing, "POST /api/shares": refusal{201, step{}},
		"/api/shares/Buchhaltung/snapshots": step{"backend": "rsync", "items": list{step{"id": "@GMT-2026.11.25-11.00.00", "created_at": 1795604400000, "manual": false, "files": 81201,
			"unique_bytes": 734003200, "kept_by": list{"recent", "daily"}}}},
		"POST /api/shares/Buchhaltung/snapshots": refusal{202, step{}}, "DELETE /api/shares/Buchhaltung/snapshots/@GMT-2026.11.25-11.00.00": refusal{202, step{}},
		"/api/sessions": step{"items": list{step{"id": "3121", "user": `EXAMPLE\max.muster`, "machine": "192.168.1.112", "hostname": "PC-01", "protocol": "SMB3_11", "encrypted": false, "signed": true,
			"connected_at": noon.UnixMilli(), "shares": list{"Buchhaltung"}, "open_files": 1}}}, "DELETE /api/sessions/3121": nothing,
		"/api/open-files": step{"items": list{step{"share": "Buchhaltung", "path": "2026/Rechnungen.xlsx", "user": `EXAMPLE\max.muster`, "mode": "write", "opened_at": noon.UnixMilli()},
			step{"share": "Projekte", "path": "Plan.docx", "user": `EXAMPLE\anna`, "mode": "read", "opened_at": noon.UnixMilli()}}},
	}, "server Dateiserver", "shares Freigaben", "sessions Sitzungen")
	w.install("ad", apps.Running, map[string]any{"version": "1.5.0"})
	w.answer("ad", step{"/api/setup": step{"state": "ready"}, "/api/domain": step{"realm": "ad.example.com", "netbios_domain": "EXAMPLE", "dc": step{"hostname": "dc1", "fqdn": "dc1.ad.example.com", "ip": "192.168.1.10"}},
		"POST /api/computers/odj": step{"created": true, "odj": blob}, "/api/dns/zones/ad.example.com/records": list{step{"name": "dc1.ad.example.com", "type": "A", "value": "192.168.1.10"}},
		"POST /api/dns/zones/ad.example.com/records": refusal{201, step{}},
		"/api/groups": step{"items": list{step{"id": "g-1", "name": "Buchhaltung", "ou_path": "Firma", "sid": "S-1-5-21-1-1107"}, step{"id": "g-2", "name": "Geschäftsführung", "ou_path": "Firma", "sid": "S-1-5-21-1-1110"},
			step{"id": "g-3", "name": "Vertrieb", "ou_path": "Firma", "sid": "S-1-5-21-1-1111"}}}})
	return w
}

// changes are the requests that changed something, and forgets them.
func (b *browser) changes() []string {
	b.apps.mu.Lock()
	defer b.apps.mu.Unlock()
	var out []string
	for _, s := range b.apps.sent {
		out = append(out, s.what)
	}
	b.apps.sent = nil
	return out
}

func (b *browser) untouched() {
	b.t.Helper()
	if c := b.changes(); len(c) > 0 {
		b.t.Errorf("trotzdem geändert: %v", c)
	}
}

func TestFileAssistantNeedsTheDomain(t *testing.T) {
	w := filesPages(t, "unconfigured")
	w.answer("ad", step{"/api/setup": step{"state": "unconfigured"}})
	p := w.page("file", "server")
	p.shows("Noch nicht eingerichtet", "Dateiserver einrichten", "PK95 AD ist noch nicht bereit", "Die Domäne in PK95 AD ist noch nicht eingerichtet.", "Domäne einrichten")
	p.has(`data-ad-required="unconfigured"`, `href="/apps/ad/domain"`)
	if strings.Contains(p.html, "data-start-setup") {
		t.Error("ohne Domäne lässt sich schon einrichten")
	}
	w.answer("ad", step{"/api/setup": refusal{500, nil}})
	w.page("file", "server").shows("PK95 AD antwortet nicht: PK95 AD antwortet mit HTTP 500.")
	w.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'ad'`)
	w.page("file", "server").shows("PK95 AD läuft gerade nicht.", "Zu PK95 AD")
	w.exec(`DELETE FROM installed_apps WHERE app_id = 'ad'`)
	p = w.page("file", "server")
	p.shows("PK95 AD ist nicht installiert", "Zu den Apps")
	p.has(`data-ad-required="missing"`, `href="/apps"`)
	p.call("startSetup").want("joinError", "PK95 AD läuft nicht. Der Dateiserver tritt der Domäne über PK95 AD bei.")
}

func TestFileAssistantChecksTheAddress(t *testing.T) {
	w := filesPages(t, "unconfigured")
	w.storage["warnings"] = list{"Weniger als 20 % frei."}
	p := w.page("file", "server")
	p.shows("Dateisystem zfs", "46,6 GB frei von 50,0 GB", "Attribute (ACLs) ja", "Hardlinks ja", "Weniger als 20 % frei.", `Die Freigaben heißen dann \\files.ad.example.com\…`,
		"Vorschlag: die erste freie Adresse nach der des LXC", "Netz 192.168.1.0/24 auf eth0.")
	p.hides("Mit Admin-Kennwort beitreten")
	p.want("setupForm.hostname", "files")
	p.want("setupForm.ip", "192.168.1.20")

	w.defaults["ip_source"] = "env"
	p.call("checkIp").shows("Die Adresse 192.168.1.20 ist frei.", "Vorschlag aus der Einstellung PK95FILE_DEFAULT_IP")
	p.set("setupForm.ip", " 192.168.1.30 ").want("ipCheck", nil)
	w.answer("file", step{"/api/setup/ip-check": step{"ok": false, "message": "Die Adresse 192.168.1.30 ist im Netz bereits vergeben."}})
	w.asked("file")
	p.call("checkIp").shows("ist im Netz bereits vergeben.")
	p.has(`data-ip-result="taken"`)
	if asked := w.asked("file"); !slices.Contains(asked, "/api/setup/ip-check?ip=192.168.1.30") {
		t.Errorf("gefragt: %v", asked)
	}
	// an address that is taken stops before PK95 AD is touched
	p.call("startSetup").refuses("setupForm.ip")
	p.set("setupForm.ip", "").call("checkIp").refuses("setupForm.ip")

	// an address the LXC has already, but not the one of PK95 AD
	w.defaults["host_ips"] = list{"192.168.1.10", "192.168.1.25"}
	p.set("setupForm.ip_mode", "existing").want("setupForm.ip", "192.168.1.25")
	p.shows("Eine Adresse, die in Proxmox schon am LXC eingerichtet ist (etwa auf net1).")
	p.has(`<option value="192.168.1.25">`)
	w.asked("file")
	p.call("checkIp")
	if asked := w.asked("file"); !slices.Contains(asked, "/api/setup/ip-check?ip=192.168.1.25&mode=existing") {
		t.Errorf("gefragt: %v", asked)
	}
	p.set("setupForm.ip_mode", "unfug").want("setupForm.ip_mode", "managed")
	p.want("setupForm.ip", "192.168.1.20")

	w.storage["on_system_disk"] = true
	p.set("setupForm.hostname", "1234").call("startSetup").refuses("setupForm.hostname", "setupForm.allow_system_disk")
	p.shows("auf der Systemplatte des LXC", "Trotzdem auf der Systemplatte des LXC ablegen")
	w.storage["problems"] = list{"Das Dateisystem unterstützt keine user.*-Attribute."}
	p.set("setupForm.allow_system_disk", true).call("startSetup").want("joinError", "Der Datenordner ist nicht bereit (siehe oben).")
	p.shows("Das Dateisystem unterstützt keine user.*-Attribute.")
	p.has("data-start-setup disabled")
	w.untouched()
}

func TestFileJoinKeepsNoBlob(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(before)

	w := filesPages(t, "unconfigured")
	p := w.page("file", "server").set("setupForm.hostname", " Files ")
	p.want("setupForm.hostname", "files")
	p.call("startSetup").refuses()
	p.notice("success", "Der Dateiserver tritt der Domäne bei. Das dauert etwa eine halbe Minute.")
	p.shows("Tritt der Domäne bei …", "Der Dateiserver tritt der Domäne bei (etwa 10 bis 30 Sekunden) …", "net offlinejoin requestodj")
	p.has("wire:poll.2s")
	p.want("watching", true)
	same(t, w.apps.last("ad POST /api/computers/odj"), step{"name": "files", "dns_hostname": "files.ad.example.com", "description": "PK95 File", "reset": false})
	same(t, w.apps.last("ad POST /api/dns/zones/ad.example.com/records"), step{"name": "files.ad.example.com", "type": "A", "value": "192.168.1.20", "ttl": 900})
	same(t, w.apps.last("file POST /api/setup"), step{"hostname": "files", "ip": "192.168.1.20", "ip_mode": "managed", "realm": "ad.example.com", "workgroup": "EXAMPLE",
		"dc": step{"hostname": "dc1", "ip": "192.168.1.10"}, "odj": blob, "allow_system_disk": false})
	// DNS first: a second try finds the record instead of half an account
	if c := w.changes(); !slices.Equal(c, []string{"ad POST /api/dns/zones/ad.example.com/records", "ad POST /api/computers/odj", "file POST /api/setup"}) {
		t.Errorf("Reihenfolge: %v", c)
	}
	// a second click while it joins asks for nothing
	p.call("startSetup")
	w.untouched()
	w.forgets(blob, p)

	w.setup["state"], w.setup["server"] = "ready", step{"fqdn": "files.ad.example.com", "ip": "192.168.1.20", "dc": step{"hostname": "dc1"}}
	p.call("$refresh").want("watching", false)
	p.notice("success", "Der Dateiserver ist in der Domäne.")
	p.shows("files.ad.example.com · 192.168.1.20", "Speicherplatz")
	p.has("wire:poll.30s")

	// nor when PK95 File refuses it
	w.setup["state"] = "unconfigured"
	w.answer("file", step{"POST /api/setup": invalid(step{"odj": "Die Beitrittsdaten gehören zu einem anderen Computer."})})
	r := w.page("file", "server").call("startSetup")
	r.refuses("setupForm.odj")
	r.want("odjFailed", true)
	r.shows("Die Beitrittsdaten gehören zu einem anderen Computer.", "Mit Admin-Kennwort beitreten")
	w.forgets(blob, p, r, w.page("file", "server"))
	if strings.Contains(log.String(), blob) {
		t.Error("die Beitrittsdaten stehen im Protokoll")
	}
}

func TestFileJoinResetsAnAccountOnRequest(t *testing.T) {
	w := filesPages(t, "unconfigured")
	w.answer("ad", step{"POST /api/computers/odj": func(body map[string]any) any {
		if body["reset"] != true {
			return refusal{409, step{"error": "Das Computerkonto FILES gibt es bereits."}}
		}
		return step{"odj": blob}
	}})
	p := w.page("file", "server").call("startSetup")
	p.shows("Der Beitritt ist nicht gestartet", "Das Computerkonto FILES gibt es bereits.", "Neu verbinden")
	p.hides("Mit Admin-Kennwort beitreten")
	p.has("$wire.startSetup(true)")
	if w.apps.last("file POST /api/setup") != nil {
		t.Error("der Dateiserver wurde trotzdem gefragt")
	}
	// the record of the first try is there by now
	w.answer("ad", step{"/api/dns/zones/ad.example.com/records": list{step{"name": "FILES.ad.example.com.", "type": "A", "value": "192.168.1.20"}}})
	w.changes()
	p.call("startSetup", true).want("offerReset", false)
	p.want("watching", true)
	if w.apps.last("file POST /api/setup")["odj"] != blob || w.apps.last("ad POST /api/dns/zones/ad.example.com/records") != nil {
		t.Errorf("gesendet: %v", w.apps.sent)
	}
}

func TestFileRejoin(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "server")
	p.shows("Neu beitreten")
	p.call("rejoin").notice("success", "Der Dateiserver tritt der Domäne neu bei.")
	same(t, w.apps.last("ad POST /api/computers/odj"), step{"name": "files", "dns_hostname": "files.ad.example.com", "description": "PK95 File", "reset": true})
	same(t, w.apps.last("file POST /api/join"), step{"odj": blob})
	if c := w.changes(); len(c) != 2 {
		t.Errorf("gesendet: %v", c)
	}
	// the join failed: the password is the other way
	w.setup["state"], w.setup["error"], w.setup["log"] = "failed", "wbinfo -t ist fehlgeschlagen.", list{"ERROR: trust"}
	p.call("$refresh").notice("error", "Der Beitritt ist fehlgeschlagen.")
	p.shows("Der Beitritt ist fehlgeschlagen", "wbinfo -t ist fehlgeschlagen.", "Erneut einrichten", "ERROR: trust", "Mit Admin-Kennwort beitreten")
	w.page("file", "server").shows("Mit Admin-Kennwort beitreten") // on the next visit as well
}

func TestFileJoinWithAPasswordThatIsNotKept(t *testing.T) {
	w := filesPages(t, "unconfigured")
	w.answer("ad", step{"POST /api/computers/odj": refusal{500, step{"error": "net offlinejoin composeodj ist fehlgeschlagen."}}})
	p := w.page("file", "server").call("startSetup")
	p.want("joinError", "PK95 AD hat das Computerkonto FILES nicht angelegt: net offlinejoin composeodj ist fehlgeschlagen.")
	p.shows("Mit Admin-Kennwort beitreten")
	p.has(`data-secret="join_password"`, `wire:key="password-0"`)
	w.changes()

	p.call("joinWithPassword", step{"join_password": ""}).refuses("joinPassword")
	p.has(`wire:key="password-1"`) // an empty field again
	w.untouched()
	p.call("joinWithPassword", step{"join_password": typedSecret}).want("watching", true)
	sent := w.apps.last("file POST /api/setup")
	if sent["join_user"] != "Administrator" || sent["join_password"] != typedSecret || sent["odj"] != nil {
		t.Errorf("gesendet: %v", sent)
	}
	w.forgets(typedSecret, p, w.page("file", "server"))
}

func TestFileJoinLeavesOtherRecordsAlone(t *testing.T) {
	w := filesPages(t, "unconfigured")
	w.answer("ad", step{"/api/dns/zones/ad.example.com/records": list{step{"name": "files.ad.example.com", "type": "A", "value": "192.168.1.99"}}})
	w.asked("ad")
	p := w.page("file", "server").call("startSetup")
	p.want("joinError", "Der DNS-Name files.ad.example.com zeigt schon auf 192.168.1.99 (A). Wähle einen anderen Servernamen oder ändere den Eintrag in PK95 AD unter DNS.")
	p.want("odjFailed", false)
	if asked := w.asked("ad"); !slices.Contains(asked, "/api/dns/zones/ad.example.com/records?q=files.ad.example.com") {
		t.Errorf("gefragt: %v", asked)
	}
	w.untouched()
}

func TestFileServerShowsItsState(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "server")
	p.shows("files.ad.example.com · 192.168.1.20", "Speicherplatz", "30,0 GB frei von 50,0 GB (60 %)", "Freigaben 10,0 GB", "Vorgängerversionen 5,0 GB", "Papierkorb 1,0 GB", "Sonstiges 4,0 GB", "Frei 30,0 GB",
		"Sitzungen 1", "214", "Warnungen", "Freigabe „Buchhaltung“: 93 % des Kontingents belegt.", "Samba (smbd): läuft", "Vertrauensstellung in Ordnung", "von PK95 File auf eth0",
		"ad.example.com · EXAMPLE", "Domänencontroller dc1", "Einstellungen", "SMB-Verschlüsselung")
	p.has(`data-tone="ok"`, "width: 20.00%")
	p.hides("macOS-Unterstützung")

	disk := step{"level": "warning", "code": "disk", "message": "Nur noch 15 % frei."}
	w.dashboard["warnings"] = list{disk}
	p.call("$refresh").has(`data-tone="warn"`)
	disk["level"] = "critical"
	p.call("$refresh").has(`data-tone="bad"`)
	w.dashboard["warnings"] = list{} // without a warning the free space decides
	w.dashboard["storage"].(step)["free_percent"] = 9
	p.call("$refresh").has(`data-tone="bad"`)

	w.answer("file", step{"PUT /api/settings": invalid(step{"disk_critical_percent": "Muss kleiner als die Warnschwelle sein."})})
	p.set("settings.disk_critical_percent", "25").call("saveSettings").refuses("settings.disk_critical_percent")
	w.answer("file", step{"PUT /api/settings": w.settings})
	p.send(step{"settings.disk_critical_percent": "8", "settings.smb_encryption": "desired"}, call("saveSettings")).notice("success", "Einstellungen gespeichert. Samba lädt sie neu, die Sitzungen bleiben.")
	same(t, w.apps.last("file PUT /api/settings"), step{"scan_interval_minutes": 60, "disk_warn_percent": 20, "disk_critical_percent": 8, "snapshot_min_free_percent": 15,
		"smb_encryption": "desired", "min_protocol": "SMB2_10"})

	w.answer("file", step{"/api/dashboard": 500})
	w.page("file", "server").shows("Übersicht nicht verfügbar", "Dienste")
}

func TestFileMacSwitchFromVersion11(t *testing.T) {
	w := filesPages(t, "ready")
	w.settings["macos"] = false
	p := w.page("file", "server")
	p.shows("macOS-Unterstützung", "Gilt für alle Freigaben.")
	p.set("settings.macos", true).call("saveSettings").shows("Hinweis", "Bereits verbundene Macs behalten das bisherige Verhalten.")
	p.want("settings.macos", true)
	// the notice does not go back, and is gone once nothing changed
	p.call("saveSettings").hides("Bereits verbundene Macs")
	if sent := w.apps.last("file PUT /api/settings"); sent["macos"] != true || sent["notice"] != nil {
		t.Errorf("gesendet: %v", sent)
	}
}

func TestFilePagesPointToTheAssistant(t *testing.T) {
	w := filesPages(t, "unconfigured")
	closed := refusal{409, step{"error": "Der Dateiserver ist noch nicht eingerichtet."}}
	w.answer("file", step{"/api/shares": closed, "/api/sessions": closed})
	for _, key := range []string{"shares", "sessions"} {
		p := w.page("file", key)
		p.shows("Der Dateiserver ist noch nicht eingerichtet", "Zum Einrichtungsassistenten")
		p.has(`href="/apps/file/server"`)
		p.hides("PK95 File antwortet nicht", "Freigabe anlegen")
	}
}

func TestFileShares(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "shares")
	p.shows("Freigabe anlegen", "Buchhaltung", "Buchhaltung: Ändern, Geschäftsführung: Lesen", "93,0 GB von 100,0 GB", "Buchhaltung", "Kontingent fast voll")
	p.has(`data-share-card="Buchhaltung"`, `data-share="Buchhaltung"`, `aria-label="93 % des Kontingents"`, `"/apps/ad/gpo?laufwerk=%5C%5Cfiles.ad.example.com%5CBuchhaltung"`)
	if n := strings.Count(p.html, "confirmDelete("); n != 2 {
		t.Errorf("%d Knöpfe zum Löschen statt 2", n)
	}
	w.share["name"], w.share["permissions"], w.share["status"], w.share["hidden"] = "Admin$", list{}, "locked", true
	w.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'ad'`)
	p.call("$refresh").shows("versteckt", "Nur Administratoren", "Schreibgeschützt")
	p.hides("Als Netzlaufwerk verteilen")
	w.share["permissions"] = list{step{"sid": "S-1-5-21-1-1111", "access": "full", "unresolved": true}}
	p.call("$refresh").shows("Ein Recht gehört zu einer gelöschten Gruppe.", "S-1-5-21-1-1111: Vollzugriff")
}

func TestFileShareCreated(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "shares").call("create")
	p.shows("Freigabe anlegen", "Vorgängerversionen brauchen etwa das Doppelte an Platz.", "Anlegen")
	w.asked("ad")
	p.send(step{"form.name": " Projekte ", "form.description": "Laufende Projekte"}, call("addPermission"), call("save")).refuses("form.permissions.0.sid")
	p.has("S-1-5-21-1-1111", "Vertrieb", `data-options=`, `"search":true`)
	if asked := w.asked("ad"); !slices.Contains(asked, "/api/groups?type=security") {
		t.Errorf("gefragt: %v", asked)
	}
	w.untouched()

	// messages for single times or bytes stand at the field of the form
	w.answer("file", step{"POST /api/shares": invalid(step{"snapshots.keep.daily": "0 bis 365.", "snapshots.schedule.times.1": "Bitte HH:MM.", "soft_quota.size_bytes": "0 oder mindestens 1 GB.",
		"recycle.exclude.0": "Kein Muster."})})
	p.send(step{"form.permissions.0.sid": "S-1-5-21-1-1111", "form.permissions.0.access": "read", "form.snapshots.keep.daily": "400", "form.snapshots.times": "07:00, 7 Uhr", "form.soft_quota.size_gb": "0,5"}, call("save"))
	p.refuses("form.snapshots.keep.daily", "form.snapshots.times", "form.soft_quota.size_gb", "form.recycle.exclude")
	if q := w.apps.last("file POST /api/shares")["soft_quota"].(step); q["size_bytes"] != float64(1<<29) {
		t.Errorf("0,5 GB wurde zu %v", q["size_bytes"])
	}

	w.answer("file", step{"POST /api/shares": refusal{201, step{}}})
	p.send(step{"form.snapshots.keep.daily": "14", "form.snapshots.times": "07:00, 12:00", "form.soft_quota.size_gb": "50", "form.snapshots.weekdays": list{"5", "1", "3"}}, call("save")).refuses()
	p.notice("success", "Freigabe Projekte angelegt.")
	p.want("editing", "")
	same(t, w.apps.last("file POST /api/shares"), step{"name": "Projekte", "description": "Laufende Projekte", "enabled": true, "abe": true,
		"recycle":     step{"enabled": true, "keep_days": 30, "max_file_mb": 0, "exclude": list{"*.tmp", "~$*", "*.~*"}},
		"snapshots":   step{"enabled": true, "schedule": step{"times": list{"07:00", "12:00"}, "weekdays": list{1, 3, 5}}, "keep": step{"recent": 12, "daily": 14, "weekly": 8}},
		"soft_quota":  step{"size_bytes": 53687091200, "warn_percent": 90, "lock_when_exceeded": false},
		"permissions": list{step{"sid": "S-1-5-21-1-1111", "access": "read"}}})

	// groups that cannot be chosen say why
	w.answer("ad", step{"/api/groups": step{"items": list{step{"name": "Alt"}}}})
	p.call("create").shows("Die Gruppenauswahl braucht PK95 AD 1.5.0 oder neuer.")
	w.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'ad'`)
	p.call("$refresh").shows("PK95 AD läuft nicht: Gruppen lassen sich gerade nicht auswählen.")
}

func TestFileShareTakesOverAFolder(t *testing.T) {
	w := filesPages(t, "ready")
	w.answer("file", step{"POST /api/shares": func(body map[string]any) any {
		if body["adopt"] == nil {
			return invalid(step{"name": "Der Ordner existiert bereits. Übernehmen?"})
		}
		return refusal{201, step{}}
	}})
	p := w.page("file", "shares").call("create").set("form.name", "Alt").call("save")
	p.refuses("form.name")
	p.shows("Der Ordner existiert bereits", "Übernehmen")
	p.call("adopt").want("editing", "")
	if w.apps.last("file POST /api/shares")["adopt"] != true {
		t.Error("nicht übernommen")
	}
}

func TestFileShareEdited(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "shares").call("edit", "Buchhaltung")
	p.shows("Freigabe Buchhaltung", `EXAMPLE\Domain Admins: Vollzugriff`, "(immer)", "Auch auf alle Unterordner übertragen", "mit etwa 58,6 GB zusätzlich")
	p.want("form.soft_quota.size_gb", "100")
	p.want("form.recycle.exclude", "*.tmp, ~$*")
	p.want("form.snapshots.weekdays", []string{"1", "2", "3", "4", "5"})
	p.set("form.description", "Belege").call("save").notice("success", "Freigabe Buchhaltung gespeichert.")
	if put := w.apps.last("file PUT /api/shares/Buchhaltung"); put["description"] != "Belege" || put["name"] != nil || put["permissions"] != nil {
		t.Errorf("gesendet: %v", put)
	}
	if c := w.changes(); len(c) != 1 {
		t.Errorf("unveränderte Rechte wurden gesendet: %v", c)
	}

	w.answer("file", step{"PUT /api/shares/Buchhaltung/permissions": refusal{202, step{}}})
	p.call("edit", "Buchhaltung").call("removePermission", 1).call("removePermission", 7)
	p.send(step{"form.permissions.0.access": "full", "form.propagate": true}, call("save")).notice("success", "Freigabe Buchhaltung gespeichert. Die Rechte werden im Hintergrund auf alle Unterordner übertragen.")
	same(t, w.apps.last("file PUT /api/shares/Buchhaltung/permissions"), step{"permissions": list{step{"sid": "S-1-5-21-1-1107", "access": "full"}}, "propagate": true})

	// a group PK95 AD does not know stays in the list; its message stands at its row
	w.share["permissions"] = list{step{"sid": "S-1-5-21-1-1107", "access": "change"}, step{"sid": "S-1-5-21-1-4040", "name": "", "access": "read", "unresolved": true}}
	w.answer("file", step{"PUT /api/shares/Buchhaltung/permissions": invalid(step{"permissions.1.sid": "Unbekannte Gruppe oder unbekannter Benutzer."})})
	p.call("edit", "Buchhaltung").has("Unbekannt (S-1-5-21-1-4040)")
	p.set("form.permissions.0.access", "read").call("save").refuses("form.permissions.1.sid")
	p.want("editing", "edit")

	// names are escaped in the path
	w.answer("file", step{"/api/shares/Admin$": filesShare("Admin$", nil), "PUT /api/shares/Admin$": step{}})
	w.asked("file")
	p.call("edit", "Admin$").call("save").want("editing", "")
	if asked := w.asked("file"); !slices.Contains(asked, "/api/shares/"+url.PathEscape("Admin$")) {
		t.Errorf("gefragt: %v", asked)
	}
}

func TestFileShareDeleted(t *testing.T) {
	w := filesPages(t, "ready")
	w.answer("file", step{"DELETE /api/shares/Projekte": refusal{202, step{}}})
	w.asked("file")
	p := w.page("file", "shares").call("confirmDelete", "Buchhaltung")
	p.shows("Freigabe Buchhaltung löschen", "Freigabe entfernen")
	p.call("deleteShare").notice("success", "Freigabe Buchhaltung entfernt. Der Ordner, der Papierkorb und die Vorgängerversionen bleiben erhalten.")
	p.call("confirmDelete", "Projekte").set("deleteData", true).shows("Mit allen Daten löschen")
	p.set("deleteConfirm", "projekte").call("deleteShare").refuses("deleteConfirm")
	p.want("deleting", "Projekte")
	p.set("deleteConfirm", "Projekte").call("deleteShare").notice("success", "Freigabe Projekte wird mit allen Daten gelöscht.")
	asked := slices.DeleteFunc(w.asked("file"), func(a string) bool { return !strings.Contains(a, "delete_data") })
	if !slices.Equal(asked, []string{"/api/shares/Buchhaltung?delete_data=0", "/api/shares/Projekte?delete_data=1"}) {
		t.Errorf("gefragt: %v", asked)
	}
	w.changes()
	p.call("deleteShare") // nothing is in question
	w.untouched()
}

func TestFileSnapshots(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "shares").call("openSnapshots", "Buchhaltung")
	p.shows("Vorgängerversionen von Buchhaltung", "Wiederherstellen über Windows-Explorer → Vorgängerversionen", "Jetzt sichern", "25.11.2026, 12:00", "81.201", "700,0 MB", "letzte, täglich")
	p.call("snapshotNow").notice("success", "Die Sicherung von Buchhaltung läuft. Sie erscheint hier, sobald sie fertig ist.")
	p.call("deleteSnapshot", "@GMT-2026.11.25-11.00.00").notice("success", "Die Vorgängerversion wird gelöscht.")
	w.answer("file", step{"/api/shares/Buchhaltung/snapshots": step{"backend": "zfs-host", "items": list{}}})
	p.call("$refresh").shows("Die Snapshots verwaltet der Proxmox-Host.", "Noch keine Vorgängerversionen.")
	p.hides("Jetzt sichern")
	p.call("cancel").want("snapshotsFor", "")
	w.changes()
	p.send(step{}, call("snapshotNow"), call("deleteSnapshot", "x"))
	w.untouched()
}

func TestFileSessions(t *testing.T) {
	w := filesPages(t, "ready")
	p := w.page("file", "sessions")
	p.shows("Sitzungen", `EXAMPLE\max.muster`, "PC-01", "192.168.1.112 · SMB3.11 · signiert", "Sitzung trennen", "Offene Dateien", "2026/Rechnungen.xlsx", "Schreiben", "Plan.docx", "Lesen")
	p.has("wire:poll.15s")
	w.asked("file")
	p.set("share", "Buchhaltung")
	if asked := w.asked("file"); !slices.Contains(asked, "/api/open-files?share=Buchhaltung") {
		t.Errorf("gefragt: %v", asked)
	}
	w.answer("file", step{"/api/sessions": step{"items": list{}}, "/api/open-files": step{"items": list{}}})
	p.call("disconnect", "3121").notice("success", "Sitzung getrennt. Windows verbindet beim nächsten Zugriff neu.")
	p.shows("Gerade ist niemand verbunden.", "Keine offenen Dateien.")
	if c := fmt.Sprint(w.changes()); c != "[file DELETE /api/sessions/3121]" {
		t.Error(c)
	}
	w.open("/apps/file/sessions?freigabe=Projekte", "file.sessions").want("share", "Projekte")
}
