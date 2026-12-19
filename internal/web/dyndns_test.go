package web

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// typedSecret is typed into Core: it must reach the app and nothing else.
const typedSecret = "sentinel-Zq7xW2pLk9-secret"

// ddns is PK95 DynDNS as the pages see it. The answers are maps, so a change is there right away.
type ddns struct {
	*browser
	accounts map[int]step
	settings step
	password any // of the FRITZ!Box, nil = none
}

func ddnsProviders() list {
	str := func(key, label string, more step) step {
		f := step{"key": key, "label": label, "type": "string", "required": true}
		maps.Copy(f, more)
		return f
	}
	provider := func(id, name string, more step) step {
		p := step{"id": id, "name": name, "ip_versions": list{"ipv4", "ipv6", "both"}, "can_test": true, "max_entries": 0, "hostname_suffix": "", "help": "", "docs_url": "",
			"account_fields": list{str("token", "Token", step{"secret": true})}, "entry_fields": list{}}
		maps.Copy(p, more)
		return p
	}
	return list{
		provider("cloudflare", "Cloudflare", step{"help": "API-Token für die betroffene Zone.", "docs_url": "https://developers.cloudflare.com/api/",
			"account_fields": list{str("token", "API-Token", step{"secret": true})},
			"entry_fields": list{
				str("zone", "Zone", step{"required": false, "help": "Leer lassen, um die Zone aus dem Hostnamen zu ermitteln."}),
				step{"key": "ttl", "label": "TTL", "type": "int", "default": 0, "min": 0, "max": 86400, "help": "0 = unverändert lassen, 1 = automatisch"},
				step{"key": "proxied", "label": "Über Cloudflare leiten", "type": "select", "default": "keep",
					"options": list{step{"value": "keep", "label": "Unverändert"}, step{"value": "on", "label": "Ja"}, step{"value": "off", "label": "Nein"}}},
				step{"key": "create_missing", "label": "Eintrag anlegen, falls er fehlt", "type": "bool", "default": false}}}),
		provider("spdyn", "spDYN / SPDNS (Securepoint)", step{"can_test": false, "help": "Benutzername oder Hostname und Kennwort oder Update-Token.",
			"account_fields": list{str("username", "Benutzername", nil), str("password", "Kennwort oder Update-Token", step{"secret": true})}}),
		provider("duckdns", "DuckDNS", step{"ip_versions": list{"ipv4", "both"}, "hostname_suffix": ".duckdns.org"}),
		provider("ionos", "IONOS", step{"max_entries": 1}),
		provider("url", "Generisch (URL)", step{"can_test": false, "account_fields": list{
			step{"key": "url", "label": "Adresse", "type": "url", "secret": true, "required": true},
			step{"key": "method", "label": "Methode", "type": "select", "default": "GET", "options": list{step{"value": "GET", "label": "GET"}, step{"value": "POST"}}},
			step{"key": "body", "label": "Inhalt (POST)", "type": "text", "secret": true},
			step{"key": "success_pattern", "label": "Erfolg, wenn die Antwort passt", "type": "regex", "placeholder": "^(good|nochg)"}}}),
	}
}

func ddnsAccount(id int, name, provider string, more step) step {
	a := step{"id": id, "name": name, "provider": provider, "config": step{}, "secrets": step{"token": step{"set": true}}, "state": "ok", "state_message": "", "entries": 1}
	maps.Copy(a, more)
	return a
}

func ddnsEntry(id int, host string, account int, provider string, more step) step {
	e := step{"id": id, "hostname": host, "account_id": account, "provider": provider, "ip_version": "ipv4", "ipv6_mode": "", "ipv6_iid": "", "options": step{}, "enabled": true,
		"state": "ok", "block_reason": "", "last_error": "", "target": step{"ipv4": "203.0.113.10", "ipv6": ""}, "last_update_at": noon.Add(-5 * time.Minute).UnixMilli(), "next_attempt_at": 0}
	maps.Copy(e, more)
	return e
}

func ddnsHistory(from, to int) list {
	var rows list
	for i := from; i >= to; i-- {
		r := step{"id": i, "at": noon.Add(time.Duration(i-60) * time.Minute).UnixMilli(), "kind": "update", "hostname": "home.example.com", "provider": "cloudflare", "family": "ipv4",
			"old_ip": "203.0.113.9", "new_ip": "203.0.113.10", "trigger": "change", "result": "ok", "code": "good", "message": "Aktualisiert."}
		switch {
		case i%10 == 0:
			maps.Copy(r, step{"kind": "ip_change", "hostname": "", "provider": "", "trigger": "", "code": "", "message": ""})
		case i == 59:
			maps.Copy(r, step{"result": "error", "code": "http_500", "message": "Der Anbieter antwortet mit einem Fehler."})
		}
		rows = append(rows, r)
	}
	return rows
}

// ddnsPages installs PK95 DynDNS with its pages.
func ddnsPages(t *testing.T) *ddns {
	prefix, host := "2001:db8:1234:5600::/64", "2001:db8:1234:5600:be24:11ff:fe00:1"
	w := &ddns{
		accounts: map[int]step{
			1: ddnsAccount(1, "Cloudflare privat", "cloudflare", nil),
			2: ddnsAccount(2, "spDYN", "spdyn", step{"config": step{"username": "nas.example.com"}, "secrets": step{"password": step{"set": true}}, "state": "auth_failed",
				"state_message": "Der Anbieter hat die Anmeldung abgelehnt (badauth)."}),
		},
		settings: step{"check_interval_minutes": 5, "force_update_days": 7, "max_updates_per_day": 48, "dns_verify": false, "history_days": 90, "ipv4_sources": list{"http"}, "ipv6_sources": list{"interface", "http"},
			"ipv4_services": list{"https://api.ipify.org", "https://ipv4.icanhazip.com"}, "ipv6_services": list{"https://api6.ipify.org"}, "ipv6_interface": "",
			"fritzbox": step{"url": "http://fritz.box:49000", "mode": "igd", "username": "", "password": step{"set": false}}},
	}
	home := ddnsEntry(3, "home.example.com", 1, "cloudflare", step{"ip_version": "both", "ipv6_mode": "prefix", "ipv6_iid": "::211:32ff:fe12:3456",
		"target": step{"ipv4": "203.0.113.10", "ipv6": "2001:db8:1234:5600:211:32ff:fe12:3456"}, "options": step{"zone": "", "ttl": 0, "proxied": "keep", "create_missing": false}})
	nas := ddnsEntry(4, "nas.example.com", 2, "spdyn", step{"state": "blocked", "block_reason": "badauth", "last_error": "badauth"})
	save := func(body map[string]any) any { return body }
	answers := step{
		"/api/providers": ddnsProviders(),
		"/api/status": step{"scheduler": step{"state": "running", "last_check_at": noon.Add(-time.Minute).UnixMilli(), "next_check_at": noon.Add(4 * time.Minute).UnixMilli()},
			"ip": step{"ipv4": step{"address": "203.0.113.10", "source": "http:api.ipify.org", "since": noon.Add(-2 * time.Hour).UnixMilli(), "state": "ok", "error": ""},
				"ipv6": step{"address": host, "prefix": prefix, "source": "interface:eth0", "since": 0, "state": "unconfirmed", "error": "Noch nicht bestätigt."}},
			"entries": step{"total": 2, "ok": 1, "pending": 0, "retrying": 0, "blocked": 1, "disabled": 0},
			"warnings": list{step{"level": "critical", "code": "auth_failed", "message": "Konto „spDYN“: Anmeldung abgelehnt."},
				step{"level": "warning", "code": "cgnat", "message": "Der Anschluss hat keine öffentliche IPv4-Adresse (CGNAT/DS-Lite)."}}},
		"POST /api/ip/detect": step{
			"ipv4": step{"sources": list{step{"id": "http:api.ipify.org", "address": "203.0.113.10", "code": "ok", "ms": 112}, step{"id": "http:ipv4.icanhazip.com", "address": "", "code": "timeout", "ms": 5000}}},
			"ipv6": step{"sources": list{step{"id": "fritzbox", "address": "", "code": "http_500", "ms": 3}}}},
		"/api/interfaces": step{"default_ipv6_interface": "eth0", "preview": "2001:db8:1234:5600:211:32ff:fe12:3456", "interfaces": list{step{"name": "eth0", "ipv6": list{
			step{"address": host, "prefix_len": 64, "flags": list{"stable"}, "usable": true},
			step{"address": "2001:db8:1234:5600:9d3a:1c2b:4e5f:6a7b", "prefix_len": 64, "flags": list{"temporary"}, "usable": false}}}}},
		"/api/accounts": list{w.accounts[1], w.accounts[2]}, "POST /api/accounts": save,
		"/api/accounts/1": w.accounts[1], "/api/accounts/2": w.accounts[2], "PUT /api/accounts/1": save, "PUT /api/accounts/2": save,
		"DELETE /api/accounts/1": refusal{409, step{"error": "Das Konto wird von 1 Einträgen verwendet."}}, "DELETE /api/accounts/2": nothing,
		"POST /api/accounts/1/test": step{"ok": true, "message": "Token gültig, 3 Zonen sichtbar."},
		"POST /api/accounts/2/test": step{"ok": nil, "message": "Dieser Anbieter kann Zugangsdaten nur mit einer Aktualisierung prüfen."},
		"/api/entries":              list{home, nas}, "POST /api/entries": save, "/api/entries/3": home, "/api/entries/4": nas, "PUT /api/entries/3": save, "DELETE /api/entries/4": nothing,
		"POST /api/entries/3/update": step{"queued": true}, "POST /api/entries/4/reset": nas,
		"POST /api/entries/4/update": refusal{409, step{"error": "Der Eintrag ist angehalten. Bitte erst die Sperre zurücksetzen."}},
		"/api/history":               step{"items": ddnsHistory(60, 11), "next_before": 11}, "DELETE /api/history": nothing,
		"/api/settings": w.settings, "POST /api/settings/fritzbox/test": step{"ok": true, "ipv4": "203.0.113.10", "ipv6_prefix": "2001:db8:1234:5600::/56", "message": ""},
		"PUT /api/settings": func(body map[string]any) any {
			if box, ok := body["fritzbox"].(map[string]any); ok {
				box = maps.Clone(box)
				if v, there := box["password"]; there {
					w.password = v
				}
				box["password"] = step{"set": w.password != nil}
				body = step{"fritzbox": box}
			}
			maps.Copy(w.settings, body)
			return w.settings
		},
	}
	w.browser = withPages(t, "dyndns", "1.0.0", answers, "overview Übersicht", "entries Einträge", "accounts Konten", "history Verlauf", "settings Einstellungen")
	w.now = noon
	return w
}

// want compares a field of the page.
func (p *screen) want(field string, value any) {
	p.b.t.Helper()
	var s struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(p.snapshot), &s); err != nil {
		p.b.t.Fatal(err)
	}
	var v any = s.Data
	for _, key := range strings.Split(field, ".") {
		if pair, ok := v.([]any); ok && len(pair) == 2 { // a list or an object with its mark
			v = pair[0]
		}
		m, _ := v.(map[string]any)
		v = m[key]
	}
	if pair, ok := v.([]any); ok && len(pair) == 2 {
		if mark, ok := pair[1].(map[string]any); ok && mark["s"] != nil {
			v = pair[0]
		}
	}
	a, _ := json.Marshal(v)
	if b, _ := json.Marshal(value); string(a) != string(b) {
		p.b.t.Errorf("%s: %s statt %s", field, a, b)
	}
}

func TestDyndnsOverview(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "overview")
	p.shows("Adressen jetzt ermitteln", "Konto „spDYN“: Anmeldung abgelehnt.", "Zu den Konten", "Der Anschluss hat keine öffentliche IPv4-Adresse (CGNAT/DS-Lite).",
		"Öffentliche IPv4", "Erkannt", "203.0.113.10", "Quelle: Webdienst api.ipify.org", "Unverändert seit vor 2 Stunden", "IPv6", "Wird bestätigt", "2001:db8:1234:5600:be24:11ff:fe00:1",
		"Präfix 2001:db8:1234:5600::/64", "Schnittstelle eth0", "Noch nicht bestätigt.", "1 von 2 aktuell", "1 Angehalten", "Zuletzt geprüft: vor 1 Minute", "Nächste Prüfung in 4 Minuten",
		"Letzte Änderungen", "IP-Wechsel", "203.0.113.9 → 203.0.113.10", "home.example.com", "Der Anbieter antwortet mit einem Fehler.", "Fehler")
	p.has("wire:poll.30s", `"/apps/dyndns/entries?state=blocked"`, `data-warning="cgnat"`)
	if !slices.Contains(w.asked("dyndns"), "/api/history?limit=8") {
		t.Error("mehr als die letzten acht Änderungen")
	}
	p.hides("Antworten der Quellen")
	p.call("detect").shows("Antworten der Quellen", "Webdienst api.ipify.org", "In Ordnung", "112 ms", "Webdienst ipv4.icanhazip.com", "–", "Keine Antwort", "5000 ms", "IPv6", "FRITZ!Box", "HTTP 500")
	p.call("closeDetect").hides("Antworten der Quellen")

	w.answer("dyndns", step{"/api/status": 500})
	p.call("$refresh").shows("PK95 DynDNS antwortet nicht")
	p.hides("Adressen jetzt ermitteln", "Letzte Änderungen")
}

func TestDyndnsAccounts(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "accounts")
	p.shows("Konto anlegen", "Cloudflare privat", "In Ordnung", "Verbindung testen", "spDYN", "spDYN / SPDNS (Securepoint)", "Anmeldung abgelehnt", "Der Anbieter hat die Anmeldung abgelehnt (badauth).")
	p.has(`wire:click="test(1, "Cloudflare privat")"`, "Es wird noch von einem Eintrag verwendet.")
	if strings.Contains(p.html, `wire:click="test(2`) {
		t.Error("der Anbieter kann nicht prüfen")
	}
	p.call("test", 1, "Cloudflare privat").shows("Verbindung „Cloudflare privat“: in Ordnung", "Token gültig, 3 Zonen sichtbar.")
	p.call("test", 2, "spDYN").shows("Verbindung „spDYN“: nicht prüfbar")
	p.call("closeTest").hides("nicht prüfbar")

	p.call("deleteAccount", 1, "Cloudflare privat").notice("error", "Das Konto wird von 1 Einträgen verwendet.")
	p.call("deleteAccount", 2, "spDYN").notice("success", "Konto „spDYN“ gelöscht.")
	w.answer("dyndns", step{"/api/accounts": list{}})
	p.call("$refresh").shows("Konto anlegen", "Noch keine Konten.")
}

func TestDyndnsAccountFormFollowsTheProvider(t *testing.T) {
	w := ddnsPages(t)
	w.answer("dyndns", step{"POST /api/accounts": func(body map[string]any) any {
		if body["config"].(step)["username"] == "" {
			return invalid(step{"config.username": "Bitte ausfüllen.", "secrets.password": "Bitte ausfüllen."})
		}
		return body
	}})
	p := w.page("dyndns", "accounts").call("create")
	p.want("form", step{"name": "", "provider": "cloudflare", "config": list{step{}, step{"s": "arr"}}})
	p.shows("Konto anlegen", "API-Token für die betroffene Zone.", "Anleitung des Anbieters", "API-Token *")
	p.has(`wire:submit="save(secrets())"`, `data-secret="token"`)
	p.hides("Gespeicherten Wert behalten")

	p.set("form.provider", "spdyn").want("form.config", step{"username": ""})
	p.has(`data-secret="password"`)
	if strings.Contains(p.html, `data-secret="token"`) {
		t.Error("Feld eines anderen Anbieters")
	}
	// nothing typed: the app names the missing fields
	p.set("form.name", " spDYN Büro ").call("save", step{}).refuses("form.config.username", "form.secrets.password")
	p.notice("error", "Bitte Eingaben prüfen.")
	// only the secret fields of the provider go on, and only typed ones
	p.set("form.config.username", "buero.example.com").call("save", step{"password": typedSecret, "token": "kein Feld", "empty": ""}).refuses()
	p.notice("success", "Konto „spDYN Büro“ angelegt.")
	p.want("editing", "")
	same(t, w.apps.last("dyndns POST /api/accounts"), step{"name": "spDYN Büro", "provider": "spdyn", "config": step{"username": "buero.example.com"}, "secrets": step{"password": typedSecret}})
}

func TestDyndnsAccountChangesOnlyWhatWasAsked(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "accounts").call("edit", 1)
	p.shows("Konto „Cloudflare privat“", "Lässt sich nicht ändern.", "gesetzt", "Ändern", "Geänderte Zugangsdaten heben eine Sperre")
	p.hides("Entfernen") // it is required
	if strings.Contains(p.html, `data-secret="token"`) {
		t.Error("das Eingabefeld ist schon offen")
	}
	p.set("form.name", "Cloudflare Haus").call("save", step{}).notice("success", "Konto „Cloudflare Haus“ gespeichert.")
	// the app would take a config as new credentials
	same(t, w.apps.last("dyndns PUT /api/accounts/1"), step{"name": "Cloudflare Haus", "secrets": step{}})

	p.call("edit", 1).call("changeSecret", "token").shows("Gespeicherten Wert behalten")
	p.has(`data-secret-state="input"`, `data-secret="token"`, `placeholder="Neuer Wert"`)
	p.call("keepSecret", "token").has(`data-secret-state="set"`)
	p.call("changeSecret", "token").call("save", step{"token": typedSecret})
	same(t, w.apps.last("dyndns PUT /api/accounts/1")["secrets"], step{"token": typedSecret})

	// clearing a required one or one the app does not have does nothing
	p.call("edit", 1).call("clearSecret", "token").call("changeSecret", "fremd").want("secrets", step{"token": "cleared"})
	p.call("save", list{"kaputt"})
	same(t, w.apps.last("dyndns PUT /api/accounts/1"), step{"name": "Cloudflare privat", "secrets": step{}})

	p.call("edit", 2).set("form.config.username", "nas2.example.com").call("save", step{})
	same(t, w.apps.last("dyndns PUT /api/accounts/2"), step{"name": "spDYN", "config": step{"username": "nas2.example.com"}, "secrets": step{}})
}

func TestDyndnsOptionalSecretCanBeCleared(t *testing.T) {
	w := ddnsPages(t)
	w.answer("dyndns", step{"PUT /api/accounts/5": step{}, "/api/accounts/5": ddnsAccount(5, "Router-URL", "url", step{"config": step{"method": "POST"},
		"secrets": step{"url": step{"set": true}, "body": step{"set": true}}})})
	p := w.page("dyndns", "accounts").call("edit", 5)
	p.want("form.config", step{"method": "POST", "success_pattern": ""})
	p.has(`data-field-type="regex"`, `placeholder="^(good|nochg)"`, `wire:click="clearSecret("body")"`, `<option value="POST">POST</option>`)
	if strings.Contains(p.html, "clearSecret(&#34;url") {
		t.Error("ein Pflichtfeld lässt sich entfernen")
	}
	p.call("clearSecret", "body").shows("Wird beim Speichern entfernt.", "Rückgängig")
	p.set("form.config.success_pattern", " ^good ").call("save", step{})
	same(t, w.apps.last("dyndns PUT /api/accounts/5"), step{"name": "Router-URL", "secrets": step{"body": nil}, "config": step{"method": "POST", "success_pattern": "^good"}})
}

// A secret typed into Core reaches the app and nothing else: not the state of the page, not its markup, not the
// database and not the pages opened later.
func TestDyndnsSecretsNeverStay(t *testing.T) {
	w := ddnsPages(t)
	clean := func(what, text string) {
		t.Helper()
		if strings.Contains(text, typedSecret) {
			t.Errorf("das Kennwort steht in %s", what)
		}
	}
	w.answer("dyndns", step{"PUT /api/accounts/1": invalid(step{"name": "Bitte einen Namen mit 1 bis 60 Zeichen."})})
	p := w.page("dyndns", "accounts").call("edit", 1).call("changeSecret", "token")
	// a save that fails keeps the form open: the value stays only in the input of the browser
	p.set("form.name", "").call("save", step{"token": typedSecret}).refuses("form.name")
	p.has(`data-secret="token"`, "wire:ignore")
	s := w.page("dyndns", "settings").send(step{"s.fritzbox.mode": "tr064", "s.fritzbox.username": "dyndns"}).call("save", "fritzbox", step{"password": typedSecret})
	if w.password != typedSecret || w.apps.last("dyndns PUT /api/accounts/1")["secrets"].(step)["token"] != typedSecret {
		t.Fatal("das Kennwort kam nicht an")
	}
	for _, page := range []*screen{p, s, w.page("dyndns", "accounts"), w.page("dyndns", "settings")} {
		clean("der Seite", page.html+page.snapshot+fmt.Sprint(page.effects))
	}
	rows, err := w.server.store.DB.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		rows.Scan(&name)
		tables = append(tables, name)
	}
	rows.Close()
	for _, name := range tables {
		lines, err := w.server.store.DB.Query(`SELECT * FROM "` + name + `"`)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := lines.Columns()
		for lines.Next() {
			values := make([]any, len(columns))
			for i := range values {
				values[i] = new(any)
			}
			lines.Scan(values...)
			for _, v := range values {
				clean("Tabelle "+name, fmt.Sprintf("%s", *v.(*any)))
			}
		}
		lines.Close()
	}
}

func TestDyndnsEntries(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "entries")
	p.shows("Eintrag anlegen", "Alle", "Aktuell", "Alle Konten", "home.example.com", "Cloudflare privat · IPv4 und IPv6, Präfix + Interface-ID", "203.0.113.10 · 2001:db8:1234:5600:211:32ff:fe12:3456",
		"vor 5 Minuten", "nas.example.com", "spDYN · Nur IPv4", "Angehalten", "Der Anbieter hat die Zugangsdaten abgelehnt.", "badauth", "Sperre zurücksetzen")
	p.has("wire:poll.30s", `data-segments="chips"`, `wire:target="state, account"`, `wire:click="updateNow(3, "home.example.com")"`, `"/apps/dyndns/history?eintrag=3"`)
	w.asked("dyndns")
	p.send(step{"state": "blocked", "account": "2"})
	if asked := w.asked("dyndns"); !slices.Contains(asked, "/api/entries?account_id=2&state=blocked") {
		t.Errorf("gefragt: %v", asked)
	}
	w.answer("dyndns", step{"/api/entries": list{}})
	p.call("$refresh").shows("Keine Einträge mit diesem Filter.")
	p.send(step{"state": "", "account": ""}).shows("Noch keine Einträge.")

	p.call("updateNow", 3, "home.example.com").notice("success", "home.example.com wird jetzt aktualisiert.")
	p.call("updateNow", 4, "nas.example.com").notice("error", "Der Eintrag ist angehalten. Bitte erst die Sperre zurücksetzen.")
	p.call("unblock", 4, "nas.example.com").notice("success", "Sperre von nas.example.com zurückgesetzt. Der Eintrag wird jetzt aktualisiert.")
	p.call("deleteEntry", 4, "nas.example.com").notice("success", "Eintrag nas.example.com gelöscht.")

	w.answer("dyndns", step{"/api/accounts": list{}})
	p.call("$refresh").shows("Noch kein Konto", "Zu den Konten")
	p.hides("Eintrag anlegen")

	if q := w.open("/apps/dyndns/entries?state=kaputt&konto=2", "dyndns.entries"); !strings.Contains(q.snapshot, `"state":""`) || !strings.Contains(q.snapshot, `"account":"2"`) {
		t.Errorf("Filter aus der Adresse: %s", q.snapshot)
	}
}

func TestDyndnsNewEntry(t *testing.T) {
	w := ddnsPages(t)
	w.answer("dyndns", step{"POST /api/entries": func(body map[string]any) any {
		if o := body["options"].(step); o["zone"] == "falsch" {
			return invalid(step{"options.zone": "Diese Zone gibt es im Konto nicht.", "options.ttl": "Ganze Zahl erwartet."})
		}
		return body
	}})
	p := w.page("dyndns", "entries").call("create")
	p.shows("Eintrag anlegen", "Der vollständige Name, z. B. home.example.com.", "Cloudflare privat (Cloudflare)", "Anbieter: Cloudflare", "Nur IPv4", "Nur IPv6", "Zone", "0 = unverändert lassen, 1 = automatisch",
		"Über Cloudflare leiten", "Unverändert", "Eintrag anlegen, falls er fehlt", "Eintrag aktiv")
	p.has(`type="number"`, `max="86400"`)
	p.hides("Interface-ID des Geräts")
	if strings.Contains(p.html, "wire:poll") {
		t.Error("die Seite lädt neu, während das Formular offen ist")
	}
	p.want("form.options", step{"zone": "", "ttl": "0", "proxied": "keep", "create_missing": false})

	p.send(step{"form.hostname": "Kamera.Example.com.", "form.ip_version": "both"}).shows("Präfix + Interface-ID (Gerät hinter dem Router)")
	p.set("form.ipv6_mode", "prefix").shows("Interface-ID des Geräts")
	p.hides("Vorschau")
	// half typed, the app refuses it: no address yet
	whole := w.apps.answers["dyndns /api/interfaces"]
	w.answer("dyndns", step{"/api/interfaces": invalid(step{"iid": "Ungültige Interface-ID."})})
	p.set("form.ipv6_iid", "::zz").shows("Keine Vorschau")
	p.refuses()
	w.answer("dyndns", step{"/api/interfaces": whole})
	w.asked("dyndns")
	p.set("form.ipv6_iid", " ::211:32ff:fe12:3456 ").shows("Mit dem aktuellen Präfix: 2001:db8:1234:5600:211:32ff:fe12:3456")
	if asked := w.asked("dyndns"); !slices.Contains(asked, "/api/interfaces?iid=%3A%3A211%3A32ff%3Afe12%3A3456") {
		t.Errorf("gefragt: %v", asked)
	}

	p.send(step{"form.options.zone": "falsch", "form.options.ttl": "abc"}).call("save").refuses("form.options.zone", "form.options.ttl")
	same(t, w.apps.last("dyndns POST /api/entries")["options"], step{"zone": "falsch", "ttl": "abc", "proxied": "keep", "create_missing": false})
	p.send(step{"form.options.zone": "example.com", "form.options.ttl": "300", "form.options.create_missing": true}).call("save").refuses()
	p.notice("success", "Eintrag kamera.example.com angelegt. Er wird in Kürze aktualisiert.")
	p.want("editing", "")
	same(t, w.apps.last("dyndns POST /api/entries"), step{"hostname": "kamera.example.com", "account_id": 1, "ip_version": "both", "ipv6_mode": "prefix", "ipv6_iid": "::211:32ff:fe12:3456",
		"options": step{"zone": "example.com", "ttl": 300, "proxied": "keep", "create_missing": true}, "enabled": true})
}

func TestDyndnsEntryFollowsItsAccount(t *testing.T) {
	w := ddnsPages(t)
	w.answer("dyndns", step{"/api/accounts": list{w.accounts[1], ddnsAccount(6, "Duck", "duckdns", nil)}})
	p := w.page("dyndns", "entries").call("edit", 3)
	p.want("form.options.ttl", "0")
	p.shows("Eintrag home.example.com")
	// DuckDNS: IPv4 or both, no options, all names end with .duckdns.org
	p.send(step{"form.ip_version": "ipv6", "form.account_id": "6"}).want("form.ip_version", "ipv4")
	p.want("form.options", step{})
	p.has(`data-hostname-suffix=".duckdns.org"`, `<option value="both">`)
	p.shows("Nur der Name vor .duckdns.org.")
	p.hides("Über Cloudflare leiten", "Nur IPv6")
	p.set("form.hostname", "Home").call("save").notice("success", "Eintrag home.duckdns.org gespeichert.")
	same(t, w.apps.last("dyndns PUT /api/entries/3"), step{"hostname": "home.duckdns.org", "account_id": 6, "ip_version": "ipv4", "options": step{}, "enabled": true})

	w.answer("dyndns", step{"/api/entries/3": ddnsEntry(3, "home.duckdns.org", 6, "duckdns", nil)})
	p.call("edit", 3).want("form.hostname", "home")
	p.shows("Eintrag home.duckdns.org")
	p.set("form.account_id", "1").want("form.hostname", "home.duckdns.org")
	if strings.Contains(p.html, "data-hostname-suffix") {
		t.Error("die Endung bleibt")
	}
}

func TestDyndnsAccountIsFull(t *testing.T) {
	w := ddnsPages(t)
	w.answer("dyndns", step{"/api/accounts": list{ddnsAccount(7, "IONOS", "ionos", nil), w.accounts[1]}, "/api/entries/8": ddnsEntry(8, "shop.example.com", 7, "ionos", nil)})
	p := w.page("dyndns", "entries").call("create")
	p.want("form.account_id", "1") // the first with room
	p.has(`<option value="7" disabled>`)
	p.shows("IONOS (IONOS) – kein weiterer Eintrag möglich")
	p.set("form.account_id", "7").shows("Mit einem IONOS-Konto ist nur ein Eintrag möglich. Bitte ein anderes Konto wählen oder ein eigenes anlegen.")
	// its own entry can still be changed
	p.call("edit", 8).hides("nur ein Eintrag", "kein weiterer Eintrag")
}

func TestDyndnsHistory(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "history")
	rows := func(n int) {
		t.Helper()
		if have := strings.Count(p.html, "data-history-row="); have != n {
			t.Errorf("%d Zeilen statt %d", have, n)
		}
	}
	rows(50)
	p.shows("Aktualisieren", "Verlauf löschen", "Alle Ergebnisse", "Alle Einträge", "IP-Wechsel", "203.0.113.9 → 203.0.113.10", "Aktualisierung", "home.example.com", "IPv4 · Cloudflare · IP geändert",
		"Fehler", "http_500", "Der Anbieter antwortet mit einem Fehler.", "Ältere laden")
	p.has(`wire:target="kind, result, entry, resetFilters, reload"`)
	w.asked("dyndns")
	w.answer("dyndns", step{"/api/history": step{"items": ddnsHistory(10, 1), "next_before": 0}})
	p.call("more").hides("Ältere laden")
	rows(60)
	if asked := w.asked("dyndns"); !slices.Contains(asked, "/api/history?before=11&limit=50") {
		t.Errorf("gefragt: %v", asked)
	}
	p.call("more")
	rows(60)
	p.set("kind", "ip_change").shows("Filter zurücksetzen")
	rows(10)
	p.set("result", "error")
	if asked := w.asked("dyndns"); !slices.Contains(asked, "/api/history?kind=ip_change&limit=50&result=error") {
		t.Errorf("gefragt: %v", asked)
	}
	p.call("resetFilters").hides("Filter zurücksetzen")

	p.call("clear").notice("success", "Verlauf gelöscht.")
	p.shows("Der Verlauf ist leer.")
	p.hides("Verlauf löschen")
	w.answer("dyndns", step{"/api/history": 500})
	p.call("reload").shows("PK95 DynDNS antwortet nicht")
	p.hides("Der Verlauf ist leer.")

	w.open("/apps/dyndns/history?eintrag=3", "dyndns.history").want("entry", "3")
	if asked := w.asked("dyndns"); !slices.Contains(asked, "/api/history?entry_id=3&limit=50") {
		t.Errorf("gefragt: %v", asked)
	}
	q := w.open("/apps/dyndns/history?eintrag=x&art=kaputt", "dyndns.history")
	q.want("entry", "")
	q.want("kind", "")
}

func TestDyndnsSettingsSaveTheirSection(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "settings")
	p.want("s.check_interval_minutes", "5")
	p.want("s.ipv4_services", "https://api.ipify.org\nhttps://ipv4.icanhazip.com")
	p.shows("Prüfung", "FRITZ!Box", "UPnP braucht in der FRITZ!Box", "IPv4", "1. Webdienste", "FRITZ!Box", "IPv6", "1. Netzwerkschnittstelle des LXC", "2. Webdienste", "FRITZ!Box (nur Präfix)",
		"Automatisch (Standardroute: eth0)", "2001:db8:1234:5600:be24:11ff:fe00:1/64", "(nicht genutzt: temporär)")

	wrong := "https://api.ipify.org\n http://unsicher.example.com \n"
	p.send(step{"s.check_interval_minutes": "10", "s.dns_verify": true, "s.ipv4_services": wrong}).call("save", "check").refuses()
	p.notice("success", "Prüfung gespeichert.")
	same(t, w.apps.last("dyndns PUT /api/settings"), step{"check_interval_minutes": 10, "force_update_days": 7, "max_updates_per_day": 48, "history_days": 90, "dns_verify": true})
	p.want("s.ipv4_services", wrong) // what is not saved yet stays

	answer := w.apps.answers["dyndns PUT /api/settings"]
	w.answer("dyndns", step{"PUT /api/settings": invalid(step{"ipv4_services.1": "Nur https-Adressen."})})
	p.call("save", "ipv4").refuses("s.ipv4_services")
	same(t, w.apps.last("dyndns PUT /api/settings"), step{"ipv4_sources": list{"http"}, "ipv4_services": list{"https://api.ipify.org", "http://unsicher.example.com"}})
	w.answer("dyndns", step{"PUT /api/settings": invalid(step{"check_interval_minutes": "Bitte 1 bis 60 Minuten."})})
	p.set("s.check_interval_minutes", "viel").call("save", "check").refuses("s.ipv4_services", "s.check_interval_minutes")
	if v := w.apps.last("dyndns PUT /api/settings")["check_interval_minutes"]; v != "viel" {
		t.Errorf("gesendet: %v", v)
	}
	w.answer("dyndns", step{"PUT /api/settings": answer})
	p.set("s.ipv6_interface", "wg0").shows("wg0 (nicht gefunden)", "Diese Schnittstelle hat keine globale IPv6-Adresse.")
	p.call("save", "ipv6").notice("success", "IPv6-Einstellungen gespeichert.")
	same(t, w.apps.last("dyndns PUT /api/settings"), step{"ipv6_sources": list{"interface", "http"}, "ipv6_services": list{"https://api6.ipify.org"}, "ipv6_interface": "wg0"})
}

func TestDyndnsSettingsWaitForTheApp(t *testing.T) {
	w := ddnsPages(t)
	w.answer("dyndns", step{"/api/settings": 500})
	p := w.page("dyndns", "settings")
	p.shows("PK95 DynDNS antwortet nicht", "Erneut versuchen")
	if p.call("save", "check"); w.apps.last("dyndns PUT /api/settings") != nil {
		t.Error("ohne geladene Werte gespeichert")
	}
	w.answer("dyndns", step{"/api/settings": w.settings})
	p.call("retry").shows("Prüfung")
	p.hides("antwortet nicht")
}

func TestDyndnsSourcesAreSwitchedAndOrdered(t *testing.T) {
	p := ddnsPages(t).page("dyndns", "settings")
	p.call("toggleSource", "ipv4", "fritzbox").want("s.ipv4_sources", list{"http", "fritzbox"})
	p.call("moveSource", "ipv4", "fritzbox", -1).want("s.ipv4_sources", list{"fritzbox", "http"})
	p.call("moveSource", "ipv4", "fritzbox", -1).call("toggleSource", "ipv4", "unsinn").call("moveSource", "ipv9", "http", 1).want("s.ipv4_sources", list{"fritzbox", "http"})
	p.call("moveSource", "ipv4", "fritzbox", 1).want("s.ipv4_sources", list{"http", "fritzbox"})
	p.call("toggleSource", "ipv6", "interface").call("toggleSource", "ipv6", "http").want("s.ipv6_sources", list{})
	p.call("save", "ipv6")
	same(t, p.b.apps.last("dyndns PUT /api/settings")["ipv6_sources"], list{})
	p.call("save", "ipv4").notice("success", "IPv4-Quellen gespeichert.")
}

func TestDyndnsFritzBoxPassword(t *testing.T) {
	w := ddnsPages(t)
	p := w.page("dyndns", "settings").call("testFritzbox")
	p.shows("Die FRITZ!Box antwortet. IPv4 203.0.113.10 · IPv6-Präfix 2001:db8:1234:5600::/56")
	p.set("s.fritzbox.mode", "tr064").has(`data-secret="password"`, `wire:submit="save('fritzbox', secrets())"`)
	p.set("s.fritzbox.username", " dyndns ").call("save", "fritzbox", step{"password": "geheim-1"}).refuses()
	p.notice("success", "FRITZ!Box gespeichert.")
	p.has(`data-secret-state="set"`)
	box := step{"url": "http://fritz.box:49000", "mode": "tr064", "username": "dyndns", "password": "geheim-1"}
	same(t, w.apps.last("dyndns PUT /api/settings"), step{"fritzbox": box})

	delete(box, "password") // untouched = unchanged
	p.call("save", "fritzbox", step{})
	same(t, w.apps.last("dyndns PUT /api/settings"), step{"fritzbox": box})
	p.call("changePassword").shows("Gespeicherten Wert behalten")
	p.call("keepPassword").call("clearPassword").shows("Wird beim Speichern entfernt.")
	box["password"] = nil
	p.call("save", "fritzbox", step{}).has(`data-secret-state="input"`)
	same(t, w.apps.last("dyndns PUT /api/settings"), step{"fritzbox": box})

	w.answer("dyndns", step{"POST /api/settings/fritzbox/test": step{"ok": false, "message": "Die FRITZ!Box lehnt die Anmeldung ab."}})
	p.call("testFritzbox").shows("Die FRITZ!Box lehnt die Anmeldung ab.")
	p.hides("Die FRITZ!Box antwortet.")
}
