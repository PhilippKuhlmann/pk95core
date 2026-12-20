package directory

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// The preferences of a policy are lists the app reads and takes as a whole (GET/PUT /api/gpos/{id}/…, {items}
// in the order of the file): drive maps, local groups, printers and shortcuts. What they have in common is
// here and in preferences.templ; a kind adds the words (kind) and its rows (entry).

// lists are the rows of all kinds, by the key of the kind.
type lists struct {
	LocalGroups []localGroup `json:"local_groups"`
	Drives      []drive      `json:"drives"`
	Printers    []printer    `json:"printers"`
	Shortcuts   []shortcut   `json:"shortcuts"`
}

// kind is one of the lists: where the app has it and what the page says about it.
type kind struct {
	key      string // in the form: "gpp.drives.2.path"
	endpoint string
	scope    string // the tab its section is in
	since    string // version of PK95 AD that brought it
	max      int

	title, area, intro, hint string // area is its name in the Windows tools
	words                    string // the search finds the section by them
	add, empty, fresh, full  string // button, no rows, title of a new row, no room
	gets                     string // end of the sentence about the condition
	earlier, later           string // the buttons for the order
	one, many                string // "1 Laufwerk", "2 Laufwerke"
	listOne, listMany        string // the same in the list of policies, where the title is missing
	actions                  map[string]string
	columns                  []column

	rows  func(*lists) rows
	blank func(*lists) entry
	errAt func(field string) string // field of an item → the one in the form, nil = the same
}

type column struct{ label, class string }

// kinds in the order of their sections
var kinds = []*kind{localGroups, drives, printers, shortcuts}

func kindOf(key string) *kind {
	for _, k := range kinds {
		if k.key == key {
			return k
		}
	}
	return nil
}

func (k *kind) field() string { return "gpp." + k.key }

func (k *kind) entries(l *lists) []entry { return k.rows(l).all() }

func (k *kind) count(n int) string     { return count(n, k.one, k.many) }
func (k *kind) listCount(n int) string { return count(n, k.listOne, k.listMany) }

// everyone is who gets a row without a condition.
func (k *kind) everyone() string {
	return ui.When(k.scope == computerScope, "Alle Computer", "Alle Benutzer")
}

func (k *kind) conditions() []ui.Option {
	return []ui.Option{{Value: everyone, Label: k.everyone()}, {Value: members, Label: "Nur Mitglieder der Gruppe"}, {Value: notMembers, Label: "Alle außer Mitgliedern der Gruppe"}}
}

// audience says who gets a row: "Alle Benutzer", "Mitglieder von X".
func (k *kind) audience(r *rule, group string) string {
	if !r.conditional() || r.Group == "" {
		return k.everyone()
	}
	return ui.When(r.Condition == notMembers, "Alle außer Mitgliedern von ", "Mitglieder von ") + cmp.Or(group, r.GroupName, r.Group)
}

// ---- rows --------------------------------------------------------------------------------------

// entry is a row of one of the lists.
type entry interface {
	shared() *rule
	read(item []byte) error // an item of the app, without what is in rule
	body() map[string]any   // the item for the app, without what is in rule
	check() (field, message string)
	label() string // short, for the titles of buttons
	heading() string
	search() string
	cells(l *line) templ.Component
	fields(l *line) templ.Component
}

const (
	everyone   = "all"
	members    = "member"
	notMembers = "not_member"
)

// rule is what every row has: its id, and who gets it.
type rule struct {
	UID       string `json:"uid"` // "" for a new one
	Condition string `json:"condition"`
	Group     string `json:"group"`
	GroupName string `json:"group_name"`
	ReadOnly  bool   `json:"readonly"` // only to show: what counts is whether the item is in Fixed
	Warning   string `json:"warning"`
}

func (r *rule) shared() *rule        { return r }
func (r *rule) conditional() bool    { return r.Condition != everyone }
func (r *rule) check() (_, _ string) { return }
func (r *rule) target() any {
	if !r.conditional() || r.Group == "" {
		return nil
	}
	return map[string]any{"group_id": r.Group, "not": r.Condition == notMembers}
}

// rows is a list, whatever it holds.
type rows interface {
	all() []entry // they point into the list
	add(entry)
	remove(i int)
	swap(i, j int)
	read(items []json.RawMessage, blank func() entry) error
	copy(from rows)
}

type rowsOf[T any, P interface {
	*T
	entry
}] struct{ list *[]T }

func (r rowsOf[T, P]) all() []entry {
	out := make([]entry, len(*r.list))
	for i := range *r.list {
		out[i] = P(&(*r.list)[i])
	}
	return out
}

func (r rowsOf[T, P]) add(e entry)   { *r.list = append(*r.list, *e.(P)) }
func (r rowsOf[T, P]) remove(i int)  { *r.list = slices.Delete(slices.Clone(*r.list), i, i+1) }
func (r rowsOf[T, P]) swap(i, j int) { l := *r.list; l[i], l[j] = l[j], l[i] }

func (r rowsOf[T, P]) copy(from rows) { *r.list = append([]T{}, *from.(rowsOf[T, P]).list...) }

func (r rowsOf[T, P]) read(items []json.RawMessage, blank func() entry) error {
	*r.list = []T{}
	for _, item := range items {
		e := blank()
		if err := e.read(item); err != nil {
			return err
		}
		r.add(e)
	}
	return nil
}

func (k *kind) copy(to, from *lists) { k.rows(to).copy(k.rows(from)) }

// unpack reads the items of the app into the list. Those only the Windows tools can edit are kept as they
// came: they go back like that, and without them the app would delete them.
func (p *policies) unpack(k *kind, items []json.RawMessage) error {
	var fresh lists
	if err := k.rows(&fresh).read(items, func() entry { return k.blank(&lists{}) }); err != nil {
		return err
	}
	maps.DeleteFunc(p.Fixed, func(id, _ string) bool { return strings.HasPrefix(id, k.key+".") })
	for i, e := range k.entries(&fresh) {
		var item struct {
			rule
			Target *struct {
				ID   string `json:"group_id"`
				Name string `json:"group_name"`
				Not  bool   `json:"not"`
			} `json:"target"`
			Group any `json:"group"` // the local group, not that of the condition
		}
		if err := json.Unmarshal(items[i], &item); err != nil {
			return err
		}
		r := e.shared()
		*r = rule{UID: item.UID, Condition: everyone, ReadOnly: item.ReadOnly, Warning: item.Warning}
		if t := item.Target; t != nil {
			r.Condition, r.Group, r.GroupName = ui.When(t.Not, notMembers, members), t.ID, t.Name
		}
		if r.ReadOnly {
			r.UID = cmp.Or(r.UID, "#"+strconv.Itoa(i))
			p.Fixed[k.key+"."+r.UID] = string(items[i])
		}
	}
	k.copy(&p.Lists, &fresh)
	k.copy(&p.ListsOf, &fresh)
	return nil
}

// fixed is the item of a row only the Windows tools can edit, "" for all others.
func (p *policies) fixed(k *kind, e entry) string { return p.Fixed[k.key+"."+e.shared().UID] }

// pack is a row for the app.
func (p *policies) pack(k *kind, e entry) any {
	if item := p.fixed(k, e); item != "" {
		return json.RawMessage(item)
	}
	body := e.body()
	body["target"] = e.shared().target()
	if uid := e.shared().UID; uid != "" {
		body["uid"] = uid
	}
	return body
}

// ---- reading and saving ------------------------------------------------------------------------

type items struct {
	Items []json.RawMessage `json:"items"`
}

func (p *policies) listPath(id string, k *kind) string { return policyPath(id) + "/" + k.endpoint }

func (p *policies) readPreferences(c *live.Ctx, id string) {
	p.Lists, p.ListsOf, p.Supported, p.Fixed, p.Row = lists{}, lists{}, flags{}, texts{}, ""
	for _, k := range kinds {
		var answer items
		p.Supported[k.key] = p.Load(c, p.listPath(id, k), nil, &answer) == nil && p.unpack(k, answer.Items) == nil
	}
}

// differs tells whether a list is not as the app has it.
func (p *policies) differs(k *kind) bool {
	return p.Supported[k.key] && !slices.EqualFunc(k.entries(&p.Lists), k.entries(&p.ListsOf), func(a, b entry) bool { return reflect.DeepEqual(a, b) })
}

// changed are the new and changed rows of a list, and the number of its changes: removed rows count, a new
// order counts once.
func (p *policies) changed(k *kind) (map[int]bool, int) {
	if !p.differs(k) {
		return nil, 0
	}
	now, before := map[string]bool{}, map[string]entry{}
	for _, e := range k.entries(&p.ListsOf) {
		before[e.shared().UID] = e
	}
	out := map[int]bool{}
	for i, e := range k.entries(&p.Lists) {
		uid := e.shared().UID
		now[uid] = true
		if uid == "" || !reflect.DeepEqual(before[uid], e) {
			out[i] = true
		}
	}
	n := len(out)
	for uid := range before {
		if !now[uid] {
			n++
		}
	}
	return out, max(n, 1)
}

// check finds what the app need not be asked for.
func (p *policies) check(c *live.Ctx) {
	for _, k := range kinds {
		if !p.differs(k) {
			continue
		}
		for i, e := range k.entries(&p.Lists) {
			if p.fixed(k, e) != "" {
				continue
			}
			at := fmt.Sprintf("%s.%d.", k.field(), i)
			if r := e.shared(); r.conditional() && r.Group == "" {
				c.Errors.Add(at+"group", "Wähle die Sicherheitsgruppe für die Bedingung.")
			}
			if field, message := e.check(); message != "" {
				c.Errors.Add(at+field, message)
			}
		}
	}
}

var (
	targetField = regexp.MustCompile(`\.target(\.group_id)?$`)
	itemField   = regexp.MustCompile(`^(\d+)\.(.*)$`)
)

// at is where the form shows an error of the app: "items.2.target.group_id" → "gpp.drives.2.group".
func (k *kind) at(field string) string {
	rest, ok := strings.CutPrefix(field, "items")
	if !ok || rest != "" && rest[0] != '.' {
		return field
	}
	rest = strings.TrimPrefix(rest, ".")
	if m := itemField.FindStringSubmatch(rest); m != nil && k.errAt != nil {
		rest = m[1] + "." + k.errAt(m[2])
	}
	if rest == "" {
		return k.field()
	}
	return k.field() + "." + targetField.ReplaceAllString(rest, ".group")
}

// savePreferences sends every list that changed; it stops at the first the app refuses.
func (p *policies) savePreferences(c *live.Ctx) (bool, error) {
	for _, k := range kinds {
		if !p.differs(k) {
			continue
		}
		list := []any{}
		for _, e := range k.entries(&p.Lists) {
			list = append(list, p.pack(k, e))
		}
		res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: p.listPath(p.SettingsOf, k), Body: map[string]any{"items": list}, Field: k.at})
		if res == nil {
			return false, err
		}
		var answer items
		if err := res.JSON(&answer); err != nil {
			return false, err
		}
		if err := p.unpack(k, answer.Items); err != nil {
			return false, err
		}
	}
	return true, nil
}

// ---- buttons -----------------------------------------------------------------------------------

func (p *policies) addRow(c *live.Ctx, k *kind) bool {
	list := k.rows(&p.Lists)
	n := len(list.all())
	if n >= k.max {
		c.Errors.Add(k.field(), k.full)
		return false
	}
	e := k.blank(&p.Lists)
	e.shared().Condition = everyone
	list.add(e)
	p.Row = k.key + "." + strconv.Itoa(n)
	return true
}

func (p *policies) addPreference(c *live.Ctx, args live.Args) error {
	if k := kindOf(args.String(0)); k != nil && p.Supported[k.key] {
		p.addRow(c, k)
	}
	return nil
}

// row is the list and the row an action names; ok is false when there is none.
func (p *policies) row(args live.Args) (k *kind, i int, ok bool) {
	k, i = kindOf(args.String(0)), int(args.Int(1))
	return k, i, k != nil && i >= 0 && i < len(k.entries(&p.Lists))
}

func (p *policies) editPreference(_ *live.Ctx, args live.Args) error {
	if k, i, ok := p.row(args); ok && p.fixed(k, k.entries(&p.Lists)[i]) == "" {
		p.Row = k.key + "." + strconv.Itoa(i)
	}
	return nil
}

func (p *policies) closePreference(*live.Ctx, live.Args) error {
	p.Row = ""
	return nil
}

func (p *policies) removePreference(_ *live.Ctx, args live.Args) error {
	if k, i, ok := p.row(args); ok {
		k.rows(&p.Lists).remove(i)
		p.Row = ""
	}
	return nil
}

// movePreference puts a row before (-1) or after (1) its neighbor; an open one stays open.
func (p *policies) movePreference(_ *live.Ctx, args live.Args) error {
	k, i, ok := p.row(args)
	if !ok {
		return nil
	}
	to := i + int(args.Int(2))
	if to < 0 || to >= len(k.entries(&p.Lists)) {
		return nil
	}
	k.rows(&p.Lists).swap(i, to)
	switch p.open(k) {
	case i:
		p.Row = k.key + "." + strconv.Itoa(to)
	case to:
		p.Row = k.key + "." + strconv.Itoa(i)
	}
	return nil
}

// open is the row of the list that is open, -1 for none.
func (p *policies) open(k *kind) int {
	if key, at, _ := strings.Cut(p.Row, "."); key == k.key {
		if i, err := strconv.Atoi(at); err == nil && i < len(k.entries(&p.Lists)) {
			return i
		}
	}
	return -1
}

var conditionField = regexp.MustCompile(`^gpp\.(\w+)\.(\d{1,3})\.condition$`)

// conditionChanged forgets the group once a row is for everyone.
func (p *policies) conditionChanged(path string) {
	m := conditionField.FindStringSubmatch(path)
	if m == nil {
		return
	}
	i, _ := strconv.Atoi(m[2])
	if k := kindOf(m[1]); k != nil && i < len(k.entries(&p.Lists)) {
		if r := k.entries(&p.Lists)[i].shared(); !r.conditional() {
			r.Group, r.GroupName = "", ""
		}
	}
}

// ---- what the templates need -------------------------------------------------------------------

// line is a row as the templates see it.
type line struct {
	p        *policies
	k        *kind
	e        entry
	i        int
	changed  bool
	audience string
	messages []string
}

func (p *policies) lines(k *kind, errors live.Errors) []line {
	changed, _ := p.changed(k)
	var out []line
	for i, e := range k.entries(&p.Lists) {
		l := line{p: p, k: k, e: e, i: i, changed: changed[i], audience: k.audience(e.shared(), p.groupName(e.shared()))}
		for _, name := range slices.Sorted(maps.Keys(errors)) {
			if strings.HasPrefix(name, l.model("")) {
				l.messages = append(l.messages, errors[name]...)
			}
		}
		out = append(out, l)
	}
	return out
}

func (l *line) model(field string) string { return fmt.Sprintf("%s.%d.%s", l.k.field(), l.i, field) }
func (l *line) id(name string) string     { return name + "-" + strconv.Itoa(l.i) }

func (l *line) isNew() bool { return l.e.shared().UID == "" }
func (l *line) fixed() bool { return l.p.fixed(l.k, l.e) != "" }

// groupName is the name of the group a row is for, "" without one.
func (p *policies) groupName(r *rule) string {
	if r.Group == "" {
		return ""
	}
	if name := ui.LabelOf(p.groups, r.Group); name != r.Group {
		return name
	}
	return r.GroupName
}

func orDash(v string) string { return cmp.Or(v, "–") }

var gppActions = []ui.Option{{Value: "update", Label: "Aktualisieren"}, {Value: "create", Label: "Erstellen"}, {Value: "replace", Label: "Ersetzen"}, {Value: "delete", Label: "Löschen"}}

// offer adds what is missing in a selection, by id and name.
func offer(list []ui.Option, names texts, group string) []ui.Option {
	for _, id := range slices.Sorted(maps.Keys(names)) {
		if !slices.ContainsFunc(list, func(o ui.Option) bool { return o.Value == id }) {
			list = append(list, ui.Option{Value: id, Label: cmp.Or(names[id], id), Group: group})
		}
	}
	return list
}
