package web

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// gpoApp is PK95 AD with two group policies: gp-1 is built in, gp-2 locks the screen of Vertrieb.
type gpoApp struct {
	*adApp
	policies map[string]step
	lists    map[string]step // "gp-1/printers" → {items}
}

const (
	driveOfSales = `\\nas.example.com\vertrieb`
	saved        = "Einstellungen gespeichert. Windows-Rechner übernehmen sie bei der nächsten Aktualisierung (etwa alle 90 Minuten oder mit gpupdate)."
)

func gpoAnswer(id, name string, builtin bool, link, settings step, other step) step {
	return step{"id": id, "guid": "{" + strings.ToUpper(id) + "}", "name": name, "status": "enabled", "builtin": builtin, "created_at": 1762600000000, "changed_at": 1762690000000,
		"version": step{"computer": 1, "user": 0}, "links": list{link}, "sysvol_ok": true, "settings": settings, "other_settings": other}
}

func gpoLink(id, name, kind, path string) step {
	return step{"target_id": id, "target_name": name, "target_type": kind, "target_path": path, "enabled": true, "enforced": false, "order": 1}
}

func gpoPages(t *testing.T) *gpoApp {
	sales := step{"group_id": "g-v", "group_name": "Vertrieb", "not": false}
	w := &gpoApp{adApp: adPages(t), policies: map[string]step{
		"gp-1": gpoAnswer("gp-1", "Default Domain Policy", true, gpoLink("d0", "ad.example.com", "domain", ""), step{}, step{"computer": 4, "user": 0, "extensions": list{"Sicherheit"}}),
		"gp-2": gpoAnswer("gp-2", "Bildschirmsperre", false, gpoLink("v1", "Vertrieb", "ou", "Firma/Vertrieb"), step{"screen_lock_minutes": 10, "deny_cmd": nil}, step{"computer": 0, "user": 0, "extensions": list{}}),
	}, lists: map[string]step{
		"gp-2/drives": {"items": list{
			step{"uid": "{A1}", "letter": "V", "first_available": false, "path": driveOfSales, "label": "Vertrieb", "action": "update", "reconnect": true, "visibility": "unchanged",
				"target": sales, "changed_at": 1762900000000, "readonly": false, "warning": ""},
			step{"uid": "{B2}", "letter": "P", "first_available": false, "path": `\\nas\privat`, "label": "", "action": "update", "reconnect": true, "visibility": "unchanged", "target": nil,
				"changed_at": 1762800000000, "readonly": true, "warning": "Enthält ein gespeichertes Kennwort (unsicher, MS14-025). Bitte in der GPMC entfernen.",
				// what Core does not know comes back as it was
				"filters": list{step{"type": "ip_range", "from": 9007199254740993}}},
		}},
		"gp-1/local-groups": {"items": list{step{"uid": "{L1}", "group": "administrators", "members": list{step{"id": "g-v", "name": "Vertrieb", "kind": "group", "action": "add"}},
			"remove_other_users": false, "remove_other_groups": false, "target": nil, "changed_at": 1762900000000, "readonly": false, "warning": ""}}},
		"gp-1/printers": {"items": list{step{"uid": "{P1}", "path": `\\print\buero`, "action": "update", "default": true, "target": sales, "changed_at": 1762900000000, "readonly": false, "warning": ""}}},
	}}
	catalog := list{
		step{"key": "screen_lock_minutes", "scope": "user", "group": "Desktop", "label": "Bildschirmsperre nach Inaktivität", "type": "int", "min": 1, "max": 600, "unit": "Minuten", "help": "Startet den Bildschirmschoner mit Kennwortschutz."},
		step{"key": "wallpaper_path", "scope": "user", "group": "Desktop", "label": "Hintergrundbild", "type": "string", "max": 260},
		step{"key": "deny_cmd", "scope": "user", "group": "System", "label": "Eingabeaufforderung sperren", "type": "bool"},
		step{"key": "store_off", "editions": list{"enterprise", "education"}, "scope": "computer", "group": "Datenschutz", "label": "Microsoft Store abschalten", "type": "bool"},
		step{"key": "telemetry_level", "scope": "computer", "group": "Datenschutz", "label": "Diagnosedaten", "type": "enum", "options": list{
			step{"value": 0, "label": "Sicherheit", "editions": list{"enterprise", "education"}}, step{"value": 1, "label": "Erforderlich"},
			step{"value": 2, "label": "Alle Editionen", "editions": list{"home", "pro", "enterprise", "education"}}}},
		step{"key": "logon_scripts", "scope": "user", "group": "Skripte", "label": "Anmeldeskripte", "type": "scripts"},
		step{"key": "windows_update_mode", "scope": "computer", "group": "Windows Update", "label": "Automatische Updates", "type": "enum", "options": list{
			step{"value": "off", "label": "Aus"}, step{"value": "notify", "label": "Nur melden"}, step{"value": "auto", "label": "Automatisch installieren"}}},
		step{"key": "logon_banner_text", "scope": "computer", "group": "Anmeldung", "label": "Hinweistext vor der Anmeldung", "type": "text", "max": 2000},
	}
	applied := step{"items": list{step{"precedence": 1, "name": "Bildschirmsperre", "enforced": true, "from_name": "Vertrieb"}, step{"precedence": 2, "name": "Default Domain Policy", "enforced": false, "from_name": "ad.example.com"}}}
	w.answer("ad", step{"/api/gpos": list{w.policies["gp-1"], w.policies["gp-2"]}, "/api/gpos/catalog": catalog, "/api/ous/d0/gpo-inheritance": step{"items": list{}}, "/api/ous/v1/gpo-inheritance": applied})
	for id, policy := range w.policies {
		counts := step{}
		policy["preference_counts"] = counts
		w.answer("ad", step{"/api/gpos/" + id: policy, "PUT /api/gpos/" + id: step{}, "PUT /api/gpos/" + id + "/settings": func(body map[string]any) any {
			sent := body["settings"].(map[string]any)
			if n, ok := sent["screen_lock_minutes"].(float64); ok && n > 600 {
				return invalid(step{"settings.screen_lock_minutes": "Bitte 1 bis 600 Minuten."})
			}
			maps.Copy(policy["settings"].(step), sent)
			return policy
		}})
		for kind, check := range gpoLists {
			at := id + "/" + kind
			if w.lists[at] == nil {
				w.lists[at] = step{"items": list{}}
			}
			count := func() { counts[strings.ReplaceAll(kind, "-", "_")] = len(w.lists[at]["items"].(list)) }
			count()
			w.answer("ad", step{"/api/gpos/" + at: w.lists[at], "PUT /api/gpos/" + at: func(body map[string]any) any {
				answer := w.store(w.lists[at], body["items"].([]any), check)
				count()
				return answer
			}})
		}
	}
	return w
}

// item checks one row, seen are the rows before it.
type item struct {
	step
	seen   list
	refuse func(field, text string)
	app    *gpoApp
}

func (i *item) text(name string) string { return fmt.Sprint(i.step[name]) }

func (i *item) once(field, text string, same func(step) bool) {
	if slices.ContainsFunc(i.seen, func(v any) bool { return same(v.(step)) }) {
		i.refuse(field, text)
	}
}

// gpoLists are the rules of PK95 AD for each list.
var gpoLists = map[string]func(*item){
	"drives": func(i *item) {
		if !strings.HasPrefix(i.text("path"), `\\`) {
			i.refuse("path", `Bitte einen UNC-Pfad wie \\server\freigabe angeben.`)
		}
		if i.step["first_available"] == false {
			i.once("letter", "Der Buchstabe "+i.text("letter")+": ist in dieser Gruppenrichtlinie schon vergeben.", func(o step) bool {
				return o["letter"] == i.step["letter"] && o["first_available"] == false
			})
		}
	},
	"printers": func(i *item) {
		if !regexp.MustCompile(`^\\\\[^\\]+\\[^\\]+$`).MatchString(i.text("path")) {
			i.refuse("path", `Bitte die Freigabe angeben: \\server\drucker.`)
		}
		i.once("path", "Dieser Drucker steht schon in der Richtlinie.", func(o step) bool { return strings.EqualFold(fmt.Sprint(o["path"]), i.text("path")) })
	},
	"shortcuts": func(i *item) {
		if i.step["target_type"] == "url" && !strings.HasPrefix(i.text("target_path"), "http") {
			i.refuse("target_path", "Bitte eine Adresse angeben (https://…).")
		}
		if i.step["target_type"] == "url" && i.step["arguments"] != "" {
			i.refuse("arguments", "Nur bei Verknüpfungen auf Dateien.")
		}
		i.once("name", "Eine Verknüpfung mit diesem Namen gibt es hier schon.", func(o step) bool {
			return o["location"] == i.step["location"] && strings.EqualFold(fmt.Sprint(o["name"]), i.text("name"))
		})
	},
	"local-groups": func(i *item) {
		i.once("group", "Diese lokale Gruppe steht schon in der Richtlinie.", func(o step) bool { return o["group"] == i.step["group"] })
		admins := i.step["group"] == "administrators"
		kept := false
		list := slices.Clone(i.step["members"].([]any))
		i.step["members"] = list
		for n, v := range list {
			m := maps.Clone(v.(map[string]any))
			m["kind"] = "group"
			if g := i.app.groups[fmt.Sprint(m["id"])]; g != nil {
				m["name"] = g["name"]
			} else if u := i.app.users[fmt.Sprint(m["id"])]; u != nil {
				m["name"], m["kind"] = u["display_name"], "user"
			}
			list[n] = m
			if m["id"] == "g-da" {
				kept = true
				if admins && m["action"] == "remove" {
					i.refuse(fmt.Sprintf("members.%d.action", n), "Domain Admins kann nicht aus den lokalen Administratoren entfernt werden.")
				}
			}
		}
		if admins && !kept && (i.step["remove_other_users"] == true || i.step["remove_other_groups"] == true) {
			i.step["members"] = append([]any{step{"id": "g-da", "name": "Domain Admins", "kind": "group", "action": "add"}}, list...)
		}
	},
}

// store takes a list as PK95 AD does: read-only rows stay, new ones get an id, all errors come at once.
func (w *gpoApp) store(have step, items list, check func(*item)) any {
	errors, out := step{}, list{}
	for n, v := range items {
		row := v.(map[string]any)
		if old := slices.IndexFunc(have["items"].(list), func(o any) bool { return o.(step)["uid"] == row["uid"] }); old >= 0 && have["items"].(list)[old].(step)["readonly"] == true {
			out = append(out, have["items"].(list)[old])
			continue
		}
		i := &item{step: maps.Clone(row), seen: out, app: w, refuse: func(field, text string) { errors[fmt.Sprintf("items.%d.%s", n, field)] = text }}
		if target, ok := row["target"].(map[string]any); ok {
			if g := w.groups[fmt.Sprint(target["group_id"])]; g != nil {
				i.step["target"] = step{"group_id": g["id"], "group_name": g["name"], "not": target["not"]}
			} else {
				i.refuse("target.group_id", "Die Gruppe gibt es nicht.")
			}
		}
		check(i)
		if i.step["uid"] == nil {
			i.step["uid"] = fmt.Sprintf("{NEW-%d}", n)
		}
		maps.Copy(i.step, step{"changed_at": 1763000000000, "readonly": false, "warning": ""})
		out = append(out, i.step)
	}
	if len(errors) > 0 {
		return invalid(errors)
	}
	have["items"] = out
	return step{"items": out, "version": step{}}
}

// sentItems are the rows an app got at last.
func (w *gpoApp) sentItems(at string) []any {
	items, _ := w.apps.last("ad PUT /api/gpos/" + at)["items"].([]any)
	return items
}

func (w *gpoApp) sends(want ...string) {
	w.t.Helper()
	if got := w.changes(); !slices.Equal(got, want) {
		w.t.Errorf("gesendet: %v statt %v", got, want)
	}
}

// holds is want for a field within a list: "gpp.drives.2.letter".
func (p *screen) holds(field string, value any) {
	p.b.t.Helper()
	var s struct {
		Data any `json:"data"`
	}
	if err := json.Unmarshal([]byte(p.snapshot), &s); err != nil {
		p.b.t.Fatal(err)
	}
	v := s.Data
	for _, key := range strings.Split(field, ".") {
		if pair, ok := v.([]any); ok && len(pair) == 2 { // a list or an object with its mark
			v = pair[0]
		}
		if l, ok := v.([]any); ok {
			i, _ := strconv.Atoi(key)
			v = l[i]
			continue
		}
		v = v.(map[string]any)[key]
	}
	a, _ := json.Marshal(plain(v))
	if b, _ := json.Marshal(value); string(a) != string(b) {
		p.b.t.Errorf("%s: %s statt %s", field, a, b)
	}
}

func TestADPolicies(t *testing.T) {
	w := gpoPages(t)
	w.policies["gp-2"]["status"], w.policies["gp-2"]["sysvol_ok"] = "user_disabled", false
	w.policies["gp-2"]["links"].(list)[0].(step)["enforced"] = true
	w.policies["gp-1"]["links"].(list)[0].(step)["enabled"] = false
	p := w.page("ad", "gpo")
	p.shows("Gruppenrichtlinien", "Gruppenrichtlinie anlegen", "Default Domain Policy", "Built-in", "1 lokale Gruppe", "1 Drucker", "{GP-1}", "ad.example.com", "(deaktiviert)",
		"Bildschirmsperre", "2 Netzlaufwerke", "Benutzerkonfiguration aus", "SYSVOL prüfen", "{GP-2}", "Firma/Vertrieb", "erzwungen", "09.11.2025",
		"Vererbung", "Hier gilt keine Gruppenrichtlinie.")
	p.has("Bildschirmsperre löschen", "line-through", "wird mit allen Verknüpfungen und dem Ordner in SYSVOL gelöscht.")
	p.lacks("Default Domain Policy löschen", "data-drive-map-hint")
	p.hides("Vererbung blockieren") // the domain has nothing above it
	p.want("target", "d0")

	w.answer("ad", step{"POST /api/gpos": refusal{201, step{"id": "gp-new"}}, "DELETE /api/gpos/gp-2": nothing,
		"DELETE /api/gpos/gp-1": refusal{403, step{"error": "Die Default Domain Policy kann nicht gelöscht werden."}}})
	p.call("create").want("form.status", "enabled")
	p.shows("Gruppenrichtlinie anlegen", "Bis 200 Zeichen, eindeutig.")
	p.lacks(`id="gpo-status"`)
	p.set("form.name", " USB sperren ").call("save").notice("success", "Gruppenrichtlinie USB sperren angelegt. Verknüpfe sie mit der Domäne oder einer OU, damit sie gilt.")
	same(t, w.apps.last("ad POST /api/gpos"), step{"name": "USB sperren"})
	p.want("editing", "")

	// only what changed goes to the app, the name of a built-in policy never
	w.changes()
	p.call("edit", "gp-2").want("form.name", "Bildschirmsperre")
	p.want("form.status", "user_disabled")
	p.call("save").notice("success", "Gruppenrichtlinie gespeichert.")
	w.untouched()
	p.call("edit", "gp-2").send(step{"form.name": "Sperre", "form.status": "enabled"}, call("save")).want("editing", "")
	same(t, w.apps.last("ad PUT /api/gpos/gp-2"), step{"name": "Sperre", "status": "enabled"})
	p.call("edit", "gp-1").shows("Eingebaute Gruppenrichtlinien behalten ihren Namen.")
	p.send(step{"form.name": "Anders", "form.status": "disabled"}, call("save")).want("editing", "")
	same(t, w.apps.last("ad PUT /api/gpos/gp-1"), step{"status": "disabled"})
	w.answer("ad", step{"PUT /api/gpos/gp-2": invalid(step{"name": "Den Namen gibt es schon."})})
	p.call("edit", "gp-2").set("form.name", "Default Domain Policy").call("save").refuses("form.name")
	p.want("editing", "gp-2")

	p.call("cancel").call("delete", "gp-1").notice("error", "Die Default Domain Policy kann nicht gelöscht werden.")
	p.call("delete", "gp-2").notice("success", "Gruppenrichtlinie gelöscht.")
	w.changes()
	p.call("save") // no window is open
	p.call("saveSettings")
	w.untouched()
	if p.send(step{"editing": "gp-2"}); p.status == 200 {
		t.Error("das offene Fenster lässt sich vom Browser setzen")
	}
}

func TestADPoliciesWithoutDomain(t *testing.T) {
	w := gpoPages(t)
	w.answer("ad", step{"/api/ous": noDomain, "/api/gpos": noDomain})
	p := w.page("ad", "gpo")
	p.shows("Die Domäne ist noch nicht eingerichtet", "Zum Einrichtungsassistenten")
	p.hides("anlegen", "antwortet nicht", "Vererbung")

	w = gpoPages(t)
	w.answer("ad", step{"/api/gpos": refusal{503, step{"error": "Samba startet neu."}}})
	p = w.page("ad", "gpo")
	p.shows("PK95 AD antwortet nicht", "Samba startet neu.")
	p.hides("Noch keine Gruppenrichtlinien.")
	w.answer("ad", step{"/api/gpos": list{}})
	p.call("$refresh").shows("Noch keine Gruppenrichtlinien.")
}

func TestADPolicyLinks(t *testing.T) {
	w := gpoPages(t)
	at := "/api/gpos/gp-2/links"
	w.answer("ad", step{"POST " + at: refusal{201, step{}}, "PUT " + at + "/v1": step{}, "DELETE " + at + "/f1": nothing, "PUT /api/ous/v1": step{}})
	w.policies["gp-1"]["links"] = append(w.policies["gp-1"]["links"].(list), step{"target_id": "v1", "target_name": "Vertrieb", "target_path": "Firma/Vertrieb", "enabled": true, "enforced": false, "order": 2})
	p := w.page("ad", "gpo").call("links", "gp-2")
	p.shows("Verknüpfungen von Bildschirmsperre", "Firma/Vertrieb", "Aktiv", "Erzwungen", "1 von 2", "Verknüpfen")
	p.has(`updateLink("gp-2", "v1", 'enabled', false)`, `updateLink("gp-2", "v1", 'enforced', true)`, `updateLink("gp-2", "v1", 'order', 2)`, "Bildschirmsperre gilt danach nicht mehr für Firma/Vertrieb. Die Gruppenrichtlinie selbst bleibt.",
		"ad.example.com (Domäne)")
	p.call("addLink").refuses("linkTarget")
	p.shows("Wähle die Domäne oder eine OU.")
	p.set("linkTarget", "f1").call("addLink").notice("success", "Verknüpft.")
	p.refuses()
	p.want("linkTarget", "")
	same(t, w.apps.last("ad POST "+at), step{"target_id": "f1", "enabled": true, "enforced": false})
	w.answer("ad", step{"POST " + at: invalid(step{"target_id": "Schon verknüpft."})})
	p.set("linkTarget", "f1").call("addLink").refuses("target_id")

	w.changes()
	p.call("updateLink", "gp-2", "v1", "enforced", true).notice("success", "Verknüpfung erzwungen.")
	same(t, w.apps.last("ad PUT "+at+"/v1"), step{"enforced": true})
	p.call("updateLink", "gp-2", "v1", "enabled", false).notice("success", "Verknüpfung deaktiviert.")
	p.call("updateLink", "gp-2", "v1", "order", 2).notice("success", "Reihenfolge geändert.")
	same(t, w.apps.last("ad PUT "+at+"/v1"), step{"order": 2})
	p.call("updateLink", "gp-2", "v1", "bogus", 1)
	p.call("removeLink", "gp-2", "f1").notice("success", "Verknüpfung entfernt.")
	put := "ad PUT " + at + "/v1"
	w.sends(put, put, put, "ad DELETE "+at+"/f1")

	// nothing is linked at all
	w.policies["gp-2"]["links"] = list{}
	w.answer("ad", step{})
	p.call("$refresh").shows("Noch nicht verknüpft: Die Gruppenrichtlinie gilt nirgends.", "nicht verknüpft")

	p.call("cancel").set("target", "v1").shows("Vererbung blockieren", "1", "Bildschirmsperre", "Erzwungen", "verknüpft mit Vertrieb", "2", "Default Domain Policy")
	p.call("blockInheritance", "v1", false).notice("success", "Vererbung blockiert.")
	same(t, w.apps.last("ad PUT /api/ous/v1"), step{"block_inheritance": true})
	p.call("blockInheritance", "v1", true).notice("success", "Vererbung wieder zugelassen.")
	w.open("/apps/ad/gpo?target=v1", "ad.gpo").shows("Vererbung blockieren", "verknüpft mit Vertrieb")
}

func TestADPolicySettings(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-2")
	p.want("settingsTab", "user") // where something is configured
	p.shows("Einstellungen von Bildschirmsperre", "Computer", "0", "Benutzer", "3", "Desktop", "1 von 2 konfiguriert", "Bildschirmsperre nach Inaktivität", "10 Minuten",
		"Startet den Bildschirmschoner mit Kennwortschutz. 1 bis 600 Minuten.", "Hintergrundbild", "Nicht konfiguriert", "System", "0 von 1 konfiguriert", "Nicht konfiguriert", "Aktiviert", "Deaktiviert",
		"Skript hinzufügen", "Einstellungen (Laufwerkszuordnungen, Drucker, Verknüpfungen)", "Keine Änderungen")
	p.has("data-segments", `min="1"`, `max="600"`, `maxlength="260"`)
	p.hides("Automatische Updates", "Verwerfen", "Weitere Einstellungen")

	p.set("settingsTab", "computer").shows("Datenschutz", "Windows Update", "Automatische Updates", "Automatisch installieren")
	p.has("<textarea", `maxlength="2000"`)
	p.hides("Bildschirmsperre nach Inaktivität")
	p.set("settingsTab", "bogus").want("settingsTab", "computer")

	// the filter looks at label and help
	p.send(step{"settingsTab": "user", "settingsSearch": " EINGABE"}).shows("Eingabeaufforderung sperren")
	p.hides("Bildschirmsperre nach Inaktivität")
	p.set("settingsSearch", "kennwortschutz").shows("Bildschirmsperre nach Inaktivität")
	p.send(step{"settingsSearch": "", "onlyConfigured": true}).shows("Bildschirmsperre nach Inaktivität")
	p.hides("Eingabeaufforderung sperren")
	p.send(step{"settingsSearch": "gibt es nicht", "onlyConfigured": false}).shows("Keine Einstellung passt zum Filter.")

	p.send(step{"settingsSearch": "", "settings.deny_cmd": "1"}).shows("Eingabeaufforderung sperren", "geändert", "1 Änderung", "Verwerfen")
	p.times(1, "data-changed")
	p.set("settings.screen_lock_minutes", "").shows("2 Änderungen")
	p.call("discardSettings").want("settings.deny_cmd", "")
	p.want("settings.screen_lock_minutes", "10")
	p.shows("Keine Änderungen")
	p.lacks("data-changed")
	p.call("saveSettings").want("settingsFor", "")
	w.untouched()

	// what only the Windows tools can edit is told
	p.call("openSettings", "gp-1").want("settingsTab", "computer")
	p.shows("Weitere Einstellungen", "Diese Gruppenrichtlinie enthält 4 weitere Einträge (Sicherheit), die nur mit den Windows-Werkzeugen (GPMC) bearbeitet werden können.")
	p.set("settingsTab", "user").hides("Weitere Einstellungen")
	if p.send(step{"settingsOriginal": step{}}); p.status == 200 {
		t.Error("die geladenen Werte lassen sich vom Browser ändern")
	}
}

func TestADPolicySettingsForEditions(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-2").set("settingsTab", "computer")
	p.times(1, "data-editions ")
	p.shows("Microsoft Store abschalten", "nur Enterprise/Education", "Sicherheit (nur Enterprise/Education)", "Erforderlich", "Alle Editionen")
	p.lacks("data-option-editions", "Alle Editionen (")
	p.set("settings.telemetry_level", "0").shows("Sicherheit", "Dieser Wert wirkt nicht auf allen Windows-Editionen (nur Enterprise/Education); die anderen übergehen ihn.")
	p.set("settings.telemetry_level", "1").lacks("data-option-editions")
	p.call("saveSettings").notice("success", saved)
	same(t, w.apps.last("ad PUT /api/gpos/gp-2/settings"), step{"settings": step{"telemetry_level": 1}}) // a number as in the catalog
	p.call("openSettings", "gp-2").want("settings.telemetry_level", "1")
}

func TestADPolicySettingsSendOnlyChanges(t *testing.T) {
	w := gpoPages(t)
	p := w.page("ad", "gpo").call("openSettings", "gp-2")
	p.send(step{"settings.screen_lock_minutes": "900", "settingsTab": "computer", "settingsSearch": "update", "onlyConfigured": true}, call("saveSettings")).refuses("settings.screen_lock_minutes")
	p.shows("Bildschirmsperre nach Inaktivität", "Fehler", "Bitte 1 bis 600 Minuten.")
	p.want("settingsTab", "user")
	p.want("settingsSearch", "")
	p.want("onlyConfigured", false)
	p.want("settingsFor", "gp-2")

	p.send(step{"settings.screen_lock_minutes": "", "settings.deny_cmd": "1", "settings.windows_update_mode": "auto", "settings.logon_banner_text": "Nur für Mitarbeiter.\nDanke."},
		call("addScript", "logon_scripts"), call("addScript", "logon_scripts"), call("addScript", "logon_scripts"), call("removeScript", "logon_scripts", 0), call("removeScript", "logon_scripts", 9), call("addScript", "gibt_es_nicht"))
	p.has(`"settings.logon_scripts.1.path"`)
	p.lacks(`"settings.logon_scripts.2.path"`)
	p.send(step{"settings.logon_scripts.0.path": " logon.bat ", "settings.logon_scripts.0.parameters": "/q"}).shows("1 Skript")
	p.call("saveSettings").notice("success", saved)
	p.want("settingsFor", "")
	same(t, w.apps.last("ad PUT /api/gpos/gp-2/settings"), step{"settings": step{"screen_lock_minutes": nil, "deny_cmd": true, "windows_update_mode": "auto",
		"logon_banner_text": "Nur für Mitarbeiter.\nDanke.", "logon_scripts": list{step{"path": "logon.bat", "parameters": "/q"}}}})

	// "Deaktiviert" is not "Nicht konfiguriert", and what is no number the app refuses itself
	p.call("openSettings", "gp-2").send(step{"settings.deny_cmd": "0", "settings.screen_lock_minutes": "zehn"}).shows("Deaktiviert")
	p.call("saveSettings")
	same(t, w.apps.last("ad PUT /api/gpos/gp-2/settings"), step{"settings": step{"deny_cmd": false, "screen_lock_minutes": "zehn"}})

	// without the catalog nothing is saved, and nothing typed is lost
	w.changes()
	p.call("openSettings", "gp-2").set("settings.deny_cmd", "1")
	w.answer("ad", step{"/api/gpos/catalog": refusal{503, step{"error": "Samba startet neu."}}})
	p.call("saveSettings").notice("error", "Samba startet neu.")
	p.want("settingsFor", "gp-2")
	p.want("settings.deny_cmd", "1")
	w.untouched()
	p.set("settingsTab", "computer").shows("PK95 AD hat keinen Einstellungskatalog geliefert.")
}
