package demo

import (
	"cmp"
	"math"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pk95core/internal/format"
)

// proxyTraffic reads the generated requests: the statistics, the access log and the page views.
type proxyTraffic struct {
	now    int64 // ms
	totals map[string][2]float64
}

func newProxyTraffic(now int64) proxyTraffic {
	return proxyTraffic{now: now, totals: map[string][2]float64{}}
}

// ---- statistics ------------------------------------------------------------------------------

func (t proxyTraffic) stats(q proxyQuery) M {
	rng := q.get("range")
	if !slices.Contains([]string{"1h", "24h", "7d", "30d"}, rng) {
		rng = "24h"
	}
	host := q.get("host")
	all, rows := proxySample(), proxyFiltered(host, q.hideBots(), q.excluded(), "")
	share := float64(len(rows)) / float64(len(all))
	bounds := t.bucketBounds(rng)
	bucketMs := map[string]int64{"1h": 60_000, "24h": 1_800_000, "7d": 10_800_000, "30d": 43_200_000}[rng]
	n := float64(max(1, len(rows)))
	shareOf := func(test func(proxyRow) bool) float64 {
		count := 0
		for _, x := range rows {
			if test(x) {
				count++
			}
		}
		return float64(count) / n
	}
	s3 := shareOf(func(x proxyRow) bool { return x.status >= 300 && x.status < 400 })
	s4 := shareOf(func(x proxyRow) bool { return x.status >= 400 && x.status < 500 })
	s5 := shareOf(func(x proxyRow) bool { return x.status >= 500 })
	var sumBytes, sumIn int
	durations := make([]float64, len(rows))
	for i, x := range rows {
		sumBytes, sumIn, durations[i] = sumBytes+x.bytes, sumIn+x.bytesIn, x.ms
	}
	slices.Sort(durations)
	avgBytes, avgIn := float64(sumBytes)/n, float64(sumIn)/n
	outFrom, outTo := t.now-proxyOutageStart*1000, t.now-proxyOutageEnd*1000
	paperless := 0.0
	if host == "" || host == "paperless.muster.example" {
		paperless = 1
	}

	series := L{}
	var requests, bytes, bytesIn, errors4, errors5 int
	for i := 0; i+1 < len(bounds); i++ {
		start, end := bounds[i], bounds[i+1]
		h := func(k string) float64 { return proxyHash01(k + strconv.FormatInt(start, 10) + host) }
		count := float64(int(math.Round(t.between(start, end) * share)))
		outage := float64(max(0, min(end, outTo, t.now)-max(start, outFrom))) / 60_000
		failed := int(math.Round(outage * 9 * paperless))
		b := M{"ts": start}
		if bucketMs >= 10_800_000 {
			b["end"] = end
		}
		c3 := int(math.Round(count * s3 * (0.8 + float64(0.4*h("3")))))
		c4 := int(math.Round(count * s4 * (0.7 + float64(0.6*h("4")))))
		c5 := int(math.Round(count*s5*h("5")*2)) + failed
		total := int(count) + failed
		out := int(math.Round(count * avgBytes * (0.75 + float64(0.5*h("b")))))
		in := int(math.Round(count * avgIn * (0.5 + float64(1.0*h("i")))))
		b["s3xx"], b["s4xx"], b["s5xx"], b["requests"], b["s2xx"] = c3, c4, c5, total, max(0, total-c3-c4-c5)
		b["bytes"], b["bytes_in"] = out, in
		series = append(series, b)
		requests, bytes, bytesIn, errors4, errors5 = requests+total, bytes+out, bytesIn+in, errors4+c4, errors5+c5
	}

	unique := func(rows []proxyRow) float64 {
		seen := map[string]bool{}
		for _, x := range rows {
			seen[x.ip] = true
		}
		return float64(len(seen))
	}
	ipShare := unique(rows) / math.Max(1, unique(all))
	visitors := int(math.Round(float64(map[string]int{"1h": 31, "24h": 238, "7d": 702, "30d": 1966}[rng]) * ipShare *
		(0.95 + float64(0.1*proxyHash01("v"+strconv.FormatInt(t.now/600_000, 10))))))

	// the top lists: the shares of the sample, scaled to the volume of the series
	top := func(key func(proxyRow) string, limit int, only func(proxyRow) bool) L {
		var order []string
		counts, sizes := map[string]int{}, map[string]int{}
		for _, x := range rows {
			if only != nil && !only(x) {
				continue
			}
			k := key(x)
			if _, ok := counts[k]; !ok {
				order = append(order, k)
			}
			counts[k]++
			sizes[k] += x.bytes
		}
		slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(counts[b], counts[a]) })
		allBytes := float64(max(1, sumBytes))
		out := L{}
		for _, k := range order[:min(limit, len(order))] {
			if count := int(math.Round(float64(counts[k]) / n * float64(requests))); count > 0 {
				out = append(out, M{"key": k, "count": count, "bytes": int(math.Round(float64(sizes[k]) / allBytes * float64(bytes)))})
			}
		}
		return out
	}
	paths := top(func(x proxyRow) string { return x.path }, 10, nil)
	for _, p := range paths {
		p.(M)["bytes"] = 0
	}
	p95 := 0.0
	if i := int(math.Floor(float64(len(durations)) * 0.95)); i < len(durations) {
		p95 = durations[i]
	}
	sum := 0.0
	for _, d := range durations {
		sum += d
	}
	computed := t.now - 5000
	if rng == "30d" {
		computed = t.now - 60_000
	}
	return M{
		"range": rng, "from": bounds[0], "to": t.now, "computed_at": computed, "bucket_ms": bucketMs,
		"requests": requests, "visitors": visitors, "bytes": bytes, "bytes_in": bytesIn, "upload_since": t.now - 160*proxyDay,
		"errors_4xx": errors4, "errors_5xx": errors5, "bots": int(math.Round(float64(requests) * shareOf(func(x proxyRow) bool { return x.bot }))),
		"avg_ms": proxyRound1(sum / float64(max(1, len(durations)))), "p95_ms": p95, "series": series,
		"hosts":     top(func(x proxyRow) string { return x.host }, 10, nil),
		"paths":     paths,
		"ips":       top(func(x proxyRow) string { return x.ip }, 10, nil),
		"countries": top(func(x proxyRow) string { return x.country }, 300, nil),
		"clients":   top(func(x proxyRow) string { return x.client }, 10, nil),
		"protos":    top(func(x proxyRow) string { return x.proto }, 6, nil),
		"statuses":  top(func(x proxyRow) string { return strconv.Itoa(x.status) }, 10, nil),
		"referers":  top(func(x proxyRow) string { return x.referer }, 10, func(x proxyRow) bool { return x.referer != "" }),
	}
}

// bucketBounds are the limits of the buckets of the series (UTC ms, one more than buckets), as PK95 Proxy
// makes them: up to 30 minutes on the clock, 3 and 12 hours from local midnight. The last bucket holds now.
func (t proxyTraffic) bucketBounds(rng string) []int64 {
	var bounds []int64
	if rng == "1h" || rng == "24h" {
		bucket, count := int64(60_000), 60
		if rng == "24h" {
			bucket, count = 1_800_000, 48
		}
		to := (t.now/bucket + 1) * bucket
		for i := 0; i <= count; i++ {
			bounds = append(bounds, to-int64(count-i)*bucket)
		}
		return bounds
	}
	hours, count := 3, 56
	if rng == "30d" {
		hours, count = 12, 60
	}
	local := time.UnixMilli(t.now).In(format.Zone)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, format.Zone)
	start := midnight.Add(time.Duration(local.Hour()/hours*hours) * time.Hour)
	for i := count - 1; i >= -1; i-- {
		// real hours: on the days the clocks change the buckets after midnight are shifted by the hour
		bounds = append(bounds, start.Add(-time.Duration(i*hours)*time.Hour).UnixMilli())
	}
	return bounds
}

func (t proxyTraffic) clients(q proxyQuery) M {
	rows := proxyFiltered(q.get("host"), q.hideBots(), nil, "")
	total := t.between(t.now-proxyDay, t.now) * float64(len(rows)) / float64(len(proxySample()))
	var order []string
	counts, bots := map[string]int{}, map[string]bool{}
	for _, x := range rows {
		if _, ok := counts[x.client]; !ok {
			order = append(order, x.client)
		}
		counts[x.client]++
		bots[x.client] = x.bot
	}
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(counts[b], counts[a]) })
	n := float64(max(1, len(rows)))
	list := L{}
	for _, c := range order {
		list = append(list, M{"client": c, "count": max(1, int(math.Round(float64(counts[c])/n*total))), "is_bot": bots[c]})
	}
	return M{"range": "24h", "from": t.now - proxyDay, "to": t.now, "computed_at": t.now, "clients": list}
}

// ---- access log --------------------------------------------------------------------------------

var proxyStatusClass = regexp.MustCompile(`^[1-5]xx\n?$`)

func (t proxyTraffic) requests(q proxyQuery) L {
	limit := 100
	if _, ok := q["limit"]; ok {
		limit = proxyInt(q.get("limit"))
	}
	limit = max(1, min(500, limit))
	to, from := t.now+1, t.now-31*proxyDay
	if s := q.get("to"); proxyIsNumber(s) {
		to = min(to, int64(proxyInt(s)))
	}
	if s := q.get("from"); proxyIsNumber(s) {
		from = max(int64(proxyInt(s)), from)
	}
	host, status, country, client := q.get("host"), q.get("status"), q.get("country"), q.get("client")
	ip := proxyTrim(q.get("ip"))
	text := strings.ToLower(proxyTrim(q.get("q")))
	statusOK := func(code int) bool {
		if proxyStatusClass.MatchString(status) {
			return code/100 == int(status[0]-'0')
		}
		return strconv.Itoa(code) == status
	}
	hideBots, exclude := q.hideBots(), q.excluded()
	// exact filters of PK95 Proxy 1.10.2: the keys of the top lists of the statistics
	proto, referer, path := q.get("proto"), q.get("referer"), q.get("path")

	out, seen := L{}, 0
	for m := (to - 1) / 60_000; m >= from/60_000 && len(out) < limit && seen < 60_000; m-- {
		hits := t.minute(m)
		for i := len(hits) - 1; i >= 0; i-- {
			x := hits[i]
			if x.ts > t.now || x.ts >= to || x.ts < from {
				continue
			}
			seen++
			if (host == "" || x.host == host) &&
				(status == "" || statusOK(x.status)) &&
				strings.HasPrefix(x.ip, ip) && (country == "" || x.country == country) &&
				strings.Contains(strings.ToLower(x.path), text) && (!hideBots || !x.bot) && (client == "" || x.client == client) &&
				!slices.Contains(exclude, x.client) && (proto == "" || x.proto == proto) && (referer == "" || x.referer == referer) && (path == "" || x.path == path) {
				out = append(out, x.log(x.id, x.ts))
				if len(out) >= limit {
					break
				}
			}
		}
	}
	return out
}

// proxyTrim cuts spaces, line breaks and zero bytes at both ends.
func proxyTrim(s string) string { return strings.Trim(s, " \t\n\r\x00\x0b") }

// ---- page views per host and day -----------------------------------------------------------------

// proxyVisitorsPerDay are the visitors per day (working day, weekend) by Host header.
var proxyVisitorsPerDay = map[string][2]int{
	"nextcloud.muster.example": {26, 8}, "vault.muster.example": {19, 7}, "git.muster.example": {9, 2},
	"wiki.muster.example": {22, 3}, "paperless.muster.example": {8, 1}, "status.muster.example": {34, 21},
	"home.muster.example": {5, 4}, "cloud.muster.example": {4, 2}, "nas.muster.example": {3, 1},
	"shop.muster.example": {7, 6}, "": {14, 13}, proxyPublicIP: {11, 10}, "autodiscover.muster.example": {5, 4},
	"mail.muster.example": {6, 6},
}

// proxyDates are the last local dates, oldest first.
func (t proxyTraffic) dates(days int) []string {
	today := time.UnixMilli(t.now).In(format.Zone)
	out := make([]string, days)
	for i := range out {
		out[i] = time.Date(today.Year(), today.Month(), today.Day()-(days-1-i), 0, 0, 0, 0, format.Zone).Format("2006-01-02")
	}
	return out
}

var proxyDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\n?$`)

// proxyDayBounds are the start and end of a local day (ms).
func proxyDayBounds(date string) (int64, int64) {
	y, _ := strconv.Atoi(date[:4])
	m, _ := strconv.Atoi(date[5:7])
	d, _ := strconv.Atoi(date[8:10])
	return time.Date(y, time.Month(m), d, 0, 0, 0, 0, format.Zone).UnixMilli(), time.Date(y, time.Month(m), d+1, 0, 0, 0, 0, format.Zone).UnixMilli()
}

// hostShare is the share of a Host header in the sample, without bots and hidden clients.
type hostShare struct {
	host            string
	requests, pages float64
}

// hostShares are the shares by Host header in the order they first show up in the sample.
func proxyHostShares(exclude []string) []hostShare {
	all := float64(len(proxySample()))
	var out []hostShare
	at := map[string]int{}
	for _, x := range proxyFiltered("", true, exclude, "") {
		i, ok := at[x.host]
		if !ok {
			i = len(out)
			at[x.host] = i
			out = append(out, hostShare{host: x.host})
		}
		out[i].requests += 1 / all
		if x.page {
			out[i].pages += 1 / all
		}
	}
	return out
}

// proxyPoint are the page views, visitors and requests of a Host header on one day.
type proxyPoint struct{ pages, visitors, requests int }

func (p proxyPoint) json() M {
	return M{"pages": p.pages, "visitors": p.visitors, "requests": p.requests}
}

func (t proxyTraffic) dayPoint(host, date string, share hostShare) proxyPoint {
	total, full := t.dayTotal(date)
	y, _ := strconv.Atoi(date[:4])
	m, _ := strconv.Atoi(date[5:7])
	d, _ := strconv.Atoi(date[8:10])
	weekday := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Weekday()
	noise := func(k string) float64 { return 0.85 + float64(0.3*proxyHash01(k+host+date)) }
	base, ok := proxyVisitorsPerDay[host]
	if !ok {
		base = [2]int{2, 1}
	}
	if weekday == time.Sunday || weekday == time.Saturday {
		base[0] = base[1]
	}
	p := proxyPoint{pages: int(math.Round(total * share.pages * noise("p"))), requests: int(math.Round(total * share.requests * noise("r")))}
	if p.requests > 0 {
		p.visitors = max(1, int(math.Round(float64(base[0])*noise("v")*math.Pow(full, 0.5))))
	}
	return p
}

// dayTotal is the number of requests of a local day so far and how far the day has come (1 for past days).
func (t proxyTraffic) dayTotal(date string) (float64, float64) {
	if v, ok := t.totals[date]; ok {
		return v[0], v[1]
	}
	start, end := proxyDayBounds(date)
	total := t.between(start, end)
	full := 1.0
	if end > t.now {
		// what the rest of today would bring
		rest := 0.0
		for m := t.now/60_000 + 1; m*60_000 < end; m += 10 {
			rest += float64(proxyCount(m) * 10)
		}
		full = math.Min(1, total/math.Max(1, total+rest))
	}
	t.totals[date] = [2]float64{total, full}
	return total, full
}

func proxyHostType(host string) string {
	switch _, configured := proxyDomainHost(host); {
	case host == "":
		return "none"
	case net.ParseIP(host) != nil:
		return "ip"
	case configured:
		return "configured"
	}
	return "unknown"
}

func (t proxyTraffic) daily(q proxyQuery) M {
	days := 7
	if n := proxyInt(q.get("days")); n == 30 {
		days = 30
	}
	dates := t.dates(days)
	type entry struct {
		host   string
		total  proxyPoint
		series L
	}
	var hosts []entry
	for _, share := range proxyHostShares(q.excluded()) {
		e := entry{host: share.host, series: L{}}
		for _, date := range dates {
			p := t.dayPoint(share.host, date, share)
			if p.requests == 0 {
				continue
			}
			e.series = append(e.series, proxyBeside(M{"date": date, "estimated": false}, p.json()))
			e.total = proxyPoint{e.total.pages + p.pages, e.total.visitors + p.visitors, e.total.requests + p.requests}
		}
		if len(e.series) > 0 {
			hosts = append(hosts, e)
		}
	}
	slices.SortStableFunc(hosts, func(a, b entry) int {
		return cmp.Or(cmp.Compare(b.total.pages, a.total.pages), cmp.Compare(b.total.requests, a.total.requests))
	})
	list := L{}
	for _, e := range hosts {
		list = append(list, M{"host": e.host, "host_type": proxyHostType(e.host), "total": e.total.json(), "series": e.series})
	}
	from, _ := proxyDayBounds(dates[0])
	_, to := proxyDayBounds(dates[days-1])
	return M{"days": dates, "from": from, "to": to, "since_page_tracking": time.UnixMilli(t.now).In(format.Zone).AddDate(0, 0, -160).Format("2006-01-02"),
		"computed_at": t.now - 20_000, "hosts": list}
}

// visitors tells who visited a host on a day: the visitors of dayPoint with their page views.
func (t proxyTraffic) visitors(q proxyQuery) M {
	host, date := q.get("host"), q.get("date")
	if !proxyDate.MatchString(date) {
		date = t.dates(1)[0]
	}
	pagesOnly := q.get("pages_only") != "0"
	var share hostShare
	for _, s := range proxyHostShares(q.excluded()) {
		if s.host == host {
			share = s
		}
	}
	point := t.dayPoint(host, date, share)
	start, dayEnd := proxyDayBounds(date)
	end := min(dayEnd, t.now)
	kind := proxyHostType(host)
	configured := kind == "configured"
	r := newRandom("proxy-visitors-" + host + date)

	// who comes: the office and the employees for the company's services, scanners for the rest
	var people []proxyPeer
	if configured && !slices.Contains([]string{"shop.muster.example", "status.muster.example", "cloud.muster.example"}, host) {
		people = append(append(people, proxyLAN...), proxyRemote...)
		shuffle(r, people)
		slices.SortStableFunc(people, func(a, b proxyPeer) int {
			return cmp.Compare(map[bool]int{true: 0, false: 1}[a.country == "LAN"], map[bool]int{true: 0, false: 1}[b.country == "LAN"])
		})
	}
	if !configured || host == "shop.muster.example" {
		for _, p := range proxyScanners {
			if _, bot := proxyClassify(p.ua); !bot {
				people = append(people, p)
			}
		}
		shuffle(r, people)
	}
	for k := 0; len(people) < point.visitors; k++ {
		people = append(people, proxyPeer{"192.0.2." + strconv.Itoa(20+k%90), proxyCountries[k%25], "", []string{proxyChrome, proxySafari, proxyIPhone, proxyAndroid}[k%4]})
	}
	people = people[:min(200, point.visitors)]

	routes, ok := proxyRoutes[host]
	if !ok {
		routes = proxyRoutes["scan"]
	}
	weights := make([]float64, len(people))
	sum := 0.0
	for i := range weights {
		f := r.Float(0.05, 1.0)
		weights[i] = f * f
		sum += weights[i]
	}
	sum = math.Max(0.001, sum)
	visitors := L{}
	for i, p := range people {
		pages := 0
		if configured {
			pages = int(math.Round(float64(point.pages) * weights[i] / sum))
		}
		requests := max(pages, int(math.Round(float64(point.requests)*weights[i]/sum)), 1)
		dayStart := start
		if p.country == "LAN" {
			dayStart += 7 * 3_600_000
		}
		first := min(end-60_000, dayStart+int64(r.Int(0, int(math.Max(1, float64(end-dayStart)*0.7)))))
		last := max(first, min(end, first+int64(r.Int(60_000, 9*3_600_000))))
		var candidates []proxyRoute
		for _, x := range routes {
			if !pagesOnly || (x.page && x.method == "GET" && x.status < 300) || !configured {
				candidates = append(candidates, x)
			}
		}
		if len(candidates) == 0 {
			candidates = routes
		}
		count, shown := min(requests, 12), requests
		if pagesOnly {
			shown = pages
			if configured {
				count = min(pages, 12)
			}
		}
		client, _ := proxyClassify(p.ua)
		paths := L{}
		for j := 0; j < count; j++ {
			x := proxyRoutePick(r, candidates)
			path := strings.NewReplacer("{user}", "a.schmidt", "{n}", strconv.Itoa(r.Int(120, 4890)), "{token}", proxyTokens[0], "{icon}", "github.com", "{hash}", "a41f09c2d7").Replace(x.path)
			ts, status, referer := first, x.status, ""
			if count > 1 {
				ts += int64(float64(last-first) * (float64(j) / float64(count-1)))
			}
			if status == 304 {
				status = 200
			}
			if j > 0 && x.page {
				referer = "https://" + host + "/"
			}
			paths = append(paths, M{"ts": ts, "method": x.method, "path": path, "status": status, "client": client, "referer": referer})
		}
		visitors = append(visitors, M{"ip": p.ip, "country": p.country, "clients": L{client}, "is_bot": false, "pages": pages, "requests": requests,
			"first": first, "last": last, "paths": paths, "paths_truncated": shown > count})
	}
	return M{"host": host, "host_type": kind, "date": date, "from": start, "to": dayEnd, "estimated": false, "computed_at": t.now - 20_000,
		"pages_only": pagesOnly, "total_visitors": point.visitors, "visitors_truncated": point.visitors > 200, "visitors": visitors}
}
