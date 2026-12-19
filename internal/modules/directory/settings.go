package directory

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// setting is something a policy can set, as the catalog of the app describes it.
type setting struct {
	Key      string          `json:"key"`
	Type     string          `json:"type"`  // bool, int, enum, string, text, scripts
	Scope    string          `json:"scope"` // computer or user
	Group    string          `json:"group"`
	Label    string          `json:"label"`
	Help     string          `json:"help"`
	Unit     string          `json:"unit"`
	Pattern  string          `json:"pattern"`
	Min      json.RawMessage `json:"min"`
	Max      json.RawMessage `json:"max"`
	Options  []choice        `json:"options"`
	Editions []string        `json:"editions"` // of Windows it works on, none = all
}

type choice struct {
	Value    json.RawMessage `json:"value"` // goes back to the app as it came
	Label    string          `json:"label"`
	Editions []string        `json:"editions"`
}

// values are what stands in the form for each setting: a text ("" = not configured), for bool "1" or "0",
// for scripts a list.
type values map[string]any

type script struct {
	Path       string `json:"path"`
	Parameters string `json:"parameters"`
}

// other is how much the Windows tools have set in a policy.
type other struct {
	Computer   int      `json:"computer"`
	User       int      `json:"user"`
	Extensions []string `json:"extensions"`
}

func (o *other) all() int { return o.Computer + o.User }

func (o *other) in(scope string) int {
	if scope == userScope {
		return o.User
	}
	return o.Computer
}

// note says what else is in a policy. What has no scope stands in the tab of the computer.
func (o *other) note(tab string) string {
	unknown := o.all() == 0 && len(o.Extensions) > 0 && tab == computerScope
	if o.in(tab) == 0 && !unknown {
		return ""
	}
	names := ""
	if len(o.Extensions) > 0 {
		names = " (" + strings.Join(o.Extensions, ", ") + ")"
	}
	return fmt.Sprintf("Diese Gruppenrichtlinie enthält %d weitere Einträge%s, die nur mit den Windows-Werkzeugen (GPMC) bearbeitet werden können. Sie bleiben unverändert.", o.all(), names)
}

const (
	computerScope = "computer"
	userScope     = "user"
)

func (v values) text(key string) string {
	switch v := v[key].(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return ui.When(v, "1", "")
	case json.Number:
		return v.String()
	}
	return ""
}

func (v values) scripts(key string) []script {
	raw, _ := json.Marshal(v[key])
	var out []script
	json.Unmarshal(raw, &out) // anything else is no script
	return out
}

// differs tells whether a setting is not what it was when the window opened.
func (s *setting) differs(now, before values) bool {
	if s.Type == "scripts" {
		return !slices.Equal(now.scripts(s.Key), before.scripts(s.Key))
	}
	return now.text(s.Key) != before.text(s.Key)
}

// plain is a value of the app as a text: "" for none.
func plain(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return ui.When(v, "1", "")
	case float64:
		return strings.TrimSpace(string(raw)) // as it was written
	}
	return ""
}

// form is a value of the app for the form.
func (s *setting) form(raw json.RawMessage) any {
	switch s.Type {
	case "bool":
		if len(raw) == 0 || string(raw) == "null" {
			return ""
		}
		return ui.When(slices.Contains([]string{"", "0"}, plain(raw)), "0", "1")
	case "scripts":
		list := []script{}
		json.Unmarshal(raw, &list)
		return append([]script{}, list...)
	}
	return plain(raw)
}

var wholeNumber = regexp.MustCompile(`^-?\d{1,18}$`)

// body is the value in the form for the app, nil = not configured.
func (s *setting) body(v values) any {
	text := v.text(s.Key)
	switch s.Type {
	case "bool":
		if text == "" {
			return nil
		}
		return text == "1"
	case "int":
		if text = strings.TrimSpace(text); text == "" {
			return nil
		}
		if !wholeNumber.MatchString(text) {
			return text // the app says what is wrong
		}
		n, _ := strconv.ParseInt(text, 10, 64)
		return n
	case "enum":
		if o := s.option(text); o != nil {
			return o.Value
		}
		return nil
	case "scripts":
		list := []script{}
		for _, e := range v.scripts(s.Key) {
			if e.Path = strings.TrimSpace(e.Path); e.Path != "" {
				list = append(list, e)
			}
		}
		if len(list) == 0 {
			return nil
		}
		return list
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return text
}

func (s *setting) option(value string) *choice {
	for i := range s.Options {
		if plain(s.Options[i].Value) == value {
			return &s.Options[i]
		}
	}
	return nil
}

// state is the badge of a setting: gray = not configured, green and red = on and off, blue = a value.
func (s *setting) state(v values) modules.State {
	none := modules.State{Label: "Nicht konfiguriert", Tone: "gray"}
	text := v.text(s.Key)
	switch s.Type {
	case "bool":
		switch text {
		case "1":
			return modules.State{Label: "Aktiviert", Tone: "green"}
		case "0":
			return modules.State{Label: "Deaktiviert", Tone: "red"}
		}
		return none
	case "scripts":
		list, _ := s.body(v).([]script)
		if len(list) == 0 {
			return none
		}
		return modules.State{Label: count(len(list), "Skript", "Skripte"), Tone: "blue"}
	}
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return none
	}
	switch s.Type {
	case "int":
		text += ui.When(s.Unit == "", "", " "+s.Unit)
	case "enum":
		if o := s.option(v.text(s.Key)); o != nil {
			text = o.Label
		}
	default:
		if r := []rune(text); len(r) > 40 {
			text = strings.TrimRight(string(r[:40]), " ") + "..."
		}
	}
	return modules.State{Label: text, Tone: "blue"}
}

func (s *setting) configured(v values) bool { return s.state(v).Tone != "gray" }

// about explains a setting, with the numbers it takes.
func (s *setting) about() string {
	text := s.Help
	if low, high := plain(s.Min), plain(s.Max); low != "" && high != "" {
		text += " " + low + " bis " + high + ui.When(s.Unit == "", "", " "+s.Unit) + "."
	}
	return strings.TrimSpace(text)
}

func count(n int, one, many string) string {
	return strconv.Itoa(n) + " " + ui.When(n == 1, one, many)
}

var editions = []struct{ key, name string }{{"home", "Home"}, {"pro", "Pro"}, {"enterprise", "Enterprise"}, {"education", "Education"}}

// editionsLabel says on which editions of Windows something works, "" for all.
func editionsLabel(list []string) string {
	var names []string
	for _, e := range editions {
		if slices.Contains(list, e.key) {
			names = append(names, e.name)
		}
	}
	switch {
	case len(names) == 0, len(names) == len(editions):
		return ""
	case len(names) == len(editions)-1 && names[0] == "Pro":
		return "ab Pro"
	}
	return "nur " + strings.Join(names, "/")
}

// text is the label with the editions, unless it already names them.
func (o *choice) text() string {
	only := editionsLabel(o.Editions)
	if only == "" || strings.Contains(o.Label, only) {
		return o.Label
	}
	return o.Label + " (" + only + ")"
}

// ---- the window --------------------------------------------------------------------------------

// readCatalog reads what can be set; without it the window says so.
func (p *policies) readCatalog(c *live.Ctx) *modules.Failure {
	var all []setting
	failed := p.Load(c, "/api/gpos/catalog", nil, &all)
	p.catalog = slices.DeleteFunc(all, func(s setting) bool { return s.Key == "" || s.Type == "" })
	return failed
}

func (p *policies) openSettings(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.String(0)
	var g struct {
		Settings map[string]json.RawMessage `json:"settings"`
		Other    other                      `json:"other_settings"`
	}
	if ok, err := p.fetch(c, id, &g); !ok || err != nil {
		return err
	}
	p.readCatalog(c)
	p.Settings, p.Loaded, p.Other = values{}, values{}, g.Other
	for _, s := range p.catalog {
		p.Settings[s.Key], p.Loaded[s.Key] = s.form(g.Settings[s.Key]), s.form(g.Settings[s.Key])
	}
	p.readPreferences(c, id)
	p.Search, p.Configured, p.SettingsOf = "", false, id
	// start where something is configured
	p.Tab = computerScope
	if p.configured(computerScope) == 0 && p.configured(userScope) > 0 {
		p.Tab = userScope
	}
	p.addSharedDrive(c)
	return nil
}

// configured is the number of settings and rows in a tab.
func (p *policies) configured(scope string) int {
	n := 0
	for _, s := range p.catalog {
		if s.Scope == scope && s.configured(p.Settings) {
			n++
		}
	}
	for _, k := range kinds {
		if k.scope == scope && p.Supported[k.key] {
			n += len(k.entries(&p.Lists))
		}
	}
	return n
}

// changes are those in the window: settings, and rows of the lists.
func (p *policies) changes() int {
	n := 0
	for _, s := range p.catalog {
		if s.differs(p.Settings, p.Loaded) {
			n++
		}
	}
	for _, k := range kinds {
		_, changed := p.changed(k)
		n += changed
	}
	return n
}

// addSharedDrive gives the policy a drive for the share PK95 File asked for (?laufwerk=…), its row open.
func (p *policies) addSharedDrive(c *live.Ctx) {
	path := strings.TrimSpace(p.DriveMap)
	if path == "" {
		return
	}
	if !p.Supported[drives.key] {
		c.Notice("error", "Netzlaufwerke per Gruppenrichtlinie gibt es ab PK95 AD 1.1.0.")
		return
	}
	p.DriveMap, p.Tab = "", userScope
	if p.addRow(c, drives) {
		row := &p.Lists.Drives[len(p.Lists.Drives)-1]
		row.Path, row.Label = path, strings.TrimRight(path[strings.LastIndex(path, `\`)+1:], "$")
	}
}

func (p *policies) forgetDriveMap(*live.Ctx, live.Args) error {
	p.DriveMap = ""
	return nil
}

func (p *policies) Updated(_ *live.Ctx, path string) error {
	if path == "settingsTab" && p.Tab != userScope {
		p.Tab = computerScope
	}
	p.conditionChanged(path)
	return nil
}

func (p *policies) discardSettings(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Settings, p.Row = p.Loaded.clone(), ""
	for _, k := range kinds {
		k.copy(&p.Lists, &p.ListsOf)
	}
	return nil
}

func (v values) clone() values {
	out := values{}
	for key, value := range v {
		out[key] = value
	}
	return out
}

func (p *policies) addScript(_ *live.Ctx, args live.Args) error {
	key := args.String(0)
	if list := p.Settings.scripts(key); p.Settings[key] != nil && len(list) < 100 {
		p.Settings[key] = append(list, script{})
	}
	return nil
}

func (p *policies) removeScript(_ *live.Ctx, args live.Args) error {
	key, i := args.String(0), int(args.Int(1))
	if list := p.Settings.scripts(key); i >= 0 && i < len(list) {
		p.Settings[key] = append([]script{}, slices.Delete(list, i, i+1)...)
	}
	return nil
}

// saveSettings sends what changed, the settings before the lists.
func (p *policies) saveSettings(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	if p.SettingsOf == "" {
		return nil
	}
	if failed := p.readCatalog(c); failed != nil && len(p.Settings) > 0 {
		c.Notice("error", failed.Text) // the window stays, with what is typed
		return nil
	}
	body := map[string]any{}
	for _, s := range p.catalog {
		if s.differs(p.Settings, p.Loaded) {
			body[s.Key] = s.body(p.Settings)
		}
	}
	if len(body) == 0 && p.changes() == 0 {
		p.SettingsOf = ""
		return nil
	}
	p.check(c)
	if p.showFirstError(c) {
		return nil
	}
	if len(body) > 0 {
		res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: policyPath(p.SettingsOf) + "/settings", Body: map[string]any{"settings": body}, Field: modules.Under("")})
		if res == nil {
			p.showFirstError(c)
			return err
		}
		p.Loaded = p.Settings.clone()
	}
	if ok, err := p.savePreferences(c); !ok {
		p.showFirstError(c)
		return err
	}
	c.Notice("success", "Einstellungen gespeichert. Windows-Rechner übernehmen sie bei der nächsten Aktualisierung (etwa alle 90 Minuten oder mit gpupdate).")
	p.SettingsOf, p.Row = "", ""
	return nil
}

// wrong tells whether a field or something below it has an error.
func wrong(e live.Errors, field string) bool {
	for name := range e {
		if name == field || strings.HasPrefix(name, field+".") {
			return true
		}
	}
	return false
}

// showFirstError leads to the first field with an error: its tab, its row open, no filter in the way.
func (p *policies) showFirstError(c *live.Ctx) bool {
	show := func(tab string) bool {
		p.Tab, p.Search, p.Configured = tab, "", false
		return true
	}
	for _, s := range p.catalog {
		if wrong(c.Errors, "settings."+s.Key) {
			return show(ui.When(s.Scope == userScope, userScope, computerScope))
		}
	}
	for _, k := range kinds {
		if !wrong(c.Errors, k.field()) {
			continue
		}
		for i := range k.entries(&p.Lists) {
			if wrong(c.Errors, k.field()+"."+strconv.Itoa(i)) {
				p.Row = k.key + "." + strconv.Itoa(i)
				break
			}
		}
		return show(k.scope)
	}
	return false
}

// ---- sections ----------------------------------------------------------------------------------

// section is a group of the catalog in the open tab: what the filter leaves of it.
type section struct {
	name             string
	all, configured  int
	changed, refused bool
	shown            []setting
}

func (p *policies) needle() string  { return strings.ToLower(strings.TrimSpace(p.Search)) }
func (p *policies) filtering() bool { return p.needle() != "" || p.Configured }

// filterKey changes with the filter: a section then opens or closes anew.
func (p *policies) filterKey() string { return fmt.Sprintf("%s-%t", p.needle(), p.Configured) }

func (p *policies) sections(e live.Errors) []section {
	var out []section
	needle := p.needle()
	for _, s := range p.catalog {
		if s.Scope != p.Tab {
			continue
		}
		name := cmp.Or(s.Group, "Allgemein")
		i := slices.IndexFunc(out, func(o section) bool { return o.name == name })
		if i < 0 {
			i, out = len(out), append(out, section{name: name})
		}
		set := s.configured(p.Settings)
		out[i].all++
		if set {
			out[i].configured++
		}
		out[i].changed = out[i].changed || s.differs(p.Settings, p.Loaded)
		out[i].refused = out[i].refused || wrong(e, "settings."+s.Key)
		if (set || !p.Configured) && strings.Contains(strings.ToLower(s.Label+" "+s.Help), needle) {
			out[i].shown = append(out[i].shown, s)
		}
	}
	return slices.DeleteFunc(out, func(s section) bool { return len(s.shown) == 0 })
}

// shownKinds are the lists of the open tab the filter leaves.
func (p *policies) shownKinds() []*kind {
	var out []*kind
	needle := p.needle()
	for _, k := range kinds {
		if k.scope != p.Tab {
			continue
		}
		rows := k.entries(&p.Lists)
		found := needle == "" || strings.Contains(k.words, needle) || slices.ContainsFunc(rows, func(e entry) bool {
			return strings.Contains(strings.ToLower(e.search()+" "+e.shared().GroupName), needle)
		})
		if found && (!p.Configured || len(rows) > 0) {
			out = append(out, k)
		}
	}
	return out
}
