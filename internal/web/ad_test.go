package web

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"pk95core/internal/format"
)

// adApp is PK95 AD as the pages see it. The answers are maps, so a change is there right away.
type adApp struct {
	*browser
	users, groups, computers map[string]step
}

func adUser(id, username, display, ou, path string, more step) step {
	u := step{"id": id, "username": username, "upn": strings.ToLower(username) + "@ad.example.com", "display_name": display, "given_name": "", "surname": "", "email": "", "description": "",
		"ou_id": ou, "ou_path": path, "enabled": true, "locked": false, "must_change_password": false, "password_never_expires": false, "expires_at": 0, "last_logon": 1762690000000,
		"builtin": false, "protected": false, "groups": list{}, "primary_group": step{"id": "g-du", "name": "Domain Users"}, "sid": "S-1-5-21-1-" + id, "dn": "CN=" + display + ",DC=ad,DC=example,DC=com"}
	maps.Copy(u, more)
	return u
}

func adGroup(id, name string, more step) step {
	g := step{"id": id, "name": name, "description": "", "email": "", "type": "security", "scope": "global", "ou_id": "u1", "ou_path": "Users", "member_count": 0, "builtin": false, "protected": false,
		"members": list{}, "member_of": list{}, "effective_users": list{}}
	maps.Copy(g, more)
	return g
}

func adNode(id, name, kind, path string, children ...any) step {
	return step{"id": id, "name": name, "type": kind, "description": "", "path": path, "protected": kind != "ou" || name == "Domain Controllers", "block_inheritance": false, "children": append(list{}, children...)}
}

// adPages installs PK95 AD with a domain that is set up. What else a page asks for, its test adds with answer.
func adPages(t *testing.T) *adApp {
	w := &adApp{
		users: map[string]step{
			"a-1": adUser("a-1", "Administrator", "Administrator", "u1", "Users", step{"builtin": true, "protected": true}),
			"m-1": adUser("m-1", "max", "Max Muster", "v1", "Firma/Vertrieb", step{"locked": true, "email": "max@example.com"}),
		},
		groups: map[string]step{
			"g-da": adGroup("g-da", "Domain Admins", step{"builtin": true, "protected": true, "member_count": 1, "members": list{step{"id": "a-1", "name": "Administrator", "username": "Administrator", "primary": false}}}),
			"g-du": adGroup("g-du", "Domain Users", step{"builtin": true, "protected": true, "member_count": 2, "members": list{
				step{"id": "a-1", "name": "Administrator", "username": "Administrator", "primary": true}, step{"id": "m-1", "name": "Max Muster", "username": "max", "primary": true}}}),
			"g-v": adGroup("g-v", "Vertrieb", step{"ou_id": "f1", "ou_path": "Firma"}),
		},
		computers: map[string]step{
			"pc-1": {"id": "pc-1", "name": "PC-01", "dns_hostname": "pc-01.ad.example.com", "os": "Windows 11 Pro", "os_version": "10.0 (26100)", "description": "", "enabled": true, "is_dc": false,
				"ou_id": "c1", "ou_path": "Computers", "last_logon": 1762690000000, "created_at": 1762000000000},
			"pc-dc": {"id": "pc-dc", "name": "DC1", "dns_hostname": "dc1.ad.example.com", "os": "Samba", "os_version": "4.22", "description": "", "enabled": true, "is_dc": true,
				"ou_id": "dc", "ou_path": "Domain Controllers", "last_logon": 0, "created_at": 1762000000000},
		},
	}
	w.browser = withPages(t, "ad", "1.6.0", step{
		"/api/ous": adNode("d0", "ad.example.com", "domain", "", adNode("b1", "Builtin", "builtin", "Builtin"), adNode("c1", "Computers", "container", "Computers"),
			adNode("dc", "Domain Controllers", "ou", "Domain Controllers"), adNode("f1", "Firma", "ou", "Firma", adNode("v1", "Vertrieb", "ou", "Firma/Vertrieb")), adNode("u1", "Users", "container", "Users")),
		"POST /api/move": step{},
	}, "domain Domäne", "users Benutzer", "groups Gruppen", "computers Computer", "ous Organisationseinheiten", "gpo Gruppenrichtlinien", "dns DNS", "scripts Skripte")
	w.refresh()
	return w
}

// refresh tells the app about users, groups and computers a test has changed.
func (w *adApp) refresh() {
	answers := step{}
	for kind, objects := range map[string]map[string]step{"users": w.users, "groups": w.groups, "computers": w.computers} {
		items := list{}
		for _, id := range slices.Sorted(maps.Keys(objects)) {
			items = append(items, objects[id])
			answers["/api/"+kind+"/"+id] = objects[id]
		}
		answers["/api/"+kind] = step{"items": items, "total": len(items)}
	}
	w.answer("ad", answers)
}

// choice is an entry of a selection in the markup.
func choice(value string) string { return `<option value="` + value + `"` }

var noDomain = refusal{409, step{"error": "Die Domäne ist noch nicht eingerichtet."}}

func TestADPagesPointToTheAssistant(t *testing.T) {
	w := adPages(t)
	for _, path := range []string{"ous", "users", "groups", "computers", "gpos", "dns/zones", "scripts"} {
		w.answer("ad", step{"/api/" + path: noDomain})
	}
	for _, key := range []string{"users", "groups"} {
		p := w.page("ad", key)
		p.shows("Die Domäne ist noch nicht eingerichtet", "Zum Einrichtungsassistenten")
		p.has("data-ad-not-ready", `href="/apps/ad/domain"`)
		p.hides("PK95 AD antwortet nicht", "anlegen")
	}
}

func TestADSilent(t *testing.T) {
	w := adPages(t)
	down := refusal{503, step{"error": "Samba startet neu."}}
	w.answer("ad", step{"/api/ous": down, "/api/users": down})
	p := w.page("ad", "users")
	p.shows("PK95 AD antwortet nicht", "Samba startet neu.")
	p.lacks("data-ad-not-ready")
	p.hides("Noch keine Benutzer.")
}

func TestADUsers(t *testing.T) {
	w := adPages(t)
	w.users["x-1"] = adUser("x-1", "alt", "", "f1", "Firma", step{"enabled": false, "expires_at": noon.Add(-time.Hour).UnixMilli(), "must_change_password": true, "last_logon": 0})
	w.users["y-1"] = adUser("y-1", "azubi", "Azubi", "f1", "Firma", step{"expires_at": time.Date(2030, 7, 31, 23, 59, 59, 0, format.Zone).UnixMilli()})
	w.refresh()
	p := w.page("ad", "users")
	p.shows("Benutzer anlegen", "Administrator", "Built-in", "Max Muster", "max · max@example.com", "Gesperrt", "Firma/Vertrieb", "Entsperren",
		"alt", "Deaktiviert", "Abgelaufen", "Kennwort ändern", "Azubi", "Läuft ab 31.07.2030")
	p.has("Der Administrator lässt sich nicht deaktivieren", "max löschen", "ein neues Konto mit demselben Namen bekommt eine neue SID.")
	p.lacks("Administrator löschen")

	// the filters go to the app; an organizational unit counts with all below it
	w.asked("ad")
	p.set("q", "  max ").set("ou", "f1").want("q", "max")
	if asked := w.asked("ad"); !slices.Contains(asked, "/api/users?ou_id=f1&recursive=1&search=max") {
		t.Errorf("gefragt: %v", asked)
	}
	w.answer("ad", step{"/api/users": step{"items": list{}, "total": 0}})
	p.call("$refresh").shows("Filter zurücksetzen", "Keine passenden Benutzer.")
	p.call("resetFilters").shows("Noch keine Benutzer.")
	p.want("ou", "")
	w.answer("ad", step{"/api/users": step{"items": list{w.users["m-1"]}, "total": 700}})
	p.call("$refresh").shows("1 von 700 angezeigt. Grenze die Suche ein.")

	p.call("toggle", "m-1", true)
	w.answer("ad", step{"PUT /api/users/m-1": step{}, "POST /api/users/m-1/unlock": step{}, "DELETE /api/users/m-1": nothing,
		"DELETE /api/users/a-1": refusal{403, step{"error": "Das eingebaute Konto Administrator kann nicht gelöscht werden."}}})
	p.call("toggle", "m-1", true).notice("success", "Benutzer deaktiviert.")
	same(t, w.apps.last("ad PUT /api/users/m-1"), step{"enabled": false})
	p.call("toggle", "m-1", false).notice("success", "Benutzer aktiviert.")
	p.call("unlock", "m-1").notice("success", "Konto entsperrt.")
	p.call("delete", "m-1").notice("success", "Benutzer gelöscht.")
	p.call("delete", "a-1").notice("error", "Das eingebaute Konto Administrator kann nicht gelöscht werden.")
}

func TestADUserCreated(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"POST /api/users": func(body map[string]any) any {
		if len(fmt.Sprint(body["password"])) < 8 {
			return invalid(step{"password": "Das Kennwort ist zu kurz.", "group_ids.0": "Unbekannte Gruppe.", "expires_at": "Ungültiges Datum."})
		}
		return refusal{201, step{"id": "e-1", "username": body["username"]}}
	}})
	p := w.page("ad", "users").set("ou", "v1").call("create")
	p.shows("Benutzer anlegen", "Users (Standard)", "Kennwort")
	p.want("form.must_change_password", true)
	p.want("form.ou_id", "v1")
	p.has(`maxlength="64"`, `data-secret="password"`)
	p.lacks("data-user-details")
	p.send(step{"form.username": "erika", "form.given_name": "Erika", "form.surname": "Muster", "form.group_ids": list{"g-v"}, "form.expires": "kein Tag"}, call("save", step{"password": "kurz"}))
	p.refuses("form.password", "form.group_ids", "form.expires")
	if sent := w.apps.last("ad POST /api/users"); sent["expires_at"] != -1.0 {
		t.Errorf("gesendet: %v", sent)
	}
	p.set("form.expires", "2027-01-31").call("save", step{"password": typedSecret}).notice("success", "Benutzer erika angelegt.")
	p.want("editing", "")
	end := time.Date(2027, 2, 1, 0, 0, 0, 0, format.Zone).UnixMilli() - 1
	same(t, w.apps.last("ad POST /api/users"), step{"username": "erika", "given_name": "Erika", "surname": "Muster", "display_name": "", "upn": "", "email": "", "description": "", "enabled": true,
		"must_change_password": true, "password_never_expires": false, "profile_path": "", "home_directory": "", "home_drive": "", "script_path": "", "ou_id": "v1", "group_ids": list{"g-v"},
		"password": typedSecret, "expires_at": float64(end)})
	w.forgets(typedSecret, p, w.page("ad", "users"))

	// without an organizational unit the app decides
	p.set("ou", "").call("create").set("form.username", "otto").call("save", step{"password": typedSecret}).want("editing", "")
	if sent := w.apps.last("ad POST /api/users"); sent["ou_id"] != nil || sent["expires_at"] != 0.0 || fmt.Sprint(sent["group_ids"]) != "[]" {
		t.Errorf("gesendet: %v", sent)
	}
}

func TestADUserNameOfTheObject(t *testing.T) {
	w := adPages(t)
	p := w.page("ad", "users").call("create").set("form.display_name", strings.Repeat("ä", 65)).call("save")
	p.refuses("form.display_name")
	p.set("form.display_name", "Vertrieb/Nord").call("save").refuses("form.display_name")
	w.untouched()
}

func TestADUserEdited(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"PUT /api/users/m-1": step{}, "PUT /api/users/m-1/groups": refusal{500, step{"error": "Samba startet neu."}}})
	p := w.page("ad", "users").call("edit", "m-1")
	p.shows("Max Muster", "Profil, Basisordner und Anmeldeskript", "Primäre Gruppe", "Domain Users", "S-1-5-21-1-m-1")
	p.want("form.username", "max")
	p.send(step{"form.description": "Außendienst", "form.ou_id": "f1", "form.group_ids": list{"g-v"}}, call("save")).notice("error", "Samba startet neu.")
	same(t, w.apps.last("ad PUT /api/users/m-1"), step{"description": "Außendienst"})
	same(t, w.apps.last("ad POST /api/move"), step{"ids": list{"m-1"}, "target_id": "f1"})
	same(t, w.apps.last("ad PUT /api/users/m-1/groups"), step{"group_ids": list{"g-v"}})
	w.changes()

	// what the app already has is not sent again
	w.answer("ad", step{"PUT /api/users/m-1/groups": step{}})
	p.call("save").notice("success", "Benutzer gespeichert.")
	if c := w.changes(); !slices.Equal(c, []string{"ad PUT /api/users/m-1/groups"}) {
		t.Errorf("gesendet: %v", c)
	}
	p.call("edit", "m-1").call("save").want("editing", "")
	w.untouched()

	// the last day of the account comes and goes as a day
	w.users["m-1"]["expires_at"] = time.Date(2027, 1, 31, 23, 59, 59, 999e6, format.Zone).UnixMilli()
	p.call("edit", "m-1").want("form.expires", "2027-01-31")
	p.set("form.expires", "").call("save").want("editing", "")
	same(t, w.apps.last("ad PUT /api/users/m-1"), step{"expires_at": 0.0})

	p.call("edit", "a-1").shows("Ein eingebautes Konto: Name, Ort und Anmeldename bleiben, wie sie sind, und es lässt sich nicht deaktivieren.")
	p.call("cancel").want("editing", "")
	w.changes()
	p.call("save") // no window is open
	w.untouched()

	w.asked("ad")
	p.call("edit", "../groups/g-v").want("editing", "")
	if asked := w.asked("ad"); !slices.Contains(asked, "/api/users/"+url.PathEscape("../groups/g-v")) {
		t.Errorf("gefragt: %v", asked)
	}
}

func TestADPasswordIsNotKept(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"POST /api/users/m-1/password": invalid(step{"password": "Das Kennwort ist zu kurz."})})
	p := w.page("ad", "users").call("password", "m-1", "max")
	p.shows("Kennwort für max", "Kennwort setzen")
	p.call("savePassword", step{"password": typedSecret}).refuses("passwordForm.password")
	w.forgets(typedSecret, p)
	w.answer("ad", step{"POST /api/users/m-1/password": step{}})
	p.call("savePassword", step{"password": typedSecret}).notice("success", "Kennwort gesetzt.")
	same(t, w.apps.last("ad POST /api/users/m-1/password"), step{"password": typedSecret, "must_change_password": true})
	p.want("passwordFor", "")
	w.forgets(typedSecret, p, w.page("ad", "users"))
}

func TestADGroups(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"PUT /api/groups/g-v": step{}, "POST /api/groups": refusal{201, step{}}, "DELETE /api/groups/g-v": nothing,
		"DELETE /api/groups/g-da": refusal{403, step{"error": "Die eingebaute Gruppe Domain Admins kann nicht gelöscht werden."}},
		"PUT /api/groups/g-v/members": func(body map[string]any) any {
			if slices.Contains(body["member_ids"].([]any), any("g-v")) {
				return invalid(step{"member_ids.1": "Die Gruppe kann nicht ihr eigenes Mitglied sein."})
			}
			return step{}
		}})
	p := w.page("ad", "groups")
	p.shows("Gruppe anlegen", "Domain Admins", "Built-in", "Sicherheitsgruppe", "Global", "Users", "Domain Users", "Vertrieb", "Firma")
	p.has("Vertrieb löschen")
	p.lacks("Domain Admins löschen")
	p.call("edit", "g-v").want("form.member_ids", []string{})
	p.shows("Vertrieb", "Mitglied von", "–", "0 (auch über verschachtelte Gruppen)")
	p.times(1, "Lokal (Builtin)</option>") // only the filter offers it
	p.set("form.member_ids", list{"m-1", "g-v"}).call("save").refuses("form.member_ids")
	p.send(step{"form.member_ids": list{"m-1"}, "form.description": "Team Vertrieb"}, call("save")).notice("success", "Gruppe gespeichert.")
	same(t, w.apps.last("ad PUT /api/groups/g-v"), step{"description": "Team Vertrieb"})
	same(t, w.apps.last("ad PUT /api/groups/g-v/members"), step{"member_ids": list{"m-1"}})

	p.call("edit", "g-da").shows("Eine eingebaute Gruppe: Name, Art, Bereich und Ort bleiben.")
	p.call("cancel").call("delete", "g-da").notice("error", "Die eingebaute Gruppe Domain Admins kann nicht gelöscht werden.")
	p.call("delete", "g-v").notice("success", "Gruppe gelöscht.")

	p.call("create").send(step{"form.name": "Technik", "form.member_ids": list{"m-1"}}, call("save")).notice("success", "Gruppe Technik angelegt.")
	same(t, w.apps.last("ad POST /api/groups"), step{"name": "Technik", "description": "", "email": "", "type": "security", "scope": "global", "member_ids": list{"m-1"}})

	w.asked("ad")
	p.send(step{"q": " ver ", "ou": "f1", "type": "security", "scope": "global"}).shows("Filter zurücksetzen")
	if asked := w.asked("ad"); !slices.Contains(asked, "/api/groups?ou_id=f1&recursive=1&scope=global&search=ver&type=security") {
		t.Errorf("gefragt: %v", asked)
	}
	p.call("resetFilters").want("scope", "")
}

func TestADPrimaryMembersAreShownApart(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"PUT /api/groups/g-du/members": step{}})
	p := w.page("ad", "groups").call("edit", "g-du")
	p.want("form.member_ids", []string{})
	p.shows("Mitglied über die primäre Gruppe", "Für diese Konten ist Domain Users die primäre Gruppe.", "Max Muster", "nicht entfernbar")
	p.lacks(choice("m-1"), choice("a-1"))
	p.has(choice("pc-1")) // the others are there to choose from

	// nothing changed, nothing sent; only the direct members are
	p.call("save").want("editing", "")
	w.untouched()
	w.users["e-1"] = adUser("e-1", "erika", "Erika Muster", "u1", "Users", nil)
	w.refresh()
	p.call("edit", "g-du").set("form.member_ids", list{"e-1"}).call("save").want("editing", "")
	same(t, w.apps.last("ad PUT /api/groups/g-du/members"), step{"member_ids": list{"e-1"}})

	// a member from elsewhere stays
	w.groups["g-v"]["members"] = list{step{"id": "f-1", "name": "Fremdes Konto", "primary": false}}
	p.call("edit", "g-v").has("Fremdes Konto", "Andere")
	p.want("form.member_ids", []string{"f-1"})
}
