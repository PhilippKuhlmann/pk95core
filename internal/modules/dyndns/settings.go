package dyndns

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// settings come in sections; each one saves only its own values.
type settings struct {
	page
	Values settingsForm    `live:"s"`
	Loaded bool            `live:"loaded,locked"` // before that nothing may be saved
	Failed string          `live:"loadError,locked"`
	Secret modules.Secrets `live:"secret,locked"` // the password of the FRITZ!Box
	Result *fritzResult    `live:"fritzResult,locked"`

	around *interfaces
}

// settingsForm are the fields; the services stand one per line, the sources in the order they are asked.
type settingsForm struct {
	Interval      modules.Num `json:"check_interval_minutes"`
	Refresh       modules.Num `json:"force_update_days"`
	MaxUpdates    modules.Num `json:"max_updates_per_day"`
	History       modules.Num `json:"history_days"`
	Verify        bool        `json:"dns_verify"`
	IPv4Sources   []string    `json:"ipv4_sources"`
	IPv4Services  string      `json:"ipv4_services"`
	IPv6Sources   []string    `json:"ipv6_sources"`
	IPv6Services  string      `json:"ipv6_services"`
	IPv6Interface string      `json:"ipv6_interface"`
	FritzBox      fritzBox    `json:"fritzbox"`
}

type fritzBox struct {
	URL  string `json:"url"`
	Mode string `json:"mode"`
	User string `json:"username"`
}

// settingsAnswer is /api/settings.
type settingsAnswer struct {
	Interval      modules.Num `json:"check_interval_minutes"`
	Refresh       modules.Num `json:"force_update_days"`
	MaxUpdates    modules.Num `json:"max_updates_per_day"`
	History       modules.Num `json:"history_days"`
	Verify        bool        `json:"dns_verify"`
	IPv4Sources   []string    `json:"ipv4_sources"`
	IPv4Services  []string    `json:"ipv4_services"`
	IPv6Sources   []string    `json:"ipv6_sources"`
	IPv6Services  []string    `json:"ipv6_services"`
	IPv6Interface string      `json:"ipv6_interface"`
	FritzBox      struct {
		fritzBox
		Password struct {
			Set bool `json:"set"`
		} `json:"password"`
	} `json:"fritzbox"`
}

func (a settingsAnswer) form() settingsForm {
	return settingsForm{a.Interval, a.Refresh, a.MaxUpdates, a.History, a.Verify, a.IPv4Sources, strings.Join(a.IPv4Services, "\n"),
		a.IPv6Sources, strings.Join(a.IPv6Services, "\n"), a.IPv6Interface, a.FritzBox.fritzBox}
}

func (a settingsAnswer) secret() modules.Secrets {
	if a.FritzBox.Password.Set {
		return modules.Secrets{"password": ui.SecretSet}
	}
	return modules.Secrets{}
}

// fritzResult is the answer of the FRITZ!Box to the saved settings.
type fritzResult struct {
	OK      bool   `json:"ok"`
	IPv4    string `json:"ipv4"`
	Prefix  string `json:"ipv6_prefix"`
	Message string `json:"message"`
}

// interfaces is /api/interfaces: the network of this container.
type interfaces struct {
	Default string      `json:"default_ipv6_interface"`
	List    []netDevice `json:"interfaces"`
	Preview string      `json:"preview"` // the address with an interface id
}

type netDevice struct {
	Name string `json:"name"`
	IPv6 []struct {
		Address string   `json:"address"`
		Length  int      `json:"prefix_len"`
		Flags   []string `json:"flags"`
		Usable  bool     `json:"usable"`
	} `json:"ipv6"`
}

func (i *interfaces) find(name string) *netDevice {
	for k := range i.List {
		if i.List[k].Name == name {
			return &i.List[k]
		}
	}
	return nil
}

// standard is the interface the app takes by itself.
func (p *settings) standard() string { return p.around.Default }

var (
	// where an address can come from
	ipv4Sources = []ui.Option{{Value: "http", Label: "Webdienste"}, {Value: "fritzbox", Label: "FRITZ!Box"}}
	ipv6Sources = []ui.Option{{Value: "interface", Label: "Netzwerkschnittstelle des LXC"}, {Value: "http", Label: "Webdienste"}, {Value: "fritzbox", Label: "FRITZ!Box (nur Präfix)"}}

	fritzModes = []ui.Option{{Value: "igd", Label: "UPnP (ohne Anmeldung)"}, {Value: "tr064", Label: "TR-064 (mit Anmeldung)"}}

	flags = []ui.Option{{Value: "temporary", Label: "temporär"}, {Value: "deprecated", Label: "veraltet"}, {Value: "tentative", Label: "vorläufig"}, {Value: "stable", Label: "stabil"}}

	listField = regexp.MustCompile(`^(ipv[46]_(?:services|sources))\.\d+$`)
)

// unused says why an address of an interface is not taken.
func unused(of []string) string {
	words := make([]string, len(of))
	for i, f := range of {
		words[i] = ui.LabelOf(flags, f)
	}
	if len(words) == 0 {
		return "(nicht genutzt)"
	}
	return "(nicht genutzt: " + strings.Join(words, ", ") + ")"
}

// sources are all a family can have and those that are switched on, in their order.
func (p *settings) sources(family string) (all []ui.Option, on *[]string) {
	switch family {
	case "ipv4":
		return ipv4Sources, &p.Values.IPv4Sources
	case "ipv6":
		return ipv6Sources, &p.Values.IPv6Sources
	}
	return nil, nil
}

func (p *settings) Mount(c *live.Ctx) error { return p.retry(c, nil) }

// retry reads everything, again after it failed.
func (p *settings) retry(c *live.Ctx, _ live.Args) error {
	if p.Loaded {
		return nil
	}
	var a settingsAnswer
	if failed := p.Load(c, "/api/settings", nil, &a); failed != nil {
		p.Failed = failed.Text
		return nil
	}
	p.Values, p.Secret, p.Loaded, p.Failed = a.form(), a.secret(), true, ""
	return nil
}

func (p *settings) Render(c *live.Ctx) (templ.Component, error) {
	var found interfaces
	if p.Loaded && p.Load(c, "/api/interfaces", nil, &found) == nil {
		p.around = &found
	}
	return settingsView(p), nil
}

// lines are the services without empty lines.
func lines(text string) []string {
	out := []string{}
	for _, l := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func orNone(list []string) []string { return append([]string{}, list...) }

// save saves one section: check, ipv4, ipv6 or fritzbox. The last one also gets a typed password.
func (p *settings) save(c *live.Ctx, args live.Args) error {
	if !p.Loaded {
		return nil
	}
	var body map[string]any
	var done string
	v, section := p.Values, args.String(0)
	switch section {
	case "check":
		body = map[string]any{"check_interval_minutes": v.Interval.Typed(), "force_update_days": v.Refresh.Typed(), "max_updates_per_day": v.MaxUpdates.Typed(),
			"history_days": v.History.Typed(), "dns_verify": v.Verify}
		done = "Prüfung gespeichert."
	case "ipv4":
		body = map[string]any{"ipv4_sources": orNone(v.IPv4Sources), "ipv4_services": lines(v.IPv4Services)}
		done = "IPv4-Quellen gespeichert."
	case "ipv6":
		body = map[string]any{"ipv6_sources": orNone(v.IPv6Sources), "ipv6_services": lines(v.IPv6Services), "ipv6_interface": v.IPv6Interface}
		done = "IPv6-Einstellungen gespeichert."
	case "fritzbox":
		box := map[string]any{"url": strings.TrimSpace(v.FritzBox.URL), "mode": v.FritzBox.Mode, "username": strings.TrimSpace(v.FritzBox.User)}
		if password, ok := p.Secret.Body("password", modules.Typed(args, 1)); ok {
			box["password"] = password
		}
		body = map[string]any{"fritzbox": box}
		done = "FRITZ!Box gespeichert."
	default:
		return nil
	}
	for key := range body {
		modules.Forget(c, "s."+key)
	}
	// "ipv4_services.2" is a line of the field, "ipv6_sources.1" one of the list
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Body: body, Done: done,
		Field: func(f string) string { return "s." + listField.ReplaceAllString(f, "$1") }})
	if res == nil {
		return err
	}
	var a settingsAnswer
	if err := res.JSON(&a); err != nil {
		return err
	}
	now, saved := &p.Values, a.form() // what is typed in the other sections stays
	switch section {
	case "check":
		now.Interval, now.Refresh, now.MaxUpdates, now.History, now.Verify = saved.Interval, saved.Refresh, saved.MaxUpdates, saved.History, saved.Verify
	case "ipv4":
		now.IPv4Sources, now.IPv4Services = saved.IPv4Sources, saved.IPv4Services
	case "ipv6":
		now.IPv6Sources, now.IPv6Services, now.IPv6Interface = saved.IPv6Sources, saved.IPv6Services, saved.IPv6Interface
	case "fritzbox":
		now.FritzBox, p.Secret = saved.FritzBox, a.secret()
	}
	return nil
}

// ---- sources -----------------------------------------------------------------------------------

// toggleSource switches a source (family, id) on as the last one, or off.
func (p *settings) toggleSource(_ *live.Ctx, args live.Args) error {
	all, on := p.sources(args.String(0))
	id := args.String(1)
	if !offers(all, id) {
		return nil
	}
	if i := slices.Index(*on, id); i >= 0 {
		*on = slices.Delete(slices.Clone(*on), i, i+1)
	} else {
		*on = append(*on, id)
	}
	return nil
}

// moveSource moves a source (family, id) up with -1 or down with 1.
func (p *settings) moveSource(_ *live.Ctx, args live.Args) error {
	_, on := p.sources(args.String(0))
	if on == nil {
		return nil
	}
	list, step := *on, 1
	if args.Int(2) < 0 {
		step = -1
	}
	if i := slices.Index(list, args.String(1)); i >= 0 && i+step >= 0 && i+step < len(list) {
		list[i], list[i+step] = list[i+step], list[i]
	}
	return nil
}

// ---- FRITZ!Box ---------------------------------------------------------------------------------

func (p *settings) changePassword(_ *live.Ctx, _ live.Args) error {
	p.Secret.Turn("password", ui.SecretOpen)
	return nil
}

func (p *settings) clearPassword(_ *live.Ctx, _ live.Args) error {
	p.Secret.Turn("password", ui.SecretCleared)
	return nil
}

func (p *settings) keepPassword(c *live.Ctx, _ live.Args) error {
	p.Secret.Turn("password", ui.SecretSet)
	c.ClearErrors("s.fritzbox.password")
	return nil
}

func (p *settings) testFritzbox(c *live.Ctx, _ live.Args) error {
	p.Result = nil
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/settings/fritzbox/test"})
	if res == nil {
		return err
	}
	var r fritzResult
	if err := res.JSON(&r); err != nil {
		return err
	}
	p.Result = &r
	return nil
}
