package webproxy

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"pk95core/internal/format"
)

const visitorsSince = "1.5.0"

// visitorList is who came to a host on a day (PK95 Proxy 1.5.0), most page views first. Bots never count, nor
// do the hidden clients.
type visitorList struct {
	Missing   bool   `json:"-"` // the Proxy is too old for it
	Failed    string `json:"-"`
	Type      string `json:"host_type"`
	Estimated bool   `json:"estimated"`
	// the panel sends the first 200 of them
	Total     *int64    `json:"total_visitors"`
	Truncated bool      `json:"visitors_truncated"`
	Visitors  []visitor `json:"visitors"`
}

type visitor struct {
	IP        string   `json:"ip"`
	Country   string   `json:"country"`
	Clients   []string `json:"clients"`
	Bot       bool     `json:"is_bot"`
	Pages     int64    `json:"pages"`
	Requests  int64    `json:"requests"`
	First     int64    `json:"first"`
	Last      int64    `json:"last"`
	Paths     []called `json:"paths"`
	Truncated bool     `json:"paths_truncated"`
}

// called is a request of a visitor.
type called struct {
	At     int64  `json:"ts"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Client string `json:"client"`
}

// visitors reads who came, at most once a minute.
func (p *views) visitors(ctx context.Context, id int64) visitorList {
	// the panel wants a host, also an empty one
	query := url.Values{"host": {*p.VisitHost}, "date": {p.VisitDay}, "hide_bots": {"1"}, "pages_only": {"1"}, "exclude_client": p.data.Hidden}
	if p.VisitAll {
		query.Set("pages_only", "0")
	}
	key := fmt.Sprint(id, " ", query.Encode())
	if known, ok := p.who.get(key, p.Now()); ok {
		return known
	}
	var list visitorList
	if f := p.Load(ctx, "/api/hosts/visitors", query, &list); f != nil {
		if f.Status == http.StatusNotFound {
			return visitorList{Missing: true}
		}
		return visitorList{Failed: f.Text}
	}
	list.sane()
	p.who.put(key, p.Now(), list)
	return list
}

func (l *visitorList) sane() {
	if !slices.Contains(hostTypes, l.Type) {
		l.Type = ""
	}
	var out []visitor
	for _, v := range l.Visitors {
		if v.IP = strings.TrimSpace(v.IP); v.IP == "" {
			continue
		}
		var clients []string
		for _, c := range v.Clients {
			if c = strings.TrimSpace(c); c != "" {
				clients = append(clients, c)
			}
		}
		v.Clients, v.Pages, v.Requests = clients, max(0, v.Pages), max(0, v.Requests)
		slices.SortStableFunc(v.Paths, func(a, b called) int { return cmp.Compare(a.At, b.At) })
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b visitor) int {
		return cmp.Or(cmp.Compare(b.Pages, a.Pages), cmp.Compare(b.Requests, a.Requests))
	})
	l.Visitors = out
}

// sum is "4 Besucher · 13 Seitenaufrufe · 224 Zugriffe".
func (l *visitorList) sum() string {
	var pages, requests int64
	for _, v := range l.Visitors {
		pages += v.Pages
		requests += v.Requests
	}
	return format.Count(int64(len(l.Visitors))) + " Besucher · " + format.Count(pages) + " Seitenaufrufe · " + format.Count(requests) + " Zugriffe"
}

// all is how many there were, also those the panel did not send.
func (l *visitorList) all() int64 {
	if l.Total == nil {
		return int64(len(l.Visitors))
	}
	return *l.Total
}

// ---- addresses ---------------------------------------------------------------------------------

var reserved = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("240.0.0.0/4")}

// isLAN tells whether an address is none of the internet: the own network, the machine itself or the link.
func isLAN(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() || slices.ContainsFunc(reserved, func(r netip.Prefix) bool { return r.Contains(a) })
}

// lanNames are the names PK95 DNS has for addresses of the own network: that of the client, else the one the
// address resolves to. Without PK95 DNS there are none.
func (p *views) lanNames(ctx context.Context, visitors []visitor) map[string]string {
	if !slices.ContainsFunc(visitors, func(v visitor) bool { return isLAN(v.IP) }) {
		return nil
	}
	dns := p.Running(ctx, "dns")
	if dns == nil {
		return nil
	}
	key := fmt.Sprint(dns.ID)
	names, ok := p.names.get(key, p.Now())
	if ok {
		return names
	}
	names = map[string]string{}
	var answer struct {
		Clients []struct {
			Name string   `json:"name"`
			IDs  []string `json:"ids"`
		} `json:"clients"`
		Recent []struct {
			IP       string `json:"ip"`
			Name     string `json:"name"`
			Hostname string `json:"hostname"`
		} `json:"recent"`
	}
	if client, err := p.Apps.Client(dns); err == nil {
		if res, err := client.Get(ctx, "/api/clients", nil); err == nil && res.OK() {
			_ = res.JSON(&answer) // the names are a bonus
		}
	}
	for _, c := range answer.Clients {
		for _, id := range c.IDs {
			if name := strings.TrimSpace(c.Name); name != "" && isLAN(id) {
				names[id] = name
			}
		}
	}
	for _, r := range answer.Recent {
		name := cmp.Or(strings.TrimSpace(r.Name), strings.TrimRight(strings.TrimSpace(r.Hostname), "."))
		if names[r.IP] == "" && name != "" && isLAN(r.IP) {
			names[r.IP] = name
		}
	}
	p.names.put(key, p.Now(), names)
	return names
}

// ---- hints -------------------------------------------------------------------------------------

// scannerPaths are what scanners for weak spots try.
var scannerPaths = []string{"/wp-login.php", "/wp-admin", "/wp-includes", "/xmlrpc.php", "/.env", "/.git", "/.aws", "/.ssh", "/phpmyadmin", "/pma", "/cgi-bin", "/vendor/phpunit", "/actuator",
	"/server-status", "/hnap1", "/boaform", "/owa", "/autodiscover", "/admin.php", "/setup.cgi", "/shell", "/config.json", "/.ds_store", "/solr", "/console"}

func scans(path string) bool {
	path, _, _ = strings.Cut(strings.ToLower(path), "?")
	return slices.ContainsFunc(scannerPaths, func(scan string) bool {
		return path == scan || strings.HasPrefix(path, scan+"/") || strings.Contains(scan, ".") && strings.HasPrefix(path, scan)
	})
}

// hints are observations that help to judge a visitor, no verdicts.
func (v visitor) hints() []string {
	var out []string
	// a page with all its files is often 20 to 60 requests: only many without a page stand out
	if v.Pages <= 2 && v.Requests >= 50 {
		out = append(out, "Viele Zugriffe, wenige Seiten")
	}
	if len(v.Paths) > 0 && !slices.ContainsFunc(v.Paths, func(c called) bool { return c.Status < 400 }) {
		out = append(out, "Nur Fehlerstatus")
	}
	if slices.ContainsFunc(v.Paths, func(c called) bool { return scans(c.Path) }) {
		out = append(out, "Typische Scanner-Pfade")
	}
	if v.Bot {
		out = append(out, "Als Bot erkannt")
	}
	return out
}

// second is the time with seconds, "–" for none.
func second(ms int64) string {
	if ms <= 0 {
		return "–"
	}
	return format.Clock(format.Millis(ms))
}
