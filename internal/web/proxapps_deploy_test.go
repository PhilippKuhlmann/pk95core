package web

import (
	"fmt"
	"maps"
	"strings"
	"testing"
)

const pin = "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99"

func TestProxAppsConnections(t *testing.T) {
	first := step{"id": 1, "name": "Homelab", "url": "https://pve.example.com:8006", "token_id": "pk95proxapps@pve!deploy", "has_secret": true, "tls_mode": "pin", "fingerprint": pin, "pool": "", "deployments": 3, "active_deployments": 1}
	second := maps.Clone(first)
	maps.Copy(second, step{"id": 2, "name": "Büro", "tls_mode": "verify", "fingerprint": "", "deployments": 0, "active_deployments": 0})
	b := lxcPages(t, step{"/api/connections": step{"connections": list{first, second}}, "/api/connections/1": first, "DELETE /api/connections/1": 204,
		"/api/connections/1/status": step{"ok": true, "version": "9.0.3", "nodes": list{step{"node": "pve1"}}, "guests": 12}, "/api/connections/2/status": step{"ok": false, "error": "Zeitlimit"}})
	p := b.page("proxapps", "connections")
	p.shows("Proxmox-Verbindungen", "Homelab", "https://pve.example.com:8006", "pk95proxapps@pve!deploy", "Fingerabdruck", "AA:BB:CC:DD…", "3", "1 laufend", "Büro", "CA-geprüft")
	p.has("/apps/proxapps/connection-form?id=1")
	p.call("test", 1).notice("success", "Verbindung OK – Proxmox VE 9.0.3, 1 Node(s), 12 Gäste.")
	p.call("test", 2).notice("error", "Zeitlimit")
	p.call("delete", 1).notice("success", "Verbindung „Homelab“ gelöscht.")
	b.answer("proxapps", step{"DELETE /api/connections/1": refusal{409, step{"error": "Es läuft noch ein Deployment über diese Verbindung."}}})
	p.call("delete", 1).notice("error", "Es läuft noch ein Deployment über diese Verbindung.")
	b.answer("proxapps", step{"/api/connections": step{"connections": list{}}})
	p.call("$refresh").shows("Noch keine Verbindung angelegt.")
}

func TestProxAppsConnectionCreated(t *testing.T) {
	b := lxcPages(t, step{"POST /api/connections/fingerprint": step{"url": "https://pve.example.com:8006", "fingerprint": pin}})
	p := b.page("proxapps", "connection-form")
	p.shows("Neue Proxmox-Verbindung", "Token-Secret", "Fingerabdruck festpinnen", "Noch kein Fingerabdruck bestätigt.", "Wie lege ich das API-Token an?", "Prüfen & anlegen")
	p.want("form.tls_mode", "pin")

	// the certificate is only trusted after a look at it
	p.set("form.url", "pve.example.com").call("fetchFingerprint").shows("Der Server zeigt dieses Zertifikat:", pin)
	p.want("form.url", "https://pve.example.com:8006")
	p.want("fingerprint", "")
	p.call("discard").hides("Der Server zeigt")
	p.call("fetchFingerprint").call("accept").want("fingerprint", pin)
	p.hides("Der Server zeigt")
	p.call("fetchFingerprint").set("form.url", "https://other.example.com:8006").hides("Der Server zeigt")
	b.answer("proxapps", step{"POST /api/connections/fingerprint": refusal{502, step{"error": "Keine Verbindung zu other.example.com."}}})
	p.call("fetchFingerprint").shows("Keine Verbindung zu other.example.com.")

	p.send(step{"form.name": "Homelab", "form.token_id": "pk95proxapps@pve!deploy", "form.pool": "lab"})
	b.answer("proxapps", step{"POST /api/connections": invalid(step{"token_secret": "Bitte das Secret eingeben.", "fingerprint": "Bitte den Fingerabdruck bestätigen."})})
	p.call("save", step{}).refuses("form.token_secret", "fingerprint")
	b.answer("proxapps", step{"POST /api/connections": refusal{502, step{"error": "Proxmox lehnt das Token ab."}}})
	p.call("save", step{"token_secret": typedSecret}).refuses("_form")
	p.shows("Proxmox lehnt das Token ab.")

	b.answer("proxapps", step{"POST /api/connections": step{"id": 4, "version": "9.0.3", "nodes": list{"pve1", "pve2"}}})
	p.call("save", step{"token_secret": typedSecret})
	same(t, b.apps.last("proxapps POST /api/connections"), step{"name": "Homelab", "url": "https://other.example.com:8006", "token_id": "pk95proxapps@pve!deploy", "token_secret": typedSecret, "tls_mode": "pin", "fingerprint": pin, "pool": "lab"})
	if p.effects["redirect"] != "/apps/proxapps/connections" {
		t.Errorf("nach dem Speichern: %v", p.effects)
	}
	if _, body := b.get("/apps/proxapps/connections"); !strings.Contains(body, "Verbindung gespeichert – Proxmox VE 9.0.3, Nodes: pve1, pve2.") {
		t.Error("die Meldung fehlt auf der nächsten Seite")
	}
	b.forgets(typedSecret, p)
}

func TestProxAppsConnectionWithANewCertificate(t *testing.T) {
	b := lxcPages(t, step{"/api/connections/1": step{"id": 1, "name": "Homelab", "url": "https://pve.example.com:8006", "token_id": "t", "has_secret": true, "tls_mode": "pin", "fingerprint": pin, "pool": ""}})
	p := b.open("/apps/proxapps/connection-form?id=1", "proxapps.connection-form")
	p.shows("Verbindung bearbeiten", "Gespeichert. Nur ausfüllen, um es zu ersetzen.", pin, "Prüfen & speichern")
	p.want("form.name", "Homelab")
	other := "11" + pin[2:]
	b.answer("proxapps", step{"PUT /api/connections/1": refusal{409, step{"error": "Anderes Zertifikat", "fields": step{"fingerprint": "Der Server zeigt ein anderes Zertifikat."}, "fetched": other}}})
	p.call("save", step{}).refuses("fingerprint")
	p.shows("Noch kein Fingerabdruck bestätigt.", "Der Server zeigt dieses Zertifikat:", other, "Der Server zeigt ein anderes Zertifikat.")
	p.call("accept").refuses()
	p.want("fingerprint", other)
	p.call("setTls", "verify").hides("SHA-256-Fingerabdruck")
	p.call("setTls", "x").want("form.tls_mode", "pin")
}

func lxcNetwork(more step) step {
	n := step{"id": 2, "name": "Server", "bridge": "vmbr0", "vlan": 20, "cidr": "192.0.2.0/24", "gateway": "192.0.2.254", "dns": "", "searchdomain": "", "pool_start": "192.0.2.50", "pool_end": "192.0.2.99",
		"vmid_pattern": "{vlan}{o4:03}", "firewall": true, "is_default": true}
	maps.Copy(n, more)
	return n
}

func TestProxAppsSettings(t *testing.T) {
	settings := step{"vmid_min": 100, "vmid_max": 999, "vmid_pattern": "{o3}{o4:03}", "timezone": "Europe/Berlin", "default_tags": "lab", "apt_upgrade": true, "destroy_on_failure": false, "authorized_keys": ""}
	b := lxcPages(t, step{"/api/settings": settings, "/api/profiles": step{"profiles": list{lxcNetwork(nil), lxcNetwork(step{"id": 3, "name": "Gäste", "vlan": nil, "pool_start": "", "pool_end": "", "vmid_pattern": "", "gateway": "", "firewall": false, "is_default": false})}},
		"/api/deployer-key": step{"public_key": "ssh-ed25519 AAAAbeispiel"}, "POST /api/deployer-key": step{"public_key": "ssh-ed25519 AAAAneu"}, "DELETE /api/profiles/3": 204})
	p := b.page("proxapps", "settings")
	p.shows("Einstellungen", "Allgemein", "VMID von", "Deployer-Schlüssel", "ssh-ed25519 AAAAbeispiel", "Netzwerkprofile", "Server", "Standard", "192.0.2.0/24", "vmbr0 · 20", "192.0.2.254", "192.0.2.50 – 192.0.2.99", "{vlan}{o4:03}", "Gäste", "ganzes Netz")
	p.want("form.vmid_max", "999")
	stored := maps.Clone(settings)
	stored["default_tags"] = "lab;web"
	b.answer("proxapps", step{"PUT /api/settings": stored})
	p.send(step{"form.vmid_min": "200", "form.default_tags": "Lab; web"}).call("save").notice("success", "Einstellungen gespeichert.")
	same(t, b.apps.last("proxapps PUT /api/settings"), step{"vmid_min": 200, "vmid_max": 999, "vmid_pattern": "{o3}{o4:03}", "timezone": "Europe/Berlin", "default_tags": "Lab; web", "apt_upgrade": true, "destroy_on_failure": false, "authorized_keys": ""})
	p.want("form.default_tags", "lab;web")
	b.answer("proxapps", step{"PUT /api/settings": invalid(step{"timezone": "Unbekannte Zeitzone."})})
	p.set("form.timezone", "Mond").call("save").refuses("form.timezone")
	p.call("regenerateKey").notice("success", "Neues Deployer-Schlüsselpaar erzeugt. Bestehende Container bekommen es, sobald PK95 ProxApps sie das nächste Mal erreicht.")
	p.call("deleteProfile", 3).notice("success", "Netzwerkprofil gelöscht.")
	b.answer("proxapps", step{"/api/deployer-key": 500, "/api/profiles": step{"profiles": list{}}})
	p.call("$refresh").shows("Der Schlüssel konnte nicht gelesen werden.", "Noch kein Netzwerkprofil angelegt.")
}

func TestProxAppsNetworkProfile(t *testing.T) {
	b := lxcPages(t, step{"/api/profiles/2": lxcNetwork(nil), "POST /api/profiles/preview": step{"text": "192.0.2.50 in VLAN 20 → 20050"}})
	p := b.page("proxapps", "profile-form")
	p.shows("Neues Netzwerkprofil", "Anlegen")
	p.want("form.bridge", "vmbr0")
	p.hides("Beispiel:")
	p.send(step{"form.name": "Büro", "form.cidr": "192.0.2.0/24", "form.vmid_pattern": "{o4}"}).shows("Beispiel: 192.0.2.50 in VLAN 20 → 20050")
	b.answer("proxapps", step{"POST /api/profiles": step{"id": 5}})
	p.call("save")
	same(t, b.apps.last("proxapps POST /api/profiles"), step{"name": "Büro", "bridge": "vmbr0", "vlan": nil, "cidr": "192.0.2.0/24", "gateway": "", "dns": "", "searchdomain": "", "pool_start": "", "pool_end": "", "vmid_pattern": "{o4}", "firewall": false, "is_default": false})
	if p.effects["redirect"] != "/apps/proxapps/settings" {
		t.Errorf("nach dem Speichern: %v", p.effects)
	}

	p = b.open("/apps/proxapps/profile-form?id=2", "proxapps.profile-form")
	p.shows("Netzwerkprofil bearbeiten", "Speichern")
	p.want("form.vlan", "20")
	b.answer("proxapps", step{"PUT /api/profiles/2": invalid(step{"vlan": "1 bis 4094."}), "POST /api/profiles/preview": 500})
	p.set("form.vlan", "99999").call("save").refuses("form.vlan")
	if got := b.apps.last("proxapps PUT /api/profiles/2")["vlan"]; got != 99999.0 {
		t.Errorf("gesendet: %v", got)
	}
	p.hides("Beispiel:")
}

// lxcForm is ProxApps while an app is being rolled out: it answers the form and says what it was asked.
func lxcForm(t *testing.T) (*browser, func(step)) {
	values := step{"connection_id": 1, "node": "pve1", "hostname": "adguard", "vmid": "20050", "cores": "1", "memory": "1024", "swap": "512", "disk": "8", "rootfs_storage": "local-zfs", "template_storage": "local",
		"template": "", "profile_id": 2, "net_mode": "static", "ip": "192.0.2.50", "prefix": "24", "gateway": "192.0.2.254", "bridge": "vmbr0", "vlan": "20", "dns": "", "searchdomain": "", "firewall": true,
		"unprivileged": true, "nesting": true, "onboot": true, "tags": "lab", "ssh_keys": "", "apt_upgrade": true, "destroy_on_failure": false, "subdomain": "adguard", "proxy": true,
		"params": step{"WEB_PORT": "3000", "THEME": "dark", "TELEMETRY": false}}
	answer := step{"values": values, "cloned_from": nil, "problem": "", "vmid_pattern": "{vlan}{o4:03}", "fields": step{}, "checks": step{"vmid": step{"ok": true, "msg": "frei"}, "ip": step{"ok": false, "msg": "vergeben an CT 104"}},
		"nodes": list{step{"node": "pve1", "status": "online", "maxcpu": 8, "cpu": 0.1, "maxmem": 100, "mem": 42}, step{"node": "pve2", "status": "offline", "maxcpu": 4, "maxmem": 0}},
		"options": step{"rootdir": list{step{"storage": "local-zfs", "type": "zfspool", "avail": 1234 << 30, "total": 1}}, "vztmpl": list{step{"storage": "local", "type": "dir"}, step{"storage": "nas", "type": "nfs"}},
			"bridges":   list{step{"iface": "vmbr0", "comments": "Server", "vlan_aware": true}, step{"iface": "vmbr1", "comments": nil, "cidr": nil, "vlan_aware": false}},
			"templates": step{"local": step{"local": list{step{"volid": "local:vztmpl/debian-13.tar.zst", "name": "debian-13.tar.zst", "size": 120 << 20}}, "downloadable": list{step{"name": "debian-13.1.tar.zst", "version": "13.1"}}}}}}
	b := lxcPages(t, step{
		"/api/apps/adguard-home": lxcApp("adguard-home", "AdGuard Home", step{"description": "Blockt Werbung.\n", "source": "https://git.example/adguard", "hostname": "adguard", "proxy": true, "parameters": list{
			step{"key": "WEB_PORT", "label": "Port der Oberfläche", "type": "number", "required": true, "min": 1, "max": 65535}, step{"key": "ADMIN_PASSWORD", "label": "Passwort", "type": "password", "required": true, "generate": true},
			step{"key": "THEME", "label": "Aussehen", "type": "select", "required": false, "options": list{step{"value": "dark", "label": "Dunkel"}, step{"value": "light"}}}, step{"key": "TELEMETRY", "label": "Statistik senden", "type": "boolean", "help": "An den Hersteller."}}}),
		"/api/apps/adguard-home/form/lists": step{"connections": list{step{"id": 1, "name": "Homelab", "url": "u"}, step{"id": 2, "name": "Büro", "url": "v"}}, "profiles": list{lxcNetwork(nil)}, "public_key": "ssh-ed25519 AAAAdeployer",
			"ports": list{step{"port": "{WEB_PORT}", "label": "Oberfläche an {ip}"}, step{"port": "53", "proto": "udp", "label": "DNS"}}},
		"POST /api/apps/adguard-home/form": answer})
	// what follows from a change: the sent values with these on top
	return b, func(more step) {
		b.answer("proxapps", step{"POST /api/apps/adguard-home/form": func(sent map[string]any) any {
			out := step{"values": sent["values"], "checks": step{"vmid": nil, "ip": nil}, "fields": step{}, "problem": "", "vmid_pattern": nil}
			for k, v := range more {
				if k == "values" {
					maps.Copy(out["values"].(map[string]any), v.(step))
				} else {
					out[k] = v
				}
			}
			return out
		}})
	}
}

const lxcFormCall = "proxapps POST /api/apps/adguard-home/form"

func TestProxAppsDeployForm(t *testing.T) {
	b, _ := lxcForm(t)
	b.setting("automation_base_domain", "example.de")
	p := b.open("/apps/proxapps/deploy?app=adguard-home", "proxapps.deploy")
	same(t, b.apps.last(lxcFormCall), step{})
	p.shows("AdGuard Home ausrollen", "Ziel", "Homelab", "Büro", "pve1 · 8 CPU · RAM 42 % belegt", "pve2 (offline) · 4 CPU", "local-zfs (zfspool) – 1.234 GB frei", "nas (nfs)",
		"debian-13.tar.zst (120,0 MB)", "Herunterladen: debian-13.1.tar.zst", "Paket debian-13-standard.", "Identität", "VMID", "frei", "Abgeleitet aus der IP ( {vlan}{o4:03} )", "Domain", "Wird zu adguard.example.de.", "Ressourcen", "Empfohlen: 1024 MB",
		"Netzwerk", "Server – 192.0.2.0/24 · VLAN 20 (Standard)", "Manuell", "IP-Pool 192.0.2.50 – 192.0.2.99", "Statische IP", "IP-Adresse", "vergeben an CT 104", "vmbr0 – Server (VLAN-fähig)", "vmbr1",
		"App-Einstellungen", "Port der Oberfläche", "Passwort", "Dunkel", "light", "Statistik senden", "An den Hersteller.", "Erweitert", "ssh-ed25519 AAAAdeployer", "Jetzt ausrollen",
		"Version 1.2.0", "Blockt Werbung.", "Ports", "3000 /tcp", "53 /udp", "Quellcode", "Zusammenfassung", "Homelab / pve1", "CT 20050 · adguard", "192.0.2.50/24", "vmbr0 · VLAN 20 · GW 192.0.2.254", "1 Kern · 1024 MB · 8 GB",
		"local-zfs", "Automatisch (neueste vorhandene)")
	p.hides("angepasst", "Bitte die rot markierten Felder prüfen.")
	p.has(`data-secret="params.ADMIN_PASSWORD"`, `data-secret="root_password"`, `min="1"`, `max="65535"`)
	// only the browser has a typed password: by these keys it finds the fields again when a message comes or goes
	p.has(`<form wire:key="form"`, `<div wire:key="errors">`, `<div wire:key="problem">`, `wire:key="f-param_ADMIN_PASSWORD"`, `wire:key="f-rootpw"`)

	// what only the page decides needs no call
	b.asked("proxapps")
	p.set("v.memory", "4096").shows("Auf Empfehlung zurücksetzen", "1 Kern · 4096 MB", "angepasst")
	p.call("resetResources").hides("angepasst")
	p.want("v.memory", "1024")
	p.set("v.template", "download:debian-13.1.tar.zst").shows("Vorlage", "Herunterladen: debian-13.1.tar.zst")
	p.set("v.template_storage", "nas").want("v.template", "")
	p.set("v.subdomain", "").shows("Leer lassen: kein Proxy-Host, nur Monitore.")
	p.set("v.subdomain", "Cloud.Example.ORG.").shows("Wird zu cloud.example.org.")
	p.set("v.params.WEB_PORT", "8080").shows("8080 /tcp")
	for _, path := range b.asked("proxapps") {
		if strings.HasSuffix(path, "/form") {
			t.Errorf("unnötig gefragt: %s", path)
		}
	}

	b.setting("automation_base_domain", "")
	p.set("v.subdomain", "dns").shows("Keine Basisdomain festgelegt", "aus „dns“ keine Domain")
	p.set("v.proxy", false).hides("Keine Basisdomain festgelegt")
}

func TestProxAppsDeployFormFollowsProxApps(t *testing.T) {
	b, follows := lxcForm(t)
	p := b.open("/apps/proxapps/deploy?app=adguard-home", "proxapps.deploy")

	follows(step{"values": step{"vmid": "20077"}, "vmid_pattern": "{vlan}{o4:03}", "checks": step{"vmid": step{"ok": true, "msg": "frei"}, "ip": step{"ok": true, "msg": "frei"}}})
	p.set("v.ip", "192.0.2.77").want("v.vmid", "20077")
	sent := b.apps.last(lxcFormCall)
	if v := sent["values"].(map[string]any); sent["changed"] != "ip" || v["ip"] != "192.0.2.77" || v["connection_id"] != 1.0 || v["profile_id"] != 2.0 || v["root_password"] != nil {
		t.Errorf("gesendet: %v", sent)
	}
	p.shows("pve1 · 8 CPU") // nodes and storages that did not come again stay

	follows(step{"fields": step{"ip": "Im Pool des Profils ist keine Adresse mehr frei."}})
	p.call("suggestIp").refuses("v.ip")
	p.shows("Im Pool des Profils ist keine Adresse mehr frei.")
	if got := b.apps.last(lxcFormCall)["action"]; got != "suggest_ip" {
		t.Errorf("gefragt: %v", got)
	}
	follows(step{"values": step{"vmid": "", "ip": "192.0.2.60"}})
	p.call("suggestVmid").refuses() // the new address takes its error along

	follows(nil)
	p.call("setNetMode", "dhcp").shows("DHCP")
	p.hides("IP-Adresse", "Präfix")
	if got := b.apps.last(lxcFormCall)["changed"]; got != "net_mode" {
		t.Errorf("gefragt: %v", got)
	}
	p.set("v.profile_id", "")
	if v := b.apps.last(lxcFormCall)["values"].(map[string]any); v["profile_id"] != nil {
		t.Errorf("gesendet: %v", v)
	}

	// a connection that does not answer leaves nothing of the old one to choose
	follows(step{"values": step{"node": ""}, "problem": "Zeitlimit", "nodes": list{}, "options": step{"rootdir": list{}, "vztmpl": list{}, "bridges": list{}, "templates": step{}}})
	p.set("v.connection_id", "2").shows("Proxmox-Abfrage fehlgeschlagen: Zeitlimit", "keine Nodes geladen")
	p.hides("pve1 ·", "local-zfs (")
	follows(step{"values": step{"node": "pve1"}, "nodes": list{step{"node": "pve1", "status": "online"}}})
	p.call("loadNodes").hides("Proxmox-Abfrage fehlgeschlagen")
	b.answer("proxapps", step{"POST /api/apps/adguard-home/form": 500})
	p.set("v.node", "pve9").shows("Proxmox-Abfrage fehlgeschlagen:")
}

func TestProxAppsDeployFromAnotherDeployment(t *testing.T) {
	b, _ := lxcForm(t)
	old := b.apps.answers["proxapps POST /api/apps/adguard-home/form"].(step)
	old["cloned_from"] = 12
	p := b.open("/apps/proxapps/deploy?app=adguard-home&from=12", "proxapps.deploy")
	same(t, b.apps.last(lxcFormCall), step{"from": 12})
	p.shows("Werte übernommen aus", "Deployment #12")
	b.answer("proxapps", step{"/api/apps/adguard-home/form/lists": step{"connections": list{}, "profiles": list{}, "public_key": "", "ports": list{}}})
	p.call("$refresh").shows("Noch keine Proxmox-Verbindung", "Noch kein Profil")
	p.has("disabled")
	p.hides("Deployer-Schlüssel")
}

func TestProxAppsRollsOut(t *testing.T) {
	b, _ := lxcForm(t)
	p := b.open("/apps/proxapps/deploy?app=adguard-home", "proxapps.deploy")
	b.answer("proxapps", step{"POST /api/deployments": invalid(step{"hostname": "Ungültiger Hostname", "param_WEB_PORT": "1 bis 65535.", "tags": "Nur Kleinbuchstaben."})})
	p.set("v.params.WEB_PORT", "0").call("submit", step{}).refuses("v.hostname", "v.params.WEB_PORT", "v.tags")
	p.shows("Bitte die rot markierten Felder prüfen.", "Ungültiger Hostname", "1 bis 65535.", "Nur Kleinbuchstaben.")
	p.want("showAdvanced", true)
	p.set("v.params.WEB_PORT", "3000").refuses("v.hostname", "v.tags")
	b.answer("proxapps", step{"POST /api/deployments": refusal{502, step{"error": "Proxmox antwortet nicht.", "fields": step{"hostname": "Schon vergeben"}}}})
	p.call("submit", step{}).refuses("_form", "v.hostname")
	p.shows("Proxmox antwortet nicht.", "Bitte die rot markierten Felder prüfen.")

	b.answer("proxapps", step{"POST /api/deployments": step{"id": 13}})
	p.call("submit", step{"root_password": "wurzel-Geheim-77", "params.ADMIN_PASSWORD": typedSecret, "hostname": "untergeschoben"})
	sent := b.apps.last("proxapps POST /api/deployments")
	v, _ := sent["values"].(map[string]any)
	same(t, v["params"], step{"WEB_PORT": "3000", "THEME": "dark", "TELEMETRY": false, "ADMIN_PASSWORD": typedSecret})
	if got := fmt.Sprint(sent["app_id"], v["root_password"], v["hostname"], v["connection_id"]); got != "adguard-homewurzel-Geheim-77adguard1" && got != "adguard-home wurzel-Geheim-77 adguard 1" {
		t.Errorf("gesendet: %v", got)
	}
	if p.effects["redirect"] != "/apps/proxapps/deployment?id=13" {
		t.Errorf("danach: %v", p.effects)
	}
	b.forgets(typedSecret, p)
	b.forgets("wurzel-Geheim-77", p)
}
