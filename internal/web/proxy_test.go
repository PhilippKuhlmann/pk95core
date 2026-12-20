package web

import (
	"maps"
	"testing"
	"time"
)

// proxyApp is PK95 Proxy as the pages see it. The answers are maps, so a change is there right away.
type proxyApp struct {
	*browser
	hosts    []step
	settings step
	updates  step
}

func proxyHost(id int, domains list, more step) step {
	h := step{"id": id, "access_list_id": 0, "tls_min": "1.2", "tls_bsi": false, "allow_http": false, "block_exploits": true, "maintenance": false, "maintenance_bypass": false, "maintenance_text": "",
		"kind": "proxy", "redirect_url": "", "redirect_code": 302, "redirect_keep_path": true, "status_title": "", "status_hosts": list{}, "domains": domains, "scheme": "http",
		"upstream_host": "10.0.0.5", "upstream_port": 8080, "skip_verify": false, "upstream_host_header": false, "hsts": true, "security_headers": "basic", "enabled": false, "notes": "",
		"created_at": 1, "updated_at": 1}
	maps.Copy(h, more)
	return h
}

// earlier is a time before noon in milliseconds.
func earlier(d time.Duration) int64 { return noon.Add(-d).UnixMilli() }

// proxyPages installs PK95 Proxy. The answers are those several pages ask for; a test adds the others with answer.
func proxyPages(t *testing.T) *proxyApp {
	now := noon.UnixMilli()
	w := &proxyApp{
		hosts:    []step{proxyHost(1, list{"app.example.de"}, step{"enabled": true}), proxyHost(2, list{"alt.example.de"}, step{"kind": "redirect", "redirect_url": "https://www.example.de", "enabled": true})},
		settings: step{"acme_email": "a@example.de", "retention_days": 30, "trusted_proxies": list{}, "default_action": "404", "default_html": "", "default_redirect": "", "hide_server": true},
		updates: step{"agent": step{"checked_at": now, "debian": "13.1", "kernel": "6.8", "running": "", "components": list{step{"name": "Caddy", "package": "caddy", "installed": "v2.10.2"}}, "runs": list{}},
			"queued": false, "go_version": "go1.26.0", "modules": list{step{"path": "modernc.org/sqlite", "version": "v1.61.1"}}, "vulns": step{"checked_at": now, "vulns": list{}}, "geoip_date": now},
	}
	w.browser = withPages(t, "proxy", "1.12.2", step{
		"/api/settings": w.settings, "PUT /api/settings": func(body map[string]any) any { return body },
		"/api/status":  step{"caddy_ok": true, "geoip": true, "rows": 1234, "oldest_ts": earlier(24 * time.Hour), "db_bytes": 2048000},
		"/api/updates": w.updates, "POST /api/updates/request": refusal{202, step{"ok": true}},
	}, "overview Übersicht", "log Zugriffe", "hosts Hosts", "views Aufrufe", "health Erreichbarkeit", "streams Streams", "access-lists Zugriffslisten", "certificates Zertifikate", "security Sicherheit",
		"waf Web-Firewall", "error-pages Fehlerseiten", "updates Wartung", "settings Einstellungen")
	w.refresh()
	return w
}

// refresh tells the app about hosts a test has changed.
func (w *proxyApp) refresh() {
	all := list{}
	for _, h := range w.hosts {
		all = append(all, h)
	}
	w.answer("proxy", step{"/api/hosts": all})
}

func TestProxySettings(t *testing.T) {
	w := proxyPages(t)
	p := w.page("proxy", "settings")
	p.shows("Standardseite", "Fehlerseite 404", "Auf Port 443 zeigt der Browser zuerst eine Zertifikatswarnung", "Allgemein", "System", "Läuft", "Aktiv", "1.234", "2 MB", "Benachrichtigungen in Core")
	p.want("acmeEmail", "a@example.de")
	p.want("retentionDays", "30")
	p.hides("HTML der Seite", "Ziel der Weiterleitung")

	// the panel takes its settings as a whole: what stands in no field goes back as it came
	p.send(step{"trustedProxies": " 10.0.0.1\n\n10.0.0.2 , 10.0.0.3", "retentionDays": "14", "defaultAction": "drop"}, call("saveGeneral")).notice("success", "Einstellungen gespeichert.")
	same(t, w.apps.last("proxy PUT /api/settings"), step{"acme_email": "a@example.de", "retention_days": 14.0, "trusted_proxies": list{"10.0.0.1", "10.0.0.2", "10.0.0.3"},
		"default_action": "404", "default_html": "", "default_redirect": "", "hide_server": true})
	p.want("trustedProxies", "10.0.0.1\n10.0.0.2\n10.0.0.3")
	p.set("retentionDays", "viel").call("saveGeneral")
	if days := w.apps.last("proxy PUT /api/settings")["retention_days"]; days != 0.0 {
		t.Errorf("gesendet: %v", days)
	}

	p.set("defaultAction", "drop").shows("Auf Port 80 wird die Verbindung getrennt")
	p.set("defaultAction", "page").shows("HTML der Seite")
	p.set("defaultAction", "redirect").set("defaultRedirect", "https://www.example.de/").call("saveDefault").notice("success", "Standardseite gespeichert und in Caddy übernommen.")
	if sent := w.apps.last("proxy PUT /api/settings"); sent["default_action"] != "redirect" || sent["default_redirect"] != "https://www.example.de/" || sent["retention_days"] != 30.0 {
		t.Errorf("gesendet: %v", sent)
	}

	w.changes()
	w.answer("proxy", step{"/api/settings": 500, "/api/status": 500})
	p.call("saveDefault")
	w.untouched() // without the other settings nothing is written
	p = w.page("proxy", "settings")
	p.shows("PK95 Proxy antwortet nicht", "Nicht verfügbar.")
}

func TestProxyMaintenance(t *testing.T) {
	w := proxyPages(t)
	p := w.page("proxy", "updates")
	p.shows("Caddy, Panel und Betriebssystem kommen mit dem Image.", "Image und Updates in Core", "Komponenten", "Debian 13.1", "v2.10.2", "Länder-Datenbank", "Monatlich automatisch", "PK95 Proxy",
		"Keine bekannten Schwachstellen laut OSV", "Gebaut mit go1.26.0, 1 Bibliotheken", "Verlauf", "Noch keine Läufe.")
	p.has("wire:poll.30s", `href="/apps/proxy"`)
	p.call("request", "check").notice("success", "Prüfung angestoßen.")
	same(t, w.apps.last("proxy POST /api/updates/request"), step{"action": "check"})
	p.call("request", "geoip").notice("success", "Länder-Datenbank angestoßen.")
	w.changes()
	p.call("request", "caddy") // comes with the image
	w.untouched()

	w.updates["queued"], w.updates["agent_error"] = true, "Der Update-Dienst antwortet nicht."
	p.call("$refresh").shows("Der Update-Dienst antwortet nicht.", "Auftrag wartet auf den Update-Dienst …")
	p.has("wire:poll.3s")
	agent := w.updates["agent"].(step)
	agent["running"], agent["runs"] = "geoip", list{
		step{"id": 2, "started": noon.UnixMilli(), "action": "check", "trigger": "Zeitplan", "ok": true, "changes": list{step{}, step{}}},
		step{"id": 1, "started": noon.UnixMilli(), "action": "geoip", "trigger": "Hand", "ok": false, "error": "Download fehlgeschlagen", "log": "zeile 1"}}
	p.call("$refresh").shows("Länder-Datenbank läuft …", "Prüfung", "Zeitplan", "2 Pakete", "Hand", "Fehlgeschlagen", "Download fehlgeschlagen", "zeile 1")

	w.answer("proxy", step{"/api/updates": 500})
	p.call("$refresh").shows("Wartung konnte nicht geladen werden")
	p.hides("Komponenten")
}

func TestProxyVulnerabilitiesOfPanelAndCaddy(t *testing.T) {
	w := proxyPages(t)
	findings := list{step{"id": "GO-2026-1", "module": "stdlib", "version": "1.26.11"},
		step{"id": "GO-2026-2", "module": "github.com/go-jose/go-jose/v3", "version": "v3.0.4", "component": "caddy"}, step{"id": "GO-2026-3", "module": "stdlib", "version": "1.26.11", "component": "pk95proxy"}}
	w.updates["caddy_go_version"], w.updates["caddy_modules"] = "go1.26.12", list{step{"path": "github.com/go-jose/go-jose/v3", "version": "v3.0.4"}}
	w.updates["vulns"] = step{"checked_at": noon.UnixMilli(), "caddy_checked": true, "vulns": findings}
	p := w.page("proxy", "updates")
	p.shows("2 bekannte Schwachstellen laut OSV", "GO-2026-1", "GO-2026-3", "1 bekannte Schwachstelle laut OSV", "GO-2026-2")
	p.has(`href="https://osv.dev/vulnerability/GO-2026-2"`)

	w.updates["vulns"] = step{"checked_at": noon.UnixMilli(), "caddy_error": "OSV antwortet nicht", "vulns": list{}}
	p.call("$refresh").shows("Keine bekannten Schwachstellen", "OSV antwortet nicht")

	// before 1.12.2: no box for Caddy, every finding belongs to the panel
	delete(w.updates, "caddy_go_version")
	w.updates["vulns"] = step{"checked_at": 0, "vulns": list{}}
	p.call("$refresh").shows("Schwachstellenprüfung steht noch aus")
	p.times(1, "Schwachstellenprüfung steht noch aus")
}
