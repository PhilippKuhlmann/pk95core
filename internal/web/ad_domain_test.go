package web

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/format"
)

// adDomain is PK95 AD with what its page "Domäne" asks for, and PK95 DNS once a test installs it.
type adDomain struct {
	*adApp
	setup, domain, status, time step
	rules                       list // the conditional forwarding of PK95 DNS
}

func adDomainPages(t *testing.T, state string) *adDomain {
	ntp := step{"running": true, "available": true, "message": ""}
	w := &adDomain{adApp: adPages(t),
		setup: step{"state": state, "error": "", "log": list{}, "defaults": step{"hostname": "dc1", "host_ips": list{"192.168.1.10", "10.0.0.5"}, "dns_forwarder": "127.0.0.1"}, "domain": nil},
		domain: step{"realm": "ad.example.com", "kerberos_realm": "AD.EXAMPLE.COM", "netbios_domain": "EXAMPLE", "dc": step{"hostname": "dc1", "fqdn": "dc1.ad.example.com", "ip": "192.168.1.10"},
			"domain_level": "2008_R2", "forest_level": "2008_R2", "samba_version": "4.22.3-Debian", "fsmo": step{"schema": "dc1", "pdc": "dc1"},
			"counts": step{"users": 2, "groups": 3, "computers": 2, "ous": 3, "gpos": 2}, "dns_forwarder": "127.0.0.1", "dns_port": 5300, "ntp": ntp},
		status: step{"state": state, "samba": step{"state": "running", "last_exit": "", "services": step{"ldap": true, "kerberos": true, "smb": true, "dns": false}}, "ntp": ntp},
		rules:  list{step{"domain": "fritz.box", "upstream": "192.168.178.1"}},
	}
	w.answer("ad", step{
		"/api/setup": w.setup, "/api/domain": w.domain, "/api/status": w.status,
		"POST /api/setup": func(body map[string]any) any {
			if strings.HasSuffix(body["realm"].(string), ".local") {
				return invalid(step{"realm": ".local ist für mDNS reserviert."})
			}
			w.setup["state"], w.setup["log"] = "provisioning", list{"samba-tool domain provision …"}
			return refusal{202, step{"state": "provisioning"}}
		},
		"/api/domain/dbcheck": step{"running": false, "fix": false, "started_at": 1, "finished_at": 1762700012000, "ok": true, "errors": 0, "output": "Checked 412 objects (0 errors)"},
		"/api/domain/password-policy": step{"min_length": 7, "history_length": 24, "max_age_days": 42, "min_age_days": 1, "lockout_threshold": 0, "lockout_duration_minutes": 30,
			"lockout_window_minutes": 30, "complexity": true},
	})
	return w
}

func (w *adDomain) withDNS() {
	w.install("dns", apps.Running, map[string]any{"version": "1.0.0"})
	w.answer("dns", step{"PUT /api/settings": func(body map[string]any) any {
		w.rules = body["conditional"].([]any)
		return step{}
	}})
	w.tellRules()
}

// tellRules gives PK95 DNS the rules as they are now.
func (w *adDomain) tellRules() { w.answer("dns", step{"/api/settings": step{"conditional": w.rules}}) }

func (w *adDomain) open() *screen { w.t.Helper(); return w.page("ad", "domain") }

// withClock gives the app the clock of PK95 AD 1.4.0.
func (w *adDomain) withClock(status, message string, offset any) {
	w.time = step{"now": noon.Add(3 * time.Second).UTC().Format("2006-01-02T15:04:05.000Z"), "servers": list{"de.pool.ntp.org"},
		"sources": list{step{"address": "1.2.3.4", "name": "de.pool.ntp.org", "stratum": 2, "reachable": true, "selected": true, "offset_ms": offset, "last_rx_s": 33},
			step{"address": "5.6.7.8", "name": "", "stratum": 3, "reachable": false, "selected": false, "offset_ms": nil, "last_rx_s": nil}},
		"synchronized": status == "ok", "offset_ms": offset, "source": "de.pool.ntp.org", "status": status, "message": message, "serving": step{"running": true, "available": true, "message": ""}}
	server := regexp.MustCompile(`^[A-Za-z0-9.:-]+$`)
	w.answer("ad", step{"/api/time": w.time, "PUT /api/time": func(body map[string]any) any {
		servers := body["servers"].([]any)
		if len(servers) > 5 {
			return invalid(step{"servers": "Höchstens 5 Server."})
		}
		wrong := step{}
		for i, s := range servers {
			if !server.MatchString(s.(string)) {
				wrong[fmt.Sprint("servers.", i)] = "Bitte einen Hostnamen oder eine IP-Adresse angeben."
			}
		}
		if len(wrong) > 0 {
			return invalid(wrong)
		}
		w.time["servers"] = servers
		if len(servers) == 0 {
			maps.Copy(w.time, step{"sources": list{}, "synchronized": false, "offset_ms": nil, "source": nil, "status": "unknown", "message": ""})
		}
		return w.time
	}})
}

func TestADDomainSetup(t *testing.T) {
	w := adDomainPages(t, "unconfigured")
	w.withDNS()
	p := w.open()
	p.shows("Noch nicht eingerichtet", "Domäne einrichten", "Eine Subdomain einer eigenen Domain", "192.168.1.10", "10.0.0.5")
	p.has("wire:poll.30s", `data-secret="admin_password"`)
	p.want("setupForm.hostname", "dc1")
	p.want("setupForm.host_ip", "192.168.1.10")
	p.want("setupForm.dns_forwarder", "127.0.0.1")

	p.set("setupForm.realm", " AD.Example.COM ").want("setupForm.realm", "ad.example.com")
	p.want("setupForm.netbios_domain", "AD")
	p.set("setupForm.realm", "firma.example.com").want("setupForm.netbios_domain", "AD") // a name that stands there stays
	p.send(step{"setupForm.realm": "ad.example.com", "setupForm.netbios_domain": "example", "setupForm.hostname": "DC1"}, call("startSetup", step{"admin_password": typedSecret}))
	p.notice("success", "Die Domäne wird eingerichtet. Das dauert etwa eine Minute.")
	p.shows("Wird eingerichtet …", "Die Domäne wird eingerichtet (etwa 30 bis 90 Sekunden) …", "samba-tool domain provision")
	p.has("wire:poll.2s", "data-setup-running")
	p.lacks("ad-pw")
	p.want("watching", true)
	same(t, w.apps.last("ad POST /api/setup"), step{"realm": "ad.example.com", "netbios_domain": "EXAMPLE", "hostname": "dc1", "host_ip": "192.168.1.10", "dns_forwarder": "127.0.0.1",
		"admin_password": typedSecret})
	w.forgets(typedSecret, p, w.open())
	if w.apps.last("dns PUT /api/settings") != nil {
		t.Error("die Weiterleitung kam vor der Domäne")
	}

	// the poll finds it ready: the realm goes to PK95 DNS once, what is there stays
	w.setup["state"] = "ready"
	w.changes()
	p.call("$refresh").shows("ad.example.com · dc1.ad.example.com", "Eingetragen:", "ad.example.com → 127.0.0.1:5300")
	p.want("watching", false)
	same(t, w.rules, list{step{"domain": "fritz.box", "upstream": "192.168.178.1"}, step{"domain": "ad.example.com", "upstream": "127.0.0.1:5300"}})
	w.tellRules()
	w.changes()
	p.call("$refresh").call("addDnsForward").notice("success", "In PK95 DNS eingetragen: ad.example.com → 127.0.0.1:5300")
	w.untouched()
}

func TestADDomainSetupThatFails(t *testing.T) {
	w := adDomainPages(t, "unconfigured")
	p := w.open().set("setupForm.realm", "firma.local").call("startSetup", step{"admin_password": typedSecret})
	p.refuses("setupForm.realm")
	p.want("watching", false)
	w.forgets(typedSecret, p)

	w.setup["state"], w.setup["error"], w.setup["log"] = "failed", "Der Hostname ist schon vergeben.", list{"ERROR: dc1 exists"}
	p = w.open()
	p.shows("Domäne einrichten", "Die Einrichtung ist fehlgeschlagen", "Der Hostname ist schon vergeben. Prüfe die Angaben", "Erneut einrichten", "ERROR: dc1 exists")
	p.has("data-setup-failed")

	// what is typed survives the poll
	p.set("setupForm.hostname", "dc2").call("$refresh").want("setupForm.hostname", "dc2")

	// a page opened while the setup runs adds the forwarding as well
	w.withDNS()
	w.setup["state"] = "provisioning"
	p = w.open()
	w.setup["state"] = "ready"
	p.call("$refresh")
	if w.apps.last("dns PUT /api/settings") == nil {
		t.Error("die Weiterleitung fehlt")
	}
}

func TestADDomain(t *testing.T) {
	w := adDomainPages(t, "ready")
	p := w.open()
	p.shows("ad.example.com · dc1.ad.example.com", "Kerberos AD.EXAMPLE.COM · NetBIOS EXAMPLE", "192.168.1.10 · 4.22.3-Debian", "Domäne 2008_R2 · Gesamtstruktur 2008_R2",
		"2 Benutzer · 3 Gruppen · 2 Computer", "3 OUs · 2 Gruppenrichtlinien", "Dienste", "Samba:", "läuft", "LDAP", "Zeit (NTP)", "Uhrzeit", "Weiterleitung in PK95 DNS",
		"Kennwortrichtlinie", "Mindestlänge", "Datenbankprüfung", "Ohne Fehler, 09.11.2025, 15:53", "Checked 412 objects", "Alle bei dc1.")
	p.want("policy.min_length", "7")
	p.want("forwarder", "127.0.0.1")
	w.untouched()

	w.domain["fsmo"] = step{"schema": "dc2", "pdc": "dc1", "rid": "dc2"}
	w.status["samba"] = step{"state": "restarting", "last_exit": "Signal 11", "services": step{}}
	w.answer("ad", step{"/api/domain/dbcheck": step{"running": false, "ok": nil}})
	p.call("$refresh").shows("startet neu", "Zuletzt beendet: Signal 11", "Noch nicht gelaufen. Täglich um 03:30 prüft PK95 AD selbst.", "Alle bei dc1, dc2.")
	w.answer("ad", step{"/api/domain/dbcheck": step{"running": false, "ok": false, "errors": 3, "fix": true, "finished_at": 1762700012000}})
	p.call("$refresh").shows("3 Fehler, 09.11.2025, 15:53 (mit Reparatur)")
	w.answer("ad", step{"/api/domain/dbcheck": step{"running": true}})
	p.call("$refresh").shows("Läuft …")

	// the parts of the page do without each other
	w.answer("ad", step{"/api/status": 500, "/api/domain/dbcheck": 500, "/api/domain/password-policy": 500})
	w.open().shows("Kerberos AD.EXAMPLE.COM", "Kennwortrichtlinie")
	w.answer("ad", step{"/api/setup": refusal{503, step{"error": "Samba startet neu."}}})
	p = w.open()
	p.shows("PK95 AD antwortet nicht", "Samba startet neu.")
	p.hides("Domäne einrichten", "Kennwortrichtlinie")
}

func TestADDomainSettings(t *testing.T) {
	w := adDomainPages(t, "ready")
	w.answer("ad", step{
		"PUT /api/domain/settings": func(body map[string]any) any {
			if body["dns_forwarder"] != "192.168.1.53" {
				return invalid(step{"dns_forwarder": "Bitte eine IP-Adresse angeben."})
			}
			return step{}
		},
		"PUT /api/domain/password-policy": func(body map[string]any) any {
			if body["min_length"] == "" {
				return invalid(step{"min_length": "Bitte eine ganze Zahl angeben."})
			}
			answer := maps.Clone(body)
			answer["min_age_days"] = 0
			return answer
		},
		"POST /api/domain/dbcheck": refusal{202, step{"running": true}},
	})
	p := w.open()
	p.set("forwarder", "dns").call("saveForwarder").refuses("dns_forwarder")
	p.set("forwarder", " 192.168.1.53 ").call("saveForwarder").notice("success", "Gespeichert. Samba startet kurz neu.")
	same(t, w.apps.last("ad PUT /api/domain/settings"), step{"dns_forwarder": "192.168.1.53"})

	// an empty field is no zero
	p.set("policy.min_length", "").call("savePolicy").refuses("policy.min_length")
	p.send(step{"policy.min_length": "12", "policy.complexity": false}, call("savePolicy")).notice("success", "Kennwortrichtlinie gespeichert.")
	same(t, w.apps.last("ad PUT /api/domain/password-policy"), step{"min_length": 12.0, "history_length": 24.0, "max_age_days": 42.0, "min_age_days": 1.0, "lockout_threshold": 0.0,
		"lockout_duration_minutes": 30.0, "lockout_window_minutes": 30.0, "complexity": false})
	p.want("policy.min_age_days", "0")

	p.call("runDbcheck", false).notice("success", "Datenbankprüfung läuft.")
	p.call("runDbcheck", true).notice("success", "Datenbankprüfung mit Reparatur läuft.")
	same(t, w.apps.last("ad POST /api/domain/dbcheck"), step{"fix": true})
}

func TestADDomainForwarding(t *testing.T) {
	w := adDomainPages(t, "ready")
	p := w.open()
	p.shows("PK95 DNS ist nicht installiert.", "192.168.1.10:5300")
	p.lacks("data-dns-forward-link")
	p.call("addDnsForward").notice("error", "Die Weiterleitung ließ sich nicht anlegen.")

	w.withDNS()
	p = w.open()
	p.shows("In PK95 DNS ansehen", "In PK95 DNS fehlt die Weiterleitung", "ad.example.com → 127.0.0.1:5300", "In PK95 DNS eintragen")
	p.has(`href="/apps/dns/records#weiterleitungen"`)
	w.untouched() // looking at the page adds nothing
	p.call("addDnsForward").notice("success", "In PK95 DNS eingetragen: ad.example.com → 127.0.0.1:5300")
	w.tellRules()
	p.call("$refresh").shows("Eingetragen:", "ad.example.com → 127.0.0.1:5300", "Rechner, die PK95 DNS nutzen, finden die Domäne.")

	// a rule the user has made stays, however it is written
	w.rules = list{step{"domain": "AD.example.com.", "upstream": "192.168.1.10:5300"}}
	w.tellRules()
	w.changes()
	p.call("addDnsForward").notice("error", "Die Weiterleitung ließ sich nicht anlegen.")
	p.shows("schon eine Weiterleitung an", "192.168.1.10:5300", "Sie bleibt unverändert; Samba antwortet auf", "127.0.0.1:5300")
	w.untouched()

	w.answer("dns", step{"/api/settings": refusal{500, step{"error": "PK95 DNS ist überlastet."}}})
	p.call("$refresh").shows("PK95 DNS ist überlastet.")
}

func TestADDomainWarnings(t *testing.T) {
	w := adDomainPages(t, "ready")
	p := w.open() // PK95 AD 1.0.0 says nothing about Unix IDs
	p.lacks("data-idmap-warning", "data-ntp-warning")
	p.hides("nicht verfügbar")

	ids := step{"xid_range": list{20000, 59999}, "next_xid": 20123, "allocated": 42, "ok": true, "message": ""}
	w.domain["idmap"] = ids
	p.call("$refresh").lacks("data-idmap-warning")
	maps.Copy(ids, step{"next_xid": 3000012, "allocated": 12, "ok": false, "message": "Die Domäne vergibt Unix-IDs ab 3000000; im LXC gibt es nur 0 bis 65535."})
	p.call("$refresh").shows("Unix-IDs der Domäne", "im LXC gibt es nur 0 bis 65535.", "Bereich 20.000 bis 59.999, vergeben 12, nächste ID 3.000.012.")
	p.has("data-idmap-warning")
	ids["xid_range"], ids["message"] = nil, ""
	p.call("$refresh").shows("Samba vergibt Unix-IDs außerhalb des Bereichs, den der LXC kennt.")
	p.hides("Bereich 20")

	p.has(`data-ntp-light="ok"`)
	w.domain["ntp"] = step{"running": false, "available": false, "message": "NTP nicht verfügbar: Port 123/udp ist im LXC belegt."}
	p.call("$refresh").shows("Zeitdienst (NTP) nicht verfügbar", "Port 123/udp ist im LXC belegt.", "Windows-Rechner der Domäne holen ihre Zeit", "Zeit (NTP): nicht verfügbar")
	p.has("data-ntp-warning", `data-ntp-light="warn"`, `data-pk-tip="NTP nicht verfügbar`)
	w.domain["ntp"] = step{"running": false}
	p.call("$refresh").has(`data-ntp-light="bad"`)
	p.lacks("data-ntp-warning")
	// without it in the domain the status counts
	delete(w.domain, "ntp")
	p.call("$refresh").has(`data-ntp-light="ok"`)
}

func TestADClockNeedsVersion14(t *testing.T) {
	w := adDomainPages(t, "ready")
	p := w.open()
	p.shows("Ab PK95 AD 1.4.0 verfügbar: Uhrzeit des Domänencontrollers und Zeitserver als Referenz.", "Kennwortrichtlinie")
	p.has("data-time-unsupported")
	p.lacks("data-ad-clock")
	p.hides("Zeitserver (Referenz)", "Aktualisieren")
	w.answer("ad", step{"/api/time": refusal{503, step{"error": "chrony startet noch."}}})
	p.call("$refresh").shows("Aktualisieren", "chrony startet noch.", "Kennwortrichtlinie")
	p.lacks("data-time-unsupported")
}

func TestADClock(t *testing.T) {
	w := adDomainPages(t, "ready")
	w.withClock("ok", "", 1.8)
	p := w.open()
	p.shows(format.Clock(noon.Add(3*time.Second)), "synchron mit de.pool.ntp.org · Abweichung 2 ms", "Abweichung +2 ms · Zeit für die Domänenmitglieder: wird verteilt",
		"de.pool.ntp.org", "ausgewählt", "1.2.3.4", "ja", "+2 ms", "vor 33 s", "5.6.7.8", "nein", "–",
		"Die Uhr stellt der Proxmox-Host. PK95 AD vergleicht sie mit diesen Servern und warnt bei Abweichung.", "Bis zu 5 Hostnamen oder IP-Adressen.")
	p.has("data-ad-clock", `data-time-status="ok"`, "data-selected")
	p.want("servers", []string{"de.pool.ntp.org"})

	w.withClock("warn", "Die Uhr weicht um 2,5 s ab.", 2500)
	p = w.open()
	p.shows("Abweichung 2,5 s (Uhr geht vor)", "Die Uhr weicht um 2,5 s ab.")
	p.has(`data-time-status="warn"`, `data-ntp-light="warn"`, `data-pk-tip="Die Uhr weicht um 2,5 s ab."`)
	w.withClock("error", "Die Uhr weicht um 6 min ab, Kerberos scheitert.", -360000)
	w.time["serving"] = step{"running": false, "available": false, "message": "Port belegt"}
	p = w.open()
	p.shows("(Uhr geht nach)", "Kerberos scheitert.", "Abweichung −6 min 0 s · Zeit für die Domänenmitglieder: nicht verfügbar (Port belegt)")
	p.has(`data-time-status="error"`, `data-ntp-light="bad"`)
	for seconds, text := range map[int]string{119: "vor 119 s", 240: "vor 4 min", 7200: "vor 2 h"} {
		w.time["sources"].(list)[0].(step)["last_rx_s"] = seconds
		p.call("$refresh").shows(text)
	}
}

func TestADReferenceServers(t *testing.T) {
	w := adDomainPages(t, "ready")
	w.withClock("ok", "", 1.8)
	p := w.open()
	for range 6 {
		p.call("addServer")
	}
	p.want("servers", []string{"de.pool.ntp.org", "", "", "", ""})

	p.set("servers", list{"a.example", "b.example", "c.example", "d.example", "e.example", "f.example"}).call("saveServers").refuses("servers")
	p.shows("Höchstens 5 Server.")
	p.set("servers", list{"de.pool.ntp.org", "kein server!", "ptbtime1.ptb.de"}).call("saveServers").refuses("servers.1")
	p.shows("Bitte einen Hostnamen oder eine IP-Adresse angeben.")
	p.call("removeServer", 7).want("servers", []string{"de.pool.ntp.org", "kein server!", "ptbtime1.ptb.de"})
	p.refuses()

	p.set("servers", list{"ptbtime1.ptb.de", " ", "192.168.1.1"}).call("saveServers").notice("success", "Zeitserver gespeichert.")
	p.want("servers", []string{"ptbtime1.ptb.de", "192.168.1.1"})
	same(t, w.apps.last("ad PUT /api/time"), step{"servers": list{"ptbtime1.ptb.de", "192.168.1.1"}})

	// a poll leaves the rows alone
	p.set("servers.0", "halb getipp").call("$refresh").want("servers", []string{"halb getipp", "192.168.1.1"})

	p.call("removeServer", 1).call("removeServer", 0).call("saveServers").notice("success", "Gespeichert: keine Referenz für die Uhr.")
	same(t, w.apps.last("ad PUT /api/time"), step{"servers": list{}})
	p.want("servers", []string{})
	p.shows("keine Referenz", "Abweichung unbekannt", "Keine Referenz: PK95 AD misst die Abweichung dann nicht.")
	p.has(`data-time-status="unknown"`, "data-no-servers")
	p.lacks("data-time-sources")
}

func TestADTakesPK95TimeAsReference(t *testing.T) {
	w := adDomainPages(t, "ready")
	w.withClock("ok", "", 1.8)
	p := w.open()
	p.lacks("data-use-pk95time", "data-pk95time-used")
	p.call("usePk95Time").notice("error", "PK95 Time ist nicht eingerichtet oder antwortet nicht.")

	w.install("time", apps.Running, map[string]any{"version": "1.0.0"})
	client := step{"ready": false, "message": "Noch keine Adresse.", "ipv4": ""}
	w.answer("time", step{"/api/client-setup": client})
	p.call("$refresh").lacks("data-use-pk95time")
	p.call("usePk95Time").notice("error", "PK95 Time ist nicht eingerichtet oder antwortet nicht.")
	w.untouched()

	client["ready"], client["ipv4"] = true, "192.0.2.123"
	p.call("$refresh").shows("PK95 Time übernehmen")
	p.set("servers", list{"de.pool.ntp.org", "192.0.2.123", "b.example", "c.example", "d.example"}).call("usePk95Time").notice("success", "Zeitserver gespeichert.")
	p.want("servers", []string{"192.0.2.123", "de.pool.ntp.org", "b.example", "c.example", "d.example"})
	p.shows("Erste Quelle ist PK95 Time (192.0.2.123).")
	p.lacks("data-use-pk95time")
	p.set("servers", list{"a.example", "b.example", "c.example", "d.example", "e.example"}).call("usePk95Time")
	if sent := w.apps.last("ad PUT /api/time")["servers"].([]any); len(sent) != 5 || !slices.Equal(sent[:2], []any{"192.0.2.123", "a.example"}) {
		t.Errorf("gesendet: %v", sent)
	}
}
