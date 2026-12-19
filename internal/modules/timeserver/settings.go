package timeserver

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// settings come in sections; each one saves only its own values.
type settings struct {
	wizard
	Server  serverForm `live:"server"`
	Values  valuesForm `live:"s"`
	DNSName string     `live:"dnsName"`
	Loaded  bool       `live:"loaded,locked"` // before that nothing may be saved
	Failed  string     `live:"loadError,locked"`
	Open    bool       `live:"wizardOpen,locked"`

	saved  *network
	around *defaults
	dns    *automation.TimeDNS
	state  string // of the server
}

// serverForm are the settings of the NTP server; the networks stand one per line.
type serverForm struct {
	Enabled   bool      `json:"enabled"`
	Allow     string    `json:"allow"`
	Deny      string    `json:"deny"`
	RateLimit rateLimit `json:"ratelimit"`
	Local     fallback  `json:"local"`
}

type rateLimit struct {
	Enabled  bool        `json:"enabled"`
	Interval modules.Num `json:"interval"`
	Burst    modules.Num `json:"burst"`
	Leak     modules.Num `json:"leak"`
}

// fallback answers from the own clock when there is no source.
type fallback struct {
	Enabled bool        `json:"enabled"`
	Stratum modules.Num `json:"stratum"`
	Orphan  bool        `json:"orphan"`
}

// serverConfig is /api/server. "nts" in it is reserved for later and never sent back.
type serverConfig struct {
	Enabled   bool      `json:"enabled"`
	Allow     []string  `json:"allow"`
	Deny      []string  `json:"deny"`
	RateLimit rateLimit `json:"ratelimit"`
	Local     fallback  `json:"local"`
	Restarted bool      `json:"restarted"`
}

func (s serverConfig) form() serverForm {
	return serverForm{s.Enabled, strings.Join(s.Allow, "\n"), strings.Join(s.Deny, "\n"), s.RateLimit, s.Local}
}

// valuesForm are the settings of the app.
type valuesForm struct {
	MinSources  modules.Num `json:"min_sources"`
	OffsetWarn  modules.Num `json:"offset_warn_ms"`
	Grace       modules.Num `json:"unsync_grace_minutes"`
	Unreachable modules.Num `json:"source_unreachable_minutes"`
	Days        modules.Num `json:"stats_days"`
	Resolve     bool        `json:"resolve_client_names"`
}

func (p *settings) Mount(c *live.Ctx) error { return p.retry(c, nil) }

// retry reads everything, again after it failed.
func (p *settings) retry(c *live.Ctx, _ live.Args) error {
	if p.Loaded {
		return nil
	}
	var server serverConfig
	var values valuesForm
	p.Failed = ""
	for _, f := range []*modules.Failure{p.Load(c, "/api/server", nil, &server), p.Load(c, "/api/settings", nil, &values)} {
		if f != nil {
			p.Failed = f.Text
			return nil
		}
	}
	p.Server, p.Values, p.Loaded = server.form(), values, true
	if n, _, _ := p.network(c); n != nil {
		p.DNSName = n.DNSName
	}
	return nil
}

func (p *settings) Render(c *live.Ctx) (templ.Component, error) {
	if !p.Loaded {
		return settingsView(p), nil
	}
	if p.saved, p.around, _ = p.network(c); p.saved != nil {
		p.dns = timeDNS(c, &p.Page, p.saved.DNSName)
	}
	var st status
	p.Load(c, "/api/status", nil, &st) // without it there is just no state
	p.state = st.Server.State
	return settingsView(p), nil
}

// ---- server ------------------------------------------------------------------------------------

var (
	separators = regexp.MustCompile(`[\s,]+`)
	listField  = regexp.MustCompile(`^(allow|deny)\.\d+$`)
)

func lines(text string) []string {
	out := []string{}
	for _, l := range separators.Split(text, -1) {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// saveServer saves one section: access, ratelimit or local.
func (p *settings) saveServer(c *live.Ctx, args live.Args) error {
	if !p.Loaded {
		return nil
	}
	var body map[string]any
	var done string
	f, section := p.Server, args.String(0)
	switch section {
	case "access":
		body = map[string]any{"enabled": f.Enabled, "allow": lines(f.Allow), "deny": lines(f.Deny)}
		done = "Zugriff gespeichert."
	case "ratelimit":
		r := f.RateLimit
		body = map[string]any{"ratelimit": map[string]any{"enabled": r.Enabled, "interval": r.Interval.Typed(), "burst": r.Burst.Typed(), "leak": r.Leak.Typed()}}
		done = "Ratenlimit gespeichert."
	case "local":
		body = map[string]any{"local": map[string]any{"enabled": f.Local.Enabled, "stratum": f.Local.Stratum.Typed(), "orphan": f.Local.Orphan}}
		done = "Rückfallebene gespeichert."
	default:
		return nil
	}
	for key := range body {
		modules.Forget(c, "server."+key)
	}
	// "allow.2" is a line of the field "allow"
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/server", Body: body,
		Field: func(f string) string { return "server." + listField.ReplaceAllString(f, "$1") }})
	if res == nil {
		return err
	}
	var answer serverConfig
	if err := res.JSON(&answer); err != nil {
		return err
	}
	switch saved := answer.form(); section {
	case "access":
		p.Server.Enabled, p.Server.Allow, p.Server.Deny = saved.Enabled, saved.Allow, saved.Deny
	case "ratelimit":
		p.Server.RateLimit = saved.RateLimit
	case "local":
		p.Server.Local = saved.Local
	}
	if answer.Restarted {
		done += " chronyd wurde neu gestartet."
	}
	c.Notice("success", done)
	return nil
}

// ---- network -----------------------------------------------------------------------------------

func (p *settings) openWizard(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if failed := p.open(c); failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	p.Open = true
	return nil
}

func (p *settings) closeWizard(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Open, p.Checks = false, nil
	return nil
}

func (p *settings) saveAddress(c *live.Ctx, _ live.Args) error {
	ok, err := p.saveNetwork(c)
	if ok {
		p.Open, p.DNSName = false, p.Net.DNSName
	}
	return err
}

// removeNetwork takes the address away; PK95 Time then only keeps its own clock in step.
func (p *settings) removeNetwork(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: "/api/network", Field: modules.Under("")})
	if res == nil {
		return err
	}
	p.Open = false
	note, err := dnsNote(c, &p.Page)
	c.Notice("success", "Adresse entfernt. PK95 Time gleicht nur noch die Uhr ab und beantwortet keine Anfragen."+note)
	return err
}

// saveDNSName saves only the name; the other values go along as they are, so nothing restarts.
func (p *settings) saveDNSName(c *live.Ctx, _ live.Args) error {
	c.ClearErrors("dns_name")
	n, _, failed := p.network(c)
	if failed != nil {
		c.Notice("error", failed.Text)
		return nil
	}
	n.IPMode, n.DNSName = modeOf(n.IPMode), nameOf(p.DNSName)
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/network", Body: n, Field: modules.Under("")})
	if res == nil {
		return err
	}
	saved := *n
	if err := res.JSON(&saved); err != nil {
		return err
	}
	p.DNSName = saved.DNSName
	done := "DNS-Name gespeichert."
	if n.DNSName == "" {
		done = "DNS-Name entfernt."
	}
	note, err := dnsNote(c, &p.Page)
	c.Notice("success", done+note)
	return err
}

// ---- settings of the app -----------------------------------------------------------------------

func (p *settings) saveSettings(c *live.Ctx, _ live.Args) error {
	if !p.Loaded {
		return nil
	}
	modules.Forget(c, "s")
	v := p.Values
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Field: modules.Under("s."), Done: "Einstellungen gespeichert.",
		Body: map[string]any{"min_sources": v.MinSources.Typed(), "offset_warn_ms": v.OffsetWarn.Typed(), "unsync_grace_minutes": v.Grace.Typed(),
			"source_unreachable_minutes": v.Unreachable.Typed(), "stats_days": v.Days.Typed(), "resolve_client_names": v.Resolve}})
	if res == nil {
		return err
	}
	var saved valuesForm
	if err := res.JSON(&saved); err != nil {
		return err
	}
	p.Values = saved
	return nil
}
