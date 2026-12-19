package dnsserver

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// lists are the block and allow lists by address. The app downloads them, the page follows along.
type lists struct {
	modules.Page
	Editing string   `live:"editing,locked"` // "" = closed, "new" or the id of the list
	Form    listForm `live:"form"`
	Watch   int64    `live:"watchUntil,locked"` // until then (seconds) the app may still start a download

	failed  *modules.Failure
	items   []filterList
	catalog []knownList
}

const newEntry = "new"

type listForm struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
}

type filterList struct {
	ID int64 `json:"id"`
	listForm
	Rules     int64  `json:"rule_count"`
	UpdatedAt int64  `json:"updated_at"`
	LastError string `json:"last_error"`
	Updating  bool   `json:"updating"`
}

// knownList is an entry of the catalog of the app.
type knownList struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

// listKinds with the sentence below the title
var listKinds = []ui.Option{
	{Value: "block", Label: "Blocklisten", Hint: "Domains aus diesen Listen werden blockiert. Die Listen werden regelmäßig neu geladen (Einstellungen → Listen)."},
	{Value: "allow", Label: "Erlaubnislisten", Hint: "Domains aus diesen Listen werden nie blockiert, auch wenn eine Blockliste sie enthält."},
}

func (p *lists) Render(c *live.Ctx) (templ.Component, error) {
	p.failed = p.Load(c, "/api/lists", nil, &p.items)
	if p.Editing == newEntry {
		p.Load(c, "/api/lists/catalog", nil, &p.catalog) // without it the address can be typed
		p.catalog = slices.DeleteFunc(p.catalog, func(k knownList) bool {
			return slices.ContainsFunc(p.items, func(l filterList) bool { return l.URL == k.URL })
		})
	}
	return listsView(p), nil
}

func (p *lists) of(kind string) []filterList {
	return slices.DeleteFunc(slices.Clone(p.items), func(l filterList) bool { return l.Kind != kind })
}

func (p *lists) polls() bool {
	return p.Now().Unix() < p.Watch || slices.ContainsFunc(p.items, func(l filterList) bool { return l.Updating })
}

func (p *lists) watch() { p.Watch = p.Now().Unix() + 10 }

// find reads the stored list, nil with a message when it is gone.
func (p *lists) find(c *live.Ctx, id int64) *filterList {
	var items []filterList
	if failed := p.Load(c, "/api/lists", nil, &items); failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	c.Notice("error", "Die Liste gibt es nicht mehr.")
	return nil
}

func listPath(id int64) string { return "/api/lists/" + strconv.FormatInt(id, 10) }

// ---- the form ----------------------------------------------------------------------------------

func (p *lists) create(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.Form = listForm{Kind: ui.When(args.String(0) == "allow", "allow", "block"), Enabled: true}
	p.Editing = newEntry
	return nil
}

func (p *lists) edit(c *live.Ctx, args live.Args) error {
	if l := p.find(c, args.Int(0)); l != nil {
		c.ClearErrors()
		p.Form, p.Editing = l.listForm, strconv.FormatInt(l.ID, 10)
	}
	return nil
}

// pick fills the form from the catalog.
func (p *lists) pick(c *live.Ctx, args live.Args) error {
	var catalog []knownList
	p.Load(c, "/api/lists/catalog", nil, &catalog) // without an answer the form stays as it is
	for _, k := range catalog {
		if k.URL == args.String(0) {
			c.ClearErrors()
			p.Form = listForm{Name: k.Name, URL: k.URL, Kind: k.Kind, Enabled: true}
		}
	}
	return nil
}

func (p *lists) cancel(*live.Ctx, live.Args) error { p.Editing = ""; return nil }

func (p *lists) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	body := p.Form
	body.Name, body.URL = strings.TrimSpace(body.Name), strings.TrimSpace(body.URL)
	r := modules.Request{Method: http.MethodPost, Path: "/api/lists", Body: body, Done: ui.When(body.Enabled, "Gespeichert. Die Liste wird geladen.", "Gespeichert.")}
	if p.Editing != newEntry {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/lists/%s", p.Editing)
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
		p.watch()
	}
	return err
}

// ---- the list ----------------------------------------------------------------------------------

func (p *lists) toggle(c *live.Ctx, args live.Args) error {
	l := p.find(c, args.Int(0))
	if l == nil {
		return nil
	}
	body := l.listForm
	body.Enabled = !body.Enabled
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: listPath(l.ID), Body: body})
	if res != nil {
		p.watch()
	}
	return err
}

// refresh loads one list again, without an id all active ones.
func (p *lists) refresh(c *live.Ctx, args live.Args) error {
	r := modules.Request{Method: http.MethodPost, Path: "/api/lists/refresh", Done: "Alle aktiven Listen werden neu geladen."}
	if len(args) > 0 {
		r.Path, r.Done = listPath(args.Int(0))+"/refresh", "Die Liste wird neu geladen."
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.watch()
	}
	return err
}

func (p *lists) delete(c *live.Ctx, args live.Args) error {
	_, err := remove(&p.Page, c, listPath(args.Int(0)), "Liste entfernt.")
	return err
}
