package webproxy

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// health shows whether the targets of the reverse proxies answer (checked every minute): a timeline of 24
// hours, figures and the outages.
type health struct {
	modules.Page

	answer healthAnswer
	failed *modules.Failure
}

type healthAnswer struct {
	Now    int64         `json:"now"`
	Hosts  []checkedHost `json:"hosts"`
	Events []outage      `json:"events"`
}

type checkedHost struct {
	ID          int64     `json:"host_id"`
	Domains     []string  `json:"domains"`
	Target      string    `json:"target"`
	Enabled     bool      `json:"enabled"`
	Maintenance bool      `json:"maintenance"`
	Known       bool      `json:"known"`
	Up          bool      `json:"up"`
	Since       int64     `json:"since"`
	Fails       int       `json:"fails"`
	Status      int       `json:"status"`
	Latency     *float64  `json:"latency_ms"`
	Error       string    `json:"error"`
	Day         *float64  `json:"uptime_24h"`
	Week        *float64  `json:"uptime_7d"`
	Month       *float64  `json:"uptime_30d"`
	Average     *float64  `json:"avg_ms"`
	Timeline    []checked `json:"timeline"`
}

// checked is a part of the timeline.
type checked struct {
	At    int64 `json:"ts"`
	OK    int   `json:"ok"`
	Total int   `json:"total"`
}

type outage struct {
	Host   int64  `json:"host_id"`
	Domain string `json:"domain"`
	At     int64  `json:"ts"`
	Up     bool   `json:"up"`
	Detail string `json:"detail"`

	lasted int64 // only when the list has its beginning
}

func (p *health) Render(c *live.Ctx) (templ.Component, error) {
	p.answer = healthAnswer{}
	if p.failed = p.Load(c, "/api/health", nil, &p.answer); p.failed != nil {
		p.answer = healthAnswer{Now: p.Now().UnixMilli()}
	}
	slices.SortStableFunc(p.answer.Hosts, func(a, b checkedHost) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.name(), b.name()))
	})
	measure(p.answer.Events)
	return healthView(p), nil
}

// measure finds out how long the outages lasted. The newest event comes first; the next one of a host ends
// its outage.
func measure(events []outage) {
	began := map[int64]int64{}
	for i := len(events) - 1; i >= 0; i-- {
		e := &events[i]
		if !e.Up {
			began[e.Host] = e.At
		} else if start, ok := began[e.Host]; ok {
			e.lasted = e.At - start
			delete(began, e.Host)
		}
	}
}

func (a *healthAnswer) summary() string {
	active, down, open := 0, 0, 0
	for _, h := range a.Hosts {
		if !h.Enabled {
			continue
		}
		active++
		if h.Known && !h.Up {
			down++
		} else if !h.Known || h.Fails > 0 {
			open++
		}
	}
	var parts []string
	if down > 0 {
		parts = append(parts, fmt.Sprintf("%d von %d Hosts ausgefallen", down, active))
	}
	switch {
	case open == 1:
		parts = append(parts, "1 wird gerade geprüft")
	case open > 1:
		parts = append(parts, fmt.Sprintf("%d werden gerade geprüft", open))
	}
	switch {
	case active == 0:
		return ""
	case parts == nil:
		return fmt.Sprintf("Alle %d Hosts erreichbar. Prüfung jede Minute.", active)
	}
	return strings.Join(parts, ", ") + "."
}

func (h *checkedHost) name() string {
	if len(h.Domains) == 0 {
		return ""
	}
	return h.Domains[0]
}

// rank puts what needs attention first.
func (h *checkedHost) rank() int {
	switch {
	case !h.Enabled:
		return 4
	case h.Maintenance:
		return 2
	case !h.Known:
		return 3
	case !h.Up:
		return 0
	case h.Fails > 0:
		return 1
	}
	return 2
}

// state is the color, the word and the details of a host.
func (h *checkedHost) state(now int64) (tone, label, detail string) {
	reason := cmp.Or(h.Error, "Fehler")
	switch {
	case !h.Enabled:
		return "none", "Deaktiviert", ""
	case h.Maintenance:
		return "maint", "Wartung", "Keine Prüfung während der Wartung"
	case !h.Known:
		return "warn", "Wird geprüft", ""
	case !h.Up:
		return "bad", "Ausgefallen", reason + ", seit " + duration(now-h.Since)
	case h.Fails > 0:
		return "warn", "Unsicher", reason + ", wird nachgeprüft"
	}
	return "good", "Erreichbar", fmt.Sprintf("HTTP %d, %s", h.Status, answerTime(h.Latency))
}

// spoken is the timeline in words.
func (h *checkedHost) spoken() string {
	measured, bad := 0, 0
	for _, t := range h.Timeline {
		if t.Total > 0 {
			measured++
			if t.OK < t.Total {
				bad++
			}
		}
	}
	if measured == 0 {
		return "Noch keine Messwerte"
	}
	return fmt.Sprintf("Letzte 24 Stunden: %d von %d Abschnitten mit Fehlern", bad, measured)
}

func (t checked) color() string {
	switch {
	case t.Total <= 0:
		return "bg-gray-200 dark:bg-gray-700"
	case t.OK == t.Total:
		return "bg-green-500"
	case t.OK == 0:
		return "bg-rose-500"
	}
	return "bg-amber-500"
}

func (t checked) tip() string {
	text := fmt.Sprintf("%d von %d Prüfungen fehlgeschlagen", t.Total-t.OK, t.Total)
	if t.Total <= 0 {
		text = "keine Messung"
	} else if t.OK == t.Total {
		text = fmt.Sprintf("alle %d Prüfungen ok", t.Total)
	}
	return clock(t.At) + " Uhr: " + text
}

func (e *outage) words() string {
	switch {
	case !e.Up:
		return e.Detail
	case e.lasted > 0:
		return "nach " + duration(e.lasted)
	}
	return ""
}

// answerTime is how long a target took, in whole milliseconds below a second.
func answerTime(ms *float64) string {
	switch {
	case ms == nil:
		return "–"
	case *ms < 1:
		return "<1 ms"
	case *ms < 1000:
		return format.Number(math.Round(*ms), 0) + " ms"
	}
	return format.Trim(*ms/1000, 2) + " s"
}

// duration counts in minutes: "12 Min.", "3 Std. 5 Min.", "2 Tage 4 Std.".
func duration(ms int64) string {
	minutes := max(1, (ms+30000)/60000)
	hours := minutes / 60
	switch {
	case minutes < 60:
		return fmt.Sprintf("%d Min.", minutes)
	case hours < 48:
		return fmt.Sprintf("%d Std. %d Min.", hours, minutes%60)
	}
	return fmt.Sprintf("%d Tage %d Std.", hours/24, hours%24)
}

// logOf is the access log of a domain.
func logOf(p *modules.Page, domain string) templ.SafeURL {
	return templ.URL(p.Link("log") + "?host=" + url.QueryEscape(domain))
}
