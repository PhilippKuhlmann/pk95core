package ui

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/format"
)

// When, With and Text are for the pages.
func When(cond bool, yes, no string) string { return when(cond, yes, no) }

// With returns the attributes of both, those of b win.
func With(a, b A) A {
	out := maps.Clone(a)
	if out == nil {
		out = A{}
	}
	maps.Copy(out, b)
	return out
}

// Text is a plain text where a component is expected.
func Text(v string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, templ.EscapeString(v))
		return err
	})
}

func shortHash(v string) string {
	sum := md5.Sum([]byte(v)) // only an id that stays the same, as in 1.x
	return hex.EncodeToString(sum[:])[:8]
}

// Q is a question before something happens; OK is the script that runs on yes.
type Q struct {
	Title, Text, Button, OK string
	Blue                    bool // nothing gets lost
}

// Ask makes a button ask first ($store.confirm in the UI kit).
func Ask(q Q) A {
	opts := "title: " + js(q.Title) + ", button: " + js(q.Button)
	if q.Text != "" {
		opts += ", text: " + js(q.Text)
	}
	if q.Blue {
		opts += ", tone: 'blue'"
	}
	return A{"x-on:click": "$store.confirm.ask({ " + opts + ", ok: () => " + q.OK + " })"}
}

// P is a panel; Flat is for tables and lists, whose cells bring their own padding.
type P struct {
	Flat  bool
	Class string
	Attrs A
}

// Note is a callout.
type Note struct {
	Title, Class string
	Warn         bool
	Actions      templ.Component
	Attrs        A
}

// IB is a button with only an icon.
type IB struct {
	Title, Icon, Stroke string
	Turn                string // classes that turn the icon, as "rotate-180"
	Tone                string // "" = blue, "red", "gray"
	Href                string
	Big                 bool   // the icon is a little larger
	Busy                string // action during which a turning arrow stands there instead
	Attrs               A
}

func (b IB) icon() string { return cls(when(b.Big, "h-5 w-5", "h-4 w-4"), b.Turn) }

func (b IB) class() string {
	tone := "text-cerulean-600 hover:border-cerulean-300 hover:bg-cerulean-50 focus:ring-cerulean-500 dark:text-cerulean-400"
	switch b.Tone {
	case "red":
		tone = "text-red-600 hover:border-red-300 hover:bg-red-50 focus:ring-red-500 dark:text-red-400"
	case "gray":
		tone = "text-gray-600 hover:border-gray-300 hover:bg-gray-50 focus:ring-cerulean-500 dark:text-gray-300"
	}
	return "inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-gray-200 bg-white shadow-xs transition-colors focus:outline-hidden focus:ring-2 focus:ring-offset-2 disabled:opacity-50 dark:border-gray-600 dark:bg-gray-800 dark:hover:bg-gray-700 dark:focus:ring-offset-gray-800 " + tone
}

// M is a form over the page.
type M struct {
	Key, Title string
	Badge      templ.Component // next to the title
	Submit     string          // action of the form, "" = only to look at
	Close      string          // action that closes, "cancel" without
	SaveLabel  string
	Size       string // "md", "lg", "" = xl, "2xl"
	Secrets    bool   // the action gets the write-only fields (data-secret) as its argument
	Actions    templ.Component
}

func (m M) id() string { return "modal-" + shortHash(m.Key) }

func (m M) width() string {
	switch m.Size {
	case "md":
		return "sm:max-w-lg"
	case "lg":
		return "sm:max-w-2xl"
	case "2xl":
		return "sm:max-w-4xl"
	}
	return "sm:max-w-3xl"
}

// Option is an entry of a dropdown.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
	Group string `json:"group,omitempty"`
}

// LabelOf is the label of a value, the value itself when it is not in the list.
func LabelOf(list []Option, value string) string {
	for _, o := range list {
		if o.Value == value {
			return o.Label
		}
	}
	return value
}

// Plain are options that are their own labels.
func Plain(values ...string) []Option {
	out := make([]Option, len(values))
	for i, v := range values {
		out[i] = Option{Value: v, Label: v}
	}
	return out
}

// T is a field of a form with label and help.
type T struct {
	Model, ID, Label, Help, Type, Class string
	Required, Mono                      bool
	Live                                bool   // the page follows each change at once
	Wait                                string // or after a pause in typing: "400ms"
	Look                                string // classes for the input itself
	Badge, Below                        templ.Component
	Attrs                               A
}

func (t T) model() string {
	if t.Wait != "" {
		return "wire:model.live.debounce." + t.Wait
	}
	return when(t.Live, "wire:model.live", "wire:model")
}

// W is a write-only field: a password or key the app never hands out, only that it has one. The input is
// not bound to the page, a typed value goes along with the form (M.Secrets) and nowhere else.
type W struct {
	Name, ID, Field         string
	State                   string // "" = the app has none
	Change, Remove, Restore string // actions; without Remove it is required
	Lines                   bool   // a text of several lines
	Placeholder             string
}

// states of a secret the app has
const (
	SecretSet     = "set"
	SecretOpen    = "open"    // it gets a new value
	SecretCleared = "cleared" // it goes when the form is saved
)

func (w W) shown() string {
	if w.State == "" || w.State == SecretOpen {
		return "input"
	}
	return w.State
}

// C is a dropdown with a search field.
type C struct {
	Model, Label, Placeholder, Class string
	Options                          []Option
	Reset                            string // label of the entry that clears it, "" = none
	Multiple                         bool
	Find                             bool   // a search field also for a few options
	Many                             string // what several chosen ones are called: "3 Gruppen", "ausgewählt" without
	Attrs                            A
}

func (c C) id() string   { return "cb-" + shortHash(c.Label+"|"+c.Model) }
func (c C) search() bool { return c.Find || len(c.Options) > 6 }

func (c C) placeholder() string { return when(c.Placeholder == "", "Auswählen …", c.Placeholder) }

func (c C) config() string {
	return js(struct {
		ID          string `json:"id"`
		Multiple    bool   `json:"multiple"`
		Search      bool   `json:"search"`
		Placeholder string `json:"placeholder"`
		Many        string `json:"many"`
	}{c.id(), c.Multiple, c.search(), c.placeholder(), when(c.Many == "", "ausgewählt", c.Many)})
}

func (c C) options() string {
	if c.Options == nil {
		return "[]"
	}
	return js(c.Options)
}

type pill struct {
	label, class string
	busy         bool
}

const (
	pillGray  = "bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200"
	pillPale  = "bg-gray-100 text-gray-500 dark:bg-gray-700 dark:text-gray-400"
	pillBlue  = "bg-cerulean-100 text-cerulean-800 dark:bg-cerulean-900 dark:text-cerulean-200"
	pillGreen = "bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-100"
	pillAmber = "bg-amber-100 text-amber-900 dark:bg-amber-900 dark:text-amber-100"
)

var pills = map[string]pill{
	// deployments of ProxApps and runs of updates
	"queued":    {"Eingeplant", pillGray, false},
	"success":   {"Erfolgreich", pillGreen, false},
	"cancelled": {"Abgebrochen", pillAmber, false},
	"removed":   {"Entfernt", pillPale, false},

	"available":  {"Verfügbar", "bg-gray-100 text-gray-600 dark:bg-gray-700 dark:text-gray-300", false},
	"installing": {"Wird aktiviert", pillBlue, true},
	"updating":   {"Wird aktualisiert", pillBlue, true},
	"starting":   {"Startet", pillBlue, true},
	"running":    {"Läuft", pillGreen, false},
	"unhealthy":  {"Gestört", pillAmber, false},
	"stopped":    {"Gestoppt", pillGray, false},
	"failed":     {"Fehler", "bg-rose-100 text-rose-800 dark:bg-rose-900 dark:text-rose-100", false},
	"removing":   {"Wird entfernt", pillPale, true},
}

func pillOf(status string) pill {
	if p, ok := pills[status]; ok {
		return p
	}
	return pill{label: status, class: pillGray}
}

// S are buttons of which one is chosen: a period, a kind.
type S struct {
	Label   string // for screen readers
	Action  string // called with the value, or
	Model   string // the field that gets the value
	Active  string
	Options []Option
	Plain   bool // the values are numbers or true and false
	Chips   bool // single buttons instead of one bar
	Small   bool
	Button  string // more classes of every button
	Class   string
}

func (s S) call(value string) string {
	if !s.Plain {
		value = js(value)
	}
	if s.Action != "" {
		return s.Action + "(" + value + ")"
	}
	return "$set(" + js(s.Model) + ", " + value + ")"
}

func (s S) button(on bool) string {
	size, look, color := "px-3 py-1 text-sm", "rounded-md", "text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-gray-700"
	if s.Small {
		size = "px-2.5 py-1 text-xs max-sm:min-h-9"
	}
	if s.Chips {
		size, look = "px-3 py-1.5 text-sm", "rounded-lg border transition-colors"
		color = "border-gray-200 bg-white text-gray-700 hover:bg-gray-100 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-300 dark:hover:bg-gray-700"
		if s.Small {
			size = "px-2.5 py-1 text-xs"
		}
	}
	if on {
		color = when(s.Chips, "border-cerulean-600 ", "") + "bg-cerulean-600 text-white"
	}
	return cls(look, size, s.Button, color)
}

// tones are the colors of a Tag.
var tones = map[string]string{
	"green":  "bg-green-100 text-green-800 dark:bg-green-900/60 dark:text-green-100",
	"blue":   "bg-cerulean-100 text-cerulean-800 dark:bg-cerulean-900/60 dark:text-cerulean-100",
	"amber":  "bg-amber-100 text-amber-900 dark:bg-amber-900/60 dark:text-amber-100",
	"red":    "bg-red-100 text-red-800 dark:bg-red-900/60 dark:text-red-100",
	"rose":   "bg-rose-100 text-rose-800 dark:bg-rose-900/60 dark:text-rose-100",
	"gray":   "bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200",
	"violet": "bg-violet-100 text-violet-800 dark:bg-violet-900/70 dark:text-violet-100",
}

func Tone(name string) string { return tones[name] }

// ticking is the script of a clock that started at now.
func ticking(now time.Time) string {
	return fmt.Sprintf(`{
        d: %d - Date.now(),
        t: '%s',
        timer: null,
        tick() { this.t = new Date(Date.now() + this.d).toLocaleTimeString('de-DE', { timeZone: '%s', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }) },
        init() { this.tick(); this.timer = setInterval(() => this.tick(), 1000) },
        destroy() { clearInterval(this.timer) },
    }`, now.UnixMilli(), format.Clock(now), format.Zone)
}

// tileTones are the colors of a Tile's icon: "" is blue.
var tileTones = map[string]string{
	"":      "bg-cerulean-50 text-cerulean-600 group-hover:bg-cerulean-100 dark:text-cerulean-400",
	"green": "bg-green-50 text-green-600 group-hover:bg-green-100 dark:text-green-400",
	"red":   "bg-rose-50 text-rose-600 group-hover:bg-rose-100 dark:text-rose-400",
}

// Icons are all icons by name, for the UI kit.
func Icons() map[string]string { return maps.Clone(icons) }
