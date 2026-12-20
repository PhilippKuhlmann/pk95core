package uptime

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// statusPages are the public pages of PK95 Uptime, with the address they are reached at.
type statusPages struct {
	modules.Page

	Editing   string   `live:"editing,locked"` // "" = list, "new" or the id of the page
	Form      pageForm `live:"form"`
	PublicURL string   `live:"publicUrl"`
	Order     []string `live:"order,locked"` // monitors as PK95 Uptime lists them; the form has no order

	failed     *modules.Failure
	list       []statusPage
	monitors   []named
	base       string // public address, "" = none
	link       *automation.Link
	portClosed bool // the container is older than the port for the status pages
}

type pageForm struct {
	Slug        string               `json:"slug"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Enabled     bool                 `json:"enabled"`
	Range       string               `json:"range"`
	Monitors    map[string]pageEntry `json:"monitors"` // by id
}

type pageEntry struct {
	Selected bool   `json:"selected"`
	Name     string `json:"publicName"`
	Group    string `json:"group"`
}

// statusPage is a page as PK95 Uptime stores it.
type statusPage struct {
	ID          string       `json:"id"`
	Slug        string       `json:"slug"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Enabled     bool         `json:"enabled"`
	Range       string       `json:"range"`
	Monitors    []shownEntry `json:"monitors"`
}

type shownEntry struct {
	ID    string `json:"monitorId"`
	Name  string `json:"publicName"`
	Group string `json:"group"`
}

type named struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

var ranges = []ui.Option{{Value: "24h", Label: "24 Stunden"}, {Value: "7d", Label: "7 Tage"}, {Value: "30d", Label: "30 Tage"}, {Value: "90d", Label: "90 Tage"}}

const publicSetting = "uptime_public_url"

func (p *statusPages) Mount(c *live.Ctx) error {
	return p.Store.Setting(c, publicSetting, &p.PublicURL)
}

func (p *statusPages) Render(c *live.Ctx) (templ.Component, error) {
	p.failed = p.Load(c, "/api/status-pages", nil, &p.list)
	p.Load(c, "/api/monitors", nil, &p.monitors)
	slices.SortStableFunc(p.monitors, func(a, b named) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })

	if err := p.Store.Setting(c, publicSetting, &p.base); err != nil {
		return nil, err
	}
	p.base = strings.TrimRight(strings.TrimSpace(p.base), "/")
	if p.base != "" {
		link, err := p.Automation.StatusLink(c)
		if err != nil {
			return nil, err
		}
		if link != nil && link.State != automation.Removed {
			p.link = link
		}
		open, known := p.Apps.Publishes(c, p.App, p.Automation.StatusPort())
		p.portClosed = known && !open
	}
	return statusPagesView(p), nil
}

// savePublicURL stores the address and sets up proxy host and DNS record for it.
func (p *statusPages) savePublicURL(c *live.Ctx, _ live.Args) error {
	c.ClearErrors("publicUrl")
	address := strings.TrimRight(strings.TrimSpace(p.PublicURL), "/")
	u, err := url.Parse(address)
	if address != "" && (err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || strings.Contains(address, "?")) {
		c.Errors.Add("publicUrl", "Bitte eine Adresse wie https://status.example.de angeben.")
		return nil
	}
	if err := p.Store.PutSetting(c, publicSetting, address); err != nil {
		return err
	}
	p.PublicURL = address
	return p.setupPublic(c, nil)
}

// setupPublic creates proxy host and DNS record for the stored address, or checks them.
func (p *statusPages) setupPublic(c *live.Ctx, _ live.Args) error {
	link, err := p.Automation.LinkStatusPages(c)
	if err != nil {
		return err
	}
	var address string
	if err := p.Store.Setting(c, publicSetting, &address); err != nil {
		return err
	}
	switch {
	case link == nil || strings.TrimSpace(address) == "":
		c.Notice("success", "Keine öffentliche Adresse: Die Statusseiten sind nur intern.")
	case link.State == automation.Active:
		c.Notice("success", "Eingerichtet: https://"+link.Domain+" führt zu den Statusseiten.")
	case link.State == automation.PendingDNS:
		c.Notice("success", "Proxy-Host angelegt, er wartet auf DNS für "+link.Domain+".")
	default:
		c.Notice("error", "Nicht eingerichtet: "+cmp.Or(link.Message, "unbekannter Fehler"))
	}
	return nil
}

// ---- form --------------------------------------------------------------------------------------

// blank starts a form with all monitors, none of them selected.
func (p *statusPages) blank(ctx context.Context) {
	p.Form, p.Order = pageForm{Enabled: true, Range: "90d", Monitors: map[string]pageEntry{}}, nil
	var list []named
	p.Load(ctx, "/api/monitors", nil, &list)
	for _, m := range list {
		p.Form.Monitors[m.ID] = pageEntry{Name: m.Name, Group: m.Group}
		p.Order = append(p.Order, m.ID)
	}
}

func (p *statusPages) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.blank(c)
	p.Editing = "new"
	return nil
}

func (p *statusPages) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/status-pages/%s", id)})
	if res == nil {
		return err
	}
	var page statusPage
	if err := res.JSON(&page); err != nil {
		return err
	}
	p.blank(c)
	p.Form.Slug, p.Form.Title, p.Form.Description, p.Form.Enabled, p.Form.Range = page.Slug, page.Title, page.Description, page.Enabled, page.Range
	for _, m := range page.Monitors {
		p.Form.Monitors[m.ID] = pageEntry{Selected: true, Name: m.Name, Group: m.Group}
		if !slices.Contains(p.Order, m.ID) {
			p.Order = append(p.Order, m.ID)
		}
	}
	p.Editing = id
	return nil
}

func (p *statusPages) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing = ""
	return nil
}

func (p *statusPages) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Editing == "" {
		return nil
	}
	shown := []shownEntry{}
	for _, id := range p.Order {
		if m := p.Form.Monitors[id]; m.Selected {
			shown = append(shown, shownEntry{ID: id, Name: strings.TrimSpace(m.Name), Group: strings.TrimSpace(m.Group)})
		}
	}
	r := modules.Request{Method: http.MethodPut, Path: modules.Path("/api/status-pages/%s", p.Editing), Done: "Statusseite gespeichert.",
		Body: map[string]any{"slug": strings.TrimSpace(p.Form.Slug), "title": strings.TrimSpace(p.Form.Title), "description": strings.TrimSpace(p.Form.Description),
			"enabled": p.Form.Enabled, "range": p.Form.Range, "monitors": shown},
		Field: func(f string) string {
			if strings.HasPrefix(f, "monitors.") { // "monitors.3.publicName" counts the selected ones: show it above the list
				f = "monitors"
			}
			return "form." + f
		}}
	if p.Editing == "new" {
		r.Method, r.Path, r.Done = http.MethodPost, "/api/status-pages", "Statusseite angelegt."
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

func (p *statusPages) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/status-pages/%s", args.String(0)), Done: "Statusseite gelöscht."})
	return err
}
