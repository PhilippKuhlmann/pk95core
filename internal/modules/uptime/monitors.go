// Package uptime shows the pages of PK95 Uptime: monitors and public status pages.
package uptime

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/figures"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 Uptime"

// Register adds the pages.
func Register(h *modules.Host) {
	modules.Add(h, "uptime", "monitors", func() *monitors {
		return &monitors{Page: h.Page(modules.Head{Title: "Monitore", Lines: 1, Buttons: 2}, ui.SkTable(8, 4, 2))}
	}, modules.Actions[*monitors]{
		"create": (*monitors).create, "edit": (*monitors).edit, "cancel": (*monitors).cancel, "save": (*monitors).save,
		"toggle": (*monitors).toggle, "delete": (*monitors).delete,
		"pause": do("/api/monitors/%s/pause", "Monitor pausiert."), "resume": do("/api/monitors/%s/resume", "Monitor läuft wieder."),
		"checkNow": do("/api/monitors/%s/check-now", "Prüfung ausgeführt."),
	})
	modules.Add(h, "uptime", "status-pages", func() *statusPages {
		return &statusPages{Page: h.Page(modules.Head{Title: "Statusseiten", Lines: 1, Buttons: 1}, ui.SkPanel("h-40"), ui.SkTable(3, 3, 1))}
	}, modules.Actions[*statusPages]{
		"savePublicUrl": (*statusPages).savePublicURL, "setupPublic": (*statusPages).setupPublic, "create": (*statusPages).create,
		"edit": (*statusPages).edit, "cancel": (*statusPages).cancel, "save": (*statusPages).save, "delete": (*statusPages).delete,
	})
}

// monitors is the list of monitors with live status, the details of one and the form.
type monitors struct {
	modules.Page

	Editing  string      `live:"editing,locked"` // "" = list only, "new" or the id of the monitor
	Form     monitorForm `live:"form"`
	Expanded string      `live:"expanded,locked"` // monitor whose details are open
	Search   string      `live:"search"`

	failed    *modules.Failure
	groups    []group
	count     map[string]int // by status
	total     int
	detail    *detail
	incidents []incident
}

type group struct {
	name     string
	monitors []monitor
}

// monitor is an entry of the list of PK95 Uptime.
type monitor struct {
	ID      string              `json:"id"`
	Name    string              `json:"name"`
	Group   string              `json:"group"`
	Type    string              `json:"type"`
	Target  string              `json:"target"`
	Status  string              `json:"status"`
	Latency *float64            `json:"lastLatencyMs"`
	Day     *float64            `json:"uptime24h"`
	Bars    []figures.UptimeBar `json:"bars24h"` // not from older versions
	Beats   []beat              `json:"beats"`
}

type beat struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

type detail struct {
	Since      int64    `json:"statusSince"`
	LastCheck  int64    `json:"lastCheckAt"`
	Message    string   `json:"lastMessage"`
	Day        *float64 `json:"uptime24h"`
	Week       *float64 `json:"uptime7d"`
	Month      *float64 `json:"uptime30d"`
	Latency    *float64 `json:"avgLatency24hMs"`
	Interval   int      `json:"intervalSeconds"`
	Timeout    int      `json:"timeoutSeconds"`
	Retries    int      `json:"retries"`
	CertExpiry int64    `json:"certExpiresAt"`
	PushURL    string   `json:"pushUrl"`
}

type incident struct {
	Started  int64  `json:"startedAt"`
	Resolved int64  `json:"resolvedAt"`
	Cause    string `json:"cause"`
}

var kinds = []ui.Option{{Value: "http", Label: "HTTP(S)"}, {Value: "tcp", Label: "TCP-Port"}, {Value: "ping", Label: "Ping"},
	{Value: "dns", Label: "DNS"}, {Value: "certificate", Label: "Zertifikat"}, {Value: "push", Label: "Push"}}

type look struct{ label, badge, dot string }

var looks = map[string]look{
	"up":      {"Online", "bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-100", "bg-green-500"},
	"warn":    {"Warnung", "bg-amber-100 text-amber-900 dark:bg-amber-900 dark:text-amber-100", "bg-amber-500"},
	"down":    {"Offline", "bg-rose-100 text-rose-800 dark:bg-rose-900 dark:text-rose-100", "bg-rose-500"},
	"pending": {"Ausstehend", "bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200", "bg-gray-400"},
	"paused":  {"Pausiert", "bg-gray-100 text-gray-500 dark:bg-gray-700 dark:text-gray-400", "bg-gray-300"},
}

func lookOf(status string) look {
	if l, ok := looks[status]; ok {
		return l
	}
	return looks["pending"]
}

// percent shows two decimals, except for a full 100 %.
func percent(v *float64) string {
	switch {
	case v == nil:
		return "–"
	case *v >= 99.995:
		return format.Number(*v, 0) + " %"
	}
	return format.Number(*v, 2) + " %"
}

func latency(v *float64) string {
	if v == nil {
		return "–"
	}
	return fmt.Sprint(*v) + " ms"
}

func (d *detail) lastCheck(now time.Time) string {
	if d.LastCheck == 0 {
		return "noch nie"
	}
	return format.Ago(format.Millis(d.LastCheck), now)
}

func (i incident) end() string {
	if i.Resolved == 0 {
		return "läuft noch"
	}
	return "behoben nach " + format.Span(format.Millis(i.Started), format.Millis(i.Resolved))
}

// sub is the line below the title.
func (p *monitors) sub() string {
	text := fmt.Sprintf("%d Monitore · %d online · %d offline", p.total, p.count["up"], p.count["down"])
	if n := p.count["warn"]; n > 0 {
		text += fmt.Sprintf(" · %d mit Warnung", n)
	}
	if n := p.count["paused"]; n > 0 {
		text += fmt.Sprintf(" · %d pausiert", n)
	}
	return text
}

func (p *monitors) Render(c *live.Ctx) (templ.Component, error) {
	var list []monitor
	p.failed = p.Load(c, "/api/monitors", nil, &list)

	if needle := strings.ToLower(strings.TrimSpace(p.Search)); needle != "" {
		list = slices.DeleteFunc(list, func(m monitor) bool {
			return !strings.Contains(strings.ToLower(m.Name+" "+m.Target+" "+m.Group), needle)
		})
	}
	slices.SortStableFunc(list, func(a, b monitor) int {
		switch { // monitors without a group come last
		case a.Group != "" && b.Group == "":
			return -1
		case a.Group == "" && b.Group != "":
			return 1
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Group), strings.ToLower(b.Group)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	p.total, p.count = len(list), map[string]int{}
	for _, m := range list {
		p.count[m.Status]++
		i := slices.IndexFunc(p.groups, func(g group) bool { return g.name == m.Group })
		if i < 0 {
			i, p.groups = len(p.groups), append(p.groups, group{name: m.Group})
		}
		p.groups[i].monitors = append(p.groups[i].monitors, m)
	}

	if p.Expanded != "" && p.failed == nil {
		var d detail
		if p.Load(c, modules.Path("/api/monitors/%s", p.Expanded), nil, &d) == nil {
			p.detail = &d
			p.Load(c, modules.Path("/api/monitors/%s/incidents", p.Expanded), url.Values{"limit": {"10"}}, &p.incidents)
		}
	}
	return monitorsView(p), nil
}

// ---- actions -----------------------------------------------------------------------------------

func (p *monitors) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Editing = blankMonitor(), "new"
	return nil
}

func (p *monitors) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/monitors/%s", id)})
	if res == nil {
		return err
	}
	// the monitor and its configuration use the names of the form; what is not there keeps its default
	var d struct {
		Config json.RawMessage `json:"config"`
	}
	form := blankMonitor()
	if err := cmp.Or(res.JSON(&form), res.JSON(&d)); err != nil {
		return err
	}
	if len(d.Config) > 0 {
		if err := json.Unmarshal(d.Config, &form); err != nil {
			return err
		}
	}
	p.Form, p.Editing = form, id
	return nil
}

func (p *monitors) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing = ""
	return nil
}

func (p *monitors) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Editing == "" {
		return nil
	}
	// the app names a field of the configuration "config.url"; the form has no such level
	r := modules.Request{Method: http.MethodPut, Path: modules.Path("/api/monitors/%s", p.Editing), Body: p.Form.payload(),
		Done: "Monitor gespeichert.", Field: func(f string) string { return "form." + strings.TrimPrefix(f, "config.") }}
	if p.Editing == "new" {
		r.Method, r.Path, r.Done = http.MethodPost, "/api/monitors", "Monitor angelegt."
	}
	res, err := p.Send(c, r)
	if res == nil {
		return err
	}
	var saved struct {
		ID string `json:"id"`
	}
	if err := res.JSON(&saved); err != nil {
		return err
	}
	p.Expanded, p.Editing = saved.ID, ""
	return nil
}

// do is an action that only tells the app to do something with a monitor.
func do(path, done string) func(*monitors, *live.Ctx, live.Args) error {
	return func(p *monitors, c *live.Ctx, args live.Args) error {
		_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: modules.Path(path, args.String(0)), Done: done})
		return err
	}
}

func (p *monitors) delete(c *live.Ctx, args live.Args) error {
	id := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/monitors/%s", id), Done: "Monitor gelöscht."})
	if res != nil && p.Expanded == id {
		p.Expanded = ""
	}
	return err
}

func (p *monitors) toggle(_ *live.Ctx, args live.Args) error {
	if id := args.String(0); p.Expanded != id {
		p.Expanded = id
	} else {
		p.Expanded = ""
	}
	return nil
}

// ---- form --------------------------------------------------------------------------------------

// monitorForm holds the fields of every kind of monitor.
type monitorForm struct {
	Name          string      `json:"name"`
	Group         string      `json:"group"`
	Type          string      `json:"type"`
	Interval      modules.Num `json:"intervalSeconds"`
	Timeout       modules.Num `json:"timeoutSeconds"`
	Retries       modules.Num `json:"retries"`
	RetryInterval modules.Num `json:"retryIntervalSeconds"`
	Channels      []string    `json:"channelIds"`

	URL          string      `json:"url"`
	Method       string      `json:"method"`
	Accepted     string      `json:"acceptedStatus"`
	Keyword      string      `json:"keyword"`
	Inverted     bool        `json:"keywordInverted"`
	Follow       bool        `json:"followRedirects"`
	IgnoreTLS    bool        `json:"ignoreTlsErrors"`
	CertWarnDays modules.Num `json:"certWarnDays"` // of a web address
	Host         string      `json:"host"`
	Port         modules.Num `json:"port"`
	RecordType   string      `json:"recordType"`
	Expected     string      `json:"expected"`
	Resolver     string      `json:"resolver"`
	GraceSeconds modules.Num `json:"graceSeconds"`
	WarnDays     modules.Num `json:"warnDays"` // of a certificate
}

func blankMonitor() monitorForm {
	return monitorForm{Type: "http", Interval: "60", Timeout: "10", Retries: "1", RetryInterval: "30", URL: "https://", Method: "GET",
		Accepted: "200-299", Follow: true, CertWarnDays: "14", Port: "443", RecordType: "A", GraceSeconds: "60", WarnDays: "14"}
}

// payload is the monitor for PK95 Uptime.
func (f *monitorForm) payload() map[string]any {
	trim := strings.TrimSpace
	var config map[string]any
	switch f.Type {
	case "http":
		config = map[string]any{"url": trim(f.URL), "method": cmp.Or(trim(f.Method), "GET"), "acceptedStatus": trim(f.Accepted), "keyword": trim(f.Keyword),
			"keywordInverted": f.Inverted, "followRedirects": f.Follow, "ignoreTlsErrors": f.IgnoreTLS, "certWarnDays": f.CertWarnDays.Int()}
	case "tcp":
		config = map[string]any{"host": trim(f.Host), "port": f.Port.Int()}
	case "ping":
		config = map[string]any{"host": trim(f.Host)}
	case "dns":
		config = map[string]any{"host": trim(f.Host), "recordType": trim(f.RecordType), "expected": trim(f.Expected), "resolver": trim(f.Resolver)}
	case "certificate":
		config = map[string]any{"host": trim(f.Host), "port": f.Port.Int(), "warnDays": f.WarnDays.Int()}
	case "push":
		config = map[string]any{"graceSeconds": f.GraceSeconds.Int()}
	}
	typed := map[string]any{"type": f.Type}
	maps.Copy(typed, config)
	return map[string]any{
		"name": trim(f.Name), "group": trim(f.Group), "intervalSeconds": f.Interval.Int(), "timeoutSeconds": f.Timeout.Int(),
		"retries": f.Retries.Int(), "retryIntervalSeconds": f.RetryInterval.Int(), "config": typed,
		"channelIds": append([]string{}, f.Channels...), // messages come from Core now, the channels of before stay
	}
}
