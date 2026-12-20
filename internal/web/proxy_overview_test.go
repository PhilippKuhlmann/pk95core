package web

import (
	"context"
	"html"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// entry is an entry of a top list.
func entry(key string, count int) step { return step{"key": key, "count": count} }

// accessStats are the figures of the last 24 hours.
func accessStats() step {
	return step{"range": "24h", "from": earlier(24 * time.Hour), "to": noon.UnixMilli(), "computed_at": noon.UnixMilli(), "bucket_ms": 3600000,
		"requests": 12, "visitors": 3, "bytes": 5000, "bytes_in": 300, "upload_since": 0, "errors_4xx": 1, "errors_5xx": 0, "bots": 2, "avg_ms": 12, "p95_ms": 40,
		"series": list{step{"ts": earlier(time.Hour), "requests": 12, "s2xx": 10, "s3xx": 1, "s4xx": 1, "s5xx": 0, "bytes": 5000, "bytes_in": 300}},
		"hosts":  list{entry("app.example.de", 10), entry("scan.example.de", 2)}, "paths": list{entry("/", 12)}, "ips": list{entry("198.51.100.4", 12)},
		"countries": list{step{"key": "DE", "count": 11, "bytes": 4000}, step{"key": "LAN", "count": 1, "bytes": 1000}},
		"clients":   list{}, "protos": list{}, "statuses": list{entry("200", 10)}, "referers": list{}}
}

func lockedOut() step {
	return step{"mode": "block", "blocked": list{"CN"}, "allowed": list{}, "guard": step{"enabled": true}, "bans_total": 1, "blocklist_networks": 0,
		"bans": list{step{"ip": "203.0.113.9", "created_at": noon.UnixMilli()}, step{"ip": "203.0.113.10", "created_at": earlier(24 * time.Hour)}}}
}

// overviewPages are the pages with the figures; a test changes them in the map it gets.
func overviewPages(t *testing.T) (*proxyApp, step) {
	w, d := proxyPages(t), accessStats()
	w.answer("proxy", step{"/api/stats": d, "/api/security": lockedOut()})
	return w, d
}

// askedFor are the requests for a path since the last time.
func (w *proxyApp) askedFor(path string) []string {
	return slices.DeleteFunc(w.asked("proxy"), func(uri string) bool { p, _, _ := strings.Cut(uri, "?"); return p != path })
}

func TestProxyOverview(t *testing.T) {
	w, _ := overviewPages(t)
	p := w.page("proxy", "overview")
	p.shows("Übersicht", "Stand 13:00", "24 Std.", "Alle Hosts", "Bots ausblenden", "Anfragen", "12", "davon 16,7 % Bots", "Besucher", "3", "Datenmenge", "↓ 5 KB", "Download", "↑ 300 B", "Upload",
		"Serverfehler", "0 %", "0 × 5xx, 1 × 4xx", "Antwortzeit (P95)", "40 ms", "im Schnitt 12 ms", "Gesperrte Adressen", "1", "dazu 1 Land", "Anfragen im Zeitverlauf", "Datenmenge im Zeitverlauf",
		"Herkunft der Anfragen", "Deutschland", "Lokales Netz", "Länder", "Hosts", "scan.example.de", "unbekannt", "Pfade", "IP-Adressen", "Clients", "Keine Daten", "Statuscodes", "Verweise")
	p.times(1, "unbekannt<span")
	p.hides("Web-Firewall heute", "Upload seit")
	p.has(`data-tip="08.11. 12:00 bis 13:00`+"\n12 gesamt\n10 2xx Erfolg\n1 3xx Weiterleitung\n1 4xx Client-Fehler\n0 5xx Server-Fehler\n5 KB Download\"", "<td>300 B</td>",
		`x-data="proxyWorldMap({"DE":11,"LAN":1}, {"DE":"Deutschland"}, 12, "/apps/proxy/log?country=__C__\u0026from=`, "wire:key=\"map-",
		// the range looks chosen at once, the figures dim for it and the filters, but never for the poll
		`data-segments="joined"`, `wire:target="setRange"`, `wire:target="setRange, host, hideBots, retry" data-loading-area`, `wire:target="host"`, "wire:poll.30s", "Lange Zeiträume brauchen etwas …")
	p.times(1, "data-loading-area")
	p.lacks(`wire:target="$refresh"`)

	p.call("setRange", "1h").has("wire:poll.10s")
	p.call("setRange", "90d").want("range", "24h")
	w.asked("proxy")
	p.send(step{"host": "app.example.de", "hideBots": true}).shows("ohne Bots")
	same(t, w.askedFor("/api/stats"), []string{"/api/stats?hide_bots=1&host=app.example.de&range=24h"})
	p.hides("scan.example.de")

	p = w.open("/apps/proxy/overview?range=100y&host=weg.example.de&hide_bots=1", "proxy.overview")
	p.want("range", "24h")
	p.want("hideBots", true)
	p.has(choice("weg.example.de"), choice("alt.example.de"))
}

func TestProxyOverviewWithoutFigures(t *testing.T) {
	w, d := overviewPages(t)
	d["requests"] = 0
	p := w.page("proxy", "overview")
	p.shows("In diesem Zeitraum gab es keine Zugriffe", "Wähle einen längeren Zeitraum oder entferne die Filter.")
	p.hides("Anfragen im Zeitverlauf")
	w.hosts = nil
	w.refresh()
	p.call("$refresh").shows("Sobald ein Host eingerichtet ist", "Host einrichten")

	w.answer("proxy", step{"/api/stats": 500, "/api/security": 500, "/api/hosts": 500})
	p.call("$refresh").shows("Statistik konnte nicht geladen werden")
	p.hides("Anfragen im Zeitverlauf", "Erneut laden", "Stand")

	d["requests"], d["avg_ms"], d["p95_ms"], d["upload_since"] = 12, nil, 1250.4, earlier(time.Hour)
	security := lockedOut()
	security["mode"], security["allowed"], security["blocklist_networks"], security["guard"] = "allow", list{"DE", "AT"}, 4500, step{"enabled": false}
	w.answer("proxy", step{"/api/stats": d, "/api/security": security})
	p.call("$refresh").shows("Upload seit 08.11., 12:00", "1,25 s", "im Schnitt –", "nur 2 Länder frei, 4.500 Netze aus Blocklisten, Automatik aus")
	p.hides("unbekannt") // without the hosts nobody knows
}

func TestProxyOverviewGivesLongRangesMoreTime(t *testing.T) {
	w, d := overviewPages(t)
	var left time.Duration
	tooSlow := false
	w.answer("proxy", step{"/api/stats": func(r *http.Request) any {
		until, _ := r.Context().Deadline()
		if left = time.Until(until).Round(time.Second); tooSlow {
			return context.DeadlineExceeded
		}
		return d
	}})
	p := w.page("proxy", "overview")
	usual := left
	for _, span := range []string{"1h", "7d", "30d"} {
		want := usual
		if span != "1h" {
			want = 30 * time.Second
		}
		if p.call("setRange", span); left != want {
			t.Errorf("%s: %v statt %v", span, left, want)
		}
	}
	if usual >= 30*time.Second {
		t.Errorf("sonst %v", usual)
	}

	tooSlow = true
	p.call("$refresh").shows("Statistik braucht zu lange", "Die Statistik für 30 Tage braucht gerade zu lange. Bitte gleich noch einmal versuchen.", "Erneut laden")
	p.has("data-stats-timeout", `wire:click="retry"`, `data-tip="App nicht erreichbar (`)
	p.hides("Statistik konnte nicht geladen werden", "App nicht erreichbar")
	tooSlow = false
	p.call("retry").shows("Anfragen im Zeitverlauf")
	p.hides("braucht gerade zu lange")
}

// A section ends where the panel says, not after the usual time: the night the clocks go back has an hour more.
func TestProxyOverviewWhenTheClocksGoBack(t *testing.T) {
	w, d := overviewPages(t)
	from, until := time.Date(2026, 10, 24, 22, 0, 0, 0, time.UTC).UnixMilli(), time.Date(2026, 10, 25, 2, 0, 0, 0, time.UTC).UnixMilli()
	maps.Copy(d, step{"range": "7d", "from": from, "to": until, "computed_at": until, "bucket_ms": 3 * 3600000, "requests": 40, "bytes": 8000, "bytes_in": 2048, "upload_since": from + 3*3600000 + 1800000,
		"series": list{step{"ts": from, "end": until, "requests": 40, "s2xx": 40, "s3xx": 0, "s4xx": 0, "s5xx": 0, "bytes": 8000, "bytes_in": 2048}}})
	p := w.page("proxy", "overview")
	p.has("<g class=\"group\" data-tip=\"25.10. 00:00 bis 03:00\n40 gesamt\n", "data-tip=\"25.10. 00:00 bis 03:00\n2 KB Upload\"", "<td>2 KB</td></tr>")
	p.lacks("25.10. 00:00 bis 02:00", "noch nicht erfasst")

	d["upload_since"] = until
	p.call("$refresh").has("– noch nicht erfasst", "<td>–</td></tr>")
}

// topLinks are the links of the top lists.
func (p *screen) topLinks() []string {
	var out []string
	for part := range strings.SplitSeq(p.html, `<a href="`) {
		if href, rest, ok := strings.Cut(part, `"`); ok && strings.Contains(rest[:min(80, len(rest))], "data-top-link") {
			out = append(out, html.UnescapeString(href))
		}
	}
	return out
}

func TestProxyOverviewLinksTheLog(t *testing.T) {
	w, d := overviewPages(t)
	maps.Copy(d, step{"from": 1796500000000, "paths": list{entry("/wp login.php", 12)}, "clients": list{entry("Firefox", 9), entry("", 3)}, "protos": list{entry("HTTP/3.0", 8), entry("HTTP/1.1", 4)},
		"referers": list{entry("https://www.example.org/a?b=c&d", 2)}})
	links := func(version, query string) []string {
		w.exec(`UPDATE installed_apps SET version = ? WHERE app_id = 'proxy'`, version)
		return w.open("/apps/proxy/overview"+query, "proxy.overview").topLinks()
	}
	same(t, links("1.10.2", "?range=7d&hide_bots=1"), []string{
		"/apps/proxy/log?country=DE&from=1796500000000&hide_bots=1", "/apps/proxy/log?country=LAN&from=1796500000000&hide_bots=1",
		"/apps/proxy/log?from=1796500000000&hide_bots=1&host=app.example.de", "/apps/proxy/log?from=1796500000000&hide_bots=1&host=scan.example.de",
		"/apps/proxy/log?from=1796500000000&hide_bots=1&path=%2Fwp+login.php", "/apps/proxy/log?from=1796500000000&hide_bots=1&ip=198.51.100.4",
		"/apps/proxy/log?client=Firefox&from=1796500000000&hide_bots=1", // an unknown client is no link
		"/apps/proxy/log?from=1796500000000&hide_bots=1&proto=HTTP%2F3.0", "/apps/proxy/log?from=1796500000000&hide_bots=1&proto=HTTP%2F1.1",
		"/apps/proxy/log?from=1796500000000&hide_bots=1&status=200", "/apps/proxy/log?from=1796500000000&hide_bots=1&referer=https%3A%2F%2Fwww.example.org%2Fa%3Fb%3Dc%26d"})

	// a chosen host goes along
	if got := links("1.10.2", "?host=app.example.de"); !slices.Contains(got, "/apps/proxy/log?from=1796500000000&host=app.example.de&proto=HTTP%2F3.0") || slices.Contains(got, "/apps/proxy/log?from=1796500000000&host=app.example.de") {
		t.Errorf("Links mit Host: %v", got)
	}

	// an older Proxy would ignore these filters: a path is a search then, the rest no link
	got := strings.Join(links("1.10.1", ""), "\n")
	if strings.Contains(got, "proto=") || strings.Contains(got, "referer=") || strings.Contains(got, "path=") || !strings.Contains(got, "q=%2Fwp+login.php") || !strings.Contains(got, "client=Firefox") {
		t.Errorf("1.10.1: %s", got)
	}
	if got := strings.Join(links("1.2.0", ""), "\n"); strings.Contains(got, "client=") {
		t.Errorf("1.2.0: %s", got)
	}
	if got := strings.Join(links("dev", ""), "\n"); !strings.Contains(got, "proto=") {
		t.Errorf("dev: %s", got)
	}
}

func TestProxyOverviewWebFirewall(t *testing.T) {
	w, _ := overviewPages(t)
	host := step{"host_id": 1, "domain": "app.example.de", "mode": "detect", "error": ""}
	w.answer("proxy", step{"/api/waf/status": step{"module": true, "rules_loaded": true, "error": "", "hosts": list{host}}, "/api/waf/stats": step{"hits": 37, "blocks": 4}})
	p := w.page("proxy", "overview")
	p.shows("Web-Firewall heute", "Blockiert", "4", "Nur erkannt", "33", "IP-Sperren", "1", "Anfragen")
	p.has("data-waf-blocked>4<", "data-waf-detected>33<", "data-waf-bans>1<", `href="/apps/proxy/waf?tab=protokoll&action=block"`, `href="/apps/proxy/waf?tab=protokoll&action=detect"`, `href="/apps/proxy/waf?tab=uebersicht"`)
	p.hides("Letzte Blocks", "Häufigste Regeln heute")
	w.asked("proxy")
	p.call("$refresh")
	if asked := w.askedFor("/api/waf/stats"); len(asked) > 0 {
		t.Errorf("noch einmal gefragt: %v", asked)
	}

	// nowhere switched on: the way to the settings instead of figures, at once
	host["mode"] = "off"
	p.call("$refresh").shows("Web-Firewall: auf keinem Host eingeschaltet.", "Einstellungen")
	p.has(`href="/apps/proxy/waf?tab=einstellungen"`)
	p.lacks("data-waf-blocked")

	// without figures the card stays, empty
	host["mode"] = "block"
	w.answer("proxy", step{"/api/waf/stats": 500, "/api/security": 500})
	p.call("$refresh").shows("Web-Firewall heute", "–", "–", "–", "Anfragen")
	p.has("data-waf-blocked>–<", "data-waf-bans>–<")

	// Caddy without the module, and a Proxy that knows none
	for _, status := range []any{step{"rules_loaded": false, "error": "Caddy ohne WAF-Modul"}, 404} {
		w.answer("proxy", step{"/api/waf/status": status})
		p.call("$refresh").shows("Anfragen")
		p.hides("Web-Firewall")
	}
}
