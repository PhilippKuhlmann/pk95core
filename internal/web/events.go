package web

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/events"
	"pk95core/internal/live"
	"pk95core/internal/ui"
)

// eventsPage is the page "Ereignisse": what the apps and Core reported, newest first.
type eventsPage struct {
	server *Server

	App      string `live:"app" url:"app" except:""`
	Severity string `live:"severity" url:"severity" except:""`
	Limit    int    `live:"limit,locked"`

	list  []events.Event
	more  bool
	names []ui.Option
	name  map[string]string
}

const eventsPerPage = 100

func (s *Server) registerEvents() {
	live.Register(s.live, "events", func() *eventsPage { return &eventsPage{server: s, Limit: eventsPerPage} }, live.Options[*eventsPage]{
		Actions: map[string]func(*eventsPage, *live.Ctx, live.Args) error{
			"more": func(p *eventsPage, _ *live.Ctx, _ live.Args) error { p.Limit += eventsPerPage; return nil },
		},
	})
}

func (p *eventsPage) load(ctx context.Context) error {
	var where []string
	var args []any
	if p.App != "" {
		where, args = append(where, `app_id = ?`), append(args, p.App)
	}
	switch p.Severity {
	case events.Critical:
		where = append(where, `severity = 'critical'`)
	case events.Warning:
		where = append(where, `severity IN ('warning', 'critical')`)
	}
	query := ""
	if len(where) > 0 {
		query = `WHERE ` + strings.Join(where, ` AND `)
	}
	list, err := p.server.Events.Find(ctx, query+` ORDER BY occurred_at DESC, id DESC LIMIT ?`, append(args, p.Limit+1)...)
	if err != nil {
		return err
	}
	if p.more = len(list) > p.Limit; p.more {
		list = list[:p.Limit]
	}
	p.list = list

	p.names, err = p.server.appNames(ctx)
	if err != nil {
		return err
	}
	// apps that are gone keep their events
	seen, err := p.server.Events.Apps(ctx)
	if err != nil {
		return err
	}
	for _, id := range seen {
		if !slices.ContainsFunc(p.names, func(o ui.Option) bool { return o.Value == id }) {
			p.names = append(p.names, ui.Option{Value: id, Label: id})
		}
	}
	p.name = map[string]string{}
	for _, o := range p.names {
		p.name[o.Value] = o.Label
	}
	return nil
}

func (p *eventsPage) Render(c *live.Ctx) (templ.Component, error) {
	if err := p.load(c); err != nil {
		return nil, err
	}
	return eventsView(p), nil
}

func (p *eventsPage) nameOf(id string) string { return cmp.Or(p.name[id], id) }

// appNames are Core and the installed apps, for lists to choose from.
func (s *Server) appNames(ctx context.Context) ([]ui.Option, error) {
	list, err := s.Apps.Find(ctx, `ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := []ui.Option{{Value: events.Core, Label: "PK95 Core"}}
	for _, a := range list {
		out = append(out, ui.Option{Value: a.AppID, Label: s.Apps.Name(a)})
	}
	return out, nil
}
