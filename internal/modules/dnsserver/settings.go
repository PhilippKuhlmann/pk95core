package dnsserver

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// settings in sections. Each sends only its own keys, the app keeps the others, so what is typed in another
// section stays untouched.
type settings struct {
	modules.Page
	Loaded bool           `live:"loaded,locked"` // before that a section would be sent empty
	Failed string         `live:"loadError,locked"`
	Values map[string]any `live:"s"` // named like in the API; only what this version of the app knows
	Tested []tested       `live:"testResults,locked"`

	status *status
}

// tested is the answer of an upstream to a test.
type tested struct {
	Upstream string  `json:"upstream"`
	OK       bool    `json:"ok"`
	Took     float64 `json:"ms"`
	Error    string  `json:"error"`
}

// forward sends a domain and what is below it to a server of its own.
type forward struct {
	Domain   string `json:"domain"`
	Upstream string `json:"upstream"`
}

var sections = map[string]struct {
	keys []string
	done string
}{
	"upstreams":  {[]string{"upstreams", "fallback", "bootstrap", "encrypted_only", "upstream_mode", "upstream_timeout_ms", "dnssec"}, "Upstreams gespeichert."},
	"routing":    {[]string{"conditional", "private_ptr", "private_upstreams"}, "Weiterleitungen gespeichert."},
	"cache":      {[]string{"cache_enabled", "cache_size", "cache_min_ttl", "cache_max_ttl"}, "Cache-Einstellungen gespeichert."},
	"blocking":   {[]string{"blocking_mode", "blocking_ipv4", "blocking_ipv6", "blocked_ttl", "disable_ipv6"}, "Antworten gespeichert."},
	"access":     {[]string{"allowed_clients", "disallowed_clients", "ratelimit", "refuse_any"}, "Zugriff gespeichert."},
	"log":        {[]string{"querylog_enabled", "querylog_hours", "anonymize_ip", "stats_days"}, "Log und Statistik gespeichert."},
	"safesearch": {[]string{"safesearch"}, "SafeSearch gespeichert."},
	"lists":      {[]string{"lists_update_hours"}, "Aktualisierung der Listen gespeichert."},
}

var (
	// lists in the API, one entry on each line in the form
	textKeys = []string{"upstreams", "fallback", "bootstrap", "private_upstreams", "allowed_clients", "disallowed_clients"}

	numberKeys = []string{"upstream_timeout_ms", "cache_size", "cache_min_ttl", "cache_max_ttl", "blocked_ttl", "ratelimit", "querylog_hours", "stats_days", "lists_update_hours"}
	trimKeys   = []string{"blocking_ipv4", "blocking_ipv6", "blocking_mode", "upstream_mode"}

	upstreamModes = []ui.Option{{Value: "load_balance", Label: "Lastverteilung (schnellere Upstreams öfter)"}, {Value: "parallel", Label: "Parallel (alle fragen, schnellste Antwort gewinnt)"},
		{Value: "sequential", Label: "Der Reihe nach"}}

	blockingModes = []ui.Option{{Value: "null_ip", Label: "Null-Adresse (0.0.0.0 und ::)"}, {Value: "nxdomain", Label: "Domain existiert nicht (NXDOMAIN)"},
		{Value: "refused", Label: "Anfrage ablehnen (REFUSED)"}, {Value: "custom_ip", Label: "Eigene Adresse"}}
)

// ---- between form and API ----------------------------------------------------------------------

// text is a value of the form as text, "" when there is none.
func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	return fmt.Sprint(v)
}

func (p *settings) text(key string) string { return text(p.Values[key]) }

// forwards are the rows of the conditional forwarding.
func forwards(v any) []forward {
	rows, _ := v.([]any)
	out := []forward{}
	for _, row := range rows {
		f, _ := row.(map[string]any)
		out = append(out, forward{Domain: strings.TrimSpace(text(f["domain"])), Upstream: strings.TrimSpace(text(f["upstream"]))})
	}
	return out
}

func (p *settings) setForwards(list []forward) {
	rows := []any{}
	for _, f := range list {
		rows = append(rows, map[string]any{"domain": f.Domain, "upstream": f.Upstream})
	}
	p.Values["conditional"] = rows
}

// switches of SafeSearch
func switches(v any) map[string]bool {
	stored, _ := v.(map[string]any)
	out := map[string]bool{}
	for key, on := range stored {
		out[key], _ = on.(bool)
	}
	return out
}

// take puts settings of the app into the form, all of them without keys.
func (p *settings) take(stored map[string]any, keys ...string) {
	if p.Values == nil {
		p.Values = map[string]any{}
	}
	for key, v := range stored {
		if len(keys) > 0 && !slices.Contains(keys, key) {
			continue
		}
		switch {
		case slices.Contains(textKeys, key):
			entries := []string{}
			list, _ := v.([]any)
			for _, e := range list {
				entries = append(entries, text(e))
			}
			v = strings.Join(entries, "\n")
		case key == "safesearch":
			all := map[string]any{}
			for engine, on := range safeSearch(switches(v)) {
				all[engine] = on
			}
			v = all
		}
		p.Values[key] = v
	}
}

// body are these keys as the app wants them.
func (p *settings) body(keys []string) map[string]any {
	out := map[string]any{}
	for _, key := range keys {
		v, known := p.Values[key]
		switch {
		case key == "conditional":
			v = forwards(v)
		case key == "safesearch":
			v = switches(v)
		case !known:
			continue
		case slices.Contains(textKeys, key):
			v = lines(text(v))
		case slices.Contains(trimKeys, key):
			v = strings.TrimSpace(text(v))
		case slices.Contains(numberKeys, key):
			v = int64(0)
			if n := modules.Num(p.text(key)).Int(); n != nil {
				v = *n
			}
		}
		out[key] = v
	}
	return out
}

var rowOfForward = regexp.MustCompile(`^conditional\.\d+$`)

// field: "upstreams.2" → the text field, "safesearch.google" → its block, "conditional.1" → the domain of
// that row.
func settingsField(field string) string {
	base, _, _ := strings.Cut(field, ".")
	switch {
	case slices.Contains(textKeys, base) || base == "safesearch":
		field = base
	case rowOfForward.MatchString(field):
		field += ".domain"
	}
	return "s." + field
}

// ---- the page ----------------------------------------------------------------------------------

func (p *settings) Mount(c *live.Ctx) error { return p.retry(c, nil) }

func (p *settings) Render(c *live.Ctx) (templ.Component, error) {
	var st status
	if p.Load(c, "/api/status", nil, &st) == nil { // without it the form is enough
		p.status = &st
	}
	return settingsView(p), nil
}

func (p *settings) retry(c *live.Ctx, _ live.Args) error {
	if p.Loaded {
		return nil
	}
	var stored map[string]any
	if failed := p.Load(c, "/api/settings", nil, &stored); failed != nil {
		p.Failed = failed.Text
		return nil
	}
	p.take(stored)
	p.Loaded, p.Failed = true, ""
	return nil
}

func (p *settings) save(c *live.Ctx, args live.Args) error {
	section, ok := sections[args.String(0)]
	if !p.Loaded || !ok {
		return nil
	}
	for _, key := range section.keys {
		modules.Forget(c, "s."+key)
	}
	if slices.Contains(section.keys, "conditional") {
		// without the empty rows: the app counts the ones it gets
		p.setForwards(slices.DeleteFunc(forwards(p.Values["conditional"]), func(f forward) bool { return f == forward{} }))
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Body: p.body(section.keys), Done: section.done, Field: settingsField})
	if res == nil {
		return err
	}
	var stored map[string]any
	if err := res.JSON(&stored); err != nil {
		return err
	}
	p.take(stored, section.keys...)
	return nil
}

func (p *settings) addConditional(*live.Ctx, live.Args) error {
	if p.Loaded {
		p.setForwards(append(forwards(p.Values["conditional"]), forward{}))
	}
	return nil
}

func (p *settings) removeConditional(c *live.Ctx, args live.Args) error {
	rows := forwards(p.Values["conditional"])
	if i := int(args.Int(0)); p.Loaded && i >= 0 && i < len(rows) {
		p.setForwards(slices.Delete(rows, i, i+1))
		modules.Forget(c, "s.conditional") // the other rows move up, their errors do not
	}
	return nil
}

// test asks the upstreams as they are typed, saved or not.
func (p *settings) test(c *live.Ctx, _ live.Args) error {
	p.Tested = nil
	if !p.Loaded {
		return nil
	}
	modules.Forget(c, "s.upstreams", "s.fallback", "s.bootstrap")
	asked := []string{}
	for _, u := range slices.Concat(lines(p.text("upstreams")), lines(p.text("fallback"))) {
		if !slices.Contains(asked, u) && len(asked) < 20 {
			asked = append(asked, u)
		}
	}
	if len(asked) == 0 {
		c.Errors.Add("s.upstreams", "Bitte mindestens einen Upstream eintragen.")
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/upstreams/test", Body: map[string]any{"upstreams": asked, "bootstrap": lines(p.text("bootstrap"))}, Field: settingsField})
	if res == nil {
		return err
	}
	var answer struct {
		Results []tested `json:"results"`
	}
	err = res.JSON(&answer)
	p.Tested = answer.Results
	return err
}

func (p *settings) clearCache(c *live.Ctx, _ live.Args) error {
	_, err := remove(&p.Page, c, "/api/cache", "Cache geleert.")
	return err
}

func (p *settings) clearLog(c *live.Ctx, _ live.Args) error {
	_, err := remove(&p.Page, c, "/api/querylog", "Abfragelog geleert.")
	return err
}

func (p *settings) resetStats(c *live.Ctx, _ live.Args) error {
	_, err := remove(&p.Page, c, "/api/stats", "Statistik zurückgesetzt.")
	return err
}
