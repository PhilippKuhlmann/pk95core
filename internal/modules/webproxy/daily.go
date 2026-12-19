package webproxy

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pk95core/internal/figures"
	"pk95core/internal/format"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// daily are the real page views per host and day (PK95 Proxy 1.4.0): pages are answers with HTML, visitors
// different addresses, requests all of it. Bots never count, nor do the clients hidden on Proxy → Zugriffe.
type daily struct {
	Missing bool   // the Proxy is too old for it
	Failed  string // why there is none
	Hidden  []string
	Days    []string // oldest first
	Hosts   map[string]hostDays
	Since   string // the first day whose pages were counted; before it they are estimated
	At      int64
}

// hostDays are the figures of one name, or of all domains of a host.
type hostDays struct {
	Type   string
	Total  figuresOfDay
	Series map[string]figuresOfDay
}

type figuresOfDay struct {
	Pages     int64 `json:"pages"`
	Visitors  int64 `json:"visitors"`
	Requests  int64 `json:"requests"`
	Estimated bool  `json:"estimated"`
}

const (
	dailySince = "1.4.0"
	estimated  = "geschätzt, vor Einführung der Seitenzählung"
)

var (
	dailyMetrics = []ui.Option{{Value: "pages", Label: "Seitenaufrufe"}, {Value: "visitors", Label: "Besucher"}, {Value: "requests", Label: "Zugriffe"}}
	dailyRanges  = []ui.Option{{Value: "7", Label: "7 Tage"}, {Value: "30", Label: "30 Tage"}}

	// how a name came in (PK95 Proxy 1.5.0): a domain of a host, directly on an address, without a Host
	// header, a name nobody set up
	hostTypes     = []string{"configured", "ip", "none", "unknown"}
	hostTypeNames = map[string]string{"ip": "ohne Host / direkte IP", "none": "ohne Host / direkte IP", "unknown": "unbekannter Name"}

	// heatSteps are the backgrounds of the heat map, with a text one can read on each
	heatSteps = []string{"", "bg-cerulean-50 dark:bg-cerulean-950/50", "bg-cerulean-100 dark:bg-cerulean-900/60", "bg-cerulean-200 dark:bg-cerulean-800/70",
		"bg-cerulean-300 text-gray-900 dark:bg-cerulean-700 dark:text-white", "bg-cerulean-500 text-white dark:bg-cerulean-500"}
)

// minute keeps answers of the app for a minute: pages that refresh themselves must not ask it each time.
type minute[T any] struct {
	mu   sync.Mutex
	kept map[string]memory[T]
}

type memory[T any] struct {
	until time.Time
	value T
}

func (m *minute[T]) get(key string, now time.Time) (value T, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.kept[key]
	if !ok || !now.Before(e.until) {
		return value, false
	}
	return e.value, true
}

func (m *minute[T]) put(key string, now time.Time, value T) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kept == nil {
		m.kept = map[string]memory[T]{}
	}
	maps.DeleteFunc(m.kept, func(_ string, e memory[T]) bool { return !now.Before(e.until) })
	m.kept[key] = memory[T]{now.Add(time.Minute), value}
}

// dailies is shared by the pages that show page views.
type dailies struct{ kept minute[daily] }

// load reads the figures of the last 7 or 30 days.
func (d *dailies) load(ctx context.Context, p *modules.Page, days int) (daily, error) {
	if !slices.ContainsFunc(dailyRanges, func(o ui.Option) bool { return o.Value == strconv.Itoa(days) }) {
		days = 7
	}
	installed, err := p.Apps.App(ctx, p.App)
	if err != nil {
		return daily{}, err
	}
	hidden, err := figures.HiddenClients(ctx, p.Store, installed)
	if err != nil {
		return daily{}, err
	}
	// the key repeats: names of clients may contain commas
	query := url.Values{"days": {strconv.Itoa(days)}, "hide_bots": {"1"}, "exclude_client": hidden}
	key := fmt.Sprint(installed.ID, " ", query.Encode())
	if known, ok := d.kept.get(key, p.Now()); ok {
		return known, nil
	}
	var answer dailyAnswer
	if f := p.Load(ctx, "/api/hosts/daily", query, &answer); f != nil {
		if f.Status == http.StatusNotFound {
			return daily{Missing: true, Hidden: hidden}, nil
		}
		return daily{Failed: f.Text, Hidden: hidden}, nil
	}
	out := answer.daily()
	out.Hidden = hidden
	d.kept.put(key, p.Now(), out)
	return out, nil
}

// dailyAnswer is what the panel sends.
type dailyAnswer struct {
	Days  []string `json:"days"`
	Since string   `json:"since_page_tracking"`
	At    int64    `json:"computed_at"`
	Hosts []struct {
		Host   string        `json:"host"` // empty: without a Host header
		Type   string        `json:"host_type"`
		Total  *figuresOfDay `json:"total"`
		Series []struct {
			Date string `json:"date"`
			figuresOfDay
		} `json:"series"`
	} `json:"hosts"`
}

func isDay(text string) bool {
	_, err := time.Parse(time.DateOnly, text)
	return err == nil
}

func (a *dailyAnswer) daily() daily {
	out := daily{Hosts: map[string]hostDays{}, At: a.At}
	if isDay(a.Since) {
		out.Since = a.Since
	}
	days := map[string]bool{}
	for _, h := range a.Hosts {
		name := strings.TrimSpace(h.Host)
		if !slices.Contains(hostTypes, h.Type) {
			h.Type = ui.When(name == "", "none", "configured")
		}
		of := hostDays{Type: h.Type, Series: map[string]figuresOfDay{}}
		for _, s := range h.Series {
			if isDay(s.Date) {
				of.Series[s.Date], days[s.Date] = s.figuresOfDay.sane(), true
			}
		}
		if of.Total = sumOf(slices.Collect(maps.Values(of.Series))); h.Total != nil {
			of.Total = h.Total.sane()
		}
		out.Hosts[name] = of
	}
	out.Days = slices.DeleteFunc(slices.Clone(a.Days), func(d string) bool { return !isDay(d) })
	if len(out.Days) == 0 {
		out.Days = slices.Collect(maps.Keys(days))
	}
	slices.Sort(out.Days)
	return out
}

// known tells whether there are figures to show.
func (d *daily) known() bool { return !d.Missing && d.Failed == "" && len(d.Days) > 0 }

// of adds up the domains of a host. Visitors are counted per domain, so one address on two of them counts twice.
func (d *daily) of(domains []string) hostDays {
	out := hostDays{Type: hostTypes[0], Series: map[string]figuresOfDay{}}
	for _, day := range d.Days {
		var all []figuresOfDay
		for _, name := range domains {
			all = append(all, d.Hosts[name].Series[day])
		}
		out.Series[day] = sumOf(all)
	}
	out.Total = sumOf(slices.Collect(maps.Values(out.Series)))
	return out
}

func (f figuresOfDay) sane() figuresOfDay {
	f.Pages, f.Visitors, f.Requests = max(0, f.Pages), max(0, f.Visitors), max(0, f.Requests)
	return f
}

func sumOf(list []figuresOfDay) (sum figuresOfDay) {
	for _, f := range list {
		sum.Pages += f.Pages
		sum.Visitors += f.Visitors
		sum.Requests += f.Requests
		sum.Estimated = sum.Estimated || f.Estimated
	}
	return sum
}

// metric is the figure with that name in dailyMetrics.
func (f figuresOfDay) metric(name string) int64 {
	switch name {
	case "visitors":
		return f.Visitors
	case "requests":
		return f.Requests
	}
	return f.Pages
}

// tip is the hint of a day: "14.11.: 100 Seitenaufrufe, 7 Besucher, 2.100 Zugriffe".
func (f figuresOfDay) tip(day string) string {
	text := fmt.Sprintf("%s: %s Seitenaufrufe, %s Besucher, %s Zugriffe", dayLabel(day), format.Count(f.Pages), format.Count(f.Visitors), format.Count(f.Requests))
	if f.Estimated {
		text += "\nG" + strings.TrimPrefix(estimated, "g")
	}
	return text
}

// hostLabel names a host; requests without a Host header have none.
func hostLabel(host string) string { return cmp.Or(host, "ohne Host-Header") }

// dayLabel is "14.11.".
func dayLabel(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("02.01.")
}

// weekday is "Sa".
func weekday(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return [...]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}[t.Weekday()]
}

// heat is the background of a figure. The scale is a square root: small hosts still show next to big ones.
func heat(value, most int64) string {
	if value <= 0 || most <= 0 {
		return heatSteps[0]
	}
	return heatSteps[max(1, min(5, int(math.Ceil(5*math.Sqrt(float64(value)/float64(most))))))]
}
