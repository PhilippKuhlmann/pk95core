package dnsserver

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// rules are the own rules as one text, and a check of what would happen to a domain. A save replaces the
// whole text, so nothing is saved before the stored rules were read.
type rules struct {
	modules.Page
	Loaded  bool          `live:"loaded,locked"`
	Failed  string        `live:"loadError,locked"`
	Text    string        `live:"text"`
	Count   int           `live:"ruleCount,locked"`
	Invalid []invalidRule `live:"invalid,locked"`
	Check   question      `live:"check"`
	Result  *verdict      `live:"result,locked"`
}

// invalidRule is a line the app keeps but ignores.
type invalidRule struct {
	Line  int    `json:"line"`
	Text  string `json:"text"`
	Error string `json:"error"`
}

type question struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Client string `json:"client"`
}

// verdict is what would happen to a query.
type verdict struct {
	Name       string `json:"name"`
	ClientIP   string `json:"client_ip"`
	ClientName string `json:"client_name"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	Rule       string `json:"rule"`
	List       string `json:"list_name"`
	Service    string `json:"service"`
	Answer     string `json:"answer"`
}

func (v *verdict) client() string {
	if v.ClientName == "" {
		return v.ClientIP
	}
	return v.ClientName + " (" + v.ClientIP + ")"
}

func (v *verdict) why() string {
	text := ui.LabelOf(reasons, v.Reason)
	for _, more := range []string{v.List, v.Service} {
		if more != "" {
			text += ": " + more
		}
	}
	return text
}

// syntax of a rule and what it means
var syntax = [][2]string{
	{"||example.org^", "Blockiert example.org und alle Subdomains"},
	{"example.org", "Blockiert genau example.org (auch |example.org^)"},
	{"*.example.org", "Blockiert alle Subdomains, nicht example.org selbst"},
	{"@@||example.org^", "Erlaubt example.org und alle Subdomains (@@ vor jeder Form erlaubt statt zu blockieren)"},
	{"||ads*.example.org^", "* steht für beliebige Zeichen im Namen"},
	{`/^ad[0-9]+\./`, "Regulärer Ausdruck (RE2) auf den Namen, mit @@ davor erlaubt er"},
	{"0.0.0.0 tracker.example", "Hosts-Schreibweise: blockiert genau diese Namen (auch 127.0.0.1, ::, ::1)"},
	{"192.168.1.5 nas.lan", "Hosts-Schreibweise mit anderer Adresse: antwortet mit dieser Adresse"},
	{"||example.org^$important", "Gilt auch gegen Erlaubnisregeln"},
	{"||example.org^$dnstype=AAAA|HTTPS", "Nur für diese Abfragetypen (~AAAA schließt einen Typ aus)"},
	{"! Kommentar", "Kommentar, ebenso # am Zeilenanfang und leere Zeilen"},
}

var queryTypes = ui.Plain("A", "AAAA", "CNAME", "HTTPS", "MX", "TXT", "PTR", "SRV")

func (p *rules) Mount(c *live.Ctx) error { return p.retry(c, nil) }

func (p *rules) Render(*live.Ctx) (templ.Component, error) { return rulesView(p), nil }

type storedRules struct {
	Text    string        `json:"text"`
	Count   int           `json:"rule_count"`
	Invalid []invalidRule `json:"invalid"`
}

func (p *rules) show(s storedRules) { p.Text, p.Count, p.Invalid = s.Text, s.Count, s.Invalid }

// retry reads the stored rules, once.
func (p *rules) retry(c *live.Ctx, _ live.Args) error {
	if p.Loaded {
		return nil
	}
	var stored storedRules
	if failed := p.Load(c, "/api/rules", nil, &stored); failed != nil {
		p.Failed = failed.Text
		return nil
	}
	p.show(stored)
	p.Loaded, p.Failed = true, ""
	return nil
}

func (p *rules) save(c *live.Ctx, _ live.Args) error {
	if !p.Loaded {
		return nil
	}
	c.ClearErrors("text")
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/rules", Body: map[string]any{"text": p.Text}, Field: modules.Under("")})
	if res == nil {
		return err
	}
	var stored storedRules
	if err := res.JSON(&stored); err != nil {
		return err
	}
	p.show(stored)
	done := "Gespeichert: " + plural(p.Count, "Regel", "Regeln") + " aktiv."
	if n := len(p.Invalid); n > 0 {
		done += " " + p.ignored() + "."
	}
	c.Notice("success", done)
	return nil
}

func (p *rules) ignored() string {
	return fmt.Sprint(plural(len(p.Invalid), "Zeile wird", "Zeilen werden"), " ignoriert")
}

func (p *rules) runCheck(c *live.Ctx, _ live.Args) error {
	modules.Forget(c, "check")
	p.Result = nil
	query := url.Values{}
	for key, v := range map[string]string{"name": p.Check.Name, "type": p.Check.Type, "client": p.Check.Client} {
		if v = strings.TrimSpace(v); v != "" {
			query.Set(key, v)
		}
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/check?" + query.Encode(), Field: modules.Under("check.")})
	if res == nil {
		return err
	}
	return res.JSON(&p.Result)
}
