package dnsserver

import (
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// services are blocked as a whole (TikTok, Steam …), for the whole network. A save replaces the selection,
// so nothing is saved before the stored one was read: it would unblock everything.
type services struct {
	modules.Page
	Blocked []string `live:"blocked"`
	Saved   []string `live:"saved,locked"`
	Loaded  bool     `live:"loaded,locked"`
	Failed  string   `live:"loadError,locked"`

	failed string
	groups []serviceGroup
}

type service struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

type serviceGroup struct {
	Key, Label string
	Services   []service
}

type serviceAnswer struct {
	Services []service `json:"services"`
	Blocked  []string  `json:"blocked"`
}

// grouped are the services by name in the order of the groups, without empty ones.
func grouped(list []service) []serviceGroup {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b service) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	var out []serviceGroup
	for _, g := range serviceGroups {
		group := serviceGroup{Key: g.Value, Label: g.Label}
		for _, s := range list {
			if s.Group == g.Value || g.Value == "other" && !offers(serviceGroups, s.Group) {
				group.Services = append(group.Services, s)
			}
		}
		if len(group.Services) > 0 {
			out = append(out, group)
		}
	}
	return out
}

func (p *services) on(g serviceGroup) int {
	n := 0
	for _, s := range g.Services {
		if slices.Contains(p.Blocked, s.ID) {
			n++
		}
	}
	return n
}

func (p *services) dirty() bool {
	return !slices.Equal(slices.Sorted(slices.Values(p.Blocked)), slices.Sorted(slices.Values(p.Saved)))
}

func (p *services) Mount(c *live.Ctx) error { return p.retry(c, nil) }

func (p *services) Render(c *live.Ctx) (templ.Component, error) {
	var found serviceAnswer
	if failed := p.Load(c, "/api/services", nil, &found); failed != nil {
		p.failed = failed.Text
	} else if !p.Loaded {
		p.failed = ui.When(p.Failed == "", "Die blockierten Dienste konnten nicht geladen werden.", p.Failed)
	}
	if p.Loaded {
		p.groups = grouped(found.Services)
	}
	return servicesView(p), nil
}

func (p *services) retry(c *live.Ctx, _ live.Args) error {
	if p.Loaded {
		return nil
	}
	var found serviceAnswer
	if failed := p.Load(c, "/api/services", nil, &found); failed != nil {
		p.Failed = failed.Text
		return nil
	}
	p.Blocked, p.Saved = found.Blocked, found.Blocked
	p.Loaded, p.Failed = true, ""
	return nil
}

// group turns all services of a group on or off.
func (p *services) group(c *live.Ctx, args live.Args) error {
	if !p.Loaded {
		return nil
	}
	var found serviceAnswer
	p.Load(c, "/api/services", nil, &found) // without an answer the selection stays
	for _, s := range found.Services {
		if s.Group != args.String(0) {
			continue
		}
		p.Blocked = slices.DeleteFunc(p.Blocked, func(id string) bool { return id == s.ID })
		if args.Bool(1) {
			p.Blocked = append(p.Blocked, s.ID)
		}
	}
	return nil
}

func (p *services) save(c *live.Ctx, _ live.Args) error {
	if !p.Loaded {
		return nil
	}
	c.ClearErrors("blocked")
	blocked := p.Blocked
	if blocked == nil {
		blocked = []string{} // the app wants a list
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/services", Body: map[string]any{"blocked": blocked}, Field: modules.Under("")})
	if res == nil {
		return err
	}
	var stored serviceAnswer
	if err := res.JSON(&stored); err != nil {
		return err
	}
	p.Blocked, p.Saved = stored.Blocked, stored.Blocked
	c.Notice("success", ui.When(len(p.Blocked) > 0, plural(len(p.Blocked), "Dienst", "Dienste")+" blockiert.", "Keine Dienste blockiert."))
	return nil
}
