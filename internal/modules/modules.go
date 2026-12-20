// Package modules is what the pages of the apps have in common. The pages themselves are in the packages
// below, one for each app; nothing they show is stored in Core.
package modules

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/automation"
	"pk95core/internal/certsync"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/store"
	"pk95core/internal/ui"
)

// Host is what Core offers to the pages.
type Host struct {
	Live       *live.Engine
	Env        *ui.Env
	Store      *store.Store
	Apps       *apps.Service
	Automation *automation.Service
	Certsync   *certsync.Service
	Now        func() time.Time
	Secure     func(*http.Request) bool           // the browser reaches Core over HTTPS
	Later      func(r *http.Request, text string) // a message of success on the page that follows

	Pages map[string]map[string]string // app → key in its menu → live component
	Subs  map[string]map[string]Sub    // pages without an entry in the menu
}

// Sub is a page that is only reached by a link.
type Sub struct{ Component, Title string }

// Page is the part of every page of an app.
type Page struct {
	*Host
	App string `live:"app,locked"`

	head  Head
	parts []templ.Component
}

// Head is the header a page shows while it loads.
type Head struct {
	Title          string
	Lines, Buttons int
	Wide           string // width of the buttons when they are one group
}

// Page starts a page: it opens at once with a skeleton, the header and parts of about the real height.
func (h *Host) Page(head Head, parts ...templ.Component) Page {
	return Page{Host: h, head: head, parts: parts}
}

func (p *Page) Placeholder(*live.Ctx) templ.Component { return skeleton(p) }

// Actions are the methods of a page the browser may call.
type Actions[P live.Component] = map[string]func(P, *live.Ctx, live.Args) error

// Add registers a page under its key in the menu of the app. It loads after the frame, so a slow app does
// not hold it up.
func Add[P live.Component](h *Host, app, key string, create func() P, actions Actions[P]) {
	name := app + "." + key
	live.Register(h.Live, name, create, live.Options[P]{Actions: actions, Defer: true})
	if h.Pages[app] == nil {
		h.Pages[app] = map[string]string{}
	}
	h.Pages[app][key] = name
}

// AddSub registers a page that only links lead to, also while the app does not name it in its menu.
func AddSub[P live.Component](h *Host, app, key, title string, create func() P, actions Actions[P]) {
	name := app + "." + key
	live.Register(h.Live, name, create, live.Options[P]{Actions: actions, Defer: true})
	if h.Subs[app] == nil {
		h.Subs[app] = map[string]Sub{}
	}
	h.Subs[app][key] = Sub{Component: name, Title: title}
}

// Link is the address of a page of this app, "" = Core's details of the app.
func (p *Page) Link(page string) string { return Link(p.App, page) }

// Link is the address of a page of an app.
func Link(app, page string) string {
	if page == "" {
		return "/apps/" + app
	}
	return "/apps/" + app + "/" + page
}

// ---- the API of the app ------------------------------------------------------------------------

// Client is the API of the page's app.
func (p *Page) Client(ctx context.Context) (*apps.Client, error) {
	a, err := p.Apps.App(ctx, p.App)
	if errors.Is(err, store.ErrNotFound) {
		return nil, live.Status(http.StatusNotFound, "Nicht gefunden.")
	}
	if err != nil {
		return nil, err
	}
	return p.Apps.Client(a)
}

// Running is another app the pages of this one work with, nil unless it runs.
func (p *Page) Running(ctx context.Context, id string) *apps.App {
	a, err := p.Apps.App(ctx, id)
	if err != nil || a.Status != apps.Running {
		return nil
	}
	return a
}

// Failure is why the app gave no data. Slow means that it only took too long.
type Failure struct {
	Text   string
	Slow   bool
	Status int // of the answer, 0 without one
}

// Refused is the reason an answer gives, or its HTTP status.
func Refused(r *apps.Response) string {
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(r.Body, &body) == nil && body.Error != "" {
		return body.Error
	}
	return fmt.Sprintf("Die App antwortet mit HTTP %d.", r.Status)
}

// Load reads data for the page into dst. A failure is no error: the page says so in its place and not in
// a message, which each poll would repeat.
func (p *Page) Load(ctx context.Context, path string, query url.Values, dst any) *Failure {
	return p.LoadWithin(ctx, 0, path, query, dst)
}

// LoadWithin is Load with another time limit, for slow reports.
func (p *Page) LoadWithin(ctx context.Context, limit time.Duration, path string, query url.Values, dst any) *Failure {
	client, err := p.Client(ctx)
	if err != nil {
		return &Failure{Text: err.Error()}
	}
	if limit > 0 {
		client = client.Within(limit)
	}
	res, err := client.Get(ctx, path, query)
	if err != nil {
		return &Failure{Text: err.Error(), Slow: errors.Is(err, context.DeadlineExceeded)}
	}
	if !res.OK() {
		return &Failure{Text: Refused(res), Status: res.Status}
	}
	if err := res.JSON(dst); err != nil {
		return &Failure{Text: err.Error()}
	}
	return nil
}

// Request is something an action asks the app for.
type Request struct {
	Method, Path string
	Body         any
	Done         string               // message after success, "" = none
	Field        func(string) string  // the app's name of a field → the one on the page, nil = "form." before it
	Limit        time.Duration        // 0 = the usual one
	Banner       string               // field that gets the reason instead of a message; named fields speak for themselves
	Refused      func(*apps.Response) // gets the answer when it was no success
}

// Send asks the app and reports what went wrong: as a message, and at the fields the app names. The
// answer is nil when it did not work.
func (p *Page) Send(c *live.Ctx, r Request) (*apps.Response, error) {
	client, err := p.Client(c)
	if err != nil {
		return nil, err
	}
	if r.Limit > 0 {
		client = client.Within(r.Limit)
	}
	say := func(reason string) {
		if r.Banner == "" {
			c.Notice("error", reason)
		} else {
			c.Errors.Add(r.Banner, reason)
		}
	}
	res, err := client.Do(c, r.Method, r.Path, r.Body)
	if err != nil {
		say(err.Error())
		return nil, nil
	}
	if !res.OK() {
		var body struct {
			Fields map[string]any `json:"fields"`
		}
		json.Unmarshal(res.Body, &body) // without fields the message has to do
		for field, message := range body.Fields {
			name := "form." + field
			if r.Field != nil {
				name = r.Field(field)
			}
			c.Errors.Add(name, fmt.Sprint(message))
		}
		if r.Banner == "" || len(body.Fields) == 0 || res.Status != http.StatusUnprocessableEntity && res.Status != http.StatusConflict {
			say(Refused(res))
		}
		if r.Refused != nil {
			r.Refused(res)
		}
		return nil, nil
	}
	if r.Done != "" {
		c.Notice("success", r.Done)
	}
	return res, nil
}

// Under puts the app's fields below a name of the page.
func Under(prefix string) func(string) string {
	return func(field string) string { return prefix + field }
}

// Forget removes the errors of a field and of all below it.
func Forget(c *live.Ctx, fields ...string) {
	for name := range c.Errors {
		for _, f := range fields {
			if name == f || strings.HasPrefix(name, f+".") {
				c.ClearErrors(name)
			}
		}
	}
}

// Path puts ids into the path of a request; they come from the browser.
func Path(format string, ids ...string) string {
	safe := make([]any, len(ids))
	for i, id := range ids {
		if id = url.PathEscape(id); strings.Trim(id, ".") == "" {
			id = strings.ReplaceAll(id, ".", "%2E")
		}
		safe[i] = id
	}
	return fmt.Sprintf(format, safe...)
}

var dots = strings.NewReplacer(".", ".<wbr>", ":", ":<wbr>")

// Breakable is a name or an address that only wraps after a dot or a colon: with break-all a table would
// squeeze its column to a few pixels.
func Breakable(text string) templ.Component { return templ.Raw(dots.Replace(templ.EscapeString(text))) }

// ---- what the apps tell ------------------------------------------------------------------------

// State is the state of something in words, with the color of its Tag.
type State struct{ Label, Tone string }

// States are label and tone for each state of an app.
type States map[string][2]string

// Of is the state in words, itself in gray when it is not known here.
func (s States) Of(key string) State {
	if v, ok := s[key]; ok {
		return State{v[0], v[1]}
	}
	return State{cmp.Or(key, "–"), "gray"}
}

// Warning is something an app noticed.
type Warning struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// When is a time of an app (milliseconds): "14.11.2026, 08:14", "–" for never.
func When(ms int64) string {
	if ms == 0 {
		return "–"
	}
	return format.Millis(ms).Format("02.01.2006, 15:04")
}

// Ago is how long that is ago, "–" for never.
func Ago(ms int64, now time.Time) string {
	if ms == 0 {
		return "–"
	}
	return format.Ago(format.Millis(ms), now)
}

// Kept is a list of an app that only changes with its version, so it is read once.
type Kept[T any] struct {
	Path string

	mu   sync.Mutex
	key  string
	list []T
}

func (k *Kept[T]) Get(ctx context.Context, p *Page) ([]T, *Failure) {
	key := ""
	if a, err := p.Apps.App(ctx, p.App); err == nil {
		key = fmt.Sprint(a.ID, " ", a.Version)
	}
	k.mu.Lock()
	list, same := k.list, key != "" && k.key == key
	k.mu.Unlock()
	if same {
		return list, nil
	}
	list = nil
	if f := p.Load(ctx, k.Path, nil, &list); f != nil {
		return nil, f
	}
	k.mu.Lock()
	k.key, k.list = key, list
	k.mu.Unlock()
	return list, nil
}

// ---- write-only fields -------------------------------------------------------------------------

// Secrets are passwords and keys the app never hands out: for each one it has, the page only knows that
// it is there ("set") and what is to happen to it when the form is saved ("open" = replace, "cleared" =
// remove). A typed value comes as an argument of the save action and goes straight on to the app; it
// never gets into a field of the page.
type Secrets map[string]string

// Turn changes what happens to a secret. The app must already have it.
func (s Secrets) Turn(key, state string) {
	if _, ok := s[key]; ok {
		s[key] = state
	}
}

// Body is the value for the app: nil removes the secret, ok = false leaves it alone.
func (s Secrets) Body(key string, typed map[string]any) (value any, ok bool) {
	if s[key] == ui.SecretCleared {
		return nil, true
	}
	text, _ := typed[key].(string)
	return text, text != ""
}

// Typed are the write-only fields of a form, argument i of its action.
func Typed(args live.Args, i int) map[string]any {
	var typed map[string]any
	args.Into(i, &typed) // anything else counts as nothing typed
	return typed
}

// ---- numbers in forms --------------------------------------------------------------------------

// Num is a number in a form: what stands in the field, also when it is none.
type Num string

func (n *Num) UnmarshalJSON(raw []byte) error {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		*n = Num(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return err
	}
	*n = Num(number)
	return nil
}

// Int is the whole number, nil when the field holds none: the app then says what is wrong.
func (n Num) Int() *int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(string(n)), 64)
	if err != nil || math.IsNaN(f) || math.Abs(f) > 1<<53 {
		return nil
	}
	whole := int64(f)
	return &whole
}

var digits = regexp.MustCompile(`^-?\d{1,18}$`)

// Typed is a whole number, or else the text as it was typed: the app then says what is wrong.
func (n Num) Typed() any {
	text := strings.TrimSpace(string(n))
	if !digits.MatchString(text) {
		return text
	}
	whole, _ := strconv.ParseInt(text, 10, 64)
	return whole
}
