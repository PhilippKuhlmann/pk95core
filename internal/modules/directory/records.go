package directory

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// records are the DNS zones of the domain, answered by Samba. What the domain controller needs is read-only.
type records struct {
	page
	Zone    string     `live:"zone" url:"zone"` // the zone of the domain without
	Type    string     `live:"type" url:"type"`
	Search  string     `live:"q" url:"q"`
	Editing string     `live:"editing,locked"` // "" = closed, "new" or the id of the record
	Form    recordForm `live:"form"`

	zones   []zone
	current *zone
	items   []record
}

type zone struct {
	Name    string `json:"name"`
	Reverse bool   `json:"reverse"`
	System  bool   `json:"system"` // only Active Directory itself writes there
	Count   int64  `json:"record_count"`
}

type record struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	TTL      int64  `json:"ttl"`
	Priority int64  `json:"priority"`
	Weight   int64  `json:"weight"`
	Port     int64  `json:"port"`
	Dynamic  bool   `json:"dynamic"` // a computer registered it by itself
	System   bool   `json:"system"`
}

func (r *record) readOnly() bool { return r.System || r.Type == "NS" || r.Type == "SOA" }

// numbers are those beside the value.
func (r *record) numbers() []string {
	priority := "Priorität " + strconv.FormatInt(r.Priority, 10)
	switch r.Type {
	case "MX":
		return []string{priority}
	case "SRV":
		return []string{priority, "Gewicht " + strconv.FormatInt(r.Weight, 10), "Port " + strconv.FormatInt(r.Port, 10)}
	}
	return nil
}

// short is the value for a question.
func (r *record) short() string {
	if text := []rune(r.Value); len(text) > 60 {
		return strings.TrimRight(string(text[:60]), " ") + "..."
	}
	return r.Value
}

type recordForm struct {
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Value    string      `json:"value"`
	TTL      modules.Num `json:"ttl"`
	Priority modules.Num `json:"priority"`
	Weight   modules.Num `json:"weight"`
	Port     modules.Num `json:"port"`
	Dynamic  bool        `json:"dynamic"`
}

var recordTypes = []ui.Option{
	{Value: "A", Label: "A – IPv4-Adresse"},
	{Value: "AAAA", Label: "AAAA – IPv6-Adresse"},
	{Value: "CNAME", Label: "CNAME – Alias auf einen anderen Namen"},
	{Value: "MX", Label: "MX – Mailserver"},
	{Value: "TXT", Label: "TXT – Text"},
	{Value: "SRV", Label: "SRV – Dienst mit Port"},
	{Value: reverseRecord, Label: "PTR – Rückwärtsauflösung"},
}

const reverseRecord = "PTR"

// typeFilter are all types, also those that are only shown.
var typeFilter = func() (out []ui.Option) {
	for _, o := range recordTypes {
		out = append(out, ui.Option{Value: o.Value, Label: o.Value})
	}
	return append(out, ui.Option{Value: "NS", Label: "NS"}, ui.Option{Value: "SOA", Label: "SOA"})
}()

// types are those to choose from: PTR only belongs into a reverse zone.
func (p *records) types() []ui.Option {
	return slices.DeleteFunc(slices.Clone(recordTypes), func(o ui.Option) bool {
		return o.Value == reverseRecord && (p.current == nil || !p.current.Reverse)
	})
}

func (p *records) zoneOptions() []ui.Option {
	var out []ui.Option
	for _, z := range p.zones {
		out = append(out, ui.Option{Value: z.Name, Label: z.Name, Hint: format.Count(z.Count)})
	}
	return out
}

func (p *records) filtered() bool { return p.Type != "" || p.Search != "" }

func (p *records) resetFilters(*live.Ctx, live.Args) error {
	p.Type, p.Search = "", ""
	return nil
}

func (p *records) path() string { return modules.Path("/api/dns/zones/%s/records", p.Zone) }

func (p *records) Render(c *live.Ctx) (templ.Component, error) {
	if !p.read(c, "/api/dns/zones", nil, &p.zones) || len(p.zones) == 0 {
		return recordsView(p), nil
	}
	p.current = p.find(func(z *zone) bool { return z.Name == p.Zone })
	if p.current == nil {
		// the one of the domain, not _msdcs and no reverse zone
		p.current = cmp.Or(p.find(func(z *zone) bool { return !z.System && !z.Reverse }), &p.zones[0])
		p.Zone = p.current.Name
	}
	query := url.Values{}
	if p.Type != "" {
		query.Set("type", p.Type)
	}
	if search := strings.TrimSpace(p.Search); search != "" {
		query.Set("q", search)
	}
	p.read(c, p.path(), query, &p.items)
	return recordsView(p), nil
}

func (p *records) find(is func(*zone) bool) *zone {
	for i := range p.zones {
		if is(&p.zones[i]) {
			return &p.zones[i]
		}
	}
	return nil
}

// ---- form --------------------------------------------------------------------------------------

func (p *records) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Editing = recordForm{Type: "A", TTL: "900", Priority: "10", Weight: "0"}, newObject
	return nil
}

func (p *records) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	var list []record
	p.Load(c, p.path(), nil, &list)
	i := slices.IndexFunc(list, func(r record) bool { return r.ID == args.String(0) })
	if i < 0 {
		c.Notice("error", "Den Eintrag gibt es nicht mehr.")
		return nil
	}
	r := list[i]
	number := func(n int64) modules.Num { return modules.Num(strconv.FormatInt(n, 10)) }
	p.Form, p.Editing = recordForm{r.Name, r.Type, r.Value, number(r.TTL), number(r.Priority), number(r.Weight), number(r.Port), r.Dynamic}, r.ID
	return nil
}

func (p *records) cancel(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Editing = ""
	return nil
}

func (p *records) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.Editing == "" {
		return nil
	}
	f := &p.Form
	body := map[string]any{"name": strings.TrimSpace(f.Name), "type": f.Type, "value": strings.TrimSpace(f.Value), "ttl": f.TTL.Typed()}
	if f.Type == "MX" || f.Type == "SRV" {
		body["priority"] = f.Priority.Typed()
	}
	if f.Type == "SRV" {
		body["weight"], body["port"] = f.Weight.Typed(), f.Port.Typed()
	}
	r := modules.Request{Method: http.MethodPost, Path: p.path(), Body: body, Done: "Eintrag angelegt."}
	if p.Editing != newObject {
		r.Method, r.Path, r.Done = http.MethodPut, r.Path+modules.Path("/%s", p.Editing), "Eintrag gespeichert."
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

func (p *records) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: p.path() + modules.Path("/%s", args.String(0)), Done: "Eintrag gelöscht."})
	return err
}
