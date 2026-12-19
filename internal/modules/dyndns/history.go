package dyndns

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// history is every request to a provider and every new address, newest first. The page keeps what it has
// loaded, "Ältere laden" adds to it.
type history struct {
	page
	Kind   string   `live:"kind" url:"art"`
	Result string   `live:"result" url:"ergebnis"`
	Entry  string   `live:"entry" url:"eintrag"` // id, the list of entries links here with it
	Rows   []change `live:"rows,locked"`
	Next   int64    `live:"nextBefore,locked"` // 0 = there is nothing older
	Failed string   `live:"loadError,locked"`

	entries []entry
	list    providers
}

const rowsPerPage = "50"

var (
	kindFilters = []ui.Option{{Label: "Alle"}, {Value: "update", Label: "Aktualisierungen"}, {Value: "ip_change", Label: "IP-Wechsel"}, {Value: "detect_failed", Label: "Erkennung fehlgeschlagen"}}

	resultFilters = []ui.Option{{Label: "Alle Ergebnisse"}, {Value: "ok", Label: "Erfolgreich"}, {Value: "error", Label: "Fehler"}, {Value: "blocked", Label: "Angehalten"}}
)

func (p *history) filtered() bool { return p.Kind != "" || p.Result != "" || p.Entry != "" }

func (p *history) silent() *modules.Failure {
	if p.Failed == "" {
		return nil
	}
	return &modules.Failure{Text: p.Failed}
}

func (p *history) Mount(c *live.Ctx) error {
	if !offers(kindFilters, p.Kind) {
		p.Kind = ""
	}
	if !offers(resultFilters, p.Result) {
		p.Result = ""
	}
	if _, err := strconv.ParseUint(p.Entry, 10, 63); err != nil {
		p.Entry = ""
	}
	return p.reload(c, nil)
}

func (p *history) Updated(c *live.Ctx, path string) error {
	switch path {
	case "kind", "result", "entry":
		return p.reload(c, nil)
	}
	return nil
}

func (p *history) Render(c *live.Ctx) (templ.Component, error) {
	p.Load(c, "/api/entries", nil, &p.entries) // without them there is no choice
	p.list, _ = p.providers(c)
	return historyView(p), nil
}

// read gets the rows before one, 0 = the newest.
func (p *history) read(c *live.Ctx, before int64) (changes, *modules.Failure) {
	query := url.Values{"limit": {rowsPerPage}}
	for key, v := range map[string]string{"entry_id": p.Entry, "kind": p.Kind, "result": p.Result} {
		if v != "" {
			query.Set(key, v)
		}
	}
	if before > 0 {
		query.Set("before", strconv.FormatInt(before, 10))
	}
	var found changes
	failed := p.Load(c, "/api/history", query, &found)
	return found, failed
}

func (p *history) reload(c *live.Ctx, _ live.Args) error {
	found, failed := p.read(c, 0)
	p.Rows, p.Next, p.Failed = found.Items, found.Next, ""
	if failed != nil {
		p.Failed = failed.Text
	}
	return nil
}

func (p *history) more(c *live.Ctx, _ live.Args) error {
	if p.Next <= 0 {
		return nil
	}
	found, failed := p.read(c, p.Next)
	if failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	p.Rows, p.Next = append(p.Rows, found.Items...), found.Next
	return nil
}

func (p *history) resetFilters(c *live.Ctx, _ live.Args) error {
	p.Kind, p.Result, p.Entry = "", "", ""
	return p.reload(c, nil)
}

func (p *history) clear(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: "/api/history", Done: "Verlauf gelöscht."})
	if res != nil {
		p.Rows, p.Next = nil, 0
	}
	return err
}
