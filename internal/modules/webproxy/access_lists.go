package webproxy

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// accessLists are users with a sign-in page of their own and IP rules, and the built-in list that says which
// networks are internal.
type accessLists struct {
	modules.Page
	Editing  string     `live:"editing,locked"`  // "" = closed, "new" or the id of the list
	Internal bool       `live:"internal,locked"` // the built-in list has nothing but networks
	Form     accessForm `live:"form"`
	Rows     int        `live:"rows,locked"` // counts the rows of users, also the removed ones

	lists  []accessList
	failed *modules.Failure
}

type accessForm struct {
	Name  string       `json:"name"`
	Title string       `json:"title"`
	Mode  string       `json:"mode"`
	Allow string       `json:"allow"`
	Deny  string       `json:"deny"`
	Hours modules.Num  `json:"session_hours"`
	Users []accessUser `json:"users"`
}

// accessUser is a row of the form. A typed password is no field of the page: it stays in the browser, named
// after the row, and comes as an argument of the save action.
type accessUser struct {
	Row  int    `json:"row"`
	Name string `json:"username"`
	New  bool   `json:"new"`
}

func (u accessUser) secret() string { return "user-" + number(int64(u.Row)) }

type accessList struct {
	ID    int64       `json:"id"`
	Name  string      `json:"name"`
	Title string      `json:"title"`
	Mode  string      `json:"mode"`
	Allow []string    `json:"allow"`
	Deny  []string    `json:"deny"`
	Hours modules.Num `json:"session_hours"`
	Users []struct {
		Name string `json:"username"`
	} `json:"users"`
	Internal bool     `json:"is_internal"`
	UsedBy   []string `json:"used_by"`
}

var accessModes = []ui.Option{{Value: "all", Label: "Beides nötig"}, {Value: "any", Label: "Eine Bedingung genügt"}}

func (l *accessList) condition() string {
	if l.Internal {
		return "Nur IP-Regeln"
	}
	return ui.LabelOf(accessModes, l.Mode)
}

func (l *accessList) users() string {
	names := make([]string, len(l.Users))
	for i, u := range l.Users {
		names[i] = u.Name
	}
	return strings.Join(names, ", ")
}

// sessions are how long a sign-in lasts; a time set elsewhere stays in the list.
func (f *accessForm) sessions() []ui.Option {
	list := []ui.Option{{Value: "1", Label: "1 Stunde"}, {Value: "12", Label: "12 Stunden"}, {Value: "24", Label: "1 Tag"}, {Value: "168", Label: "7 Tage"}, {Value: "720", Label: "30 Tage"}}
	hours := string(f.Hours)
	for _, o := range list {
		if o.Value == hours {
			return list
		}
	}
	return append(list, ui.Option{Value: hours, Label: hours + " Stunden"})
}

func (p *accessLists) Render(c *live.Ctx) (templ.Component, error) {
	p.lists = nil
	if p.failed = p.Load(c, "/api/access-lists", nil, &p.lists); p.failed != nil {
		p.lists = nil
	}
	return accessListsView(p), nil
}

// ---- actions -----------------------------------------------------------------------------------

func (p *accessLists) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Rows = accessForm{Mode: "all", Hours: "12", Users: []accessUser{}}, 0
	p.Internal, p.Editing = false, "new"
	return nil
}

func (p *accessLists) edit(c *live.Ctx, args live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/access-lists"})
	if res == nil {
		return err
	}
	var list []json.RawMessage
	if err := res.JSON(&list); err != nil {
		return err
	}
	raw := entry(list, args.Int(0))
	if raw == nil {
		c.Notice("error", "Die Liste gibt es nicht mehr.")
		return nil
	}
	var l accessList
	if err := json.Unmarshal(raw, &l); err != nil {
		return err
	}
	c.ClearErrors()
	p.Form = accessForm{l.Name, l.Title, ui.When(l.Mode == "", "all", l.Mode), strings.Join(l.Allow, "\n"), strings.Join(l.Deny, "\n"), l.Hours, []accessUser{}}
	p.Rows = 0
	for _, u := range l.Users {
		p.add(accessUser{Name: u.Name})
	}
	p.Internal, p.Editing = l.Internal, number(l.ID)
	return nil
}

// add gives each row a number of its own, so a typed password never moves on to another user.
func (p *accessLists) add(u accessUser) {
	p.Rows++
	u.Row = p.Rows
	p.Form.Users = append(p.Form.Users, u)
}

func (p *accessLists) addUser(*live.Ctx, live.Args) error {
	p.add(accessUser{New: true})
	return nil
}

func (p *accessLists) removeUser(_ *live.Ctx, args live.Args) error {
	row, rest := int(args.Int(0)), []accessUser{}
	for _, u := range p.Form.Users {
		if u.Row != row {
			rest = append(rest, u)
		}
	}
	p.Form.Users = rest
	return nil
}

func (p *accessLists) cancel(*live.Ctx, live.Args) error {
	p.Editing = ""
	return nil
}

func (p *accessLists) save(c *live.Ctx, args live.Args) error {
	if p.Editing == "" {
		return nil
	}
	f, typed, users := p.Form, modules.Typed(args, 0), []map[string]any{}
	for _, u := range f.Users {
		name := strings.TrimSpace(u.Name)
		password, _ := typed[u.secret()].(string) // "" = unchanged
		if name != "" || password != "" {
			users = append(users, map[string]any{"username": name, "password": password})
		}
	}
	r := modules.Request{Method: http.MethodPost, Path: "/api/access-lists", Done: "Gespeichert.", Body: map[string]any{
		"name": f.Name, "title": f.Title, "mode": ui.When(f.Mode == "any", "any", "all"), "allow": lines(f.Allow), "deny": lines(f.Deny),
		"session_hours": whole(f.Hours), "users": users, "used_by": []string{},
	}}
	if p.Editing != "new" {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/access-lists/%s", p.Editing)
	}
	c.ClearErrors()
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

func (p *accessLists) remove(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/access-lists/%s", number(args.Int(0))), Done: "Gelöscht."})
	return err
}
