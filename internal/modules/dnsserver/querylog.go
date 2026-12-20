package dnsserver

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/country"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// queryLog is what was asked, newest first. The page keeps what it has loaded, "Mehr laden" adds to it; on
// request it follows the newest queries.
type queryLog struct {
	modules.Page
	Search string  `live:"search" url:"search"`
	Client string  `live:"client" url:"client"`
	Status string  `live:"status" url:"status" except:"all"`
	Auto   bool    `live:"auto,locked"`
	Rows   []query `live:"rows,locked"`
	Next   int64   `live:"nextBefore,locked"` // 0 = there is nothing older
	Failed string  `live:"loadError,locked"`

	own map[string]string // domains with a rule of their own: block or allow
}

// query is a row of the log.
type query struct {
	ID         int64    `json:"id"`
	At         int64    `json:"ts"`
	ClientIP   string   `json:"client_ip"`
	ClientName string   `json:"client_name"`
	Name       string   `json:"name"`
	Type       string   `json:"qtype"`
	Status     string   `json:"status"`
	Reason     string   `json:"reason"`
	Rule       string   `json:"rule"`
	List       string   `json:"list_name"`
	Service    string   `json:"service"`
	Upstream   string   `json:"upstream"`
	Code       string   `json:"rcode"`
	Answer     string   `json:"answer"`
	Took       *float64 `json:"elapsed_ms"`
	Cached     bool     `json:"cached"`
	Country    string   `json:"country"` // of the answer, since 1.2.0
}

const (
	allQueries  = "all"
	rowsPerPage = "50"
)

// queryFilters: "country" is what the country filter stopped, "blocked" includes it
var queryFilters = []ui.Option{{Value: allQueries, Label: "Alle Anfragen"}, {Value: "blocked", Label: "Blockiert"}, {Value: "country", Label: "Land blockiert"}, {Value: "allowed", Label: "Erlaubt"},
	{Value: "rewritten", Label: "Umgeschrieben"}, {Value: "failed", Label: "Fehlgeschlagen"}}

func (p *queryLog) filtered() bool { return p.Search != "" || p.Client != "" || p.Status != allQueries }

// why are the reasons of a status in one line.
func (q query) why() string {
	parts := []string{q.List, q.Service}
	if q.Reason != "" {
		parts = append([]string{ui.LabelOf(reasons, q.Reason)}, parts...)
	}
	if q.Status == "blocked_country" && q.Country != "" {
		parts = append(parts, country.Label(q.Country))
	}
	return strings.Join(slices.DeleteFunc(parts, func(v string) bool { return v == "" }), " · ")
}

// offer is the rule a row offers for its domain: "allow", "block" or none.
func (p *queryLog) offer(q query) string {
	own := p.own[q.Name]
	switch {
	case !quickable(q.Name) || own == "allow" && blocked(q.Status):
		return ""
	case blocked(q.Status) || own == "block":
		return "allow"
	}
	return "block"
}

const label = `[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?`

var (
	domainName = regexp.MustCompile(`^` + label + `(?:\.` + label + `)*$`)
	quickRule  = regexp.MustCompile(`^(@@)?\|\|([A-Za-z0-9._-]+)\^$`)
)

// quickable follows the check of the app: queries for the root and names with spaces get no button that
// could only fail.
func quickable(name string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	return len(name) <= 253 && domainName.MatchString(name)
}

// quickRules are the domains with a rule of the form the buttons write.
func quickRules(text string) map[string]string {
	out := map[string]string{}
	for line := range strings.Lines(text) {
		if m := quickRule.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			out[strings.ToLower(m[2])] = ui.When(m[1] == "", "block", "allow")
		}
	}
	return out
}

// ---- reading -----------------------------------------------------------------------------------

func (p *queryLog) Mount(c *live.Ctx) error {
	if !offers(queryFilters, p.Status) {
		p.Status = allQueries
	}
	return p.reload(c, nil)
}

func (p *queryLog) Updated(c *live.Ctx, path string) error {
	switch path {
	case "search", "client", "status":
		return p.reload(c, nil)
	}
	return nil
}

func (p *queryLog) Render(c *live.Ctx) (templ.Component, error) {
	var stored struct {
		Text string `json:"text"`
	}
	p.Load(c, "/api/rules", nil, &stored) // without them no row has a rule to remove
	p.own = quickRules(stored.Text)
	return logView(p), nil
}

// read gets the queries before one, 0 = the newest.
func (p *queryLog) read(c *live.Ctx, before int64) (rows []query, next int64, failed *modules.Failure) {
	filter := url.Values{"limit": {rowsPerPage}}
	for key, v := range map[string]string{"search": strings.TrimSpace(p.Search), "client": strings.TrimSpace(p.Client), "status": p.Status} {
		if v != "" && v != allQueries {
			filter.Set(key, v)
		}
	}
	if before > 0 {
		filter.Set("before", strconv.FormatInt(before, 10))
	}
	var found struct {
		Items []query `json:"items"`
		Next  int64   `json:"next_before"`
	}
	failed = p.Load(c, "/api/querylog", filter, &found)
	return found.Items, found.Next, failed
}

func (p *queryLog) reload(c *live.Ctx, _ live.Args) error {
	rows, next, failed := p.read(c, 0)
	p.Rows, p.Next, p.Failed = rows, next, ""
	if failed != nil {
		p.Rows, p.Next, p.Failed = nil, 0, failed.Text
	}
	return nil
}

func (p *queryLog) more(c *live.Ctx, _ live.Args) error {
	if p.Next <= 0 {
		return nil
	}
	rows, next, failed := p.read(c, p.Next)
	if failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	p.Auto = false // the first page alone would push the older ones away
	p.Rows, p.Next = append(p.Rows, rows...), next
	return nil
}

func (p *queryLog) toggleAuto(c *live.Ctx, _ live.Args) error {
	if p.Auto = !p.Auto; p.Auto {
		return p.reload(c, nil)
	}
	return nil
}

func (p *queryLog) filterClient(c *live.Ctx, args live.Args) error {
	p.Client = args.String(0)
	return p.reload(c, nil)
}

func (p *queryLog) resetFilters(c *live.Ctx, _ live.Args) error {
	p.Search, p.Client, p.Status = "", "", allQueries
	return p.reload(c, nil)
}

// ---- changing ----------------------------------------------------------------------------------

// quick writes or removes the own rule for exactly this domain.
func (p *queryLog) quick(c *live.Ctx, args live.Args) error {
	domain := args.String(0)
	done, ok := map[string]string{"block": domain + " wird blockiert.", "allow": domain + " ist erlaubt.", "remove": "Eigene Regel für " + domain + " entfernt."}[args.String(1)]
	if !ok {
		return nil
	}
	client, err := p.Page.Client(c)
	if err != nil {
		return err
	}
	res, err := client.Post(c, "/api/rules/quick", map[string]any{"domain": domain, "action": args.String(1)})
	switch {
	case err != nil:
		c.Notice("error", err.Error())
	case !res.OK():
		c.Notice("error", reasonOf(res))
	default:
		c.Notice("success", done)
	}
	return nil
}

// reasonOf is what an app says about a field, else its message: here is no field to show it at.
func reasonOf(res *apps.Response) string {
	var body struct {
		Fields map[string]any `json:"fields"`
	}
	json.Unmarshal(res.Body, &body) // without fields the message has to do
	for _, field := range slices.Sorted(maps.Keys(body.Fields)) {
		return cmp.Or(fmt.Sprint(body.Fields[field]), modules.Refused(res))
	}
	return modules.Refused(res)
}

func (p *queryLog) clear(c *live.Ctx, _ live.Args) error {
	gone, err := remove(&p.Page, c, "/api/querylog", "Abfragelog geleert.")
	if gone {
		p.Rows, p.Next = nil, 0
	}
	return err
}
