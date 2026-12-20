package webproxy

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// settings of the panel. Its password and its messages are the business of Core.
type settings struct {
	modules.Page
	Email     string      `live:"acmeEmail"`
	Retention modules.Num `live:"retentionDays"`
	Trusted   string      `live:"trustedProxies"`
	Action    string      `live:"defaultAction"`
	HTML      string      `live:"defaultHtml"`
	Redirect  string      `live:"defaultRedirect"`
	LoadError string      `live:"loadError,locked"`

	status *panelStatus
}

type panelSettings struct {
	Email     string      `json:"acme_email"`
	Retention modules.Num `json:"retention_days"`
	Trusted   []string    `json:"trusted_proxies"`
	Action    string      `json:"default_action"`
	HTML      string      `json:"default_html"`
	Redirect  string      `json:"default_redirect"`
}

type panelStatus struct {
	Caddy  bool    `json:"caddy_ok"`
	GeoIP  bool    `json:"geoip"`
	Rows   int64   `json:"rows"`
	Oldest int64   `json:"oldest_ts"`
	Size   float64 `json:"db_bytes"`
}

// what strangers get, who ask for a name nobody set up
var defaultActions = []ui.Option{{Value: "404", Label: "Fehlerseite 404"}, {Value: "page", Label: "Eigene Seite"}, {Value: "redirect", Label: "Weiterleiten"}, {Value: "drop", Label: "Verbindung schließen"}}

func (p *settings) Mount(c *live.Ctx) error {
	var v panelSettings
	if f := p.Load(c, "/api/settings", nil, &v); f != nil {
		p.LoadError = f.Text
		return nil
	}
	p.show(v)
	return nil
}

func (p *settings) show(v panelSettings) {
	p.Email, p.Retention, p.Trusted = v.Email, v.Retention, strings.Join(v.Trusted, "\n")
	p.Action, p.HTML, p.Redirect = v.Action, v.HTML, v.Redirect
}

func (p *settings) Render(c *live.Ctx) (templ.Component, error) {
	if p.Load(c, "/api/status", nil, &p.status) != nil {
		p.status = nil
	}
	return settingsView(p), nil
}

func (p *settings) saveGeneral(c *live.Ctx, _ live.Args) error {
	days := int64(0) // the panel says what is wrong
	if n := p.Retention.Int(); n != nil {
		days = *n
	}
	return p.put(c, "Einstellungen gespeichert.", map[string]any{"acme_email": p.Email, "retention_days": days, "trusted_proxies": lines(p.Trusted)})
}

func (p *settings) saveDefault(c *live.Ctx, _ live.Args) error {
	return p.put(c, "Standardseite gespeichert und in Caddy übernommen.", map[string]any{"default_action": p.Action, "default_html": p.HTML, "default_redirect": p.Redirect})
}

// put changes some of the settings. The panel takes them only as a whole, so the others come from it first.
func (p *settings) put(c *live.Ctx, done string, changes map[string]any) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/settings"})
	if res == nil {
		return err
	}
	all := map[string]json.RawMessage{}
	if err := res.JSON(&all); err != nil {
		return err
	}
	body := map[string]any{}
	for key, value := range all {
		body[key] = value
	}
	maps.Copy(body, changes)
	if res, err = p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Body: body, Done: done}); res == nil {
		return err
	}
	var v panelSettings
	if err := res.JSON(&v); err != nil {
		return err
	}
	p.show(v)
	return nil
}
