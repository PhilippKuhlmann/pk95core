package directory

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"

	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// users are the accounts of the domain.
type users struct {
	page
	Search       string       `live:"q" url:"q"`
	OU           string       `live:"ou" url:"ou"`         // with everything below it, "" = all
	Editing      string       `live:"editing,locked"`      // "" = closed, "new" or the id of the user
	Form         userForm     `live:"form"`                //
	Original     userForm     `live:"original,locked"`     // as loaded: only what changed is sent
	Details      user         `live:"details,locked"`      // what the dialog only shows
	PasswordFor  string       `live:"passwordFor,locked"`  // the user whose password is set
	PasswordName string       `live:"passwordName,locked"` //
	PasswordForm passwordForm `live:"passwordForm"`

	items  []user
	total  int
	groups []ui.Option
}

const newObject = "new" // ids of the directory are GUIDs

type user struct {
	ID              string `json:"id"`
	Username        string `json:"username"`
	GivenName       string `json:"given_name"`
	Surname         string `json:"surname"`
	DisplayName     string `json:"display_name"`
	UPN             string `json:"upn"`
	Email           string `json:"email"`
	Description     string `json:"description"`
	Enabled         bool   `json:"enabled"`
	Locked          bool   `json:"locked"`
	Builtin         bool   `json:"builtin"`
	Protected       bool   `json:"protected"`
	MustChange      bool   `json:"must_change_password"`
	NeverExpires    bool   `json:"password_never_expires"`
	ProfilePath     string `json:"profile_path"`
	HomeDirectory   string `json:"home_directory"`
	HomeDrive       string `json:"home_drive"`
	ScriptPath      string `json:"script_path"`
	OU              string `json:"ou_id"`
	OUPath          string `json:"ou_path"`
	ExpiresAt       int64  `json:"expires_at"`
	LastLogon       int64  `json:"last_logon"`
	PasswordLastSet int64  `json:"password_last_set"`
	BadPasswords    int    `json:"bad_password_count"`
	CreatedAt       int64  `json:"created_at"`
	SID             string `json:"sid"`
	DN              string `json:"dn"`
	PrimaryGroup    *ref   `json:"primary_group"`
	Groups          []ref  `json:"groups"`
}

func (u *user) name() string { return cmp.Or(u.DisplayName, u.Username) }

// admin is the one account that always works.
func (u *user) admin() bool { return u.Username == "Administrator" }

func (u *user) primary() string {
	if u.PrimaryGroup == nil {
		return ""
	}
	return u.PrimaryGroup.Name
}

type userForm struct {
	Username      string   `json:"username"`
	GivenName     string   `json:"given_name"`
	Surname       string   `json:"surname"`
	DisplayName   string   `json:"display_name"`
	UPN           string   `json:"upn"`
	Email         string   `json:"email"`
	Description   string   `json:"description"`
	Enabled       bool     `json:"enabled"`
	MustChange    bool     `json:"must_change_password"`
	NeverExpires  bool     `json:"password_never_expires"`
	ProfilePath   string   `json:"profile_path"`
	HomeDirectory string   `json:"home_directory"`
	HomeDrive     string   `json:"home_drive"`
	ScriptPath    string   `json:"script_path"`
	OU            string   `json:"ou_id"`
	Expires       string   `json:"expires"` // the last day of the account
	Groups        []string `json:"group_ids"`
}

// userFields are those the app takes as they are.
var userFields = []string{"username", "given_name", "surname", "display_name", "upn", "email", "description", "enabled",
	"must_change_password", "password_never_expires", "profile_path", "home_directory", "home_drive", "script_path"}

type passwordForm struct {
	MustChange bool `json:"must_change_password"`
}

func (p *users) Updated(_ *live.Ctx, path string) error {
	if path == "q" {
		p.Search = strings.TrimSpace(p.Search)
	}
	return nil
}

func (p *users) filtered() bool { return p.Search != "" || p.OU != "" }

func (p *users) resetFilters(*live.Ctx, live.Args) error {
	p.Search, p.OU = "", ""
	return nil
}

func (p *users) Render(c *live.Ctx) (templ.Component, error) {
	p.readTree(c)
	if p.notReady {
		return usersView(p), nil
	}
	query := url.Values{}
	if p.Search != "" {
		query.Set("search", p.Search)
	}
	if p.OU != "" {
		query.Set("ou_id", p.OU)
		query.Set("recursive", "1")
	}
	var list struct {
		Items []user `json:"items"`
		Total int    `json:"total"`
	}
	p.read(c, "/api/users", query, &list)
	p.items, p.total = list.Items, list.Total
	if p.Editing != "" && !p.notReady {
		var all struct {
			Items []group `json:"items"`
		}
		p.Load(c, "/api/groups", nil, &all) // without them the groups of the user still count
		for _, g := range all.Items {
			p.groups = append(p.groups, ui.Option{Value: g.ID, Label: g.Name, Hint: g.OUPath})
		}
	}
	return usersView(p), nil
}

// ---- form --------------------------------------------------------------------------------------

func (p *users) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form = userForm{Enabled: true, MustChange: true, OU: p.OU, Groups: []string{}}
	p.Original, p.Details, p.Editing = userForm{}, user{}, newObject
	return nil
}

func (p *users) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/users/%s", id)})
	if res == nil {
		return err
	}
	var u user
	if err := res.JSON(&u); err != nil {
		return err
	}
	f := userForm{u.Username, u.GivenName, u.Surname, u.DisplayName, u.UPN, u.Email, u.Description, u.Enabled, u.MustChange, u.NeverExpires,
		u.ProfilePath, u.HomeDirectory, u.HomeDrive, u.ScriptPath, u.OU, "", ids(u.Groups)}
	if u.ExpiresAt != 0 {
		f.Expires = time.UnixMilli(u.ExpiresAt).In(format.Zone).Format(time.DateOnly)
	}
	p.Form, p.Original, p.Details, p.Editing = f, f, u, id
	return nil
}

func (p *users) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing, p.PasswordFor = "", ""
	return nil
}

// userField is where the page shows an error of the app.
func userField(field string) string {
	switch {
	case field == "expires_at":
		field = "expires"
	case field == "target_id", strings.HasPrefix(field, "ids"):
		field = "ou_id"
	case strings.HasPrefix(field, "group_ids"):
		field = "group_ids"
	}
	return "form." + field
}

// expires is the end of the last day in milliseconds, 0 = never.
func (f *userForm) expires() int64 {
	day := strings.TrimSpace(f.Expires)
	if day == "" {
		return 0
	}
	t, err := time.ParseInLocation(time.DateOnly, day, format.Zone)
	if err != nil {
		return -1 // the app says what is wrong
	}
	return t.AddDate(0, 0, 1).UnixMilli() - 1
}

// save gets the typed password of a new user as its argument.
func (p *users) save(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	// it is the name of the object in the directory; empty = given name and surname
	if name := strings.TrimSpace(p.Form.DisplayName); utf8.RuneCountInString(name) > 64 || strings.ContainsAny(name, `/\`) {
		c.Errors.Add("form.display_name", `Der Anzeigename hat höchstens 64 Zeichen und enthält kein / oder \.`)
		return nil
	}
	switch p.Editing {
	case "":
		return nil
	case newObject:
		return p.add(c, modules.Typed(args, 0))
	}
	path := modules.Path("/api/users/%s", p.Editing)
	body := changed(p.Form, p.Original, userFields...)
	if p.Form.Expires != p.Original.Expires {
		body["expires_at"] = p.Form.expires()
	}
	if len(body) > 0 {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: path, Body: body, Field: userField}); res == nil {
			return err
		}
		// what follows may fail: the next try must not send this again
		ou, groups := p.Original.OU, p.Original.Groups
		p.Original = p.Form
		p.Original.OU, p.Original.Groups = ou, groups
	}
	if p.Form.OU != p.Original.OU {
		if ok, err := p.move(c, p.Editing, p.Form.OU, userField); !ok {
			return err
		}
		p.Original.OU = p.Form.OU
	}
	if differ(p.Form.Groups, p.Original.Groups) {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: path + "/groups", Field: userField,
			Body: map[string]any{"group_ids": append([]string{}, p.Form.Groups...)}}); res == nil {
			return err
		}
	}
	c.Notice("success", "Benutzer gespeichert.")
	p.Editing = ""
	return nil
}

func (p *users) add(c *live.Ctx, typed map[string]any) error {
	body := fields(p.Form, userFields...)
	password, _ := typed["password"].(string)
	body["password"], body["expires_at"], body["group_ids"] = password, p.Form.expires(), append([]string{}, p.Form.Groups...)
	if p.Form.OU != "" {
		body["ou_id"] = p.Form.OU
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/users", Body: body, Field: userField})
	if res == nil {
		return err
	}
	var u user
	res.JSON(&u) // only for the message
	c.Notice("success", "Benutzer "+u.Username+" angelegt.")
	p.Editing = ""
	return nil
}

// ---- buttons of a row --------------------------------------------------------------------------

func (p *users) toggle(c *live.Ctx, args live.Args) error {
	enabled := args.Bool(1)
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/users/%s", args.String(0)),
		Body: map[string]any{"enabled": !enabled}, Done: ui.When(enabled, "Benutzer deaktiviert.", "Benutzer aktiviert.")})
	return err
}

func (p *users) unlock(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: modules.Path("/api/users/%s/unlock", args.String(0)), Done: "Konto entsperrt."})
	return err
}

func (p *users) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/users/%s", args.String(0)), Done: "Benutzer gelöscht."})
	return err
}

func (p *users) password(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.PasswordFor, p.PasswordName, p.PasswordForm = args.String(0), args.String(1), passwordForm{MustChange: true}
	return nil
}

// savePassword gets the typed password as its argument.
func (p *users) savePassword(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	password, _ := modules.Typed(args, 0)["password"].(string)
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: modules.Path("/api/users/%s/password", p.PasswordFor), Done: "Kennwort gesetzt.",
		Field: modules.Under("passwordForm."), Body: map[string]any{"password": password, "must_change_password": p.PasswordForm.MustChange}})
	if res != nil {
		p.PasswordFor = ""
	}
	return err
}
