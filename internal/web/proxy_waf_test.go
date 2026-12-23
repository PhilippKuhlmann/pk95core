package web

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// wafApp is PK95 Proxy with a web firewall. Changes stay in the maps, like in the app.
type wafApp struct {
	*proxyApp
	status, settings, stats step
	of                      map[int]step // per host
	events                  list
	groups                  list
}

// decoded is a value as it comes out of JSON.
func decoded[T any](t *testing.T, value any) (out T) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// wrongTuning is what the app refuses, for a host and for the central settings ("central.").
func wrongTuning(body map[string]any, at string) any {
	level := func(key string, unknown float64) float64 {
		if n, ok := body[key].(float64); ok {
			return n
		}
		return unknown
	}
	if level("anomaly_threshold", 5) < 2 {
		return invalid(step{at + "anomaly_threshold": "Zwischen 2 und 100."})
	}
	if level("detection_paranoia", 4) < level("paranoia", 1) {
		return invalid(step{at + "detection_paranoia": "Nicht unter der Blockstufe."})
	}
	if limits, ok := body["limits"].(map[string]any); ok {
		if methods, ok := limits["allowed_methods"].([]any); ok && len(methods) == 0 {
			return invalid(step{at + "limits.allowed_methods": "Mindestens eine Methode."})
		}
	}
	return nil
}

func wrongNetworks(body map[string]any) any {
	networks, _ := body["bypass_cidrs"].([]any)
	for i, n := range networks {
		if n == "0.0.0.0/0" || n == "::/0" {
			return invalid(step{fmt.Sprint("bypass_cidrs.", i): "Zu groß."})
		}
	}
	return nil
}

// wafPages is the firewall of 1.8.0, or with more of 1.9.0: levels, groups, limits and central settings.
func wafPages(t *testing.T, more bool) *wafApp {
	w := &wafApp{proxyApp: hostPages(t),
		status: step{"crs_version": "4.10.0", "coraza_version": "3.3.0", "module": true, "rules_loaded": true, "error": "", "hosts": list{step{"host_id": 1, "domain": "app.example.de", "mode": "detect", "error": ""}}},
		stats: step{"hits": 37, "blocks": 4, "top_rules": list{step{"rule_id": 942100, "msg": "SQL Injection Attack Detected via libinjection", "count": 21}},
			"top_hosts": list{step{"host_id": 1, "domain": "app.example.de", "count": 37}}},
		of: map[int]step{1: {"mode": "detect", "paranoia": 1, "anomaly_threshold": 5, "body_limit_kb": 1024, "profiles": list{}, "error": "",
			"exceptions": list{step{"id": 1, "rule_id": 920350, "path_prefix": "/api/", "note": "App sendet IP als Host", "created_at": 1}}}},
	}
	rules := list{step{"id": 942100, "msg": "SQL Injection Attack Detected via libinjection", "target": "ARGS:q", "data": "1' or 1=1"}, step{"id": 949110, "msg": "Inbound Anomaly Score Exceeded", "target": ""}}
	event := step{"id": 501, "ts": earlier(time.Minute), "host_id": 1, "domain": "app.example.de", "method": "GET", "path": "/search?q=1%27+or+1=1", "ip": "198.51.100.23", "country": "NL", "anomaly_score": 10, "action": "detect"}
	if more {
		w.status["exception_targets"], w.status["bypassed_today"] = list{"ARGS", "ARGS_NAMES", "REQUEST_HEADERS", "REQUEST_COOKIES", "FILES"}, 7
		none := step{}
		for _, key := range []string{"allowed_methods", "allowed_content_types", "restricted_extensions", "max_args", "arg_name_length", "arg_length", "total_arg_length", "max_file_size_kb", "combined_file_sizes_kb"} {
			none[key] = nil
		}
		defaults := maps.Clone(none)
		maps.Copy(defaults, step{"allowed_methods": list{"GET", "HEAD", "POST", "OPTIONS"}, "allowed_content_types": list{"application/x-www-form-urlencoded", "application/json"}, "restricted_extensions": list{".bak", ".sql"}})
		suggested := step{"max_args": 255, "arg_name_length": 100, "arg_length": 400, "total_arg_length": 64000, "max_file_size_kb": 1024, "combined_file_sizes_kb": 1024}
		maps.Copy(w.of[1], step{"inherit": false, "detection_paranoia": 1, "disabled_groups": list{}, "bypass_cidrs": list{}, "limits": none, "defaults": defaults, "suggested": suggested})
		w.groups = list{step{"id": "php", "label": "PHP", "kind": "technology", "description": "Angriffe auf PHP-Anwendungen."}, step{"id": "java", "label": "Java", "kind": "technology", "description": "Angriffe auf Java-Anwendungen."},
			step{"id": "sqli", "label": "SQL-Injection", "kind": "attack", "description": "Eingeschleuste Datenbankbefehle."}}
		w.settings = step{"use_internal_networks": false, "bypass_cidrs": list{}, "new_host_mode": "detect", "defaults": defaults, "suggested": suggested,
			"central":    step{"paranoia": 2, "detection_paranoia": 3, "anomaly_threshold": 5, "body_limit_kb": 1024, "disabled_groups": list{"java"}, "limits": none},
			"exceptions": list{step{"id": 7, "rule_id": 920350, "path_prefix": "", "note": "IP als Host", "target": "", "created_at": 1}}}
		event["block_paranoia"] = 1
		rules[0].(step)["paranoia"] = 1
		rules = append(rules, step{"id": 920320, "msg": "Missing User Agent Header", "target": "REQUEST_HEADERS:User-Agent", "paranoia": 2}, step{"id": 930100, "msg": "Path Traversal", "target": "REQUEST_URI", "paranoia": 1})
		w.stats["hits_by_paranoia"] = step{"0": 3, "1": 30, "2": 4, "3": 0, "4": 0}
	}
	event["rules"] = rules
	w.events = list{event}
	w.tell()
	return w
}

// tell gives the app what a test has changed.
func (w *wafApp) tell() {
	w.t.Helper()
	for _, h := range w.hosts {
		if of := w.of[h["id"].(int)]; of != nil {
			h["waf_mode"], h["waf_inherit"] = of["mode"], of["inherit"]
		} else if h["kind"] == "proxy" {
			h["waf_mode"] = "detect"
		} else {
			h["waf_mode"] = "off"
		}
		w.host(h["id"].(int))
	}
	w.host(3) // the next one the app creates
	w.refresh()
	w.answer("proxy", step{"/api/waf/status": w.status, "/api/waf/stats": w.stats, "/api/waf/events": w.events,
		"/api/waf/profiles": list{step{"id": "wordpress", "label": "WordPress", "description": "Nimmt Regeln für den Block-Editor zurück."}, step{"id": "nextcloud", "label": "Nextcloud", "description": "WebDAV und Uploads."}}})
	if w.settings == nil {
		return
	}
	w.answer("proxy", step{"/api/waf/groups": w.groups, "/api/waf/settings": w.settings,
		"PUT /api/waf/settings": func(body map[string]any) any {
			if wrong := wrongNetworks(body); wrong != nil {
				return wrong
			}
			central, _ := body["central"].(map[string]any)
			if wrong := wrongTuning(central, "central."); wrong != nil {
				return wrong
			}
			maps.Copy(w.settings, body)
			return w.settings
		},
		"POST /api/waf/settings/exceptions": func(body map[string]any) any {
			made := step{"id": 51, "created_at": 1}
			maps.Copy(made, body)
			w.settings["exceptions"] = append(w.settings["exceptions"].(list), made)
			return refusal{201, made}
		},
		"DELETE /api/waf/settings/exceptions/7": func(map[string]any) any {
			w.settings["exceptions"] = w.settings["exceptions"].(list)[1:]
			return nothing
		},
	})
}

// host answers for the firewall of one host.
func (w *wafApp) host(id int) {
	path := fmt.Sprintf("/api/hosts/%d/waf", id)
	answers := step{
		"PUT " + path: func(body map[string]any) any {
			if wrong := wrongTuning(body, ""); wrong != nil {
				return wrong
			}
			if wrong := wrongNetworks(body); wrong != nil {
				return wrong
			}
			if w.of[id] == nil {
				w.of[id] = step{"exceptions": list{}}
			}
			maps.Copy(w.of[id], body)
			return w.of[id]
		},
		"POST " + path + "/exceptions": func(body map[string]any) any {
			for _, e := range w.of[id]["exceptions"].(list) {
				if e := decoded[map[string]any](w.t, e); e["rule_id"] == body["rule_id"] && e["path_prefix"] == body["path_prefix"] && e["target"] == body["target"] {
					return refusal{409, step{"error": "Diese Ausnahme gibt es schon.", "id": e["id"]}}
				}
			}
			made := step{"id": 100 + len(w.of[id]["exceptions"].(list)), "created_at": 1}
			maps.Copy(made, body)
			w.of[id]["exceptions"] = append(w.of[id]["exceptions"].(list), made)
			return refusal{201, made}
		},
	}
	if of := w.of[id]; of != nil {
		if w.settings != nil {
			if of["effective"] = w.settings["central"]; of["inherit"] != true {
				own := step{}
				for _, key := range []string{"paranoia", "detection_paranoia", "anomaly_threshold", "body_limit_kb", "disabled_groups", "limits"} {
					own[key] = of[key]
				}
				of["effective"] = own
			}
		}
		answers[path] = of
		for _, e := range of["exceptions"].(list) {
			number := e.(step)["id"]
			answers[fmt.Sprintf("DELETE %s/exceptions/%v", path, number)] = func(map[string]any) any {
				of["exceptions"] = slices.DeleteFunc(slices.Clone(of["exceptions"].(list)), func(e any) bool { return fmt.Sprint(e.(step)["id"]) == fmt.Sprint(number) })
				return nothing
			}
		}
	}
	w.answer("proxy", answers)
}

func keys(body map[string]any) []string { return slices.Sorted(maps.Keys(body)) }

// paths are what the app was asked for, without the query.
func (w *wafApp) paths() (out []string) {
	for _, uri := range w.asked("proxy") {
		path, _, _ := strings.Cut(uri, "?")
		if !slices.Contains(out, path) {
			out = append(out, path)
		}
	}
	return out
}

// query is the last one for a path.
func (w *wafApp) query(path string) (out string) {
	for _, uri := range w.asked("proxy") {
		if rest, ok := strings.CutPrefix(uri, path+"?"); ok {
			out = rest
		}
	}
	return out
}

// ---- without a firewall --------------------------------------------------------------------------

func TestProxyWithoutWAF(t *testing.T) {
	w := hostPages(t)
	w.answer("proxy", step{"PUT /api/hosts/1": step{}})
	p := w.page("proxy", "hosts")
	p.call("edit", 1).want("wafOn", false)
	p.hides("Web-Firewall")
	p.lacks("data-waf-form", "data-waf-badge")
	w.changes()
	p.call("save").want("editing", "")
	if sent := w.changes(); !slices.Equal(sent, []string{"proxy PUT /api/hosts/1"}) {
		t.Errorf("gesendet: %v", sent)
	}
	p = w.page("proxy", "waf")
	p.shows("Keine Web-Firewall", "hat keine Web-Firewall (vor Version 1.8.0 oder Caddy ohne WAF-Modul)")
	p.lacks("data-waf-summary", "wire:poll", `role="tab"`)
	w.changes()
	p.call("newException", 1, "app.example.de", "942100", "/").call("saveSettings")
	w.untouched()
}

func TestProxyCaddyWithoutTheModule(t *testing.T) {
	w := wafPages(t, false)
	// "module": false is the sign; before it existed, the text of the error
	for _, status := range []step{{"module": false, "rules_loaded": false, "error": "Standalone-Build", "hosts": list{}}, {"rules_loaded": false, "error": "Caddy ohne WAF-Modul", "hosts": list{}}} {
		w.answer("proxy", step{"/api/waf/status": status})
		p := w.page("proxy", "waf")
		p.shows("Keine Web-Firewall")
		p.lacks("data-waf-rules-error")
		w.page("proxy", "hosts").call("edit", 1).want("wafOn", false)
	}
	// with the module, rules that did not load are a problem
	w.answer("proxy", step{"/api/waf/status": step{"module": true, "rules_loaded": false, "error": "Caddy ohne WAF-Modul", "hosts": list{}}})
	w.page("proxy", "waf").shows("Die Regeln sind nicht geladen, kein Host ist geschützt:", "Caddy ohne WAF-Modul")
}

// ---- the firewall in the form of a host ------------------------------------------------------------

func TestProxyHostFormEditsTheWAF(t *testing.T) {
	w := wafPages(t, false)
	w.answer("proxy", step{"PUT /api/hosts/1": step{}, "PUT /api/hosts/2": step{}})
	p := w.page("proxy", "hosts")
	p.call("edit", 1).shows("Web-Firewall", "Streng (Stufe 2)", "WordPress", "Nimmt Regeln für den Block-Editor zurück.", "Regel 920350", "unter /api/", "App sendet IP als Host")
	p.want("wafOn", true)
	p.want("wafV19", false)
	p.want("waf.mode", "detect")
	p.want("waf.anomaly_threshold", "5")
	p.hides("Stufe 3: sehr streng")
	p.lacks("data-waf-advanced")

	p.set("waf.anomaly_threshold", "1").call("save").refuses("waf.anomaly_threshold")
	p.want("editing", "1")
	// nothing of 1.9.0 to a 1.8.0, and not the exceptions: one added elsewhere meanwhile stays
	p.send(step{"waf.mode": "block", "waf.paranoia": "2", "waf.anomaly_threshold": "7", "waf.body_limit_kb": "512", "waf.profiles": list{"wordpress"}}, call("save")).notice("success", "Gespeichert und in Caddy übernommen.")
	same(t, w.apps.last("proxy PUT /api/hosts/1/waf"), step{"mode": "block", "paranoia": 2, "anomaly_threshold": 7, "body_limit_kb": 512, "profiles": list{"wordpress"}})
	for key := range w.apps.last("proxy PUT /api/hosts/1") {
		if strings.HasPrefix(key, "waf") {
			t.Errorf("der Host selbst trägt %q", key)
		}
	}
	p.call("edit", 1).want("waf.mode", "block")
	p.call("deleteException", "1").notice("success", "Ausnahme gelöscht.")
	p.hides("Regel 920350")
	w.changes()
	p.call("cancel").call("deleteException", "1")
	p.call("edit", 2).lacks("data-waf-form") // a redirect has no firewall
	p.call("save")
	if sent := w.changes(); !slices.Equal(sent, []string{"proxy PUT /api/hosts/2"}) {
		t.Errorf("gesendet: %v", sent)
	}

	p.call("create").want("waf.mode", "detect")
	p.lacks("data-waf-exceptions")
	p.send(step{"form.domains": "neu.example.de", "form.upstream_host": "10.0.0.7", "form.upstream_port": "80", "waf.mode": "block"}, call("save")).want("editing", "")
	if sent := w.apps.last("proxy PUT /api/hosts/3/waf"); sent["mode"] != "block" {
		t.Errorf("gesendet: %v", sent)
	}
}

func TestProxyNewHostIsNotCreatedTwice(t *testing.T) {
	w := wafPages(t, false)
	w.answer("proxy", step{"PUT /api/hosts/3": step{}})
	p := w.page("proxy", "hosts")
	w.changes()
	p.call("create").send(step{"form.domains": "neu.example.de", "waf.anomaly_threshold": "1"}, call("save")).refuses("waf.anomaly_threshold")
	p.want("editing", "3") // it exists, only its firewall was refused
	p.set("waf.anomaly_threshold", "5").call("save").want("editing", "")
	if sent := w.changes(); slices.Index(sent, "proxy POST /api/hosts") < 0 || strings.Count(strings.Join(sent, "\n"), "POST /api/hosts") != 1 || !slices.Contains(sent, "proxy PUT /api/hosts/3") {
		t.Errorf("gesendet: %v", sent)
	}
}

func TestProxyHostsShowTheWAF(t *testing.T) {
	w := wafPages(t, false)
	w.more(4, list{"shop.example.de"}, step{"enabled": true})
	w.more(5, list{"wiki.example.de"}, step{"enabled": true})
	w.of[4], w.of[5] = maps.Clone(w.of[1]), maps.Clone(w.of[1])
	w.of[4]["mode"] = "block"
	w.status["hosts"] = append(w.status["hosts"].(list), step{"host_id": 5, "domain": "wiki.example.de", "mode": "detect", "error": "Profil nextcloud nicht gefunden"})
	w.tell()
	p := w.page("proxy", "hosts")
	p.has(`data-waf-badge="detect"`, `data-waf-badge="block"`, "Profil nextcloud nicht gefunden")
	p.times(1, `data-waf-badge="error"`)
	p.call("edit", 5).shows("Regeln nicht geladen", "läuft gerade ohne Web-Firewall")
}

func TestProxyHostFormAdvanced(t *testing.T) {
	w := wafPages(t, true)
	w.answer("proxy", step{"PUT /api/hosts/1": step{}})
	p := w.page("proxy", "hosts")
	p.shows("Eigene WAF-Einstellungen")
	p.call("edit", 1).shows("Stufe 4: maximal", "SQL-Injection", "Vorschlag: 255")
	p.want("wafV19", true)
	p.want("waf.limits.allowed_methods", list{"GET", "HEAD", "POST", "OPTIONS"})
	p.has("data-waf-advanced")
	p.lacks("data-waf-adjusted")
	p.set("waf.paranoia", "3").want("waf.detection_paranoia", "3") // a higher level takes detection along
	p.send(step{"waf.detection_paranoia": "4", "waf.disabled_groups": list{"java"}, "waf.bypass_cidrs": "192.168.1.0/24\n 10.0.0.5 ", "waf.limits.allowed_methods": list{"GET", "HEAD", "POST", "OPTIONS", "PUT"},
		"waf.limits.restricted_extensions": "PHP\n.bak", "waf.limits.max_args": "255"}, call("save")).refuses()
	p.want("editing", "")
	sent := w.apps.last("proxy PUT /api/hosts/1/waf")
	same(t, list{sent["paranoia"], sent["detection_paranoia"], sent["disabled_groups"], sent["bypass_cidrs"], sent["exceptions"]}, list{3, 4, list{"java"}, list{"192.168.1.0/24", "10.0.0.5"}, nil})
	// complete limits, null = the default of the rules
	same(t, sent["limits"], step{"allowed_methods": list{"GET", "HEAD", "POST", "OPTIONS", "PUT"}, "allowed_content_types": nil, "restricted_extensions": list{".php", ".bak"}, "max_args": 255,
		"arg_name_length": nil, "arg_length": nil, "total_arg_length": nil, "max_file_size_kb": nil, "combined_file_sizes_kb": nil})
	// detection, a group and three limits; the networks are per host
	p.call("edit", 1).shows("· 5 angepasst")
	p.want("waf.limits.restricted_extensions", ".php\n.bak")

	// errors land on their field, with the line; "Erweitert" opens only for its own
	p.set("waf.bypass_cidrs", "192.168.1.0/24\n0.0.0.0/0").call("save").refuses("waf.bypass_cidrs")
	p.shows("Zeile 2: Zu groß.")
	p.lacks(`wire:key="w-advanced-error"`)
	p.send(step{"waf.bypass_cidrs": "", "waf.limits.allowed_methods": list{}}, call("save")).refuses("waf.limits.allowed_methods")
	p.shows("Mindestens eine Methode.")
	p.has(`wire:key="w-advanced-error"`)
}

func TestProxyNewHostWithCentralSettings(t *testing.T) {
	w := wafPages(t, true)
	w.settings["new_host_mode"] = "block"
	p := w.page("proxy", "hosts")
	p.call("create").want("waf.mode", "block")
	p.want("wafInherit", true)
	p.set("wafInherit", false).shows("Grenzwerte stellst du nach dem Anlegen des Hosts ein.")
	p.send(step{"form.domains": "neu.example.de", "form.upstream_host": "10.0.0.7", "form.upstream_port": "80", "waf.paranoia": "2", "waf.disabled_groups": list{"php"}}, call("save")).want("editing", "")
	sent := w.apps.last("proxy PUT /api/hosts/3/waf")
	same(t, list{sent["paranoia"], sent["detection_paranoia"], sent["disabled_groups"]}, list{2, 2, list{"php"}})
	if _, there := sent["limits"]; there {
		t.Error("Grenzwerte eines neuen Hosts, dessen Standard niemand kennt")
	}
}

func TestProxyHostInheritsTheWAF(t *testing.T) {
	w := wafPages(t, true)
	w.answer("proxy", step{"PUT /api/hosts/1": step{}})
	w.of[1]["inherit"] = true
	w.tell()
	p := w.page("proxy", "hosts")
	p.hides("Eigene WAF-Einstellungen")
	p.call("edit", 1).shows("Zentral bearbeiten")
	p.want("wafInherit", true)
	p.want("wafEffective.paranoia", "2")
	p.want("wafEffective.detection_paranoia", "3")
	p.want("wafEffective.disabled_groups", list{"java"})
	p.has("data-waf-inherited", `data-waf-tuning="wafEffective"`, `href="/apps/proxy/waf?tab=einstellungen"`)
	p.lacks(`data-waf-tuning="waf"`)
	p.set("waf.bypass_cidrs", "192.168.1.0/24").call("save").refuses()
	// only what stays per host: its own values stay stored in the app
	if sent := w.apps.last("proxy PUT /api/hosts/1/waf"); !slices.Equal(keys(sent), []string{"bypass_cidrs", "inherit", "mode", "profiles"}) || sent["inherit"] != true {
		t.Errorf("gesendet: %v", sent)
	}
	p.call("edit", 1).set("wafInherit", false).has(`data-waf-tuning="waf"`)
	p.set("waf.paranoia", "3").call("save").refuses()
	sent := w.apps.last("proxy PUT /api/hosts/1/waf")
	if same(t, list{sent["inherit"], sent["paranoia"], sent["detection_paranoia"]}, list{false, 3, 3}); sent["limits"] == nil {
		t.Error("ohne Grenzwerte")
	}
}

// ---- the page of the firewall --------------------------------------------------------------------

func TestProxyFirewallLog(t *testing.T) {
	w := wafPages(t, false)
	w.status["hosts"].(list)[0].(step)["error"] = "Regeldatei fehlt"
	p := w.page("proxy", "waf")
	p.shows("Prüft Anfragen mit den OWASP-Regeln (CRS 4.10.0), Coraza 3.3.0. Den Modus stellst du pro Host unter Hosts ein.", "app.example.de läuft ohne Web-Firewall:", "Regeldatei fehlt", "Häufigste Regeln", "942100", "21")
	p.has("data-waf-hits>37", "data-waf-blocks>4", "wire:poll.15s")
	p.lacks("data-waf-bypassed", "data-waf-levels")
	if got := w.query("/api/waf/stats"); !strings.HasPrefix(got, "from=") || !strings.Contains(got, "&to=") {
		t.Errorf("gefragt: %s", got)
	}
	p.call("show", "protokoll").shows("198.51.100.23", "10 Punkte", "GET /search?q=1%27+or+1=1", "942100", "SQL Injection Attack Detected via libinjection", "in ARGS:q:", "1' or 1=1", "Ausnahme anlegen", "949110")
	p.times(1, "data-waf-except") // not for the rule of the score: it would switch off blocking
	p.lacks("data-waf-rule-level")

	w.asked("proxy")
	p.call("filterBy", "rule", "942100").set("action", "block").call("filterBy", "host", "1")
	if got := w.query("/api/waf/events"); got != "action=block&host=1&limit=100&rule=942100" {
		t.Errorf("gefragt: %s", got)
	}
	p.call("period", "7").call("show", "uebersicht").shows("Übersicht: app.example.de")
	if got := w.query("/api/waf/stats"); !strings.Contains(got, "host=1") {
		t.Errorf("gefragt: %s", got)
	}
	p.call("clearFilters").want("rule", "")
	p.want("host", "")
	p.call("filterBy", "country", "NL").shows("Land: Niederlande", "Filter zurücksetzen")
	p.call("filterBy", "limit", "999999").want("limit", 100.0) // no filter
	p.set("action", "quatsch").want("action", "")

	w.answer("proxy", step{"/api/waf/events": list{}})
	p.call("$refresh").shows("Keine passenden Treffer")
	p.call("clearFilters").shows("Noch keine Treffer")
	w.answer("proxy", step{"/api/waf/events": step{"items": w.events}})
	p.call("$refresh").has(`data-waf-hit="501"`)
	w.answer("proxy", step{"/api/waf/events": 500, "/api/waf/stats": 500})
	p.call("$refresh").shows("Treffer konnten nicht geladen werden")
	p.call("show", "uebersicht").shows("Zahlen nicht verfügbar")
	p.lacks("data-waf-summary")
}

func TestProxyFirewallShowsOlderHits(t *testing.T) {
	w := wafPages(t, false)
	many := list{}
	for i := range 500 {
		hit := maps.Clone(w.events[0].(step))
		hit["id"] = 1000 + i
		many = append(many, hit)
	}
	w.answer("proxy", step{"/api/waf/events": many})
	p := w.open("/apps/proxy/waf?tab=protokoll&ip=198.51.100.23", "proxy.waf")
	p.want("ip", "198.51.100.23")
	p.shows("Ältere laden")
	for _, want := range []float64{200, 300, 400, 500, 500} {
		p.call("older").want("limit", want)
	}
	p.hides("Ältere laden")
	p.set("q", "login").want("limit", 100.0) // another filter starts over
}

func TestProxyFirewallException(t *testing.T) {
	w := wafPages(t, false)
	p := w.page("proxy", "waf")
	p.call("newException", 1, "app.example.de", "942100", "/search?q=1%27+or+1=1").shows("Ausnahme für app.example.de")
	p.hides("Für alle Hosts")
	p.want("exception.path_prefix", "/search")
	p.want("exception.rule_id", "942100")
	p.set("exception.note", "Suche erlaubt Sonderzeichen").call("saveException").notice("success", "Ausnahme angelegt: Regel 942100 unter /search (app.example.de).")
	p.lacks("data-modal")
	same(t, w.apps.last("proxy POST /api/hosts/1/waf/exceptions"), step{"rule_id": 942100, "path_prefix": "/search", "note": "Suche erlaubt Sonderzeichen"})

	// the same again: the app refuses, the dialog stays
	p.call("newException", 1, "app.example.de", "942100", "/search").call("saveException").notice("error", "Diese Ausnahme gibt es schon.")
	p.has("data-modal")
	w.changes()
	p.call("newException", 1, "app.example.de", "949110", "/search").call("saveException").refuses("exception.rule_id")
	p.call("cancel").call("saveException")
	w.untouched()
	stale := w.page("proxy", "waf")
	stale.send(step{"exception.note": "x"}, call("saveException")) // a field without its dialog
	w.untouched()
	w.answer("proxy", step{"POST /api/hosts/1/waf/exceptions": invalid(step{"exceptions.4.path_prefix": "Muss mit / beginnen."})})
	p.call("newException", 1, "app.example.de", "942100", "").send(step{"exception.path_prefix": "x"}, call("saveException")).refuses("exception.path_prefix")
}

func TestProxyFirewallExceptionForAParameter(t *testing.T) {
	w := wafPages(t, true)
	p := w.page("proxy", "waf")
	p.shows("Treffer nach Stufe", "Stufe 1: 30", "vor 1.9: 3", "Heute umgangen", "7")
	p.call("show", "protokoll").shows("Stufe 1", "Stufe 2 · nur erkannt")

	// the parameter of the rule, as the hit has it
	p.call("newException", 1, "app.example.de", "920320", "/search", "REQUEST_HEADERS:User-Agent").shows("Nur für den Parameter REQUEST_HEADERS:User-Agent")
	p.want("exception.use_target", true)
	p.call("saveException").notice("success", "Ausnahme angelegt: Regel 920320 unter /search, nur REQUEST_HEADERS:User-Agent (app.example.de).")
	if sent := w.apps.last("proxy POST /api/hosts/1/waf/exceptions"); sent["target"] != "REQUEST_HEADERS:User-Agent" {
		t.Errorf("gesendet: %v", sent)
	}
	p.call("newException", 1, "app.example.de", "942100", "/search", "ARGS:q").set("exception.use_target", false).call("saveException")
	if _, there := w.apps.last("proxy POST /api/hosts/1/waf/exceptions")["target"]; there {
		t.Error("die Ausnahme gilt für die ganze Regel")
	}
	// what the app cannot name, or a name that does not fit
	p.call("newException", 1, "app.example.de", "930100", "/x", "REQUEST_URI").shows("Dafür gibt es keine Ausnahme je Parameter")
	p.want("exception.target", "")
	p.call("newException", 1, "app.example.de", "930100", "/x", "ARGS:a b").want("exception.target", "")

	// for all hosts
	w.changes()
	p.call("newException", 1, "app.example.de", "942100", "/search", "ARGS:q").shows("Für alle Hosts")
	p.want("exception.scope", "host")
	p.set("exception.scope", "all").call("saveException").notice("success", "Ausnahme angelegt: Regel 942100 unter /search, nur ARGS:q (alle Hosts).")
	same(t, w.apps.last("proxy POST /api/waf/settings/exceptions"), step{"rule_id": 942100, "path_prefix": "/search", "note": "", "target": "ARGS:q"})
	if sent := w.changes(); len(sent) != 1 {
		t.Errorf("gesendet: %v", sent)
	}
	p.call("show", "ausnahmen").shows("Für alle Hosts", "Regel 920350", "IP als Host", "Regel 942100")
	p.call("deleteCentralException", "7").notice("success", "Ausnahme gelöscht.")
	p.hides("Regel 920350")
	p.shows("Regel 942100")
}

func TestProxyFirewallSettings(t *testing.T) {
	w := wafPages(t, true)
	p := w.page("proxy", "waf")
	w.changes()
	p.call("saveSettings") // nothing read yet: it would replace what the app has
	w.untouched()
	p.call("show", "einstellungen").shows("Zentrale Einstellungen", "Modus für neue Hosts", "Strenge beim Blockieren", "SQL-Injection", "Weitere Netze nicht prüfen")
	p.want("hasCentral", true)
	p.want("central.paranoia", "2")
	p.want("settings.new_host_mode", "detect")
	p.has("data-waf-settings", `data-waf-tuning="central"`)
	p.lacks("wire:poll") // not under a form

	p.set("central.paranoia", "4").want("central.detection_paranoia", "4")
	// a change elsewhere does not overwrite what is typed
	p.call("show", "uebersicht").call("show", "einstellungen").want("central.paranoia", "4")
	p.send(step{"settings.new_host_mode": "block", "central.disabled_groups": list{"php"}, "settings.use_internal_networks": true, "settings.bypass_cidrs": "203.0.113.0/24"}, call("saveSettings")).notice("success", "Einstellungen gespeichert.")
	sent := w.apps.last("proxy PUT /api/waf/settings")
	central := sent["central"].(map[string]any)
	same(t, list{sent["new_host_mode"], sent["use_internal_networks"], sent["bypass_cidrs"], central["paranoia"], central["detection_paranoia"], central["disabled_groups"]}, list{"block", true, list{"203.0.113.0/24"}, 4, 4, list{"php"}})
	for key, value := range central["limits"].(map[string]any) {
		if value != nil {
			t.Errorf("%s ist nicht der Standard: %v", key, value)
		}
	}
	p.set("central.paranoia", "3").set("central.detection_paranoia", "2").call("saveSettings").refuses("central.detection_paranoia")
	p.shows("Nicht unter der Blockstufe.")
	p.send(step{"central.detection_paranoia": "3", "settings.bypass_cidrs": "203.0.113.0/24\n::/0"}, call("saveSettings")).refuses("settings.bypass_cidrs")
	p.shows("Zeile 2: Zu groß.")

	w.answer("proxy", step{"/api/waf/settings": 500})
	w.open("/apps/proxy/waf?tab=einstellungen", "proxy.waf").shows("PK95 Proxy antwortet nicht")
	old := wafPages(t, false)
	p = old.open("/apps/proxy/waf?tab=einstellungen", "proxy.waf")
	p.shows("Keine zentralen Einstellungen", "ab PK95 Proxy 1.9.0")
	p.lacks("data-waf-settings")
}

func TestProxyFirewallTabsLoadTheirOwn(t *testing.T) {
	w := wafPages(t, true)
	w.asked("proxy")
	p := w.page("proxy", "waf")
	p.has(`data-tab-panel="uebersicht"`, `aria-selected="true" tabindex="0" data-tab="uebersicht"`)
	p.times(4, `role="tab"`)
	p.has("data-waf-tabs")
	loaded := func(want string, not ...string) {
		t.Helper()
		got := w.paths()
		if !slices.Contains(got, want) || slices.ContainsFunc(not, func(path string) bool { return slices.Contains(got, path) }) {
			t.Errorf("geladen: %v", got)
		}
	}
	loaded("/api/waf/stats", "/api/waf/events", "/api/waf/settings", "/api/hosts")
	p = w.open("/apps/proxy/waf?tab=einstellungen", "proxy.waf")
	p.want("tab", "einstellungen")
	p.lacks("data-waf-summary")
	loaded("/api/waf/settings", "/api/waf/events", "/api/waf/stats", "/api/hosts")
	p = w.open("/apps/proxy/waf?tab=quatsch&days=999", "proxy.waf")
	p.want("tab", "uebersicht")
	p.want("days", "1")
	w.asked("proxy")
	p.call("show", "protokoll").has("data-waf-events", "wire:poll")
	loaded("/api/waf/events", "/api/waf/stats", "/api/waf/settings")
}

func TestProxyFirewallExceptionsOfHosts(t *testing.T) {
	w := wafPages(t, true)
	w.more(4, list{"shop.example.de"}, step{"enabled": true})
	w.more(5, list{"aus.example.de"}, step{"enabled": true})
	w.of[4], w.of[5] = maps.Clone(w.of[1]), maps.Clone(w.of[1])
	w.of[4]["exceptions"] = list{step{"id": 41, "rule_id": 932160, "path_prefix": "/wp-login.php", "note": "Passwortfeld", "target": "ARGS:pwd", "created_at": 1}}
	w.of[5]["mode"] = "off"
	w.tell()
	w.asked("proxy")
	p := w.open("/apps/proxy/waf?tab=ausnahmen", "proxy.waf")
	p.shows("Für alle Hosts", "IP als Host", "Pro Host", "app.example.de", "920350", "/api/", "App sendet IP als Host", "shop.example.de", "932160", "/wp-login.php", "ARGS:pwd", "Passwortfeld")
	p.has("data-waf-host-exception-rows", `href="/apps/proxy/hosts?q=shop.example.de"`)
	asked := slices.DeleteFunc(w.paths(), func(path string) bool { return !strings.HasSuffix(path, "/waf") })
	if slices.Sort(asked); !slices.Equal(asked, []string{"/api/hosts/1/waf", "/api/hosts/4/waf"}) {
		t.Errorf("gefragt: %v", asked) // not host 5, its firewall is off
	}
	p.call("deleteHostException", 4, "41").notice("success", "Ausnahme gelöscht.")
	p.hides("Passwortfeld")
	if sent := w.changes(); !slices.Contains(sent, "proxy DELETE /api/hosts/4/waf/exceptions/41") {
		t.Errorf("gesendet: %v", sent)
	}

	// too many to ask each
	for id := 10; id < 36; id++ {
		w.more(id, list{fmt.Sprintf("h%d.example.de", id)}, step{"enabled": true, "waf_mode": "detect"})
	}
	w.asked("proxy")
	p.call("$refresh").shows("Zu viele Hosts", "h10.example.de")
	p.lacks("data-waf-host-exception-rows")
	if asked = slices.DeleteFunc(w.paths(), func(path string) bool { return !strings.HasSuffix(path, "/waf") }); len(asked) > 0 {
		t.Errorf("gefragt: %v", asked)
	}
}
