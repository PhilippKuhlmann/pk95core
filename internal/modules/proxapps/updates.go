package proxapps

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// updates are the pending updates of the containers and when ProxApps installs them by itself.
type updates struct {
	page
	Form      updateForm `live:"form"`
	Loaded    bool       `live:"loaded,locked"`
	PollUntil int64      `live:"pollUntil,locked"` // the result of a check comes within this time (Unix)

	list struct {
		Deployments []managed `json:"deployments"`
		Active      bool      `json:"active"`
		Pending     int       `json:"pending"`
		Timezone    string    `json:"timezone"`
	}
}

type managed struct {
	deployment
	Last *run `json:"last_run"`
}

type updateForm struct {
	Enabled  bool        `json:"auto_update_enabled"`
	Time     string      `json:"auto_update_time"`
	Snapshot bool        `json:"snapshot_before_update"`
	Rollback bool        `json:"auto_rollback"`
	Keep     modules.Num `json:"keep_snapshots"`
}

func (p *updates) Render(c *live.Ctx) (templ.Component, error) {
	if !p.load(c) {
		return unreachable(&p.page), nil
	}
	return updatesView(p), nil
}

func (p *updates) load(ctx context.Context) bool {
	if !p.read(ctx, "/api/updates", nil, &p.list) {
		return false
	}
	if !p.Loaded {
		p.Loaded = p.read(ctx, "/api/settings", nil, &p.Form)
	}
	return p.Loaded
}

func (p *updates) polls() bool { return p.list.Active || p.PollUntil > p.Now().Unix() }

func (p *updates) Updated(c *live.Ctx, field string) error {
	modules.Forget(c, field)
	return nil
}

func (p *updates) expect(d time.Duration) { p.PollUntil = p.Now().Add(d).Unix() }

func (p *updates) checkAll(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/updates/check", Done: "Prüfung gestartet – die Ergebnisse erscheinen gleich."})
	if res != nil {
		p.expect(3 * time.Minute)
	}
	return err
}

func (p *updates) checkOne(c *live.Ctx, args live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: path("/api/deployments/%s/check", args.Int(0))})
	if res != nil {
		p.expect(2 * time.Minute)
	}
	return err
}

func (p *updates) update(c *live.Ctx, args live.Args) error {
	id, name := args.Int(0), "den Container"
	if p.load(c) {
		for _, d := range p.list.Deployments {
			if d.ID == id {
				name = d.Hostname
			}
		}
	}
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: path("/api/deployments/%s/update", id), Done: "Update für " + name + " eingeplant."})
	return err
}

func (p *updates) updateAll(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/updates"})
	if res == nil || err != nil {
		return err
	}
	var answer struct {
		Queued int `json:"queued"`
	}
	if err := res.JSON(&answer); err != nil {
		return err
	}
	if answer.Queued == 0 {
		c.Notice("error", "Keine Container mit ausstehenden Updates gefunden – bitte zuerst prüfen.")
	} else {
		c.Notice("success", fmt.Sprintf("%d Update(s) eingeplant.", answer.Queued))
	}
	return nil
}

func (p *updates) saveSettings(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	f := p.Form
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Done: "Update-Einstellungen gespeichert.", Body: map[string]any{
		"auto_update_enabled": f.Enabled, "auto_update_time": f.Time, "snapshot_before_update": f.Snapshot, "auto_rollback": f.Rollback, "keep_snapshots": f.Keep.Typed(),
	}})
	return err
}
