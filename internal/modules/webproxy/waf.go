package webproxy

import (
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/figures"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// firewallPage is the web firewall: figures, the log of its hits, the exceptions and the central settings.
// Only the open tab loads its data.
type firewallPage struct {
	modules.Page
	Tab  string `live:"tab" url:"tab" except:"uebersicht"`
	Days string `live:"days" url:"days" except:"1"`

	// filters of the log, with the names the app has for them; host is an id
	Host    string `live:"host" url:"host" except:""`
	Rule    string `live:"rule" url:"rule" except:""`
	Action  string `live:"action" url:"action" except:""`
	IP      string `live:"ip" url:"ip" except:""`
	Country string `live:"country" url:"country" except:""`
	Query   string `live:"q" url:"q" except:""`
	Limit   int64  `live:"limit,locked"`

	Exception *exceptionForm `live:"exception"` // nil = no dialog

	// the central settings are read once: a poll or another tab must not overwrite what is typed
	Loaded     bool           `live:"settingsLoaded,locked"`
	Settings   centralForm    `live:"settings"`
	HasCentral bool           `live:"hasCentral,locked"` // hosts can inherit from it
	Central    tuningForm     `live:"central"`
	Defaults   *limitValues   `live:"centralDefaults,locked"`
	Suggested  limitNumbers   `live:"centralSuggested,locked"`
	Exceptions []wafException `live:"centralExceptions,locked"`
	Groups     []ruleGroup    `live:"groups,locked"`

	status    *figures.WAFStatus // nil = no web firewall
	proxies   []panelHost
	failed    *modules.Failure // of the open tab
	stats     *wafStats
	hits      []wafHit
	exempt    []hostException
	manyHosts bool // too many to ask each for its exceptions
}

type centralForm struct {
	Internal bool   `json:"use_internal_networks"`
	Bypass   string `json:"bypass_cidrs"`
	NewMode  string `json:"new_host_mode"`
}

// exceptionForm becomes an exception: from a hit, for its rule, its host and the path below.
type exceptionForm struct {
	Host      int64       `json:"host_id"`
	Domain    string      `json:"domain"`
	Rule      modules.Num `json:"rule_id"`
	Path      string      `json:"path_prefix"`
	Note      string      `json:"note"`
	Scope     string      `json:"scope"` // host or all
	Target    string      `json:"target"`
	UseTarget bool        `json:"use_target"`
	Hint      string      `json:"target_hint"` // what the rule hit, but an exception cannot name
}

type wafStats struct {
	Hits   int64            `json:"hits"`
	Blocks int64            `json:"blocks"`
	Levels map[string]int64 `json:"hits_by_paranoia"` // "0" = before 1.9
	Rules  []struct {
		ID      modules.Num `json:"rule_id"`
		Message string      `json:"msg"`
		Count   int64       `json:"count"`
	} `json:"top_rules"`
	Hosts []struct {
		ID     modules.Num `json:"host_id"`
		Domain string      `json:"domain"`
		Count  int64       `json:"count"`
	} `json:"top_hosts"`
}

// wafHit is a request that rules found something in.
type wafHit struct {
	ID      modules.Num `json:"id"`
	At      int64       `json:"ts"`
	Host    int64       `json:"host_id"`
	Domain  string      `json:"domain"`
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	IP      string      `json:"ip"`
	Country string      `json:"country"`
	Score   int64       `json:"anomaly_score"`
	Action  string      `json:"action"`
	Level   int64       `json:"block_paranoia"`
	Rules   []hitRule   `json:"rules"`
}

type hitRule struct {
	ID      modules.Num `json:"id"`
	Message string      `json:"msg"`
	Target  string      `json:"target"`
	Data    string      `json:"data"`
	Level   int64       `json:"paranoia"`
}

// onlyDetected: the host blocks on a lower level than this rule has.
func (h *wafHit) onlyDetected(r hitRule) bool { return h.Level > 0 && r.Level > h.Level }

type hostException struct {
	wafException
	Host   int64
	Domain string
}

const (
	tabOverview   = "uebersicht"
	tabLog        = "protokoll"
	tabExceptions = "ausnahmen"
	tabSettings   = "einstellungen"

	maxAsked = 25  // hosts asked one by one for their exceptions
	maxHits  = 500 // the app does not give more
	hitsStep = 100
)

var (
	wafTabs    = []ui.Option{{Value: tabOverview, Label: "Übersicht"}, {Value: tabLog, Label: "Protokoll"}, {Value: tabExceptions, Label: "Ausnahmen"}, {Value: tabSettings, Label: "Einstellungen"}}
	wafPeriods = []ui.Option{{Value: "1", Label: "24 Stunden"}, {Value: "7", Label: "7 Tage"}, {Value: "30", Label: "30 Tage"}}
)

func newFirewallPage(page modules.Page) *firewallPage {
	return &firewallPage{Page: page, Tab: tabOverview, Days: "1", Limit: hitsStep, Settings: centralForm{NewMode: "detect"}, Central: formOf(tuningValues{}, nil)}
}

// ---- what the tabs show ------------------------------------------------------------------------

func (p *firewallPage) Render(c *live.Ctx) (templ.Component, error) {
	if !known(wafTabs, p.Tab) {
		p.Tab = tabOverview
	}
	if !known(wafPeriods, p.Days) {
		p.Days = "1"
	}
	if !known(wafActions, p.Action) {
		p.Action = ""
	}
	if p.status = wafStatus(c, &p.Page); p.status == nil {
		return firewallView(p), nil
	}
	// the overview only needs the names for its title
	if p.Tab != tabSettings && (p.Tab != tabOverview || p.Host != "") {
		var hosts []panelHost
		if p.Load(c, "/api/hosts", nil, &hosts) == nil {
			p.proxies = slices.DeleteFunc(hosts, func(h panelHost) bool { return h.Kind != "proxy" })
		}
	}
	switch p.Tab {
	case tabLog:
		p.loadHits(c)
	case tabExceptions:
		p.loadSettings(c)
		p.loadExceptions(c)
	case tabSettings:
		if p.failed = p.loadSettings(c); p.HasCentral && len(p.Groups) == 0 {
			p.Load(c, "/api/waf/groups", nil, &p.Groups)
		}
	default:
		days, _ := strconv.Atoi(p.Days)
		now := p.Now()
		query := url.Values{"from": {strconv.FormatInt(now.Add(-time.Duration(days)*24*time.Hour).UnixMilli(), 10)}, "to": {strconv.FormatInt(now.UnixMilli(), 10)}}
		if p.Host != "" {
			query.Set("host", p.Host)
		}
		if p.failed = p.Load(c, "/api/waf/stats", query, &p.stats); p.failed != nil {
			p.stats = nil
		}
	}
	return firewallView(p), nil
}

func (p *firewallPage) loadHits(c *live.Ctx) {
	query := url.Values{"limit": {strconv.FormatInt(p.Limit, 10)}}
	for _, f := range p.filters() {
		if v := strings.TrimSpace(*f.value); v != "" {
			query.Set(f.name, v)
		}
	}
	var raw json.RawMessage
	if p.failed = p.Load(c, "/api/waf/events", query, &raw); p.failed != nil {
		return
	}
	if json.Unmarshal(raw, &p.hits) != nil {
		var page struct {
			Items []wafHit `json:"items"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			p.failed = &modules.Failure{Text: err.Error()}
		}
		p.hits = page.Items
	}
}

func (p *firewallPage) loadExceptions(c *live.Ctx) {
	p.proxies = slices.DeleteFunc(p.proxies, func(h panelHost) bool { return h.WAF == nil || *h.WAF == "off" })
	if p.manyHosts = len(p.proxies) > maxAsked; p.manyHosts {
		return
	}
	for _, h := range p.proxies {
		var w hostWAF
		if p.Load(c, hostPath(h.ID)+"/waf", nil, &w) == nil {
			for _, e := range w.Exceptions {
				p.exempt = append(p.exempt, hostException{e, h.ID, h.name()})
			}
		}
	}
	slices.SortStableFunc(p.exempt, func(a, b hostException) int {
		return cmp.Or(cmp.Compare(a.Domain, b.Domain), cmp.Compare(len(a.Rule), len(b.Rule)), cmp.Compare(a.Rule, b.Rule))
	})
}

// loadSettings reads the central settings once. Without them (before 1.9.0) there is nothing to load.
func (p *firewallPage) loadSettings(c *live.Ctx) *modules.Failure {
	if p.Loaded || p.status.Targets == nil {
		return nil
	}
	var s wafSettings
	if f := p.Load(c, "/api/waf/settings", nil, &s); f != nil {
		return f
	}
	p.fill(s)
	return nil
}

func (p *firewallPage) fill(s wafSettings) {
	p.Settings = centralForm{Internal: s.Internal, Bypass: strings.Join(s.Bypass, "\n"), NewMode: s.NewMode}
	if !known(wafModes, s.NewMode) {
		p.Settings.NewMode = "detect"
	}
	p.Loaded, p.HasCentral = true, s.Central != nil
	if p.HasCentral {
		p.Defaults, p.Suggested, p.Exceptions = limitsOrNone(s.Defaults), s.Suggested, s.Exceptions
		p.Central = formOf(*s.Central, p.Defaults)
	}
}

// name of a host in a list, also when it has no domain.
func (h *panelHost) name() string {
	if len(h.Domains) == 0 {
		return "#" + strconv.FormatInt(h.ID, 10)
	}
	return h.Domains[0]
}

func (p *firewallPage) hostNames() []ui.Option {
	out := make([]ui.Option, 0, len(p.proxies))
	for _, h := range p.proxies {
		out = append(out, ui.Option{Value: strconv.FormatInt(h.ID, 10), Label: h.name()})
	}
	slices.SortStableFunc(out, func(a, b ui.Option) int { return cmp.Compare(a.Label, b.Label) })
	return out
}

func (p *firewallPage) hostName(id string) string {
	if name := ui.LabelOf(p.hostNames(), id); name != id {
		return name
	}
	return "Host " + id
}

// ---- actions -----------------------------------------------------------------------------------

type filterOf struct {
	name  string
	value *string
}

func (p *firewallPage) filters() []filterOf {
	return []filterOf{{"host", &p.Host}, {"rule", &p.Rule}, {"action", &p.Action}, {"ip", &p.IP}, {"country", &p.Country}, {"q", &p.Query}}
}

func (p *firewallPage) filtered() bool {
	return slices.ContainsFunc(p.filters(), func(f filterOf) bool { return *f.value != "" })
}

func (p *firewallPage) Updated(_ *live.Ctx, path string) error {
	if path == "central.paranoia" {
		p.Central.follow()
	}
	if slices.ContainsFunc(p.filters(), func(f filterOf) bool { return f.name == path }) {
		p.Limit = hitsStep
	}
	return nil
}

func (p *firewallPage) show(_ *live.Ctx, a live.Args) error {
	p.Tab = a.String(0)
	return nil
}

func (p *firewallPage) period(_ *live.Ctx, a live.Args) error {
	p.Days = a.String(0)
	return nil
}

// filterBy takes a rule, a host or an address as filter and shows the log with it.
func (p *firewallPage) filterBy(_ *live.Ctx, a live.Args) error {
	for _, f := range p.filters() {
		if f.name == a.String(0) {
			*f.value = a.String(1)
			p.Limit, p.Tab = hitsStep, tabLog
		}
	}
	return nil
}

func (p *firewallPage) clearFilters(*live.Ctx, live.Args) error {
	for _, f := range p.filters() {
		*f.value = ""
	}
	p.Limit = hitsStep
	return nil
}

func (p *firewallPage) older(*live.Ctx, live.Args) error {
	p.Limit = min(maxHits, p.Limit+hitsStep)
	return nil
}

// newException opens the dialog. The exception is as narrow as the app allows: for the part of the request
// the rule hit, when it can be named.
func (p *firewallPage) newException(c *live.Ctx, a live.Args) error {
	c.ClearErrors()
	e := &exceptionForm{Host: a.Int(0), Domain: a.String(1), Rule: modules.Num(a.String(2)), Path: pathPrefix(a.String(3)), Scope: "host"}
	if p.status = wafStatus(c, &p.Page); p.status != nil {
		p.loadSettings(c) // "Für alle Hosts" is only there with central settings
		if target := a.String(4); p.status.Targets != nil && target != "" && len(*p.status.Targets) > 0 {
			e.Target = exceptionTarget(target, *p.status.Targets)
			if e.UseTarget = e.Target != ""; !e.UseTarget {
				e.Hint = target
			}
		}
	}
	p.Exception = e
	return nil
}

func (p *firewallPage) cancel(*live.Ctx, live.Args) error {
	p.Exception = nil
	return nil
}

var listEntry = regexp.MustCompile(`^exceptions\.\d+\.`)

func (p *firewallPage) saveException(c *live.Ctx, _ live.Args) error {
	e := p.Exception
	if e == nil {
		return nil
	}
	c.ClearErrors()
	rule := strings.TrimSpace(string(e.Rule))
	if !excludable(rule) {
		c.Errors.Add("exception.rule_id", "Für diese Regel gibt es keine Ausnahme: Sie wertet die Punktzahl aus, eine Ausnahme schaltet den Schutz auf dem Pfad ganz ab.")
		return nil
	}
	path, target := strings.TrimSpace(e.Path), ""
	body := map[string]any{"rule_id": modules.Num(rule).Typed(), "path_prefix": path, "note": strings.TrimSpace(e.Note)}
	if e.UseTarget {
		target = strings.TrimSpace(e.Target)
	}
	if target != "" {
		body["target"] = target
	}
	to, where, who := hostPath(e.Host)+"/waf/exceptions", " für den ganzen Host", e.Domain
	central := p.HasCentral && e.Scope == "all"
	if central {
		to, where, who = "/api/waf/settings/exceptions", " überall", "alle Hosts"
	}
	if path != "" {
		where = " unter " + path
	}
	if target != "" {
		where += ", nur " + target
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: to, Body: body, Done: "Ausnahme angelegt: Regel " + rule + where + " (" + who + ").",
		Field: func(field string) string { return "exception." + listEntry.ReplaceAllString(field, "") }})
	if res == nil {
		nameLines(c.Errors)
		return err
	}
	p.Exception = nil
	if central {
		var made wafException
		if err := res.JSON(&made); err != nil {
			return err
		}
		p.Exceptions = append(p.Exceptions, made)
	}
	return nil
}

func (p *firewallPage) saveSettings(c *live.Ctx, _ live.Args) error {
	if !p.Loaded { // the app replaces what it has: without reading it first, that would be lost
		return nil
	}
	c.ClearErrors()
	body := map[string]any{"use_internal_networks": p.Settings.Internal, "bypass_cidrs": textLines(p.Settings.Bypass)}
	if p.HasCentral {
		body["new_host_mode"], body["central"] = p.Settings.NewMode, p.Central.body(p.Defaults)
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/waf/settings", Body: body, Done: "Einstellungen gespeichert.", Field: func(field string) string {
		if strings.HasPrefix(field, "central.") {
			return field
		}
		return "settings." + field
	}})
	if res == nil {
		nameLines(c.Errors)
		return err
	}
	var s wafSettings
	if err := res.JSON(&s); err != nil {
		return err
	}
	p.fill(s)
	return nil
}

func (p *firewallPage) deleteCentralException(c *live.Ctx, a live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/waf/settings/exceptions/%s", a.String(0)), Done: "Ausnahme gelöscht.", Field: modules.Under("settings.")})
	if res != nil {
		p.Exceptions = without(p.Exceptions, a.String(0))
	}
	return err
}

func (p *firewallPage) deleteHostException(c *live.Ctx, a live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: hostPath(a.Int(0)) + modules.Path("/waf/exceptions/%s", a.String(1)), Done: "Ausnahme gelöscht.", Field: modules.Under("settings.")})
	return err
}
