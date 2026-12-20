package proxapps

import (
	"context"
	"net/url"
	"slices"
	"strconv"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/live"
	"pk95core/internal/ui"
)

// deployments are all the apps that were rolled out. Without a filter there are three parts: what runs right
// now, the apps whose container exists, and the history.
type deployments struct {
	page
	Status string `live:"status"`
	Number int64  `live:"page,locked"` // of the list

	running, live []deployment
	list          list
	polls         bool
	deploy        []step // in their order
	remove        []step
	links         map[int64]*automation.Link
}

// list is one page of a long list.
type list struct {
	Items []deployment `json:"items"`
	Page  int64        `json:"page"`
	Pages int64        `json:"pages"`
	Total int64        `json:"total"`
}

var filters = []ui.Option{{Value: "", Label: "Übersicht"}, {Value: "active", Label: "Laufend"}, {Value: "success", Label: "Erfolgreich"}, {Value: "failed", Label: "Fehlgeschlagen"},
	{Value: "cancelled", Label: "Abgebrochen"}, {Value: "removed", Label: "Entfernt"}}

func (p *deployments) Updated(_ *live.Ctx, field string) error {
	if field == "status" {
		p.Number = 1
		if !slices.ContainsFunc(filters, func(o ui.Option) bool { return o.Value == p.Status }) {
			p.Status = ""
		}
	}
	return nil
}

func (p *deployments) goToPage(_ *live.Ctx, args live.Args) error {
	p.Number = max(1, args.Int(0))
	return nil
}

func (p *deployments) Render(c *live.Ctx) (templ.Component, error) {
	if !p.load(c) {
		return unreachable(&p.page), nil
	}
	p.links = links(c, p.Host)
	return deploymentsView(p), nil
}

func (p *deployments) load(ctx context.Context) bool {
	query := url.Values{"page": {strconv.FormatInt(p.Number, 10)}}
	if p.Status != "" {
		query.Set("status", p.Status)
		var answer struct {
			List   list `json:"list"`
			Active bool `json:"active"`
		}
		ok := p.read(ctx, "/api/deployments", query, &answer)
		p.list, p.polls = answer.List, answer.Active
		return ok
	}
	var answer struct {
		Running []deployment `json:"running"`
		Live    []deployment `json:"live"`
		History list         `json:"history"`
	}
	if !p.read(ctx, "/api/deployments", query, &answer) {
		return false
	}
	p.running, p.live, p.list, p.polls = answer.Running, answer.Live, answer.History, len(answer.Running) > 0
	if len(p.running) == 0 {
		return true
	}
	var known struct {
		Deploy []step `json:"deploy"`
		Remove []step `json:"remove"`
	}
	ok := p.read(ctx, "/api/steps", nil, &known)
	p.deploy, p.remove = known.Deploy, known.Remove
	return ok
}

// progress is how far something that runs right now is.
func (p *deployments) progress(d *deployment) (label string, at, of, percent int) {
	order := p.deploy
	if d.Status == "removing" {
		order = p.remove
	}
	at = slices.IndexFunc(order, func(s step) bool { return s.Key == d.Step })
	switch {
	case d.Status == "queued":
		return "Wartet auf den Start", 0, 0, 4
	case at < 0:
		return d.Step, 0, 0, 4
	}
	return order[at].Label, at + 1, len(order), int((float64(at)+0.5)/float64(len(order))*100 + 0.5)
}
