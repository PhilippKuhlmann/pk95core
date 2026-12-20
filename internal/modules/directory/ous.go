package directory

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// ous is the tree of the domain with its organizational units.
type ous struct {
	page
	Editing   string `live:"editing,locked"` // "" = closed, "new" or the id of the unit
	Form      ouForm `live:"form"`
	Node      unit   `live:"node,locked"`     // as the app has it: only what changed is sent
	Deleting  string `live:"deleting,locked"` // the unit in the question whether to delete it
	Recursive bool   `live:"recursive"`       // with everything in it
	Asked     string `live:"inheritanceFor,locked"`

	applies inheritance
}

type ouForm struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	Parent           string `json:"parent_id"`
	BlockInheritance bool   `json:"block_inheritance"`
}

// inheritance are the group policies that count in a unit, the strongest first.
type inheritance struct {
	Blocked bool `json:"block_inheritance"`
	Items   []struct {
		Precedence int    `json:"precedence"`
		Name       string `json:"name"`
		From       string `json:"from_name"`
		Enforced   bool   `json:"enforced"`
	} `json:"items"`
}

func (p *ous) Render(c *live.Ctx) (templ.Component, error) {
	if p.readTree(c) && p.Asked != "" {
		p.Load(c, modules.Path("/api/ous/%s/gpo-inheritance", p.Asked), nil, &p.applies)
	}
	return ousView(p), nil
}

// unit is a node of the tree, nil when it is gone.
func (p *ous) unit(id string) *unit {
	if i := slices.IndexFunc(p.tree, func(u unit) bool { return u.ID == id }); i >= 0 {
		return &p.tree[i]
	}
	return nil
}

// place names a unit for a title.
func (p *ous) place(id string) string {
	if u := p.unit(id); u != nil {
		return cmp.Or(u.Path, u.Name)
	}
	return ""
}

// parents are the places a unit can be in: not itself and nothing below it.
func (p *ous) parents() []ui.Option {
	self := p.unit(p.Editing)
	if self == nil {
		return p.units()
	}
	return slices.DeleteFunc(p.units(), func(o ui.Option) bool {
		return o.Value == self.ID || strings.HasPrefix(p.unit(o.Value).Path+"/", self.Path+"/")
	})
}

// ---- form --------------------------------------------------------------------------------------

func (p *ous) create(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.Form, p.Node, p.Editing = ouForm{Parent: args.String(0)}, unit{}, newObject
	return nil
}

func (p *ous) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.readTree(c)
	u := p.unit(args.String(0))
	if u == nil {
		c.Notice("error", "Die Organisationseinheit gibt es nicht mehr.")
		return nil
	}
	p.Form, p.Node, p.Editing = ouForm{u.Name, u.Description, u.Parent, u.BlockInheritance}, *u, u.ID
	return nil
}

func (p *ous) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing, p.Deleting, p.Asked, p.Recursive = "", "", "", false
	return nil
}

// ouField is where the page shows an error of the app.
func ouField(field string) string {
	if field == "target_id" || strings.HasPrefix(field, "ids") {
		field = "parent_id"
	}
	return "form." + field
}

func (p *ous) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	name := strings.TrimSpace(p.Form.Name)
	switch p.Editing {
	case "":
		return nil
	case newObject:
		res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/ous", Field: ouField, Done: "Organisationseinheit " + name + " angelegt.",
			Body: map[string]any{"name": name, "parent_id": p.Form.Parent, "description": p.Form.Description}})
		if res != nil {
			p.Editing = ""
		}
		return err
	}
	body := map[string]any{}
	if !p.Node.Protected && name != p.Node.Name {
		body["name"] = name
	}
	if p.Form.Description != p.Node.Description {
		body["description"] = p.Form.Description
	}
	if p.Node.Type == "ou" && p.Form.BlockInheritance != p.Node.BlockInheritance {
		body["block_inheritance"] = p.Form.BlockInheritance
	}
	if len(body) > 0 {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/ous/%s", p.Editing), Body: body, Field: ouField}); res == nil {
			return err
		}
		// the move may fail: the next try must not send this again
		p.Node.Name, p.Node.Description, p.Node.BlockInheritance = name, p.Form.Description, p.Form.BlockInheritance
	}
	if !p.Node.Protected && p.Form.Parent != p.Node.Parent {
		if ok, err := p.move(c, p.Editing, p.Form.Parent, ouField); !ok {
			return err
		}
	}
	c.Notice("success", "Organisationseinheit gespeichert.")
	p.Editing = ""
	return nil
}

// ---- delete and inheritance --------------------------------------------------------------------

func (p *ous) confirmDelete(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	p.Recursive, p.Deleting = false, args.String(0)
	return nil
}

func (p *ous) delete(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Deleting == "" {
		return nil
	}
	client, err := p.Client(c)
	if err != nil {
		return err
	}
	res, err := client.Delete(c, modules.Path("/api/ous/%s", p.Deleting)+ui.When(p.Recursive, "?recursive=1", ""))
	switch {
	case err != nil:
		c.Notice("error", err.Error())
	case res.Status == http.StatusConflict && !p.Recursive:
		// not empty: the window offers to delete everything in it as well
		var said struct {
			Error string `json:"error"`
		}
		json.Unmarshal(res.Body, &said)
		c.Errors.Add("recursive", cmp.Or(said.Error, "Die Organisationseinheit ist nicht leer."))
	case !res.OK():
		c.Notice("error", modules.Refused(res))
	default:
		c.Notice("success", "Organisationseinheit gelöscht.")
		p.Deleting = ""
	}
	return nil
}

func (p *ous) inheritance(_ *live.Ctx, args live.Args) error {
	p.Asked = args.String(0)
	return nil
}
