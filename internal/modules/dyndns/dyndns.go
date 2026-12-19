// Package dyndns shows the pages of PK95 DynDNS: the own addresses, the names kept up to date, the accounts
// at the providers, the history and the settings.
package dyndns

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 DynDNS"

// Register adds the pages.
func Register(h *modules.Host) {
	known := &modules.Kept[provider]{Path: "/api/providers"}
	start := func(head modules.Head, parts ...templ.Component) page { return page{h.Page(head, parts...), known} }

	modules.Add(h, "dyndns", "overview", func() *overview {
		return &overview{page: start(modules.Head{Title: "Übersicht", Lines: 1, Buttons: 1}, ui.SkTiles(3, "grid-cols-1 md:grid-cols-3", "h-36"), ui.SkPanel("h-48"))}
	}, modules.Actions[*overview]{"detect": (*overview).detect, "closeDetect": (*overview).closeDetect})
	modules.Add(h, "dyndns", "entries", func() *entries {
		return &entries{page: start(modules.Head{Title: "Einträge", Lines: 1, Buttons: 1}, ui.SkFilters(2, "mt-2"), ui.SkTable(5, 5, 2))}
	}, modules.Actions[*entries]{
		"create": (*entries).create, "edit": (*entries).edit, "cancel": (*entries).cancel, "save": (*entries).save,
		"updateNow": (*entries).updateNow, "unblock": (*entries).unblock, "deleteEntry": (*entries).delete,
	})
	modules.Add(h, "dyndns", "accounts", func() *accounts {
		return &accounts{page: start(modules.Head{Title: "Konten", Lines: 1, Buttons: 1}, ui.SkTable(4, 4, 1))}
	}, modules.Actions[*accounts]{
		"create": (*accounts).create, "edit": (*accounts).edit, "cancel": (*accounts).cancel, "save": (*accounts).save,
		"changeSecret": (*accounts).changeSecret, "clearSecret": (*accounts).clearSecret, "keepSecret": (*accounts).keepSecret,
		"test": (*accounts).test, "closeTest": (*accounts).closeTest, "deleteAccount": (*accounts).delete,
	})
	modules.Add(h, "dyndns", "history", func() *history {
		return &history{page: start(modules.Head{Title: "Verlauf", Lines: 1, Buttons: 1}, ui.SkFilters(3, "mt-2"), ui.SkTable(10, 5, 2))}
	}, modules.Actions[*history]{"reload": (*history).reload, "more": (*history).more, "resetFilters": (*history).resetFilters, "clear": (*history).clear})
	modules.Add(h, "dyndns", "settings", func() *settings {
		return &settings{page: start(modules.Head{Title: "Einstellungen"}, ui.SkPanels(4, "h-64", "xl:grid-cols-2"))}
	}, modules.Actions[*settings]{
		"retry": (*settings).retry, "save": (*settings).save, "toggleSource": (*settings).toggleSource, "moveSource": (*settings).moveSource,
		"changePassword": (*settings).changePassword, "clearPassword": (*settings).clearPassword, "keepPassword": (*settings).keepPassword,
		"testFritzbox": (*settings).testFritzbox,
	})
}

// page is the part of every page of PK95 DynDNS.
type page struct {
	modules.Page
	known *modules.Kept[provider]
}

func (p *page) providers(c *live.Ctx) (providers, *modules.Failure) {
	list, failed := p.known.Get(c, &p.Page)
	return list, failed
}

// ---- words of the app --------------------------------------------------------------------------

var (
	entryStates = modules.States{"ok": {"Aktuell", "green"}, "pending": {"Ausstehend", "blue"}, "retrying": {"Neuer Versuch", "amber"},
		"blocked": {"Angehalten", "rose"}, "disabled": {"Ausgeschaltet", "gray"}}

	// why an entry stopped
	blockReasons = []ui.Option{
		{Value: "badauth", Label: "Der Anbieter hat die Zugangsdaten abgelehnt."},
		{Value: "nohost", Label: "Der Anbieter kennt den Namen nicht."},
		{Value: "notfqdn", Label: "Der Name ist kein vollständiger Hostname."},
		{Value: "numhost", Label: "Zu viele Namen in einer Anfrage."},
		{Value: "notyours", Label: "Der Name gehört nicht zu diesem Konto."},
		{Value: "abuse", Label: "Der Anbieter hat das Konto wegen zu vieler Anfragen gesperrt."},
		{Value: "badagent", Label: "Der Anbieter lehnt das Programm ab."},
		{Value: "limit", Label: "Zu viele Aktualisierungen in 24 Stunden."},
		{Value: "config", Label: "Die Einstellungen passen nicht zum Eintrag."},
	}

	accountStates = modules.States{"ok": {"In Ordnung", "green"}, "auth_failed": {"Anmeldung abgelehnt", "rose"}}

	// states of an address of this connection
	addressStates = modules.States{"ok": {"Erkannt", "green"}, "unconfirmed": {"Wird bestätigt", "blue"}, "failed": {"Nicht ermittelt", "rose"},
		"cgnat": {"CGNAT", "amber"}, "off": {"Nicht benutzt", "gray"}}

	// which addresses a name has
	versions = []ui.Option{{Value: "ipv4", Label: "Nur IPv4"}, {Value: "ipv6", Label: "Nur IPv6"}, {Value: "both", Label: "IPv4 und IPv6"}}

	families = []ui.Option{{Value: "ipv4", Label: "IPv4"}, {Value: "ipv6", Label: "IPv6"}, {Value: "ipv6_prefix", Label: "IPv6-Präfix"}, {Value: "both", Label: "IPv4 und IPv6"}}

	// what the history tells
	kinds    = []ui.Option{{Value: "update", Label: "Aktualisierung"}, {Value: "ip_change", Label: "IP-Wechsel"}, {Value: "detect_failed", Label: "Erkennung fehlgeschlagen"}}
	results  = modules.States{"ok": {"Erfolgreich", "green"}, "error": {"Fehler", "amber"}, "blocked": {"Angehalten", "rose"}}
	triggers = []ui.Option{{Value: "change", Label: "IP geändert"}, {Value: "forced", Label: "Regelmäßig"}, {Value: "manual", Label: "Von Hand"}, {Value: "retry", Label: "Neuer Versuch"}}
)

// change is a row of the history: a request to a provider or a new address of this connection.
type change struct {
	ID       int64  `json:"id"`
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	Hostname string `json:"hostname"`
	Provider string `json:"provider"`
	Family   string `json:"family"`
	Old      string `json:"old_ip"`
	New      string `json:"new_ip"`
	Trigger  string `json:"trigger"`
	Result   string `json:"result"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// addresses are the old and the new one in one line.
func (h change) addresses() string {
	if h.Old == "" {
		return h.New
	}
	return h.Old + " → " + h.New
}

// source are the family, the provider and the reason, as far as there are any.
func (h change) source(list providers) string {
	text := ui.LabelOf(families, h.Family)
	if h.Provider != "" {
		text += " · " + list.name(h.Provider)
	}
	if h.Trigger != "" {
		text += " · " + ui.LabelOf(triggers, h.Trigger)
	}
	return text
}

type changes struct {
	Items []change `json:"items"`
	Next  int64    `json:"next_before"` // 0 = there is nothing older
}

// ---- providers ---------------------------------------------------------------------------------

// provider is a service that answers for names, with the fields it wants to know.
type provider struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Versions   []string `json:"ip_versions"`
	CanTest    bool     `json:"can_test"`        // without changing a name
	MaxEntries int      `json:"max_entries"`     // for each account, 0 = any number
	Ending     string   `json:"hostname_suffix"` // all its names end with it, "" = any name
	Help       string   `json:"help"`
	Docs       string   `json:"docs_url"`
	Account    fields   `json:"account_fields"`
	Entry      fields   `json:"entry_fields"`
}

type providers []provider

// of is the provider with this id, an empty one when there is none.
func (l providers) of(id string) provider {
	for _, p := range l {
		if p.ID == id && id != "" {
			return p
		}
	}
	return provider{}
}

func (l providers) name(id string) string { return cmp.Or(l.of(id).Name, id) }

// field is an input a provider asks for.
type field struct {
	Key         string      `json:"key"`
	Label       string      `json:"label"`
	Type        string      `json:"type"` // string, url, int, bool, select, text, regex
	Secret      bool        `json:"secret"`
	Required    bool        `json:"required"`
	Default     any         `json:"default"`
	Min         *int64      `json:"min"`
	Max         *int64      `json:"max"`
	Options     []ui.Option `json:"options"`
	Help        string      `json:"help"`
	Placeholder string      `json:"placeholder"`
}

func (f field) label() string { return cmp.Or(f.Label, f.Key) }

// options are the choices; one without a label is its own.
func (f field) options() []ui.Option {
	out := slices.Clone(f.Options)
	for i := range out {
		out[i].Label = cmp.Or(out[i].Label, out[i].Value)
	}
	return out
}

// attrs are what its input takes over.
func (f field) attrs() ui.A {
	a := ui.A{}
	limit := func(key string, v *int64) {
		if v != nil {
			a[key] = strconv.FormatInt(*v, 10)
		}
	}
	switch f.Type {
	case "int":
		a["inputmode"] = "numeric"
		limit("min", f.Min)
		limit("max", f.Max)
		return a
	case "text":
	default:
		a["autocomplete"], a["spellcheck"], a["data-field-type"] = "off", "false", cmp.Or(f.Type, "string")
	}
	if f.Placeholder != "" {
		a["placeholder"] = f.Placeholder
	}
	return a
}

type fields []field

// with returns the secret fields or the others.
func (l fields) with(secret bool) fields {
	var out fields
	for _, f := range l {
		if f.Secret == secret && f.Key != "" {
			out = append(out, f)
		}
	}
	return out
}

// form are the values the form starts with: what is stored, else the defaults.
func (l fields) form(stored map[string]any) map[string]any {
	form := map[string]any{}
	for _, f := range l.with(false) {
		v, ok := stored[f.Key]
		if !ok {
			v = f.Default
		}
		if f.Type == "bool" {
			form[f.Key] = truth(v)
		} else {
			form[f.Key] = text(v)
		}
	}
	return form
}

// body are the values for the app. What is no number goes as it was typed: the app then says what is wrong.
func (l fields) body(form map[string]any) map[string]any {
	body := map[string]any{}
	for _, f := range l.with(false) {
		v := form[f.Key]
		switch f.Type {
		case "bool":
			body[f.Key] = truth(v)
		case "int":
			body[f.Key] = modules.Num(text(v)).Typed()
		case "text":
			body[f.Key] = text(v)
		default:
			body[f.Key] = strings.TrimSpace(text(v))
		}
	}
	return body
}

// texts are the same values as words: an account takes nothing else.
func (l fields) texts(form map[string]any) map[string]string {
	out := map[string]string{}
	for key, v := range l.body(form) {
		out[key] = text(v)
	}
	return out
}

func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func truth(v any) bool {
	switch s := text(v); s {
	case "", "0", "false":
		return false
	}
	return true
}
