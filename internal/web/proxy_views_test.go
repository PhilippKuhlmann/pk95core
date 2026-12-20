package web

import (
	"fmt"
	"strings"
	"testing"
)

// dayOf is a day of a host with page views, visitors and requests.
func dayOf(date string, pages, visitors, requests int, estimated bool) step {
	return step{"date": date, "pages": pages, "visitors": visitors, "requests": requests, "estimated": estimated}
}

func sumOf(pages, visitors, requests int) step {
	return step{"pages": pages, "visitors": visitors, "requests": requests}
}

// dailyViews are the page views of a week. Pages are counted since its last day.
func dailyViews() step {
	return step{"days": list{"2026-11-08", "2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13", "2026-11-14"}, "since_page_tracking": "2026-11-14", "computed_at": noon.UnixMilli(), "hosts": list{
		step{"host": "alt.example.de", "host_type": "configured", "total": sumOf(0, 3, 12), "series": list{dayOf("2026-11-14", 0, 3, 12, false)}},
		step{"host": "app.example.de", "host_type": "configured", "total": sumOf(812, 41, 15230), "series": list{dayOf("2026-11-08", 110, 6, 2000, true), dayOf("2026-11-09", 120, 7, 2300, true), dayOf("2026-11-10", 115, 5, 2100, true),
			dayOf("2026-11-11", 130, 8, 2400, true), dayOf("2026-11-12", 117, 4, 2230, true), dayOf("2026-11-13", 120, 4, 2100, true), dayOf("2026-11-14", 100, 7, 2100, false)}},
		step{"host": "doku.example.de", "host_type": "configured", "total": sumOf(35, 9, 410), "series": list{dayOf("2026-11-12", 10, 3, 120, true), dayOf("2026-11-13", 20, 4, 200, true), dayOf("2026-11-14", 5, 2, 90, false)}},
	}}
}

func visitorOf(ip, country string, clients list, pages, requests int, first, last int64, paths list, more step) step {
	v := step{"ip": ip, "country": country, "clients": clients, "is_bot": false, "pages": pages, "requests": requests, "first": first, "last": last, "paths": paths, "paths_truncated": false}
	for k, value := range more {
		v[k] = value
	}
	return v
}

func pathOf(at int64, method, path string, status int, client string) step {
	return step{"ts": at, "method": method, "path": path, "status": status, "client": client, "referer": ""}
}

// dayVisitors are four visitors of app.example.de on 14.11.
func dayVisitors() step {
	return step{"host": "app.example.de", "host_type": "configured", "date": "2026-11-14", "estimated": false, "pages_only": true, "total_visitors": 4, "visitors_truncated": false, "visitors": list{
		visitorOf("198.51.100.147", "DE", list{"Chrome"}, 3, 40, 1794640443000, 1794641500000, list{pathOf(1794640443000, "GET", "/login", 200, "Chrome")}, nil),
		visitorOf("10.0.0.134", "LAN", list{"Safari", "Firefox"}, 9, 60, 1794636131000, 1794681900000, list{pathOf(1794681900000, "GET", "/docs/backup?x=1", 304, "Safari"), pathOf(1794636131000, "GET", "/docs/setup", 200, "Safari")}, nil),
		visitorOf("203.0.113.50", "DE", list{"Firefox"}, 1, 4, 1794682800000, 1794682802000, list{pathOf(1794682800000, "GET", "/", 200, "Firefox")}, nil),
		visitorOf("203.0.113.200", "NL", list{"curl/8.0"}, 0, 120, 1794622320000, 1794622499000, list{pathOf(1794622320000, "GET", "/wp-login.php", 404, "curl/8.0"), pathOf(1794622321000, "GET", "/.env", 404, "curl/8.0"),
			pathOf(1794622322000, "POST", "/xmlrpc.php", 404, "curl/8.0")}, step{"paths_truncated": true}),
		visitorOf(" ", "DE", nil, 1, 1, 0, 0, nil, nil), // without an address: nobody
	}}
}

func viewsPages(t *testing.T) *proxyApp {
	w := proxyPages(t)
	w.answer("proxy", step{"/api/hosts/daily": dailyViews(), "/api/hosts/visitors": dayVisitors()})
	return w
}

// inOrder checks that the parts follow each other in the markup.
func (p *screen) inOrder(parts ...string) {
	p.b.t.Helper()
	rest := p.html
	for _, part := range parts {
		_, after, ok := strings.Cut(rest, part)
		if !ok {
			p.b.t.Errorf("%q fehlt oder steht zu früh", part)
			return
		}
		rest = after
	}
}

func TestProxyViews(t *testing.T) {
	w := viewsPages(t)
	p := w.page("proxy", "views")
	p.shows("Aufrufe", "Echte Seitenaufrufe pro Host und Tag · Stand 13:00", "Ohne Bots.", "Seitenaufrufe werden seit 14.11.2026 gezählt, frühere Tage sind geschätzt ( kursiv ).",
		"Seitenaufrufe pro Host und Tag, letzte 7 Tage", "Sa 14.11.", "app.example.de", "812", "doku.example.de", "35", "alt.example.de", "0", "wenig", "viel Seitenaufrufe pro Tag")
	// most page views first, with sums of each day and of all
	p.inOrder(">app.example.de</a>", ">doku.example.de</a>", ">alt.example.de</a>", `<td class="px-2 py-2">105</td>`, `<td class="px-3 py-2">847</td>`)
	// the biggest number has the strongest color, an estimated day is italic and says so
	p.has("bg-cerulean-500 text-white dark:bg-cerulean-500 italic", `data-tip="Geschätzt, vor Einführung der Seitenzählung"`, `<span class="sr-only">, geschätzt, vor Einführung der Seitenzählung</span>`,
		`data-tip="08.11.: keine Aufrufe"`, `href="/apps/proxy/log?host=app.example.de"`, "wire:poll.60s")
	// each number is a button, its tip names the rest
	p.has(`wire:click="showVisitors("app.example.de", "2026-11-14")"`, "data-tip=\"14.11.: 100 Seitenaufrufe, 7 Besucher, 2.100 Zugriffe\nBesucher anzeigen\"", `aria-label="app.example.de, 14.11.: 100 Seitenaufrufe. Besucher anzeigen"`)
	p.times(11, "data-visitors-cell")
	same(t, w.askedFor("/api/hosts/daily"), []string{"/api/hosts/daily?days=7&hide_bots=1"})

	// the switches leave the numbers, another range asks again
	p.call("setMetric", "visitors").has(`<td class="px-3 py-2">53</td>`)
	p.shows("Besucher pro Host und Tag, letzte 7 Tage")
	p.call("sortBy", "host").want("dir", "asc")
	p.inOrder(`aria-sort="ascending"`, ">alt.example.de</a>", ">app.example.de</a>", ">doku.example.de</a>")
	p.call("sortBy", "host").inOrder(`aria-sort="descending"`, ">doku.example.de</a>", ">app.example.de</a>", ">alt.example.de</a>")
	p.call("sortBy", "2026-11-13").inOrder(">app.example.de</a>", ">doku.example.de</a>", ">alt.example.de</a>") // 4 each: the sum decides
	p.set("host", " doku.example.de ").has(">doku.example.de</a>")
	p.lacks(">app.example.de</a>")
	p.set("host", "weg.example.de").shows("Für weg.example.de gibt es in diesem Zeitraum keine Aufrufe.")
	p.has(choice("weg.example.de"))
	if asked := w.askedFor("/api/hosts/daily"); len(asked) > 0 {
		t.Errorf("noch einmal gefragt: %v", asked)
	}
	p.call("setDays", 30).want("days", 30.0)
	same(t, w.askedFor("/api/hosts/daily"), []string{"/api/hosts/daily?days=30&hide_bots=1"})
	p.call("setDays", 5).call("setMetric", "bytes").call("sortBy", "x").want("days", 7.0)
	p.want("metric", "pages")
	p.want("sort", "total")

	// so do the values of an address
	p = w.open("/apps/proxy/views?days=5&metric=bytes&sort=gestern&dir=hoch", "proxy.views")
	p.want("days", 7.0)
	p.want("metric", "pages")
	p.want("sort", "total")
	p.want("dir", "desc")
	p = w.open("/apps/proxy/views?days=30&metric=requests&sort=host&dir=asc&host=app.example.de", "proxy.views")
	p.shows("Zugriffe pro Host und Tag, letzte 30 Tage")
	p.lacks(">doku.example.de</a>")
}

func TestProxyViewsWithoutNumbers(t *testing.T) {
	w := viewsPages(t)
	w.answer("proxy", step{"/api/hosts/daily": step{"days": list{"2026-11-14"}, "hosts": list{}}})
	p := w.page("proxy", "views")
	p.shows("In diesem Zeitraum gibt es keine Aufrufe.")
	p.lacks("data-views-table", "Seitenaufrufe werden seit")
	w.answer("proxy", step{"/api/hosts/daily": 500})
	p.call("$refresh").shows("Aufrufe konnten nicht geladen werden")
	w.answer("proxy", step{"/api/hosts/daily": nil})
	p.call("$refresh").shows("Braucht PK95 Proxy 1.4.0", "Aktualisiere PK95 Proxy unter App-Details.")
	p.lacks("data-views-table")
}

func TestProxyViewsLeaveOutHiddenClients(t *testing.T) {
	w := viewsPages(t)
	w.setting("proxy_log_hidden_clients", list{"Uptime-Monitor", "curl/8.0"})
	p := w.page("proxy", "views")
	p.shows("Ohne Bots und ohne 2 ausgeblendete Clients", "Uptime-Monitor, curl/8.0", "ändern unter Zugriffe", ").")
	p.has(`href="/apps/proxy/log"`)
	same(t, w.askedFor("/api/hosts/daily"), []string{"/api/hosts/daily?days=7&exclude_client=Uptime-Monitor&exclude_client=curl%2F8.0&hide_bots=1"})
	w.setting("proxy_log_hidden_clients", list{"curl/8.0"})
	p.call("$refresh").shows("Ohne Bots und ohne den ausgeblendeten Client", "curl/8.0")
}

// Names without a host of their own come last, also with the most page views.
func TestProxyViewsOfUnknownNames(t *testing.T) {
	w := viewsPages(t)
	d := dailyViews()
	for i, name := range []string{"", "old.example.de", "203.0.113.9"} {
		pages := []int{900, 7, 4}[i]
		d["hosts"] = append(d["hosts"].(list), step{"host": name, "host_type": []string{"none", "unknown", "ip"}[i], "total": sumOf(pages, 2, 50), "series": list{dayOf("2026-11-14", pages, 2, 50, false)}})
	}
	v := dayVisitors()
	v["host"], v["host_type"], v["total_visitors"], v["visitors_truncated"] = "", "none", 1234, true
	w.answer("proxy", step{"/api/hosts/daily": d, "/api/hosts/visitors": v})
	p := w.page("proxy", "views")
	p.inOrder(">app.example.de</a>", ">alt.example.de</a>", "data-other-hosts", "ohne Host-Header", ">old.example.de</a>", ">203.0.113.9</a>")
	p.times(1, "data-other-hosts")
	p.times(1, ">ohne Host / direkte IP</span>") // the one without a name says it itself
	p.has(`data-host-type="unknown">unbekannter Name</span>`, `wire:click="showVisitors("", "2026-11-14")"`)
	p.lacks(`?host="`, choice(""))
	p.call("sortBy", "host").inOrder(">doku.example.de</a>", "data-other-hosts", "ohne Host-Header", ">203.0.113.9</a>", ">old.example.de</a>")

	p.call("showVisitors", "", "2026-11-14").want("visitHost", "")
	p.shows("ohne Host-Header · Sa 14.11.", "ohne Host / direkte IP", "Kein eingerichteter Host.", "Gezeigt werden die 4 Besucher mit den meisten Aufrufen, insgesamt waren es 1.234.")
	same(t, w.askedFor("/api/hosts/visitors"), []string{"/api/hosts/visitors?date=2026-11-14&hide_bots=1&host=&pages_only=1"})
	p.has(`href="/apps/proxy/log?day=2026-11-14&ip=198.51.100.147"`)
}

func TestProxyVisitors(t *testing.T) {
	w := viewsPages(t)
	w.setting("automation_public_ip", "203.0.113.50")
	// PK95 DNS knows the address of the own network: the name of the client comes before the one it resolves to
	w.install("dns", "running", nil)
	w.answer("dns", step{"/api/clients": step{"clients": list{step{"id": 1, "name": "mac", "ids": list{"10.0.0.134", "aa:bb:cc:dd:ee:ff"}}}, "recent": list{step{"ip": "10.0.0.134", "hostname": "macbook.example.de", "name": ""}}}})
	p := w.page("proxy", "views")
	p.call("showVisitors", "app.example.de", "2026-11-14")
	p.has(`role="dialog" aria-modal="true"`)
	p.shows("app.example.de · Sa 14.11.", "Nur Seitenaufrufe", "Alle Zugriffe", "4 Besucher · 13 Seitenaufrufe · 224 Zugriffe", "Ohne Bots. Die Hinweise an einem Besucher sind Beobachtungen, keine Bewertung.",
		"10.0.0.134", "· mac", "Lokales Netz", "Safari, Firefox · 07:02:11–19:45:00 Uhr", "198.51.100.147", "🇩🇪 Deutschland", "203.0.113.50", "eigene öffentliche IP", "203.0.113.200", "Niederlande",
		"Viele Zugriffe, wenige Seiten", "Nur Fehlerstatus", "Typische Scanner-Pfade")
	// the paths, oldest first; what is cut says so
	p.inOrder("/docs/setup", "/docs/backup?x=1", "/wp-login.php", "/.env", "/xmlrpc.php", "data-paths-truncated")
	p.times(1, "data-paths-truncated")
	p.times(3, "data-visitor-hint")
	p.times(1, "eigene öffentliche IP")
	p.has(`href="/apps/proxy/log?day=2026-11-14&host=app.example.de&ip=198.51.100.147"`, `In Zugriffe öffnen</a>`, `wire:click="hideClient("curl/8.0")"`)
	p.lacks("data-visitors-estimated", "wire:poll", "data-visit-host-type", "data-visitors-truncated")

	// all requests are another question, asked once
	p.set("visitAll", true).call("$refresh")
	same(t, w.askedFor("/api/hosts/visitors"), []string{"/api/hosts/visitors?date=2026-11-14&hide_bots=1&host=app.example.de&pages_only=1", "/api/hosts/visitors?date=2026-11-14&hide_bots=1&host=app.example.de&pages_only=0"})
	p.call("closeVisitors").lacks("data-modal")
	p.has("wire:poll.60s")
	p.call("showVisitors", "app.example.de", "2026-11-14").want("visitAll", false)

	// without PK95 DNS there are no names, and it resolves what has no client
	w.answer("dns", step{"/api/clients": step{"clients": list{}, "recent": list{step{"ip": "10.0.0.134", "hostname": "macbook.example.de.", "name": ""}}}})
	p.call("$refresh").shows("· macbook.example.de")
	w.exec(`UPDATE installed_apps SET status = 'stopped' WHERE app_id = 'dns'`)
	p.call("$refresh").lacks("data-ip-name")
}

func TestProxyVisitorsOfAnEstimatedDay(t *testing.T) {
	w := viewsPages(t)
	p := w.page("proxy", "views")
	w.answer("proxy", step{"/api/hosts/visitors": nil})
	p.call("showVisitors", "app.example.de", "2026-11-13").shows("Seitenaufrufe an diesem Tag geschätzt", "„Nur Seitenaufrufe“ listet hier nur Besucher mit geschätzten Seitenaufrufen.", "Braucht PK95 Proxy 1.5.0")
	p.lacks("data-visitors-summary")
	p.call("showVisitors", "app.example.de", "gestern").want("visitDate", "2026-11-13")
	p.set("visitAll", true).hides("listet hier nur Besucher")

	w.answer("proxy", step{"/api/hosts/visitors": refusal{500, step{"error": "Die Datenbank ist gesperrt."}}})
	p.call("$refresh").shows("Besucher konnten nicht geladen werden", "Die Datenbank ist gesperrt.")
	w.answer("proxy", step{"/api/hosts/visitors": step{"visitors": nil}})
	p.call("$refresh").shows("0 Besucher · 0 Seitenaufrufe · 0 Zugriffe", "An diesem Tag gab es keine Besucher.")
	p.set("visitAll", false).shows("An diesem Tag gab es keine Besucher mit Seitenaufrufen.")
	w.answer("proxy", step{"/api/hosts/visitors": step{"visitors": list{visitorOf("198.51.100.4", "", nil, 0, 1, 0, 0, nil, step{"is_bot": true})}}})
	p.call("$refresh").shows("Als Bot erkannt", "Client unbekannt · ––– Uhr", "Keine Pfade übermittelt.")
}

// A client hidden in the dialog is left out everywhere.
func TestProxyVisitorsHideClients(t *testing.T) {
	w := viewsPages(t)
	p := w.page("proxy", "views")
	p.call("showVisitors", "app.example.de", "2026-11-14").call("hideClient", "curl/8.0").notice("success", "„curl/8.0“ ist ausgeblendet, auch in den Zugriffen und Aufrufen.")
	p.shows("Ohne Bots und ohne den ausgeblendeten Client curl/8.0.")
	asked := w.askedFor("/api/hosts/visitors")
	same(t, asked[len(asked)-1], "/api/hosts/visitors?date=2026-11-14&exclude_client=curl%2F8.0&hide_bots=1&host=app.example.de&pages_only=1")
	p.call("hideClient", "a, b").notice("error", "„a, b“ enthält ein Komma und lässt sich deshalb nicht ausblenden.")
	same(t, w.hiddenOnes(), []string{"curl/8.0"})
	var many list
	for i := range 20 {
		many = append(many, fmt.Sprint("Client ", i))
	}
	w.setting("proxy_log_hidden_clients", many)
	p.call("hideClient", "noch einer").notice("error", "Höchstens 20 Clients lassen sich ausblenden.")
}
