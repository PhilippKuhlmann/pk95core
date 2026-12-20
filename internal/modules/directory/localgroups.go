package directory

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/ui"
)

// localGroups change who belongs to the built-in local groups of the computers (PK95 AD 1.3.0): computer
// configuration, Groups.xml.
var localGroups = &kind{
	key: "local_groups", endpoint: "local-groups", scope: computerScope, since: "1.3.0", max: len(localGroupNames),
	title: "Lokale Gruppen", area: "Lokale Benutzer und Gruppen",
	intro: "Ändert auf den Computern die Mitglieder lokaler Gruppen, etwa wer Administrator ist oder sich per Remotedesktop anmelden darf.",
	hint:  "Mitglieder sind Benutzer und Sicherheitsgruppen der Domäne; lokale Konten der Rechner lassen sich hier nicht wählen. Entfernt eine Zeile bei den Administratoren alle anderen Mitglieder, nimmt PK95 AD Domain Admins immer auf.",
	words: "lokale gruppen benutzer administratoren remotedesktop mitglieder einstellungen",
	add:   "Lokale Gruppe hinzufügen", empty: "Noch keine lokalen Gruppen.", fresh: "Neue lokale Gruppe", full: "Jede lokale Gruppe kommt je Gruppenrichtlinie höchstens einmal vor.",
	gets: "bekommen diese Änderung", earlier: "früher anwenden", later: "später anwenden",
	one: "Gruppe", many: "Gruppen", listOne: "lokale Gruppe", listMany: "lokale Gruppen",
	columns: []column{{"Lokale Gruppe", ""}, {"Mitglieder", "hidden sm:table-cell"}, {"Gilt für", "hidden sm:table-cell"}},
	rows:    func(l *lists) rows { return rowsOf[localGroup, *localGroup]{&l.LocalGroups} },
	blank: func(l *lists) entry {
		return &localGroup{Local: freeGroup(l.LocalGroups), Add: []string{}, Remove: []string{}, Names: texts{}}
	},
	errAt: func(field string) string {
		switch {
		case field == "group":
			return "local_group"
		case strings.HasPrefix(field, "members."):
			return "members" // below both selections
		}
		return field
	},
}

const administrators = "administrators"

var localGroupNames = []ui.Option{
	{Value: administrators, Label: "Administratoren"}, {Value: "remote_desktop_users", Label: "Remotedesktopbenutzer"}, {Value: "users", Label: "Benutzer"},
	{Value: "remote_management_users", Label: "Remoteverwaltungsbenutzer"}, {Value: "backup_operators", Label: "Sicherungs-Operatoren"},
	{Value: "event_log_readers", Label: "Ereignisprotokollleser"}, {Value: "network_configuration_operators", Label: "Netzwerkkonfigurations-Operatoren"},
}

const maxMembers = 100

type localGroup struct {
	rule
	Local       string   `json:"local_group"` // "group" is the one of the condition
	Add         []string `json:"add_ids"`
	Remove      []string `json:"remove_ids"`
	OtherUsers  bool     `json:"remove_other_users"`
	OtherGroups bool     `json:"remove_other_groups"`
	Names       texts    `json:"names"` // of the members, as the app knows them
}

func usedBy(list []localGroup, group string) bool {
	return slices.ContainsFunc(list, func(g localGroup) bool { return g.Local == group })
}

// freeGroup is the first local group the policy does not change yet.
func freeGroup(list []localGroup) string {
	for _, g := range localGroupNames {
		if !usedBy(list, g.Value) {
			return g.Value
		}
	}
	return administrators
}

func (g *localGroup) read(item []byte) error {
	var in struct {
		Group   string `json:"group"`
		Members []struct {
			ref
			Action string `json:"action"`
		} `json:"members"`
		OtherUsers  bool `json:"remove_other_users"`
		OtherGroups bool `json:"remove_other_groups"`
	}
	if err := json.Unmarshal(item, &in); err != nil {
		return err
	}
	g.Local, g.OtherUsers, g.OtherGroups = cmp.Or(in.Group, administrators), in.OtherUsers, in.OtherGroups
	for _, m := range in.Members {
		if m.Action == "remove" {
			g.Remove = append(g.Remove, m.ID)
		} else {
			g.Add = append(g.Add, m.ID)
		}
		g.Names[m.ID] = m.Name
	}
	return nil
}

func (g *localGroup) body() map[string]any {
	members := []any{}
	for _, id := range g.Add {
		members = append(members, map[string]any{"id": id, "action": "add"})
	}
	for _, id := range g.Remove {
		members = append(members, map[string]any{"id": id, "action": "remove"})
	}
	return map[string]any{"group": g.Local, "members": members, "remove_other_users": g.OtherUsers, "remove_other_groups": g.OtherGroups}
}

func (g *localGroup) check() (field, message string) {
	if slices.ContainsFunc(g.Add, func(id string) bool { return slices.Contains(g.Remove, id) }) {
		return "members", "Ein Konto kann nicht zugleich hinzugefügt und entfernt werden."
	}
	if len(g.Add)+len(g.Remove) > maxMembers {
		return "members", "Höchstens 100 Mitglieder je lokaler Gruppe."
	}
	return "", ""
}

// removes says what the two switches take out: "Benutzer und Gruppen".
func (g *localGroup) removes() string {
	switch {
	case g.OtherUsers && g.OtherGroups:
		return "Benutzer und Gruppen"
	case g.OtherUsers:
		return "Benutzer"
	case g.OtherGroups:
		return "Gruppen"
	}
	return ""
}

// named are members by their names.
func (g *localGroup) named(p *policies, ids []string) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		if names[i] = ui.LabelOf(p.accounts, id); names[i] == id {
			names[i] = cmp.Or(g.Names[id], id)
		}
	}
	return strings.Join(names, ", ")
}

func (g *localGroup) label() string   { return ui.LabelOf(localGroupNames, g.Local) }
func (g *localGroup) heading() string { return "Lokale Gruppe " + g.label() }
func (g *localGroup) search() string {
	names := make([]string, 0, len(g.Names))
	for _, name := range g.Names {
		names = append(names, name)
	}
	return g.label() + " " + g.Local + " " + strings.Join(names, " ")
}

func (g *localGroup) cells(l *line) templ.Component  { return localGroupCells(g, l) }
func (g *localGroup) fields(l *line) templ.Component { return localGroupFields(g, l) }
