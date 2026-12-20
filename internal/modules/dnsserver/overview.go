package dnsserver

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/country"
	"pk95core/internal/figures"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// overview is the protection with its pause, what needs attention, the totals, the queries over time and
// the top lists.
type overview struct {
	modules.Page
	Hours int64 `live:"hours" url:"hours" except:"24"`

	failed *modules.Failure
	status *status
	stats  *stats
	geo    *geo // nil without countries
}

// protection is the filter: on, off, or off until a time (milliseconds).
type protection struct {
	Enabled bool  `json:"enabled"`
	Until   int64 `json:"paused_until"`
}

func (p protection) paused(now time.Time) bool { return p.Until > now.UnixMilli() }
func (p protection) on(now time.Time) bool     { return p.Enabled && !p.paused(now) }

// pauses in minutes, 0 = until somebody switches it on
var pauses = []ui.Option{{Value: "1", Label: "1 Minute"}, {Value: "10", Label: "10 Minuten"}, {Value: "60", Label: "1 Stunde"}, {Value: "480", Label: "8 Stunden"}, {Value: "1440", Label: "24 Stunden"},
	{Value: "0", Label: "Bis zum Einschalten"}}

// stats are the figures of a period. Pointers are what older versions do not send.
type stats struct {
	Granularity string              `json:"granularity"`
	Series      []figures.DNSBucket `json:"series"`
	Totals      struct {
		Queries        int64    `json:"queries"`
		Blocked        int64    `json:"blocked"`
		BlockedPct     float64  `json:"blocked_pct"`
		Cached         int64    `json:"cached"`
		SafeSearch     int64    `json:"safesearch"`
		Services       int64    `json:"services"`
		Average        *float64 `json:"avg_ms"`
		Local          *int64   `json:"local"`
		CountryBlocked *int64   `json:"country_blocked"`
	} `json:"totals"`

	Domains        []domainCount         `json:"top_domains"`
	DomainsBlocked []domainCount         `json:"top_blocked"`
	Clients        []clientCount         `json:"top_clients"`
	Countries      *[]figures.DNSCountry `json:"top_countries"`
	Upstreams      []struct {
		Address string   `json:"address"`
		Count   int64    `json:"count"`
		Average *float64 `json:"avg_ms"`
	} `json:"top_upstreams"`

	// the lists in pairs, since 1.4.0
	DomainsAllowed   *[]domainCount        `json:"top_allowed"`
	ClientsAllowed   *[]clientCount        `json:"top_clients_allowed"`
	ClientsBlocked   *[]clientCount        `json:"top_clients_blocked"`
	CountriesAllowed *[]figures.DNSCountry `json:"top_countries_allowed"`
	CountriesBlocked *[]figures.DNSCountry `json:"top_countries_blocked"`
}

type domainCount struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

type clientCount struct {
	IP      string `json:"ip"`
	Name    string `json:"name"`
	Count   int64  `json:"count"`
	Blocked int64  `json:"blocked"`
}

func (c clientCount) allowed() int64 { return max(0, c.Count-c.Blocked) }

func (p *overview) Mount(*live.Ctx) error { p.Hours = period(p.Hours); return nil }

func (p *overview) Updated(*live.Ctx, string) error { p.Hours = period(p.Hours); return nil }

func (p *overview) setRange(_ *live.Ctx, args live.Args) error {
	p.Hours = period(args.Int(0))
	return nil
}

func (p *overview) protect(c *live.Ctx, body map[string]any, done string) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/protection", Body: body, Done: done})
	return err
}

func (p *overview) enable(c *live.Ctx, _ live.Args) error {
	return p.protect(c, map[string]any{"enabled": true}, "Schutz ist eingeschaltet.")
}

func (p *overview) pause(c *live.Ctx, args live.Args) error {
	minutes := args.String(0)
	if !offers(pauses, minutes) {
		return nil
	}
	done := "Schutz ist ausgeschaltet."
	if minutes != "0" {
		done = "Schutz pausiert für " + ui.LabelOf(pauses, minutes) + "."
	}
	return p.protect(c, map[string]any{"enabled": false, "minutes": args.Int(0)}, done)
}

func (p *overview) Render(c *live.Ctx) (templ.Component, error) {
	var st status
	if p.failed = p.Load(c, "/api/status", nil, &st); p.failed == nil {
		p.status = &st
	}
	var figures stats
	if failed := p.Load(c, "/api/stats", url.Values{"hours": {strconv.FormatInt(p.Hours, 10)}}, &figures); failed == nil {
		p.stats = &figures
	} else if p.failed == nil {
		p.failed = failed
	}
	if p.stats != nil && p.stats.Countries != nil {
		p.geo, _, _ = readGeo(c, &p.Page)
	}
	return overviewView(p), nil
}

func (p *overview) failing() []upstream {
	return slices.DeleteFunc(slices.Clone(p.status.Upstreams), func(u upstream) bool { return !u.failing() })
}

func (p *overview) filterMode() string {
	if p.geo == nil {
		return geoOff
	}
	return p.geo.Mode
}

func (p *overview) filterLine() string {
	n := 0
	if p.geo != nil {
		n = len(p.geo.Countries)
	}
	return "Länderfilter: " + modeLine(p.filterMode(), n)
}

// countryTile: the total of the country filter only counts when it is on or stopped something.
func (p *overview) countryTile() bool {
	n := p.stats.Totals.CountryBlocked
	return n != nil && (*n > 0 || p.filterMode() != geoOff)
}

// logLink leads to the log with filters: key, value, key, value …
func (p *overview) logLink(filters ...string) string {
	query := url.Values{}
	for i := 0; i+1 < len(filters); i += 2 {
		query.Set(filters[i], filters[i+1])
	}
	if len(query) == 0 {
		return p.Link("log")
	}
	return p.Link("log") + "?" + query.Encode()
}

// ---- the top lists -----------------------------------------------------------------------------

const perCard = 20

// topCard is one of the top lists.
type topCard struct {
	Key, Title, Empty string
	Blocked, Wide     bool // red bars; over both columns
	Rows              []topRow
	Foot, More, Href  string
}

type topRow struct {
	Label, Sub, Note, Href, Badge string
	Count                         int64
}

func (t topCard) width(r topRow) string {
	most := int64(1)
	for _, o := range t.Rows {
		most = max(most, o.Count)
	}
	return fmt.Sprintf("width: %v%%", math.Round(float64(r.Count)/float64(most)*1000)/10)
}

// biggest sorts a list and drops what does not count.
func biggest[T any](list []T, count func(T) int64) []T {
	out := slices.DeleteFunc(slices.Clone(list), func(v T) bool { return count(v) <= 0 })
	slices.SortStableFunc(out, func(a, b T) int { return int(min(1, max(-1, count(b)-count(a)))) })
	return out[:min(perCard, len(out))]
}

// cards are the top lists in pairs, let through on the left and blocked on the right. Until 1.4.0 they are
// derived from the lists for both.
func (p *overview) cards() []topCard {
	s := p.stats
	domains := func(list []domainCount, status string) (rows []topRow) {
		for _, d := range list {
			rows = append(rows, topRow{Label: d.Name, Count: d.Count, Href: p.logLink("search", d.Name, "status", status)})
		}
		return rows
	}
	title, allowed := "Häufigste Domains", s.Domains
	if s.DomainsAllowed != nil {
		title, allowed = "Häufigste Domains erlaubt", *s.DomainsAllowed
	}
	out := []topCard{
		{Key: "domains-allowed", Title: title, Empty: "Noch keine Anfragen", Rows: domains(allowed, "allowed")},
		{Key: "domains-blocked", Title: "Häufigste Domains blockiert", Empty: "Noch nichts blockiert", Blocked: true, Rows: domains(s.DomainsBlocked, "blocked")},
	}
	out = append(append(out, p.countryCards()...), p.clientCards()...)

	last := topCard{Key: "upstreams", Title: "Upstreams", Empty: "Noch keine Anfragen", Wide: true}
	for _, u := range s.Upstreams {
		last.Rows = append(last.Rows, topRow{Label: u.Address, Count: u.Count, Note: took(u.Average)})
	}
	return append(out, last)
}

func (p *overview) clientCards() []topCard {
	s := p.stats
	row := func(c clientCount, count int64, note string, filters ...string) topRow {
		r := topRow{Label: c.IP, Count: count, Note: note, Href: p.logLink(append([]string{"client", c.IP}, filters...)...)}
		if c.Name != "" {
			r.Label, r.Sub = c.Name, c.IP
		}
		return r
	}
	allowed, blocked := biggest(s.Clients, clientCount.allowed), biggest(s.Clients, func(c clientCount) int64 { return c.Blocked })
	if s.ClientsAllowed != nil {
		allowed = *s.ClientsAllowed
	}
	if s.ClientsBlocked != nil {
		blocked = *s.ClientsBlocked
	}
	left := topCard{Key: "clients-allowed", Title: "Clients mit den meisten erlaubten Anfragen", Empty: "Noch keine Anfragen"}
	for _, c := range allowed {
		left.Rows = append(left.Rows, row(c, c.allowed(), format.Count(c.Blocked)+" blockiert"))
	}
	right := topCard{Key: "clients-blocked", Title: "Clients mit den meisten Blockierungen", Empty: "Noch nichts blockiert", Blocked: true}
	for _, c := range blocked {
		right.Rows = append(right.Rows, row(c, c.Blocked, "von "+format.Count(c.Count)+" Anfragen", "status", "blocked"))
	}
	return []topCard{left, right}
}

// letThrough: the count includes answers the country filter stopped afterwards.
func letThrough(r figures.CountryRow) int64 { return max(0, r.Passed-r.ByFilter) }

func (p *overview) countryCards() []topCard {
	s := p.stats
	if s.Countries == nil && s.CountriesAllowed == nil {
		return nil // PK95 DNS before 1.2.0
	}
	var all []figures.DNSCountry
	if s.Countries != nil {
		all = *s.Countries
	}
	of := func(own *[]figures.DNSCountry) *figures.Countries {
		if own != nil {
			return figures.CountriesOf(*own)
		}
		return figures.CountriesOf(all)
	}
	row := func(r figures.CountryRow, count int64) topRow {
		return topRow{Label: country.Label(r.Code), Count: count, Href: p.Link("countries"), Badge: p.geo.badge(r.Code)}
	}
	left := topCard{Key: "countries-allowed", Title: "Häufigste Länder erlaubt", Empty: "Noch keine Anfragen"}
	for _, r := range biggest(of(s.CountriesAllowed).Rows, letThrough) {
		left.Rows = append(left.Rows, row(r, letThrough(r)))
	}
	right := topCard{Key: "countries-blocked", Title: "Häufigste Länder blockiert", Empty: "Noch nichts blockiert", Blocked: true, Foot: p.filterLine(), More: "Alle Länder", Href: p.Link("countries")}
	for _, r := range biggest(of(s.CountriesBlocked).Rows, func(r figures.CountryRow) int64 { return r.Blocked }) {
		right.Rows = append(right.Rows, row(r, r.Blocked))
	}
	if s.CountriesBlocked == nil && !of(nil).Split {
		right.Foot += " · Blocklisten ab PK95 DNS " + splitSince
	}
	return []topCard{left, right}
}
