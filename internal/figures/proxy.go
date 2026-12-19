package figures

import (
	"cmp"
	"context"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pk95core/internal/chart"
	"pk95core/internal/format"
)

// Proxy are the figures of PK95 Proxy.
type Proxy struct {
	Requests int64
	ErrorPct float64
	Bytes    int64
	Bans     *int64
	Hidden   []string // clients that were left out
	Series   []ProxyBucket
	BucketMS int64
	Down     []DownHost
	Expiring []Expiring
	Vulns    int
	WAF      *WAFToday // nil: this Proxy has no web firewall
}

// ProxyBucket is a section of the chart.
type ProxyBucket struct {
	At       int64  `json:"ts"`
	End      *int64 `json:"end"` // since 1.1.1: the sections follow the local day
	Requests int64  `json:"requests"`
	OK       int64  `json:"s2xx"`
	Moved    int64  `json:"s3xx"`
	Client   int64  `json:"s4xx"`
	Server   int64  `json:"s5xx"`
	Out      int64  `json:"bytes"` // to the visitors
	In       int64  `json:"bytes_in"`
}

type DownHost struct{ Domain, Error string }

// Expiring is a certificate that runs out soon; negative Days: it has.
type Expiring struct {
	Domain string
	Days   int
}

// WAFToday is the web firewall since midnight.
type WAFToday struct {
	Known        bool // false: it runs, but there are no numbers
	Hits, Blocks int64
	Rules        []WAFRule
	Hosts        []WAFHost
}

type WAFRule struct {
	ID      flexible `json:"rule_id"`
	Message string   `json:"msg"`
	Count   int64    `json:"count"`
}

type WAFHost struct {
	Domain string `json:"domain"`
	Count  int64  `json:"count"`
}

// flexible is a text that some versions send as a number.
type flexible string

func (f *flexible) UnmarshalJSON(raw []byte) error {
	if text, err := strconv.Unquote(string(raw)); err == nil {
		*f = flexible(text)
	} else if string(raw) != "null" {
		*f = flexible(raw)
	}
	return nil
}

// WAFStatus is the state of the web firewall.
type WAFStatus struct {
	CRS     string `json:"crs_version"`
	Coraza  string `json:"coraza_version"`
	Loaded  bool   `json:"rules_loaded"`
	Error   string `json:"error"`
	Module  *bool  `json:"module"`
	Skipped int64  `json:"bypassed_today"`
	// Targets is there since 1.9.0, also without a host
	Targets *[]string `json:"exception_targets"`
	Hosts   []struct {
		ID     int64  `json:"host_id"`
		Domain string `json:"domain"`
		Mode   string `json:"mode"`
		Error  string `json:"error"`
	} `json:"hosts"`
}

// Known says whether this Proxy has a web firewall at all: a Caddy without the module reports so.
func (w *WAFStatus) Known() bool {
	if w.Module != nil {
		return *w.Module
	}
	return w.Loaded || !strings.Contains(w.Error, "ohne WAF-Modul")
}

func (s *Service) proxy(ctx context.Context, src *source) (*Figures, error) {
	type stats struct {
		Requests int64         `json:"requests"`
		Errors   int64         `json:"errors_5xx"`
		Out      int64         `json:"bytes"`
		In       int64         `json:"bytes_in"`
		BucketMS int64         `json:"bucket_ms"`
		Series   []ProxyBucket `json:"series"`
	}
	st, err := get[stats](ctx, src, "/api/stats", url.Values{"range": {"24h"}, "exclude_client": src.hidden})
	if err != nil {
		return nil, err
	}
	p := &Proxy{Requests: st.Requests, ErrorPct: share(st.Errors, st.Requests), Bytes: st.Out + st.In, Hidden: src.hidden,
		Series: st.Series, BucketMS: cmp.Or(st.BucketMS, time.Hour.Milliseconds())}
	f := &Figures{Proxy: p}

	// the rest is a bonus: what fails leaves its figure empty
	type security struct {
		Bans *int64 `json:"bans_total"`
	}
	type host struct {
		ID      int64    `json:"id"`
		Domains []string `json:"domains"`
		Enabled bool     `json:"enabled"`
	}
	type check struct {
		Host  int64  `json:"host_id"`
		Known bool   `json:"upstream_known"`
		Up    *bool  `json:"upstream_up"`
		Error string `json:"upstream_error"`
	}
	type certificate struct {
		Domain  string `json:"domain"`
		Name    string `json:"name"`
		Enabled *bool  `json:"enabled"`
		Status  string `json:"status"`
		Until   int64  `json:"not_after"`
	}
	type certificates struct {
		Hosts  []certificate `json:"hosts"`
		Custom []certificate `json:"custom"`
	}
	type updates struct {
		Vulns struct {
			Vulns []struct{} `json:"vulns"`
		} `json:"vulns"`
	}
	type wafStats struct {
		Hits   *int64    `json:"hits"`
		Blocks int64     `json:"blocks"`
		Rules  []WAFRule `json:"top_rules"`
		Hosts  []WAFHost `json:"top_hosts"`
	}
	now := s.now().In(format.Zone)
	var (
		bans   *security
		hosts  *[]host
		checks *[]check
		certs  *certificates
		update *updates
		status *WAFStatus
		hits   *wafStats
		wait   sync.WaitGroup
	)
	wait.Go(func() { bans = bonus[security](ctx, src, "/api/security", nil) })
	wait.Go(func() { hosts = bonus[[]host](ctx, src, "/api/hosts", nil) })
	wait.Go(func() { checks = bonus[[]check](ctx, src, "/api/hosts/checks", nil) })
	wait.Go(func() { certs = bonus[certificates](ctx, src, "/api/certificates", nil) })
	wait.Go(func() { update = bonus[updates](ctx, src, "/api/updates", nil) })
	wait.Go(func() {
		if status = bonus[WAFStatus](ctx, src, "/api/waf/status", nil); status == nil || !status.Known() {
			status = nil
			return
		}
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, format.Zone)
		hits = bonus[wafStats](ctx, src, "/api/waf/stats", url.Values{
			"from": {strconv.FormatInt(midnight.UnixMilli(), 10)}, "to": {strconv.FormatInt(now.UnixMilli(), 10)}})
	})
	wait.Wait()

	if bans != nil {
		p.Bans = bans.Bans
	}
	if hosts != nil && checks != nil {
		for _, c := range *checks {
			i := slices.IndexFunc(*hosts, func(h host) bool { return h.ID == c.Host })
			if !c.Known || c.Up == nil || *c.Up || i < 0 || !(*hosts)[i].Enabled {
				continue
			}
			p.Down = append(p.Down, DownHost{first((*hosts)[i].Domains), c.Error})
		}
	}
	if certs != nil {
		for _, c := range append(certs.Hosts, certs.Custom...) {
			left := time.Unix(c.Until, 0).Sub(now)
			if c.Enabled != nil && !*c.Enabled || cmp.Or(c.Status, "ok") != "ok" || c.Until <= 0 || left >= 14*24*time.Hour {
				continue
			}
			p.Expiring = append(p.Expiring, Expiring{cmp.Or(c.Domain, c.Name, "?"), int(math.Floor(left.Hours() / 24))})
		}
		slices.SortStableFunc(p.Expiring, func(a, b Expiring) int { return a.Days - b.Days })
	}
	if update != nil {
		p.Vulns = len(update.Vulns.Vulns)
	}
	if status != nil {
		p.WAF = &WAFToday{}
		if hits != nil && hits.Hits != nil {
			*p.WAF = WAFToday{Known: true, Hits: *hits.Hits, Blocks: hits.Blocks, Rules: hits.Rules[:min(3, len(hits.Rules))], Hosts: hits.Hosts[:min(3, len(hits.Hosts))]}
		}
		f.Warnings = wafWarnings(status)
	}
	return f, nil
}

// wafWarnings: the firewall fails open, so a host whose rules did not load runs without protection.
func wafWarnings(w *WAFStatus) []Warning {
	var out []Warning
	if !w.Loaded {
		text := "Web-Firewall: Die Regeln sind nicht geladen, kein Host ist geschützt"
		if reason := strings.TrimSpace(w.Error); reason != "" {
			text += ": " + reason
		} else {
			text += "."
		}
		out = append(out, Warning{text, "waf", true})
	}
	for _, h := range w.Hosts {
		if reason := strings.TrimSpace(h.Error); reason != "" {
			name := cmp.Or(h.Domain, "Host "+strconv.FormatInt(h.ID, 10))
			out = append(out, Warning{"Web-Firewall für " + name + " nicht geladen, der Host läuft ohne Schutz: " + reason, "waf", true})
		}
	}
	return out
}

func first(list []string) string {
	if len(list) == 0 {
		return "?"
	}
	return list[0]
}

// ProxyParts are the colors of a bar, from below: 2xx, 3xx, 4xx, 5xx.
var ProxyParts = []string{"fill-cerulean-600", "fill-cerulean-300", "fill-amber-500", "fill-rose-500"}

// ProxyChart is the chart of the requests; Tips has a text per bar.
type ProxyChart struct {
	*chart.Chart
	Tips []string
}

// ChartProxy draws the requests by the class of their status.
func ChartProxy(series []ProxyBucket, bucketMS int64, width, height, left float64, ticks int) *ProxyChart {
	out := &ProxyChart{}
	values := make([][]float64, len(series))
	for i, b := range series {
		values[i] = []float64{float64(b.OK), float64(b.Moved), float64(b.Client), float64(b.Server)}
		out.Tips = append(out.Tips, b.Span(bucketMS)+"\n"+format.Count(b.Requests)+" Anfragen")
	}
	out.Chart = overTime(series, values, bucketMS, width, height, left, ticks)
	return out
}

// ChartTraffic draws one amount of data.
func ChartTraffic(series []ProxyBucket, value func(ProxyBucket) int64, bucketMS int64, width, height, left float64, ticks int) *chart.Chart {
	values := make([][]float64, len(series))
	for i, b := range series {
		values[i] = []float64{float64(value(b))}
	}
	return overTime(series, values, bucketMS, width, height, left, ticks)
}

// overTime stacks the values of each section, with its time below.
func overTime(series []ProxyBucket, values [][]float64, bucketMS int64, width, height, left float64, ticks int) *chart.Chart {
	c := chart.Stack(values, chart.Look{Width: width, Height: height, Left: left, Ticks: ticks, Gap: 3, TightGap: 1, Min: 2, Seam: true})
	layout := "15:04"
	if bucketMS >= 3*time.Hour.Milliseconds() {
		layout = "02.01."
	}
	for i := 0; i < len(series); i += c.Every(70) {
		c.Label(i, format.Millis(series[i].At).Format(layout))
	}
	return c
}

// Until is the end of the section. Days on which the clocks change have longer and shorter ones; a Proxy
// before 1.1.1 does not say so.
func (b ProxyBucket) Until(bucketMS int64) int64 {
	if b.End != nil {
		return *b.End
	}
	return b.At + bucketMS
}

// Span writes the time of the section: "08.11. 14:00 bis 15:00".
func (b ProxyBucket) Span(bucketMS int64) string {
	layout := "15:04"
	if bucketMS >= time.Hour.Milliseconds() {
		layout = "02.01. 15:04"
	}
	return format.Millis(b.At).Format(layout) + " bis " + format.Millis(b.Until(bucketMS)).Format("15:04")
}
