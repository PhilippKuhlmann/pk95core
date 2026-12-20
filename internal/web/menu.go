package web

import (
	"cmp"
	"context"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// menu is the app part of the sidebar. It is a component of its own, so it follows at once when an app
// starts or stops: the pages then dispatch "apps-changed".
type menu struct {
	server *Server

	App  string `live:"app,locked"`  // app of the page that is open
	Page string `live:"page,locked"` // its page, "" = Core's details of the app
}

type menuGroup struct {
	id, label string
	items     []menuItem
	open      bool // holds the current page
}

type menuItem struct {
	label, icon, href string
	active            bool
}

func (s *Server) registerMenu() {
	live.Register(s.live, "app-menu", func() *menu { return &menu{server: s} }, live.Options[*menu]{
		Listeners: map[string]string{"apps-changed": "$refresh"},
	})
}

func (p *menu) Render(c *live.Ctx) (templ.Component, error) {
	groups, err := p.server.menu(c, p.App, p.Page)
	return menuView(p.server.env, groups), err
}

// menu returns a group per running app: its own pages, then Core's details, so they do not compete
// with an overview of the app itself.
func (s *Server) menu(ctx context.Context, app, page string) ([]menuGroup, error) {
	list, err := s.Apps.WithPages(ctx)
	if err != nil {
		return nil, err
	}
	var out []menuGroup
	for _, a := range list {
		g := menuGroup{id: a.AppID, label: s.Apps.Name(a), open: a.AppID == app}
		for _, m := range s.pagesOf(a) {
			g.items = append(g.items, menuItem{m.Label, m.Icon, modules.Link(a.AppID, m.Key), a.AppID == app && m.Key == page})
		}
		g.items = append(g.items, menuItem{"App-Details", "info", modules.Link(a.AppID, ""), a.AppID == app && page == ""})
		out = append(out, g)
	}
	return out, nil
}

// shows says whether the pages of an app can be opened now.
func (s *Server) shows(a *apps.App) bool {
	return (a.Status == apps.Running || a.Status == apps.Unhealthy) && s.Apps.Locked(a) == ""
}

// pagesOf returns the entries of an app's menu this Core can show now.
func (s *Server) pagesOf(a *apps.App) []apps.Menu {
	if !s.shows(a) {
		return nil
	}
	var out []apps.Menu
	for _, m := range a.Manifest.Menu {
		// a sub page the app names is in the menu too, like the countries of PK95 DNS
		if s.modules.Pages[a.AppID][m.Key] != "" || s.modules.Subs[a.AppID][m.Key].Component != "" {
			out = append(out, m)
		}
	}
	return out
}

// openURL is the first page of an app, "" when it has none right now.
func (s *Server) openURL(a *apps.App) string {
	for _, m := range s.pagesOf(a) {
		return modules.Link(a.AppID, m.Key)
	}
	return ""
}

// iconOf is the icon of an app without a logo.
func (s *Server) iconOf(id string) string {
	if s.Apps != nil {
		if def := s.Apps.Catalog().Find(id); def != nil {
			return cmp.Or(def.Icon, "box")
		}
	}
	return "box"
}
