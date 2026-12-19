package timeserver

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/chart"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// clients are the devices that asked for the time, and how many requests there were.
type clients struct {
	modules.Page
	Hours  int    `live:"hours" url:"stunden" except:"24"`
	Search string `live:"search" url:"suche" except:""`
	Range  string `live:"range"` // of the chart

	failed     *modules.Failure
	items      []client
	total      int
	requests   []requests
	statFailed *modules.Failure
}

type client struct {
	Address       string   `json:"address"`
	Name          string   `json:"name"`
	Family        string   `json:"family"`
	Requests      int64    `json:"requests"`
	Dropped       int64    `json:"dropped"`
	Interval      *float64 `json:"interval_s"`
	RequestsTotal int64    `json:"requests_total"`
	DroppedTotal  int64    `json:"dropped_total"`
	First         int64    `json:"first_seen_at"`
	Last          int64    `json:"last_seen_at"`
	LastSeconds   *float64 `json:"last_seen_s"`
}

// requests are those of one period.
type requests struct {
	At       int64 `json:"at"`
	Requests int64 `json:"requests"`
	Dropped  int64 `json:"dropped"`
	Clients  int   `json:"clients"`
}

// windows of the list in hours
var windows = []ui.Option{{Value: "1", Label: "1 Stunde"}, {Value: "24", Label: "24 Stunden"}, {Value: "168", Label: "7 Tage"}, {Value: "720", Label: "30 Tage"}}

func (p *clients) setRange(_ *live.Ctx, args live.Args) error {
	p.Range = periodOf(args)
	return nil
}

func (p *clients) clearCounters(c *live.Ctx, _ live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: "/api/clients", Done: "Zähler der Clients zurückgesetzt."})
	return err
}

func (p *clients) Render(c *live.Ctx) (templ.Component, error) {
	if !slices.ContainsFunc(windows, func(o ui.Option) bool { return o.Value == strconv.Itoa(p.Hours) }) {
		p.Hours = 24
	}
	query := url.Values{"hours": {strconv.Itoa(p.Hours)}}
	if needle := strings.TrimSpace(p.Search); needle != "" {
		query.Set("search", needle)
	}
	var list struct {
		Items []client `json:"items"`
		Total int      `json:"total"`
	}
	if p.failed = p.Load(c, "/api/clients", query, &list); p.failed != nil {
		return clientsView(p), nil
	}
	p.items, p.total = list.Items, list.Total
	var stats struct {
		Requests []requests `json:"requests"`
	}
	p.statFailed = p.Load(c, "/api/stats", url.Values{"range": {p.Range}}, &stats)
	p.requests = stats.Requests
	return clientsView(p), nil
}

func (p *clients) summary() string {
	var asked, dropped int64
	for _, c := range p.items {
		asked += c.Requests
		dropped += c.Dropped
	}
	text := fmt.Sprintf("%d Clients", p.total)
	if p.total == 1 {
		text = "1 Client"
	}
	text += " · " + format.Millions(asked) + " Anfragen"
	if dropped > 0 {
		text += ", " + format.Millions(dropped) + " abgewiesen"
	}
	return text
}

// about is the line below the address: the name and the kind of address.
func (c client) about() string {
	family := map[string]string{"ipv4": "IPv4", "ipv6": "IPv6"}[c.Family]
	if c.Name != "" {
		return c.Name + " · " + family
	}
	return family
}

func (c client) interval() string {
	if c.Interval == nil || *c.Interval < 1 {
		return "–"
	}
	return "alle " + seconds(*c.Interval)
}

func (c client) last(now time.Time) string {
	if c.LastSeconds != nil {
		return "vor " + seconds(*c.LastSeconds)
	}
	return modules.Ago(c.Last, now)
}

func (p *clients) chart() *chart.Chart {
	values := make([][]float64, len(p.requests))
	for i, r := range p.requests {
		dropped := min(max(0, r.Dropped), max(0, r.Requests))
		values[i] = []float64{float64(max(0, r.Requests) - dropped), float64(dropped)}
	}
	c := chart.Stack(values, chart.Look{Width: 1000, Height: 200, Left: 52, Ticks: 3, Gap: 2, TightGap: 0.5, Min: 1})
	for i, every := 0, c.Every(90); i < len(values); i += every {
		c.Label(i, axisTime(p.requests[i].At, p.Range))
	}
	return c
}

func (r requests) tip(period string) string {
	return fmt.Sprintf("%s\n%s Anfragen, %s abgewiesen\n%d Clients", tipTime(r.At, period), format.Millions(r.Requests), format.Millions(r.Dropped), r.Clients)
}

func count(v float64) string { return format.Millions(int64(v)) }
