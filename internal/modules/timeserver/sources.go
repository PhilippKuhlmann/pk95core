package timeserver

import (
	"cmp"
	"fmt"
	"math/bits"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// sources are the servers the clock is measured against, with the live data of each, and the form to add
// or change one. Changes take effect at once, without a restart.
type sources struct {
	modules.Page
	Editing string     `live:"editing,locked"` // "" = closed, "new" or the id of the source
	Form    sourceForm `live:"form"`
	Tested  *tested    `live:"tested,locked"` // the last test

	known *modules.Kept[preset]

	failed   *modules.Failure
	items    []source
	minimum  int // sources chrony wants to reach
	presets  []preset
	used     []string // presets that are sources already, without the one being edited
	warnings []modules.Warning
}

// sourceForm are the fields of a source; the app uses the same names.
type sourceForm struct {
	Kind       string      `json:"kind"`
	Preset     string      `json:"preset"`
	Address    string      `json:"address"`
	Name       string      `json:"name"`
	NTS        bool        `json:"nts"`
	Iburst     bool        `json:"iburst"`
	Prefer     bool        `json:"prefer"`
	MaxSources modules.Num `json:"max_sources"`
	MinPoll    modules.Num `json:"min_poll"`
	MaxPoll    modules.Num `json:"max_poll"`
	Enabled    bool        `json:"enabled"`
}

func blankSource() sourceForm {
	return sourceForm{Kind: "preset", Iburst: true, MaxSources: "4", MinPoll: "6", MaxPoll: "10", Enabled: true}
}

type source struct {
	sourceForm
	ID      int64    `json:"id"`
	State   string   `json:"state"`
	Servers []server `json:"servers"`
}

// server is one the name of a source led to.
type server struct {
	Name    string   `json:"name"`
	Address string   `json:"address"`
	State   string   `json:"state"`
	Stratum int      `json:"stratum"`
	Poll    *float64 `json:"poll_s"`
	Reach   int      `json:"reach"` // the last eight polls as bits, the newest is the lowest
	LastRx  *float64 `json:"last_rx_s"`
	Offset  *float64 `json:"offset_ms"`
	Error   *float64 `json:"error_ms"`
	NTS     *struct {
		OK       bool `json:"ok"`
		Cookies  int  `json:"cookies"`
		Failures int  `json:"ke_failures"`
	} `json:"nts"`
}

// tested is the answer of a server that was tried out.
type tested struct {
	Host    string   `json:"host"`
	OK      bool     `json:"ok"`
	Address string   `json:"address"`
	Stratum int      `json:"stratum"`
	Offset  *float64 `json:"offset_ms"`
	Delay   float64  `json:"delay_ms"`
	NTS     bool     `json:"nts"`
	Message string   `json:"message"`
}

var (
	sourceStates = modules.States{"ok": {"Erreichbar", "green"}, "pending": {"Wartet auf Antwort", "blue"}, "unreachable": {"Nicht erreichbar", "rose"},
		"nts_failed": {"NTS fehlgeschlagen", "rose"}, "disabled": {"Ausgeschaltet", "gray"}}

	selectStates = modules.States{"selected": {"Ausgewählt", "green"}, "candidate": {"Kandidat", "blue"}, "outlier": {"Ausreißer", "amber"},
		"falseticker": {"Falschläufer", "rose"}, "unusable": {"Unbrauchbar", "gray"}, "unreachable": {"Nicht erreichbar", "rose"}}

	kinds     = []ui.Option{{Value: "preset", Label: "Vorlage"}, {Value: "pool", Label: "Pool"}, {Value: "server", Label: "Server"}}
	longKinds = []ui.Option{{Value: "preset", Label: "Vorlage (bekannte öffentliche Zeitserver)"}, {Value: "pool", Label: "Pool (ein Name, mehrere wechselnde Server)"},
		{Value: "server", Label: "Einzelner Server (Name oder IP-Adresse)"}}

	// distances between two polls; chrony takes them as powers of two
	polls = []ui.Option{{Value: "4", Label: "16 s"}, {Value: "5", Label: "32 s"}, {Value: "6", Label: "64 s"}, {Value: "7", Label: "128 s"}, {Value: "8", Label: "256 s (4 min)"},
		{Value: "9", Label: "512 s (9 min)"}, {Value: "10", Label: "1024 s (17 min)"}, {Value: "11", Label: "2048 s (34 min)"}, {Value: "12", Label: "4096 s (68 min)"},
		{Value: "13", Label: "8192 s (2,3 h)"}, {Value: "14", Label: "16384 s (4,6 h)"}, {Value: "15", Label: "32768 s (9 h)"}, {Value: "16", Label: "65536 s (18 h)"}, {Value: "17", Label: "131072 s (36 h)"}}

	sourceWarnings = []string{"mixed_smear", "few_sources", "source_unreachable", "unsynced", "local"}
)

func (p *sources) Render(c *live.Ctx) (templ.Component, error) {
	var failed *modules.Failure
	p.items, p.minimum, p.failed = p.list(c)
	if p.presets, failed = p.known.Get(c, &p.Page); p.failed == nil {
		p.failed = failed
	}
	for _, s := range p.items {
		if s.Kind == "preset" && (p.Editing == "" || p.Editing == "new" || s.Preset != p.Form.Preset) {
			p.used = append(p.used, s.Preset)
		}
	}
	var st status
	p.Load(c, "/api/status", nil, &st) // without it there are just no warnings
	p.warnings = warnings(st.Warnings, sourceWarnings...)
	return sourcesView(p), nil
}

func (p *sources) list(c *live.Ctx) ([]source, int, *modules.Failure) {
	var list struct {
		Items   []source `json:"items"`
		Minimum int      `json:"min_sources"`
	}
	f := p.Load(c, "/api/sources", nil, &list)
	return list.Items, max(1, list.Minimum), f
}

// find is the preset with this id, an empty one when there is none.
func find(list []preset, id string) preset {
	for _, p := range list {
		if p.ID == id {
			return p
		}
	}
	return preset{}
}

// first is the address to test a preset with.
func (p preset) first() string {
	if len(p.Servers) == 0 {
		return ""
	}
	return p.Servers[0]
}

// label is the name shown for a source: its name, else the one of the preset, else the address.
func (f sourceForm) label(presets []preset) string {
	if name := strings.TrimSpace(f.Name); name != "" {
		return name
	}
	if f.Kind == "preset" {
		return cmp.Or(find(presets, f.Preset).Name, f.Preset)
	}
	return f.Address
}

func (f sourceForm) pool(presets []preset) bool {
	return f.Kind == "pool" || f.Kind == "preset" && find(presets, f.Preset).Pool
}

func (s source) sub(presets []preset) string {
	switch s.Kind {
	case "preset":
		if servers := find(presets, s.Preset).Servers; len(servers) > 0 {
			return "Vorlage: " + strings.Join(servers, ", ")
		}
		return "Vorlage"
	case "pool":
		return fmt.Sprintf("Pool %s · bis zu %s Server", s.Address, s.MaxSources)
	}
	return "Server " + s.Address
}

func (s server) reached() string {
	return fmt.Sprintf("%d von 8 letzten Abfragen beantwortet", bits.OnesCount8(uint8(s.Reach)))
}

func (s server) lastRx() string {
	if s.LastRx == nil {
		return "noch keine Antwort"
	}
	return "vor " + seconds(*s.LastRx)
}

// ---- actions -----------------------------------------------------------------------------------

func (p *sources) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	presets, _ := p.known.Get(c, &p.Page)
	list, _, _ := p.list(c)
	p.Form, p.Editing = blankSource(), "new"
	free := slices.IndexFunc(presets, func(k preset) bool {
		return !slices.ContainsFunc(list, func(s source) bool { return s.Kind == "preset" && s.Preset == k.ID })
	})
	if free < 0 {
		p.Form.Kind = "pool"
		return nil
	}
	p.Form.Preset = presets[free].ID
	return nil
}

// get reads a source; nil when that did not work.
func (p *sources) get(c *live.Ctx, id int64) (*sourceForm, error) {
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: fmt.Sprintf("/api/sources/%d", id), Field: modules.Under("")})
	if res == nil {
		return nil, err
	}
	form := blankSource()
	if err := res.JSON(&form); err != nil {
		return nil, err
	}
	if n := form.MaxSources.Int(); n == nil || *n == 0 {
		form.MaxSources = "4"
	}
	return &form, nil
}

func (p *sources) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	form, err := p.get(c, args.Int(0))
	if form == nil {
		return err
	}
	p.Form, p.Editing = *form, strconv.FormatInt(args.Int(0), 10)
	return nil
}

func (p *sources) Updated(c *live.Ctx, path string) error {
	switch path {
	case "form.kind":
		if p.Editing == "new" {
			if !slices.ContainsFunc(kinds, func(o ui.Option) bool { return o.Value == p.Form.Kind }) {
				p.Form.Kind = "server"
			}
			p.Form.NTS = false
			c.ClearErrors()
		}
	case "form.preset":
		presets, _ := p.known.Get(c, &p.Page)
		p.Form.NTS = p.Form.NTS && find(presets, p.Form.Preset).NTS
	}
	return nil
}

func (p *sources) cancel(c *live.Ctx, _ live.Args) error {
	p.Editing = ""
	c.ClearErrors()
	return nil
}

func (p *sources) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	presets, _ := p.known.Get(c, &p.Page)
	label, isNew := p.Form.label(presets), p.Editing == "new"
	r := modules.Request{Method: http.MethodPut, Path: modules.Path("/api/sources/%s", p.Editing), Body: p.Form.body(isNew, presets), Done: "Zeitquelle „" + label + "“ gespeichert."}
	if isNew {
		r.Method, r.Path, r.Done = http.MethodPost, "/api/sources", "Zeitquelle „"+label+"“ angelegt. chrony fragt sie gleich ab."
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

// body is what the app gets. The kind and the preset cannot change later, presets have no address, and
// only pools have a number of servers.
func (f sourceForm) body(isNew bool, presets []preset) map[string]any {
	body := map[string]any{"name": strings.TrimSpace(f.Name), "nts": f.NTS, "iburst": f.Iburst, "prefer": f.Prefer,
		"min_poll": f.MinPoll.Typed(), "max_poll": f.MaxPoll.Typed(), "enabled": f.Enabled}
	if isNew {
		body["kind"] = f.Kind
		if f.Kind == "preset" {
			body["preset"] = f.Preset
		}
	}
	if f.Kind != "preset" {
		body["address"] = nameOf(f.Address)
	}
	if f.pool(presets) {
		body["max_sources"] = f.MaxSources.Typed()
	}
	return body
}

// toggle is the switch of a source: its id, whether it is on, its name.
func (p *sources) toggle(c *live.Ctx, args live.Args) error {
	id, on := args.Int(0), args.Bool(1)
	prefix := fmt.Sprintf("toggle.%d.", id)
	c.ClearErrors(prefix + "enabled")
	done := "eingeschaltet."
	if on {
		done = "ausgeschaltet."
	}
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: fmt.Sprintf("/api/sources/%d", id), Body: map[string]any{"enabled": !on},
		Field: modules.Under(prefix), Done: "Zeitquelle „" + args.String(2) + "“ " + done})
	return err
}

func (p *sources) delete(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: fmt.Sprintf("/api/sources/%d", args.Int(0)), Field: modules.Under(""),
		Done: "Zeitquelle „" + args.String(1) + "“ gelöscht."})
	return err
}

// test is "Testen" of a source; of a preset the first server is asked.
func (p *sources) test(c *live.Ctx, args live.Args) error {
	form, err := p.get(c, args.Int(0))
	if form == nil {
		return err
	}
	address := form.Address
	if form.Kind == "preset" {
		presets, _ := p.known.Get(c, &p.Page)
		address = find(presets, form.Preset).first()
	}
	return p.probe(c, address, form.NTS, "")
}

// testForm is "Testen" in the form, before the source is saved.
func (p *sources) testForm(c *live.Ctx, _ live.Args) error {
	address := strings.ToLower(strings.TrimSpace(p.Form.Address))
	if p.Form.Kind == "preset" {
		presets, _ := p.known.Get(c, &p.Page)
		address = find(presets, p.Form.Preset).first()
	}
	if address == "" {
		c.Errors.Add("form.address", "Bitte einen Namen oder eine IP-Adresse angeben.")
		return nil
	}
	return p.probe(c, address, p.Form.NTS, "form.")
}

func (p *sources) probe(c *live.Ctx, address string, nts bool, prefix string) error {
	p.Tested = nil
	if address == "" {
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/sources/test", Body: map[string]any{"address": address, "nts": nts},
		Field: modules.Under(prefix), Limit: 15 * time.Second})
	if res == nil {
		return err
	}
	t := tested{Host: address}
	if err := res.JSON(&t); err != nil {
		return err
	}
	p.Tested = &t
	return nil
}

func (p *sources) closeTest(_ *live.Ctx, _ live.Args) error {
	p.Tested = nil
	return nil
}
