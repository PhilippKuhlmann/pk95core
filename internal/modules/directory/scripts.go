package directory

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// logonScripts are the files in the NETLOGON share.
type logonScripts struct {
	page
	Editing string      `live:"editing,locked"` // "" = closed, "new" or the name of the file
	Form    logonScript `live:"form"`

	items []logonScript
	share string
}

type logonScript struct {
	Name      string `json:"name"`
	Content   string `json:"content"`
	Size      int64  `json:"size,omitempty"`
	ChangedAt int64  `json:"changed_at,omitempty"`
}

func (p *logonScripts) Render(c *live.Ctx) (templ.Component, error) {
	p.share = "NETLOGON"
	p.read(c, "/api/scripts", nil, &p.items)
	if !p.notReady {
		var domain struct {
			Realm string `json:"realm"`
		}
		if p.Load(c, "/api/domain", nil, &domain) == nil {
			p.share = `\\` + domain.Realm + `\NETLOGON`
		}
	}
	return scriptsView(p), nil
}

func (p *logonScripts) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Editing = logonScript{}, newObject
	return nil
}

func (p *logonScripts) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	name := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/scripts/%s", name)})
	if res == nil {
		return err
	}
	var s logonScript
	if err := res.JSON(&s); err != nil {
		return err
	}
	p.Form, p.Editing = logonScript{Name: s.Name, Content: s.Content}, name
	return nil
}

func (p *logonScripts) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing = ""
	return nil
}

var scriptName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (p *logonScripts) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	name := p.Editing
	switch name {
	case "":
		return nil
	case newObject:
		name = strings.TrimSpace(p.Form.Name)
		if name == "" {
			c.Errors.Add("form.name", "Gib einen Dateinamen an, etwa logon.bat.")
			return nil
		}
		if !scriptName.MatchString(name) {
			c.Errors.Add("form.name", "1 bis 64 Zeichen: Buchstaben, Ziffern, Punkt, Minus und Unterstrich.")
			return nil
		}
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/scripts/%s", name), Body: map[string]any{"content": p.Form.Content}, Done: name + " gespeichert."})
	if res != nil {
		p.Editing = ""
	}
	return err
}

func (p *logonScripts) delete(c *live.Ctx, args live.Args) error {
	name := args.String(0)
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/scripts/%s", name), Done: name + " gelöscht."})
	return err
}
