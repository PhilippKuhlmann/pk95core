package directory

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// computers are the machines that joined the domain.
type computers struct {
	page
	Search  string       `live:"q" url:"q"`
	OU      string       `live:"ou" url:"ou"`
	Editing string       `live:"editing,locked"` // "" = closed, or the id of the computer
	Form    computerForm `live:"form"`
	Details computer     `live:"details,locked"` // as the app has it: only what changed is sent

	items []computer
	total int
}

type computer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DNSName     string `json:"dns_hostname"`
	OS          string `json:"os"`
	OSVersion   string `json:"os_version"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	DC          bool   `json:"is_dc"` // the app keeps it enabled and where it is
	OU          string `json:"ou_id"`
	OUPath      string `json:"ou_path"`
	LastLogon   int64  `json:"last_logon"`
	CreatedAt   int64  `json:"created_at"`
	SID         string `json:"sid"`
	DN          string `json:"dn"`
	Groups      []ref  `json:"groups"`
}

type computerForm struct {
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	OU          string `json:"ou_id"`
}

func (p *computers) filtered() bool { return p.Search != "" || p.OU != "" }

func (p *computers) resetFilters(*live.Ctx, live.Args) error {
	p.Search, p.OU = "", ""
	return nil
}

func (p *computers) Render(c *live.Ctx) (templ.Component, error) {
	p.readTree(c)
	if p.notReady {
		return computersView(p), nil
	}
	query := url.Values{}
	if search := strings.TrimSpace(p.Search); search != "" {
		query.Set("search", search)
	}
	if p.OU != "" {
		query.Set("ou_id", p.OU)
		query.Set("recursive", "1")
	}
	var list struct {
		Items []computer `json:"items"`
		Total int        `json:"total"`
	}
	p.read(c, "/api/computers", query, &list)
	p.items, p.total = list.Items, list.Total
	return computersView(p), nil
}

func (p *computers) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.String(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/computers/%s", id)})
	if res == nil {
		return err
	}
	var d computer
	if err := res.JSON(&d); err != nil {
		return err
	}
	p.Form, p.Details, p.Editing = computerForm{d.Description, d.Enabled, d.OU}, d, id
	return nil
}

func (p *computers) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing = ""
	return nil
}

// computerField is where the page shows an error of the app.
func computerField(field string) string {
	if field == "target_id" || strings.HasPrefix(field, "ids") {
		field = "ou_id"
	}
	return "form." + field
}

func (p *computers) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Editing == "" {
		return nil
	}
	if body := changed(p.Form, p.Details, "description", "enabled"); len(body) > 0 {
		if res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/computers/%s", p.Editing), Body: body, Field: computerField}); res == nil {
			return err
		}
		// the move may fail: the next try must not send this again
		p.Details.Description, p.Details.Enabled = p.Form.Description, p.Form.Enabled
	}
	if p.Form.OU != p.Details.OU {
		if ok, err := p.move(c, p.Editing, p.Form.OU, computerField); !ok {
			return err
		}
	}
	c.Notice("success", "Computer gespeichert.")
	p.Editing = ""
	return nil
}

func (p *computers) toggle(c *live.Ctx, args live.Args) error {
	enabled := args.Bool(1)
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/computers/%s", args.String(0)),
		Body: map[string]any{"enabled": !enabled}, Done: ui.When(enabled, "Computer deaktiviert.", "Computer aktiviert.")})
	return err
}

func (p *computers) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/computers/%s", args.String(0)), Done: "Computer entfernt."})
	return err
}
