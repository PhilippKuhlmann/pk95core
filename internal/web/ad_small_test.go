package web

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

func (b *browser) askedFor(path string) {
	b.t.Helper()
	if asked := b.asked("ad"); !slices.Contains(asked, path) {
		b.t.Errorf("nicht nach %s gefragt: %v", path, asked)
	}
}

func TestADSmallPagesPointToTheAssistant(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"/api/ous": noDomain, "/api/computers": noDomain, "/api/dns/zones": noDomain, "/api/scripts": noDomain})
	for _, key := range []string{"computers", "ous", "dns", "scripts"} {
		p := w.page("ad", key)
		p.shows("Die Domäne ist noch nicht eingerichtet", "Zum Einrichtungsassistenten")
		p.has("data-ad-not-ready", `href="/apps/ad/domain"`)
		p.hides("PK95 AD antwortet nicht", "anlegen", "hinzufügen", "Noch kein")
	}
	down := refusal{503, step{"error": "Samba startet neu."}}
	w.answer("ad", step{"/api/ous": down, "/api/computers": down, "/api/dns/zones": down, "/api/scripts": down})
	for _, key := range []string{"computers", "ous", "dns", "scripts"} {
		p := w.page("ad", key)
		p.shows("PK95 AD antwortet nicht", "Samba startet neu.")
		p.hides("Noch kein", "Die Zone ist leer.")
	}
}

// ---- computers ---------------------------------------------------------------------------------

func TestADComputers(t *testing.T) {
	w := adPages(t)
	locked := refusal{403, step{"error": "Ein Domänencontroller kann nicht deaktiviert oder gelöscht werden."}}
	w.answer("ad", step{"PUT /api/computers/pc-1": step{}, "DELETE /api/computers/pc-1": nothing, "DELETE /api/computers/pc-dc": locked, "PUT /api/computers/pc-dc": locked})
	p := w.page("ad", "computers")
	p.shows("PC-01", "pc-01.ad.example.com", "Windows 11 Pro", "10.0 (26100)", "Computers", "DC", "DC1", "dc1.ad.example.com", "Domain Controllers", "–")
	p.has("Domänencontroller bleiben aktiv", "PC-01 entfernen", "PC-01 wird aus der Domäne entfernt.")
	p.lacks("DC1 entfernen", "DC1 aktiv")

	p.call("toggle", "pc-1", true).notice("success", "Computer deaktiviert.")
	same(t, w.apps.last("ad PUT /api/computers/pc-1"), step{"enabled": false})
	p.call("toggle", "pc-1", false).notice("success", "Computer aktiviert.")
	p.call("delete", "pc-1").notice("success", "Computer entfernt.")
	p.call("delete", "pc-dc").notice("error", "Ein Domänencontroller kann nicht deaktiviert oder gelöscht werden.")

	w.asked("ad")
	p.send(step{"q": " pc ", "ou": "f1"}).shows("Filter zurücksetzen")
	w.askedFor("/api/computers?ou_id=f1&recursive=1&search=pc")
	w.answer("ad", step{"/api/computers": step{"items": list{}, "total": 0}})
	p.call("$refresh").shows("Keine passenden Computer.")
	p.call("resetFilters").shows("Noch kein Computer ist der Domäne beigetreten.")
	p.want("ou", "")
}

func TestADComputerEdited(t *testing.T) {
	w := adPages(t)
	w.computers["pc-1"]["groups"] = list{step{"id": "g-dc", "name": "Domain Computers"}, step{"id": "g-v", "name": "Vertrieb"}}
	w.answer("ad", step{"PUT /api/computers/pc-1": step{}, "POST /api/move": invalid(step{"target_id": "Dorthin geht es nicht."})})
	p := w.page("ad", "computers").call("edit", "pc-1")
	p.shows("PC-01", "Organisationseinheit", "Aktiv", "DNS-Name", "Windows 11 Pro 10.0 (26100)", "Domain Computers, Vertrieb")
	p.send(step{"form.description": "Empfang", "form.ou_id": "f1"}, call("save")).refuses("form.ou_id")
	same(t, w.apps.last("ad PUT /api/computers/pc-1"), step{"description": "Empfang"})
	same(t, w.apps.last("ad POST /api/move"), step{"ids": list{"pc-1"}, "target_id": "f1"})
	w.changes()

	// what the app already has is not sent again
	w.answer("ad", step{"POST /api/move": step{}})
	p.call("save").notice("success", "Computer gespeichert.")
	p.want("editing", "")
	if c := w.changes(); !slices.Equal(c, []string{"ad POST /api/move"}) {
		t.Errorf("gesendet: %v", c)
	}
	p.call("save") // no window is open
	w.untouched()

	p.call("edit", "pc-dc").shows("DC1", "Domänencontroller", "Ein Domänencontroller bleibt aktiv und in Domain Controllers.")
	p.lacks(`wire:model="form.enabled"`, `wire:model="form.ou_id"`)
	w.asked("ad")
	p.call("cancel").call("edit", "../users/m-1").want("editing", "")
	w.askedFor("/api/computers/" + url.PathEscape("../users/m-1"))
}

// ---- organizational units ----------------------------------------------------------------------

func TestADUnits(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"POST /api/ous": func(body map[string]any) any {
		if strings.Contains(body["name"].(string), ",") {
			return invalid(step{"name": "Der Name darf kein Komma enthalten."})
		}
		return refusal{201, step{}}
	}, "PUT /api/ous/v1": step{}, "PUT /api/ous/u1": step{}})
	p := w.page("ad", "ous")
	p.shows("OU anlegen", "ad.example.com", "Domäne", "Builtin", "Computers", "Container", "Firma", "Vertrieb", "Users")
	p.has("padding-left: 0rem", "padding-left: 1.25rem", "padding-left: 2.5rem", "Vertrieb löschen")
	p.lacks("Users löschen", "Domain Controllers löschen", "edit('b1')", "create('c1')")
	p.times(6, "Geltende Gruppenrichtlinien\" aria-label") // not for Builtin

	p.call("create", "f1").set("form.name", "Ein,Komma").call("save").refuses("form.name")
	p.set("form.name", " Technik ").call("save").notice("success", "Organisationseinheit Technik angelegt.")
	same(t, w.apps.last("ad POST /api/ous"), step{"name": "Technik", "parent_id": "f1", "description": ""})

	p.call("edit", "v1").want("form.parent_id", "f1")
	p.set("form.block_inheritance", true).call("save").notice("success", "Organisationseinheit gespeichert.")
	same(t, w.apps.last("ad PUT /api/ous/v1"), step{"block_inheritance": true})
	p.call("edit", "v1").send(step{"form.name": "Verkauf", "form.parent_id": "d0"}, call("save")).want("editing", "")
	same(t, w.apps.last("ad PUT /api/ous/v1"), step{"name": "Verkauf"})
	same(t, w.apps.last("ad POST /api/move"), step{"ids": list{"v1"}, "target_id": "d0"})

	// a unit does not go into itself or below itself
	p.call("edit", "f1")
	p.has(choice("d0"), choice("u1"))
	p.lacks(choice("f1"), choice("v1"), choice("b1"))

	// of a container only the description changes, whatever the browser says
	w.changes()
	p.call("edit", "u1").shows("Container: Name und Ort bleiben, nur die Beschreibung lässt sich ändern.")
	p.send(step{"form.name": "Andere", "form.parent_id": "f1", "form.block_inheritance": true, "form.description": "Alle"}, call("save")).want("editing", "")
	same(t, w.apps.last("ad PUT /api/ous/u1"), step{"description": "Alle"})
	if c := w.changes(); len(c) != 1 {
		t.Errorf("gesendet: %v", c)
	}
	p.call("edit", "weg").notice("error", "Die Organisationseinheit gibt es nicht mehr.")
	p.want("editing", "")
	p.call("save")
	w.untouched()
}

func TestADUnitInheritance(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"/api/ous/v1/gpo-inheritance": step{"block_inheritance": true, "items": list{
		step{"precedence": 1, "name": "Bildschirmsperre", "from_name": "Vertrieb", "enforced": false}, step{"precedence": 2, "name": "Default Domain Policy", "from_name": "ad.example.com", "enforced": true}}},
		"/api/ous/f1/gpo-inheritance": step{"block_inheritance": false, "items": list{}}})
	p := w.page("ad", "ous").call("inheritance", "v1")
	p.shows("Gruppenrichtlinien für Firma/Vertrieb", "Vererbung blockiert", "1", "Bildschirmsperre", "verknüpft mit Vertrieb", "2", "Default Domain Policy", "Erzwungen", "verknüpft mit ad.example.com")
	p.call("inheritance", "f1").shows("Hier gilt keine Gruppenrichtlinie.")
	p.call("cancel").want("inheritanceFor", "")
}

func TestADUnitDeleted(t *testing.T) {
	w := adPages(t)
	w.answer("ad", step{"DELETE /api/ous/v1": refusal{409, step{"error": "Die Organisationseinheit enthält noch 1 Objekt."}},
		"DELETE /api/ous/u1": refusal{403, step{"error": "Dieser Container ist geschützt."}}})
	p := w.page("ad", "ous").call("confirmDelete", "v1")
	p.shows("Organisationseinheit löschen?", "Firma/Vertrieb wird gelöscht.", "Mit allem darin löschen")
	p.call("delete").refuses("recursive")
	p.shows("Die Organisationseinheit enthält noch 1 Objekt.")
	p.want("deleting", "v1")
	p.set("recursive", true).call("delete").notice("error", "Die Organisationseinheit enthält noch 1 Objekt.") // still a conflict: something else
	p.want("deleting", "v1")
	w.answer("ad", step{"DELETE /api/ous/v1": nothing})
	w.asked("ad")
	p.call("delete").notice("success", "Organisationseinheit gelöscht.")
	w.askedFor("/api/ous/v1?recursive=1")
	p.want("deleting", "")
	w.changes()
	p.call("delete") // nothing is in question
	w.untouched()

	p.call("confirmDelete", "u1").want("recursive", false)
	p.call("delete").notice("error", "Dieser Container ist geschützt.")
}

// ---- DNS ---------------------------------------------------------------------------------------

func adRecord(id, name, kind, value string, more step) step {
	r := step{"id": id, "zone": "ad.example.com", "name": name, "type": kind, "value": value, "ttl": 900, "priority": 0, "weight": 0, "port": 0, "dynamic": false, "system": false}
	for k, v := range more {
		r[k] = v
	}
	return r
}

func adDNS(t *testing.T) *adApp {
	w := adPages(t)
	w.answer("ad", step{
		"/api/dns/zones": list{step{"name": "_msdcs.ad.example.com", "reverse": false, "record_count": 1, "system": true}, step{"name": "ad.example.com", "reverse": false, "record_count": 1234, "system": false},
			step{"name": "1.168.192.in-addr.arpa", "reverse": true, "record_count": 0, "system": false}},
		"/api/dns/zones/_msdcs.ad.example.com/records":  list{adRecord("ms1", "gc._msdcs.ad.example.com", "A", "192.168.1.10", step{"system": true})},
		"/api/dns/zones/1.168.192.in-addr.arpa/records": list{},
		"/api/dns/zones/ad.example.com/records": list{
			adRecord("s1", "ad.example.com", "SOA", "dc1.ad.example.com", nil), adRecord("s2", "dc1.ad.example.com", "A", "192.168.1.10", step{"system": true}),
			adRecord("n1", "nas.ad.example.com", "A", "192.168.1.20", step{"dynamic": true}),
			adRecord("t1", "ad.example.com", "TXT", strings.Repeat("x", 59)+" lang", nil),
			adRecord("v1", "_dienst._tcp.ad.example.com", "SRV", "nas.ad.example.com", step{"priority": 5, "weight": 10, "port": 8443})}})
	return w
}

func TestADRecords(t *testing.T) {
	w := adDNS(t)
	p := w.page("ad", "dns")
	p.want("zone", "ad.example.com") // neither the system zone nor the reverse one
	p.shows("Eintrag hinzufügen", "SOA", "System", "dynamisch", "Priorität 5", "Gewicht 10", "Port 8443")
	p.has("nas.<wbr>ad.<wbr>example.<wbr>com", "Braucht der Domänencontroller, schreibgeschützt", `data-hint="1.234"`, strings.Repeat("x", 59)+"...) wird gelöscht.")
	p.times(2, "data-read-only") // SOA and the one of the domain controller
	p.hides("Systemzone")

	w.asked("ad")
	p.send(step{"type": "TXT", "q": " ad "}).shows("Filter zurücksetzen")
	w.askedFor("/api/dns/zones/ad.example.com/records?q=ad&type=TXT")
	p.call("resetFilters").want("type", "")

	p.set("zone", "_msdcs.ad.example.com").shows("Systemzone", "_msdcs.ad.example.com enthält nur Einträge, die Active Directory selbst verwaltet.")
	p.hides("Eintrag hinzufügen")
	p.set("zone", "1.168.192.in-addr.arpa").shows("Die Zone ist leer.")
	p.call("create").times(2, `value="PTR"`)
	p.call("cancel").set("zone", "fremd.example.com").want("zone", "ad.example.com")
	w.answer("ad", step{"/api/dns/zones": list{}})
	p.call("$refresh").hides("Eintrag hinzufügen")
}

func TestADRecordEdited(t *testing.T) {
	w := adDNS(t)
	base := "/api/dns/zones/ad.example.com/records"
	w.answer("ad", step{"POST " + base: func(body map[string]any) any {
		if body["value"] == "drucker" {
			return invalid(step{"value": "Das ist keine IPv4-Adresse."})
		}
		return refusal{201, step{}}
	}, "PUT " + base + "/v1": invalid(step{"port": "Der Port ist eine Zahl von 1 bis 65535."}), "PUT " + base + "/n1": step{}, "DELETE " + base + "/n1": nothing,
		"DELETE " + base + "/s2": refusal{403, step{"error": "Diesen Eintrag braucht der Domänencontroller."}}})
	p := w.page("ad", "dns").call("create")
	p.want("form.ttl", "900")
	p.times(1, `value="PTR"`) // only the filter offers it
	p.shows("Voller Hostname in der Zone, etwa nas.ad.example.com.", "Adresse", "IPv4-Adresse, etwa 192.168.1.20.")
	p.send(step{"form.name": " drucker.ad.example.com ", "form.value": "drucker"}, call("save")).refuses("form.value")
	p.set("form.value", "192.168.1.30").call("save").notice("success", "Eintrag angelegt.")
	same(t, w.apps.last("ad POST "+base), step{"name": "drucker.ad.example.com", "type": "A", "value": "192.168.1.30", "ttl": 900.0})

	// the fields follow the type; what is no number goes out as it was typed
	p.call("edit", "v1").shows("Eintrag bearbeiten", "Priorität", "Gewicht", "Port", "Ziel")
	p.set("form.port", "viele").call("save").refuses("form.port")
	same(t, w.apps.last("ad PUT "+base+"/v1"), step{"name": "_dienst._tcp.ad.example.com", "type": "SRV", "value": "nas.ad.example.com", "ttl": 900.0, "priority": 5.0, "weight": 10.0, "port": "viele"})
	p.set("form.type", "MX").shows("Priorität", "Hostname des Mailservers (keine IP-Adresse).")
	p.lacks(`id="ar-weight"`)
	p.set("form.type", "TXT").has("<textarea")
	p.lacks(`id="ar-prio"`)

	p.call("edit", "n1").shows("Nach dem Speichern ist er statisch")
	p.call("save").notice("success", "Eintrag gespeichert.")
	p.call("delete", "n1").notice("success", "Eintrag gelöscht.")
	p.call("delete", "s2").notice("error", "Diesen Eintrag braucht der Domänencontroller.")
	p.call("edit", "weg").notice("error", "Den Eintrag gibt es nicht mehr.")
	w.changes()
	p.call("save") // no window is open
	w.untouched()
}

// ---- scripts -----------------------------------------------------------------------------------

func TestADScripts(t *testing.T) {
	w := adPages(t)
	content := "@echo off\r\nnet use H: \\\\nas\\home\r\n"
	w.answer("ad", step{"/api/scripts": list{step{"name": "logon.bat", "size": 2048, "changed_at": noon.UnixMilli()}}, "/api/scripts/logon.bat": step{"name": "logon.bat", "content": content},
		"PUT /api/scripts/logon.bat": step{}, "PUT /api/scripts/notes.txt": invalid(step{"name": "Erlaubt sind .bat, .cmd, .ps1, .vbs und .kix."}), "PUT /api/scripts/drives.ps1": step{},
		"DELETE /api/scripts/logon.bat": nothing})
	p := w.page("ad", "scripts")
	p.shows("Dateien in der Freigabe NETLOGON:", "Skript anlegen", "logon.bat", `NETLOGON\logon.bat`, "2 KB")
	w.answer("ad", step{"/api/domain": step{"realm": "ad.example.com"}})
	p.call("$refresh").shows(`Dateien in der Freigabe \\ad.example.com\NETLOGON:`, `\\ad.example.com\NETLOGON\logon.bat`)

	p.call("edit", "logon.bat").want("form.content", content)
	p.lacks(`wire:model="form.name"`)
	p.set("form.content", "@echo off\r\n").call("save").notice("success", "logon.bat gespeichert.")
	same(t, w.apps.last("ad PUT /api/scripts/logon.bat"), step{"content": "@echo off\r\n"})

	w.changes()
	p.call("create").want("form.content", "")
	for _, name := range []string{"  ", "mein skript.bat", "../logon.bat", strings.Repeat("x", 61) + ".bat"} {
		p.set("form.name", name).call("save").refuses("form.name")
	}
	w.untouched()
	p.set("form.name", "notes.txt").call("save").refuses("form.name")
	p.send(step{"form.name": "drives.ps1", "form.content": "New-PSDrive"}, call("save")).notice("success", "drives.ps1 gespeichert.")
	same(t, w.apps.last("ad PUT /api/scripts/drives.ps1"), step{"content": "New-PSDrive"})

	p.call("delete", "logon.bat").notice("success", "logon.bat gelöscht.")
	w.asked("ad")
	p.call("edit", "../domain").want("editing", "")
	w.askedFor("/api/scripts/" + url.PathEscape("../domain"))
	w.answer("ad", step{"/api/scripts": list{}})
	p.call("$refresh").shows("Noch keine Skripte in NETLOGON.")
	w.changes()
	p.call("save")
	w.untouched()
}
