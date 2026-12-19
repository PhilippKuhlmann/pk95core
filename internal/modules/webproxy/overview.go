package webproxy

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/chart"
	"pk95core/internal/country"
	"pk95core/internal/figures"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
	"pk95core/internal/version"
)

// overview are the figures of the access log, with the web firewall of today.
type overview struct {
	modules.Page
	Range    string `live:"range" url:"range" except:"24h"`
	Host     string `live:"host" url:"host"`
	HideBots bool   `live:"hideBots" url:"hide_bots" except:"false"`

	stats    *logStats
	failed   *modules.Failure
	security *lockedOut
	domains  []string // of the configured hosts
	version  string
	firewall *firewallToday // nil: this Proxy has none
	hits     *minute[hitsToday]
}

// logRanges are the time spans of the overview and the log.
var logRanges = []ui.Option{{Value: "1h", Label: "1 Std."}, {Value: "24h", Label: "24 Std."}, {Value: "7d", Label: "7 Tage"}, {Value: "30d", Label: "30 Tage"}}

var rangeSpans = map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

const (
	dayRange = "24h"
	// the panel computes 7 and 30 days slowly while its cache is cold
	slowStats = 30 * time.Second

	dayFilter    = "1.5.0"  // the log takes from and to
	clientFilter = "1.3.0"  // … a client and clients to leave out
	exactFilters = "1.10.2" // … the HTTP version, the exact path and the referrer
)

// supports tells whether the installed Proxy has what came with a version. A build without a version number
// ("dev") counts as new enough: unknown, so no hint and no missing link.
func supports(installed, since string) bool {
	return !version.Is(installed) || version.Compare(version.Bare(installed), since) >= 0
}

// statsTimeout is the time /api/stats gets; 0 is the usual one.
func statsTimeout(span string) time.Duration {
	if span == "7d" || span == "30d" {
		return slowStats
	}
	return 0
}

// statusClasses are the statuses in a chart, from below.
var statusClasses = []struct{ Short, Label, Swatch string }{{"2xx", "2xx Erfolg", "bg-cerulean-600"}, {"3xx", "3xx Weiterleitung", "bg-cerulean-300"},
	{"4xx", "4xx Client-Fehler", "bg-amber-500"}, {"5xx", "5xx Server-Fehler", "bg-rose-500"}}

func ofClass(b figures.ProxyBucket, i int) int64 {
	return [...]int64{b.OK, b.Moved, b.Client, b.Server}[i]
}

// logStats is /api/stats.
type logStats struct {
	From         int64                 `json:"from"`
	ComputedAt   int64                 `json:"computed_at"`
	BucketMS     int64                 `json:"bucket_ms"`
	Requests     int64                 `json:"requests"`
	Visitors     int64                 `json:"visitors"`
	Bots         int64                 `json:"bots"`
	Out          int64                 `json:"bytes"` // to the visitors
	In           int64                 `json:"bytes_in"`
	UploadSince  int64                 `json:"upload_since"`
	ClientErrors int64                 `json:"errors_4xx"`
	ServerErrors int64                 `json:"errors_5xx"`
	Average      *float64              `json:"avg_ms"`
	P95          *float64              `json:"p95_ms"`
	Series       []figures.ProxyBucket `json:"series"`
	topLists
}

type topLists struct {
	Hosts     []counted `json:"hosts"`
	Paths     []counted `json:"paths"`
	IPs       []counted `json:"ips"`
	Countries []counted `json:"countries"`
	Clients   []counted `json:"clients"`
	Protos    []counted `json:"protos"`
	Statuses  []counted `json:"statuses"`
	Referers  []counted `json:"referers"`
}

// counted is an entry of a top list.
type counted struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
	Bytes int64  `json:"bytes"` // only of a country
}

// lockedOut is what the overview shows of /api/security.
type lockedOut struct {
	Mode    string   `json:"mode"`
	Blocked []string `json:"blocked"`
	Allowed []string `json:"allowed"`
	Guard   struct {
		Enabled bool `json:"enabled"`
	} `json:"guard"`
	Total    int64     `json:"bans_total"`
	Networks int64     `json:"blocklist_networks"`
	Bans     *[]banned `json:"bans"`
}

type banned struct {
	At int64 `json:"created_at"`
}

// limits says what else keeps addresses out: "dazu 2 Länder, 4.500 Netze aus Blocklisten".
func (l *lockedOut) limits() string {
	var out []string
	if l.Mode == "allow" && len(l.Allowed) > 0 {
		out = append(out, "nur "+plural(len(l.Allowed), "Land", "Länder")+" frei")
	} else if l.Mode != "allow" && len(l.Blocked) > 0 {
		out = append(out, "dazu "+plural(len(l.Blocked), "Land", "Länder"))
	}
	if l.Networks > 0 {
		out = append(out, format.Count(l.Networks)+" Netze aus Blocklisten")
	}
	if !l.Guard.Enabled {
		out = append(out, "Automatik aus")
	}
	if out == nil {
		return "aktuell, alle Hosts"
	}
	return strings.Join(out, ", ")
}

// firewallToday are the figures of the web firewall since midnight; nil is a figure nobody knows.
type firewallToday struct {
	Active                  bool // on a host at least
	Blocked, Detected, Bans *int64
}

// hitsToday is /api/waf/stats; the hits contain the blocks.
type hitsToday struct {
	Hits   *int64 `json:"hits"`
	Blocks int64  `json:"blocks"`
}

func (p *overview) Mount(*live.Ctx) error {
	p.Range = knownRange(p.Range)
	return nil
}

func (p *overview) Updated(*live.Ctx, string) error {
	p.Range = knownRange(p.Range)
	return nil
}

func knownRange(span string) string {
	if _, ok := rangeSpans[span]; ok {
		return span
	}
	return dayRange
}

func (p *overview) setRange(_ *live.Ctx, args live.Args) error {
	p.Range = knownRange(args.String(0))
	return nil
}

// retry loads the figures again, as any request does.
func (p *overview) retry(*live.Ctx, live.Args) error { return nil }

func (p *overview) Render(c *live.Ctx) (templ.Component, error) {
	installed, err := p.Apps.App(c, p.App)
	if err != nil {
		return nil, err
	}
	p.version = installed.Version
	query := url.Values{"range": {p.Range}}
	if p.Host != "" {
		query.Set("host", p.Host)
	}
	if p.HideBots {
		query.Set("hide_bots", "1")
	}
	if p.failed = p.LoadWithin(c, statsTimeout(p.Range), "/api/stats", query, &p.stats); p.failed != nil {
		p.stats = nil
	}
	if p.Load(c, "/api/security", nil, &p.security) != nil {
		p.security = nil
	}
	p.domains = configuredDomains(c, &p.Page)
	if p.Host != "" && !slices.Contains(p.domains, p.Host) {
		p.domains = append([]string{p.Host}, p.domains...)
	}
	p.firewall = p.today(c, installed.ID)
	return overviewView(p), nil
}

// configuredDomains are the names of the configured hosts, sorted.
func configuredDomains(c *live.Ctx, p *modules.Page) []string {
	var hosts []struct {
		Domains []string `json:"domains"`
	}
	if p.Load(c, "/api/hosts", nil, &hosts) != nil {
		return nil
	}
	var out []string
	for _, h := range hosts {
		out = append(out, h.Domains...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// today reads the web firewall. Whether it is on is asked each time, the figures once a minute.
func (p *overview) today(c *live.Ctx, id int64) *firewallToday {
	var status figures.WAFStatus
	if p.Load(c, "/api/waf/status", nil, &status) != nil || !status.Known() {
		return nil
	}
	out := &firewallToday{}
	for _, h := range status.Hosts {
		out.Active = out.Active || h.Mode != "" && h.Mode != "off"
	}
	now := p.Now().In(format.Zone)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, format.Zone).UnixMilli()
	key := fmt.Sprint(id, " ", midnight)
	hits, ok := p.hits.get(key, now)
	if !ok {
		query := url.Values{"from": {strconv.FormatInt(midnight, 10)}, "to": {strconv.FormatInt(now.UnixMilli(), 10)}}
		if p.Load(c, "/api/waf/stats", query, &hits) == nil && hits.Hits != nil {
			p.hits.put(key, now, hits)
		}
	}
	if hits.Hits != nil {
		detected := max(0, *hits.Hits-hits.Blocks)
		out.Blocked, out.Detected = &hits.Blocks, &detected
	}
	if p.security != nil && p.security.Bans != nil {
		var bans int64
		for _, b := range *p.security.Bans {
			if b.At >= midnight {
				bans++
			}
		}
		out.Bans = &bans
	}
	return out
}

// orDash is "–" for a figure nobody knows.
func orDash(n *int64) string {
	if n == nil {
		return "–"
	}
	return format.Count(*n)
}

// log links the access log with one more filter. It takes along what is set here and the start of the time
// span, so it shows the requests that were counted, with an open end.
func (p *overview) log(filter, value string) string {
	query := url.Values{filter: {value}}
	if p.Host != "" && filter != "host" {
		query.Set("host", p.Host)
	}
	if p.HideBots {
		query.Set("hide_bots", "1")
	}
	if p.stats.From > 0 {
		query.Set("from", strconv.FormatInt(p.stats.From, 10))
	}
	return p.Link("log") + "?" + query.Encode()
}

// answerTime writes the time of an answer as the Proxy does.
func answerTime(ms *float64) string {
	switch {
	case ms == nil:
		return "–"
	case *ms < 1:
		return "<1 ms"
	case *ms < 1000:
		return format.Trim(*ms, 0) + " ms"
	}
	return format.Trim(*ms/1000, 2) + " s"
}

func percentOf(part, all int64) string {
	if all == 0 {
		return format.Percent(0)
	}
	return format.Percent(float64(part) / float64(all) * 100)
}

// ---- top lists ---------------------------------------------------------------------------------

// topList is a top list; with Link its entries lead to the log.
type topList struct {
	Title string
	Items []counted
	Label func(string) string
	Link  string   // the filter of the log, "" = no links
	Known []string // the configured names: others are marked
}

func asIs(key string) string { return key }

func (p *overview) tops() []topList {
	d, exact := p.stats, supports(p.version, exactFilters)
	var out []topList
	if p.Host == "" {
		out = append(out, topList{Title: "Hosts", Items: d.Hosts, Label: func(k string) string { return ui.When(k == "", "(ohne Hostname)", k) }, Link: "host", Known: p.domains})
	}
	return append(out,
		// before 1.10.2 a path is only found as a part of one, and the others are ignored
		topList{Title: "Pfade", Items: d.Paths, Label: asIs, Link: ui.When(exact, "path", "q")},
		topList{Title: "IP-Adressen", Items: d.IPs, Label: asIs, Link: "ip"},
		topList{Title: "Clients", Items: d.Clients, Label: asIs, Link: ui.When(supports(p.version, clientFilter), "client", "")},
		topList{Title: "HTTP-Versionen", Items: d.Protos, Label: asIs, Link: ui.When(exact, "proto", "")},
		topList{Title: "Statuscodes", Items: d.Statuses, Label: asIs, Link: "status"},
		topList{Title: "Verweise", Items: d.Referers, Label: asIs, Link: ui.When(exact, "referer", "")})
}

const strangerHelp = "Dieser Hostname ist nicht eingerichtet. Solche Anfragen erhalten eine 404."

// stranger tells whether nobody set up that name.
func (t topList) stranger(key string) bool {
	return len(t.Known) > 0 && key != "" && !slices.Contains(t.Known, key)
}

// share is the width of the bar of an entry.
func (t topList) share(it counted) string {
	var most int64
	for _, other := range t.Items {
		most = max(most, other.Count)
	}
	if most == 0 {
		return "width: 0%"
	}
	return "width: " + chart.N(float64(it.Count)/float64(most)*100) + "%"
}

// ---- the map -----------------------------------------------------------------------------------

// worldMap are the arguments of the script that draws the map, and a key that changes with them.
func (p *overview) worldMap() (script, key string, most int64) {
	counts, names := map[string]int64{}, map[string]string{}
	for _, c := range p.stats.Countries {
		counts[c.Key] = c.Count
		most = max(most, c.Count)
		if name, ok := country.Names[c.Key]; ok {
			names[c.Key] = name
		}
	}
	raw, _ := json.Marshal(counts)
	sum := md5.Sum(raw)
	return fmt.Sprintf("proxyWorldMap(%s, %s, %d, %s)", ui.JS(counts), ui.JS(names), p.stats.Requests, ui.JS(p.log("country", "__C__"))), hex.EncodeToString(sum[:]), most
}

// ---- charts ------------------------------------------------------------------------------------

// thousands writes the axis of the requests.
func thousands(v float64) string {
	switch {
	case v >= 1e6:
		return format.Trim(v/1e6, 1) + " M"
	case v >= 10000:
		return format.Trim(v/1e3, 1) + " T"
	}
	return format.Number(v, 0)
}

// requestTip is the hint of a bar.
func (d *logStats) requestTip(b figures.ProxyBucket) string {
	out := []string{b.Span(d.BucketMS), format.Count(b.Requests) + " gesamt"}
	for i, k := range statusClasses {
		out = append(out, format.Count(ofClass(b, i))+" "+k.Label)
	}
	return strings.Join(append(out, format.Traffic(float64(b.Out))+" Download"), "\n")
}

// uploaded tells whether the Proxy counted uploads by the end of the section.
func (d *logStats) uploaded(b figures.ProxyBucket) bool { return b.Until(d.BucketMS) > d.UploadSince }

// used are the sections with requests, newest first.
func (d *logStats) used() []figures.ProxyBucket {
	var out []figures.ProxyBucket
	for _, b := range slices.Backward(d.Series) {
		if b.Requests > 0 {
			out = append(out, b)
		}
	}
	return out
}

// traffic is one of the two charts below each other.
type dataChart struct {
	Title  string
	Total  int64
	Of     func(figures.ProxyBucket) int64
	Upload bool
}

func (d *logStats) traffic() []dataChart {
	return []dataChart{{"Download", d.Out, func(b figures.ProxyBucket) int64 { return b.Out }, false}, {"Upload", d.In, func(b figures.ProxyBucket) int64 { return b.In }, true}}
}

func (d *logStats) trafficTip(t dataChart, b figures.ProxyBucket) string {
	return b.Span(d.BucketMS) + "\n" + ui.When(t.Upload && !d.uploaded(b), "– noch nicht erfasst", format.Traffic(float64(t.Of(b)))+" "+t.Title)
}
