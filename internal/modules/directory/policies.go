package directory

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// policies are the group policies: where they are linked, what they set and what applies in a container.
type policies struct {
	page
	Target     string     `live:"target" url:"target"`     // the container whose inheritance is shown
	Editing    string     `live:"editing,locked"`          // "" = closed, "new" or the id of the policy
	Form       policyForm `live:"form"`                    //
	LinksFor   string     `live:"linksFor,locked"`         // the policy whose links are shown
	LinkTarget string     `live:"linkTarget"`              //
	SettingsOf string     `live:"settingsFor,locked"`      // the policy whose settings are open
	Settings   values     `live:"settings"`                // by the keys of the catalog
	Loaded     values     `live:"settingsOriginal,locked"` // as the app has them
	Other      other      `live:"otherSettings,locked"`    // what only the Windows tools can edit
	Tab        string     `live:"settingsTab"`             // computer or user
	Search     string     `live:"settingsSearch"`          //
	Configured bool       `live:"onlyConfigured"`          // only what is set
	Lists      lists      `live:"gpp"`                     // the preferences, see preferences.go
	ListsOf    lists      `live:"gppOriginal,locked"`      //
	Supported  flags      `live:"gppSupported,locked"`     // an older PK95 AD does not have each list
	Fixed      texts      `live:"gppFixed,locked"`         // items only the Windows tools can edit, as they came
	Row        string     `live:"gppEditing,locked"`       // the row that is open: "drives.2"
	DriveMap   string     `live:"driveMap" url:"laufwerk" except:""`

	items       []policy
	links       map[string]int // per container
	inheritance []applied
	catalog     []setting
	groups      []ui.Option
	accounts    []ui.Option
}

type (
	flags map[string]bool
	texts map[string]string
)

type policy struct {
	ID          string         `json:"id"`
	GUID        string         `json:"guid"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	Builtin     bool           `json:"builtin"`
	ChangedAt   int64          `json:"changed_at"`
	SysvolOK    *bool          `json:"sysvol_ok"`
	Links       []link         `json:"links"`
	Preferences map[string]int `json:"preference_counts"`
	Drives      int            `json:"drive_count"` // before PK95 AD 1.3.0
}

type link struct {
	Target   string `json:"target_id"`
	Name     string `json:"target_name"`
	Path     string `json:"target_path"` // "" for the domain
	Enabled  bool   `json:"enabled"`
	Enforced bool   `json:"enforced"`
	Order    int    `json:"order"`
}

// where is the place of a link; domain is put behind the name of the domain.
func (l *link) where(domain string) string { return cmp.Or(l.Path, l.Name+domain) }

// applied is a policy that applies in a container.
type applied struct {
	Precedence int    `json:"precedence"`
	Name       string `json:"name"`
	Enforced   bool   `json:"enforced"`
	From       string `json:"from_name"`
}

type policyForm struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

var policyStates = []ui.Option{{Value: "enabled", Label: "Aktiv"}, {Value: "user_disabled", Label: "Benutzerkonfiguration aus"},
	{Value: "computer_disabled", Label: "Computerkonfiguration aus"}, {Value: "disabled", Label: "Aus"}}

// count is the number of rows in one of the lists of preferences.
func (g *policy) count(k *kind) int {
	if n, ok := g.Preferences[k.key]; ok || k != drives {
		return n
	}
	return g.Drives
}

func (p *policies) find(id string) *policy {
	for i := range p.items {
		if p.items[i].ID == id {
			return &p.items[i]
		}
	}
	return nil
}

func (p *policies) Render(c *live.Ctx) (templ.Component, error) {
	p.readTree(c)
	if p.notReady {
		return policiesView(p), nil
	}
	p.read(c, "/api/gpos", nil, &p.items)
	if p.notReady {
		return policiesView(p), nil
	}
	p.links = map[string]int{}
	for _, g := range p.items {
		for _, l := range g.Links {
			p.links[l.Target]++
		}
	}
	if p.SettingsOf != "" {
		p.readCatalog(c)
		p.readChoices(c)
	}
	if p.Target == "" && len(p.tree) > 0 {
		p.Target = p.tree[0].ID
	}
	if p.Target != "" {
		var result struct {
			Items []applied `json:"items"`
		}
		p.Load(c, modules.Path("/api/ous/%s/gpo-inheritance", p.Target), nil, &result)
		p.inheritance = result.Items
	}
	return policiesView(p), nil
}

// readChoices offers the security groups for conditions, and the accounts for local groups. What a row
// names and the app does not list (any more) stays.
func (p *policies) readChoices(c *live.Ctx) {
	if !p.Supported.any() {
		return
	}
	var all struct {
		Items []group `json:"items"`
	}
	p.Load(c, "/api/groups", url.Values{"type": {"security"}}, &all)
	for _, g := range all.Items {
		p.groups = append(p.groups, ui.Option{Value: g.ID, Label: g.Name, Hint: g.OUPath})
	}
	if p.Supported[localGroups.key] {
		var list struct {
			Items []user `json:"items"`
		}
		p.Load(c, "/api/users", nil, &list)
		for _, u := range list.Items {
			p.accounts = append(p.accounts, ui.Option{Value: u.ID, Label: u.name(), Hint: u.Username, Group: "Benutzer"})
		}
		for _, g := range p.groups {
			g.Group = "Gruppen"
			p.accounts = append(p.accounts, g)
		}
		for _, row := range p.Lists.LocalGroups {
			p.accounts = offer(p.accounts, row.Names, "Andere")
		}
	}
	for _, k := range kinds {
		for _, e := range k.entries(&p.Lists) {
			if r := e.shared(); r.Group != "" {
				p.groups = offer(p.groups, texts{r.Group: r.GroupName}, "")
			}
		}
	}
}

func (f flags) any() bool {
	for _, on := range f {
		if on {
			return true
		}
	}
	return false
}

// ---- a policy ----------------------------------------------------------------------------------

func (p *policies) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Editing = policyForm{Status: "enabled"}, newObject
	return nil
}

func policyPath(id string) string { return modules.Path("/api/gpos/%s", id) }

func (p *policies) fetch(c *live.Ctx, id string, dst any) (bool, error) {
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: policyPath(id)})
	if res == nil {
		return false, err
	}
	return true, res.JSON(dst)
}

func (p *policies) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	var g policy
	ok, err := p.fetch(c, args.String(0), &g)
	if !ok || err != nil {
		return err
	}
	p.Form, p.Editing = policyForm{g.Name, g.Status}, args.String(0)
	return nil
}

func (p *policies) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing, p.LinksFor, p.SettingsOf, p.LinkTarget, p.Row = "", "", "", "", ""
	return nil
}

func (p *policies) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	name := strings.TrimSpace(p.Form.Name)
	switch p.Editing {
	case "":
		return nil
	case newObject:
		res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/gpos", Body: map[string]any{"name": name},
			Done: "Gruppenrichtlinie " + name + " angelegt. Verknüpfe sie mit der Domäne oder einer OU, damit sie gilt."})
		if res != nil {
			p.Editing = ""
		}
		return err
	}
	var now policy
	if ok, err := p.fetch(c, p.Editing, &now); !ok || err != nil {
		return err
	}
	body := map[string]any{}
	if !now.Builtin && name != now.Name {
		body["name"] = name
	}
	if p.Form.Status != now.Status {
		body["status"] = p.Form.Status
	}
	if len(body) > 0 {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: policyPath(p.Editing), Body: body}); res == nil {
			return err
		}
	}
	c.Notice("success", "Gruppenrichtlinie gespeichert.")
	p.Editing = ""
	return nil
}

func (p *policies) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: policyPath(args.String(0)), Done: "Gruppenrichtlinie gelöscht."})
	return err
}

// ---- links -------------------------------------------------------------------------------------

func (p *policies) openLinks(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.LinkTarget, p.LinksFor = "", args.String(0)
	return nil
}

// linkable are the places the policy has no link to yet.
func (p *policies) linkable(g *policy) []ui.Option {
	return slices.DeleteFunc(p.linkTargets(), func(o ui.Option) bool {
		return slices.ContainsFunc(g.Links, func(l link) bool { return l.Target == o.Value })
	})
}

func (p *policies) addLink(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.LinksFor == "" {
		return nil
	}
	if p.LinkTarget == "" {
		c.Errors.Add("linkTarget", "Wähle die Domäne oder eine OU.")
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: policyPath(p.LinksFor) + "/links", Done: "Verknüpft.", Field: modules.Under(""),
		Body: map[string]any{"target_id": p.LinkTarget, "enabled": true, "enforced": false}})
	if res != nil {
		p.LinkTarget = ""
	}
	return err
}

func linkPath(args live.Args) string {
	return modules.Path("/api/gpos/%s/links/%s", args.String(0), args.String(1))
}

// updateLink switches a link, enforces it, or changes its order at the container.
func (p *policies) updateLink(c *live.Ctx, args live.Args) error {
	field, done := args.String(2), "Reihenfolge geändert."
	var value any
	switch field {
	case "enabled":
		on := args.Bool(3)
		value, done = on, ui.When(on, "Verknüpfung aktiviert.", "Verknüpfung deaktiviert.")
	case "enforced":
		on := args.Bool(3)
		value, done = on, ui.When(on, "Verknüpfung erzwungen.", "Nicht mehr erzwungen.")
	case "order":
		value = args.Int(3)
	default:
		return nil
	}
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: linkPath(args), Body: map[string]any{field: value}, Done: done})
	return err
}

func (p *policies) removeLink(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: linkPath(args), Done: "Verknüpfung entfernt."})
	return err
}

// ---- inheritance -------------------------------------------------------------------------------

// container is the one whose inheritance is shown.
func (p *policies) container() unit {
	for _, u := range p.tree {
		if u.ID == p.Target {
			return u
		}
	}
	return unit{}
}

func (p *policies) blockInheritance(c *live.Ctx, args live.Args) error {
	blocked := args.Bool(1)
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/ous/%s", args.String(0)), Body: map[string]any{"block_inheritance": !blocked},
		Done: ui.When(blocked, "Vererbung wieder zugelassen.", "Vererbung blockiert.")})
	return err
}
