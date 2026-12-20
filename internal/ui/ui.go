// Package ui holds the parts all pages share. They are the Blade components of 1.x, one function
// each, with the same markup and classes.
package ui

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
	"strings"

	"github.com/a-h/templ"
)

// A are extra attributes: wire:…, x-…, id, placeholder.
type A = templ.Attributes

func cls(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

func when(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

// js writes a value as JavaScript for an Alpine attribute.
func js(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // only plain values get here
	}
	return string(raw)
}

// JS is js for the pages.
func JS(v any) string { return js(v) }

func px(n int) string { return strconv.Itoa(n) }

// Env is what is the same on every page.
type Env struct {
	CSS, JS    string // built files
	LiveScript string // Livewire's browser script
	LivePrefix string
	Version    string
	Demo       bool
	Public     fs.FS // img/apps/<id>.svg holds the logos of the apps

	IconOf func(app string) string // icon of an app without a logo
}

// NewEnv finds the built files in Vite's manifest.
func NewEnv(public fs.FS) (*Env, error) {
	raw, err := fs.ReadFile(public, "build/manifest.json")
	if err != nil {
		return nil, fmt.Errorf("die Oberfläche ist nicht gebaut (npm run build): %w", err)
	}
	var manifest map[string]struct {
		File string `json:"file"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	env := &Env{CSS: manifest["resources/css/app.css"].File, JS: manifest["resources/js/app.js"].File}
	if env.CSS == "" || env.JS == "" {
		return nil, fmt.Errorf("in build/manifest.json fehlen app.css oder app.js")
	}
	env.CSS, env.JS = "/build/"+env.CSS, "/build/"+env.JS
	env.Public = public
	return env, nil
}

var appID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// logo returns the inline SVG of an app, "" when it has none. Small ones get thicker lines.
func (e *Env) logo(id string, size int, class string) string {
	if e == nil || e.Public == nil || !appID.MatchString(id) {
		return ""
	}
	file := "img/apps/" + id + ".svg"
	if id == "core" {
		file = "img/logo.svg"
	}
	raw, err := fs.ReadFile(e.Public, file)
	svg := strings.TrimSpace(string(raw))
	if err != nil || !strings.HasPrefix(svg, "<svg") {
		return ""
	}
	if size < 28 && id != "core" {
		svg = strings.ReplaceAll(svg, `stroke-width="3"`, `stroke-width="3.6"`)
	}
	return fmt.Sprintf(`<svg class="%s" width="%d" height="%[2]d" aria-hidden="true" focusable="false" data-app-logo="%s"%s`,
		templ.EscapeString(cls("shrink-0", class)), size, id, strings.TrimPrefix(svg, "<svg"))
}

func (e *Env) icon(id string) string {
	if e == nil || e.IconOf == nil {
		return "box"
	}
	return e.IconOf(id)
}

// Icon attributes.
type I struct {
	Name, Class string
	Stroke      string // width of the lines, 1.5 without
	Own         bool   // Class has the size
	Attrs       A
}

func iconPath(name string) string {
	if p, ok := icons[name]; ok {
		return p
	}
	return icons["box"]
}

// B is a button.
type B struct {
	Label, Type, Color, Size, Class string
	Loading                         string // action whose run shows a spinner in the button
	Attrs                           A
}

var buttonSizes = map[string]string{
	"":      "inline-flex px-4 py-2 text-sm",
	"sm":    "inline-flex px-3 py-1.5 text-xs",
	"feld":  "inline-flex shrink-0 whitespace-nowrap px-3 py-2 text-sm leading-6 border border-transparent", // as high as a field
	"blatt": "flex w-full px-4 py-2.5",                                                                      // below the form of a guest page
}

var buttonColors = map[string]string{
	"":     "bg-cerulean-600 text-white hover:bg-cerulean-700 focus:ring-cerulean-500",
	"tint": "border border-cerulean-300 bg-white text-cerulean-700 shadow-none hover:bg-cerulean-100 focus:ring-cerulean-500 dark:bg-transparent dark:border-cerulean-700 dark:text-cerulean-300 dark:hover:bg-cerulean-900/30",
	"red":  "bg-red-600 text-white hover:bg-red-700 focus:ring-red-500",
	"gray": "bg-white text-gray-700 border border-gray-300 hover:bg-gray-50 focus:ring-cerulean-500 dark:bg-gray-700 dark:text-gray-200 dark:border-gray-600 dark:hover:bg-gray-600",
}

func (b B) class() string {
	return cls("items-center justify-center gap-1.5 rounded-lg font-DINPro-bold shadow-xs transition-colors focus:outline-hidden focus:ring-2 focus:ring-offset-2 disabled:opacity-50 dark:focus:ring-offset-gray-800",
		buttonSizes[b.Size], buttonColors[b.Color], b.Class)
}

// In is an input, a select or a text area. With an error for Field it turns red.
type In struct {
	Field, Class string
	Attrs        A
}

const (
	inputOK     = "border-gray-300 dark:border-gray-700 focus:border-cerulean-500 focus:ring-cerulean-500"
	inputWrong  = "border-red-500 dark:border-red-500 focus:border-red-500 focus:ring-red-500"
	selectClass = "w-full rounded-lg border bg-white px-3 py-2 text-base shadow-xs dark:bg-gray-700 text-gray-900 dark:text-gray-100 disabled:opacity-60"
	selectOK    = "border-gray-300 dark:border-gray-700 focus:border-cerulean-500 dark:focus:border-cerulean-500 focus:ring-cerulean-500"
)

// F is a field: label, input, help and error.
type F struct {
	Label, For, Field, Help, Class string
	Key                            string // wire:key, for a field that comes and goes
	Required                       bool
	Badge, Below                   templ.Component
}

var ownMargin = regexp.MustCompile(`(^|\s)m[tby]?-`)

func errorClass(class string, banner bool) string {
	look, margin := "text-xs text-red-600 dark:text-red-400", "mt-1.5"
	if banner {
		look = "gap-2 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300"
		margin = "mb-4"
	}
	if ownMargin.MatchString(class) {
		margin = ""
	}
	return cls("flex items-start gap-1.5", look, margin, class)
}

// H is the head of a page.
type H struct {
	Title           string
	Back, BackLabel string
	Logo            string // app id
	Badge, Sub      templ.Component
	Actions         templ.Component
}

// Page is a page with navigation.
type Page struct {
	*Env
	Title       string
	Active      string // menu entry: "dashboard", "apps", "settings", …
	User        string
	CSRF        string
	IdleMinutes int // sign out after this time without use, 0 = never
	Menu        templ.Component
	Error       string // messages from the request before
	Success     string
}

func (p Page) title() string {
	if p.Title == "" {
		return "PK95 Core"
	}
	return p.Title + " · PK95 Core"
}

func initials(name string) string {
	r := []rune(name)
	return string(r[:min(2, len(r))])
}

// bar is the top bar: Core's own or, in the UI kit, that of an app.
type bar struct {
	Name, Logo, Start string // Start names the page the logo leads to
	User, Initials    string
	Links             [][3]string // of the user menu: address, icon, text
	Token, CSRF       string      // field of the form that signs out
}

func (p Page) bar() bar {
	return bar{Name: "Core", Logo: "/img/logo.svg", Start: "Dashboard", User: p.User, Initials: initials(p.User), Token: "_token", CSRF: p.CSRF,
		Links: [][3]string{{"/profile", "key", "Passwort und Passkeys"}, {"/apps", "apps", "Apps verwalten"}}}
}

type sheetOf struct{ Head, Name, Logo, Version, Foot, Picture string }

// ---- drawing on the sign-in page ----------------------------------------------------------------

type planBox struct {
	x            int
	name, detail string
}

// Names and ports are the defaults of PK95, nothing from a real installation: everybody sees this.
var (
	planContainers = []planBox{
		{360, "pk95core", "Oberfläche · 8080"},
		{590, "pk95-proxy", "Caddy · TLS"},
		{820, "pk95-uptime", "Monitore"},
		{1050, "pk95-proxapps", "Katalog · API"},
	}
	planApps = []planBox{
		{330, "CT nextcloud", "cloud"},
		{525, "CT immich", "fotos"},
		{720, "CT paperless", "paperless"},
		{915, "CT nodered", "nodered"},
		{1110, "CT adguard", "dns"},
	}
	// The ways a packet takes. The durations have no common divisor on purpose, otherwise the packets
	// would meet again at the start, and that is what the eye notices.
	planWays = [][3]string{
		{"M765 172 V214", "2.9s", "0s"},               // from the Internet through the router to the proxy
		{"M765 258 V300 H690 V400", "4.3s", "1.7s"},   //
		{"M690 470 V560 H415 V600", "6.5s", "0.6s"},   // from the proxy over the bridge to the apps
		{"M690 470 V560 H610 V600", "5.3s", "3.9s"},   //
		{"M920 470 V560 H805 V600", "7.1s", "2.2s"},   // Uptime checks an app
		{"M1150 470 V560 H1000 V600", "8.3s", "4.6s"}, // ProxApps rolls out a container
		{"M460 470 V500 H1150 V470", "9.7s", "1.1s"},  // Core talks to the apps
	}
)
