package webproxy

import (
	"net/http"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// errorPages are what visitors see when Caddy itself reports an error.
type errorPages struct {
	modules.Page
	Enabled   bool                 `live:"enabled"`
	Pages     map[string]errorPage `live:"pages"`
	Defaults  map[string]errorPage `live:"defaults,locked"`
	Preview   string               `live:"previewOf,locked"` // the group that is shown, "" = none
	HTML      string               `live:"previewHtml,locked"`
	LoadError string               `live:"loadError,locked"`
}

type errorPage struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	HTML  string `json:"html"`
}

type errorConfig struct {
	Enabled bool                 `json:"enabled"`
	Pages   map[string]errorPage `json:"pages"`
}

type errorGroup struct{ key, label, hint string }

var errorGroups = []errorGroup{
	{"unavailable", "Dienst nicht erreichbar", "502, 503 und 504: Das Ziel ist ausgefallen oder antwortet nicht. Die Seite lädt sich alle 30 Sekunden neu."},
	{"forbidden", "Kein Zugriff", "401 und 403: Die Zugriffsliste des Hosts lässt die Adresse nicht zu."},
	{"not_found", "Nicht gefunden", "404: 404-Hosts und, wenn als Standardseite „Fehlerseite 404“ gewählt ist, unbekannte Domains."},
	{"other", "Sonstige Fehler", "Alle anderen Fehler, die Caddy selbst erzeugt."},
	{"maintenance", "Wartung", "Für Hosts im Wartungsmodus, auch wenn eigene Fehlerseiten ausgeschaltet sind. Pro Host lässt sich ein eigener Text festlegen."},
}

func isErrorGroup(key string) bool {
	for _, g := range errorGroups {
		if g.key == key {
			return true
		}
	}
	return false
}

func (p *errorPages) Mount(c *live.Ctx) error {
	var d struct {
		Defaults map[string]errorPage `json:"defaults"`
		Config   errorConfig          `json:"config"`
	}
	if f := p.Load(c, "/api/error-pages", nil, &d); f != nil {
		p.LoadError = f.Text
		return nil
	}
	p.Defaults = d.Defaults
	p.show(d.Config)
	return nil
}

func (p *errorPages) show(config errorConfig) {
	p.Enabled, p.Pages = config.Enabled, map[string]errorPage{}
	for _, g := range errorGroups {
		p.Pages[g.key] = config.Pages[g.key]
	}
}

func (p *errorPages) Render(*live.Ctx) (templ.Component, error) { return errorPagesView(p), nil }

func (p *errorPages) resetGroup(_ *live.Ctx, args live.Args) error {
	key := args.String(0)
	if d, ok := p.Defaults[key]; ok && isErrorGroup(key) {
		p.Pages[key] = errorPage{Title: d.Title, Text: d.Text}
	}
	return nil
}

func (p *errorPages) save(c *live.Ctx, _ live.Args) error {
	if p.LoadError != "" {
		c.Notice("error", p.LoadError) // an empty form would replace the pages of the panel
		return nil
	}
	pages := map[string]errorPage{}
	for _, g := range errorGroups {
		pages[g.key] = p.Pages[g.key]
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/error-pages", Body: errorConfig{p.Enabled, pages}, Done: "Gespeichert und in Caddy übernommen."})
	if res == nil {
		return err
	}
	var config errorConfig
	if err := res.JSON(&config); err != nil {
		return err
	}
	p.show(config)
	return nil
}

// preview shows a page as the panel has it. Its scripts must not run inside Core: see the iframe.
func (p *errorPages) preview(c *live.Ctx, args live.Args) error {
	key := args.String(0)
	if !isErrorGroup(key) {
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/error-pages/preview/%s", key)})
	if res != nil {
		p.Preview, p.HTML = key, string(res.Body)
	}
	return err
}

func (p *errorPages) closePreview(*live.Ctx, live.Args) error {
	p.Preview, p.HTML = "", ""
	return nil
}
