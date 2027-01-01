package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// hostPages adds what only the page of the hosts asks for.
func hostPages(t *testing.T) *proxyApp {
	w := proxyPages(t)
	w.hosts[1]["enabled"] = false
	w.answer("proxy", step{
		"/api/hosts/checks": list{step{"host_id": 1, "upstream_known": true, "upstream_up": false, "upstream_error": "Verbindung abgelehnt",
			"domains": list{step{"domain": "app.example.de", "status": "ok", "not_after": noon.Add(40 * 24 * time.Hour).Unix(), "issuer": "Let's Encrypt"}}}},
		"/api/access-lists": list{step{"id": 1, "name": "Intern", "users": list{}}, step{"id": 2, "name": "Familie", "users": list{step{"username": "anna"}}}},
		"POST /api/hosts": func(body map[string]any) any {
			if len(body["domains"].([]any)) == 0 {
				return refusal{400, step{"error": "Mindestens eine Domain angeben"}}
			}
			return refusal{201, step{"id": 3}}
		},
	})
	return w
}

// more adds a host.
func (w *proxyApp) more(id int, domains list, fields step) step {
	h := proxyHost(id, domains, fields)
	w.hosts = append(w.hosts, h)
	w.refresh()
	return h
}

func TestProxyHostsAreCardsAndATable(t *testing.T) {
	w := hostPages(t)
	w.hosts[0]["notes"], w.hosts[0]["access_list_id"], w.hosts[0]["tls_bsi"] = "Für alle", 1, true
	w.more(3, list{"status.example.de"}, step{"kind": "status", "status_hosts": list{1}, "enabled": true, "hsts": false, "maintenance": true, "maintenance_bypass": true})
	w.more(4, list{"weg.example.de"}, step{"kind": "dead", "allow_http": true, "tls_min": "1.3"})
	p := w.page("proxy", "hosts")
	p.shows("4 Hosts · 2 aktiv", "Host hinzufügen", "Alle (4)", "Reverse Proxy (1)", "Weiterleitung (1)", "404-Host (1)", "Statusseite (1)", "Aufrufe pro Tag: braucht PK95 Proxy 1.4.0",
		"app.example.de", "Für alle", "http://10.0.0.5:8080", "Verbindung abgelehnt", "gültig", "bis "+noon.AddDate(0, 0, 40).Format("02.01.2006"), "Intern, Angriffsfilter, HSTS, BSI",
		"alt.example.de", "Weiterleitung", "https://www.example.de", "Status 302, Pfad bleibt erhalten", "Deaktiviert",
		"status.example.de", "Wartung, intern erreichbar", "Statusseite", "1 Dienst öffentlich sichtbar", "Wird geprüft …", "Öffentlich",
		"weg.example.de", "404-Host", "Antwortet mit 404", "HSTS, TLS 1.3, HTTP erlaubt")
	// one markup for both: a table, and a card per host on a small screen with a label for each value
	p.has("wire:poll.20s", "pk-table--stack", `aria-label="Wartung starten"`, `aria-label="app.example.de bearbeiten"`, `aria-label="app.example.de löschen"`,
		`title: "app.example.de löschen?"`, "$wire.delete(1)", "ausgestellt von Let's Encrypt", "pk-table--even")
	for _, label := range []string{"Ziel", "Zertifikat", "Aufrufe", "Zugriff"} {
		if !strings.Contains(p.html, `<td data-label="`+label+`"`) {
			t.Errorf("auf der Karte fehlt %q", label)
		}
	}
	p.lacks("data-waf-badge", "data-modal", "data-daily-bars")

	p.call("filter", "dead").shows("weg.example.de")
	p.hides("app.example.de")
	p.call("filter", "quatsch").want("kindFilter", "")
	w.hosts = nil
	w.refresh()
	p.call("filter", "status").shows("0 Hosts · 0 aktiv", "Noch keine Statusseiten")
	p.lacks("data-search ")
	p.call("filter", "").shows("Noch keine Hosts", "Ein Host leitet eine Domain an einen Dienst in deinem Netz weiter.")

	w.answer("proxy", step{"/api/hosts": 500})
	p.call("$refresh").shows("PK95 Proxy antwortet nicht")
	p.hides("Noch keine Hosts")
}

func TestProxyHostCertificates(t *testing.T) {
	w := hostPages(t)
	w.hosts[0]["domains"], w.hosts[0]["upstream_host"] = list{"app.example.de", "www.example.de", "neu.example.de"}, "2001:db8::5"
	in := func(days time.Duration) int64 { return noon.Add(days * 24 * time.Hour).Unix() }
	w.answer("proxy", step{"/api/hosts/checks": list{step{"host_id": 1, "upstream_known": true, "upstream_up": true, "domains": list{
		step{"domain": "app.example.de", "status": "ok", "not_after": in(15), "issuer": "R11"}, step{"domain": "www.example.de", "status": "ok", "not_after": in(13), "issuer": "R11"}, step{"domain": "neu.example.de", "status": "pending"}}}}})
	p := w.page("proxy", "hosts")
	p.shows("http://[2001:db8::5]:8080", "ausstehend", "1 von 3 Domains", "app.example.de: gültig bis "+noon.AddDate(0, 0, 15).Format("02.01.2006"), "www.example.de: gültig bis "+noon.AddDate(0, 0, 13).Format("02.01.2006"), "neu.example.de: Zertifikat ausstehend", "Caddy holt das Zertifikat noch.")
	p.hides("Ziel nicht erreichbar")
	row := p.html[strings.Index(p.html, `wire:key="host-1"`):strings.Index(p.html, `wire:key="host-2"`)]
	if good, warn := strings.Count(row, "bg-green"), strings.Count(row, "bg-yellow"); good != 1 || warn != 1 { // the target; the certificate that needs attention first
		t.Errorf("%d grüne und %d gelbe Punkte", good, warn)
	}
}

func TestProxyHostsOpenEveryDomain(t *testing.T) {
	w := hostPages(t)
	w.more(3, list{"www.example.de", "example.de"}, nil)
	w.more(4, list{"*.lab.example.de"}, step{"enabled": true})
	p := w.page("proxy", "hosts")
	// in the list the name leads to the log and a button to the site; every site is in the dialog
	p.lacks("data-host-open", "https://*.lab.example.de")
	p.times(3, "data-row-open") // all but the wildcard
	p.has(`<a href="https://app.example.de" data-pk-tip="https://app.example.de in neuem Tab öffnen" aria-label="https://app.example.de in neuem Tab öffnen" class="pk-iconbtn"`,
		`aria-label="https://www.example.de in neuem Tab öffnen (Host ist deaktiviert)"`)
	if n := len(regexp.MustCompile(`<a [^>]*data-row-open[^>]* rel="noopener noreferrer" target="_blank"`).FindAllString(p.html, -1)); n != 3 {
		t.Errorf("%d Knöpfe öffnen einen neuen Tab", n)
	}
	p.has(`href="/apps/proxy/log?host=app.example.de" wire:navigate data-pk-tip="app.example.de: Zugriffe ansehen"`)
	p.shows("www.example.de", "1 weitere Domain")
	p.has("auch example.de")
	if !regexp.MustCompile(`wire:key="host-3" class="pk-table__off"`).MatchString(p.html) {
		t.Error("ein deaktivierter Host sieht aus wie ein aktiver")
	}
	p.call("create").lacks("data-host-links")
	p.call("edit", 4).lacks("data-host-open") // a wildcard has no single address
	p.call("edit", 1).times(1, "data-host-open")
	p.has(`<a href="https://app.example.de" target="_blank" rel="noopener noreferrer" data-host-open data-pk-tip="https://app.example.de in neuem Tab öffnen" aria-label="https://app.example.de in neuem Tab öffnen"`,
		`href="/apps/proxy/log?host=app.example.de" wire:navigate aria-label="Zugriffe von app.example.de ansehen"`)
	p.call("edit", 3).times(2, "data-host-open")
	if !regexp.MustCompile(`href="https://www\.example\.de"[^>]* data-pk-tip="Host ist deaktiviert" aria-label="https://www\.example\.de in neuem Tab öffnen \(Host ist deaktiviert\)"`).MatchString(p.html) {
		t.Error("beim deaktivierten Host fehlt der Hinweis")
	}
}

func TestProxyHostsShowPageViews(t *testing.T) {
	w := hostPages(t)
	days := list{}
	for i := range 7 {
		days = append(days, step{"date": noon.AddDate(0, 0, i-6).Format(time.DateOnly), "pages": 100 + i, "visitors": 7, "requests": 2100, "estimated": i == 5})
	}
	w.hosts[0]["domains"] = list{"app.example.de", "www.example.de"}
	w.answer("proxy", step{"/api/hosts/daily": step{"hosts": list{step{"host": "app.example.de", "host_type": "configured", "series": days}, step{"host": "www.example.de", "host_type": "configured", "series": days}}}})
	p := w.page("proxy", "hosts")
	p.shows("212 heute", "/ 1.442 in 7 Tagen")
	p.lacks("data-daily-bars") // the figures are enough in the list
	p.has(`<span data-pk-tip="Seitenaufrufe ohne Bots">Aufrufe</span>`)
	daily := func() []string {
		return slices.DeleteFunc(w.asked("proxy"), func(uri string) bool { return !strings.HasPrefix(uri, "/api/hosts/daily") })
	}
	if got := daily(); !slices.Equal(got, []string{"/api/hosts/daily?days=7&hide_bots=1"}) {
		t.Errorf("gefragt: %v", got)
	}
	p.call("filter", "proxy").shows("212 heute")
	if got := daily(); len(got) != 0 {
		t.Errorf("binnen einer Minute noch einmal gefragt: %v", got)
	}

	w.setting("proxy_log_hidden_clients", []string{"Uptime-Monitor"})
	p.call("$refresh").has(`data-pk-tip="Seitenaufrufe ohne Bots und ohne den ausgeblendeten Client Uptime-Monitor"`)
	w.setting("proxy_log_hidden_clients", []string{"Uptime-Monitor", "curl/8.0"})
	daily()
	p.call("$refresh").has(`data-pk-tip="Seitenaufrufe ohne Bots und ohne 2 ausgeblendete Clients: Uptime-Monitor, curl/8.0"`)
	if got := daily(); !slices.Equal(got, []string{"/api/hosts/daily?days=7&exclude_client=Uptime-Monitor&exclude_client=curl%2F8.0&hide_bots=1"}) {
		t.Errorf("gefragt: %v", got)
	}

	// the figures are a bonus, the list stays when they fail
	w.answer("proxy", step{"/api/hosts/daily": 500})
	w.now = w.now.Add(2 * time.Minute)
	p.call("$refresh").shows("app.example.de")
	p.lacks("data-daily-bars", "data-daily-missing")
}

func TestProxyHostForm(t *testing.T) {
	w := hostPages(t)
	p := w.page("proxy", "hosts")
	p.call("create").shows("Host hinzufügen", "Art", "Leitet die Domain an einen Dienst in deinem Netz weiter.", "Domains", "Ziel", "Protokoll", "Ziel-Host", "Port", "Aktiv (Caddy holt dann sofort das Zertifikat)", "Wartung", "Zugriff", "Zugriffsliste",
		"Häufige Angriffe blockieren", "Verschlüsselung", "HTTPS erzwingen", "TLS-Mindestversion", "An BSI TR-02102-2 (2026-01) ausrichten", "Erweitert", "Sicherheits-Header", "Notiz", "Host-Header auf das Ziel setzen")
	p.has("<dialog", `wire:submit="save"`)
	p.hides("Web-Firewall", "Zertifikat des Ziels nicht prüfen", "Login-Seite")
	p.set("form.scheme", "https").shows("Zertifikat des Ziels nicht prüfen (für selbstsignierte Zertifikate)")
	p.set("form.access_list_id", "2").shows("Apps und Schnittstellen können sich auf der Login-Seite nicht anmelden.")
	p.set("form.maintenance", true).shows("Aus internen Netzen weiter normal erreichbar", "Text für diesen Host")
	p.set("form.force_https", false).shows("Ohne HTTPS-Zwang ist der Dienst auch unverschlüsselt über Port 80 erreichbar.")

	p.send(step{"form.domains": "neu.example.de\n www.neu.example.de ,", "form.scheme": "http", "form.skip_verify": true, "form.upstream_host": " 10.0.0.7 ", "form.upstream_port": "3000", "form.hsts": true, "form.maintenance": false}, call("save")).
		notice("success", "Gespeichert und in Caddy übernommen.")
	p.want("editing", "")
	same(t, w.apps.last("proxy POST /api/hosts"), step{"domains": list{"neu.example.de", "www.neu.example.de"}, "scheme": "http", "upstream_host": "10.0.0.7", "upstream_port": 3000, "skip_verify": false, "upstream_host_header": false,
		"hsts": false, "tls_min": "1.2", "tls_bsi": false, "allow_http": true, "block_exploits": false, "security_headers": "basic", "enabled": false, "notes": "", "access_list_id": 2, "kind": "proxy", "redirect_url": "", "redirect_code": 302,
		"redirect_keep_path": true, "status_title": "", "status_hosts": list{}, "maintenance": false, "maintenance_bypass": false, "maintenance_text": ""})

	// a redirect is for everyone; a refused save keeps the dialog
	p.call("create").set("form.kind", "redirect").shows("Schickt Besucher der Domain zu einer anderen Adresse.", "Ziel-Adresse", "302: vorübergehend", "Pfad und Abfrage an die Ziel-Adresse anhängen")
	p.hides("Zugriffsliste", "Ziel-Host", "Häufige Angriffe", "Host-Header")
	p.send(step{"form.access_list_id": "2", "form.domains": ""}, call("save")).notice("error", "Mindestens eine Domain angeben")
	p.shows("Host hinzufügen")
	p.has("data-modal")
	if sent := w.apps.last("proxy POST /api/hosts"); sent["access_list_id"] != 0.0 {
		t.Errorf("gesendet: %v", sent)
	}
	p.set("form.kind", "status").shows("Titel der Seite", "Angezeigte Dienste", "app.example.de", "Zugriffsliste")
	p.send(step{"form.status_hosts": list{"1"}, "form.domains": "status.example.de"}, call("save"))
	if sent := w.apps.last("proxy POST /api/hosts"); len(sent["status_hosts"].([]any)) != 1 || sent["access_list_id"] != 2.0 {
		t.Errorf("gesendet: %v", sent)
	}
	p.lacks("data-modal")

	// the tab names the kind of a new host
	p.call("filter", "dead").call("create").shows("Belegt die Domain mit gültigem Zertifikat und antwortet immer mit 404.")
	w.changes()
	p.call("cancel").call("save")
	w.untouched()
}

func TestProxyHostIsEdited(t *testing.T) {
	w := hostPages(t)
	w.answer("proxy", step{"PUT /api/hosts/2": invalid(step{"redirect_url": "Keine Adresse."})})
	p := w.page("proxy", "hosts")
	p.call("edit", 2).shows("Host bearbeiten", "Ziel-Adresse")
	p.want("form.redirect_url", "https://www.example.de")
	p.want("form.domains", "alt.example.de")
	p.want("form.force_https", true)
	p.set("form.redirect_url", "quatsch").call("save").refuses("form.redirect_url")
	p.shows("Keine Adresse.")
	p.want("editing", "2")
	// the browser cannot choose another host by itself
	if p.set("editing", "1"); p.status != 403 {
		t.Errorf("Antwort %d", p.status)
	}
	w.answer("proxy", step{"PUT /api/hosts/2": step{}})
	p.set("form.redirect_url", "https://neu.example.de").call("save").notice("success", "Gespeichert und in Caddy übernommen.")
	same(t, w.apps.last("proxy PUT /api/hosts/2")["redirect_url"], "https://neu.example.de")
	p.refuses()

	p.call("edit", 9).notice("error", "Den Host gibt es nicht mehr.")
	p.lacks("data-modal")
}

func TestProxyHostSearch(t *testing.T) {
	w := hostPages(t)
	w.more(3, list{"cloud.example.de", "nextcloud.example.de"}, step{"upstream_host": "10.0.0.9", "upstream_port": 443, "access_list_id": 2})
	w.hosts[1]["redirect_url"] = "https://neu.example.de"
	p := w.page("proxy", "hosts")
	p.shows("Alle (3)")
	p.has("Hosts durchsuchen …")
	p.lacks("data-search-counts")
	// another name of the host; the tabs count the hits, the hit is marked
	p.set("q", "NEXTcloud").shows("Alle (1)", "Reverse Proxy (1)", "Weiterleitung (0)", "cloud.example.de")
	p.has("data-search-counts", "<mark", "nextcloud</mark>.<wbr>example.<wbr>de")
	p.hides("app.example.de", "alt.example.de")
	p.set("q", "10.0.0.5:8080").shows("app.example.de")
	p.hides("cloud.example.de")
	p.set("q", "familie").shows("cloud.example.de")
	p.hides("app.example.de")
	p.set("q", "neu.example").shows("Weiterleitung (1)", "alt.example.de")
	p.call("filter", "proxy").shows("Keine Hosts für „neu.example“ gefunden (Art: Reverse Proxy).", "Suche zurücksetzen")
	p.has("data-search-empty")
	p.hides("Noch keine Reverse Proxys")
	p.call("resetSearch").shows("app.example.de", "cloud.example.de")
	p.want("q", "")
	p.lacks("data-search-empty")
	p.call("filter", "redirect").shows("Reverse Proxy (2)", "alt.example.de")
	p.hides("cloud.example.de")

	// from the address
	p = w.open("/apps/proxy/hosts?q=APP&kind=proxy", "proxy.hosts")
	p.want("q", "APP")
	p.want("kindFilter", "proxy")
	p.has("app</mark>.<wbr>example.<wbr>de")
	p.hides("alt.example.de")
	p = w.open("/apps/proxy/hosts?kind=quatsch", "proxy.hosts")
	p.want("kindFilter", "")
}

func TestProxyHostSwitches(t *testing.T) {
	w := hostPages(t)
	// what the form does not know of and what the panel only tells: the first goes back as it came, the second not at all
	w.hosts[1]["tls_min"], w.hosts[1]["status_hosts"], w.hosts[1]["maintenance_text"], w.hosts[1]["waf_mode"] = "neu", list{9007199254740991}, "Bis 18 Uhr", "off"
	w.answer("proxy", step{"PUT /api/hosts/1": step{}, "PUT /api/hosts/2": step{}, "DELETE /api/hosts/1": nothing})
	p := w.page("proxy", "hosts")
	p.call("toggle", 2).notice("success", "alt.example.de ist aktiv.")
	want := step{}
	for key, value := range w.hosts[1] {
		if !slices.Contains([]string{"id", "created_at", "updated_at", "waf_mode"}, key) {
			want[key] = value
		}
	}
	want["enabled"] = true
	same(t, w.apps.last("proxy PUT /api/hosts/2"), want)
	p.call("toggle", 1).notice("success", "app.example.de ist deaktiviert.")
	p.call("maintenance", 1).notice("success", "app.example.de zeigt jetzt die Wartungsseite.")
	if sent := w.apps.last("proxy PUT /api/hosts/1"); sent["maintenance"] != true || sent["enabled"] != true {
		t.Errorf("gesendet: %v", sent)
	}
	w.hosts[0]["maintenance"] = true
	p.call("$refresh").shows("Wartung")
	p.has(`aria-label="Wartung beenden"`)
	p.call("maintenance", 1).notice("success", "Wartung von app.example.de beendet.")

	// deleting closes the form of this host, not that of another
	p.call("edit", 2).call("delete", 1).notice("success", "app.example.de wurde gelöscht.")
	p.want("editing", "2")
	p.call("edit", 1).call("delete", 1).want("editing", "")
	w.changes()
	for _, action := range []string{"toggle", "maintenance", "delete"} {
		p.call(action, 7).notice("error", "Den Host gibt es nicht mehr.")
		p.call(action, "../settings").notice("error", "Den Host gibt es nicht mehr.")
	}
	w.untouched()
	w.answer("proxy", step{"PUT /api/hosts/2": refusal{409, step{"error": "Caddy lehnt die Konfiguration ab"}}})
	p.call("toggle", 2).notice("error", "Caddy lehnt die Konfiguration ab")
}
