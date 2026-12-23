package web

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/format"
	"pk95core/internal/store"
)

type list = []any

// answer sets what an app says from now on, and lets Core forget what it said before.
func (b *browser) answer(app string, answers step) {
	b.apps.mu.Lock()
	for path, v := range answers {
		b.apps.answers[app+" "+path] = v
	}
	b.apps.mu.Unlock()
	b.now = b.now.Add(time.Minute)
}

// part opens a component of the dashboard by itself, as the browser does once it scrolls into view.
func (b *browser) part(name, appID string) *screen {
	b.t.Helper()
	res, body := b.get("/")
	if res.StatusCode != 200 {
		b.t.Fatalf("Dashboard: %d", res.StatusCode)
	}
	p := &screen{b: b, token: csrf.FindStringSubmatch(body)[1]}
	for _, m := range snapshots.FindAllStringSubmatch(body, -1) {
		s := strings.ReplaceAll(strings.ReplaceAll(m[1], "&#34;", `"`), "&amp;", "&")
		if strings.Contains(s, `"name":"dashboard.`+name+`"`) && (appID == "" || strings.Contains(s, `"appId":"`+appID+`"`)) {
			p.snapshot = s
		}
	}
	if p.snapshot == "" {
		b.t.Fatalf("das Dashboard enthält %s %s nicht", name, appID)
	}
	return p.call("__lazyLoad", "")
}

func (b *browser) tile(app string) *screen { b.t.Helper(); return b.part("app-panel", app) }
func (b *browser) problems() *screen       { b.t.Helper(); return b.part("problem-list", "") }

// asked are the requests an app got since the last time.
func (b *browser) asked(app string) []string {
	b.apps.mu.Lock()
	defer b.apps.mu.Unlock()
	var out []string
	for _, a := range b.apps.asked {
		if v, ok := strings.CutPrefix(a, app+" "); ok {
			out = append(out, v)
		}
	}
	b.apps.asked = nil
	return out
}

// warns checks an entry of the list of problems: its text, its color and where it leads.
func (p *screen) warns(bad bool, href, text string) {
	p.b.t.Helper()
	for _, row := range strings.Split(p.html, "<li>")[1:] {
		if strings.Contains(visible(row), text) {
			if !strings.Contains(row, `href="`+href+`"`) || strings.Contains(row, "bg-red") != bad {
				p.b.t.Errorf("%q: falsches Ziel oder falsche Farbe: %s", text, row)
			}
			return
		}
	}
	p.b.t.Errorf("Problem fehlt: %q in %s", text, visible(p.html))
}

func dnsAnswers(now time.Time, more step) step {
	st := step{"hours": 24, "granularity": "hour",
		"totals": step{"queries": 10000, "blocked": 1500, "blocked_pct": 15.0, "cached": 6000, "avg_ms": 6.5, "unknown_blocked": 55},
		"series": list{step{"t": now.Add(-time.Hour).UnixMilli(), "queries": 400, "blocked": 60, "cached": 200}}}
	for k, v := range more {
		st[k] = v
	}
	return step{"/api/stats": st}
}

func proxyAnswers(now time.Time, trouble bool) step {
	until, vulns := now.Add(60*24*time.Hour), list{}
	if trouble {
		until, vulns = now.Add(5*24*time.Hour+time.Hour), list{step{"id": "GO-2026-1"}}
	}
	return step{
		"/api/stats": step{"range": "24h", "requests": 2000, "errors_5xx": 20, "bytes": 3000000, "bytes_in": 1000000, "bucket_ms": 3600000,
			"series": list{step{"ts": now.Add(-time.Hour).UnixMilli(), "requests": 80, "s2xx": 70, "s3xx": 5, "s4xx": 4, "s5xx": 1}}},
		"/api/security":     step{"bans_total": 7},
		"/api/hosts":        list{step{"id": 1, "domains": list{"cloud.example.de"}, "enabled": true}},
		"/api/hosts/checks": list{step{"host_id": 1, "upstream_known": true, "upstream_up": !trouble, "upstream_error": "Verbindung abgelehnt"}},
		"/api/certificates": step{"hosts": list{step{"domain": "cloud.example.de", "enabled": true, "status": "ok", "not_after": until.Unix()}}, "custom": list{}},
		"/api/updates":      step{"vulns": step{"vulns": vulns}},
	}
}

func uptimeAnswers(nasDown bool) step {
	var bars list
	for i := range 48 {
		at, down := noon.Add(time.Duration(i-48)*30*time.Minute), 0
		if i == 40 || i == 41 {
			down = 5
		}
		bars = append(bars, step{"at": at.UnixMilli(), "end": at.Add(30 * time.Minute).UnixMilli(), "up": 30, "warn": 0, "down": down})
	}
	nas := map[bool]string{true: "down", false: "up"}[nasDown]
	return step{"/api/monitors": list{
		step{"id": "m1", "name": "Webseite", "status": "up", "uptime24h": 100.0, "bars24h": bars},
		step{"id": "m2", "name": "NAS", "status": nas, "uptime24h": 90.0, "bars24h": bars},
		step{"id": "m3", "name": "Alt", "status": "paused", "uptime24h": nil},
	}}
}

var proxappsAnswers = step{"/api/summary": step{"deployments": step{"success": 4, "running": 1, "failed": 1}, "connections": 1}}

// dashboardWith installs the four apps the old Core was tested with.
func dashboardWith(t *testing.T, trouble, nasDown bool) *browser {
	t.Helper()
	b := signedInAt(t, noon)
	for _, id := range []string{"dns", "proxy", "uptime", "proxapps"} {
		version := map[string]string{"proxapps": "2.0.0"}[id]
		if version == "" {
			version = "1.3.0"
		}
		b.install(id, apps.Running, map[string]any{"manifest": fmt.Sprintf(`{"id":%q,"name":"PK95 %s","version":%q,"protocol":1}`, id, names[id], version), "version": version})
	}
	b.answer("dns", dnsAnswers(noon, nil))
	b.answer("proxy", proxyAnswers(noon, trouble))
	b.answer("uptime", uptimeAnswers(nasDown))
	b.answer("proxapps", proxappsAnswers)
	return b
}

var names = map[string]string{"dns": "DNS", "proxy": "Proxy", "uptime": "Uptime", "proxapps": "ProxApps", "ad": "AD", "file": "File", "dyndns": "DynDNS", "time": "Time"}

func TestDashboardItselfAsksNoApp(t *testing.T) {
	b := dashboardWith(t, false, true)
	b.exec(`UPDATE installed_apps SET available_version = 'v1.4.0' WHERE app_id = 'dns'`)
	b.exec(`INSERT INTO app_events (app_id, type, severity, title, body, occurred_at, created_at) VALUES ('uptime', 'monitor.down', 'critical', '<b>NAS</b> ist weg', '', ?, ?)`,
		store.DBTime(noon), store.DBTime(noon))
	p := b.open("/", "dashboard")
	p.shows("Dashboard", "4 von 4 Apps laufen", "1 Update verfügbar", "Docker erreichbar", "Probleme & Warnungen", "PK95 DNS", "PK95 Core", "Letzte Sicherung", "noch nie",
		"Nächstes Wartungsfenster", "morgen 03:30", "aktuell", "Wohin gehen deine Daten?", "Apps", "Version 1.3.0", "→ 1.4.0", "Läuft", "Letzte Ereignisse", "08.11. 13:00", "PK95 Uptime:", "<b>NAS</b> ist weg")
	p.hides("Alles in Ordnung", "Noch keine App")
	for _, id := range []string{"dns", "proxy", "uptime", "proxapps"} {
		if asked := b.asked(id); asked != nil {
			t.Errorf("das Dashboard fragt %s selbst: %v", id, asked)
		}
	}
	// the sidebar knows the page, and signing in leads to it
	if _, body := b.get("/"); !strings.Contains(body, "<title>Dashboard · PK95 Core</title>") {
		t.Error("Titel fehlt")
	}

	b.docker.down = true
	b.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'dns'`)
	b.setting("maintenance_time", "kaputt")
	b.open("/", "dashboard").shows("3 von 4 Apps laufen", "Docker nicht erreichbar", "Docker ist nicht erreichbar", "nicht festgelegt")
}

func TestDashboardWithoutApps(t *testing.T) {
	b := signedInAt(t, noon)
	p := b.open("/", "dashboard")
	p.shows("0 von 0 Apps laufen", "Alles aktuell", "Noch keine App aktiviert", "App aktivieren")
	p.hides("Probleme & Warnungen", "PK95 Core Update")
}

func TestTilesShareOneAnswer(t *testing.T) {
	b := dashboardWith(t, false, true)
	b.tile("dns").shows("PK95 DNS", "24 h", "Anfragen", "10 Tsd.", "Blockiert", "15 %", "Aus dem Cache", "60 %", "Antwortzeit", "6,5 ms")
	b.asked("")
	b.tile("dns").has(`<svg viewBox="0 0 600 140"`, "400 Anfragen, davon 200 aus dem Cache, 60 blockiert", "08.11. 12:00 bis 13:00", `href="/apps/dns/overview"`)
	b.problems()
	if asked := b.asked("dns"); asked != nil {
		t.Errorf("noch einmal gefragt: %v", asked)
	}
	b.now = b.now.Add(46 * time.Second)
	b.tile("dns")
	if asked := b.asked("dns"); len(asked) != 1 {
		t.Errorf("nach 46 s: %v", asked)
	}

	u := b.tile("uptime")
	u.shows("Monitore auf", "1 / 3", "Ausgefallen", "1", "Verfügbarkeit", "95,00 %", "Ausfälle", "2", "NAS", "Webseite")
	u.has(`aria-label="NAS: 24 h: 99,3 % verfügbar, 1 Ausfall"`, "30 OK, 5 fehlgeschlagen")
	u.hides("Alt")
	b.tile("proxapps").shows("Apps (LXC)", "4", "Laufen gerade", "1", "Fehlgeschlagen", "1", "Verbindungen", "1")

	b.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'dns'`)
	p := b.tile("dns")
	p.shows("PK95 DNS", "Die App läuft gerade nicht.")
	p.hides("Anfragen")

	// an app that fails says so in its own tile, and one that is gone as well
	b.answer("proxapps", step{"/api/summary": 500})
	b.tile("proxapps").shows("unbekannt")
	gone := b.tile("uptime")
	b.exec(`DELETE FROM installed_apps WHERE app_id = 'uptime'`)
	gone.call("$refresh").shows("Die App ist nicht mehr installiert.")
}

func TestProxyTileLeavesOutHiddenClients(t *testing.T) {
	b := dashboardWith(t, false, false)
	b.setting("proxy_log_hidden_clients", []string{"Uptime-Monitor", "curl"})
	b.tile("proxy").shows("Anfragen", "2.000", "Serverfehler", "1 %", "Datenmenge", "4 MB", "Gesperrte Adressen", "7", "Ohne 2 ausgeblendete Clients: Uptime-Monitor, curl")
	if asked := b.asked("proxy"); !slices.Contains(asked, "/api/stats?exclude_client=Uptime-Monitor&exclude_client=curl&range=24h") {
		t.Errorf("gefragt: %v", asked)
	}
	// an older Proxy would ignore the filter: not sent, not claimed
	b.exec(`UPDATE installed_apps SET version = '1.2.0' WHERE app_id = 'proxy'`)
	b.tile("proxy").hides("ausgeblendete", "Web-Firewall")
	if asked := b.asked("proxy"); !slices.Contains(asked, "/api/stats?range=24h") {
		t.Errorf("gefragt: %v", asked)
	}
}

func TestProblemsTheWorstFirst(t *testing.T) {
	b := dashboardWith(t, true, true)
	b.exec(`UPDATE installed_apps SET status = 'failed', error = 'Container beendet' WHERE app_id = 'dns'`)
	at := store.DBTime(noon)
	b.exec(`INSERT INTO backups (app_id, reason, status, created_at, updated_at) VALUES ('uptime', 'scheduled', 'failed', ?, ?)`, at, at)
	b.exec(`INSERT INTO app_events (app_id, type, severity, title, body, occurred_at, created_at) VALUES ('proxapps', 'core.update.failed', 'critical', 'x', '', ?, ?)`, at, at)
	b.setting("core_self_update_result", step{"result": "rolled_back", "at": noon.Format(time.RFC3339), "message": ""})

	p := b.problems()
	p.warns(true, "/apps/dns", "PK95 DNS läuft nicht: Container beendet")
	p.warns(true, "/apps/proxy/hosts", "Proxy-Host cloud.example.de ist nicht erreichbar: Verbindung abgelehnt")
	p.warns(true, "/apps/uptime/monitors", "Monitor „NAS“ ist ausgefallen.")
	p.warns(false, "/apps/proxy/certificates", "Zertifikat für cloud.example.de läuft in 5 Tagen ab.")
	p.warns(true, "/apps/proxy/updates", "PK95 Proxy: 1 bekannte Schwachstelle.")
	p.warns(false, "/apps/uptime", "Letzte Sicherung von PK95 Uptime ist fehlgeschlagen.")
	p.warns(false, "/apps/proxapps", "Letztes Update von PK95 ProxApps ist fehlgeschlagen.")
	p.warns(false, "/apps", "Letztes Update von PK95 Core ist fehlgeschlagen, die vorige Version läuft wieder.")
	p.shows("Probleme & Warnungen (8)", "Monitor „NAS“", "Zertifikat für")

	// after a week failed updates and backups are history
	b.now = noon.Add(8 * 24 * time.Hour)
	b.login("admin", "lang-genug-1")
	p = b.problems()
	p.hides("Letzte Sicherung", "Letztes Update")
	p.warns(true, "/apps/proxy/certificates", "Zertifikat für cloud.example.de ist abgelaufen.")
}

func TestNoProblemsIsOneCalmLine(t *testing.T) {
	b := dashboardWith(t, false, false)
	p := b.problems()
	p.shows("Alles in Ordnung")
	p.hides("Probleme & Warnungen")

	// an app Core has no figures for is no problem, one that does not answer is
	b.install("elsewhere", apps.Running, nil)
	b.problems().shows("Alles in Ordnung")
	b.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'elsewhere'`)
	b.problems().warns(false, "/apps/elsewhere", "App elsewhere läuft nicht (gestoppt)")
	b.answer("uptime", step{"/api/monitors": 500})
	b.problems().warns(false, "/apps/uptime", "PK95 Uptime antwortet nicht: unbekannt")
}

func TestWebFirewallOnTheDashboard(t *testing.T) {
	b := dashboardWith(t, false, false)
	b.answer("proxy", step{"/api/waf/status": step{"rules_loaded": false, "error": "Caddy ohne WAF-Modul"}})
	b.tile("proxy").hides("Web-Firewall")
	b.problems().shows("Alles in Ordnung")

	status := step{"rules_loaded": true, "module": true, "hosts": list{step{"host_id": 1, "domain": "app.example.de", "error": "Regeldatei fehlt"}}}
	b.answer("proxy", step{"/api/waf/status": status, "/api/waf/stats": step{"hits": 37, "blocks": 4,
		"top_rules": list{step{"rule_id": 942100, "msg": "SQL", "count": 21}, step{"rule_id": "941100", "count": 9}}, "top_hosts": list{step{"domain": "app.example.de", "count": 30}}}})
	b.asked("")
	b.tile("proxy").shows("Web-Firewall heute", "· 37 Treffer · 4 blockiert", "Regeln: 942100 (21),", "941100 (9)", "Hosts: app.example.de (30)")
	midnight := fmt.Sprintf("from=%d&", time.Date(2026, 11, 7, 23, 0, 0, 0, time.UTC).UnixMilli()) // local
	if asked := strings.Join(b.asked("proxy"), " "); !strings.Contains(asked, "/api/waf/stats?"+midnight) {
		t.Errorf("gefragt: %s", asked)
	}
	b.problems().warns(true, "/apps/proxy/waf", "Web-Firewall für app.example.de nicht geladen, der Host läuft ohne Schutz: Regeldatei fehlt")

	status["rules_loaded"], status["error"] = false, "CRS-Regeln beschädigt"
	b.answer("proxy", step{"/api/waf/stats": step{"blocks": 1}})
	b.problems().warns(true, "/apps/proxy/waf", "Web-Firewall: Die Regeln sind nicht geladen, kein Host ist geschützt: CRS-Regeln beschädigt")
	b.tile("proxy").shows("Web-Firewall heute", "· keine Zahlen")
}

func TestCountriesCard(t *testing.T) {
	b := dashboardWith(t, false, false)
	card := func() *screen { t.Helper(); return b.part("countries-card", "") }
	card().hides("Wohin") // PK95 DNS before 1.2.0

	countries := list{step{"code": "US", "count": 2410}, step{"code": "DE", "count": 8123}, step{"code": "NL", "count": 310}, step{"code": "RU", "count": 0}}
	b.answer("dns", dnsAnswers(noon, step{"top_countries": countries}))
	p := card()
	p.shows("Wohin gehen deine Daten?", "4 Länder erreicht", "Deutschland", "8.123", "letzte 24 Stunden", "Geblockte Länder ab PK95 DNS 1.3.0", "Alle Länder")
	p.hides("% geblockt", "ohne bekanntes Land")

	for i, n := range []int{1650, 410, 0, 90} {
		countries[i].(step)["list_blocked"] = n
	}
	b.answer("dns", step{"/api/geo": step{"available": true}})
	p = card()
	p.shows("4 Länder erreicht", "· 16,5 % geblockt", "🇩🇪 Deutschland", "8.123 · 410", "Vereinigte Staaten", "2.410 · 1.650", "Niederlande", "Russland", "0 · 90", "· 55 geblockt ohne bekanntes Land")
	p.hides("ab PK95 DNS 1.3.0")
	p.has(`style="width: 28.2%;"`, `style="width: 19.3%;"`, `style="width: 1.1%;"`, `aria-label="2.410 durchgelassen, 1.650 geblockt"`)

	b.answer("dns", step{"/api/geo": step{"available": false}})
	p = card()
	p.shows("Die Länder-Datenbank wird geladen.")
	p.hides("Deutschland")
	b.answer("dns", step{"/api/geo": 500})
	card().shows("Deutschland")
}

// ---- PK95 AD -----------------------------------------------------------------------------------

func adAnswers(state string, trouble bool, clock step) step {
	ntp := step{"running": true, "available": true, "message": ""}
	if trouble {
		ntp = step{"available": false, "message": "NTP nicht verfügbar: Port 123/udp ist im LXC belegt."}
	}
	if clock != nil {
		ntp["time"] = clock
	}
	var domain any
	if state == "ready" {
		domain = step{"realm": "ad.example.com"}
	}
	resolver := map[bool]string{true: "PK95 DNS beantwortet die Domäne nicht."}[trouble]
	return step{
		"/api/status": step{"state": state, "ntp": ntp, "domain": domain,
			"samba": step{"state": "running", "last_exit": "", "services": step{"ldap": !trouble, "kerberos": true, "smb": true, "dns": !trouble}}},
		"/api/domain": step{"realm": "ad.example.com", "counts": step{"users": 14, "groups": 52, "computers": 3, "gpos": 5}, "ntp": ntp,
			"resolver": step{"ok": !trouble, "message": resolver}, "idmap": step{"ok": true, "message": ""}},
		"/api/users": step{"items": list{step{"id": "u1", "locked": false}, step{"id": "u2", "locked": true}}},
	}
}

func dashboardOf(t *testing.T, id string) *browser {
	t.Helper()
	b := signedInAt(t, noon)
	b.install(id, apps.Running, map[string]any{"manifest": fmt.Sprintf(`{"id":%q,"name":"PK95 %s","version":"1.0.0","protocol":1}`, id, names[id])})
	return b
}

func TestActiveDirectoryTile(t *testing.T) {
	b := dashboardOf(t, "ad")
	b.answer("ad", adAnswers("ready", false, nil))
	p := b.tile("ad")
	p.shows("PK95 AD", "ad.example.com", "Benutzer", "14", "Gruppen", "52", "Computer", "3", "Gruppenrichtlinien", "5", "Samba", "NTP", "DNS-Auflösung", "Unix-IDs", "1 gesperrtes Konto")
	p.hides("24 h", "Uhrzeit")
	b.problems().shows("Alles in Ordnung")
	if asked := b.asked("ad"); !slices.Equal(asked, []string{"/api/status", "/api/domain", "/api/users"}) {
		t.Errorf("gefragt: %v", asked)
	}

	b.answer("ad", adAnswers("ready", true, nil))
	p = b.problems()
	for _, text := range []string{"Die Dienste LDAP, DNS antworten nicht.", "NTP nicht verfügbar: Port 123/udp ist im LXC belegt.", "PK95 DNS beantwortet die Domäne nicht."} {
		p.warns(false, "/apps/ad/domain", "PK95 AD: "+text)
	}
	p.hides("Unix-IDs", "antwortet nicht:")
	b.tile("ad").has("data-check-failed", `data-pk-tip="Die Dienste LDAP, DNS antworten nicht."`)
}

func TestActiveDirectoryClock(t *testing.T) {
	b := dashboardOf(t, "ad")
	clock := func(status, message string, offset, source any) *screen {
		t.Helper()
		b.answer("ad", adAnswers("ready", false, step{"now": b.now.Add(time.Minute + 2*time.Second).Format("2006-01-02T15:04:05.000Z"), "offset_ms": offset, "source": source,
			"synchronized": status == "ok", "status": status, "message": message}))
		return b.tile("ad")
	}
	p := clock("ok", "", 1.8, "de.pool.ntp.org")
	p.shows("Uhrzeit", "13:01:02", "synchron mit de.pool.ntp.org · Abweichung 2 ms")
	p.has(`data-time-status="ok"`, "data-ad-clock", "timeZone: 'Europe/Berlin'")
	b.problems().shows("Alles in Ordnung")
	// a stored answer still shows the time of now
	b.now = b.now.Add(30 * time.Second)
	b.tile("ad").shows("13:01:32")

	clock("warn", "Die Uhr weicht um 2,5 s ab.", 2500.0, "de.pool.ntp.org").shows("Abweichung 2,5 s (Uhr geht vor)", "Die Uhr weicht um 2,5 s ab.")
	b.problems().warns(false, "/apps/ad/domain", "PK95 AD: Die Uhr weicht um 2,5 s ab.")
	clock("error", "Kerberos scheitert.", -360000.0, "de.pool.ntp.org").shows("Abweichung 6 min 0 s (Uhr geht nach)")
	b.problems().warns(true, "/apps/ad/domain", "PK95 AD: Kerberos scheitert.")
	clock("unknown", "", nil, nil).shows("wird geprüft")
	b.problems().shows("Alles in Ordnung")
}

func TestActiveDirectoryNotSetUpYet(t *testing.T) {
	b := dashboardOf(t, "ad")
	b.answer("ad", adAnswers("unconfigured", false, nil))
	b.problems().warns(false, "/apps/ad/domain", "PK95 AD: Domäne noch nicht eingerichtet")
	if asked := b.asked("ad"); !slices.Equal(asked, []string{"/api/status"}) {
		t.Errorf("gefragt: %v", asked)
	}
	p := b.tile("ad")
	p.shows("Die Domäne ist noch nicht eingerichtet.", "Zum Einrichtungsassistenten")
	p.hides("Gruppenrichtlinien")
}

// ---- PK95 File, DynDNS, Time -------------------------------------------------------------------

func TestFileTile(t *testing.T) {
	b := dashboardOf(t, "file")
	b.answer("file", step{"/api/status": step{"state": "unconfigured"}})
	b.tile("file").shows("Der Dateiserver ist noch nicht eingerichtet.", "Zum Einrichtungsassistenten")
	b.problems().warns(false, "/apps/file/server", "PK95 File: Dateiserver noch nicht eingerichtet")
	b.answer("file", step{"/api/status": step{"state": "failed"}})
	b.problems().warns(true, "/apps/file/server", "PK95 File: Der Beitritt zur Domäne ist fehlgeschlagen.")

	b.answer("file", step{"/api/status": step{"state": "ready", "server": step{"fqdn": "files.ad.example.com"}}, "/api/dashboard": step{
		"shares": 1, "sessions": 1, "open_files": 3, "storage": step{"total_bytes": 100 << 30, "used_bytes": 92 << 30, "free_bytes": 8 << 30, "free_percent": 8.4},
		"snapshots": step{"count": 214, "last_ok": false}, "warnings": list{
			step{"level": "warning", "code": "soft_quota", "message": "Freigabe „Buchhaltung“: 93 % des Kontingents belegt."},
			step{"level": "critical", "code": "disk", "message": "Nur noch 8 % frei."}}}})
	p := b.tile("file")
	p.shows("files.ad.example.com", "Freigaben", "1", "Offene Dateien", "3", "Frei", "8,0 GB", "92,0 GB von 100,0 GB belegt, 8 % frei · 214 Vorgängerversionen", "(letzte fehlgeschlagen)")
	p.has(`data-tone="bad"`, `aria-label="92 % belegt"`)
	p = b.problems()
	p.warns(true, "/apps/file/server", "PK95 File: Nur noch 8 % frei.")
	p.warns(false, "/apps/file/shares", "Freigabe „Buchhaltung“: 93 % des Kontingents belegt.")
}

func TestDynDNSTile(t *testing.T) {
	b := dashboardOf(t, "dyndns")
	b.answer("dyndns", step{
		"/api/dashboard": step{"ipv4": "203.0.113.10", "ipv6": "", "ipv6_prefix": "2001:db8:1234:5600::/64", "last_ip_change_at": noon.Add(-2 * time.Hour).UnixMilli(),
			"entries": step{"total": 2, "ok": 1, "problems": 1}, "accounts": step{"auth_failed": 1}, "updates_24h": step{"ok": 5, "failed": 1}},
		"/api/status": step{"warnings": list{
			step{"level": "critical", "code": "blocked", "message": "Eintrag „nas.example.com“: Der Anbieter kennt den Namen nicht (nohost)."},
			step{"level": "critical", "code": "auth_failed", "message": "Konto „Beispiel“: Anmeldung abgelehnt."},
			step{"level": "warning", "code": "cgnat", "message": "Der Anschluss hat keine öffentliche IPv4-Adresse (CGNAT/DS-Lite)."},
			step{"level": "warning", "code": "mismatch", "message": "Die Quellen nennen verschiedene Adressen."}}}})
	p := b.tile("dyndns")
	p.shows("Einträge aktuell", "1 / 2", "Probleme", "1", "Aktualisiert (24 h)", "5 / 1 Fehler", "Letzter IP-Wechsel", "vor 2 Stunden", "IPv4", "203.0.113.10", "IPv6", "–", "Präfix",
		"2001:db8:1234:5600::/64", "1 Konto mit abgelehnter Anmeldung")
	p.has(`data-pk-tip="08.11.2026, 11:00"`)
	p = b.problems()
	p.warns(true, "/apps/dyndns/entries", "PK95 DynDNS: Eintrag „nas.example.com“")
	p.warns(true, "/apps/dyndns/accounts", "PK95 DynDNS: Konto „Beispiel“: Anmeldung abgelehnt.")
	p.warns(false, "/apps/dyndns/overview", "keine öffentliche IPv4-Adresse")
	p.hides("verschiedene Adressen") // stays on the overview of the app
}

func TestTimeTile(t *testing.T) {
	b := dashboardOf(t, "time")
	answer := step{"sync": step{"state": "synced", "reference": "ntp1.example.net", "stratum": 2, "offset_ms": 0.412}, "server": step{"state": "serving", "ipv4": "192.0.2.123"},
		"sources": step{"total": 3, "reachable": 2}, "clients": step{"active_24h": 27, "requests_24h": 48211, "dropped_24h": 12},
		"warnings": list{step{"level": "warning", "code": "source_unreachable", "message": "Zeitquelle „ntp.example.com“ ist nicht erreichbar."}}}
	b.answer("time", step{"/api/dashboard": answer})
	b.tile("time").shows("192.0.2.123", "Status", "Synchron", "Abweichung", "+0,412 ms", "Quellen erreichbar", "2 / 3", "Clients (24 h)", "27", "Referenz ntp1.example.net (Stratum 2) ·",
		"48.211 Anfragen in 24 h, 12 verworfen")
	b.problems().warns(false, "/apps/time/sources", "PK95 Time: Zeitquelle „ntp.example.com“ ist nicht erreichbar.")

	answer["server"] = step{"state": "unconfigured", "ipv4": ""}
	b.answer("time", step{"/api/dashboard": answer})
	b.tile("time").shows("Der Zeitserver hat noch keine eigene Adresse im LAN.", "Zur Einrichtung")
	p := b.problems()
	p.warns(false, "/apps/time/overview", "PK95 Time: Zeitserver noch nicht eingerichtet")
	p.hides("Zeitquelle")
}

func TestNextMaintenanceIsLocal(t *testing.T) {
	now := time.Date(2026, 11, 13, 1, 0, 0, 0, time.UTC) // 02:00 in Berlin
	for at, want := range map[string]string{"03:30": "heute 03:30", "01:30": "morgen 01:30", "02:00": "morgen 02:00", "kaputt": "", "24:00": ""} {
		if got := nextMaintenance(at, now); got != want {
			t.Errorf("%s: %q statt %q", at, got, want)
		}
	}
}

func TestNumbersOnTheTiles(t *testing.T) {
	ms := func(v float64) *float64 { return &v }
	for got, want := range map[string]string{
		format.Drift(nil): "–", format.Drift(ms(-1.2)): "−1,20 ms", format.Drift(ms(250)): "+250,0 ms", format.Drift(ms(1500)): "+1,50 s", format.Drift(ms(-125000)): "−2 min 5 s",
		availability(ms(100)): "100 %", availability(ms(99.99)): "99,99 %", availability(nil): "–",
		format.Millions(1234567): "1,2 Mio.", format.Millions(48211): "48.211", shorten("abcdef", 3): "abc...", reached(20): "Mindestens 20 Länder erreicht", reached(1): "1 Land erreicht",
	} {
		if got != want {
			t.Errorf("%q statt %q", got, want)
		}
	}
}
