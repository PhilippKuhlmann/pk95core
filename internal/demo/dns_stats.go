package demo

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"

	"pk95core/internal/format"
)

// dnsSpan is the number of queries, blocked and cached ones.
type dnsSpan struct {
	Queries int `json:"queries"`
	Blocked int `json:"blocked"`
	Cached  int `json:"cached"`
}

// dnsPoint is a span of the chart at the time T (ms).
type dnsPoint struct {
	T int64 `json:"t"`
	dnsSpan
}

type dnsCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// dnsClientRow is the traffic of one client.
type dnsClientRow struct {
	IP      string `json:"ip"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Blocked int    `json:"blocked"`
}

// dnsCountryStat is a country of the statistics, with the clients in the list of countries.
type dnsCountryStat struct {
	Code        string `json:"code"`
	Count       int    `json:"count"`
	ListBlocked int    `json:"list_blocked"`
	Blocked     int    `json:"blocked"`
	Removed     int    `json:"removed"`
}

type dnsCountryRow struct {
	dnsCountryStat
	Clients int `json:"clients"`
}

// dnsHour are the base values of one hour, they depend on nothing but the hour.
type dnsHour struct{ queries, blockedRate, cachedRate float64 }

func dnsHourOf(start int64) dnsHour {
	local := time.Unix(start, 0).In(format.Zone)
	h := local.Hour()
	r := newRandom("dns.hour." + strconv.FormatInt(start, 10))
	work := float64(dnsWork[h]) * dnsWeekday[dnsWeekdayOf(local)-1]
	queries := (float64(dnsNight[h]) + work) * r.Float(0.9, 1.12)
	// at night phones and IoT talk home: more of it is tracking
	rate := 0.172
	if work > 500 {
		rate = 0.148
	}
	return dnsHour{queries, rate + r.Float(-0.012, 0.012), r.Float(0.55, 0.64)}
}

// span is the traffic from one time to another (seconds), summed over the hours; the running hour only
// up to now.
func (dns) span(r *Request, from, to int64) dnsSpan {
	now := r.Now.Unix()
	var q, b, c float64
	for t := from / 3600 * 3600; t < to && t <= now; t += 3600 {
		hour := dnsHourOf(t)
		queries := hour.queries * min(1, max(0, float64(now-t)/3600))
		q += queries
		b += float64(queries * hour.blockedRate)
		c += float64(queries * (1 - hour.blockedRate) * hour.cachedRate)
	}
	return dnsSpan{int(math.Round(q)), int(math.Round(b)), int(math.Round(c))}
}

// series is the chart: the hours, or for 720 the days of the last month.
func (d dns) series(r *Request, hours int) []dnsPoint {
	points := []dnsPoint{}
	if hours == 720 {
		now := r.Now.In(format.Zone)
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, format.Zone)
		for back := 29; back >= 0; back-- {
			day := today.AddDate(0, 0, -back)
			points = append(points, dnsPoint{day.UnixMilli(), d.span(r, day.Unix(), day.AddDate(0, 0, 1).Unix())})
		}
		return points
	}
	current := r.Now.Unix() / 3600 * 3600
	for i := hours - 1; i >= 0; i-- {
		t := current - int64(i)*3600
		points = append(points, dnsPoint{t * 1000, d.span(r, t, t+3600)})
	}
	return points
}

// sums are the queries, blocked and cached ones of the last hours (24, 168 or 720).
func (d dns) sums(r *Request, hours int) (q, b, c int) {
	for _, p := range d.series(r, hours) {
		q, b, c = q+p.Queries, b+p.Blocked, c+p.Cached
	}
	return
}

func dnsRange(hours int) int {
	if hours == 168 || hours == 720 {
		return hours
	}
	return 24
}

// dnsShares are the queries for local names and the safe-search rewrites among q.
func dnsShares(q int) (local, safesearch int) {
	return int(math.Round(float64(q) * 0.071)), int(math.Round(float64(q) * 0.0016))
}

func (d dns) stats(r *Request, hours int) M {
	hours = dnsRange(hours)
	q, b, c := d.sums(r, hours)
	local, safesearch := dnsShares(q)
	geo := d.countryRows(hours, q, b, local, safesearch)
	rng := newRandom("dns.stats." + strconv.Itoa(hours))
	jitter := func(key string) float64 { return newRandom("dns.top."+strconv.Itoa(hours)+"."+key).Float(0.9, 1.1) }

	var allowed, blocked []dnsCount
	weight := 0
	for _, a := range dnsAllowed {
		weight += a.weight
	}
	for _, a := range dnsAllowed {
		count := math.Round(float64(q-b) * 0.62 * float64(a.weight) / float64(weight) * jitter(a.name))
		allowed = append(allowed, dnsCount{a.name, int(count)})
	}
	weight = 0
	for _, n := range dnsBlocked {
		weight += n.weight
	}
	for _, n := range dnsBlocked {
		count := math.Round(float64(b) * 0.8 * float64(n.weight) / float64(weight) * jitter(n.name))
		blocked = append(blocked, dnsCount{n.name, int(count)})
	}
	top := func(rows []dnsCount) []dnsCount {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, func(x, y dnsCount) int { return cmp.Compare(y.Count, x.Count) })
		return rows[:min(20, len(rows))]
	}
	clients := d.clientCounts(hours, q, b)
	topClients := func(key func(dnsClientRow) int) []dnsClientRow {
		rows := slices.Clone(clients)
		slices.SortStableFunc(rows, func(x, y dnsClientRow) int { return cmp.Compare(key(y), key(x)) })
		return rows
	}
	count := func(c dnsClientRow) int { return c.Count }
	blockedOf := func(c dnsClientRow) int { return c.Blocked }
	allowedOf := func(c dnsClientRow) int { return c.Count - c.Blocked }
	topClientRows := topClients(count)
	topAllowed := slices.DeleteFunc(topClients(allowedOf), func(c dnsClientRow) bool { return c.Count-c.Blocked <= 0 })
	topBlocked := topClients(blockedOf)
	topBlocked = slices.DeleteFunc(topBlocked[:min(20, len(topBlocked))], func(c dnsClientRow) bool { return c.Blocked <= 0 })

	forwarded := max(0, q-b-c-local-safesearch)
	rows := make([]dnsCountryStat, len(geo.rows))
	for i, row := range geo.rows {
		rows[i] = row.dnsCountryStat
	}
	byShare := func(keep, key func(dnsCountryStat) int) []dnsCountryStat {
		out := slices.DeleteFunc(slices.Clone(rows), func(row dnsCountryStat) bool { return keep(row) <= 0 })
		slices.SortStableFunc(out, func(x, y dnsCountryStat) int { return cmp.Compare(key(y), key(x)) })
		return out[:min(20, len(out))]
	}
	passed := func(row dnsCountryStat) int { return row.Count - row.Blocked }
	listed := func(row dnsCountryStat) int { return row.ListBlocked + row.Blocked }

	pct := 0.0
	if q > 0 {
		pct = dnsRound(float64(b)/float64(q)*100, 1)
	}
	totals := M{"queries": q, "blocked": b, "blocked_pct": pct, "cached": c, "safesearch": safesearch,
		"services": int(math.Round(float64(b) * 0.064)), "local": local, "avg_ms": dnsRound(rng.Float(6.1, 7.4), 1),
		"country_blocked": geo.countryBlocked, "unknown_blocked": geo.unknownBlocked, "list_blocked_known": geo.listBlockedKnown}
	granularity := "hour"
	if hours == 720 {
		granularity = "day"
	}
	upstream := func(address string, share, from, to float64) M {
		return M{"address": address, "count": int(math.Round(float64(forwarded) * share)), "avg_ms": dnsRound(rng.Float(from, to), 1)}
	}
	return M{
		"hours": hours, "granularity": granularity, "totals": totals, "series": d.series(r, hours),
		"top_domains":         top(slices.Concat(allowed, blocked)),
		"top_blocked":         top(blocked),
		"top_allowed":         top(allowed),
		"top_clients":         topClientRows[:min(20, len(topClientRows))],
		"top_clients_allowed": topAllowed[:min(20, len(topAllowed))],
		"top_clients_blocked": topBlocked,
		"top_upstreams": L{
			upstream(dnsQuad9, 0.556, 14.2, 17.1), upstream(dnsCloud, 0.392, 10.8, 12.9),
			upstream(dnsADUp, 0.038, 0.7, 1.3), upstream("192.168.10.1", 0.014, 1.6, 2.6),
		},
		"top_countries":         rows[:min(20, len(rows))],
		"top_countries_allowed": byShare(passed, passed),
		"top_countries_blocked": byShare(listed, listed),
	}
}

// clientCounts are the queries and blocked ones per client, the blocked ones scaled to add up to b.
func (dns) clientCounts(hours, q, b int) []dnsClientRow {
	weight := 0.0
	for _, dev := range dnsDevices {
		weight += dev.share
	}
	counts, blocked := make([]float64, len(dnsDevices)), make([]float64, len(dnsDevices))
	blockedSum := 0.0
	for i, dev := range dnsDevices {
		counts[i] = float64(q) * dev.share / weight * newRandom("dns.client."+strconv.Itoa(hours)+"."+dev.ip).Float(0.9, 1.1)
		blocked[i] = counts[i] * dev.blockRate
		blockedSum += blocked[i]
	}
	scale := float64(b) / max(1, blockedSum)
	rows := make([]dnsClientRow, len(dnsDevices))
	for i, dev := range dnsDevices {
		rows[i] = dnsClientRow{dev.ip, dnsClientName(dev.ip), int(math.Round(counts[i])), int(math.Round(min(counts[i], blocked[i]*scale)))}
	}
	return rows
}

type dnsGeoRows struct {
	rows                                                      []dnsCountryRow // most queries first
	unknown, unknownBlocked, countryBlocked, listBlockedKnown int
}

// countryRows are the countries of a range and the totals that go with them.
func (dns) countryRows(hours, q, b, local, safesearch int) dnsGeoRows {
	public := float64(max(0, q-b-local-safesearch)) * 0.93
	unknownBlocked := int(math.Round(float64(b) * 0.055))
	geo := dnsGeoRows{unknown: int(math.Round(public * 0.011)), unknownBlocked: unknownBlocked}
	for _, c := range dnsCountries {
		r := newRandom("dns.country." + strconv.Itoa(hours) + "." + c.code)
		row := dnsCountryRow{dnsCountryStat: dnsCountryStat{Code: c.code}}
		row.Count = int(math.Round(public * c.share / 100 * r.Float(0.92, 1.08)))
		if slices.Contains(dnsGeoBlocked, c.code) {
			row.Blocked = int(math.Round(float64(row.Count) * 0.91))
		}
		row.ListBlocked = int(math.Round(float64(b-unknownBlocked) * 0.93 * c.blockedShare / 100 * r.Float(0.92, 1.08)))
		if c.code == "CN" {
			row.Removed = int(math.Round(float64(row.Count) * 0.03))
		}
		scale := 1.0
		if hours == 24 {
			scale = 0.8
		}
		row.Clients = max(1, int(math.Round(float64(c.clients)*scale)))
		geo.countryBlocked += row.Blocked
		geo.listBlockedKnown += row.ListBlocked
		geo.rows = append(geo.rows, row)
	}
	slices.SortStableFunc(geo.rows, func(x, y dnsCountryRow) int {
		return cmp.Or(cmp.Compare(y.Count+y.ListBlocked, x.Count+x.ListBlocked), cmp.Compare(x.Code, y.Code))
	})
	return geo
}

func (d dns) countries(r *Request, hours int) M {
	hours = dnsRange(hours)
	q, b, _ := d.sums(r, hours)
	local, safesearch := dnsShares(q)
	geo := d.countryRows(hours, q, b, local, safesearch)
	return M{"hours": hours, "countries": geo.rows, "unknown": geo.unknown, "unknown_blocked": geo.unknownBlocked}
}
