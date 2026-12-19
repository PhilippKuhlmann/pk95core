package directory

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// groups are the security and distribution groups of the domain.
type groups struct {
	page
	Search   string    `live:"q" url:"q"`
	OU       string    `live:"ou" url:"ou"`
	Type     string    `live:"type" url:"type"`
	Scope    string    `live:"scope" url:"scope"`
	Editing  string    `live:"editing,locked"` // "" = closed, "new" or the id of the group
	Form     groupForm `live:"form"`
	Original groupForm `live:"original,locked"` // as loaded: only what changed is sent
	Details  group     `live:"details,locked"`  // what the dialog only shows

	items   []group
	total   int
	members []ui.Option
}

type group struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Email       string   `json:"email"`
	Type        string   `json:"type"`
	Scope       string   `json:"scope"`
	OU          string   `json:"ou_id"`
	OUPath      string   `json:"ou_path"`
	Builtin     bool     `json:"builtin"`
	Protected   bool     `json:"protected"`
	MemberCount int      `json:"member_count"`
	SID         string   `json:"sid"`
	DN          string   `json:"dn"`
	Members     []member `json:"members"`
	MemberOf    []ref    `json:"member_of"`
	Effective   []ref    `json:"effective_users"` // through nested groups as well
}

type member struct {
	ref
	Username string `json:"username"`
	Primary  bool   `json:"primary"` // this is its primary group: it cannot be removed here
}

// with are the members that belong to the group as their primary group, or the direct ones.
func (g *group) with(primary bool) []member {
	var out []member
	for _, m := range g.Members {
		if m.Primary == primary {
			out = append(out, m)
		}
	}
	return out
}

func (g *group) memberOf() string {
	var names []string
	for _, r := range g.MemberOf {
		names = append(names, r.Name)
	}
	return strings.Join(names, ", ")
}

type groupForm struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Email       string   `json:"email"`
	Type        string   `json:"type"`
	Scope       string   `json:"scope"`
	OU          string   `json:"ou_id"`
	Members     []string `json:"member_ids"`
}

// groupFields are those the app takes as they are.
var groupFields = []string{"name", "description", "email", "type", "scope"}

const localBuiltin = "builtin_local"

var (
	groupTypes  = []ui.Option{{Value: "security", Label: "Sicherheitsgruppe"}, {Value: "distribution", Label: "Verteilergruppe"}}
	groupScopes = []ui.Option{{Value: "global", Label: "Global"}, {Value: "domain_local", Label: "Lokal (in Domäne)"}, {Value: "universal", Label: "Universal"},
		{Value: localBuiltin, Label: "Lokal (Builtin)"}}
)

// scopes are those to choose from; the built-in one only where it is.
func (p *groups) scopes() []ui.Option {
	if p.Form.Scope == localBuiltin {
		return groupScopes
	}
	return groupScopes[:3]
}

func (p *groups) filtered() bool { return cmp.Or(p.Search, p.OU, p.Type, p.Scope) != "" }

func (p *groups) resetFilters(*live.Ctx, live.Args) error {
	p.Search, p.OU, p.Type, p.Scope = "", "", "", ""
	return nil
}

func (p *groups) Render(c *live.Ctx) (templ.Component, error) {
	p.readTree(c)
	if p.notReady {
		return groupsView(p), nil
	}
	query := url.Values{}
	for name, value := range map[string]string{"search": strings.TrimSpace(p.Search), "ou_id": p.OU, "recursive": ui.When(p.OU == "", "", "1"), "type": p.Type, "scope": p.Scope} {
		if value != "" {
			query.Set(name, value)
		}
	}
	var list struct {
		Items []group `json:"items"`
		Total int     `json:"total"`
	}
	p.read(c, "/api/groups", query, &list)
	p.items, p.total = list.Items, list.Total
	if p.Editing != "" && !p.notReady {
		p.readMembers(c)
	}
	return groupsView(p), nil
}

// readMembers offers users, groups and computers. Members in none of the lists (from elsewhere) stay
// under "Andere"; those with this as their primary group are no choice, they are shown apart.
func (p *groups) readMembers(c *live.Ctx) {
	seen := map[string]bool{p.Editing: true} // not a member of itself
	for _, m := range p.Details.with(true) {
		seen[m.ID] = true
	}
	for _, kind := range []struct{ path, label string }{{"/api/users", "Benutzer"}, {"/api/groups", "Gruppen"}, {"/api/computers", "Computer"}} {
		var list struct {
			Items []struct {
				ref
				DisplayName string  `json:"display_name"`
				Username    *string `json:"username"`
				OUPath      string  `json:"ou_path"`
			} `json:"items"`
		}
		p.Load(c, kind.path, nil, &list)
		for _, i := range list.Items {
			if seen[i.ID] {
				continue
			}
			seen[i.ID] = true
			username, hint := "", i.OUPath
			if i.Username != nil {
				username, hint = *i.Username, *i.Username
			}
			label := cmp.Or(i.DisplayName, i.Name, username, i.ID)
			p.members = append(p.members, ui.Option{Value: i.ID, Label: label, Hint: ui.When(hint == label, "", hint), Group: kind.label})
		}
	}
	for _, m := range p.Details.with(false) {
		if !seen[m.ID] {
			p.members = append(p.members, ui.Option{Value: m.ID, Label: m.Name, Hint: m.Username, Group: "Andere"})
		}
	}
}

// ---- form --------------------------------------------------------------------------------------

func (p *groups) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form = groupForm{Type: "security", Scope: "global", OU: p.OU, Members: []string{}}
	p.Original, p.Details, p.Editing = groupForm{}, group{}, newObject
	return nil
}

func (p *groups) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/groups/%s", id)})
	if res == nil {
		return err
	}
	var g group
	if err := res.JSON(&g); err != nil {
		return err
	}
	f := groupForm{g.Name, g.Description, g.Email, g.Type, g.Scope, g.OU, []string{}}
	for _, m := range g.with(false) {
		f.Members = append(f.Members, m.ID)
	}
	p.Form, p.Original, p.Details, p.Editing = f, f, g, id
	return nil
}

func (p *groups) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing = ""
	return nil
}

// groupField is where the page shows an error of the app.
func groupField(field string) string {
	switch {
	case field == "target_id", strings.HasPrefix(field, "ids"):
		field = "ou_id"
	case strings.HasPrefix(field, "member_ids"):
		field = "member_ids"
	}
	return "form." + field
}

func (p *groups) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	members := append([]string{}, p.Form.Members...)
	switch p.Editing {
	case "":
		return nil
	case newObject:
		body := fields(p.Form, groupFields...)
		body["member_ids"] = members
		if p.Form.OU != "" {
			body["ou_id"] = p.Form.OU
		}
		res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/groups", Body: body, Field: groupField, Done: "Gruppe " + p.Form.Name + " angelegt."})
		if res != nil {
			p.Editing = ""
		}
		return err
	}
	path := modules.Path("/api/groups/%s", p.Editing)
	if body := changed(p.Form, p.Original, groupFields...); len(body) > 0 {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: path, Body: body, Field: groupField}); res == nil {
			return err
		}
		// what follows may fail: the next try must not send this again
		ou, before := p.Original.OU, p.Original.Members
		p.Original = p.Form
		p.Original.OU, p.Original.Members = ou, before
	}
	if p.Form.OU != p.Original.OU {
		if ok, err := p.move(c, p.Editing, p.Form.OU, groupField); !ok {
			return err
		}
		p.Original.OU = p.Form.OU
	}
	if differ(members, p.Original.Members) {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: path + "/members", Body: map[string]any{"member_ids": members}, Field: groupField}); res == nil {
			return err
		}
	}
	c.Notice("success", "Gruppe gespeichert.")
	p.Editing = ""
	return nil
}

func (p *groups) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/groups/%s", args.String(0)), Done: "Gruppe gelöscht."})
	return err
}
