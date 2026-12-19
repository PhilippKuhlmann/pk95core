package directory

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/ui"
)

// printers are shared printers of a print server (PK95 AD 1.3.0): user configuration.
var printers = &kind{
	key: "printers", endpoint: "printers", scope: userScope, since: "1.3.0", max: 50,
	title: "Drucker", area: "Drucker", intro: "Verbindet bei der Anmeldung freigegebene Drucker, von oben nach unten.",
	hint:  `Nur freigegebene Drucker eines Druckservers (\\server\drucker), keine TCP/IP-Drucker. Seit den PrintNightmare-Updates installieren normale Benutzer keine Treiber vom Druckserver: Der Druckertreiber muss auf dem Rechner vorinstalliert sein.`,
	words: "drucker druckserver standarddrucker einstellungen",
	add:   "Drucker hinzufügen", empty: "Noch keine Drucker.", fresh: "Neuer Drucker", full: "Höchstens 50 Drucker je Gruppenrichtlinie.",
	gets: "bekommen diesen Drucker", earlier: "früher verbinden", later: "später verbinden",
	one: "Drucker", many: "Drucker", listOne: "Drucker", listMany: "Drucker",
	actions: map[string]string{
		"update":  "Verbindet den Drucker oder ändert eine bestehende Verbindung (üblich).",
		"create":  "Verbindet nur, wenn der Drucker noch nicht verbunden ist.",
		"replace": "Trennt den Drucker und verbindet ihn neu.",
		"delete":  "Trennt den Drucker.",
	},
	columns: []column{{"Drucker", ""}, {"Gilt für", "hidden sm:table-cell"}, {"Aktion", "hidden md:table-cell"}},
	rows:    func(l *lists) rows { return rowsOf[printer, *printer]{&l.Printers} },
	blank:   func(*lists) entry { return &printer{Action: "update"} },
}

type printer struct {
	rule
	Path    string `json:"path"`
	Action  string `json:"action"`
	Default bool   `json:"default"`
}

func (d *printer) read(item []byte) error { return json.Unmarshal(item, d) }

func (d *printer) body() map[string]any {
	return map[string]any{"path": strings.TrimSpace(d.Path), "action": d.Action, "default": d.Default}
}

func (d *printer) label() string   { return cmp.Or(d.Path, "Drucker") }
func (d *printer) heading() string { return "Drucker " + d.Path }
func (d *printer) search() string  { return d.Path + ui.When(d.Default, " standarddrucker", "") }

func (d *printer) cells(l *line) templ.Component  { return printerCells(d, l) }
func (d *printer) fields(l *line) templ.Component { return printerFields(d, l) }
