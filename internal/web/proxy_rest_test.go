package web

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// file is an answer of an app that is no JSON.
type file struct {
	content string
	header  http.Header
}

func TestProxyHealth(t *testing.T) {
	w := proxyPages(t)
	checked := func(id int, domain string, more step) step {
		h := step{"host_id": id, "domains": list{domain}, "target": "http://10.0.0.5:8080", "enabled": true, "maintenance": false, "known": true, "up": true, "since": 0, "fails": 0,
			"status": 200, "latency_ms": 6.5, "error": "", "uptime_24h": 100, "uptime_7d": nil, "uptime_30d": nil, "avg_ms": 12.5, "timeline": list{}}
		maps.Copy(h, more)
		return h
	}
	answer := step{"now": noon.UnixMilli(), "events": list{}, "hosts": list{
		checked(3, "b.example.de", nil),
		checked(1, "app.example.de", step{"up": false, "since": earlier(10 * time.Minute), "fails": 3, "status": 0, "latency_ms": 0, "error": "Verbindung abgelehnt", "uptime_24h": 99.996, "timeline": list{
			step{"ts": earlier(time.Hour), "ok": 10, "total": 12}, step{"ts": earlier(2 * time.Hour), "ok": 0, "total": 1}, step{"ts": earlier(3 * time.Hour), "ok": 5, "total": 5}, step{"ts": earlier(4 * time.Hour), "ok": 0, "total": 0}}}),
		checked(2, "a.example.de", step{"latency_ms": 1250, "avg_ms": 0.4}),
	}}
	w.answer("proxy", step{"/api/health": answer})
	p := w.page("proxy", "health")
	p.shows("Erreichbarkeit", "1 von 3 Hosts ausgefallen.", "app.example.de", "http://10.0.0.5:8080", "Ausgefallen", "Verbindung abgelehnt, seit 10 Min.", "99,99 %", "–", "13 ms",
		"a.example.de", "Erreichbar", "HTTP 200, 1,25 s", "100 %", "<1 ms", "b.example.de", "HTTP 200, 7 ms", "Ausfälle und Erholungen", "Bisher keine Ausfälle erfasst.")
	p.has("wire:poll.20s", `href="/apps/proxy/log?host=app.example.de"`, `aria-label="Letzte 24 Stunden: 2 von 3 Abschnitten mit Fehlern"`, `aria-label="Noch keine Messwerte"`,
		`data-pk-tip="12:00 Uhr: 2 von 12 Prüfungen fehlgeschlagen"`, `data-pk-tip="11:00 Uhr: 1 von 1 Prüfungen fehlgeschlagen"`, `data-pk-tip="10:00 Uhr: alle 5 Prüfungen ok"`, `data-pk-tip="09:00 Uhr: keine Messung"`)

	// the next event of a host ends its outage; without its beginning nobody knows how long it lasted
	answer["hosts"] = list{checked(1, "aus.example.de", step{"enabled": false}), checked(2, "neu.example.de", step{"known": false}), checked(3, "wartung.example.de", step{"maintenance": true}),
		checked(4, "wackelt.example.de", step{"fails": 1})}
	answer["events"] = list{step{"host_id": 1, "domain": "aus.example.de", "ts": earlier(0), "up": true}, step{"host_id": 2, "domain": "", "ts": earlier(time.Hour), "up": true},
		step{"host_id": 1, "domain": "aus.example.de", "ts": earlier(50*time.Hour + 20*time.Minute), "up": false, "detail": "Zeit überschritten"}}
	p.call("$refresh").shows("2 werden gerade geprüft.", "wackelt.example.de", "Unsicher", "Fehler, wird nachgeprüft", "wartung.example.de", "Keine Prüfung während der Wartung", "neu.example.de", "Wird geprüft",
		"aus.example.de", "Deaktiviert", "08.11. 13:00:00", "Wieder erreichbar", "aus.example.de", "nach 2 Tage 2 Std.", "gelöschter Host", "Ausgefallen", "Zeit überschritten")
	p.times(1, "nach 2 Tage")

	answer["hosts"] = list{checked(1, "app.example.de", nil), checked(2, "b.example.de", nil)}
	p.call("$refresh").shows("Alle 2 Hosts erreichbar. Prüfung jede Minute.")
	answer["hosts"] = list{}
	p.call("$refresh").shows("Noch keine Hosts", "Sobald ein Host aktiv ist, wird sein Ziel jede Minute geprüft.", "Host einrichten")
	w.answer("proxy", step{"/api/health": 500})
	p.call("$refresh").shows("Verfügbarkeit konnte nicht geladen werden")
	p.hides("Noch keine Hosts", "Ausfälle")
}

func TestProxyStreams(t *testing.T) {
	w := proxyPages(t)
	mine := step{"id": 4, "name": "Minecraft", "protocol": "tcp", "listen_port": 25565, "target_host": "10.0.0.9", "target_port": 25565, "access_mode": "internal", "ip_allow": list{}, "enabled": true, "notes": "",
		"status": step{"active": 1, "total": 1700, "denied": 2, "bytes_in": 1000, "bytes_out": 2000}, "created_at": 1}
	v6 := step{"id": 5, "name": "DNS", "protocol": "both", "listen_port": 53, "target_host": "fd00::5", "target_port": 53, "access_mode": "custom", "ip_allow": list{"203.0.113.7", "10.0.0.0/8"}, "enabled": true, "notes": "für das Labor"}
	answer := step{"service_ok": true, "streams": list{mine, v6}, "recent": list{
		step{"ts": noon.UnixMilli(), "stream_id": 4, "name": "Minecraft", "protocol": "tcp", "ip": "198.51.100.4", "country": "DE", "bytes_in": 10, "bytes_out": 20, "seconds": 3},
		step{"ts": noon.UnixMilli(), "stream_id": 4, "name": "Minecraft", "protocol": "tcp", "ip": "203.0.113.9", "country": "NL", "denied": "nicht erlaubt"}}}
	w.answer("proxy", step{"/api/streams": answer, "PUT /api/streams/4": func(b map[string]any) any { return b }, "POST /api/streams": func(b map[string]any) any { return refusal{201, b} }, "DELETE /api/streams/4": step{"ok": true}})
	p := w.page("proxy", "streams")
	p.shows("Stream hinzufügen", "Minecraft", "25565 TCP", "10.0.0.9:25565", "Nur intern", "Läuft", "1 offen, 1.700 gesamt", "2 abgewiesen", "↑ 1 KB", "↓ 2 KB", "DNS", "für das Labor", "53 TCP und UDP", "[fd00::5]:53",
		"203.0.113.7, 10.0.0.0/8", "Wird gestartet", "0 offen, 0 gesamt", "muss dein Router den Port an 127.0.0.1 weiterleiten", "Letzte Verbindungen", "Minecraft (TCP)", "198.51.100.4", "Verbunden", "3 s", "↑ 10 B ↓ 20 B",
		"203.0.113.9", "Abgewiesen: nicht erlaubt")
	p.has("wire:poll.5s", `data-pk-tip="Niederlande"`, "Minecraft auf Port 25565 wird geschlossen, laufende Verbindungen werden getrennt.", `aria-label="Minecraft aktiv"`)

	// a switch sends the stream back without what only the panel writes
	p.call("toggle", 4).notice("success", "Minecraft ist deaktiviert.")
	same(t, w.apps.last("proxy PUT /api/streams/4"), step{"name": "Minecraft", "protocol": "tcp", "listen_port": 25565, "target_host": "10.0.0.9", "target_port": 25565, "access_mode": "internal", "ip_allow": list{}, "enabled": false, "notes": ""})
	w.changes()
	for _, method := range []string{"toggle", "edit"} {
		p.call(method, 99).notice("error", "Den Stream gibt es nicht mehr.")
	}
	w.untouched()
	p.hides("Stream bearbeiten")

	p.call("edit", 5).shows("Stream bearbeiten", "Erlaubte IP-Adressen und Bereiche")
	p.call("cancel")
	p.call("create").shows("Stream hinzufügen", "Nur intern: aus deinen internen Netzen", "Verbindungen von anderswo werden sofort getrennt.", "Aktiv")
	p.lacks(`wire:click="create"`)
	p.set("form.access_mode", "public").shows("Der Dienst steht ohne Anmeldung durch das Panel im Internet.")
	p.set("form.access_mode", "custom").shows("Erlaubte IP-Adressen und Bereiche")
	p.send(step{"form.name": "SSH", "form.listen_port": "2222", "form.target_host": " 10.0.0.8 ", "form.target_port": "22", "form.ip_allow": "203.0.113.7,\n 10.0.0.0/8\n"}, call("save")).notice("success", "Gespeichert.")
	same(t, w.apps.last("proxy POST /api/streams"), step{"name": "SSH", "protocol": "tcp", "listen_port": 2222, "target_host": "10.0.0.8", "target_port": 22, "access_mode": "custom", "ip_allow": list{"203.0.113.7", "10.0.0.0/8"}, "enabled": true, "notes": ""})
	p.hides("Protokoll")

	// the ranges only count for "Eigene IP-Bereiche"; a refused form stays open
	w.answer("proxy", step{"PUT /api/streams/5": invalid(step{"listen_port": "Port belegt"})})
	p.call("edit", 5)
	p.send(step{"form.access_mode": "internal", "form.listen_port": ""}, call("save")).refuses("form.listen_port")
	p.shows("Stream bearbeiten", "Port belegt")
	if sent := w.apps.last("proxy PUT /api/streams/5"); sent["listen_port"] != 0.0 || len(sent["ip_allow"].(list)) != 0 {
		t.Errorf("gesendet: %v", sent)
	}
	p.call("cancel")
	p.call("delete", 4).notice("success", "Gelöscht.")
	w.changes()
	p.call("save") // nothing is open
	w.untouched()

	mine["status"] = step{"udp_error": "Port 25565 ist belegt"}
	mine["enabled"], v6["enabled"], v6["access_mode"], answer["service_ok"], answer["recent"] = true, false, "public", false, list{}
	p.call("$refresh").shows("Stream-Dienst läuft nicht", "Port 25565 ist belegt", "Öffentlich", "Deaktiviert")
	p.hides("Letzte Verbindungen")
	many := list{}
	for i := range 35 {
		many = append(many, step{"ts": noon.UnixMilli(), "name": fmt.Sprintf("v%02d", i), "protocol": "udp", "ip": "198.51.100.4"})
	}
	answer["recent"] = many
	p.call("$refresh").shows("v29 (UDP)")
	p.hides("v30")
	answer["streams"] = list{} // without streams nobody needs the service
	p.call("$refresh").shows("Noch keine Streams", "Stream hinzufügen")
	p.hides("Stream-Dienst läuft nicht", "Letzte Verbindungen")
	w.answer("proxy", step{"/api/streams": 500})
	p.call("$refresh").shows("PK95 Proxy antwortet nicht")
	p.hides("Noch keine Streams")
}

func TestProxyAccessLists(t *testing.T) {
	w := proxyPages(t)
	family := step{"id": 2, "name": "Familie", "title": "Anmeldung", "mode": "all", "allow": list{}, "deny": list{"203.0.113.7"}, "session_hours": 48, "users": list{step{"username": "anna"}, step{"username": "ben"}}, "is_internal": false,
		"used_by": list{"app.example.de"}}
	lists := list{step{"id": 1, "name": "Intern", "title": "", "mode": "any", "allow": list{"10.0.0.0/8"}, "deny": list{}, "session_hours": 12, "users": list{}, "is_internal": true, "used_by": list{}}, family}
	keep := func(b map[string]any) any { return step{"ok": true} }
	w.answer("proxy", step{"/api/access-lists": lists, "PUT /api/access-lists/1": keep, "PUT /api/access-lists/2": keep, "DELETE /api/access-lists/2": step{"ok": true}})
	p := w.page("proxy", "access-lists")
	p.shows("Liste hinzufügen", "Intern", "Legt deine internen Netze fest", "Nur IP-Regeln", "Keine", "Erlaubt: 10.0.0.0/8", "Noch kein Host", "Familie", "Beides nötig", "anna, ben", "Gesperrt: 203.0.113.7", "app.example.de")
	p.has("Familie wird gelöscht.")
	p.lacks("Intern wird gelöscht.", "wire:poll")

	// the built-in list has nothing but networks
	p.call("edit", 1).shows("Diese Netze gelten überall als intern", "Interne Netze")
	p.hides("Benutzer hinzufügen", "Login-Seite")
	p.set("form.allow", "10.0.0.0/8\n192.168.1.0/24").call("save", step{}).notice("success", "Gespeichert.")
	same(t, w.apps.last("proxy PUT /api/access-lists/1"), step{"name": "Intern", "title": "", "mode": "any", "allow": list{"10.0.0.0/8", "192.168.1.0/24"}, "deny": list{}, "session_hours": 12, "users": list{}, "used_by": list{}})

	// typed passwords belong to a row and not to its place: removing a user moves none of them
	p.call("edit", 2).shows("Zugriffsliste bearbeiten", "Benutzer hinzufügen", "48 Stunden")
	p.has(`data-secret="user-1"`, `data-secret="user-2"`, `placeholder="Unverändert lassen"`, `wire:submit="save(secrets())"`)
	p.call("addUser").has(`data-secret="user-3"`, `placeholder="Passwort, mindestens 8 Zeichen"`)
	p.call("addUser")
	p.call("removeUser", 1).lacks(`data-secret="user-1"`)
	p.call("addUser").has(`data-secret="user-5"`)
	p.want("form.users", list{step{"row": 2, "username": "ben", "new": false}, step{"row": 3, "username": "", "new": true}, step{"row": 4, "username": "", "new": true}, step{"row": 5, "username": "", "new": true}})
	w.answer("proxy", step{"PUT /api/access-lists/2": refusal{400, step{"error": "Das Passwort von clara ist zu kurz"}}})
	p.send(step{"form.users.1.username": " clara "}, call("save", step{"user-3": typedSecret, "user-1": "weg"})).notice("error", "Das Passwort von clara ist zu kurz")
	p.shows("Zugriffsliste bearbeiten")
	w.answer("proxy", step{"PUT /api/access-lists/2": keep})
	p.call("save", step{"user-3": typedSecret}).notice("success", "Gespeichert.")
	same(t, w.apps.last("proxy PUT /api/access-lists/2"), step{"name": "Familie", "title": "Anmeldung", "mode": "all", "allow": list{}, "deny": list{"203.0.113.7"}, "session_hours": 48,
		"users": list{step{"username": "ben", "password": ""}, step{"username": "clara", "password": typedSecret}}, "used_by": list{}})
	p.hides("Zugriffsliste bearbeiten")
	w.forgets(typedSecret, p, w.page("proxy", "access-lists"))

	w.answer("proxy", step{"POST /api/access-lists": invalid(step{"name": "Name fehlt"})})
	p.call("create").shows("Zugriffsliste hinzufügen", "Beides nötig: erlaubte IP-Adresse und Anmeldung", "12 Stunden")
	p.hides("48 Stunden")
	p.send(step{"form.mode": "quatsch"}, call("addUser"), call("save", "kein Objekt")).refuses("form.name")
	if sent := w.apps.last("proxy POST /api/access-lists"); sent["mode"] != "all" || len(sent["users"].(list)) != 0 {
		t.Errorf("gesendet: %v", sent)
	}
	p.call("cancel")
	p.call("edit", 99).notice("error", "Die Liste gibt es nicht mehr.")
	p.call("delete", 2).notice("success", "Gelöscht.")

	w.answer("proxy", step{"/api/access-lists": list{}})
	p.call("$refresh").shows("Noch keine Zugriffslisten", "Statt des Browser-Dialogs sehen Besucher eine eigene Login-Seite.")
	w.answer("proxy", step{"/api/access-lists": 500})
	p.call("$refresh").shows("PK95 Proxy antwortet nicht")
	if strings.Contains(p.html, "Noch keine Zugriffslisten") {
		t.Error("ohne Antwort weiß niemand, ob es Listen gibt")
	}
}

// guarded is PK95 Proxy with the answers of the page "Sicherheit".
func guarded(t *testing.T) (w *proxyApp, security, lists step) {
	w = proxyPages(t)
	now := noon.UnixMilli()
	security = step{"mode": "block", "blocked": list{"CN"}, "allowed": list{}, "queued": false, "running": "", "hide_server": false, "bans_total": 1,
		"firewall":   step{"mode": "block", "countries": list{"CN"}, "networks": 1200, "applied_at": now, "dropped": 55},
		"guard":      step{"enabled": true, "window_minutes": 10, "scan_hits": 3, "not_found": 30, "auth_fails": 10, "unknown_hosts": 5, "ban_hours": 24, "exempt": list{}, "notify": false},
		"bans":       list{step{"ip": "203.0.113.9", "country": "NL", "reason": "scan", "strikes": 2, "detail": "/.env", "host": "app.example.de", "created_at": now, "expires_at": 0}},
		"ban_status": step{"applied_at": now, "dropped": 9}}
	lists = step{"status": step{"networks": 4500, "dropped": 3}, "lists": list{step{"id": "firehol1", "name": "FireHOL Level 1", "description": "Bekannte Angreifer", "recommended": true, "custom": false, "urls": list{}, "enabled": true, "count": 4500, "fetched_at": now}}}
	w.answer("proxy", step{"/api/security": security, "/api/blocklists": lists,
		"/api/stats":                  step{"countries": list{step{"key": "DE", "count": 1100}, step{"key": "LAN", "count": 5000}, step{"key": "FR", "count": 7}}},
		"PUT /api/security/guard":     func(body map[string]any) any { return body },
		"PUT /api/security/countries": step{"ok": true}, "DELETE /api/security/bans": step{"ok": true}, "PUT /api/security/hide-server": step{"ok": true},
		"POST /api/security/bans":      func(body map[string]any) any { return refusal{201, body} },
		"PUT /api/blocklists/firehol1": step{"ok": true}, "DELETE /api/blocklists/own/1": step{"ok": true}})
	return w, security, lists
}

func TestProxySecurity(t *testing.T) {
	w, security, _ := guarded(t)
	p := w.page("proxy", "security")
	p.shows("Sicherheit", "Länder", "Gewählte Länder sperren", "Verbindungen aus gesperrten Ländern werden auf Port 443 verworfen", "Aktiv: 1 Land gesperrt, 1.200 Netzbereiche, seit 08.11. 13:00:00", "Bisher 55 Pakete verworfen",
		"Gesperrte Länder", "China", "Länder · Zahl rechts: Zugriffe in 7 Tagen", "Übernehmen", "Blocklisten", "4.500 Netze gesperrt, 3 Pakete abgewiesen", "FireHOL Level 1", "Empfohlen", "Bekannte Angreifer",
		"4.500 Einträge, Stand 08.11., 13:00 Uhr", "Automatische IP-Sperre", "Automatik aktiv, 1 Adresse gesperrt", "Bisher 9 Pakete verworfen (Stand 08.11. 13:00:00).", "203.0.113.9", "Scan (2.)", "/.env", "Dauerhaft",
		"Regeln und Ausnahmen", "Scan-Pfade", "Etwa /.env oder /.git/config, auch bei Weiterleitungen auf das Login.", "Server-Kennung")
	p.has("wire:poll.30s", "data-country-picker", `x-for="r in rows"`, "entangle('blockList').live", `{"c":"DE","f":"🇩🇪","n":"Deutschland","t":"1.100"},{"c":"FR"`, "1 Land wird gesperrt.", `data-pk-tip="Niederlande"`)
	p.hides("Noch nicht übernommen")
	if len(p.html) > 150*1024 {
		t.Errorf("die Seite hat %d KB", len(p.html)/1024)
	}

	// one answer per request; the visits of 7 days only sort the list, so Core keeps them for a while
	count := func(path string) (n int) {
		for _, asked := range w.asked("proxy") {
			if strings.HasPrefix(asked, path) {
				n++
			}
		}
		return n
	}
	w.asked("proxy")
	p.set("blockList", list{"CN"})
	w.page("proxy", "security")
	asked := w.asked("proxy")
	if slices.Contains(asked, "/api/stats?range=7d") || len(slices.DeleteFunc(asked, func(s string) bool { return s != "/api/security" })) != 2 {
		t.Errorf("gefragt: %v", asked)
	}
	w.now = w.now.Add(11 * time.Minute)
	p.call("$refresh")
	if n := count("/api/stats"); n != 1 {
		t.Errorf("nach zehn Minuten %d Mal gefragt", n)
	}

	p.set("blockList", list{"RU", "CN", "DE"}).shows("China", "Deutschland", "Russland", "Noch nicht übernommen")
	p.has("3 Länder werden gesperrt. Deutschland ist dabei:", `wire:click="unselect("DE")"`)
	p.call("unselect", "DE").call("saveCountries").notice("success", "Regel wird geladen …")
	same(t, w.apps.last("proxy PUT /api/security/countries"), step{"mode": "block", "countries": list{"RU", "CN"}})
	p.hides("Noch nicht übernommen")
	p.set("blockList", list{}).shows("Keine. Alle Länder dürfen zugreifen.")
	p.has("Die Sperre wird aufgehoben.")

	p.set("mode", "allow").shows("Nur Verbindungen aus den gewählten Ländern erreichen Port 443.", "Freigegebene Länder", "Noch keine. Wähle mindestens ein Land aus.")
	p.has("entangle('allowList').live", `wire:key="picker-allow"`)
	p.set("allowList", list{"AT"}).has("Freigabe übernehmen?", "Nur noch 1 Land erreicht deine Dienste von außen. Deutschland ist nicht dabei:", "In den letzten 7 Tagen kamen 1.107 Zugriffe aus anderen Ländern.")
	p.set("allowList", list{"AT", "DE"}).has("Nur noch 2 Länder erreichen deine Dienste von außen. Im Urlaub", "kamen 7 Zugriffe")
	p.call("saveCountries")
	same(t, w.apps.last("proxy PUT /api/security/countries"), step{"mode": "allow", "countries": list{"AT", "DE"}})
	p.hides("Noch nicht übernommen")
	p.set("mode", "block").shows("Noch nicht übernommen")

	security["queued"] = true
	p.call("$refresh").shows("Wird geladen …")
	p.has("wire:poll.2s")
	security["queued"], security["firewall"] = false, step{"error": "nft fehlt"}
	p.call("$refresh").shows("nft fehlt")
	security["firewall"] = nil
	p.call("$refresh").shows("Keine Länderregel aktiv")

	p.set("hideServer", true).call("saveHideServer").notice("success", "In Caddy übernommen.")
	same(t, w.apps.last("proxy PUT /api/security/hide-server"), step{"enabled": true})
	w.answer("proxy", step{"PUT /api/security/hide-server": 500})
	p.set("hideServer", false).call("saveHideServer").want("hideServer", true)
}

func TestProxySecurityBans(t *testing.T) {
	w, security, _ := guarded(t)
	p := w.page("proxy", "security")
	p.call("removeBan", "203.0.113.9", true).notice("success", "203.0.113.9 entsperrt.")
	if asked := w.asked("proxy"); !slices.Contains(asked, "/api/security/bans?exempt=1&ip=203.0.113.9") {
		t.Errorf("gefragt: %v", asked)
	}
	p.call("removeBan", "203.0.113.9", false)
	if asked := w.asked("proxy"); !slices.Contains(asked, "/api/security/bans?ip=203.0.113.9") {
		t.Errorf("gefragt: %v", asked)
	}
	w.changes()
	p.call("removeBan") // not every ban
	w.untouched()
	p.send(step{"banIp": " 203.0.113.0/24 ", "banHours": "0"}, call("addBan")).notice("success", "203.0.113.0/24 gesperrt.")
	same(t, w.apps.last("proxy POST /api/security/bans"), step{"ip": "203.0.113.0/24", "hours": 0})
	p.want("banIp", "")

	// a panel that does not know a rule neither shows nor gets it: it keeps what is not sent
	p.lacks(`id="g-repeat_hits"`, `id="g-waf_blocks"`)
	p.call("saveGuard").notice("success", "Gespeichert.")
	same(t, w.apps.last("proxy PUT /api/security/guard"), step{"enabled": true, "notify": false, "exempt": list{"203.0.113.9"}, "scan_hits": 3, "auth_fails": 10, "not_found": 30, "unknown_hosts": 5, "window_minutes": 10, "ban_hours": 24})

	w.answer("proxy", step{"POST /api/security/guard/scan": func(body map[string]any) any {
		if body["apply"] == true {
			return step{"added": 2}
		}
		return step{"matches": list{step{"ip": "198.51.100.7", "country": "FR", "reason": "auth", "detail": "40 in 10 Min.", "host": "app.example.de"}}}
	}})
	p.call("scan", false).shows("1 Adresse der letzten 24 Stunden", "198.51.100.7", "Anmeldefehler", "40 in 10 Min.", "Alle sperren", "Verwerfen")
	p.has("<details class=\"mt-4\" open")
	p.call("discardScan").hides("Alle sperren")
	p.call("scan", false).call("scan", true).notice("success", "2 Adressen gesperrt.")
	p.hides("Alle sperren")
	w.answer("proxy", step{"POST /api/security/guard/scan": step{"matches": list{}}})
	p.call("scan").shows("In den letzten 24 Stunden hätte keine weitere Adresse eine Regel ausgelöst.")

	guard := security["guard"].(step)
	guard["repeat_hits"], guard["waf_blocks"], guard["enabled"] = 30, 0, false
	security["bans_total"], security["ban_status"] = 1200, step{"error": "nft fehlt"}
	security["bans"] = list{step{"ip": "198.51.100.4", "country": "DE", "reason": "repeat", "strikes": 1, "detail": "30× /accounts/login/ in 52 s", "host": "app.example.de", "created_at": noon.UnixMilli(), "expires_at": earlier(-24 * time.Hour)},
		step{"ip": "198.51.100.23", "reason": "waf", "detail": "12 Blocks"}, step{"ip": "198.51.100.24", "reason": "neu"}}
	p = w.page("proxy", "security")
	p.shows("nft fehlt", "Automatik ausgeschaltet, 1.200 Sperren aktiv", "198.51.100.4", "Wiederholung", "30× /accounts/login/ in 52 s", "09.11. 13:00:00", "198.51.100.23", "Web-Firewall", "12 Blocks", "neu", "Die neuesten 3 von 1.200.",
		"Wiederholungen", "Dieselbe Seite oder Anmeldung immer wieder", "Von der Web-Firewall blockiert")
	p.has(`id="g-repeat_hits"`, `id="g-waf_blocks"`)
	p.send(step{"guard.rules.repeat_hits": "45", "guard.rules.waf_blocks": "10", "guard.rules.scan_hits": "", "guard.enabled": true, "guard.exempt": "10.0.0.1, 10.0.0.2"}, call("saveGuard"))
	same(t, w.apps.last("proxy PUT /api/security/guard"), step{"enabled": true, "notify": false, "exempt": list{"10.0.0.1", "10.0.0.2"}, "scan_hits": 0, "auth_fails": 10, "not_found": 30, "unknown_hosts": 5, "window_minutes": 10, "ban_hours": 24,
		"repeat_hits": 45, "waf_blocks": 10})
	p.want("guard", step{"enabled": true, "notify": false, "exempt": "10.0.0.1\n10.0.0.2", "rules": step{"scan_hits": "0", "auth_fails": "10", "not_found": "30", "unknown_hosts": "5", "window_minutes": "10", "ban_hours": "24", "repeat_hits": "45", "waf_blocks": "10"}})
}

// Before the panel has answered, the form is empty. Saved like that it would wipe all rules.
func TestProxySecurityWithoutAnswer(t *testing.T) {
	w, security, lists := guarded(t)
	w.answer("proxy", step{"/api/security": 500, "/api/blocklists": 500, "/api/stats": 500})
	p := w.page("proxy", "security")
	p.shows("PK95 Proxy antwortet nicht", "Keine Liste aktiv")
	p.hides("Zahl rechts", "Automatik")
	w.changes()
	for _, action := range []string{"saveCountries", "saveGuard", "saveHideServer"} {
		p.call(action).notice("error", "PK95 Proxy antwortet nicht")
	}
	w.untouched()
	w.answer("proxy", step{"/api/security": security, "/api/blocklists": lists})
	p.call("$refresh").shows("China", "Automatik aktiv")
	p.want("blockList", list{"CN"})
	p.call("saveGuard").notice("success", "Gespeichert.")
}

func TestProxyBlocklists(t *testing.T) {
	w, _, lists := guarded(t)
	own := step{"id": "own/1", "name": "Meine", "custom": true, "urls": list{"https://example.de/liste.txt"}, "enabled": true, "error": "HTTP 500", "fetched_at": noon.UnixMilli()}
	risky := step{"id": "tor", "name": "Tor", "warning": "Sperrt auch harmlose Besucher.", "enabled": false}
	part := step{"id": "drop", "name": "DROP", "included_by": "FireHOL Level 1", "error": "HTTP 404"}
	lists["lists"] = append(lists["lists"].(list), own, risky, part)
	p := w.page("proxy", "security")
	p.shows("Meine", "https://example.de/liste.txt", "Abruf gescheitert, die Fassung vom 08.11., 13:00 Uhr bleibt aktiv: HTTP 500", "Tor", "Sperrt auch harmlose Besucher.", "DROP", "Über die FireHOL Level 1 aktiv",
		"Abruf gescheitert: HTTP 404. Das Panel versucht es alle 30 Minuten erneut.")
	p.has(`wire:click="setBlocklist("firehol1", false)"`, "Tor einschalten?", `$wire.setBlocklist("tor", true)`, `$wire.deleteBlocklist("own/1")`, "Meine wird entfernt, die Adressen daraus sind danach nicht mehr gesperrt.")
	p.lacks("DROP löschen", `setBlocklist("drop"`)

	p.call("setBlocklist", "firehol1", false).notice("success", "Liste ausgeschaltet.")
	same(t, w.apps.last("proxy PUT /api/blocklists/firehol1"), step{"enabled": false})
	p.call("setBlocklist", "firehol1", true).notice("success", "Liste eingeschaltet.")
	w.asked("proxy")
	p.call("deleteBlocklist", "own/1").notice("success", "Gelöscht.")
	if asked := w.asked("proxy"); !slices.Contains(asked, "/api/blocklists/own%2F1") {
		t.Errorf("gefragt: %v", asked)
	}
	w.answer("proxy", step{"POST /api/blocklists": refusal{400, step{"error": "Nur HTTPS"}}})
	p.send(step{"blName": "Meine", "blUrl": "http://example.de/liste.txt"}, call("addBlocklist")).want("blName", "Meine") // refused: still there
	w.answer("proxy", step{"POST /api/blocklists": func(body map[string]any) any { return refusal{201, body} }})
	p.call("addBlocklist").notice("success", "Meine hinzugefügt.")
	same(t, w.apps.last("proxy POST /api/blocklists"), step{"name": "Meine", "url": "http://example.de/liste.txt"})
	p.want("blUrl", "")

	own["pending"], own["error"], lists["status"] = true, "", step{}
	p.call("$refresh").shows("Wird eingerichtet …", "Wird geladen …")
	p.has("wire:poll.2s")
	lists["error"] = "nft fehlt"
	p.call("$refresh").shows("nft fehlt")
}

func TestProxyErrorPages(t *testing.T) {
	w := proxyPages(t)
	groups := []string{"unavailable", "forbidden", "not_found", "other", "maintenance"}
	defaults, pages := step{}, step{}
	for _, g := range groups {
		defaults[g], pages[g] = step{"title": "Standard", "text": "Text"}, step{"title": "Eigener Titel", "text": "x", "html": ""}
	}
	const own = `<h1>Dienst nicht erreichbar</h1><script>alert("x")</script>`
	w.answer("proxy", step{"/api/error-pages": step{"defaults": defaults, "config": step{"enabled": true, "pages": pages}}, "PUT /api/error-pages": func(body map[string]any) any { return body },
		"/api/error-pages/preview/unavailable": file{own, http.Header{"Content-Type": {"text/html"}}}})
	p := w.page("proxy", "error-pages")
	p.shows("Das sehen Besucher im Browser", "Eigene Fehlerseiten anzeigen", "Dienst nicht erreichbar", "502, 503 und 504", "Eigene HTML-Seite", "Schreibe {{code}} für den Fehlercode und {{text}} für den Text.", "Kein Zugriff", "Nicht gefunden",
		"Sonstige Fehler", "Wartung", "Die Vorschau zeigt den zuletzt gespeicherten Stand.")
	p.want("pages", step{"unavailable": pages["unavailable"], "forbidden": pages["forbidden"], "not_found": pages["not_found"], "other": pages["other"], "maintenance": pages["maintenance"]})

	// an own page may hold scripts, they must not run in Core
	p.call("preview", "unavailable")
	p.has(`<iframe sandbox srcdoc="` + own)
	if strings.Contains(p.html, own) || strings.Contains(p.html, "allow-scripts") {
		t.Error("die Vorschau steht ungeschützt in der Seite")
	}
	p.call("closePreview").lacks("<iframe")
	w.asked("proxy")
	p.call("preview", "../../settings")
	if asked := w.asked("proxy"); len(asked) > 0 {
		t.Errorf("gefragt: %v", asked)
	}

	p.send(step{"pages.other.html": "<p>eigen</p>", "enabled": false}, call("resetGroup", "forbidden"), call("resetGroup", "quatsch"), call("save")).notice("success", "Gespeichert und in Caddy übernommen.")
	pages["other"], pages["forbidden"] = step{"title": "Eigener Titel", "text": "x", "html": "<p>eigen</p>"}, step{"title": "Standard", "text": "Text", "html": ""}
	same(t, w.apps.last("proxy PUT /api/error-pages"), step{"enabled": false, "pages": pages})

	w.answer("proxy", step{"/api/error-pages": 500})
	p = w.page("proxy", "error-pages")
	p.shows("PK95 Proxy antwortet nicht")
	w.changes()
	p.call("save")
	w.untouched() // the empty form would replace the pages of the panel
}
