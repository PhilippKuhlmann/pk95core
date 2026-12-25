package web

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// logRow is an entry of the access log.
func logRow(id int) step {
	return step{"id": id, "ts": noon.UnixMilli(), "host": "app.example.de", "method": "GET", "path": "/login", "proto": "HTTP/2.0", "status": 404, "bytes": 512, "bytes_in": 0, "duration_ms": 3.2,
		"ip": "198.51.100.4", "country": "DE", "client": "Firefox", "is_bot": false, "ua": "Mozilla/5.0", "referer": ""}
}

// logPages are the pages with one entry in the access log and two clients.
func logPages(t *testing.T) *proxyApp {
	w, _ := overviewPages(t)
	w.answer("proxy", step{"/api/requests": list{logRow(99)},
		"/api/requests/clients": step{"range": "24h", "clients": list{step{"client": "Uptime-Monitor", "count": 2880}, step{"client": "Firefox", "count": 12}}}})
	return w
}

// version says which version of PK95 Proxy runs.
func (w *proxyApp) version(v string) {
	w.exec(`UPDATE installed_apps SET version = ? WHERE app_id = 'proxy'`, v)
}

// filters is what the latest request for the log asked for.
func (w *proxyApp) filters() url.Values {
	w.t.Helper()
	all := w.askedFor("/api/requests")
	if len(all) == 0 {
		w.t.Fatal("die Zugriffe wurden nicht geladen")
	}
	_, query, _ := strings.Cut(all[len(all)-1], "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		w.t.Fatal(err)
	}
	return q
}

// hiddenOnes is the remembered list of clients.
func (w *proxyApp) hiddenOnes() (names []string) {
	w.t.Helper()
	if _, err := w.server.store.State(w.t.Context(), "proxy_log_hidden_clients", &names); err != nil {
		w.t.Fatal(err)
	}
	return names
}

func TestProxyLog(t *testing.T) {
	w := logPages(t)
	p := w.page("proxy", "log")
	p.shows("Zugriffe", "Spalten", "Standard wiederherstellen", "Live", "Alle", "1 Std.", "Alle Hosts", "Alle Status", "Filter", "Tag", "HTTP-Version", "Land", "IP-Adresse", "Client", "Pfad", "exakt", "Verweis (genau)", "Bots ausblenden",
		"Zeit", "Status", "08.11. 13:00:00", "404", "GET", "app.example.de", "/login", "🇩🇪 198.51.100.4", "DE", "Firefox", "512 B", "3 ms")
	p.has("wire:poll.2s", `wire:key="req-99"`, `data-pk-tip="Deutschland"`, "border-t border-line md:overflow-x-auto", "data-filters-toggle")
	p.lacks("data-filter-chip", "data-exact-missing", "data-proto-disabled")
	same(t, w.filters(), url.Values{"limit": {"100"}})

	// the details, with the actions a small screen has no column for
	p.hides("Nur diese IP-Adresse")
	p.call("toggle", 99).shows("Protokoll", "HTTP/2.0", "Upload", "0 B", "🇩🇪 Deutschland", "Mozilla/5.0", "Verweis", "–", "Nur diese IP-Adresse", "Nur dieser Host", "Nur dieser Client", "Client „Firefox“ ausblenden")
	p.call("filterBy", "ip", "198.51.100.4").shows("IP: 198.51.100.4 ×")
	p.hides("Nur diese IP-Adresse")
	p.call("filterBy", "host", "app.example.de").call("filterBy", "q", "x").want("q", "")
	p.call("toggle", 99).call("toggle", 99).hides("Nur diese IP-Adresse")

	// newer rows stand out, only they
	p.lacks("bg-blue-soft")
	w.answer("proxy", step{"/api/requests": list{logRow(100), logRow(99)}})
	p.call("$refresh").times(2, "bg-blue-soft") // with its second line
	p.call("$refresh").lacks("bg-blue-soft")

	p.call("toggleLive").shows("Angehalten")
	p.lacks("wire:poll")

	many := list{}
	for i := range 100 {
		many = append(many, logRow(300-i))
	}
	w.answer("proxy", step{"/api/requests": many})
	p.call("$refresh").shows("Ältere laden")
	w.asked("proxy")
	for range 6 {
		p.call("older")
	}
	same(t, w.filters()["limit"], []string{"500"})
	p.hides("Ältere laden")

	w.answer("proxy", step{"/api/requests": list{}})
	p.call("$refresh").shows("Keine passenden Zugriffe", "Entferne einen Filter")
	p.call("clearAllFilters").shows("Keine passenden Zugriffe", "Hier erscheinen Anfragen")
	w.answer("proxy", step{"/api/requests": 500})
	p.call("$refresh").shows("Zugriffe konnten nicht geladen werden")
	p.hides("Keine passenden Zugriffe")
}

func TestProxyLogHidesClients(t *testing.T) {
	w := logPages(t)
	p := w.page("proxy", "log")
	p.has(`<option value="Uptime-Monitor" data-hint="2.880">Uptime-Monitor</option>`, `aria-label="Client Firefox ausblenden"`, "Clients ausblenden …")
	p.call("hideClient", "Uptime-Monitor").shows("Ohne Uptime-Monitor ×")
	same(t, w.filters()["exclude_client"], []string{"Uptime-Monitor"})
	same(t, w.hiddenOnes(), []string{"Uptime-Monitor"})

	// one parameter for each, none with a comma: the panel would split it
	p.call("hideClient", " curl ").call("hideClient", "curl").call("hideClient", "").shows("Ohne Uptime-Monitor ×", "Ohne curl ×", "Alle entfernen")
	same(t, w.filters()["exclude_client"], []string{"Uptime-Monitor", "curl"})
	p.call("hideClient", "curl, wget").notice("error", "„curl, wget“ enthält ein Komma und lässt sich deshalb nicht ausblenden.")
	p.call("showClient", "curl").call("onlyClient", "Firefox").shows("Nur Client: Firefox ×")
	same(t, w.filters()["client"], []string{"Firefox"})
	p.call("hideClient", "Firefox").want("client", "") // both at once would show nothing
	p.call("showAllClients").lacks("data-client-chip")
	if q := w.filters(); q.Has("client") || q.Has("exclude_client") {
		t.Errorf("gefragt: %v", q)
	}
	same(t, w.hiddenOnes(), []string{})

	// the list with several choices keeps the same rules, and hidden ones stay in it
	p.set("hidden", list{"Uptime-Monitor", "Firefox"}).shows("Ohne Uptime-Monitor ×", "Ohne Firefox ×")
	same(t, w.hiddenOnes(), []string{"Uptime-Monitor", "Firefox"})
	p.times(1, choice("Uptime-Monitor")) // not among those to show alone
	p.set("hidden", list{"Uptime-Monitor", "curl, wget"}).notice("error", "„curl, wget“ enthält ein Komma und lässt sich deshalb nicht ausblenden.")
	same(t, w.hiddenOnes(), []string{"Uptime-Monitor"})
	var many list
	for i := range 21 {
		many = append(many, fmt.Sprint("Client ", i))
	}
	p.set("hidden", many).notice("error", "Höchstens 20 Clients lassen sich ausblenden.")
	if n := len(w.hiddenOnes()); n != 20 {
		t.Errorf("%d ausgeblendet", n)
	}
	p.call("hideClient", "noch einer").notice("error", "Höchstens 20 Clients lassen sich ausblenden.")
}

func TestProxyLogRemembersHiddenClients(t *testing.T) {
	w := logPages(t)
	w.setting("proxy_log_hidden_clients", list{"Uptime-Monitor"})
	w.page("proxy", "log").shows("Ohne Uptime-Monitor ×")
	same(t, w.filters()["exclude_client"], []string{"Uptime-Monitor"})

	// a link with its own choice wins and changes nothing; its filters survive the second request that loads the page
	w.open("/apps/proxy/log?status=4xx&day=2026-11-20&q=%2Fadmin&hide[0]=Firefox", "proxy.log")
	same(t, w.filters(), url.Values{"limit": {"100"}, "status": {"4xx"}, "q": {"/admin"}, "exclude_client": {"Firefox"}, "from": {"1795129200000"}, "to": {"1795215600000"}})
	same(t, w.hiddenOnes(), []string{"Uptime-Monitor"})

	// an older Proxy ignores the parameter: it gets none, and the page says so
	w.answer("proxy", step{"/api/requests/clients": nil})
	p := w.page("proxy", "log")
	p.shows("Clients ausblenden: braucht PK95 Proxy 1.3.0", "1 ausgeblendeter Client wirkt erst mit PK95 Proxy 1.3.0, bis dahin sind alle Zugriffe zu sehen.", "Firefox")
	p.lacks("Clients ausblenden …", `aria-label="Client Firefox ausblenden"`)
	if q := w.filters(); q.Has("exclude_client") {
		t.Errorf("gefragt: %v", q)
	}

	// a failure is no old version: what the page knew stays
	w.answer("proxy", step{"/api/requests/clients": step{"clients": list{}}})
	p.call("$refresh").shows("Ohne Uptime-Monitor ×")
	w.answer("proxy", step{"/api/requests/clients": 500})
	p.call("$refresh").shows("Ohne Uptime-Monitor ×")
	same(t, w.filters()["exclude_client"], []string{"Uptime-Monitor"})
}

func TestProxyLogTakesLinks(t *testing.T) {
	w := logPages(t)
	p := w.open("/apps/proxy/log?proto=HTTP/3.0&referer=https://www.example.org/&path=/login&from=1796500000000", "proxy.log")
	p.shows("HTTP/3.0 ×", "Pfad: /login ×", "Verweis: https://www.example.org/ ×", "Seit 05.12., 20:46 ×", "Alle entfernen")
	p.has(`data-filter-chip="from"`, `wire:key="path-exact"`)
	p.lacks("data-exact-unsupported", "data-day-unsupported")
	same(t, w.filters(), url.Values{"limit": {"100"}, "proto": {"HTTP/3.0"}, "referer": {"https://www.example.org/"}, "path": {"/login"}, "from": {"1796500000000"}})
	p.call("clearFilter", "proto").call("clearFilter", "from").call("clearFilter", "host").call("clearFilter", "installedApp")
	p.lacks(`data-filter-chip="proto"`, `data-filter-chip="from"`)
	same(t, w.filters(), url.Values{"limit": {"100"}, "referer": {"https://www.example.org/"}, "path": {"/login"}})

	// a day is a span of its own, a rolling one beats a fixed start, nonsense counts as none
	for query, want := range map[string][3]string{"day=2026-11-14&from=1796500000000&range=7d": {"2026-11-14", "", ""}, "from=1796500000000&range=7d": {"", "7d", ""},
		"from=gestern": {}, "day=2026-13-45": {}, "range=100y": {}} {
		p := w.open("/apps/proxy/log?"+query, "proxy.log")
		p.want("day", want[0])
		p.want("range", want[1])
		p.want("from", want[2])
	}
	w.open("/apps/proxy/log?host=app.example.de&status=4xx&hide_bots=1", "proxy.log").has(`data-filters-set>1<`) // host and status are in sight
}

func TestProxyLogWithAnOlderProxy(t *testing.T) {
	w := logPages(t)
	w.version("1.10.1")
	p := w.open("/apps/proxy/log?proto=HTTP/3.0", "proxy.log")
	p.shows("HTTP-Version, exakter Pfad und Verweis brauchen PK95 Proxy 1.10.2.", "HTTP/3.0 ×", "Dieser Filter braucht PK95 Proxy 1.10.2, gezeigt werden alle Zugriffe.")
	p.has("data-proto-disabled", "data-exact-missing")
	for _, field := range []string{`<input type="checkbox"[^>]* disabled[^>]*data-path-exact`, `id="log-referer"[^>]* disabled`} {
		if !regexp.MustCompile(field).MatchString(p.html) {
			t.Errorf("nicht gesperrt: %s", field)
		}
	}
	p.lacks("data-day-unsupported")

	w.version("1.4.0")
	p = w.open("/apps/proxy/log?day=2026-11-14", "proxy.log")
	p.shows("Tag: Sa 14.11. ×", "Tagesfilter braucht PK95 Proxy 1.5.0, gezeigt werden alle Tage.")
	same(t, w.filters(), url.Values{"limit": {"100"}, "from": {"1794610800000"}, "to": {"1794697200000"}})
	for _, v := range []string{"1.5.0", "dev"} { // a build without a number: unknown, no hint
		w.version(v)
		w.open("/apps/proxy/log?day=2026-11-14", "proxy.log").hides("Tagesfilter braucht")
	}
}

func TestProxyLogSetsEveryFilter(t *testing.T) {
	w := logPages(t)
	p := w.page("proxy", "log")
	p.send(step{"host": "app.example.de", "status": "4xx", "proto": "HTTP/3.0", "country": " de ", "ip": " 198.51.100.4 ", "referer": "https://www.example.org/a?b=c&d", "hideBots": true, "q": "/wp"}, call("setRange", "24h"))
	p.want("country", "DE")
	p.shows("Host: app.example.de ×", "Status: 4xx Client-Fehler ×", "HTTP/3.0 ×", "🇩🇪 Land: Deutschland ×", "IP: 198.51.100.4 ×", "Pfad enthält: /wp ×", "Verweis: https://www.example.org/a?b=c&d ×", "Ohne Bots ×")
	p.lacks(`data-filter-chip="range"`) // its button shows it
	from := fmt.Sprint(w.now.Add(-24 * time.Hour).UnixMilli())
	same(t, w.filters(), url.Values{"limit": {"100"}, "host": {"app.example.de"}, "status": {"4xx"}, "proto": {"HTTP/3.0"}, "country": {"DE"}, "ip": {"198.51.100.4"}, "referer": {"https://www.example.org/a?b=c&d"},
		"hide_bots": {"1"}, "q": {"/wp"}, "from": {from}})

	// "exakt" takes the text along
	p.call("setPathExact", true).shows("Pfad: /wp ×")
	if q := w.filters(); q.Get("path") != "/wp" || q.Has("q") {
		t.Errorf("gefragt: %v", q)
	}
	p.call("setPathExact", true).call("setPathExact", false).want("q", "/wp")
	p.want("path", "")

	// a day replaces the span, "Alle" removes both
	p.set("day", "2026-11-14").shows("Tag: Sa 14.11. ×")
	p.want("range", "")
	p.set("day", "14.11.").want("day", "")
	p.set("day", "2026-11-14").call("setRange", "all").want("day", "")
	if q := w.filters(); q.Has("from") {
		t.Errorf("gefragt: %v", q)
	}
	p.call("hideClient", "curl").call("toggle", 99).call("clearAllFilters").lacks("data-filter-chip=", "data-client-chip=", "Nur diese IP-Adresse")
	same(t, w.filters(), url.Values{"limit": {"100"}})
	same(t, w.hiddenOnes(), []string{})
}

func TestProxyLogSuggests(t *testing.T) {
	w := logPages(t)
	d := accessStats()
	d["protos"], d["referers"], d["paths"] = list{entry("HTTP/2.0", 9), entry("HTTP/0.9", 1)}, list{entry("https://www.example.org/", 2), entry("", 5)}, list{entry("/login", 4)}
	d["statuses"], d["hosts"] = list{entry("404", 3)}, list{entry("scan.example.de", 2)}
	w.answer("proxy", step{"/api/stats": d})
	w.asked("proxy")
	p := w.open("/apps/proxy/log?status=418", "proxy.log")
	p.has(`<option value="/login">4</option>`, `<option value="https://www.example.org/">2</option>`, `<option value="198.51.100.4">12</option>`, `<option value="DE">Deutschland · 11</option>`,
		`<option value="HTTP/0.9" data-hint="1">HTTP/0.9</option><option value="HTTP/1.0">HTTP/1.0</option>`, choice("HTTP/3.0"), `data-hint="3">Status 404</option>`, `>Status 418</option>`, choice("scan.example.de"), choice("alt.example.de"))
	p.shows("Status: Status 418 ×")
	same(t, w.askedFor("/api/stats"), []string{"/api/stats?range=24h"})
	// the polls do not ask again within a minute, another span does
	p.call("$refresh").call("$refresh")
	if asked := w.askedFor("/api/stats"); len(asked) > 0 {
		t.Errorf("noch einmal gefragt: %v", asked)
	}
	p.call("setRange", "7d")
	same(t, w.askedFor("/api/stats"), []string{"/api/stats?range=7d"})

	w.answer("proxy", step{"/api/stats": 500, "/api/hosts": 500})
	p.call("$refresh").shows("/login", "Firefox")
}

func TestProxyLogColumns(t *testing.T) {
	w := logPages(t)
	w.exec(`INSERT INTO users (username, password) VALUES ('zweiter', 'x')`)
	columns := func(p *screen) (out []string) {
		for _, m := range regexp.MustCompile(`data-col="([a-z_]+)"`).FindAllStringSubmatch(p.html, -1) {
			out = append(out, m[1])
		}
		return out
	}
	usual := []string{"time", "status", "method", "host", "path", "ip", "client", "bytes", "duration"}
	p := w.page("proxy", "log")
	same(t, columns(p), usual)
	chosen := []string{"time", "status", "method", "host", "path", "proto", "ip", "bytes", "duration"}
	p.call("toggleColumn", "proto").call("toggleColumn", "client").call("toggleColumn", "nonsense")
	same(t, columns(p), chosen)

	// kept for this user and next to their other settings, not for another one
	same(t, columns(w.page("proxy", "log")), chosen)
	u, err := w.server.store.UserByName(t.Context(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM users WHERE username = 'zweiter' AND preferences IS NULL`); n != 1 {
		t.Error("ein anderer Benutzer bekam die Spalten auch")
	}
	if err := w.server.store.SetPreference(t.Context(), u.ID, "anderes", "bleibt"); err != nil {
		t.Fatal(err)
	}
	p.call("resetColumns")
	same(t, columns(p), usual)
	if u, _ = w.server.store.User(t.Context(), u.ID); len(u.Preferences) != 1 {
		t.Errorf("Einstellungen: %v", u.Preferences)
	}

	// one always stays, and each can be shown
	for _, key := range usual {
		p.call("toggleColumn", key)
	}
	p.notice("error", "Mindestens eine Spalte bleibt sichtbar.")
	same(t, columns(p), []string{"duration"})
	row := logRow(99)
	row["is_bot"], row["is_page"], row["country"] = true, false, "LAN"
	w.answer("proxy", step{"/api/requests": list{row}})
	for _, key := range []string{"page", "bytes_in", "bytes", "referer", "ua", "bot", "client", "country", "ip", "proto", "path", "host", "method", "status", "time"} {
		p.call("toggleColumn", key)
	}
	if got := columns(p); len(got) != 16 || !slices.Contains(got, "page") {
		t.Errorf("Spalten: %v", got)
	}
	p.shows("Seitenaufruf", "Lokales Netz", "Firefox", "Bot", "Mozilla/5.0", "Nein", "HTTP-Version HTTP/2.0", "Land Lokales Netz", "Bot Ja", "Seitenaufruf Nein")
}

// On a small screen time, status and path stay in the row and the rest moves below it.
func TestProxyLogOnASmallScreen(t *testing.T) {
	w := logPages(t)
	p := w.page("proxy", "log")
	p.has(`<th class="" data-col="path">`, `<th class="max-md:hidden" data-col="host">`, "data-second-line", `<td colspan="3"`)
	p.shows("Methode GET", "Host app.example.de", "IP-Adresse 🇩🇪 198.51.100.4", "Client Firefox", "Größe 512 B", "Dauer 3 ms")
	for _, key := range []string{"time", "status", "path"} {
		p.call("toggleColumn", key)
	}
	p.has(`<th class="" data-col="method">`) // the row is never empty
}
