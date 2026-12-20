package directory

import (
	"encoding/json"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/ui"
)

// drives are network drives (PK95 AD 1.1.0): user configuration, Drives.xml.
var drives = &kind{
	key: "drives", endpoint: "drives", scope: userScope, since: "1.1.0", max: 50,
	title: "Netzlaufwerke", area: "Laufwerkszuordnungen", intro: "Verbindet bei der Anmeldung Laufwerke, von oben nach unten.",
	hint:  "Die Freigaben liegen auf einem Fileserver oder NAS; die Benutzer brauchen dort Rechte mit ihrem Domänenkonto. Kennwörter für Laufwerke speichert PK95 AD bewusst nicht (unsicher, MS14-025).",
	words: "netzlaufwerke laufwerkszuordnungen laufwerke einstellungen",
	add:   "Netzlaufwerk hinzufügen", empty: "Noch keine Netzlaufwerke.", fresh: "Neues Netzlaufwerk", full: "Höchstens 50 Netzlaufwerke je Gruppenrichtlinie.",
	gets: "bekommen dieses Laufwerk", earlier: "früher verbinden", later: "später verbinden",
	one: "Laufwerk", many: "Laufwerke", listOne: "Netzlaufwerk", listMany: "Netzlaufwerke",
	actions: map[string]string{
		"update":  "Verbindet das Laufwerk oder ändert eine bestehende Verbindung (üblich).",
		"create":  "Verbindet nur, wenn der Buchstabe noch frei ist.",
		"replace": "Trennt das Laufwerk und verbindet es neu.",
		"delete":  "Trennt das Laufwerk.",
	},
	columns: []column{{"Laufwerk", ""}, {"Pfad", ""}, {"Bezeichnung", "hidden lg:table-cell"}, {"Gilt für", "hidden sm:table-cell"}, {"Aktion", "hidden md:table-cell"}},
	rows:    func(l *lists) rows { return rowsOf[drive, *drive]{&l.Drives} },
	blank: func(l *lists) entry {
		return &drive{Letter: freeLetter(l.Drives), Action: "update", Reconnect: true, Visibility: "unchanged"}
	},
}

type drive struct {
	rule
	Letter     string `json:"letter"`
	FirstFree  bool   `json:"first_available"` // the first free letter from this one on
	Path       string `json:"path"`
	Label      string `json:"label"`
	Action     string `json:"action"`
	Reconnect  bool   `json:"reconnect"`
	Visibility string `json:"visibility"`
}

var visibilities = []ui.Option{{Value: "unchanged", Label: "Unverändert"}, {Value: "hide", Label: "Ausblenden"}, {Value: "show", Label: "Anzeigen"}}

// letters are those a drive can have; the usual ones come first.
const usualLetters = "HIJKLMNOPQRSTUVWXYZDEFG"

// freeLetter is the first one no other drive of the policy uses.
func freeLetter(list []drive) string {
	free := usualLetters
	for _, d := range list {
		if !d.FirstFree {
			free = strings.ReplaceAll(free, d.Letter, "")
		}
	}
	if free == "" {
		return "Z"
	}
	return free[:1]
}

func (d *drive) read(item []byte) error {
	err := json.Unmarshal(item, d)
	d.Letter = strings.ToUpper(d.Letter)
	return err
}

func (d *drive) body() map[string]any {
	return map[string]any{"letter": strings.ToUpper(strings.TrimSpace(d.Letter)), "first_available": d.FirstFree, "path": strings.TrimSpace(d.Path),
		"label": strings.TrimSpace(d.Label), "action": d.Action, "reconnect": d.Reconnect, "visibility": d.Visibility}
}

func (d *drive) label() string   { return d.Letter + ":" + ui.When(d.Path == "", "", " "+d.Path) }
func (d *drive) heading() string { return "Netzlaufwerk " + d.Letter + ":" }
func (d *drive) search() string  { return d.Letter + ": " + d.Path + " " + d.Label }

func (d *drive) cells(l *line) templ.Component  { return driveCells(d, l) }
func (d *drive) fields(l *line) templ.Component { return driveFields(d, l) }
