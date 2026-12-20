package webproxy

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pk95core/internal/figures"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// What the form of a host and the page of the web firewall (PK95 Proxy 1.8.0) have in common: how strict it
// is, its limits and its exceptions.

var (
	wafModes = []ui.Option{
		{Value: "off", Label: "Aus", Hint: "Keine Prüfung."},
		{Value: "detect", Label: "Nur erkennen", Hint: "Prüft jede Anfrage und protokolliert Treffer, lässt aber alles durch. Gut zum Einstieg."},
		{Value: "block", Label: "Blockieren", Hint: "Weist Anfragen ab, deren Punktzahl die Schwelle erreicht (403)."},
	}
	wafActions = []ui.Option{{Value: "detect", Label: "Erkannt"}, {Value: "block", Label: "Blockiert"}}

	// 1.8 has two levels, 1.9 all four of the OWASP rules
	oldLevels = []ui.Option{{Value: "1", Label: "Normal (Stufe 1)"}, {Value: "2", Label: "Streng (Stufe 2)"}}
	wafLevels = []ui.Option{
		{Value: "1", Label: "Stufe 1: Standard, kaum Fehlalarme"}, {Value: "2", Label: "Stufe 2: streng, gelegentlich Fehlalarme"},
		{Value: "3", Label: "Stufe 3: sehr streng, Ausnahmen nötig"}, {Value: "4", Label: "Stufe 4: maximal, viele Fehlalarme"},
	}

	wafMethods = []string{"GET", "HEAD", "POST", "OPTIONS", "PUT", "PATCH", "DELETE", "PROPFIND", "PROPPATCH", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK", "REPORT", "SEARCH", "MKCALENDAR", "ACL"}

	limitFields = []struct{ key, label, unit string }{
		{"max_args", "Parameter je Anfrage", "Anzahl"},
		{"arg_name_length", "Länge eines Parameternamens", "Zeichen"},
		{"arg_length", "Länge eines Parameterwerts", "Zeichen"},
		{"total_arg_length", "Länge aller Parameter zusammen", "Zeichen"},
		{"max_file_size_kb", "Größe einer hochgeladenen Datei", "KB"},
		{"combined_file_sizes_kb", "Größe aller Dateien einer Anfrage", "KB"},
	}
)

func known(list []ui.Option, value string) bool {
	return slices.ContainsFunc(list, func(o ui.Option) bool { return o.Value == value })
}

func modeHint(mode string) string {
	for _, m := range wafModes {
		if m.Value == mode {
			return m.Hint
		}
	}
	return ""
}

// ---- the state of the firewall -----------------------------------------------------------------

// wafStatus is nil when this Proxy has no web firewall: an older one, or a Caddy without the module.
func wafStatus(ctx context.Context, p *modules.Page) *figures.WAFStatus {
	var s figures.WAFStatus
	if p.Load(ctx, "/api/waf/status", nil, &s) != nil || !s.Known() {
		return nil
	}
	return &s
}

// wafErrors are the hosts whose rules did not load; they run without the firewall.
func wafErrors(s *figures.WAFStatus) map[int64]string {
	out := map[int64]string{}
	if s != nil {
		for _, h := range s.Hosts {
			if reason := strings.TrimSpace(h.Error); reason != "" {
				out[h.ID] = reason
			}
		}
	}
	return out
}

// ---- what the app sends ------------------------------------------------------------------------

// ruleGroup is a part of the rules that can be switched off.
type ruleGroup struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Kind        string `json:"kind"` // technology or attack
	Description string `json:"description"`
}

// limitNumbers: an empty one is no limit.
type limitNumbers struct {
	Args       modules.Num `json:"max_args"`
	NameLength modules.Num `json:"arg_name_length"`
	Length     modules.Num `json:"arg_length"`
	Total      modules.Num `json:"total_arg_length"`
	File       modules.Num `json:"max_file_size_kb"`
	Files      modules.Num `json:"combined_file_sizes_kb"`
}

func (n *limitNumbers) of(key string) modules.Num {
	switch key {
	case "max_args":
		return n.Args
	case "arg_name_length":
		return n.NameLength
	case "arg_length":
		return n.Length
	case "total_arg_length":
		return n.Total
	case "max_file_size_kb":
		return n.File
	}
	return n.Files
}

// limitValues are limits as the app keeps them. A list that is nil follows the default of the OWASP rules.
type limitValues struct {
	Methods    []string `json:"allowed_methods"`
	Types      []string `json:"allowed_content_types"`
	Extensions []string `json:"restricted_extensions"`
	limitNumbers
}

// tuningValues are the settings a host takes from the central ones or has itself (PK95 Proxy 1.9.0). An older
// Proxy has no second level, no groups and no limits.
type tuningValues struct {
	Paranoia  modules.Num  `json:"paranoia"`
	Detection modules.Num  `json:"detection_paranoia"`
	Threshold modules.Num  `json:"anomaly_threshold"`
	Body      modules.Num  `json:"body_limit_kb"`
	Disabled  []string     `json:"disabled_groups"`
	Limits    *limitValues `json:"limits"`
}

// hostWAF is the firewall of a host.
type hostWAF struct {
	tuningValues
	Mode       string         `json:"mode"`
	Profiles   []string       `json:"profiles"`
	Bypass     []string       `json:"bypass_cidrs"`
	Inherit    bool           `json:"inherit"`
	Effective  *tuningValues  `json:"effective"`
	Defaults   *limitValues   `json:"defaults"`
	Suggested  limitNumbers   `json:"suggested"`
	Exceptions []wafException `json:"exceptions"`
	Error      string         `json:"error"`
}

// wafException: this rule does not check below the path.
type wafException struct {
	ID     modules.Num `json:"id"`
	Rule   modules.Num `json:"rule_id"`
	Path   string      `json:"path_prefix"`
	Target string      `json:"target"`
	Note   string      `json:"note"`
}

func (e wafException) where() string {
	if e.Path == "" {
		return "überall"
	}
	return "unter " + e.Path
}

func without(list []wafException, id string) []wafException {
	return slices.DeleteFunc(slices.Clone(list), func(e wafException) bool { return string(e.ID) == id })
}

// ---- the form ----------------------------------------------------------------------------------

type limitForm struct {
	Methods    []string `json:"allowed_methods"`
	Types      string   `json:"allowed_content_types"`
	Extensions string   `json:"restricted_extensions"`
	limitNumbers
}

type tuningForm struct {
	Paranoia  modules.Num `json:"paranoia"`
	Detection modules.Num `json:"detection_paranoia"`
	Threshold modules.Num `json:"anomaly_threshold"`
	Body      modules.Num `json:"body_limit_kb"`
	Disabled  []string    `json:"disabled_groups"`
	Limits    limitForm   `json:"limits"`
}

type wafForm struct {
	tuningForm
	Mode     string   `json:"mode"`
	Profiles []string `json:"profiles"`
	Bypass   string   `json:"bypass_cidrs"`
}

const (
	defaultThreshold modules.Num = "5"
	defaultBody      modules.Num = "1024"
)

// formOf shows the defaults of the rules where the app has no value of its own.
func formOf(v tuningValues, defaults *limitValues) tuningForm {
	level := cmp.Or(v.Paranoia, "1")
	f := tuningForm{Paranoia: level, Detection: cmp.Or(v.Detection, level), Threshold: cmp.Or(v.Threshold, defaultThreshold), Body: cmp.Or(v.Body, defaultBody), Disabled: append([]string{}, v.Disabled...)}
	var own, rules limitValues
	if v.Limits != nil {
		own = *v.Limits
	}
	if defaults != nil {
		rules = *defaults
	}
	list := func(own, rules []string) []string {
		if own == nil {
			own = rules
		}
		return append([]string{}, own...)
	}
	f.Limits = limitForm{Methods: list(own.Methods, rules.Methods), Types: strings.Join(list(own.Types, rules.Types), "\n"),
		Extensions: strings.Join(list(own.Extensions, rules.Extensions), "\n"), limitNumbers: own.limitNumbers}
	return f
}

func (w *hostWAF) form() wafForm {
	f := wafForm{tuningForm: formOf(w.tuningValues, w.Defaults), Mode: w.Mode, Profiles: append([]string{}, w.Profiles...), Bypass: strings.Join(w.Bypass, "\n")}
	if !known(wafModes, f.Mode) {
		f.Mode = "detect"
	}
	return f
}

// follow takes the level that only detects along: it must not be below the one that blocks.
func (f *tuningForm) follow() {
	if block := f.Paranoia.Int(); block != nil {
		if detect := f.Detection.Int(); detect == nil || *detect < *block {
			f.Detection = f.Paranoia
		}
	}
}

// body is what the app gets. The limits only go along when the defaults of the rules are known, then all of them.
func (f *tuningForm) body(defaults *limitValues) map[string]any {
	out := map[string]any{"paranoia": f.Paranoia.Typed(), "detection_paranoia": f.Detection.Typed(), "anomaly_threshold": f.Threshold.Typed(), "body_limit_kb": f.Body.Typed(),
		"disabled_groups": append([]string{}, f.Disabled...)}
	if defaults != nil {
		out["limits"] = f.Limits.body(defaults)
	}
	return out
}

// body: null stands for the default, so the host follows when the rules change it.
func (l *limitForm) body(defaults *limitValues) map[string]any {
	methods, types, extensions := []string{}, []string{}, []string{}
	for _, m := range wafMethods {
		if slices.ContainsFunc(l.Methods, func(v string) bool { return strings.EqualFold(v, m) }) {
			methods = append(methods, m)
		}
	}
	for _, t := range textLines(l.Types) {
		t, _, _ = strings.Cut(strings.ToLower(t), ";")
		types = addNew(types, strings.TrimSpace(t))
	}
	for _, e := range textLines(strings.NewReplacer(",", "\n", " ", "\n").Replace(l.Extensions)) {
		extensions = addNew(extensions, "."+strings.TrimLeft(strings.ToLower(e), "."))
	}
	orDefault := func(own, rules []string) any {
		if rules != nil && sameSet(own, rules) {
			return nil
		}
		return own
	}
	out := map[string]any{"allowed_methods": orDefault(methods, defaults.Methods), "allowed_content_types": orDefault(types, defaults.Types), "restricted_extensions": orDefault(extensions, defaults.Extensions)}
	if len(types) == 0 {
		out["allowed_content_types"] = nil
	}
	for _, f := range limitFields {
		out[f.key] = nil
		if v := l.of(f.key).Typed(); v != "" {
			out[f.key] = v
		}
	}
	return out
}

func addNew(list []string, value string) []string {
	if value == "" || slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}

func sameSet(a, b []string) bool {
	within := func(a, b []string) bool {
		return !slices.ContainsFunc(a, func(v string) bool { return !slices.Contains(b, v) })
	}
	return within(a, b) && within(b, a)
}

// body of the firewall of a host, only what changes: the exceptions stay as they are. A Proxy before 1.9.0
// (central = false) only gets what it knows. A host that inherits keeps its own values at the Proxy, they
// are not sent.
func (f *wafForm) body(central, inherit bool, defaults *limitValues) map[string]any {
	out := map[string]any{}
	if !central || !inherit {
		out = f.tuningForm.body(defaults)
	}
	if central {
		out["bypass_cidrs"], out["inherit"] = textLines(f.Bypass), inherit
	} else {
		delete(out, "detection_paranoia")
		delete(out, "disabled_groups")
		delete(out, "limits")
	}
	out["mode"], out["profiles"] = f.Mode, append([]string{}, f.Profiles...)
	return out
}

// adjusted counts what differs from the default in the part that is folded up.
func (f *tuningForm) adjusted(defaults *limitValues) (n int) {
	trim := func(v modules.Num) string { return strings.TrimSpace(string(v)) }
	for _, differs := range []bool{trim(f.Detection) != trim(f.Paranoia), len(f.Disabled) > 0, trim(f.Threshold) != string(defaultThreshold), trim(f.Body) != string(defaultBody)} {
		if differs {
			n++
		}
	}
	if defaults != nil {
		for _, v := range f.Limits.body(defaults) {
			if v != nil {
				n++
			}
		}
	}
	return n
}

var lineBreaks = regexp.MustCompile(`\r\n|\r|\n`)

// textLines are the lines of a text, without empty ones.
func textLines(text string) []string {
	out := []string{}
	for _, line := range lineBreaks.Split(text, -1) {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

var entryOfList = regexp.MustCompile(`^(.+)\.(\d+)$`)

// nameLines puts the error of an entry at the field of its list and says in which line it is.
func nameLines(e live.Errors) {
	names := make([]string, 0, len(e))
	for name := range e {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) }) // line 10 after line 2
	for _, name := range names {
		m := entryOfList.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		line, _ := strconv.Atoi(m[2])
		texts := append([]string{}, e[m[1]]...)
		e[m[1]] = []string{strings.Join(append(texts, "Zeile "+strconv.Itoa(line+1)+": "+strings.Join(e[name], " ")), " ")}
		delete(e, name)
	}
}

// ---- exceptions --------------------------------------------------------------------------------

var targetName = regexp.MustCompile(`^[A-Za-z0-9_.\-\[\]]+$`)

// exceptionTarget is the part of a request an exception may name, "" when it holds for the whole rule: the
// Proxy only takes names from some collections ("ARGS:q").
func exceptionTarget(target string, collections []string) string {
	target = strings.TrimSpace(target)
	collection, name, _ := strings.Cut(target, ":")
	if len(target) > 100 || !slices.Contains(collections, collection) || !targetName.MatchString(name) {
		return ""
	}
	return target
}

// excludable: not the rules that only add up the score. Without them nothing below the path is blocked any more.
func excludable(rule string) bool {
	id, err := strconv.ParseUint(rule, 10, 63)
	return err == nil && !slices.Contains([]uint64{949, 959, 980}, id/1000)
}

func pathPrefix(path string) string {
	path, _, _ = strings.Cut(path, "?")
	return cmp.Or(path, "/")
}
