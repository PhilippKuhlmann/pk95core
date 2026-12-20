package web

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestADPolicyPreferencesAreSections(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-1")
	p.want("settingsTab", "computer")
	p.shows("Computer", "1", "Benutzer", "1", "Einstellungen (Lokale Benutzer und Gruppen)", "Lokale Gruppen", "1 Gruppe", "Administratoren", "+", "Vertrieb", "Alle Computer")
	p.has(`data-gpp-section="local_groups"`)
	p.lacks(`data-gpp-section="printers"`)
	p.set("settingsTab", "user").shows("Einstellungen (Laufwerkszuordnungen, Drucker, Verknüpfungen)", "0 Laufwerke", "Noch keine Netzlaufwerke.", "1 Drucker", `\\print\buero`, "Standard", "Mitglieder von Vertrieb",
		"0 Verknüpfungen", "Noch keine Verknüpfungen.")
	p.has("PrintNightmare", "data-gpp-hint")
	for needle, section := range map[string]string{"drucker": "printers", "BUERO": "printers", "startmenü": "shortcuts", "laufwerk": "drives"} {
		p.set("settingsSearch", needle).has(`data-gpp-section="` + section + `"`)
		p.times(1, "data-gpp-section")
	}
	p.send(step{"settingsSearch": "", "onlyConfigured": true}).has(`data-gpp-section="printers"`)
	p.times(1, "data-gpp-section")

	p.call("openSettings", "gp-2").want("onlyConfigured", false)
	for _, needle := range []string{"netz", "vertrieb", "v:"} {
		p.set("settingsSearch", needle).has(`data-gpp-section="drives"`)
	}
	p.set("settingsSearch", "kennwortschutz").lacks("data-gpp-section", "data-gpp-heading")
}

func TestADPolicyPreferencesOfOlderApps(t *testing.T) {
	w := gpoPages(t)
	for _, id := range []string{"gp-1", "gp-2"} {
		delete(w.policies[id], "preference_counts")
		w.answer("ad", step{"/api/gpos/" + id + "/local-groups": 404, "/api/gpos/" + id + "/printers": 404, "/api/gpos/" + id + "/shortcuts": 404})
	}
	w.policies["gp-2"]["drive_count"] = 2
	p := w.page("ad", "gpo")
	p.shows("2 Netzlaufwerke")
	p.hides("1 Drucker")
	w.asked("ad")
	p.call("openSettings", "gp-1").shows("ab PK95 AD 1.3.0", "Lokale Gruppen per Gruppenrichtlinie gibt es ab PK95 AD 1.3.0.")
	p.call("addGpp", "printers").want("gppEditing", "")
	p.set("settingsTab", "user").shows("Netzlaufwerk hinzufügen", "Drucker per Gruppenrichtlinie gibt es ab PK95 AD 1.3.0.")
	p.set("onlyConfigured", true).lacks(`data-gpp-section="printers"`)
	if slices.Contains(w.asked("ad"), "/api/users") {
		t.Error("ohne lokale Gruppen braucht niemand die Benutzer")
	}

	// before 1.1.0 there are no drives either; the settings go on
	w.answer("ad", step{"/api/gpos/gp-2/drives": 404})
	p.call("openSettings", "gp-2").shows("Netzlaufwerke per Gruppenrichtlinie gibt es ab PK95 AD 1.1.0.")
	p.hides("Netzlaufwerk hinzufügen")
	p.set("settings.deny_cmd", "1").call("saveSettings").want("settingsFor", "")
	w.sends("ad PUT /api/gpos/gp-2/settings")
	p = w.open("/apps/ad/gpo?laufwerk="+url.QueryEscape(`\\nas\x`), "ad.gpo").call("openSettings", "gp-2")
	p.notice("error", "Netzlaufwerke per Gruppenrichtlinie gibt es ab PK95 AD 1.1.0.")
}

func TestADPolicyDrives(t *testing.T) {
	w := gpoPages(t)
	locked := w.lists["gp-2/drives"]["items"].(list)[1]
	p := w.page("ad", "gpo").call("openSettings", "gp-2")
	p.shows("Laufwerk", "Pfad", "Bezeichnung", "Gilt für", "Aktion", "V:", driveOfSales, "Mitglieder von Vertrieb", "Aktualisieren", "P:", "Alle Benutzer", "Enthält ein gespeichertes Kennwort (unsicher, MS14-025). Bitte in der GPMC entfernen.")
	p.has("Fileserver oder NAS", "data-gpp-readonly", "P: \\\\nas\\privat entfernen")
	p.lacks("P: \\\\nas\\privat bearbeiten")
	p.call("editGpp", "drives", 1).want("gppEditing", "") // only to look at
	p.call("editGpp", "drives", 9).want("gppEditing", "")
	p.call("editGpp", "drives", 0).holds("gpp.drives.0.condition", "member")
	p.shows("Netzlaufwerk V:", "Bedingung", "Alle Benutzer", "Nur Mitglieder der Gruppe", "Alle außer Mitgliedern der Gruppe", "Gruppe Vertrieb öffnen", "Verbindet das Laufwerk oder ändert eine bestehende Verbindung (üblich).")
	p.has(`href="/apps/ad/groups?q=Vertrieb"`)

	p.call("addGpp", "drives").want("gppEditing", "drives.2")
	p.holds("gpp.drives.2.letter", "H")
	p.holds("gpp.drives.2.reconnect", true)
	p.has(`placeholder="\\nas\freigabe"`)
	p.shows("Neues Netzlaufwerk", "Alle Benutzer, für die diese Gruppenrichtlinie gilt, bekommen dieses Laufwerk.")
	p.send(step{"gpp.drives.2.path": `\\nas\technik`, "gpp.drives.2.label": "Technik", "gpp.drives.2.condition": "not_member"}).shows("Wähle die Sicherheitsgruppe.")
	p.set("gpp.drives.2.group", "g-v").shows("Alle außer Mitgliedern von Vertrieb bekommen dieses Laufwerk.")
	p.call("moveGpp", "drives", 2, -1).want("gppEditing", "drives.1") // the open row goes along
	p.call("closeGpp").shows("neu", `\\nas\technik`, "Technik", "1 Änderung")
	p.call("moveGpp", "drives", 0, -1).holds("gpp.drives.0.uid", "{A1}")
	p.send(step{"gpp.drives.0.label": "Verkauf", "gpp.drives.0.visibility": "hide"}).shows("geändert", "Ausblenden", "2 Änderungen")
	p.call("saveSettings").notice("success", saved)
	items := w.sentItems("gp-2/drives")
	w.sends("ad PUT /api/gpos/gp-2/drives") // no settings
	same(t, items[0], step{"uid": "{A1}", "letter": "V", "first_available": false, "path": driveOfSales, "label": "Verkauf", "action": "update", "reconnect": true, "visibility": "hide",
		"target": step{"group_id": "g-v", "not": false}})
	same(t, items[1], step{"letter": "H", "first_available": false, "path": `\\nas\technik`, "label": "Technik", "action": "update", "reconnect": true, "visibility": "unchanged",
		"target": step{"group_id": "g-v", "not": true}}) // a new one has no id
	back := maps.Clone(items[2].(map[string]any))
	want := maps.Clone(locked.(step))
	delete(back, "filters") // the number in it does not fit into a float here, see TestADPolicyRowsGoBackUnread
	delete(want, "filters")
	same(t, back, want)

	// for all: the group goes. A row left out is deleted, also one that can only be looked at
	p.call("openSettings", "gp-2").call("editGpp", "drives", 0).set("gpp.drives.0.condition", "all").holds("gpp.drives.0.group", "")
	p.call("removeGpp", "drives", 2).shows("2 Änderungen")
	p.call("saveSettings").want("settingsFor", "")
	items = w.sentItems("gp-2/drives")
	if len(items) != 2 || items[0].(map[string]any)["target"] != nil || items[1].(map[string]any)["uid"] != "{NEW-1}" {
		t.Errorf("gesendet: %v", items)
	}

	// another order is one change
	p.call("openSettings", "gp-2").call("moveGpp", "drives", 0, 1).shows("1 Änderung")
	p.lacks("data-changed")
	p.call("moveGpp", "drives", 0, 1).shows("Keine Änderungen")
}

func TestADPolicyDriveErrors(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-2").call("addGpp", "drives").call("closeGpp")
	p.send(step{"gpp.drives.2.path": `\\nas\x`, "gpp.drives.2.condition": "member", "settings.deny_cmd": "1", "settingsTab": "computer", "settingsSearch": "update"}, call("saveSettings"))
	p.refuses("gpp.drives.2.group")
	p.want("settingsTab", "user")
	p.want("settingsSearch", "")
	p.want("gppEditing", "drives.2")
	p.shows("Wähle die Sicherheitsgruppe für die Bedingung.")
	w.untouched() // not even the settings

	p.send(step{"gpp.drives.2.condition": "all", "settings.deny_cmd": "", "gpp.drives.2.letter": "V"}, call("saveSettings")).refuses("gpp.drives.2.letter")
	p.shows("Der Buchstabe V: ist in dieser Gruppenrichtlinie schon vergeben.")
	p.want("settingsFor", "gp-2")
	p.send(step{"gpp.drives.2.first_available": true, "gpp.drives.2.path": `nas\x`}, call("saveSettings")).refuses("gpp.drives.2.path")
	p.send(step{"gpp.drives.2.path": `\\nas\x`, "gpp.drives.2.condition": "member", "gpp.drives.2.group": "g-weg"}, call("saveSettings")).refuses("gpp.drives.2.group")
	p.shows("Die Gruppe gibt es nicht.")
	p.send(step{"gpp.drives.2.condition": "all"}, call("saveSettings")).want("settingsFor", "")
	if last := w.sentItems("gp-2/drives")[2].(map[string]any); last["letter"] != "V" || last["first_available"] != true || last["target"] != nil {
		t.Errorf("gesendet: %v", last)
	}

	rows := list{}
	for range 50 {
		rows = append(rows, step{"uid": "", "condition": "all", "letter": "X", "first_available": true, "path": `\\nas\x`, "action": "update", "visibility": "unchanged"})
	}
	p.call("openSettings", "gp-2").set("gpp.drives", rows).call("addGpp", "drives").refuses("gpp.drives")
	p.shows("50 von 50", "Höchstens 50 Netzlaufwerke je Gruppenrichtlinie.")
}

// What Core cannot edit it must not change either: numbers, unknown fields, their order.
func TestADPolicyRowsGoBackUnread(t *testing.T) {
	w := gpoPages(t)
	delete(w.lists["gp-2/drives"]["items"].(list)[1].(step), "uid") // also without an id
	p := w.page("ad", "gpo").call("openSettings", "gp-2")
	if !strings.Contains(p.snapshot, `\"from\":9007199254740993`) {
		t.Error("die Zeile kommt nicht unverändert an")
	}
	// a row cannot be made editable, and what is kept for it cannot be changed
	p.send(step{"gpp.drives.1.readonly": false, "gpp.drives.1.path": `\\böse\x`}, call("editGpp", "drives", 1)).want("gppEditing", "")
	p.call("saveSettings")
	if row := w.sentItems("gp-2/drives")[1].(map[string]any); row["path"] != `\\nas\privat` || row["filters"] == nil || row["uid"] != nil {
		t.Errorf("gesendet: %v", row)
	}
	p.call("openSettings", "gp-2")
	if p.send(step{"gppFixed": step{}}); p.status == 200 {
		t.Error("die gesperrten Zeilen lassen sich vom Browser ändern")
	}
}

func TestADPolicyLocalGroups(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-1").call("editGpp", "local_groups", 0)
	p.holds("gpp.local_groups.0.add_ids", []string{"g-v"})
	p.shows("Lokale Gruppe Administratoren", "Hinzufügen", "Vertrieb", "Entfernen", "Domain Admins lässt sich aus den Administratoren nicht entfernen.")
	p.has(choice("m-1"), choice("g-da"))
	p.lacks("data-remove-others-warning")
	p.send(step{"gpp.local_groups.0.add_ids": list{"g-v", "m-1"}, "gpp.local_groups.0.remove_other_users": true}).shows("Vertrieb, Max Muster", "Achtung: alle anderen Benutzer werden entfernt", "Domain Admins nimmt PK95 AD dabei immer auf.")
	p.set("gpp.local_groups.0.remove_other_groups", true).shows("Achtung: alle anderen Benutzer und Gruppen werden entfernt")
	p.call("closeGpp").shows("Alle anderen Benutzer und Gruppen werden entfernt")
	p.call("addGpp", "local_groups").holds("gpp.local_groups.1.local_group", "remote_desktop_users")
	p.shows("Administratoren (schon in dieser Gruppenrichtlinie)")

	// the group of the condition is another field than the local group
	p.send(step{"gpp.local_groups.1.add_ids": list{"g-du"}, "gpp.local_groups.1.condition": "member", "gpp.local_groups.1.group": "g-v"})
	p.shows("Mitglieder von Vertrieb bekommen diese Änderung.")
	p.set("gpp.local_groups.1.condition", "all").holds("gpp.local_groups.1.group", "")
	p.holds("gpp.local_groups.1.local_group", "remote_desktop_users")
	p.call("saveSettings").want("settingsFor", "")
	same(t, w.sentItems("gp-1/local-groups"), list{
		step{"uid": "{L1}", "group": "administrators", "members": list{step{"id": "g-v", "action": "add"}, step{"id": "m-1", "action": "add"}}, "remove_other_users": true, "remove_other_groups": true, "target": nil},
		step{"group": "remote_desktop_users", "members": list{step{"id": "g-du", "action": "add"}}, "remove_other_users": false, "remove_other_groups": false, "target": nil}})
	// the app has added Domain Admins
	p.call("openSettings", "gp-1").holds("gpp.local_groups.0.add_ids", []string{"g-da", "g-v", "m-1"})

	p.set("settingsTab", "user").send(step{"gpp.local_groups.0.add_ids": list{"g-v"}, "gpp.local_groups.0.remove_ids": list{"g-da"}}, call("saveSettings")).refuses("gpp.local_groups.0.members")
	p.want("settingsTab", "computer")
	p.want("gppEditing", "local_groups.0")
	p.shows("Domain Admins kann nicht aus den lokalen Administratoren entfernt werden.")
	p.send(step{"gpp.local_groups.1.local_group": "administrators", "gpp.local_groups.0.remove_ids": list{}}, call("saveSettings")).refuses("gpp.local_groups.1.local_group")

	// what is clear without the app does not get there
	w.changes()
	p.set("gpp.local_groups.0.remove_ids", list{"g-v"}).call("saveSettings").refuses("gpp.local_groups.0.members")
	p.shows("Ein Konto kann nicht zugleich hinzugefügt und entfernt werden.")
	many := list{}
	for i := range 100 {
		many = append(many, fmt.Sprintf("x-%d", i))
	}
	p.set("gpp.local_groups.0.remove_ids", many).call("saveSettings").refuses("gpp.local_groups.0.members")
	p.shows("Höchstens 100 Mitglieder je lokaler Gruppe.")
	w.untouched()
}

func TestADPolicyPrintersAndShortcuts(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-1").set("settingsTab", "user").call("addGpp", "printers")
	p.shows("Neuer Drucker", "Freigegebener Drucker eines Druckservers als UNC-Pfad")
	p.has(`placeholder="\\druckserver\buero"`)
	p.send(step{"gpp.printers.1.path": "printer.example.com", "gpp.printers.1.condition": "not_member", "gpp.printers.1.group": "g-weg"}, call("addGpp", "shortcuts")).want("gppEditing", "shortcuts.0")
	p.holds("gpp.shortcuts.0.target_type", "url")
	p.shows("Neue Verknüpfung", `ohne \ / : * ? " < > |.`, "Adresse", "Beginnt mit http:// oder https://.")
	p.hides("Argumente")
	p.send(step{"gpp.shortcuts.0.name": "Intranet", "gpp.shortcuts.0.target_path": "ftp://intranet", "gpp.shortcuts.0.arguments": "-x", "settingsTab": "computer"}, call("saveSettings"))
	p.refuses("gpp.printers.1.group", "gpp.printers.1.path") // all of the first list
	p.want("settingsTab", "user")
	p.want("gppEditing", "printers.1")
	p.shows("Bitte die Freigabe angeben", "Die Gruppe gibt es nicht.")
	p.send(step{"gpp.printers.1.group": "g-v", "gpp.printers.1.path": `\\PRINT\Buero`}, call("saveSettings")).refuses("gpp.printers.1.path")
	p.shows("Dieser Drucker steht schon in der Richtlinie.")
	p.set("gpp.printers.1.path", `\\print\lager`).call("saveSettings").refuses("gpp.shortcuts.0.target_path")
	p.want("gppEditing", "shortcuts.0")
	same(t, w.sentItems("gp-1/printers")[1], step{"path": `\\print\lager`, "action": "update", "default": false, "target": step{"group_id": "g-v", "not": true}})
	w.changes()
	for _, index := range []string{"256", "-1", "1.5", "x"} {
		p.send(step{"gpp.shortcuts.0.target_path": "https://intranet.example.de", "gpp.shortcuts.0.icon_index": index}, call("saveSettings")).refuses("gpp.shortcuts.0.icon_index")
	}
	p.shows("Der Index ist eine Zahl von 0 bis 255.")
	w.untouched() // the printers are stored already
	p.send(step{"gpp.shortcuts.0.icon_index": "3", "gpp.shortcuts.0.location": "start_menu"}, call("saveSettings")).want("settingsFor", "")
	same(t, w.sentItems("gp-1/shortcuts"), list{step{"name": "Intranet", "target_type": "url", "target_path": "https://intranet.example.de", "location": "start_menu", "arguments": "",
		"icon_path": "", "icon_index": 3, "action": "update", "target": nil}})
	w.sends("ad PUT /api/gpos/gp-1/shortcuts")

	p.call("openSettings", "gp-1").set("settingsTab", "user").call("editGpp", "shortcuts", 0).set("gpp.shortcuts.0.target_type", "file")
	p.shows("Verknüpfung Intranet", "UNC-Pfad, etwa einer Datei", "Argumente")
	p.send(step{"gpp.shortcuts.0.target_path": `\\srv\apps\tool.exe`, "gpp.shortcuts.0.arguments": "/silent", "gpp.shortcuts.0.icon_index": ""}, call("saveSettings")).want("settingsFor", "")
	if s := w.sentItems("gp-1/shortcuts")[0].(map[string]any); s["target_type"] != "file" || s["arguments"] != "/silent" || s["icon_index"] != 0.0 {
		t.Errorf("gesendet: %v", s)
	}

	// a name only once in a place
	p.call("openSettings", "gp-1").call("addGpp", "shortcuts").send(step{"gpp.shortcuts.1.name": "intranet", "gpp.shortcuts.1.target_path": "https://intranet.example.de", "gpp.shortcuts.1.location": "start_menu"}, call("saveSettings"))
	p.refuses("gpp.shortcuts.1.name")
	p.want("gppEditing", "shortcuts.1")
	p.set("gpp.shortcuts.1.location", "desktop").call("saveSettings").want("settingsFor", "")
}

// PK95 File sends here to connect a share as a drive.
func TestADPolicyTakesDriveFromFile(t *testing.T) {
	w := gpoPages(t)
	p := w.open("/apps/ad/gpo?laufwerk="+url.QueryEscape(`\\nas.example.com\fotos$`), "ad.gpo")
	p.shows("Netzlaufwerk verteilen", "Wähle die Gruppenrichtlinie, die", `\\nas.example.com\fotos$`, "als Laufwerk verbinden soll.")
	p.call("openSettings", "gp-1").want("settingsTab", "user")
	p.want("driveMap", "")
	p.want("gppEditing", "drives.0")
	p.holds("gpp.drives.0.path", `\\nas.example.com\fotos$`)
	p.holds("gpp.drives.0.label", "fotos")
	p.shows("Neues Netzlaufwerk", "1 Änderung")
	p.call("saveSettings").want("settingsFor", "")
	if items := w.sentItems("gp-1/drives"); len(items) != 1 {
		t.Errorf("gesendet: %v", items)
	} else {
		sent := step{"letter": "H", "first_available": false, "path": `\\nas.example.com\fotos$`, "label": "fotos", "action": "update", "reconnect": true, "target": nil}
		for field, want := range sent {
			if got := items[0].(step)[field]; got != want {
				t.Errorf("gesendet, %s: %#v statt %#v", field, got, want)
			}
		}
	}
	p.call("openSettings", "gp-2").want("gppEditing", "") // only once

	p = w.open("/apps/ad/gpo?laufwerk=x", "ad.gpo").call("forgetDriveMap")
	p.lacks("data-drive-map-hint")
}
