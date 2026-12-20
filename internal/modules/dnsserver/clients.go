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

// clients are devices and networks with their own filter, SafeSearch and services, and who asked in the
// last 24 hours.
type clients struct {
	modules.Page
	Editing string     `live:"editing,locked"` // "" = closed, "new" or the id of the client
	Form    clientForm `live:"form"`

	failed *modules.Failure
	found  clientAnswer
	groups []serviceGroup
	names  map[string]string // of the services
}

type clientForm struct {
	Name            string          `json:"name"`
	IDs             string          `json:"ids"` // one on each line
	GlobalSettings  bool            `json:"use_global_settings"`
	Filtering       bool            `json:"filtering_enabled"`
	SafeSearch      map[string]bool `json:"safesearch"`
	GlobalServices  bool            `json:"use_global_services"`
	BlockedServices []string        `json:"blocked_services"`
}

type client struct {
	ID              int64           `json:"id,omitempty"`
	Name            string          `json:"name"`
	IDs             []string        `json:"ids"`
	GlobalSettings  bool            `json:"use_global_settings"`
	Filtering       bool            `json:"filtering_enabled"`
	SafeSearch      map[string]bool `json:"safesearch"`
	GlobalServices  bool            `json:"use_global_services"`
	BlockedServices []string        `json:"blocked_services"`
}

// seen is a device that asked.
type seen struct {
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	Queries  int64  `json:"queries"`
	Blocked  int64  `json:"blocked"`
	LastSeen int64  `json:"last_seen"`
	ClientID int64  `json:"client_id"` // 0 = none of the clients
	Name     string `json:"name"`
}

func (s seen) short() string {
	name, _, _ := strings.Cut(s.Hostname, ".")
	return name
}

type clientAnswer struct {
	Clients []client `json:"clients"`
	Recent  []seen   `json:"recent"`
}

func (p *clients) Render(c *live.Ctx) (templ.Component, error) {
	p.failed = p.Load(c, "/api/clients", nil, &p.found)
	p.names = map[string]string{}
	if p.Editing != "" || p.failed == nil {
		var all serviceAnswer
		p.Load(c, "/api/services", nil, &all) // without them the ids have to do
		p.groups = grouped(all.Services)
		for _, s := range all.Services {
			p.names[s.ID] = s.Name
		}
	}
	return clientsView(p), nil
}

// blocks are the services blocked for a client, by name.
func (p *clients) blocks(c client) string {
	out := make([]string, len(c.BlockedServices))
	for i, id := range c.BlockedServices {
		if out[i] = p.names[id]; out[i] == "" {
			out[i] = id
		}
	}
	return strings.Join(out, ", ")
}

func (p *clients) create(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.Form = clientForm{IDs: args.String(0), Name: args.String(1), GlobalSettings: true, Filtering: true, SafeSearch: safeSearch(nil), GlobalServices: true}
	p.Editing = newEntry
	return nil
}

func (p *clients) edit(c *live.Ctx, args live.Args) error {
	var found clientAnswer
	if failed := p.Load(c, "/api/clients", nil, &found); failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	i := slices.IndexFunc(found.Clients, func(v client) bool { return v.ID == args.Int(0) })
	if i < 0 {
		c.Notice("error", "Den Client gibt es nicht mehr.")
		return nil
	}
	v := found.Clients[i]
	c.ClearErrors()
	p.Form = clientForm{Name: v.Name, IDs: strings.Join(v.IDs, "\n"), GlobalSettings: v.GlobalSettings, Filtering: v.Filtering, SafeSearch: safeSearch(v.SafeSearch),
		GlobalServices: v.GlobalServices, BlockedServices: v.BlockedServices}
	p.Editing = strconv.FormatInt(v.ID, 10)
	return nil
}

func (p *clients) cancel(*live.Ctx, live.Args) error { p.Editing = ""; return nil }

// clientField: "ids.3" → the text field, "safesearch.google" → the block of SafeSearch.
func clientField(field string) string {
	base, _, _ := strings.Cut(field, ".")
	if base == "ids" || base == "safesearch" || base == "blocked_services" {
		field = base
	}
	return "form." + field
}

func (p *clients) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	f := p.Form
	body := client{Name: strings.TrimSpace(f.Name), IDs: lines(f.IDs), GlobalSettings: f.GlobalSettings, Filtering: f.Filtering, SafeSearch: f.SafeSearch, GlobalServices: f.GlobalServices,
		BlockedServices: append([]string{}, f.BlockedServices...)}
	r := modules.Request{Method: http.MethodPost, Path: "/api/clients", Body: body, Done: "Gespeichert.", Field: clientField}
	if p.Editing != newEntry {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/clients/%s", p.Editing)
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

func (p *clients) delete(c *live.Ctx, args live.Args) error {
	_, err := remove(&p.Page, c, "/api/clients/"+strconv.FormatInt(args.Int(0), 10), "Client gelöscht.")
	return err
}

func onOff(on bool) string { return ui.When(on, "An", "Aus") }
