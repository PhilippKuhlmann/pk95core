package webproxy

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/country"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// security keeps visitors out: by country, with blocklists and by banning addresses that attack.
type security struct {
	modules.Page
	Loaded     bool       `live:"loaded,locked"` // the form holds what the panel has; before that nothing may be saved
	Mode       string     `live:"mode"`          // "block" or "allow"
	Block      []string   `live:"blockList"`
	Allow      []string   `live:"allowList"`
	Saved      countryLaw `live:"saved,locked"`
	Guard      guardForm  `live:"guard"`
	HideServer bool       `live:"hideServer"`
	BanIP      string     `live:"banIp"`
	BanHours   string     `live:"banHours"`
	ListName   string     `live:"blName"`
	ListURL    string     `live:"blUrl"`
	Scanned    bool       `live:"scanned,locked"` // Matches are the result of a dry run
	Matches    []match    `live:"scanMatches,locked"`

	visits  *visits
	data    *securityAnswer
	failed  *modules.Failure
	lists   blocklists
	traffic map[string]int64
}

type countryLaw struct {
	Mode  string   `json:"mode"`
	Block []string `json:"block"`
	Allow []string `json:"allow"`
}

type securityAnswer struct {
	Mode       string     `json:"mode"`
	Blocked    []string   `json:"blocked"`
	Allowed    []string   `json:"allowed"`
	Queued     bool       `json:"queued"`
	Running    string     `json:"running"`
	Firewall   *firewall  `json:"firewall"`
	Guard      guardForm  `json:"-"`
	Bans       []ban      `json:"bans"`
	BansTotal  int        `json:"bans_total"`
	BanStatus  *banStatus `json:"ban_status"`
	HideServer bool       `json:"hide_server"`
}

type firewall struct {
	Mode      string   `json:"mode"`
	Countries []string `json:"countries"`
	Networks  int64    `json:"networks"`
	At        int64    `json:"applied_at"`
	Dropped   int64    `json:"dropped"`
	Error     string   `json:"error"`
}

type ban struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	Reason  string `json:"reason"`
	Strikes int    `json:"strikes"`
	Detail  string `json:"detail"`
	Host    string `json:"host"`
	Since   int64  `json:"created_at"`
	Until   int64  `json:"expires_at"`
}

type banStatus struct {
	Error   string `json:"error"`
	At      int64  `json:"applied_at"`
	Dropped int64  `json:"dropped"`
}

// match is an address that would have been banned.
type match struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	Reason  string `json:"reason"`
	Detail  string `json:"detail"`
	Host    string `json:"host"`
}

type blocklists struct {
	Lists  []blocklist `json:"lists"`
	Error  string      `json:"error"`
	Status struct {
		Error    string `json:"error"`
		Networks int64  `json:"networks"`
		Dropped  int64  `json:"dropped"`
	} `json:"status"`
}

type blocklist struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Recommended bool     `json:"recommended"`
	Custom      bool     `json:"custom"`
	URLs        []string `json:"urls"`
	Warning     string   `json:"warning"`
	IncludedBy  string   `json:"included_by"` // the list that already contains this one
	Enabled     bool     `json:"enabled"`
	Pending     bool     `json:"pending"`
	Error       string   `json:"error"`
	Fetched     int64    `json:"fetched_at"`
	Count       int64    `json:"count"`
}

func (b *blocklists) problem() string { return cmp.Or(b.Error, b.Status.Error) }

func (b *blocklists) any() bool {
	return slices.ContainsFunc(b.Lists, func(l blocklist) bool { return l.Enabled })
}

func (l *blocklist) on() bool { return l.Enabled || l.IncludedBy != "" }

// state is how the last download went.
func (l *blocklist) state() string {
	at := format.Millis(l.Fetched).Format("02.01., 15:04") + " Uhr"
	switch {
	case l.Error != "" && l.Fetched != 0:
		return "Abruf gescheitert, die Fassung vom " + at + " bleibt aktiv: " + l.Error
	case l.Error != "":
		return "Abruf gescheitert: " + l.Error + ". Das Panel versucht es alle 30 Minuten erneut."
	case l.Pending:
		return "Wird geladen …"
	case l.Fetched != 0:
		return format.Count(l.Count) + " Einträge, Stand " + at
	}
	return ""
}

// ---- rules of the automatic ban ----------------------------------------------------------------

type guardForm struct {
	Enabled bool                   `json:"enabled"`
	Notify  bool                   `json:"notify"`
	Exempt  string                 `json:"exempt"`
	Rules   map[string]modules.Num `json:"rules"` // only those the panel knows
}

type banRule struct {
	key, label, hint string
	least, most      int
	optional         bool // newer panels: the form has it only when the panel's answer does, a panel keeps what is not sent
}

var banRules = []banRule{
	{key: "scan_hits", label: "Scan-Pfade", hint: "Etwa /.env oder /.git/config, auch bei Weiterleitungen auf das Login. Kein normaler Besucher ruft das auf.", most: 100},
	{key: "auth_fails", label: "Anmeldefehler", hint: "Status 401 und 403, bei mindestens zwei Dritteln der Anfragen.", most: 1000},
	{key: "not_found", label: "Nicht gefundene Seiten", hint: "Verschiedene Pfade mit 404, bei mindestens zwei Dritteln der Anfragen.", most: 1000},
	{key: "repeat_hits", label: "Wiederholungen", hint: "Dieselbe Seite oder Anmeldung immer wieder, bei mindestens zwei Dritteln der Seitenaufrufe.", most: 1000, optional: true},
	{key: "unknown_hosts", label: "Unbekannte Hostnamen", hint: "Durchprobieren von Subdomains, die hier nicht eingerichtet sind.", most: 100},
	{key: "waf_blocks", label: "Von der Web-Firewall blockiert", hint: "Anfragen, die die Web-Firewall eines Hosts im Modus „Blockieren“ abgewiesen hat. 0 = aus.", most: 1000, optional: true},
	{key: "window_minutes", label: "Zeitfenster (Minuten)", hint: "In dieser Zeit müssen die Werte erreicht werden.", least: 1, most: 120},
	{key: "ban_hours", label: "Sperrdauer (Stunden)", hint: "Für die erste Sperre einer Adresse.", least: 1, most: 8760},
}

var banReasons = map[string]string{"scan": "Scan", "auth": "Anmeldefehler", "not_found": "Nicht gefunden", "unknown_hosts": "Unbekannte Hosts", "repeat": "Wiederholung", "waf": "Web-Firewall", "manual": "Von Hand"}

func banReason(key string) string { return cmp.Or(banReasons[key], key) }

// readGuard turns the rules of the panel into the form.
func readGuard(raw json.RawMessage) (guardForm, error) {
	var d struct {
		Enabled bool     `json:"enabled"`
		Notify  bool     `json:"notify"`
		Exempt  []string `json:"exempt"`
	}
	all := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &d); err != nil {
		return guardForm{}, err
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return guardForm{}, err
	}
	g := guardForm{Enabled: d.Enabled, Notify: d.Notify, Exempt: strings.Join(d.Exempt, "\n"), Rules: map[string]modules.Num{}}
	for _, r := range banRules {
		value, known := all[r.key]
		if r.optional && !known {
			continue
		}
		n := modules.Num("0")
		if known {
			if err := json.Unmarshal(value, &n); err != nil {
				return guardForm{}, err
			}
		}
		g.Rules[r.key] = n
	}
	return g, nil
}

// rules are those of the form.
func (g *guardForm) rules() []banRule {
	return slices.DeleteFunc(slices.Clone(banRules), func(r banRule) bool { _, ok := g.Rules[r.key]; return !ok })
}

// ---- visits by country -------------------------------------------------------------------------

// visits are the requests per country in 7 days. The panel counts them over all its logs, and here they only
// sort a list: they are kept for a while.
type visits struct {
	mu     sync.Mutex
	app    int64
	until  time.Time
	counts map[string]int64
}

func (v *visits) get(ctx context.Context, p *modules.Page) map[string]int64 {
	a, err := p.Apps.App(ctx, p.App)
	if err != nil {
		return nil
	}
	v.mu.Lock()
	counts, fresh := v.counts, v.app == a.ID && p.Now().Before(v.until)
	v.mu.Unlock()
	if fresh {
		return counts
	}
	var d struct {
		Countries []struct {
			Key   string `json:"key"`
			Count int64  `json:"count"`
		} `json:"countries"`
	}
	if p.LoadWithin(ctx, 30*time.Second, "/api/stats", url.Values{"range": {"7d"}}, &d) != nil {
		return nil
	}
	counts = map[string]int64{}
	for _, c := range d.Countries {
		counts[c.Key] = c.Count
	}
	v.mu.Lock()
	v.app, v.until, v.counts = a.ID, p.Now().Add(10*time.Minute), counts
	v.mu.Unlock()
	return counts
}

// ---- the page ----------------------------------------------------------------------------------

func (p *security) Render(c *live.Ctx) (templ.Component, error) {
	var raw struct {
		securityAnswer
		Guard json.RawMessage `json:"guard"`
	}
	p.data = nil
	if p.failed = p.Load(c, "/api/security", nil, &raw); p.failed == nil {
		guard, err := readGuard(raw.Guard)
		if err != nil {
			return nil, err
		}
		p.data = &raw.securityAnswer
		p.data.Guard = guard
		if !p.Loaded {
			p.fill()
		}
	}
	p.lists = blocklists{}
	if p.Load(c, "/api/blocklists", nil, &p.lists) != nil {
		p.lists = blocklists{}
	}
	p.traffic = p.visits.get(c, &p.Page)
	return securityView(p), nil
}

// fill puts what the panel has into the form, once: the page reads the panel again every few seconds, and that
// must not undo a choice.
func (p *security) fill() {
	d := p.data
	p.Loaded, p.Mode = true, ui.When(d.Mode == "allow", "allow", "block")
	p.Block, p.Allow = append([]string{}, d.Blocked...), append([]string{}, d.Allowed...) // a list for the browser, never null
	p.Saved = countryLaw{p.Mode, slices.Clone(d.Blocked), slices.Clone(d.Allowed)}
	p.Guard, p.HideServer = d.Guard, d.HideServer
}

func (p *security) allowing() bool { return p.Mode == "allow" }

// chosen are the countries of the list for the mode.
func (p *security) chosen() *[]string {
	if p.allowing() {
		return &p.Allow
	}
	return &p.Block
}

func (p *security) sorted() []string {
	return slices.SortedFunc(slices.Values(*p.chosen()), func(a, b string) int { return cmp.Compare(country.Name(a), country.Name(b)) })
}

// applied says that the choice is what the panel has.
func (p *security) applied() bool {
	saved, now := p.Saved.Block, *p.chosen()
	if p.allowing() {
		saved = p.Saved.Allow
	}
	return (p.Saved.Mode == "allow") == p.allowing() && len(saved) == len(now) && !slices.ContainsFunc(saved, func(code string) bool { return !slices.Contains(now, code) })
}

func (p *security) busy() bool { return p.data != nil && (p.data.Queued || p.data.Running != "") }

func (p *security) loading() bool {
	return p.busy() || slices.ContainsFunc(p.lists.Lists, func(l blocklist) bool { return l.Pending })
}

// rows are the countries for the picker, which the browser draws: those with visits first, they are the
// likeliest candidates.
func (p *security) rows() []map[string]string {
	codes := slices.SortedFunc(maps.Keys(country.Names), func(a, b string) int {
		return cmp.Or(cmp.Compare(p.traffic[b], p.traffic[a]), cmp.Compare(country.Names[a], country.Names[b]))
	})
	rows := make([]map[string]string, len(codes))
	for i, code := range codes {
		rows[i] = map[string]string{"c": code, "n": country.Names[code], "f": country.Flag(code), "t": ""}
		if n := p.traffic[code]; n > 0 {
			rows[i]["t"] = format.Count(n)
		}
	}
	return rows
}

func (p *security) picker() string {
	return `{ q: '', rows: ` + ui.JS(p.rows()) + `, sel: $wire.entangle('` + ui.When(p.allowing(), "allowList", "blockList") + `').live,
                match(r) { const q = this.q.trim().toLowerCase(); return ! q || r.n.toLowerCase().includes(q) || q.toUpperCase() === r.c } }`
}

// consequences are what a rule for countries means, before it is applied.
func (p *security) consequences() string {
	next := *p.chosen()
	germany, n := slices.Contains(next, "DE"), len(next)
	if !p.allowing() {
		text := "Die Sperre wird aufgehoben."
		if n > 0 {
			text = plural(n, "Land wird", "Länder werden") + " gesperrt."
		}
		if germany {
			text += " Deutschland ist dabei: Von unterwegs erreichst du deine Dienste dann nicht mehr über dein deutsches Mobilfunknetz."
		}
		return text
	}
	text := "Nur noch " + plural(n, "Land erreicht", "Länder erreichen") + " deine Dienste von außen." + ui.When(germany,
		" Im Urlaub oder über einen VPN-Dienst im Ausland kommst du dann nicht mehr an deine Dienste.",
		" Deutschland ist nicht dabei: Von unterwegs erreichst du deine Dienste dann nicht mehr über dein deutsches Mobilfunknetz.")
	var others int64
	for code, count := range p.traffic {
		if code != "LAN" && !slices.Contains(next, code) {
			others += count
		}
	}
	if others > 0 {
		text += " In den letzten 7 Tagen kamen " + format.Count(others) + " Zugriffe aus anderen Ländern."
	}
	return text
}

// ---- countries ---------------------------------------------------------------------------------

// ready refuses to save a form that never got what the panel has: it would wipe its rules.
func (p *security) ready(c *live.Ctx) bool {
	if !p.Loaded {
		c.Notice("error", app+" antwortet nicht")
	}
	return p.Loaded
}

func (p *security) unselect(_ *live.Ctx, args live.Args) error {
	list, code := p.chosen(), args.String(0)
	*list = slices.DeleteFunc(slices.Clone(*list), func(v string) bool { return v == code })
	return nil
}

func (p *security) saveCountries(c *live.Ctx, _ live.Args) error {
	if !p.ready(c) {
		return nil
	}
	mode, list := ui.When(p.allowing(), "allow", "block"), append([]string{}, *p.chosen()...)
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/security/countries", Body: map[string]any{"mode": mode, "countries": list}, Done: "Regel wird geladen …"})
	if res == nil {
		return err
	}
	p.Saved.Mode = mode
	if p.allowing() {
		p.Saved.Allow = list
	} else {
		p.Saved.Block = list
	}
	return nil
}

// ---- bans --------------------------------------------------------------------------------------

func (p *security) saveGuard(c *live.Ctx, _ live.Args) error {
	if !p.ready(c) {
		return nil
	}
	body := map[string]any{"enabled": p.Guard.Enabled, "notify": p.Guard.Notify, "exempt": lines(p.Guard.Exempt)}
	for _, r := range p.Guard.rules() {
		body[r.key] = whole(p.Guard.Rules[r.key])
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/security/guard", Body: body, Done: "Gespeichert."})
	if res == nil {
		return err
	}
	p.Guard, err = readGuard(res.Body)
	return err
}

// scan tries the saved rules on the last 24 hours. With true the addresses it finds are banned at once.
func (p *security) scan(c *live.Ctx, args live.Args) error {
	apply := args.Bool(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/security/guard/scan", Body: map[string]any{"apply": apply}})
	if res == nil {
		return err
	}
	var d struct {
		Added   int     `json:"added"`
		Matches []match `json:"matches"`
	}
	if err := res.JSON(&d); err != nil {
		return err
	}
	p.Scanned, p.Matches = !apply, d.Matches
	if apply {
		p.Matches = nil
		c.Notice("success", plural(d.Added, "Adresse", "Adressen")+" gesperrt.")
	}
	return nil
}

func (p *security) discardScan(*live.Ctx, live.Args) error {
	p.Scanned, p.Matches = false, nil
	return nil
}

func (p *security) addBan(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/security/bans", Body: map[string]any{"ip": strings.TrimSpace(p.BanIP), "hours": whole(modules.Num(p.BanHours))}})
	if res == nil {
		return err
	}
	var d struct {
		IP string `json:"ip"`
	}
	if err := res.JSON(&d); err != nil {
		return err
	}
	p.BanIP = ""
	c.Notice("success", d.IP+" gesperrt.")
	return nil
}

// removeBan lifts a ban; with true the address is never banned again.
func (p *security) removeBan(c *live.Ctx, args live.Args) error {
	ip, exempt := args.String(0), args.Bool(1)
	if ip == "" {
		return nil
	}
	query := url.Values{"ip": {ip}}
	if exempt {
		query.Set("exempt", "1")
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: "/api/security/bans?" + query.Encode(), Done: ip + " entsperrt."})
	if res != nil && exempt {
		p.Guard.Exempt = strings.TrimSpace(p.Guard.Exempt + "\n" + ip)
	}
	return err
}

// ---- server signature and blocklists -----------------------------------------------------------

func (p *security) saveHideServer(c *live.Ctx, _ live.Args) error {
	var err error
	if p.ready(c) {
		res, e := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/security/hide-server", Body: map[string]any{"enabled": p.HideServer}, Done: "In Caddy übernommen."})
		if res != nil {
			return e
		}
		err = e
	}
	p.HideServer = !p.HideServer // the box shows what the panel has
	return err
}

func (p *security) setBlocklist(c *live.Ctx, args live.Args) error {
	on := args.Bool(1)
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/blocklists/%s", args.String(0)), Body: map[string]any{"enabled": on}, Done: ui.When(on, "Liste eingeschaltet.", "Liste ausgeschaltet.")})
	return err
}

func (p *security) addBlocklist(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/blocklists", Body: map[string]any{"name": p.ListName, "url": p.ListURL}})
	if res == nil {
		return err
	}
	var d struct {
		Name string `json:"name"`
	}
	if err := res.JSON(&d); err != nil {
		return err
	}
	p.ListName, p.ListURL = "", ""
	c.Notice("success", d.Name+" hinzugefügt.")
	return nil
}

func (p *security) deleteBlocklist(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/blocklists/%s", args.String(0)), Done: "Gelöscht."})
	return err
}
