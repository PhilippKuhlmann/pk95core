package web

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
)

// ntp is PK95 Time as the pages see it. The answers are maps, so a change is there right away.
type ntp struct {
	*browser
	status, server, network, defaults, setup, settings, config, stats step
	sources                                                           map[int]step
	records                                                           *list // of PK95 DNS
}

func ntpServer(name, address, state string, reach int, lastRx, offset any) step {
	return step{"name": name, "address": address, "state": state, "stratum": min(reach, 2), "poll_s": 1024, "reach": reach, "last_rx_s": lastRx, "offset_ms": offset, "error_ms": 3.1, "nts": nil}
}

func invalid(fields step) refusal {
	return refusal{422, step{"error": "Bitte Eingaben prüfen.", "fields": fields}}
}

// timePages installs PK95 Time with its pages.
func timePages(t *testing.T) *ntp {
	src := func(id int, more step) step {
		s := step{"id": id, "kind": "server", "preset": "", "address": "", "name": "", "nts": false, "iburst": true, "prefer": false, "max_sources": 0,
			"min_poll": 6, "max_poll": 10, "enabled": true, "state": "ok", "servers": list{}}
		maps.Copy(s, more)
		return s
	}
	w := &ntp{
		defaults: step{"interface": "eth0", "subnet4": "192.0.2.0/24", "prefixes6": list{"2001:db8:5:1::/64"}, "host_ips": list{"192.0.2.10", "2001:db8:5:1::10"},
			"ipv4": "192.0.2.124", "ipv4_source": "env"},
		server: step{"state": "serving", "message": "", "ip_mode": "managed", "interface": "eth0",
			"ipv4": step{"address": "192.0.2.123", "present": true, "listening": true, "error": ""}, "ipv6": step{"address": "2001:db8:5:1::123", "present": true, "listening": true, "error": ""}},
		setup: step{"ready": true, "message": "", "ipv4": "192.0.2.123", "ipv6": "2001:db8:5:1::123", "dns_name": "zeit.muster.internal", "port": 123,
			"allow": list{"192.0.2.0/24", "2001:db8:5::/48"}, "stratum": 2, "synchronized": true},
		settings: step{"min_sources": 1, "offset_warn_ms": 100, "unsync_grace_minutes": 10, "source_unreachable_minutes": 30, "stats_days": 90, "resolve_client_names": false},
		config: step{"enabled": true, "allow": list{"192.0.2.0/24", "2001:db8:5::/48"}, "deny": list{}, "ratelimit": step{"enabled": true, "interval": 3, "burst": 8, "leak": 2},
			"local": step{"enabled": true, "stratum": 10, "orphan": true}, "nts": step{"enabled": false}},
		sources: map[int]step{
			1: src(1, step{"kind": "preset", "preset": "pool-de", "name": "NTP-Pool Deutschland", "max_sources": 4, "servers": list{
				ntpServer("de.pool.ntp.org", "203.0.113.41", "candidate", 255, 120, 0.611), ntpServer("de.pool.ntp.org", "203.0.113.42", "unreachable", 0, nil, nil)}}),
			2: src(2, step{"kind": "preset", "preset": "ptb", "name": "PTB (amtliche Zeit Deutschlands)", "prefer": true, "servers": list{ntpServer("ptbtime1.ptb.de", "198.51.100.17", "selected", 253, 33, 0.218)}}),
			3: src(3, step{"address": "ntp.example.com", "name": "ntp.example.com", "state": "unreachable", "servers": list{ntpServer("ntp.example.com", "203.0.113.99", "unreachable", 0, nil, nil)}}),
		},
		records: &list{},
	}
	w.network = step{"ip_mode": "managed", "ipv4": "192.0.2.123", "ipv6": "2001:db8:5:1::123", "dns_name": "zeit.muster.internal", "defaults": w.defaults}
	at := noon.Add(-time.Hour).UnixMilli()
	w.stats = step{
		"offset": list{step{"at": at, "offset_ms": 0.398, "rms_offset_ms": 0.12, "frequency_ppm": -12.3, "stratum": 2, "state": "synced"},
			step{"at": at + 300_000, "offset_ms": 3.1, "rms_offset_ms": 0.5, "frequency_ppm": -12.3, "stratum": 10, "state": "local"}},
		"requests": list{step{"at": at, "requests": 1712, "dropped": 3, "clients": 25}, step{"at": at + 300_000, "requests": 1650, "dropped": 0, "clients": 24}},
	}
	w.status = step{
		"chronyd": step{"state": "running", "last_exit": "", "version": "4.6.1"}, "server": w.server,
		"sync": step{"state": "synced", "reference": "ptbtime1.ptb.de", "reference_ip": "198.51.100.17", "stratum": 2, "offset_ms": 0.412, "rms_offset_ms": 0.121, "frequency_ppm": -12.304,
			"leap": "normal", "last_sync_at": noon.Add(-40 * time.Second).UnixMilli(), "since": noon.Add(-2 * time.Hour).UnixMilli()},
		"now": noon.Add(1500 * time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z"),
		"warnings": list{step{"level": "warning", "code": "source_unreachable", "message": "Zeitquelle „ntp.example.com“ ist nicht erreichbar."},
			step{"level": "warning", "code": "mixed_smear", "message": "Google verschmiert Schaltsekunden, die anderen Quellen nicht."}},
	}
	w.browser = withPages(t, "time", "1.0.0", w.answers(), "overview Übersicht", "sources Zeitquellen", "clients Clients", "client-setup Clients einrichten", "settings Einstellungen")
	w.now = noon
	return w
}

func (w *ntp) answers() step {
	items := list{w.sources[1], w.sources[2], w.sources[3]}
	out := step{
		"/api/status": w.status, "/api/stats": w.stats, "/api/network": w.network, "/api/client-setup": w.setup, "/api/server": w.config, "/api/settings": w.settings,
		"PUT /api/network": func(body map[string]any) any { maps.Copy(w.network, body); return w.network },
		"DELETE /api/network": func(map[string]any) any {
			w.network["ipv4"], w.network["ipv6"] = "", ""
			return nothing
		},
		"/api/network/check": step{"ok": true, "port_in_use": false, "message": ""},
		"/api/sources":       step{"items": items, "min_sources": 1},
		"/api/sources/presets": list{
			step{"id": "ptb", "name": "PTB (amtliche Zeit Deutschlands)", "pool": false, "servers": list{"ptbtime1.ptb.de", "ptbtime2.ptb.de"}, "nts": false, "smear": false, "help": "Stratum 1."},
			step{"id": "cloudflare", "name": "Cloudflare", "pool": false, "servers": list{"time.cloudflare.com"}, "nts": true, "smear": false, "help": "Anycast, unterstützt NTS."},
			step{"id": "google", "name": "Google", "pool": false, "servers": list{"time1.google.com"}, "nts": false, "smear": true, "help": "Verschmiert Schaltsekunden."},
			step{"id": "pool-de", "name": "NTP-Pool Deutschland", "pool": true, "servers": list{"de.pool.ntp.org"}, "nts": false, "smear": false, "help": "Freiwillige Server."}},
		"POST /api/sources": func(body map[string]any) any {
			if body["address"] == "192.0.2.123" {
				return invalid(step{"address": "Das ist eine eigene Adresse des Servers."})
			}
			return body
		},
		"POST /api/sources/test": func(body map[string]any) any {
			if body["address"] == "ntp.example.com" {
				return step{"ok": false, "message": "Keine Antwort von ntp.example.com (Zeitüberschreitung)."}
			}
			return step{"ok": true, "address": "203.0.113.40", "stratum": 3, "offset_ms": 1.2, "delay_ms": 14.8, "nts": body["nts"], "message": ""}
		},
		"/api/sources/1": w.sources[1], "/api/sources/2": w.sources[2], "/api/sources/3": w.sources[3],
		"PUT /api/sources/2":    invalid(step{"enabled": "Die letzte eingeschaltete Zeitquelle kann nicht ausgeschaltet werden."}),
		"DELETE /api/sources/2": refusal{409, step{"error": "Die letzte Zeitquelle kann nicht gelöscht werden."}},
		"/api/clients": step{"total": 2, "items": list{
			step{"address": "192.0.2.51", "name": "pc-01.muster.internal", "family": "ipv4", "requests": 1440, "dropped": 0, "interval_s": 64, "requests_total": 98211, "dropped_total": 3,
				"first_seen_at": noon.Add(-time.Hour).UnixMilli(), "last_seen_at": noon.UnixMilli(), "last_seen_s": 10},
			step{"address": "2001:db8:5:1::77", "name": "", "family": "ipv6", "requests": 36, "dropped": 4, "interval_s": 0, "requests_total": 400, "dropped_total": 0,
				"first_seen_at": noon.Add(-time.Hour).UnixMilli(), "last_seen_at": noon.Add(-10 * time.Minute).UnixMilli(), "last_seen_s": nil}}},
		"DELETE /api/clients": nothing,
		"PUT /api/server": func(body map[string]any) any {
			if allow, _ := body["allow"].(list); slices.Contains(allow, any("kaputt")) {
				return invalid(step{"allow.1": "„kaputt“ ist kein Netz (CIDR)."})
			}
			maps.Copy(w.config, body)
			answer := maps.Clone(w.config)
			answer["restarted"] = body["allow"] == nil
			return answer
		},
		"PUT /api/settings": func(body map[string]any) any {
			if body["stats_days"] == 3.0 {
				return invalid(step{"stats_days": "Bitte 7 bis 365 Tage angeben."})
			}
			maps.Copy(w.settings, body)
			return w.settings
		},
	}
	return out
}

// unconfigured takes the address of the server away.
func (w *ntp) unconfigured() {
	w.server["state"], w.server["ipv4"], w.server["ipv6"] = "unconfigured", step{"address": ""}, nil
	w.network["ipv4"], w.network["ipv6"], w.network["dns_name"] = "", "", ""
}

// dns installs PK95 DNS with these records.
func (w *ntp) dns(records ...any) {
	*w.records = records
	w.install("dns", apps.Running, map[string]any{"version": "1.5.0"})
	w.answer("dns", step{"/api/records": w.records, "/api/zones": list{}, "/api/settings": step{"conditional": list{}},
		"POST /api/records": func(body map[string]any) any {
			body["id"] = len(*w.records) + 1
			*w.records = append(*w.records, body)
			return body
		}})
}

func (w *ntp) checked() []string {
	return slices.DeleteFunc(w.asked("time"), func(a string) bool { return !strings.Contains(a, "/api/network/check") })
}

func TestTimeOverview(t *testing.T) {
	w := timePages(t)
	p := w.page("time", "overview")
	p.shows("Zeitquelle „ntp.example.com“ ist nicht erreichbar.", "Zu den Zeitquellen", "Synchron", "ptbtime1.ptb.de", "198.51.100.17", "Stratum 2 · Schaltsekunde: keine",
		"Letzter Abgleich: vor 40 Sekunden", "chronyd läuft · Version 4.6.1", "13:00:01", "+0,412 ms Abweichung", "Schwankung (RMS) 0,121 ms", "Frequenz −12,304 ppm",
		"Uhr der App gegenüber PK95 Core: +1,50 s", "Antwortet", "192.0.2.123", "2001:db8:5:1::123", "Adresse von PK95 Time angelegt · eth0", "chronyd läuft mit -x", "+0,000 ms", "+1,00 ms", "+4,00 ms")
	p.has("data-clock-note", "data-skew", "wire:poll.30s", "Abweichung +3,10 ms\nSchwankung 0,500 ms\nFrequenz −12,300 ppm\nStratum 10 · Lokale Uhr")
	if n := strings.Count(p.html, `class="fill-amber-500"`); n != 1 {
		t.Errorf("%d Punkte ohne Zeitquelle", n)
	}
	w.asked("time")
	if p.call("setRange", "90d"); !slices.Contains(w.asked("time"), "/api/stats?range=90d") {
		t.Error("der Zeitraum gilt nicht")
	}
	if p.call("setRange", "kaputt"); !slices.Contains(w.asked("time"), "/api/stats?range=24h") {
		t.Error("ein unbekannter Zeitraum gilt")
	}

	w.server["state"] = "port_in_use"
	w.server["ipv4"] = step{"address": "192.0.2.123", "present": true, "listening": false, "error": "Port 123 auf 192.0.2.123 ist belegt."}
	p.call("$refresh").shows("Port 123 belegt", "Port 123 auf 192.0.2.123 ist belegt.", "Meist hält ein anderes chrony Port 123")
	w.answer("time", step{"/api/status": 500})
	p.call("$refresh").shows("PK95 Time antwortet nicht")
	p.hides("Synchronisation")
}

func TestTimeSetupWizard(t *testing.T) {
	w := timePages(t)
	w.unconfigured()
	p := w.page("time", "overview")
	p.shows("Zeitserver einrichten", "Vorschlag aus der Einstellung PK95TIME_DEFAULT_IP von PK95 Core. Netz 192.0.2.0/24 auf eth0.", "Eine freie Adresse in 2001:db8:5:1::/64.", "Nicht eingerichtet")
	if !strings.Contains(p.snapshot, `"ipv4":"192.0.2.124"`) {
		t.Errorf("kein Vorschlag: %s", p.snapshot)
	}
	if strings.Contains(p.html, "wire:poll") {
		t.Error("die Seite lädt während der Einrichtung neu")
	}

	p.set("net.ipv4", "kein-ip").call("setup").refuses("net.ipv4")
	// taken: the message of the check stands at the field and nothing is saved
	w.answer("time", step{"/api/network/check": step{"ip": "192.0.2.50", "ok": false, "port_in_use": false, "message": "Die Adresse 192.0.2.50 ist im Netz bereits vergeben."}})
	p.set("net.ipv4", " 192.0.2.50 ").call("setup").refuses("net.ipv4")
	p.shows("Die Adresse 192.0.2.50 ist im Netz bereits vergeben.")
	if w.apps.last("time PUT /api/network") != nil {
		t.Error("trotzdem gespeichert")
	}

	// a port 123 in use does not stop it
	w.checked()
	w.answer("time", step{"/api/network/check": step{"ok": true, "port_in_use": true, "message": "Port 123 auf 192.0.2.60 ist belegt."}})
	p.set("net.ipv4", "192.0.2.60").call("checkIp", "ipv4").shows("Port 123 auf 192.0.2.60 ist belegt. Speichern geht trotzdem")
	p.send(step{"net.ipv6": "2001:db8:5:1::123", "net.dns_name": "Zeit.Muster.Internal."}).call("setup").refuses()
	p.notice("success", "Adresse gespeichert. chronyd startet neu, nach wenigen Sekunden antwortet der Zeitserver auf 192.0.2.60.")
	same(t, w.apps.last("time PUT /api/network"), step{"ip_mode": "managed", "ipv4": "192.0.2.60", "ipv6": "2001:db8:5:1::123", "dns_name": "zeit.muster.internal"})
	same(t, w.checked(), list{"/api/network/check?ip=192.0.2.60&mode=managed", "/api/network/check?ip=192.0.2.60&mode=managed", "/api/network/check?ip=2001%3Adb8%3A5%3A1%3A%3A123&mode=managed"})
}

func TestTimeSuggestsAnExistingAddress(t *testing.T) {
	// from 1.0.2 on the app names a free one itself, "" = none; before that the first one of the LXC
	for answer, want := range map[any]string{nil: "192.0.2.10", "192.0.2.11": "192.0.2.11", "": ""} {
		w := timePages(t)
		w.unconfigured()
		if answer != nil {
			w.defaults["existing_ipv4"] = answer
		}
		p := w.page("time", "overview").set("net.ip_mode", "existing")
		if !strings.Contains(p.snapshot, `"ipv4":"`+want+`"`) {
			t.Errorf("%v: kein Vorschlag %q: %s", answer, want, p.snapshot)
		}
		p.shows("Eine Adresse, die in Proxmox schon am LXC eingerichtet ist", "Ohne IPv6", "2001:db8:5:1::10")
	}
}

func TestTimeSources(t *testing.T) {
	w := timePages(t)
	p := w.page("time", "sources")
	p.shows("Google verschmiert Schaltsekunden, die anderen Quellen nicht.", "NTP-Pool Deutschland", "Erreichbar", "Vorlage: de.pool.ntp.org", "203.0.113.41", "Kandidat", "+0,611 ms", "± 3,10 ms",
		"vor 2 min", "alle 17 min", "203.0.113.42", "noch keine Antwort", "PTB (amtliche Zeit Deutschlands)", "bevorzugt", "198.51.100.17", "Ausgewählt", "ntp.example.com", "Server ntp.example.com",
		"chrony verlangt eine erreichbare Quelle (Einstellungen)")
	p.has("7 von 8 letzten Abfragen beantwortet", "wire:poll.30s", `wire:click="create"`)
	p.hides("Zu den Zeitquellen")

	// the first preset that is no source yet; the form does not reload by itself
	p.call("create").shows("Zeitquelle hinzufügen", "PTB (amtliche Zeit Deutschlands) – schon eingetragen", "Anycast, unterstützt NTS.", "NTS (gesicherte Zeit)")
	if strings.Contains(p.html, "wire:poll") || !strings.Contains(p.snapshot, `"preset":"cloudflare"`) {
		t.Errorf("Formular: %s", p.snapshot)
	}
	p.set("form.nts", true).call("save").refuses()
	p.notice("success", "Zeitquelle „Cloudflare“ angelegt. chrony fragt sie gleich ab.")
	same(t, w.apps.last("time POST /api/sources"), step{"kind": "preset", "preset": "cloudflare", "name": "", "nts": true, "iburst": true, "prefer": false, "min_poll": 6, "max_poll": 10, "enabled": true})
	// another preset without NTS switches it off
	if p.call("create").send(step{"form.nts": true, "form.preset": "google"}); !strings.Contains(p.snapshot, `"nts":false`) {
		t.Error("NTS bleibt bei einer Vorlage ohne NTS an")
	}
	p.shows("nur allein nutzen, nicht zusammen mit anderen Quellen")

	p.set("form.kind", "server").call("testForm").refuses("form.address")
	p.set("form.address", "192.0.2.123").call("save").refuses("form.address")
	p.shows("Das ist eine eigene Adresse des Servers.")
	if _, ok := w.apps.last("time POST /api/sources")["max_sources"]; ok {
		t.Error("ein einzelner Server hat keine Anzahl")
	}

	// the kind and the preset cannot change
	w.answer("time", step{"PUT /api/sources/1": step{}})
	p.call("edit", 1).shows("Zeitquelle „NTP-Pool Deutschland“", "Art: Vorlage „NTP-Pool Deutschland“.", "Server aus dem Pool")
	p.set("form.max_sources", "6").call("save").notice("success", "Zeitquelle „NTP-Pool Deutschland“ gespeichert.")
	same(t, w.apps.last("time PUT /api/sources/1"), step{"name": "NTP-Pool Deutschland", "nts": false, "iburst": true, "prefer": false, "max_sources": 6, "min_poll": 6, "max_poll": 10, "enabled": true})
}

func TestTimeSourcesAreSwitchedDeletedAndTested(t *testing.T) {
	w := timePages(t)
	w.answer("time", step{"PUT /api/sources/3": step{}})
	p := w.page("time", "sources").call("toggle", 2, true, "PTB (amtliche Zeit Deutschlands)")
	p.refuses("toggle.2.enabled")
	p.shows("Die letzte eingeschaltete Zeitquelle kann nicht ausgeschaltet werden.")
	p.call("toggle", 3, true, "ntp.example.com").notice("success", "Zeitquelle „ntp.example.com“ ausgeschaltet.")
	same(t, w.apps.last("time PUT /api/sources/3"), step{"enabled": false})
	p.call("deleteSource", 2, "PTB").notice("error", "Die letzte Zeitquelle kann nicht gelöscht werden.")

	p.call("test", 2).shows("ptbtime1.ptb.de antwortet (203.0.113.40) : Stratum 3, Abweichung +1,20 ms, Laufzeit 14,8 ms.")
	same(t, w.apps.last("time POST /api/sources/test"), step{"address": "ptbtime1.ptb.de", "nts": false})
	p.call("test", 3).shows("ntp.example.com: Keine Antwort von ntp.example.com (Zeitüberschreitung).")
	p.call("closeTest").hides("Zeitüberschreitung")
}

func TestTimeClients(t *testing.T) {
	w := timePages(t)
	p := w.page("time", "clients")
	p.shows("2 Clients · 1.476 Anfragen, 4 abgewiesen", "192.0.2.51", "pc-01.muster.internal · IPv4", "1.440", "alle 64 s", "98.211 (3 abgewiesen)", "vor 10 s",
		"2001:db8:5:1::77", "IPv6", "–", "vor 10 Minuten")
	p.has("1.712 Anfragen, 3 abgewiesen\n25 Clients", "$wire.clearCounters()")
	if n := strings.Count(p.html, `class="fill-amber-500"`); n != 1 {
		t.Errorf("%d Balken mit abgewiesenen Anfragen", n)
	}
	w.asked("time")
	p.send(step{"hours": 720, "search": " pc-01 "})
	if asked := w.asked("time"); !slices.Contains(asked, "/api/clients?hours=720&search=pc-01") {
		t.Errorf("gefragt: %v", asked)
	}
	p.set("hours", 5)
	if asked := w.asked("time"); !slices.Contains(asked, "/api/clients?hours=24&search=pc-01") {
		t.Errorf("ein unbekannter Zeitraum gilt: %v", asked)
	}
	w.answer("time", step{"/api/clients": step{"items": list{}, "total": 0}})
	p.call("clearCounters").notice("success", "Zähler der Clients zurückgesetzt.")
	p.shows("Kein Client passt zur Suche.")
}

func TestTimeClientSetup(t *testing.T) {
	w := timePages(t)
	p := w.page("time", "client-setup")
	p.shows("zeit.muster.internal", "2001:db8:5:1::123", "123/udp", "192.0.2.0/24, 2001:db8:5::/48", "In den Anleitungen steht der DNS-Name", "Proxmox-Host (stellt die Uhr)",
		"LXC-Container auf Proxmox: nichts einrichten", "ConditionCapability=CAP_SYS_TIME", `w32tm /config /manualpeerlist:"zeit.muster.internal,0x8"`,
		`printf '[Time]\nNTP=zeit.muster.internal\nFallbackNTP=de.pool.ntp.org\n' | sudo tee /etc/systemd/timesyncd.conf.d/pk95.conf`,
		"sudo timedatectl set-ntp true", "timedatectl timesync-status", "UDP-Port 123 zu zeit.muster.internal", "dhcp-option=42,192.0.2.123")
	p.has(`data-setup-os="windows-domain"`)
	p.hides("DNS-Eintrag in PK95 DNS", "Mit PK95 AD")

	w.install("ad", apps.Running, nil)
	w.setup["dns_name"], w.setup["synchronized"] = "", false
	p.call("$refresh").shows("Mit einem DNS-Namen", "gerade nicht mit einer Zeitquelle synchron (Stratum 2)", "Mit PK95 AD: unter PK95 AD → Domäne → Uhrzeit", "server 192.0.2.123 iburst")
	w.setup["ready"], w.setup["message"] = false, ""
	p.call("$refresh").shows("Der Zeitserver antwortet noch nicht", "Der Zeitserver beantwortet noch keine Anfragen.", "Zur Übersicht")
	p.hides("Windows")
}

func TestTimeRecordsOnThePages(t *testing.T) {
	w := timePages(t)
	w.dns()
	p := w.page("time", "client-setup")
	p.has(`data-dns-sync="missing"`)
	p.shows("A zeit.muster.internal → 192.0.2.123", "fehlt", "Jetzt abgleichen")
	p.call("syncDns").notice("success", "In PK95 DNS geändert: A zeit.muster.internal → 192.0.2.123, AAAA zeit.muster.internal → 2001:db8:5:1::123.")
	p.has(`data-dns-sync="ok"`)
	p.shows("automatisch", "von Core gepflegt", "von Core gepflegt")
	p.hides("Jetzt abgleichen", "Von Core pflegen lassen")
	s := w.page("time", "settings")
	s.shows("in PK95 DNS")
	s.has(`data-dns-badge="ok"`)

	// a record of somebody else stays until the user hands it over
	w = timePages(t)
	w.dns(step{"id": 7, "name": "zeit.muster.internal", "type": "A", "value": "192.0.2.99", "ttl": 600, "ptr": true, "enabled": true, "managed_by": ""})
	w.answer("dns", step{"PUT /api/records/7": func(body map[string]any) any {
		body["id"] = 7
		(*w.records)[0] = body
		return body
	}})
	p = w.page("time", "client-setup")
	p.has(`data-dns-record="A" data-dns-state="other"`)
	p.shows("anderer Eintrag: 192.0.2.99", "Übernimmt Core ihn, zeigt er auf 192.0.2.123 bzw. 2001:db8:5:1::123 und folgt")
	w.page("time", "settings").has(`data-dns-badge="conflict"`)
	p.call("adoptDns").has(`data-dns-record="A" data-dns-state="ok"`)

	w.setting("automation_dns", false)
	p.call("$refresh").shows("Lokale DNS-Einträge sind unter Automatik ausgeschaltet. Core legt für zeit.muster.internal keinen Eintrag an.")
}

func TestTimeSettingsSaveTheirSection(t *testing.T) {
	w := timePages(t)
	p := w.page("time", "settings")
	if !strings.Contains(p.snapshot, `"allow":"192.0.2.0/24\n2001:db8:5::/48"`) {
		t.Errorf("Netze: %s", p.snapshot)
	}
	p.set("server.allow", "192.0.2.0/24\n kaputt").call("saveServer", "access").refuses("server.allow")
	p.shows("„kaputt“ ist kein Netz (CIDR).")
	same(t, w.apps.last("time PUT /api/server"), step{"enabled": true, "allow": list{"192.0.2.0/24", "kaputt"}, "deny": list{}})

	// another section keeps the error of the first one and saves only its own values
	p.set("server.ratelimit.burst", "16").call("saveServer", "ratelimit").refuses("server.allow")
	p.notice("success", "Ratenlimit gespeichert. chronyd wurde neu gestartet.")
	same(t, w.apps.last("time PUT /api/server"), step{"ratelimit": step{"enabled": true, "interval": 3, "burst": 16, "leak": 2}})
	p.call("saveServer", "nts")
	same(t, w.apps.last("time PUT /api/server"), step{"ratelimit": step{"enabled": true, "interval": 3, "burst": 16, "leak": 2}})
	p.set("server.allow", "192.0.2.0/24, 192.0.2.128/25").call("saveServer", "access").refuses()
	p.notice("success", "Zugriff gespeichert.")
	p.set("server.local.stratum", "12").call("saveServer", "local").notice("success", "Rückfallebene gespeichert. chronyd wurde neu gestartet.")

	p.set("s.stats_days", "3").call("saveSettings").refuses("s.stats_days")
	p.send(step{"s.stats_days": "30", "s.resolve_client_names": true}).call("saveSettings").refuses()
	same(t, w.settings, step{"min_sources": 1, "offset_warn_ms": 100, "unsync_grace_minutes": 10, "source_unreachable_minutes": 30, "stats_days": 30, "resolve_client_names": true})
}

func TestTimeSettingsWaitForTheApp(t *testing.T) {
	w := timePages(t)
	w.answer("time", step{"/api/settings": 500})
	p := w.page("time", "settings")
	p.shows("PK95 Time antwortet nicht", "Erneut versuchen")
	p.hides("Ratenlimit")
	if p.call("saveSettings").call("saveServer", "access"); w.apps.last("time PUT /api/server") != nil || w.apps.last("time PUT /api/settings") != nil {
		t.Error("ohne geladene Werte gespeichert")
	}
	w.answer("time", step{"/api/settings": w.settings})
	p.call("retry").shows("Ratenlimit")
}

func TestTimeSettingsOfTheNetwork(t *testing.T) {
	w := timePages(t)
	p := w.page("time", "settings")
	p.shows("Antwortet", "192.0.2.123", "Von PK95 Time angelegt (Schnittstelle eth0)")
	p.set("dnsName", "NTP.muster.internal.").call("saveDnsName").notice("success", "DNS-Name gespeichert.")
	same(t, w.apps.last("time PUT /api/network"), step{"ip_mode": "managed", "ipv4": "192.0.2.123", "ipv6": "2001:db8:5:1::123", "dns_name": "ntp.muster.internal"})
	same(t, w.checked(), list{}) // the addresses stay

	p.call("openWizard").shows("Abbrechen", "Adresse speichern")
	p.hides("Adresse entfernen")
	p.set("net.ipv4", "192.0.2.125").call("saveAddress").refuses()
	p.shows("192.0.2.125", "Adresse entfernen")
	same(t, w.checked(), list{"/api/network/check?ip=192.0.2.125&mode=managed"}) // only the one that changed

	p.call("removeNetwork").notice("success", "Adresse entfernt. PK95 Time gleicht nur noch die Uhr ab und beantwortet keine Anfragen.")
	p.shows("Noch keine Adresse", "Adresse einrichten")
}
