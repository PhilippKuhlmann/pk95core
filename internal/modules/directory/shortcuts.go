package directory

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// shortcuts lead to a web address, or to a file or program on a share (PK95 AD 1.3.0): user configuration.
var shortcuts = &kind{
	key: "shortcuts", endpoint: "shortcuts", scope: userScope, since: "1.3.0", max: 50,
	title: "Verknüpfungen", area: "Verknüpfungen",
	intro: "Legt bei der Anmeldung Verknüpfungen auf dem Desktop oder im Startmenü an, etwa zum Intranet oder zu einem Programm auf einer Freigabe.",
	words: "verknüpfungen verknüpfung desktop startmenü links einstellungen",
	add:   "Verknüpfung hinzufügen", empty: "Noch keine Verknüpfungen.", fresh: "Neue Verknüpfung", full: "Höchstens 50 Verknüpfungen je Gruppenrichtlinie.",
	gets: "bekommen diese Verknüpfung", earlier: "früher anlegen", later: "später anlegen",
	one: "Verknüpfung", many: "Verknüpfungen", listOne: "Verknüpfung", listMany: "Verknüpfungen",
	actions: map[string]string{
		"update":  "Legt die Verknüpfung an oder ändert sie (üblich).",
		"create":  "Legt sie nur an, wenn es sie noch nicht gibt.",
		"replace": "Löscht sie und legt sie neu an.",
		"delete":  "Löscht die Verknüpfung.",
	},
	columns: []column{{"Name", ""}, {"Ziel", "hidden md:table-cell"}, {"Ort", "hidden lg:table-cell"}, {"Gilt für", "hidden sm:table-cell"}, {"Aktion", "hidden md:table-cell"}},
	rows:    func(l *lists) rows { return rowsOf[shortcut, *shortcut]{&l.Shortcuts} },
	blank: func(*lists) entry {
		return &shortcut{Kind: "url", Location: "desktop", Icon: "0", Action: "update"}
	},
}

type shortcut struct {
	rule
	Name      string      `json:"name"`
	Kind      string      `json:"target_type"` // url or file
	Target    string      `json:"target_path"`
	Location  string      `json:"location"`
	Arguments string      `json:"arguments"`
	IconPath  string      `json:"icon_path"`
	Icon      modules.Num `json:"icon_index"`
	Action    string      `json:"action"`
}

var (
	locations     = []ui.Option{{Value: "desktop", Label: "Desktop"}, {Value: "start_menu", Label: "Startmenü"}, {Value: "programs", Label: "Startmenü → Programme"}}
	shortcutKinds = []ui.Option{{Value: "url", Label: "Webadresse (URL)"}, {Value: "file", Label: "Datei oder Programm (UNC-Pfad)"}}
)

func (s *shortcut) read(item []byte) error {
	err := json.Unmarshal(item, s)
	s.Icon = cmp.Or(s.Icon, "0")
	return err
}

func (s *shortcut) file() bool { return s.Kind == "file" }

func (s *shortcut) body() map[string]any {
	arguments := ""
	if s.file() {
		arguments = strings.TrimSpace(s.Arguments)
	}
	return map[string]any{"name": strings.TrimSpace(s.Name), "target_type": s.Kind, "target_path": strings.TrimSpace(s.Target), "location": s.Location,
		"arguments": arguments, "icon_path": strings.TrimSpace(s.IconPath), "icon_index": cmp.Or(s.Icon, "0").Typed(), "action": s.Action}
}

// check: the index is one byte in the file of the policy.
func (s *shortcut) check() (field, message string) {
	if text := strings.TrimSpace(string(s.Icon)); text != "" {
		if _, err := strconv.ParseUint(text, 10, 8); err != nil {
			return "icon_index", "Der Index ist eine Zahl von 0 bis 255."
		}
	}
	return "", ""
}

func (s *shortcut) label() string   { return cmp.Or(s.Name, "Verknüpfung") }
func (s *shortcut) heading() string { return "Verknüpfung " + s.Name }
func (s *shortcut) search() string {
	return s.Name + " " + s.Target + " " + ui.LabelOf(locations, s.Location)
}

func (s *shortcut) cells(l *line) templ.Component  { return shortcutCells(s, l) }
func (s *shortcut) fields(l *line) templ.Component { return shortcutFields(s, l) }
