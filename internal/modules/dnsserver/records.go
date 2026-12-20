package dnsserver

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// records are the own names of the network. PK95 DNS answers for a whole zone by itself, for a record
// without a zone only for exactly its name; both come before the filter and stay while it is paused.
type records struct {
	modules.Page
	Zone        string     `live:"zone" url:"zone"` // "" = all, "0" = without a zone, or the id of one
	Type        string     `live:"type" url:"type"`
	Search      string     `live:"q" url:"q"`
	Editing     string     `live:"editing,locked"` // "" = closed, "new" or the id of the record
	Form        recordForm `live:"form"`
	ZoneEditing string     `live:"zoneEditing,locked"`
	ZoneForm    zoneForm   `live:"zoneForm"`

	failed   *modules.Failure
	zones    []zone
	rows     []record
	forwards []forward // nil: unknown
	adRule   *automation.Rule
	timeIDs  []int64
}

// recordData is what can be written of a record.
type recordData struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Value     string `json:"value"`
	TTL       int64  `json:"ttl"`
	Priority  int64  `json:"priority"`
	Weight    int64  `json:"weight"`
	Port      int64  `json:"port"`
	PTR       bool   `json:"ptr"`
	Enabled   bool   `json:"enabled"`
	ManagedBy string `json:"managed_by"`
}

type record struct {
	ID     int64 `json:"id"`
	ZoneID int64 `json:"zone_id"`
	recordData
}

type recordForm struct {
	Name      string      `json:"name"`
	Type      string      `json:"type"`
	Value     string      `json:"value"`
	TTL       modules.Num `json:"ttl"`
	Priority  modules.Num `json:"priority"`
	Weight    modules.Num `json:"weight"`
	Port      modules.Num `json:"port"`
	PTR       bool        `json:"ptr"`
	Enabled   bool        `json:"enabled"`
	ManagedBy string      `json:"managed_by"`
}

type zoneData struct {
	Name    string `json:"name"`
	TTL     int64  `json:"ttl"`
	Primary string `json:"primary_ns"`
	Enabled bool   `json:"enabled"`
}

type zone struct {
	ID int64 `json:"id"`
	zoneData
	Serial  int64 `json:"serial"`
	Records int64 `json:"record_count"`
}

type zoneForm struct {
	Name    string      `json:"name"`
	TTL     modules.Num `json:"ttl"`
	Primary string      `json:"primary_ns"`
	Enabled bool        `json:"enabled"`
}

const usualTTL = "300"

func newRecord(kind string) recordForm {
	return recordForm{Type: kind, TTL: usualTTL, Priority: "10", Weight: "0", Enabled: true}
}

// ---- words -------------------------------------------------------------------------------------

var recordTypes = []ui.Option{{Value: "A", Label: "A – IPv4-Adresse"}, {Value: "AAAA", Label: "AAAA – IPv6-Adresse"}, {Value: "CNAME", Label: "CNAME – Alias auf einen anderen Namen"},
	{Value: "MX", Label: "MX – Mailserver"}, {Value: "TXT", Label: "TXT – Text"}, {Value: "SRV", Label: "SRV – Dienst mit Port"}, {Value: "PTR", Label: "PTR – Rückwärtsauflösung"}}

// about is the value of a type: its help and an example.
var about = map[string][2]string{
	"A":     {"IPv4-Adresse, etwa 192.168.1.10.", "192.168.1.10"},
	"AAAA":  {"IPv6-Adresse, etwa fd00::10.", "fd00::10"},
	"CNAME": {"Der Name, auf den dieser Name zeigt, etwa nas.home.lan. Neben einem CNAME darf es für denselben Namen keinen anderen Eintrag geben.", "nas.home.lan"},
	"MX":    {"Hostname des Mailservers, etwa mail.home.lan (keine IP-Adresse).", "mail.home.lan"},
	"TXT":   {"Beliebiger Text, höchstens 4000 Zeichen, etwa für SPF oder Verifizierungen.", "v=spf1 mx -all"},
	"SRV":   {"Hostname des Servers, der den Dienst anbietet (keine IP-Adresse).", "ldap.home.lan"},
	"PTR":   {"Der Hostname, den die Rückwärtsauflösung liefern soll.", "nas.home.lan"},
}

// aboutName is help and example for the name of a record.
func aboutName(kind string) (help, example string) {
	switch kind {
	case "SRV":
		return "Dienst, Protokoll und Domain, etwa _ldap._tcp.home.lan.", "_ldap._tcp.home.lan"
	case "PTR":
		return "Rückwärts-Name, etwa 10.1.168.192.in-addr.arpa. Für A/AAAA-Einträge geht das einfacher mit „Rückwärtsauflösung“.", "10.1.168.192.in-addr.arpa"
	}
	return "Voller Hostname wie nas.home.lan oder *.home.lan für alle Namen darunter. Liegt der Name in einer Zone, gehört der Eintrag zu ihr.", "nas.home.lan"
}

// privateSuffixes are names the public DNS never has (RFC 6761, 6762, 8375 and usual ones in a LAN).
var privateSuffixes = []string{"lan", "home", "internal", "local", "localdomain", "home.arpa", "test", "example", "invalid", "intranet", "corp", "private", "in-addr.arpa", "ip6.arpa"}

func zoneName(v string) string { return strings.TrimRight(strings.ToLower(strings.TrimSpace(v)), ".") }

// publicZone says that a zone hides names of the public DNS from the network.
func publicZone(name string) bool {
	name = zoneName(name)
	return name != "" && !slices.ContainsFunc(privateSuffixes, func(suffix string) bool { return name == suffix || strings.HasSuffix(name, "."+suffix) })
}

func (p *records) filtered() bool { return len(p.query()) > 0 }

func (p *records) zoneLabel(id int64) string {
	if id == 0 {
		return "Einzeleintrag"
	}
	for _, z := range p.zones {
		if z.ID == id {
			return z.Name
		}
	}
	return fmt.Sprint("#", id)
}

func (p *records) zoneOptions() []ui.Option {
	out := []ui.Option{{Value: "0", Label: "Einzeleinträge"}}
	for _, z := range p.zones {
		out = append(out, ui.Option{Value: strconv.FormatInt(z.ID, 10), Label: z.Name})
	}
	return out
}

// origin says who keeps a record: "" = the user, "core", or "time" = Core for PK95 Time.
func (p *records) origin(id int64, managedBy string) string {
	switch {
	case managedBy != "core":
		return ""
	case slices.Contains(p.timeIDs, id):
		return "time"
	}
	return "core"
}

func (p *records) formOrigin() string {
	id, _ := strconv.ParseInt(p.Editing, 10, 64) // a new one has none
	return p.origin(id, p.Form.ManagedBy)
}

func (r record) chips() []string {
	switch r.Type {
	case "MX":
		return []string{fmt.Sprint("Priorität ", r.Priority)}
	case "SRV":
		return []string{fmt.Sprint("Priorität ", r.Priority), fmt.Sprint("Gewicht ", r.Weight), fmt.Sprint("Port ", r.Port)}
	}
	return nil
}

func short(v string, most int) string {
	if r := []rune(v); len(r) > most {
		return strings.TrimRight(string(r[:most]), " ") + "..."
	}
	return v
}

// askDelete is the question before a record goes.
func (p *records) askDelete(r record) ui.Q {
	q := ui.Q{Title: "Eintrag von Core löschen?", Button: "Löschen", OK: fmt.Sprintf("$wire.delete(%d)", r.ID)}
	name := r.Name + " (" + r.Type
	switch p.origin(r.ID, r.ManagedBy) {
	case "time":
		q.Text = name + ") pflegt PK95 Core für PK95 Time. Core legt ihn beim nächsten Abgleich wieder an. Dauerhaft abschalten lässt sich das unter Automatik."
	case "core":
		q.Text = name + ") hat PK95 Core für eine ausgerollte App angelegt. Core kann ihn wieder anlegen, etwa beim DNS-Abgleich nach einer neuen LAN-IP. Dauerhaft abschalten lässt sich das unter Automatik."
	default:
		q.Title, q.Text = "Eintrag löschen?", name+" → "+short(r.Value, 60)+") wird gelöscht."
	}
	return q
}

func askDeleteZone(z zone) ui.Q {
	gone := ""
	if z.Records > 0 {
		gone = " und " + ui.When(z.Records == 1, "ihr Eintrag", "ihre "+format.Count(z.Records)+" Einträge")
	}
	return ui.Q{Title: "Zone entfernen?", Text: "Die Zone " + z.Name + gone + " werden gelöscht.", Button: "Entfernen", OK: fmt.Sprintf("$wire.deleteZone(%d)", z.ID)}
}

// ---- reading -----------------------------------------------------------------------------------

func (p *records) Mount(*live.Ctx) error {
	if !offers(recordTypes, p.Type) {
		p.Type = ""
	}
	if _, err := strconv.ParseUint(p.Zone, 10, 63); err != nil {
		p.Zone = ""
	}
	return nil
}

func (p *records) Render(c *live.Ctx) (templ.Component, error) {
	p.failed = p.Load(c, "/api/zones", nil, &p.zones)
	if failed := p.Load(c, "/api/records", p.query(), &p.rows); p.failed == nil {
		p.failed = failed
	}
	var stored struct {
		Conditional []forward `json:"conditional"`
	}
	if p.Load(c, "/api/settings", nil, &stored) == nil { // without them only the list of forwards is missing
		p.forwards = append([]forward{}, stored.Conditional...)
	}
	if len(p.forwards) > 0 {
		p.adRule = p.Automation.ADRule(c)
	}
	var err error
	p.timeIDs, err = p.Automation.TimeRecordIDs(c)
	return recordsView(p), err
}

func (p *records) query() url.Values {
	out := url.Values{}
	if p.Zone != "" {
		out.Set("zone_id", p.Zone)
	}
	if offers(recordTypes, p.Type) {
		out.Set("type", p.Type)
	}
	if q := strings.TrimSpace(p.Search); q != "" {
		out.Set("q", q)
	}
	return out
}

// find reads a record: first among the ones shown, then among all. nil with a message when it is gone.
func (p *records) find(c *live.Ctx, id int64) *record {
	for _, query := range []url.Values{p.query(), nil} {
		var list []record
		if failed := p.Load(c, "/api/records", query, &list); failed != nil {
			c.Notice("error", failed.Text)
			return nil
		}
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
		if len(query) == 0 {
			break
		}
	}
	c.Notice("error", "Den Eintrag gibt es nicht mehr.")
	return nil
}

func (p *records) findZone(c *live.Ctx, id int64) *zone {
	var list []zone
	if failed := p.Load(c, "/api/zones", nil, &list); failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	c.Notice("error", "Die Zone gibt es nicht mehr.")
	return nil
}

func (p *records) resetFilters(*live.Ctx, live.Args) error {
	p.Zone, p.Type, p.Search = "", "", ""
	return nil
}

func (p *records) showZone(_ *live.Ctx, args live.Args) error { p.Zone = args.String(0); return nil }

func (p *records) cancel(*live.Ctx, live.Args) error { p.Editing, p.ZoneEditing = "", ""; return nil }

// ---- records -----------------------------------------------------------------------------------

func recordPath(id int64) string { return "/api/records/" + strconv.FormatInt(id, 10) }

func (p *records) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form = newRecord(ui.When(offers(recordTypes, p.Type), p.Type, "A"))
	p.Editing, p.ZoneEditing = newEntry, ""
	return nil
}

func (p *records) edit(c *live.Ctx, args live.Args) error {
	r := p.find(c, args.Int(0))
	if r == nil {
		return nil
	}
	c.ClearErrors()
	num := func(n int64) modules.Num { return modules.Num(strconv.FormatInt(n, 10)) }
	p.Form = recordForm{Name: r.Name, Type: r.Type, Value: r.Value, TTL: num(r.TTL), Priority: num(r.Priority), Weight: num(r.Weight), PTR: r.PTR, Enabled: r.Enabled, ManagedBy: r.ManagedBy}
	if r.Type == "SRV" {
		p.Form.Port = num(r.Port)
	}
	p.Editing, p.ZoneEditing = strconv.FormatInt(r.ID, 10), ""
	return nil
}

// whole reads a field with a whole number, an empty one counts as usual.
func whole(c *live.Ctx, field string, v modules.Num, usual string) int64 {
	text := strings.TrimSpace(string(v))
	if text == "" {
		text = usual
	}
	n, err := strconv.ParseUint(text, 10, 53)
	if err != nil {
		c.Errors.Add(field, "Bitte eine ganze Zahl angeben.")
	}
	return int64(n)
}

// data is the form as the app wants it, only with the fields of the type.
func (f recordForm) data(c *live.Ctx) recordData {
	out := recordData{Name: strings.ToLower(strings.TrimSpace(f.Name)), Type: f.Type, Value: strings.TrimSpace(f.Value), TTL: whole(c, "form.ttl", f.TTL, usualTTL), Enabled: f.Enabled, ManagedBy: f.ManagedBy}
	if !offers(recordTypes, out.Type) {
		out.Type = "A"
	}
	switch out.Type {
	case "A", "AAAA":
		out.PTR = f.PTR
	case "TXT":
		out.Value = strings.Trim(f.Value, "\r\n") // spaces may belong to it
	case "MX", "SRV":
		out.Priority = whole(c, "form.priority", f.Priority, "0")
	}
	if out.Type == "SRV" {
		out.Weight, out.Port = whole(c, "form.weight", f.Weight, "0"), whole(c, "form.port", f.Port, "")
	}
	return out
}

func (p *records) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	body := p.Form.data(c)
	if len(c.Errors) > 0 {
		return nil
	}
	r := modules.Request{Method: http.MethodPost, Path: "/api/records", Body: body, Done: "Gespeichert."}
	if p.Editing != newEntry {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/records/%s", p.Editing)
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

func (p *records) toggle(c *live.Ctx, args live.Args) error {
	r := p.find(c, args.Int(0))
	if r == nil {
		return nil
	}
	body := r.recordData
	body.Enabled = !body.Enabled
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: recordPath(r.ID), Body: body})
	return err
}

func (p *records) delete(c *live.Ctx, args live.Args) error {
	gone, err := remove(&p.Page, c, recordPath(args.Int(0)), "Eintrag gelöscht.")
	if gone && p.Editing == strconv.FormatInt(args.Int(0), 10) {
		p.Editing = ""
	}
	return err
}

// ---- zones -------------------------------------------------------------------------------------

func zonePath(id int64) string { return "/api/zones/" + strconv.FormatInt(id, 10) }

func (p *records) createZone(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.ZoneForm = zoneForm{TTL: usualTTL, Enabled: true}
	p.ZoneEditing, p.Editing = newEntry, ""
	return nil
}

func (p *records) editZone(c *live.Ctx, args live.Args) error {
	z := p.findZone(c, args.Int(0))
	if z == nil {
		return nil
	}
	c.ClearErrors()
	p.ZoneForm = zoneForm{Name: z.Name, TTL: modules.Num(strconv.FormatInt(z.TTL, 10)), Primary: z.Primary, Enabled: z.Enabled}
	p.ZoneEditing, p.Editing = strconv.FormatInt(z.ID, 10), ""
	return nil
}

func (p *records) saveZone(c *live.Ctx, _ live.Args) error {
	if p.ZoneEditing == "" {
		return nil
	}
	c.ClearErrors()
	f := p.ZoneForm
	body := zoneData{Name: zoneName(f.Name), TTL: whole(c, "zoneForm.ttl", f.TTL, usualTTL), Primary: zoneName(f.Primary), Enabled: f.Enabled}
	if len(c.Errors) > 0 {
		return nil
	}
	r := modules.Request{Method: http.MethodPost, Path: "/api/zones", Body: body, Field: modules.Under("zoneForm.")}
	if p.ZoneEditing != newEntry {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/zones/%s", p.ZoneEditing)
	}
	res, err := p.Send(c, r)
	if res == nil {
		return err
	}
	done := "Gespeichert."
	var stored zone
	if p.ZoneEditing == newEntry && res.JSON(&stored) == nil && stored.Records > 0 {
		done = "Zone angelegt. " + plural(int(stored.Records), "vorhandener Eintrag gehört", "vorhandene Einträge gehören") + " jetzt zu ihr."
	}
	c.Notice("success", done)
	p.ZoneEditing = ""
	return nil
}

func (p *records) toggleZone(c *live.Ctx, args live.Args) error {
	z := p.findZone(c, args.Int(0))
	if z == nil {
		return nil
	}
	body := z.zoneData
	body.Enabled = !body.Enabled
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: zonePath(z.ID), Body: body, Field: modules.Under("zoneForm.")})
	return err
}

func (p *records) deleteZone(c *live.Ctx, args live.Args) error {
	id := strconv.FormatInt(args.Int(0), 10)
	gone, err := remove(&p.Page, c, zonePath(args.Int(0)), "Zone entfernt.")
	if gone && p.Zone == id {
		p.Zone = ""
	}
	if gone && p.ZoneEditing == id {
		p.ZoneEditing = ""
	}
	return err
}
