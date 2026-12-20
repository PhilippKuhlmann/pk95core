package figures

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"pk95core/internal/format"
)

// Uptime are the figures of PK95 Uptime.
type Uptime struct {
	Total, Up, Down, Warn, Paused int
	Availability                  *float64 // average of the active monitors
	Outages                       *int
	DownMonitors                  []string
	Strips                        []MonitorStrip // failing monitors first
}

// MonitorStrip is a monitor with its bars of the last 24 h.
type MonitorStrip struct {
	Name, Status string
	Strip
}

// UptimeBar is a section of 30 minutes; End is exclusive and lies in the future for the running one.
// Up does not contain the warnings; all 0 = no data or paused.
type UptimeBar struct {
	At   int64 `json:"at"`
	End  int64 `json:"end"`
	Up   int   `json:"up"`
	Warn int   `json:"warn"`
	Down int   `json:"down"`
}

// Strip are the small bars of a monitor.
type Strip struct {
	Bars  []StripBar
	Label string // for screen readers
}

type StripBar struct{ Class, Tip string }

// StripOf returns the bars, nil without data from the app.
func StripOf(bars []UptimeBar, now time.Time) *Strip {
	if len(bars) == 0 {
		return nil
	}
	s := &Strip{Label: stripLabel(bars)}
	for _, b := range bars {
		class := "bg-gray-200 dark:bg-gray-600"
		switch {
		case b.Down > 0:
			class = "bg-rose-500"
		case b.Warn > 0:
			class = "bg-amber-500"
		case b.Up > 0:
			class = "bg-green-500"
		}
		s.Bars = append(s.Bars, StripBar{class, b.tip(now)})
	}
	return s
}

func (b UptimeBar) tip(now time.Time) string {
	end := "jetzt"
	if b.End <= now.UnixMilli() {
		end = format.Millis(b.End).Format("15:04")
	}
	var parts []string
	for _, p := range []struct {
		n    int
		text string
	}{{b.Up, "OK"}, {b.Warn, "mit Warnung"}, {b.Down, "fehlgeschlagen"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.text))
		}
	}
	if parts == nil {
		parts = []string{"Keine Daten oder pausiert"}
	}
	return format.Millis(b.At).Format("02.01. 15:04") + " bis " + end + "\n" + strings.Join(parts, ", ")
}

// outages counts failed sections in a row as one.
func outages(bars []UptimeBar) int {
	n, in := 0, false
	for _, b := range bars {
		if b.Down > 0 && !in {
			n++
		}
		in = b.Down > 0
	}
	return n
}

// stripLabel: "24 h: 99,3 % verfügbar, 1 Ausfall". With a warning the service did answer.
func stripLabel(bars []UptimeBar) string {
	good, all := 0, 0
	for _, b := range bars {
		good += b.Up + b.Warn
		all += b.Up + b.Warn + b.Down
	}
	if all == 0 {
		return "24 h: keine Daten"
	}
	pct, decimals := float64(good)/float64(all)*100, 1
	if pct >= 99.95 || good == 0 {
		decimals = 0
	}
	failed := "keine Ausfälle"
	switch n := outages(bars); {
	case n == 1:
		failed = "1 Ausfall"
	case n > 1:
		failed = fmt.Sprintf("%d Ausfälle", n)
	}
	return "24 h: " + format.Number(pct, decimals) + " % verfügbar, " + failed
}

func (s *Service) uptime(ctx context.Context, src *source) (*Figures, error) {
	type monitor struct {
		Name   string      `json:"name"`
		Status string      `json:"status"`
		Day    *float64    `json:"uptime24h"`
		Bars   []UptimeBar `json:"bars24h"`
	}
	monitors, err := get[[]monitor](ctx, src, "/api/monitors", nil)
	if err != nil {
		return nil, err
	}
	u := &Uptime{Total: len(monitors)}
	var sum float64
	var measured, failed int
	var bars bool
	for _, m := range monitors {
		switch m.Status {
		case "up":
			u.Up++
		case "down":
			u.Down++
			u.DownMonitors = append(u.DownMonitors, m.Name)
		case "warn":
			u.Warn++
		case "paused":
			u.Paused++
		}
		if m.Status != "paused" && m.Day != nil {
			sum, measured = sum+*m.Day, measured+1
		}
		if m.Bars != nil {
			bars, failed = true, failed+outages(m.Bars)
		}
	}
	if measured > 0 {
		average := sum / float64(measured)
		u.Availability = &average
	}
	if bars {
		u.Outages = &failed
	}

	rank := func(m monitor) int {
		switch m.Status {
		case "down":
			return 0
		case "warn":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(monitors, func(a, b monitor) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	for _, m := range monitors {
		if strip := StripOf(m.Bars, s.now()); strip != nil && len(u.Strips) < 8 {
			u.Strips = append(u.Strips, MonitorStrip{m.Name, m.Status, *strip})
		}
	}
	return &Figures{Uptime: u}, nil
}
