package figures

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"pk95core/internal/chart"
	"pk95core/internal/format"
)

// DNS are the figures of PK95 DNS.
type DNS struct {
	Queries            int64
	BlockedPct         float64
	CachedPct          float64
	AnswerMS           *float64
	Series             []DNSBucket
	Daily              bool
	Countries          *Countries // nil: PK95 DNS before 1.2.0
	UnknownBlocked     int64
	CountriesAvailable bool // false while the GeoIP database still loads
}

// DNSBucket is an hour or a day.
type DNSBucket struct {
	At      int64  `json:"t"`
	Queries int64  `json:"queries"`
	Blocked int64  `json:"blocked"`
	Cached  *int64 `json:"cached"` // older versions do not report it
}

// DNSCountry as PK95 DNS sends it.
type DNSCountry struct {
	Code        string `json:"code"`
	Count       int64  `json:"count"`        // let through
	ListBlocked *int64 `json:"list_blocked"` // by lists, own rules, services; since 1.3.0
	Blocked     int64  `json:"blocked"`      // by the country filter
	Removed     int64  `json:"removed"`
	Clients     *int   `json:"clients"`
}

// Countries are the countries of the answers.
type Countries struct {
	Rows  []CountryRow // the most queries first
	Split bool         // with what was blocked, since PK95 DNS 1.3.0
}

// CountryRow is a country with its queries.
type CountryRow struct {
	Code                                       string
	Passed, Blocked, ByList, ByFilter, Removed int64
	Clients                                    *int
}

func (r CountryRow) Total() int64 { return r.Passed + r.Blocked }

// CountriesOf sorts the countries by all queries, let through and blocked.
func CountriesOf(list []DNSCountry) *Countries {
	out := &Countries{}
	for _, c := range list {
		out.Split = out.Split || c.ListBlocked != nil
		if c.Code == "" {
			continue
		}
		r := CountryRow{Code: strings.ToUpper(c.Code), Passed: max(0, c.Count), ByFilter: max(0, c.Blocked), Removed: max(0, c.Removed), Clients: c.Clients}
		if c.ListBlocked != nil {
			r.ByList = max(0, *c.ListBlocked)
		}
		r.Blocked = r.ByList + r.ByFilter
		out.Rows = append(out.Rows, r)
	}
	slices.SortFunc(out.Rows, func(a, b CountryRow) int {
		return cmp.Or(cmp.Compare(b.Total(), a.Total()), cmp.Compare(a.Code, b.Code))
	})
	return out
}

// BlockedPct is the share of the blocked queries among all with a country.
func (c *Countries) BlockedPct() float64 {
	var all, blocked int64
	for _, r := range c.Rows {
		all, blocked = all+r.Total(), blocked+r.Blocked
	}
	return share(blocked, all)
}

func share(part, all int64) float64 {
	if all <= 0 {
		return 0
	}
	return float64(part) / float64(all) * 100
}

func (s *Service) dns(ctx context.Context, src *source) (*Figures, error) {
	type stats struct {
		Granularity string      `json:"granularity"`
		Series      []DNSBucket `json:"series"`
		Totals      struct {
			Queries        int64    `json:"queries"`
			Blocked        int64    `json:"blocked"`
			BlockedPct     *float64 `json:"blocked_pct"`
			Cached         int64    `json:"cached"`
			AnswerMS       *float64 `json:"avg_ms"`
			UnknownBlocked int64    `json:"unknown_blocked"`
		} `json:"totals"`
		Countries *[]DNSCountry `json:"top_countries"`
	}
	st, err := get[stats](ctx, src, "/api/stats", url.Values{"hours": {"24"}})
	if err != nil {
		return nil, err
	}
	t := st.Totals
	d := &DNS{Queries: t.Queries, BlockedPct: share(t.Blocked, t.Queries), CachedPct: share(t.Cached, t.Queries), AnswerMS: t.AnswerMS,
		Series: st.Series, Daily: st.Granularity == "day", UnknownBlocked: t.UnknownBlocked, CountriesAvailable: true}
	if t.BlockedPct != nil {
		d.BlockedPct = *t.BlockedPct
	}
	if st.Countries != nil {
		d.Countries = CountriesOf(*st.Countries)
		type geo struct {
			Available *bool `json:"available"`
		}
		if g := bonus[geo](ctx, src, "/api/geo", nil); g != nil && g.Available != nil {
			d.CountriesAvailable = *g.Available
		}
	}
	return &Figures{DNS: d}, nil
}

// DNSParts are the colors of a bar, from below: from the cache, answered by the upstream, blocked. Red never
// touches green, many people cannot tell the two apart.
var DNSParts = []string{"fill-green", "fill-blue", "fill-red"}

// DNSChart is the chart of the queries; Tips has a text per bar.
type DNSChart struct {
	*chart.Chart
	Tips   []string
	Cached bool // the share of the cache is known
}

// ChartDNS draws the queries per hour or day.
func ChartDNS(series []DNSBucket, daily bool, width, height float64) *DNSChart {
	out := &DNSChart{Cached: slices.ContainsFunc(series, func(b DNSBucket) bool { return b.Cached != nil })}
	values := make([][]float64, len(series))
	for i, b := range series {
		// no part may become negative: blocked ≤ all, cached ≤ the rest
		all := max(0, b.Queries)
		blocked := max(0, min(all, b.Blocked))
		var cached int64
		if b.Cached != nil {
			cached = max(0, min(all-blocked, *b.Cached))
		}
		values[i] = []float64{float64(cached), float64(all - blocked - cached), float64(blocked)}

		at := format.Millis(b.At)
		// the end is one real hour later, also in the night the clocks change
		tip := at.Format("02.01. 15:04") + " bis " + at.Add(time.Hour).Format("15:04")
		if daily {
			tip = at.Format("02.01.2006")
		}
		tip += "\n" + format.Count(all) + " Anfragen, davon "
		if out.Cached {
			tip += format.Count(cached) + " aus dem Cache, "
		}
		out.Tips = append(out.Tips, tip+format.Count(blocked)+" blockiert")
	}
	out.Chart = chart.Stack(values, chart.Look{Width: width, Height: height, Left: 46, Ticks: 4, Gap: 2, TightGap: 0.5, Min: 1.5})

	every := out.Every(80)
	week := !daily && len(series) > 48 // hours of several days: the date at midnight
	for i, b := range series {
		at := format.Millis(b.At)
		switch {
		case week && at.Hour() == 0, daily && i%every == 0:
			out.Label(i, at.Format("02.01."))
		case !week && !daily && i%every == 0:
			out.Label(i, at.Format("15:04"))
		}
	}
	return out
}
