package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/events"
	"pk95core/internal/figures"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/store"
	"pk95core/internal/ui"
)

// dashboard is the first page: a status line, problems and warnings, a tile per app with its figures of
// the last 24 h, Core itself, the app cards and the latest events. It only reads Core's own data; the
// apps are asked by the parts that load after it, so a slow app only keeps its own tile waiting.
type dashboard struct {
	server *Server

	apps        []*apps.App
	panels      []string
	running     int
	updates     int
	docker      bool
	coreUpdate  bool
	backup      *apps.Backup // the last good one
	maintenance string
	events      []events.Event
	name        map[string]string
}

// panelOrder are the apps with a tile, with the page a click on it opens.
var panelOrder = []struct{ app, page string }{
	{"dns", "overview"}, {"proxy", "overview"}, {"uptime", "monitors"}, {"ad", "domain"}, {"file", "server"}, {"dyndns", "overview"},
	{"time", "overview"}, {"proxapps", "dashboard"},
}

func (s *Server) registerDashboard() {
	live.Register(s.live, "dashboard", func() *dashboard { return &dashboard{server: s} }, live.Options[*dashboard]{})
	live.Register(s.live, "dashboard.problem-list", func() *problemList { return &problemList{server: s} }, live.Options[*problemList]{Lazy: true})
	live.Register(s.live, "dashboard.app-panel", func() *appPanel { return &appPanel{server: s} }, live.Options[*appPanel]{Lazy: true})
	live.Register(s.live, "dashboard.countries-card", func() *countriesCard { return &countriesCard{server: s} }, live.Options[*countriesCard]{Lazy: true})
}

func (d *dashboard) load(ctx context.Context) error {
	s := d.server
	var err error
	if d.apps, err = s.Apps.All(ctx); err != nil {
		return err
	}
	d.name = map[string]string{events.Core: "PK95 Core"}
	for _, a := range d.apps {
		d.name[a.AppID] = s.Apps.Name(a)
		if a.Status == apps.Running {
			d.running++
		}
		if a.Available != "" {
			d.updates++
		}
	}
	slices.SortStableFunc(d.apps, func(a, b *apps.App) int {
		return strings.Compare(strings.ToLower(d.name[a.AppID]), strings.ToLower(d.name[b.AppID]))
	})
	for _, p := range panelOrder {
		if d.name[p.app] != "" {
			d.panels = append(d.panels, p.app)
		}
	}
	d.docker = s.Apps.DockerReady(ctx)
	core, err := s.Apps.CoreStatus(ctx)
	if err != nil {
		return err
	}
	if d.coreUpdate = core.Available != nil; d.coreUpdate {
		d.updates++
	}
	backups, err := s.Apps.FindBackups(ctx, `WHERE status = 'done' ORDER BY id DESC LIMIT 1`)
	if err != nil {
		return err
	}
	if len(backups) > 0 {
		d.backup = backups[0]
	}
	var at string
	if err := s.store.Setting(ctx, "maintenance_time", &at); err != nil {
		return err
	}
	d.maintenance = nextMaintenance(at, s.now())
	d.events, err = s.Events.Find(ctx, `ORDER BY occurred_at DESC, id DESC LIMIT 8`)
	return err
}

func (d *dashboard) Render(c *live.Ctx) (templ.Component, error) {
	if err := d.load(c); err != nil {
		return nil, err
	}
	return dashboardView(c, d), nil
}

func (d *dashboard) nameOf(id string) string { return cmp.Or(d.name[id], id) }

var clockTime = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// nextMaintenance says when the next maintenance window opens: "heute 03:30", "" without a valid time.
func nextMaintenance(at string, now time.Time) string {
	if !clockTime.MatchString(at) {
		return ""
	}
	if at > now.In(format.Zone).Format("15:04") {
		return "heute " + at
	}
	return "morgen " + at
}

// ---- problems ----------------------------------------------------------------------------------

// problemList is "Probleme & Warnungen".
type problemList struct{ server *Server }

func (p *problemList) Placeholder(*live.Ctx) templ.Component {
	return cardSkeleton("", "Probleme & Warnungen", "h-16")
}

func (p *problemList) Render(c *live.Ctx) (templ.Component, error) {
	list, err := p.server.figures.Problems(c)
	if err != nil {
		return nil, err
	}
	return problemsView(p.server, list), nil
}

// ---- tiles -------------------------------------------------------------------------------------

// appPanel is the tile of an app.
type appPanel struct {
	server *Server

	App string `live:"appId,locked"`
}

func (p *appPanel) Placeholder(c *live.Ctx) templ.Component {
	return cardSkeleton("h-full", cmp.Or(p.server.Apps.NameOf(c, p.App), "App"), "h-full min-h-60")
}

// panel is what the tile shows; app is nil when it was removed in the meantime.
type panel struct {
	server *Server
	id     string
	app    *apps.App
	*figures.Figures
}

func (p *appPanel) Render(c *live.Ctx) (templ.Component, error) {
	a, err := p.server.Apps.App(c, p.App)
	v := panel{server: p.server, id: p.App, app: a}
	switch {
	case errors.Is(err, store.ErrNotFound):
		v.app, v.Figures = nil, &figures.Figures{Error: "Die App ist nicht mehr installiert."}
	case err != nil:
		return nil, err
	default:
		v.Figures = p.server.figures.For(c, a)
	}
	return panelView(v), nil
}

func (p panel) name() string {
	if p.app == nil {
		return p.id
	}
	return p.server.Apps.Name(p.app)
}

func (p panel) href() string {
	if p.app == nil {
		return "/apps"
	}
	for _, o := range panelOrder {
		if o.app == p.id {
			return modules.Link(p.id, o.page)
		}
	}
	return "/apps/" + p.id
}

// corner stands at the top right: the time the figures are about, or which server it is for an app
// that shows a state.
func (p panel) corner() string {
	switch {
	case p.AD != nil:
		return p.AD.Realm
	case p.File != nil:
		return p.File.Name
	case p.Time != nil:
		return p.Time.IPv4
	case slices.Contains([]string{"ad", "file", "time", "dyndns"}, p.id):
		return ""
	}
	return "24 h"
}

func countOr(n *int, none string) string {
	if n == nil {
		return none
	}
	return fmt.Sprint(*n)
}

// plural writes "1 Konto", "3 Konten".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// shorten cuts a text after so many characters.
func shorten(v string, limit int) string {
	if r := []rune(v); len(r) > limit {
		return strings.TrimRight(string(r[:limit]), " ") + "..."
	}
	return v
}

// availability does not round an outage up to 100 %.
func availability(v *float64) string {
	switch {
	case v == nil:
		return "–"
	case *v >= 99.995:
		return format.Number(*v, 0) + " %"
	}
	return format.Number(*v, 2) + " %"
}

// textTone colors a text: "warn" and "bad" stand out, the others look like other.
func textTone(tone, other string) string {
	switch tone {
	case "warn":
		return "text-amber-800 dark:text-amber-300"
	case "bad":
		return "text-rose-700 dark:text-rose-300"
	}
	return other
}

// alarm colors a figure that should be 0.
func alarm(on bool) string { return ui.When(on, "text-rose-700 dark:text-rose-300", "") }

// ---- countries ---------------------------------------------------------------------------------

// countriesCard is "Wohin gehen deine Daten?": the countries PK95 DNS answered with in the last 24 h.
type countriesCard struct{ server *Server }

const countriesShown = 10

func (p *countriesCard) Placeholder(*live.Ctx) templ.Component {
	return cardSkeleton("mt-4", "Wohin gehen deine Daten?", "h-96")
}

func (p *countriesCard) Render(c *live.Ctx) (templ.Component, error) {
	a, err := p.server.Apps.App(c, "dns")
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	var dns *figures.DNS
	if err == nil {
		dns = p.server.figures.For(c, a).DNS
	}
	return countriesView(dns), nil
}
