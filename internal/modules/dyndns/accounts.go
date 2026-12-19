package dyndns

import (
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// accounts are the credentials at the providers. The provider says which fields the form has; its secret
// ones are write-only.
type accounts struct {
	page
	Editing  string            `live:"editing,locked"` // "" = closed, "new" or the id of the account
	Form     accountForm       `live:"form"`
	Secrets  modules.Secrets   `live:"secrets,locked"`
	Original map[string]string `live:"original,locked"` // the stored config, to see whether it changed
	Tested   *accountTest      `live:"tested,locked"`

	failed *modules.Failure
	items  []account
	list   providers
}

type accountForm struct {
	Name     string         `json:"name"`
	Provider string         `json:"provider"`
	Config   map[string]any `json:"config"`
}

type account struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Provider string         `json:"provider"`
	Config   map[string]any `json:"config"`
	Secrets  map[string]struct {
		Set bool `json:"set"`
	} `json:"secrets"`
	State   string `json:"state"`
	Message string `json:"state_message"`
	Entries int    `json:"entries"`
}

// accountTest is the answer of a provider to the credentials.
type accountTest struct {
	Account string `json:"account"`
	OK      *bool  `json:"ok"` // nil = it cannot tell
	Message string `json:"message"`
}

func (t *accountTest) good() bool { return t.OK != nil && *t.OK }

// result is the state for the page and in words.
func (t *accountTest) result() (key, words string) {
	switch {
	case t.OK == nil:
		return "null", "nicht prüfbar"
	case *t.OK:
		return "true", "in Ordnung"
	}
	return "false", "abgelehnt"
}

// farewell is what the question before deleting says.
func (a account) farewell() string {
	text := "Das Konto „" + a.Name + "“ und seine Zugangsdaten werden gelöscht."
	if a.Entries > 0 {
		text += " Es wird noch von " + ui.When(a.Entries == 1, "einem Eintrag", fmt.Sprint(a.Entries, " Einträgen")) + " verwendet."
	}
	return text
}

func (p *accounts) Render(c *live.Ctx) (templ.Component, error) {
	var failed *modules.Failure
	p.failed = p.Load(c, "/api/accounts", nil, &p.items)
	if p.list, failed = p.providers(c); p.failed == nil {
		p.failed = failed
	}
	return accountsView(p), nil
}

// ---- form --------------------------------------------------------------------------------------

func (p *accounts) create(c *live.Ctx, _ live.Args) error {
	p.close(c)
	p.Form, p.Original, p.Editing = accountForm{}, nil, "new"
	if list, _ := p.providers(c); len(list) > 0 {
		p.Form.Provider, p.Form.Config = list[0].ID, list[0].Account.form(nil)
	}
	return nil
}

func (p *accounts) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.Int(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: fmt.Sprintf("/api/accounts/%d", id)})
	if res == nil {
		return err
	}
	var a account
	if err := res.JSON(&a); err != nil {
		return err
	}
	list, _ := p.providers(c)
	known := list.of(a.Provider).Account
	p.Form = accountForm{a.Name, a.Provider, known.form(a.Config)}
	p.Original, p.Secrets, p.Editing = known.texts(p.Form.Config), modules.Secrets{}, strconv.FormatInt(id, 10)
	for key, s := range a.Secrets {
		if s.Set {
			p.Secrets[key] = ui.SecretSet
		}
	}
	return nil
}

// Updated gives a new account the fields of the provider that was chosen.
func (p *accounts) Updated(c *live.Ctx, path string) error {
	if path == "form.provider" && p.Editing == "new" {
		list, _ := p.providers(c)
		p.Form.Config = list.of(p.Form.Provider).Account.form(nil)
		c.ClearErrors()
	}
	return nil
}

func (p *accounts) changeSecret(_ *live.Ctx, args live.Args) error {
	p.Secrets.Turn(args.String(0), ui.SecretOpen)
	return nil
}

func (p *accounts) clearSecret(_ *live.Ctx, args live.Args) error {
	p.Secrets.Turn(args.String(0), ui.SecretCleared)
	return nil
}

func (p *accounts) keepSecret(c *live.Ctx, args live.Args) error {
	p.Secrets.Turn(args.String(0), ui.SecretSet)
	c.ClearErrors("form.secrets." + args.String(0))
	return nil
}

func (p *accounts) close(c *live.Ctx) {
	p.Editing, p.Secrets = "", nil
	c.ClearErrors()
}

func (p *accounts) cancel(c *live.Ctx, _ live.Args) error {
	p.close(c)
	return nil
}

// save gets the typed secrets as its argument.
func (p *accounts) save(c *live.Ctx, args live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	list, _ := p.providers(c)
	known := list.of(p.Form.Provider).Account
	name, config, secrets := strings.TrimSpace(p.Form.Name), known.texts(p.Form.Config), map[string]any{}
	for _, f := range known.with(true) {
		if v, ok := p.Secrets.Body(f.Key, modules.Typed(args, 0)); ok && (v != nil || !f.Required) {
			secrets[f.Key] = v
		}
	}
	body := map[string]any{"name": name, "config": config, "secrets": secrets}
	r := modules.Request{Method: http.MethodPost, Path: "/api/accounts", Body: body, Done: "Konto „" + name + "“ angelegt."}
	if p.Editing == "new" {
		body["provider"] = p.Form.Provider
	} else {
		r.Method, r.Path, r.Done = http.MethodPut, modules.Path("/api/accounts/%s", p.Editing), "Konto „"+name+"“ gespeichert."
		if maps.Equal(config, p.Original) {
			delete(body, "config") // the app takes any config as new credentials and tries a rejected login again
		}
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.close(c)
	}
	return err
}

// ---- list --------------------------------------------------------------------------------------

// test checks the stored credentials of an account (id, name) without changing a name.
func (p *accounts) test(c *live.Ctx, args live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: fmt.Sprintf("/api/accounts/%d/test", args.Int(0))})
	if res == nil {
		return err
	}
	t := accountTest{}
	if err := res.JSON(&t); err != nil {
		return err
	}
	t.Account = args.String(1)
	p.Tested = &t
	return nil
}

func (p *accounts) closeTest(_ *live.Ctx, _ live.Args) error {
	p.Tested = nil
	return nil
}

func (p *accounts) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: fmt.Sprintf("/api/accounts/%d", args.Int(0)), Done: "Konto „" + args.String(1) + "“ gelöscht."})
	return err
}
