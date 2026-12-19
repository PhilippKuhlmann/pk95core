package web

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"
)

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
		`data-tip="12:00 Uhr: 2 von 12 Prüfungen fehlgeschlagen"`, `data-tip="11:00 Uhr: 1 von 1 Prüfungen fehlgeschlagen"`, `data-tip="10:00 Uhr: alle 5 Prüfungen ok"`, `data-tip="09:00 Uhr: keine Messung"`)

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
	p.has("wire:poll.5s", `data-tip="Niederlande"`, "Minecraft auf Port 25565 wird geschlossen, laufende Verbindungen werden getrennt.", `aria-label="Minecraft aktiv"`)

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
