package webproxy

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// views are the page views of all hosts as a heat map, one column per day. A click on a number shows who it was.
type views struct {
	modules.Page
	Days   int64  `live:"days" url:"days" except:"7"`
	Metric string `live:"metric" url:"metric" except:"pages"`
	Host   string `live:"host" url:"host"`
	Sort   string `live:"sort" url:"sort" except:"total"` // "total", "host" or a day of the table
	Dir    string `live:"dir" url:"dir" except:"desc"`

	// the dialog with the visitors, nil = closed. An empty host is valid: requests without a Host header
	VisitHost *string `live:"visitHost,locked"`
	VisitDay  string  `live:"visitDate,locked"`
	VisitAll  bool    `live:"visitAll"` // all requests, not only pages

	data      daily
	rows      []viewsRow
	totals    map[string]int64 // per day
	estimated map[string]bool
	total     int64
	most      int64 // the biggest number of a day, without it the scale has no end
	visit     *visit

	shared *dailies
	who    *minute[visitorList]
	names  *minute[map[string]string]
}

// viewsRow is a host with its figures.
type viewsRow struct {
	hostDays
	Host  string
	Total int64
}

func (p *views) Mount(*live.Ctx) error { p.sane(); return nil }

func (p *views) Updated(*live.Ctx, string) error { p.sane(); return nil }

// sane replaces what the page does not know, as from an address.
func (p *views) sane() {
	if p.Days != 30 {
		p.Days = 7
	}
	if !slices.ContainsFunc(dailyMetrics, func(o ui.Option) bool { return o.Value == p.Metric }) {
		p.Metric = dailyMetrics[0].Value
	}
	if p.Dir != "asc" {
		p.Dir = "desc"
	}
	if p.Sort != "host" && !isDay(p.Sort) {
		p.Sort = "total"
	}
	p.Host = cut(strings.TrimSpace(p.Host), 253)
}

func (p *views) setDays(_ *live.Ctx, args live.Args) error {
	p.Days = args.Int(0)
	p.sane()
	return nil
}

func (p *views) setMetric(_ *live.Ctx, args live.Args) error {
	p.Metric = args.String(0)
	p.sane()
	return nil
}

func (p *views) sortBy(_ *live.Ctx, args live.Args) error {
	key := args.String(0)
	if p.Sort == key {
		p.Dir = ui.When(p.Dir == "asc", "desc", "asc")
	} else {
		p.Sort, p.Dir = key, ui.When(key == "host", "asc", "desc")
	}
	p.sane()
	return nil
}

func (p *views) showVisitors(_ *live.Ctx, args live.Args) error {
	host, day := cut(strings.TrimSpace(args.String(0)), 253), args.String(1)
	if isDay(day) {
		p.VisitHost, p.VisitDay, p.VisitAll = &host, day, false
	}
	return nil
}

func (p *views) closeVisitors(*live.Ctx, live.Args) error {
	p.VisitHost, p.VisitDay = nil, ""
	return nil
}

// hideClient adds a client to those hidden on Proxy → Zugriffe.
func (p *views) hideClient(c *live.Ctx, args live.Args) error {
	name := clientName(args.String(0))
	hidden, err := hiddenClients(c, p.Store)
	if err != nil {
		return err
	}
	list, refused := hideOne(hidden, name)
	if refused != "" {
		c.Notice("error", refused)
		return nil
	}
	if err := hideClients(c, p.Store, list); err != nil {
		return err
	}
	c.Notice("success", "„"+name+"“ ist ausgeblendet, auch in den Zugriffen und Aufrufen.")
	return nil
}

func (p *views) Render(c *live.Ctx) (templ.Component, error) {
	var err error
	if p.data, err = p.shared.load(c, &p.Page, int(p.Days)); err != nil {
		return nil, err
	}
	p.arrange()
	if p.VisitHost != nil {
		installed, err := p.Apps.App(c, p.App)
		if err != nil {
			return nil, err
		}
		if p.visit, err = p.loadVisit(c, installed); err != nil {
			return nil, err
		}
	}
	return viewsView(p), nil
}

// arrange sorts the hosts and adds up their days.
func (p *views) arrange() {
	p.rows, p.totals, p.estimated, p.total, p.most = nil, map[string]int64{}, map[string]bool{}, 0, 1
	for name, h := range p.data.Hosts {
		for day, f := range h.Series {
			p.estimated[day] = p.estimated[day] || f.Estimated
		}
		if p.Host == "" || p.Host == name {
			p.rows = append(p.rows, viewsRow{h, name, h.Total.metric(p.Metric)})
		}
	}
	slices.SortFunc(p.rows, func(a, b viewsRow) int {
		if own := a.Type == hostTypes[0]; own != (b.Type == hostTypes[0]) {
			if own { // names without a host of their own are a group at the end
				return -1
			}
			return 1
		}
		by := cmp.Or(cmp.Compare(a.Total, b.Total), byName(b.Host, a.Host))
		switch p.Sort {
		case "host":
			by = byName(a.Host, b.Host)
		case "total":
		default:
			by = cmp.Or(cmp.Compare(a.Series[p.Sort].metric(p.Metric), b.Series[p.Sort].metric(p.Metric)), by)
		}
		if p.Dir == "desc" {
			return -by
		}
		return by
	})
	for _, r := range p.rows {
		for _, day := range p.data.Days {
			n := r.Series[day].metric(p.Metric)
			p.totals[day] += n
			p.total += n
			p.most = max(p.most, n)
		}
	}
}

// hosts are the names to choose from.
func (p *views) hosts() []ui.Option {
	var out []ui.Option
	for name, h := range p.data.Hosts {
		if name != "" {
			out = append(out, ui.Option{Value: name, Label: name, Hint: format.Count(h.Total.metric(p.Metric))})
		}
	}
	slices.SortFunc(out, func(a, b ui.Option) int { return byName(a.Value, b.Value) })
	if _, ok := p.data.Hosts[p.Host]; !ok && p.Host != "" {
		out = append(out, ui.Option{Value: p.Host, Label: p.Host})
	}
	return out
}

func (p *views) order(key string) string {
	if p.Sort != key {
		return "none"
	}
	return ui.When(p.Dir == "asc", "ascending", "descending")
}

func (p *views) arrow(key string) string {
	if p.Sort != key {
		return ""
	}
	return ui.When(p.Dir == "asc", "↑", "↓")
}

// log links the access log with filters, empty ones are left out.
func (p *views) log(filters ...string) string {
	query := url.Values{}
	for i := 0; i+1 < len(filters); i += 2 {
		if filters[i+1] != "" {
			query.Set(filters[i], filters[i+1])
		}
	}
	return p.Link("log") + "?" + query.Encode()
}

// byName compares without capitals and with numbers by their value: web2 comes before web10.
func byName(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	for a != "" && b != "" {
		if m, n := digits(a), digits(b); m > 0 && n > 0 {
			x, y := strings.TrimLeft(a[:m], "0"), strings.TrimLeft(b[:n], "0")
			if c := cmp.Or(len(x)-len(y), strings.Compare(x, y)); c != 0 {
				return c
			}
			a, b = a[m:], b[n:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

// visit is what the dialog shows.
type visit struct {
	visitorList
	Hidden []string
	Names  map[string]string // of the addresses in the own network
	Own    string            // the own public address
}

func (p *views) loadVisit(c *live.Ctx, installed *apps.App) (*visit, error) {
	v := &visit{Hidden: p.data.Hidden}
	v.visitorList = p.visitors(c, installed.ID)
	v.Names = p.lanNames(c, v.Visitors)
	var err error
	v.Own, err = p.Automation.KnownAddress(c)
	known := p.data.Hosts[*p.VisitHost]
	v.Type = cmp.Or(v.Type, known.Type)
	// the panel may not count the day as estimated yet, the table does
	v.Estimated = v.Estimated || known.Series[p.VisitDay].Estimated
	return v, err
}
