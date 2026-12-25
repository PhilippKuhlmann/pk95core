package webproxy

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/country"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/store"
	"pk95core/internal/ui"
)

// accessLog are the requests, newest first; it follows them every two seconds. The panel filters. Other
// pages link here with a filter: "from" is the start of the span of the overview, with an open end.
type accessLog struct {
	modules.Page
	Host      string   `live:"host" url:"host"`
	Status    string   `live:"status" url:"status"`
	IP        string   `live:"ip" url:"ip"`
	Country   string   `live:"country" url:"country"`
	Search    string   `live:"q" url:"q"` // part of a path
	HideBots  bool     `live:"hideBots" url:"hide_bots" except:"false"`
	Client    string   `live:"client" url:"client"`
	Hidden    []string `live:"hidden" url:"hide"`           // clients, also remembered
	Day       string   `live:"day" url:"day"`               // a local day, 2026-11-14
	From      string   `live:"from" url:"from" except:""`   // milliseconds
	Proto     string   `live:"proto" url:"proto" except:""` // "HTTP/3.0"
	Referer   string   `live:"referer" url:"referer" except:""`
	Path      string   `live:"path" url:"path" except:""` // exactly this one
	Range     string   `live:"range" url:"range" except:""`
	PathExact bool     `live:"pathExact,locked"` // the field for the path fills Path instead of Search
	Columns   []string `live:"columns,locked"`
	Live      bool     `live:"live,locked"`
	Limit     int64    `live:"limit,locked"`
	Seen      int64    `live:"seen,locked"` // highest id so far: newer rows stand out
	Open      []int64  `live:"open,locked"`
	// ByClient tells whether this Proxy filters by client, nil = not asked yet
	ByClient *bool `live:"clientFilter,locked"`

	rows     []request
	failed   string
	fresh    int64
	domains  []string
	clients  []usedClient
	suggest  topLists
	version  string
	exact    bool // the Proxy knows the exact filters
	answered *minute[clientList]
	tops     *minute[topLists]
}

// request is a row.
type request struct {
	ID      int64    `json:"id"`
	At      int64    `json:"ts"`
	Host    string   `json:"host"`
	Method  string   `json:"method"`
	Path    string   `json:"path"`
	Proto   string   `json:"proto"`
	Status  int      `json:"status"`
	Out     int64    `json:"bytes"`
	In      int64    `json:"bytes_in"`
	Took    *float64 `json:"duration_ms"`
	IP      string   `json:"ip"`
	Country string   `json:"country"`
	Client  string   `json:"client"`
	Bot     bool     `json:"is_bot"`
	Page    *bool    `json:"is_page"`
	Agent   string   `json:"ua"`
	Referer string   `json:"referer"`
}

// usedClient is a client of the last 24 hours.
type usedClient struct {
	Name  string `json:"client"`
	Count int64  `json:"count"`
}

// clientList is the answer of /api/requests/clients. Filters is nil when it failed.
type clientList struct {
	Clients []usedClient `json:"clients"`
	filters *bool
}

const (
	logRows = 100 // "Ältere laden" adds as many
	logMost = 500 // the panel sends no more

	logColumnsKey = "proxy_log_columns" // per user
)

var logStatuses = []ui.Option{{Value: "2xx", Label: "2xx Erfolg"}, {Value: "3xx", Label: "3xx Weiterleitung"}, {Value: "4xx", Label: "4xx Client-Fehler"}, {Value: "5xx", Label: "5xx Server-Fehler"}}

var logProtos = []string{"HTTP/1.0", "HTTP/1.1", "HTTP/2.0", "HTTP/3.0"}

// logColumn is a column of the table. On a small screen the First ones stay in the row, the others move to
// a second line.
type logColumn struct {
	Key, Label     string
	Default, First bool
}

var logColumns = []logColumn{{"time", "Zeit", true, true}, {"status", "Status", true, true}, {"method", "Methode", true, false}, {"host", "Host", true, false}, {"path", "Pfad", true, true},
	{"proto", "HTTP-Version", false, false}, {"ip", "IP-Adresse", true, false}, {"country", "Land", false, false}, {"client", "Client", true, false}, {"bot", "Bot", false, false},
	{"ua", "User-Agent", false, false}, {"referer", "Verweis", false, false}, {"bytes", "Größe", true, false}, {"bytes_in", "Upload", false, false}, {"duration", "Dauer", true, false},
	{"page", "Seitenaufruf", false, false}}

func defaultColumns() []string {
	var out []string
	for _, c := range logColumns {
		if c.Default {
			out = append(out, c.Key)
		}
	}
	return out
}

// columnsOf are the valid columns of a choice in their order, without any the usual ones.
func columnsOf(chosen []string) []string {
	var out []string
	for _, c := range logColumns {
		if slices.Contains(chosen, c.Key) {
			out = append(out, c.Key)
		}
	}
	if out == nil {
		return defaultColumns()
	}
	return out
}

// ---- state -------------------------------------------------------------------------------------

var startMS = regexp.MustCompile(`^[1-9]\d{0,15}$`)

func (p *accessLog) Mount(c *live.Ctx) error {
	// a link with its own choice wins over the remembered one
	if len(p.Hidden) == 0 {
		var err error
		if p.Hidden, err = hiddenClients(c, p.Store); err != nil {
			return err
		}
	}
	p.Hidden = cleanClients(p.Hidden)
	p.sane()
	p.PathExact = p.Path != ""
	var chosen []string
	if u := store.UserFrom(c); u != nil {
		list, _ := u.Preferences[logColumnsKey].([]any)
		for _, key := range list {
			if key, ok := key.(string); ok {
				chosen = append(chosen, key)
			}
		}
	}
	p.Columns = columnsOf(chosen)
	return nil
}

// sane drops what is no time. A day is a span of its own, and a rolling span beats a fixed start.
func (p *accessLog) sane() {
	if !isDay(p.Day) {
		p.Day = ""
	}
	if _, ok := rangeSpans[p.Range]; !ok || p.Day != "" {
		p.Range = ""
	}
	if !startMS.MatchString(p.From) || p.Day != "" || p.Range != "" {
		p.From = ""
	}
}

func (p *accessLog) Updated(c *live.Ctx, path string) error {
	path, _, _ = strings.Cut(path, ".")
	p.sane()
	p.Country = strings.ToUpper(strings.TrimSpace(p.Country))
	p.restart()
	if path != "hidden" {
		return nil
	}
	// the list with several choices: the same rules as for a single one
	names := cleanClients(p.Hidden)
	if len(p.Hidden) > maxHidden {
		c.Notice("error", tooManyHidden)
	}
	if i := slices.IndexFunc(names, func(n string) bool { return strings.Contains(n, ",") }); i >= 0 {
		c.Notice("error", hasComma(names[i]))
	}
	return p.hide(c, slices.DeleteFunc(names, func(n string) bool { return strings.Contains(n, ",") }))
}

// restart shows the newest requests of another filter.
func (p *accessLog) restart() { p.Limit, p.Open = logRows, nil }

func (p *accessLog) hide(c *live.Ctx, names []string) error {
	p.Hidden = cleanClients(names)
	if slices.Contains(p.Hidden, p.Client) {
		p.Client = ""
	}
	p.restart()
	return hideClients(c, p.Store, p.Hidden)
}

func (p *accessLog) hideClient(c *live.Ctx, args live.Args) error {
	name := clientName(args.String(0))
	list, refused := hideOne(p.Hidden, name)
	if refused != "" {
		c.Notice("error", refused)
		return nil
	}
	if len(list) == len(p.Hidden) {
		return nil
	}
	return p.hide(c, list)
}

func (p *accessLog) showClient(c *live.Ctx, args live.Args) error {
	return p.hide(c, slices.DeleteFunc(slices.Clone(p.Hidden), func(n string) bool { return n == args.String(0) }))
}

func (p *accessLog) showAllClients(c *live.Ctx, _ live.Args) error { return p.hide(c, nil) }

func (p *accessLog) onlyClient(_ *live.Ctx, args live.Args) error {
	p.Client = clientName(args.String(0))
	p.restart()
	return nil
}

// filterBy takes a value of a row.
func (p *accessLog) filterBy(_ *live.Ctx, args live.Args) error {
	switch args.String(0) {
	case "ip":
		p.IP = args.String(1)
	case "host":
		p.Host = args.String(1)
	default:
		return nil
	}
	p.restart()
	return nil
}

func (p *accessLog) setRange(_ *live.Ctx, args live.Args) error {
	p.Range, p.Day, p.From = args.String(0), "", ""
	p.sane()
	p.restart()
	return nil
}

// setPathExact takes the text along.
func (p *accessLog) setPathExact(_ *live.Ctx, args live.Args) error {
	exact := args.Bool(0)
	if exact == p.PathExact {
		return nil
	}
	if p.PathExact = exact; exact {
		p.Search, p.Path = "", strings.TrimSpace(p.Search)
	} else {
		p.Search, p.Path = p.Path, ""
	}
	p.restart()
	return nil
}

// field is a filter that has a chip.
func (p *accessLog) field(key string) *string {
	return map[string]*string{"host": &p.Host, "status": &p.Status, "proto": &p.Proto, "country": &p.Country, "ip": &p.IP, "client": &p.Client, "q": &p.Search, "path": &p.Path,
		"referer": &p.Referer, "range": &p.Range, "from": &p.From, "day": &p.Day}[key]
}

var chipFilters = []string{"host", "status", "proto", "country", "ip", "client", "q", "path", "referer", "hideBots", "range", "from", "day"}

func (p *accessLog) clearFilter(_ *live.Ctx, args live.Args) error {
	if v := p.field(args.String(0)); v != nil {
		*v = ""
	} else if args.String(0) == "hideBots" {
		p.HideBots = false
	} else {
		return nil
	}
	p.restart()
	return nil
}

// clearAllFilters also shows the hidden clients again, they stand in the same row.
func (p *accessLog) clearAllFilters(c *live.Ctx, _ live.Args) error {
	for _, key := range chipFilters {
		if v := p.field(key); v != nil {
			*v = ""
		}
	}
	p.HideBots, p.PathExact = false, false
	if len(p.Hidden) > 0 && p.byClient() {
		return p.hide(c, nil)
	}
	p.restart()
	return nil
}

func (p *accessLog) toggleLive(*live.Ctx, live.Args) error { p.Live = !p.Live; return nil }

func (p *accessLog) older(*live.Ctx, live.Args) error {
	p.Limit = min(logMost, p.Limit+logRows)
	return nil
}

// toggle opens or closes the details of a row.
func (p *accessLog) toggle(_ *live.Ctx, args live.Args) error {
	id := args.Int(0)
	if i := slices.Index(p.Open, id); i >= 0 {
		p.Open = slices.Delete(p.Open, i, i+1)
	} else {
		p.Open = append(p.Open, id)
	}
	return nil
}

func (p *accessLog) toggleColumn(c *live.Ctx, args live.Args) error {
	key := args.String(0)
	if !slices.ContainsFunc(logColumns, func(col logColumn) bool { return col.Key == key }) {
		return nil
	}
	chosen := append(slices.Clone(p.Columns), key)
	if slices.Contains(p.Columns, key) {
		if len(p.Columns) == 1 {
			c.Notice("error", "Mindestens eine Spalte bleibt sichtbar.")
			return nil
		}
		chosen = slices.DeleteFunc(slices.Clone(p.Columns), func(k string) bool { return k == key })
	}
	p.Columns = columnsOf(chosen)
	return p.keepColumns(c, p.Columns)
}

func (p *accessLog) resetColumns(c *live.Ctx, _ live.Args) error {
	p.Columns = defaultColumns()
	return p.keepColumns(c, nil)
}

func (p *accessLog) keepColumns(c *live.Ctx, chosen any) error {
	u := store.UserFrom(c)
	if u == nil {
		return nil
	}
	return p.Store.SetPreference(c, u.ID, logColumnsKey, chosen)
}

// ---- loading -----------------------------------------------------------------------------------

func (p *accessLog) Render(c *live.Ctx) (templ.Component, error) {
	installed, err := p.Apps.App(c, p.App)
	if err != nil {
		return nil, err
	}
	p.version, p.exact = installed.Version, supports(installed.Version, exactFilters)
	p.loadClients(c, installed.ID)
	p.rows = nil
	if f := p.Load(c, "/api/requests", p.query(), &p.rows); f != nil {
		p.rows, p.failed = nil, f.Text
	}
	p.loadSuggestions(c, installed.ID)
	p.loadDomains(c)
	p.fresh = p.Seen
	if len(p.rows) > 0 {
		p.Seen = max(p.Seen, p.rows[0].ID)
	}
	return logView(p), nil
}

// byClient tells whether the panel can filter by client.
func (p *accessLog) byClient() bool { return p.ByClient != nil && *p.ByClient }

func (p *accessLog) query() url.Values {
	q := url.Values{"limit": {strconv.FormatInt(p.Limit, 10)}}
	for key, v := range map[string]string{"host": p.Host, "status": p.Status, "ip": strings.TrimSpace(p.IP), "country": p.Country, "q": p.Search, "proto": p.Proto, "referer": p.Referer, "path": p.Path,
		"from": p.From} {
		if v != "" {
			q.Set(key, v)
		}
	}
	if p.HideBots {
		q.Set("hide_bots", "1")
	}
	if p.byClient() {
		if p.Client != "" {
			q.Set("client", p.Client)
		}
		if len(p.Hidden) > 0 {
			q["exclude_client"] = p.Hidden // the key repeats: names may contain commas
		}
	}
	if day, err := time.ParseInLocation(time.DateOnly, p.Day, format.Zone); err == nil {
		q.Set("from", strconv.FormatInt(day.UnixMilli(), 10))
		q.Set("to", strconv.FormatInt(day.AddDate(0, 0, 1).UnixMilli(), 10))
	} else if p.Range != "" {
		q.Set("from", strconv.FormatInt(p.Now().Add(-rangeSpans[p.Range]).UnixMilli(), 10))
	}
	return q
}

// about are the filters of the lists for the filter fields.
func (p *accessLog) about(span string) url.Values {
	q := url.Values{"range": {span}}
	if p.Host != "" {
		q.Set("host", p.Host)
	}
	if p.HideBots {
		q.Set("hide_bots", "1")
	}
	return q
}

// loadClients reads the clients of the last 24 hours. Its answer also tells whether the panel can filter by
// client at all: an older one ignores the parameter.
func (p *accessLog) loadClients(c *live.Ctx, id int64) {
	query := p.about(dayRange)
	key := fmt.Sprint(id, " ", p.version, " ", query.Encode())
	known, ok := p.answered.get(key, p.Now())
	if !ok {
		f := p.Load(c, "/api/requests/clients", query, &known)
		yes, no := true, false
		switch {
		case f == nil:
			known.filters = &yes
		case f.Status == http.StatusNotFound:
			known = clientList{filters: &no}
		default:
			known = clientList{}
		}
		known.Clients = slices.DeleteFunc(known.Clients, func(u usedClient) bool { return clientName(u.Name) == "" })
		known.Clients = known.Clients[:min(100, len(known.Clients))]
		for i := range known.Clients {
			known.Clients[i].Name = clientName(known.Clients[i].Name)
		}
		p.answered.put(key, p.Now(), known)
	}
	p.clients = known.Clients
	if known.filters != nil {
		p.ByClient = known.filters
	} else if p.ByClient == nil {
		p.ByClient = new(bool) // unknown is no, but what was known stays
	}
}

// loadSuggestions reads the top lists of the span for the filter fields, at most once a minute.
func (p *accessLog) loadSuggestions(c *live.Ctx, id int64) {
	span := ui.When(p.Range == "", dayRange, p.Range)
	query := p.about(span)
	key := fmt.Sprint(id, " ", query.Encode())
	known, ok := p.tops.get(key, p.Now())
	if !ok {
		if p.LoadWithin(c, statsTimeout(span), "/api/stats", query, &known) != nil {
			known = topLists{}
		}
		for _, list := range []*[]counted{&known.Hosts, &known.Paths, &known.IPs, &known.Countries, &known.Clients, &known.Protos, &known.Statuses, &known.Referers} {
			*list = slices.DeleteFunc(*list, func(it counted) bool { return it.Key == "" })
			*list = (*list)[:min(50, len(*list))]
			for i := range *list {
				(*list)[i].Key = cut((*list)[i].Key, 500)
			}
		}
		p.tops.put(key, p.Now(), known)
	}
	p.suggest = known
}

// loadDomains are the configured hosts, then those of the span nobody set up, as a scanner asks for.
func (p *accessLog) loadDomains(c *live.Ctx) {
	p.domains = configuredDomains(c, &p.Page)
	for _, h := range p.suggest.Hosts {
		if !slices.Contains(p.domains, h.Key) {
			p.domains = append(p.domains, h.Key)
		}
	}
	if p.Host != "" && !slices.Contains(p.domains, p.Host) {
		p.domains = append([]string{p.Host}, p.domains...)
	}
}

// ---- options of the filter fields --------------------------------------------------------------

func hinted(values []string, counts []counted) []ui.Option {
	out := ui.Plain(values...)
	for i := range out {
		if n := slices.IndexFunc(counts, func(it counted) bool { return it.Key == out[i].Value }); n >= 0 {
			out[i].Hint = format.Count(counts[n].Count)
		}
	}
	return out
}

// statuses are the classes, then the codes of the span and the chosen one.
func (p *accessLog) statuses() []ui.Option {
	out := slices.Clone(logStatuses)
	codes := p.suggest.Statuses
	if p.Status != "" {
		codes = append(slices.Clone(codes), counted{Key: p.Status, Count: -1})
	}
	for _, it := range codes {
		i := slices.IndexFunc(out, func(o ui.Option) bool { return o.Value == it.Key })
		if i < 0 {
			i, out = len(out), append(out, ui.Option{Value: it.Key, Label: "Status " + it.Key})
		}
		if it.Count >= 0 {
			out[i].Hint = format.Count(it.Count)
		}
	}
	return out
}

func (p *accessLog) protos() []ui.Option {
	all := slices.Clone(logProtos)
	for _, it := range p.suggest.Protos {
		all = append(all, it.Key)
	}
	if p.Proto != "" {
		all = append(all, p.Proto)
	}
	slices.Sort(all)
	return hinted(slices.Compact(all), p.suggest.Protos)
}

// clientOptions are the clients of the last 24 hours and of the rows. The hidden ones are among them, so one
// can show them again.
func (p *accessLog) clientOptions(withHidden bool) []ui.Option {
	var counts []counted
	var names []string
	add := func(name string) {
		if name = clientName(name); name != "" && !slices.Contains(names, name) && (withHidden || !slices.Contains(p.Hidden, name)) {
			names = append(names, name)
		}
	}
	for _, u := range p.clients {
		counts = append(counts, counted{Key: u.Name, Count: u.Count})
		add(u.Name)
	}
	for _, r := range p.rows {
		add(r.Client)
	}
	for _, name := range p.Hidden {
		add(name)
	}
	return hinted(names, counts)
}

// ---- chips -------------------------------------------------------------------------------------

// chips are the set filters in words; the value is the key for clearFilter.
func (p *accessLog) chips() []ui.Option {
	var out []ui.Option
	add := func(key, text string, set bool) {
		if set {
			out = append(out, ui.Option{Value: key, Label: text})
		}
	}
	add("host", "Host: "+p.Host, p.Host != "")
	add("status", "Status: "+ui.LabelOf(p.statuses(), p.Status), p.Status != "")
	add("proto", p.Proto, p.Proto != "")
	add("country", strings.TrimSpace(country.Flag(p.Country)+" Land: "+country.Name(p.Country)), p.Country != "")
	add("ip", "IP: "+strings.TrimSpace(p.IP), strings.TrimSpace(p.IP) != "")
	add("client", "Nur Client: "+p.Client, p.byClient() && p.Client != "")
	add("q", "Pfad enthält: "+p.Search, p.Search != "")
	add("path", "Pfad: "+p.Path, p.Path != "")
	add("referer", "Verweis: "+p.Referer, p.Referer != "")
	add("hideBots", "Ohne Bots", p.HideBots)
	add("range", "Letzte "+ui.LabelOf(logRanges, p.Range), p.Range != "")
	if from, err := strconv.ParseInt(p.From, 10, 64); err == nil {
		add("from", "Seit "+format.Millis(from).Format("02.01., 15:04"), true)
	}
	add("day", "Tag: "+weekday(p.Day)+" "+dayLabel(p.Day), p.Day != "")
	return out
}

// tucked is the number of set filters behind the button.
func (p *accessLog) tucked() int {
	n := len(p.Hidden)
	for _, v := range []string{p.Proto, p.Country, strings.TrimSpace(p.IP), p.Client, p.Search, p.Path, p.Referer, p.Day} {
		if v != "" {
			n++
		}
	}
	if p.HideBots {
		n++
	}
	return n
}

// what an older Proxy ignores
func (p *accessLog) ignoresTime() bool {
	return p.Day+p.From+p.Range != "" && !supports(p.version, dayFilter)
}
func (p *accessLog) ignoresExact() bool { return p.Proto+p.Referer+p.Path != "" && !p.exact }

// span is the chosen button, none with a day or a fixed start.
func (p *accessLog) span() string {
	if p.Range == "" && p.Day == "" && p.From == "" {
		return "all"
	}
	return p.Range
}
