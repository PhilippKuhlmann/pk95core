package web

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pk95core/internal/apps"
)

// resolver is PK95 DNS as its pages see it. What a test changes in the maps the next request answers.
type resolver struct {
	*browser
	status, stats, lists, settings, geo step
	list, records, zones, log           list
	client                              step
}

func dnsRecord(id, zone int, name, kind, value string, more step) step {
	r := step{"id": id, "zone_id": zone, "name": name, "type": kind, "value": value, "ttl": 300, "priority": 0, "weight": 0, "port": 0, "ptr": false, "enabled": true, "managed_by": "", "created_at": 1}
	maps.Copy(r, more)
	return r
}

func dnsQuery(id int, name, status string, more step) step {
	q := step{"id": id, "ts": noon.UnixMilli(), "client_ip": "192.168.1.20", "client_name": "", "name": name, "qtype": "A", "status": status, "reason": "", "rule": "", "list_name": "", "service": "",
		"upstream": "9.9.9.9", "rcode": "NOERROR", "answer": "93.184.216.34", "elapsed_ms": 0.12, "cached": false}
	maps.Copy(q, more)
	return q
}

func safeSearch(on bool) step {
	return step{"enabled": on, "google": true, "bing": true, "duckduckgo": true, "youtube": true, "yandex": true, "pixabay": true}
}

// rulesAnswer is what the app says about a text of rules.
func rulesAnswer(text string) step {
	bad, count := list{}, 0
	for i, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "$foo") {
			bad = append(bad, step{"line": i + 1, "text": line, "error": "Unbekannte Option: foo"})
		} else if line != "" {
			count++
		}
	}
	return step{"text": text, "rule_count": count, "invalid": bad}
}

func dnsPages(t *testing.T) *resolver {
	t.Helper()
	now := noon.UnixMilli()
	w := &resolver{
		status: step{"version": "1.0.0", "dns": step{"listen": "0.0.0.0:53", "error": "Port 53 ist belegt: address already in use"}, "protection": step{"enabled": true, "paused_until": 0},
			"rules": step{"lists": 1, "list_rules": 61234, "custom_rules": 2}, "cache": step{"enabled": true, "entries": 1840, "hits": 9120, "misses": 4410},
			"upstreams": list{step{"address": "https://dns.quad9.net/dns-query", "ok": true, "avg_ms": 18.4, "queries": 3010, "failures": 2, "last_error": ""},
				step{"address": "9.9.9.9", "ok": false, "avg_ms": 0, "queries": 10, "failures": 10, "last_error": "i/o timeout"},
				step{"address": "quic://dns.adguard-dns.com", "ok": false, "avg_ms": 0, "queries": 0, "failures": 0, "last_error": ""}}},
		stats: step{"hours": 24, "granularity": "hour", "totals": step{"queries": 13530, "blocked": 2104, "blocked_pct": 15.6, "cached": 9120, "safesearch": 12, "services": 40, "avg_ms": 6.2},
			"series":      list{step{"t": now - 3600000, "queries": 500, "blocked": 80}, step{"t": now, "queries": 510, "blocked": 80}},
			"top_domains": list{step{"name": "example.org", "count": 812}}, "top_blocked": list{step{"name": "ads.example.net", "count": 330}},
			"top_clients":   list{step{"ip": "192.168.1.20", "name": "Laptop", "count": 4210, "blocked": 600}},
			"top_upstreams": list{step{"address": "https://dns.quad9.net/dns-query", "count": 3010, "avg_ms": 18.4}}},
		list: list{step{"id": 1, "name": "AdGuard DNS filter", "url": "https://lists.example.org/filter_1.txt", "kind": "block", "enabled": true, "rule_count": 61234, "updated_at": now - 3600000, "last_error": "", "updating": false},
			step{"id": 2, "name": "OISD Small", "url": "https://small.example.org/", "kind": "block", "enabled": false, "rule_count": 0, "updated_at": 0, "last_error": "HTTP 503", "updating": false}},
		zones: list{step{"id": 1, "name": "home.lan", "ttl": 300, "primary_ns": "ns.home.lan", "enabled": true, "serial": 2026110901, "record_count": 3}},
		records: list{dnsRecord(3, 1, "nas.home.lan", "A", "192.168.1.10", step{"ptr": true}), dnsRecord(4, 1, "home.lan", "MX", "mail.home.lan", step{"priority": 10}),
			dnsRecord(5, 1, "_ldap._tcp.home.lan", "SRV", "ldap.home.lan", step{"priority": 10, "weight": 5, "port": 389}), dnsRecord(6, 0, "printer.example.org", "AAAA", "fd00::20", nil),
			dnsRecord(8, 0, "cloud.example.de", "A", "192.168.10.50", step{"managed_by": "core"})},
		log: list{dnsQuery(1000, "ads.example.net", "blocked", step{"client_name": "Laptop", "reason": "list", "rule": "||ads.example.net^", "list_name": "AdGuard DNS filter", "upstream": "", "answer": "0.0.0.0"}),
			dnsQuery(999, "host1.example.org", "ok", nil), dnsQuery(998, "host2.example.org", "ok", step{"cached": true})},
		client: step{"id": 2, "name": "Kinder-Tablet", "ids": list{"192.168.1.40"}, "use_global_settings": false, "filtering_enabled": true, "safesearch": safeSearch(true), "use_global_services": false, "blocked_services": list{"tiktok"}},
		settings: step{"upstreams": list{"https://dns.quad9.net/dns-query", "9.9.9.9"}, "fallback": list{"1.1.1.1"}, "bootstrap": list{"9.9.9.9"}, "encrypted_only": false, "upstream_mode": "load_balance", "upstream_timeout_ms": 4000,
			"conditional": list{step{"domain": "fritz.box", "upstream": "192.168.178.1"}}, "private_ptr": true, "private_upstreams": list{"192.168.178.1"},
			"cache_enabled": true, "cache_size": 10000, "cache_min_ttl": 0, "cache_max_ttl": 86400, "blocking_mode": "null_ip", "blocking_ipv4": "", "blocking_ipv6": "", "blocked_ttl": 10, "ratelimit": 50, "refuse_any": true,
			"dnssec": false, "disable_ipv6": false, "allowed_clients": list{"192.168.0.0/16"}, "disallowed_clients": list{}, "querylog_enabled": true, "querylog_hours": 168, "anonymize_ip": false, "stats_days": 30,
			"lists_update_hours": 24, "safesearch": safeSearch(false)},
	}
	services := list{step{"id": "tiktok", "name": "TikTok", "group": "social"}, step{"id": "youtube", "name": "YouTube", "group": "video"}, step{"id": "steam", "name": "Steam", "group": "gaming"}, step{"id": "porn", "name": "Pornoseiten", "group": "adult"}}
	w.browser = withPages(t, "dns", "1.1.0", step{
		"/api/status": w.status, "/api/stats": w.stats, "/api/lists": w.list, "/api/zones": w.zones, "/api/records": w.records, "/api/settings": w.settings,
		"POST /api/protection": func(body map[string]any) any {
			guard := step{"enabled": body["enabled"], "paused_until": 0}
			if minutes, _ := body["minutes"].(float64); minutes > 0 {
				guard["paused_until"] = w.now.Add(time.Duration(minutes) * time.Minute).UnixMilli()
			}
			w.status["protection"] = guard
			return guard
		},
		"/api/lists/catalog": list{step{"name": "AdGuard DNS filter", "url": "https://lists.example.org/filter_1.txt", "kind": "block", "description": "Werbung und Tracker"},
			step{"name": "HaGeZi Pro", "url": "https://example.org/hagezi-pro.txt", "kind": "block", "description": "Breite Liste gegen Werbung"}},
		"POST /api/lists": refusal{201, step{}}, "POST /api/lists/1/refresh": refusal{202, step{}}, "POST /api/lists/refresh": refusal{202, step{}}, "PUT /api/lists/2": step{}, "DELETE /api/lists/2": nothing,
		"/api/rules": rulesAnswer("||ads.example.com^\n@@||good.example.com^"), "PUT /api/rules": func(body map[string]any) any { return rulesAnswer(body["text"].(string)) },
		"/api/check": step{"name": "ads.example.com", "type": "A", "client_ip": "", "client_name": "", "status": "blocked", "reason": "custom", "rule": "||ads.example.com^", "list_name": "", "service": "", "answer": "0.0.0.0"},
		"POST /api/rules/quick": func(body map[string]any) any {
			if body["domain"] == "kaputt" {
				return invalid(step{"domain": "Ungültige Domain"})
			}
			return step{}
		},
		"/api/querylog": step{"items": w.log, "next_before": 0}, "DELETE /api/querylog": nothing, "DELETE /api/stats": nothing, "DELETE /api/cache": nothing,
		"/api/services": step{"services": services, "blocked": list{"tiktok"}}, "PUT /api/services": func(body map[string]any) any { return step{"services": services, "blocked": body["blocked"]} },
		"/api/clients": step{"clients": list{w.client}, "recent": list{step{"ip": "192.168.1.20", "hostname": "laptop.fritz.box", "client_id": 0, "name": "", "queries": 4210, "blocked": 600, "last_seen": now},
			step{"ip": "192.168.1.40", "hostname": "", "client_id": 2, "name": "Kinder-Tablet", "queries": 300, "blocked": 90, "last_seen": now}}},
		"POST /api/clients": func(body map[string]any) any {
			if slices.Contains(body["ids"].([]any), any("192.168.1.40")) {
				return invalid(step{"ids.1": "192.168.1.40 gehört schon zu Kinder-Tablet."})
			}
			return refusal{201, step{}}
		},
		"PUT /api/clients/2": step{}, "DELETE /api/clients/2": nothing,
		"PUT /api/settings": func(body map[string]any) any {
			if ups, _ := body["upstreams"].([]any); slices.Contains(ups, any("quatsch")) {
				return invalid(step{"upstreams.1": "Ungültige Adresse: quatsch"})
			}
			rows, _ := body["conditional"].([]any)
			for i, row := range rows {
				if f := row.(map[string]any); strings.Contains(f["domain"].(string), " ") {
					return invalid(step{fmt.Sprint("conditional.", i): "Ungültige Domain: " + f["domain"].(string)})
				} else if f["upstream"] == "8.8.8.8" {
					return invalid(step{fmt.Sprintf("conditional.%d.upstream", i): "Klartext-Upstream nicht erlaubt"})
				}
			}
			maps.Copy(w.settings, body)
			return w.settings
		},
		"POST /api/upstreams/test": func(body map[string]any) any {
			out := list{}
			for _, u := range body["upstreams"].([]any) {
				out = append(out, step{"upstream": u, "ok": u != "1.1.1.1", "ms": 8.5, "error": map[bool]string{true: "Zeitüberschreitung"}[u == "1.1.1.1"]})
			}
			return step{"results": out}
		},
	}, "overview Übersicht", "log Abfragen", "lists Blocklisten", "rules Regeln", "records DNS-Einträge", "services Dienste", "clients Clients", "settings Einstellungen")
	return w
}

// knowsCountries makes it PK95 DNS 1.2.0 or newer.
func (w *resolver) knowsCountries(mode string, chosen list, countries ...any) {
	w.geo = step{"mode": mode, "countries": chosen, "available": true, "db_date": "2026-11-01", "attribution": "IP-Geolocation by DB-IP (https://db-ip.com)"}
	if countries == nil {
		countries = list{step{"code": "DE", "count": 8123, "blocked": 0, "removed": 0, "clients": 4}, step{"code": "US", "count": 2410, "blocked": 0, "removed": 12},
			step{"code": "CN", "count": 40, "blocked": 40, "removed": 0}, step{"code": "NL", "count": 310, "blocked": 0, "removed": 0}}
	}
	w.stats["top_countries"] = countries
	w.stats["totals"].(step)["country_blocked"] = 0
	w.answer("dns", step{"/api/geo": w.geo, "/api/countries": step{"countries": countries, "unknown": 123}, "PUT /api/geo": func(body map[string]any) any {
		for i, code := range body["countries"].([]any) {
			if code == "XX" {
				return invalid(step{fmt.Sprint("countries.", i): "Unbekanntes Land: XX"})
			}
		}
		maps.Copy(w.geo, body)
		return w.geo
	}})
}

// times counts a part of the markup.
func (p *screen) times(n int, part string) {
	p.b.t.Helper()
	if got := strings.Count(p.html, part); got != n {
		p.b.t.Errorf("%q steht %d-mal da statt %d-mal", part, got, n)
	}
}

// lacks: the markup has none of it.
func (p *screen) lacks(parts ...string) {
	p.b.t.Helper()
	for _, part := range parts {
		p.times(0, part)
	}
}

func TestDnsPagesShowTheirData(t *testing.T) {
	w := dnsPages(t)
	for key, texts := range map[string][]string{
		"overview": {"PK95 DNS 1.0.0 · DNS auf 0.0.0.0:53", "Der DNS-Server läuft nicht", "Port 53 ist belegt", "Upstream nicht erreichbar", "i/o timeout", "Schutz aktiv", "61.236 Regeln aus 1 Liste und eigenen Regeln", "15,6 %",
			"Anfragen im Zeitverlauf", "example.org", "ads.example.net", "Laptop", "18 ms"},
		"log":      {"Laptop", "ads.example.net", "Blockiert", "Liste · AdGuard DNS filter", "Erlauben", "aus dem Cache", "Blockieren", "3 Abfragen geladen"},
		"lists":    {"Blocklisten", "AdGuard DNS filter", "61.234", "HTTP 503", "Noch nicht geladen", "Erlaubnislisten", "Noch keine Erlaubnislisten."},
		"rules":    {"2 Regeln aktiv", "Domain prüfen", "Schreibweise", "Regulärer Ausdruck"},
		"records":  {"home.lan", "3", "2026110901", "Weiterleitungen", "nas.home.lan", "+PTR", "192.168.1.10", "mail.home.lan", "Priorität 10", "Gewicht 5", "Port 389", "Einzeleintrag", "von Core"},
		"services": {"Soziale Netzwerke", "1 von 1", "TikTok", "Video und Streaming", "Spiele", "0 von 1", "1 Dienst ausgewählt"},
		"clients":  {"Kinder-Tablet", "192.168.1.40", "An", "TikTok", "Zuletzt gesehen", "laptop.fritz.box", "4.210", "Als Client anlegen"},
		"settings": {"Upstreams", "https://dns.quad9.net/dns-query", "3.010 Anfragen · 2 Fehler · 18 ms", "Weiterleitung nach Domain", "Antwort bei Blockierung", "1.840 Einträge, 67,4 % der Anfragen aus dem Cache", "SafeSearch", "Listen"},
	} {
		w.page("dns", key).shows(texts...)
	}
	w.asked("")
	p := w.open("/apps/dns/overview?hours=720", "dns.overview")
	p.want("hours", 720)
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/stats?hours=720") {
		t.Errorf("gefragt: %v", asked)
	}
	p.set("hours", 5).want("hours", 24)
	p.set("hours", 168).want("hours", 168)
	w.page("dns", "records").lacks("break-all") // host names wrap at their dots
	w.page("dns", "records").has("_ldap.<wbr>_tcp.<wbr>home.<wbr>lan", "fd00:<wbr>:<wbr>20")
}

func TestDnsUpstreamWithoutQueriesIsNoFailure(t *testing.T) {
	w := dnsPages(t)
	w.page("dns", "overview").hides("quic://dns.adguard-dns.com")
	p := w.page("dns", "settings")
	if !regexp.MustCompile(`bg-faint[^>]*></span>\s*<span[^>]*>quic://dns\.adguard`).MatchString(p.html) {
		t.Error("ein nie gefragter Upstream ist nicht grau")
	}
}

func TestDnsProtectionPauses(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "overview").call("pause", 10)
	p.notice("success", "Schutz pausiert für 10 Minuten.")
	p.shows("Schutz pausiert bis", "Nichts wird blockiert.", "Jetzt einschalten")
	same(t, w.apps.last("dns POST /api/protection"), step{"enabled": false, "minutes": 10})
	w.changes()
	p.call("pause", 7)
	w.untouched()
	p.call("pause", 0).shows("Schutz ausgeschaltet", "Einschalten")
	p.notice("success", "Schutz ist ausgeschaltet.")
	p.call("enable").shows("Schutz aktiv", "Pausieren")
	same(t, w.apps.last("dns POST /api/protection"), step{"enabled": true})
}

func TestDnsOverviewFigures(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "overview")
	p.shows("15,6 % aller Anfragen · 40 × Dienste", "SafeSearch", "12", "auf sichere Suche umgeleitet", "Beantwortet")
	p.hides("Umgeschrieben", "Eigene Antworten", "Vom Upstream")
	p.lacks("fill-green")
	p.has("Anfragen, davon 80 blockiert")

	w.stats["totals"].(step)["local"] = 7
	for _, b := range w.stats["series"].(list) {
		b.(step)["cached"] = 300
	}
	p = w.page("dns", "overview")
	p.shows("Eigene Antworten", "19", "7 DNS-Einträge · 12 SafeSearch", "Vom Upstream", "Aus dem Cache", "Blockiert")
	p.has("fill-green", "davon 300 aus dem Cache, 80 blockiert")

	w.stats["totals"].(step)["queries"] = 0
	w.page("dns", "overview").shows("In diesem Zeitraum gab es keine Anfragen.")
}

func TestDnsOverviewPairs(t *testing.T) {
	w := dnsPages(t)
	w.knowsCountries("block", list{"CN"})
	maps.Copy(w.stats, step{
		"top_allowed":         list{step{"name": "www.example.de", "count": 900}, step{"name": "cdn.example.com", "count": 300}},
		"top_clients_allowed": list{step{"ip": "192.168.1.20", "name": "Laptop", "count": 4210, "blocked": 600}, step{"ip": "192.168.1.30", "name": "", "count": 900, "blocked": 10}},
		"top_clients_blocked": list{step{"ip": "192.168.1.40", "name": "Kinder-Tablet", "count": 1200, "blocked": 800}, step{"ip": "192.168.1.20", "name": "Laptop", "count": 4210, "blocked": 600}},
		"top_countries_allowed": list{step{"code": "DE", "count": 8123, "list_blocked": 410, "blocked": 0}, step{"code": "US", "count": 2410, "list_blocked": 1650, "blocked": 0},
			step{"code": "NL", "count": 500, "list_blocked": 0, "blocked": 100}, step{"code": "CN", "count": 64, "list_blocked": 20, "blocked": 64}},
		"top_countries_blocked": list{step{"code": "US", "count": 2410, "list_blocked": 1650, "blocked": 0}, step{"code": "CN", "count": 64, "list_blocked": 20, "blocked": 64},
			step{"code": "NL", "count": 500, "list_blocked": 0, "blocked": 100}},
	})
	p := w.page("dns", "overview")
	p.shows("Häufigste Domains erlaubt", "www.example.de", "900", "cdn.example.com", "Häufigste Domains blockiert", "ads.example.net", "330",
		"Häufigste Länder erlaubt", "Deutschland", "8.123", "Vereinigte Staaten", "2.410", "Niederlande", "400",
		"Häufigste Länder blockiert", "Vereinigte Staaten", "1.650", "Niederlande", "100", "China", "84", "Länderfilter: blockiert 1 Land", "Alle Länder",
		"Clients mit den meisten erlaubten Anfragen", "Laptop", "3.610", "600 blockiert", "192.168.1.30", "890",
		"Clients mit den meisten Blockierungen", "Kinder-Tablet", "800", "von 1.200 Anfragen", "Laptop", "600", "von 4.210 Anfragen", "Upstreams", "https://dns.quad9.net/dns-query")
	p.times(1, "md:col-span-2") // only the upstreams stand over both columns
	p.times(1, "data-badge>blockiert")
	p.has(`href="/apps/dns/log?search=www.example.de&status=allowed"`, `href="/apps/dns/log?search=ads.example.net&status=blocked"`, `href="/apps/dns/log?client=192.168.1.20"`,
		`href="/apps/dns/log?client=192.168.1.40&status=blocked"`, `href="/apps/dns/countries"`)
	_, allowed, _ := strings.Cut(p.html, `data-top="countries-allowed"`)
	if allowed, _, _ = strings.Cut(allowed, `data-top="countries-blocked"`); strings.Contains(allowed, "China") {
		t.Error("China war ganz blockiert und steht trotzdem bei den erlaubten")
	}

	for _, key := range []string{"top_allowed", "top_blocked", "top_clients_allowed", "top_clients_blocked", "top_countries_allowed", "top_countries_blocked"} {
		w.stats[key] = list{}
	}
	p = w.page("dns", "overview")
	p.times(3, "Noch nichts blockiert")
	p.times(3, "Noch keine Anfragen")
}

func TestDnsOverviewDerivesThePairs(t *testing.T) {
	w := dnsPages(t)
	w.knowsCountries("off", list{}, step{"code": "DE", "count": 10, "list_blocked": 1, "blocked": 0}, step{"code": "RU", "count": 0, "list_blocked": 7, "blocked": 0}, step{"code": "CN", "count": 5, "list_blocked": 0, "blocked": 5},
		step{"code": "NL", "count": 50, "list_blocked": 0, "blocked": 30}, step{"code": "US", "count": 30, "list_blocked": 0, "blocked": 0})
	w.stats["top_blocked"] = list{}
	w.stats["top_clients"] = list{step{"ip": "10.0.0.1", "name": "", "count": 100, "blocked": 90}, step{"ip": "10.0.0.2", "name": "", "count": 50, "blocked": 0}}
	p := w.page("dns", "overview")
	p.shows("Häufigste Domains ", "Häufigste Domains blockiert", "Noch nichts blockiert", "Häufigste Länder erlaubt", "Vereinigte Staaten", "30", "Niederlande", "20", "Deutschland", "10",
		"Häufigste Länder blockiert", "Niederlande", "30", "Russland", "7", "China", "5", "Deutschland", "1", "Länderfilter: aus", "Clients mit den meisten erlaubten Anfragen", "10.0.0.2", "50", "10.0.0.1", "10",
		"Clients mit den meisten Blockierungen", "10.0.0.1", "90", "Upstreams")
	p.hides("Blocklisten ab", "Häufigste Domains erlaubt")
	if n := strings.Count(visible(p.html), "Russland"); n != 1 {
		t.Errorf("Russland steht %d-mal da, wurde aber nur blockiert", n)
	}
}

func TestDnsOverviewCountries(t *testing.T) {
	w := dnsPages(t)
	w.asked("")
	p := w.page("dns", "overview")
	p.hides("Häufigste Länder")
	p.lacks("data-country-blocked")
	if slices.Contains(w.asked("dns"), "/api/geo") {
		t.Error("fragt nach dem Filter, obwohl die App keine Länder kennt")
	}
	w.open("/apps/dns/countries", "dns.countries").shows("Ab PK95 DNS 1.2.0 verfügbar: Länder der Antworten und ein Länderfilter.")

	w.knowsCountries("off", list{})
	p = w.page("dns", "overview")
	p.shows("Häufigste Länder erlaubt", "Deutschland", "8.123", "Vereinigte Staaten", "2.410", "Niederlande", "Häufigste Länder blockiert", "China", "40", "Länderfilter: aus", "Blocklisten ab PK95 DNS 1.3.0", "Alle Länder")
	p.lacks("data-badge", "data-country-blocked")

	w.knowsCountries("block", list{"CN", "RU", "KP"})
	w.stats["totals"].(step)["country_blocked"] = 40
	p = w.page("dns", "overview")
	p.shows("Land blockiert", "40", "Länderfilter: blockiert 3 Länder", "China", "blockiert")
	p.times(1, "data-badge>blockiert")

	w.knowsCountries("allow", list{"DE", "NL"})
	p = w.page("dns", "overview")
	p.shows("Länderfilter: erlaubt nur 2 Länder")
	p.times(2, "data-badge>nicht erlaubt") // the US on the left, China on the right
}

func TestDnsQueryLog(t *testing.T) {
	w := dnsPages(t)
	w.answer("dns", step{"/api/querylog": step{"items": w.log, "next_before": 998}})
	w.asked("")
	p := w.page("dns", "log").call("toggleAuto")
	p.want("auto", true)
	p.has(`wire:poll.5s="reload"`)
	p.call("more").want("auto", false)
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/querylog?before=998&limit=50") {
		t.Errorf("gefragt: %v", asked)
	}
	p.shows("6 Abfragen geladen")

	p.set("status", "blocked")
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/querylog?limit=50&status=blocked") {
		t.Errorf("gefragt: %v", asked)
	}
	w.answer("dns", step{"/api/rules": rulesAnswer("||other.example^\n@@||ads.example.net^")})
	p.call("quick", "ads.example.net", "allow").notice("success", "ads.example.net ist erlaubt.")
	same(t, w.apps.last("dns POST /api/rules/quick"), step{"domain": "ads.example.net", "action": "allow"})
	p.shows("Regel entfernen")
	p.call("quick", "kaputt", "block").notice("error", "Ungültige Domain")
	p.call("quick", "ads.example.net", "remove").notice("success", "Eigene Regel für ads.example.net entfernt.")
	w.changes()
	p.call("quick", "ads.example.net", "irgendwas")
	w.untouched()

	w.asked("")
	p.call("filterClient", "192.168.1.40").want("client", "192.168.1.40")
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/querylog?client=192.168.1.40&limit=50&status=blocked") {
		t.Errorf("gefragt: %v", asked)
	}
	p.call("resetFilters").want("client", "")
	p.want("status", "all")

	w.answer("dns", step{"/api/querylog": step{"items": list{}, "next_before": 0}})
	p.call("clear").shows("Noch keine Abfragen")
	p.notice("success", "Abfragelog geleert.")
	w.answer("dns", step{"/api/querylog": 500})
	p.call("reload").shows("Abfragen konnten nicht geladen werden")
}

func TestDnsQueryLogOffersOnlyRulesThatWork(t *testing.T) {
	w := dnsPages(t)
	show := func(name string) *screen {
		w.answer("dns", step{"/api/querylog": step{"items": list{dnsQuery(1, name, "ok", nil)}, "next_before": 0}})
		return w.page("dns", "log")
	}
	for _, name := range []string{"ads.example.net", "host_1.lan", "localhost", "Ads.Example.NET.", strings.Repeat("a", 63) + ".de"} {
		show(name).has(name + " blockieren")
	}
	for _, name := range []string{"", ".", "a b.example.com", `a\032b.example.com`, "-a.example", "a-.example", "a..b", "*.example.org", strings.Repeat("a", 64) + ".de", strings.Repeat("a.", 127) + "ab", "a.example\n"} {
		show(name).lacks("blockieren\"")
	}
}

func TestDnsQueryLogCountries(t *testing.T) {
	w := dnsPages(t)
	w.answer("dns", step{"/api/querylog": step{"items": list{dnsQuery(9, "tracker.example.cn", "blocked_country", step{"reason": "country", "country": "CN", "answer": ""}),
		dnsQuery(8, "host4.example.org", "ok", step{"country": "US"})}, "next_before": 0}})
	p := w.page("dns", "log")
	p.shows("Land blockiert", "Länderfilter · 🇨🇳 China", "Länderfilter", "Erlauben", "🇺🇸")
	p.has("data-country-link", "data-country-flag", `aria-label="tracker.example.cn erlauben"`)
	w.asked("")
	p.set("status", "country")
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/querylog?limit=50&status=country") {
		t.Errorf("gefragt: %v", asked)
	}
}

func TestDnsLists(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "lists").call("create")
	p.shows("Liste hinzufügen", "Bekannte Listen", "HaGeZi Pro")
	p.hides("Werbung und Tracker") // is there already
	p.call("pick", "https://example.org/hagezi-pro.txt").want("form.name", "HaGeZi Pro")
	p.call("save").notice("success", "Gespeichert. Die Liste wird geladen.")
	p.has("wire:poll.2s")
	p.want("editing", "")
	same(t, w.apps.last("dns POST /api/lists"), step{"name": "HaGeZi Pro", "url": "https://example.org/hagezi-pro.txt", "kind": "block", "enabled": true})

	w.answer("dns", step{"POST /api/lists": invalid(step{"url": "Bitte eine http(s)-Adresse angeben."})})
	p.call("create", "allow").want("form.kind", "allow")
	p.send(step{"form.name": "X", "form.url": "ftp://x"}, call("save")).refuses("form.url")
	p.want("editing", "new")
	p.call("cancel").call("refresh", 1).notice("success", "Die Liste wird neu geladen.")
	p.call("refresh").notice("success", "Alle aktiven Listen werden neu geladen.")
	w.changes()
	p.call("toggle", 2)
	same(t, w.apps.last("dns PUT /api/lists/2"), step{"name": "OISD Small", "url": "https://small.example.org/", "kind": "block", "enabled": true})
	p.call("delete", 2).notice("success", "Liste entfernt.")
	p.call("edit", 9).notice("error", "Die Liste gibt es nicht mehr.")
	w.list[0].(step)["updating"] = true
	w.now = w.now.Add(time.Minute)
	p = w.page("dns", "lists")
	p.shows("Wird geladen …")
	p.has("wire:poll.2s")
}

func TestDnsRules(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "rules")
	p.want("ruleCount", 2)
	p.send(step{"text": "||ads.example.com^\n||bad.example^$foo"}, call("save")).notice("success", "Gespeichert: 1 Regel aktiv. 1 Zeile wird ignoriert.")
	p.shows("1 Zeile wird ignoriert", "Zeile 2:", "Unbekannte Option: foo")
	w.asked("")
	p.send(step{"check.name": " ads.example.com "}, call("runCheck")).shows("Blockiert", "Grund", "Eigene Regel", "||ads.example.com^")
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/check?name=ads.example.com&type=A") {
		t.Errorf("gefragt: %v", asked)
	}
	w.answer("dns", step{"/api/check": invalid(step{"name": "Ungültige Domain"})})
	p.send(step{"check.name": "kaputt"}, call("runCheck")).refuses("check.name")
	p.want("result", nil)
}

func TestDnsZones(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "records")
	p.has("Die Zone home.lan und ihre 3 Einträge werden gelöscht.")
	p.hides("Öffentliche Domain")
	w.answer("dns", step{"POST /api/zones": invalid(step{"name": "Ungültiger Zonenname"})})
	p.call("createZone").want("zoneForm.ttl", "300")
	p.send(step{"zoneForm.name": "kaputt"}, call("saveZone")).refuses("zoneForm.name")
	w.answer("dns", step{"POST /api/zones": refusal{201, step{"id": 2, "record_count": 1}}})
	p.set("zoneForm.name", "Example.org.").shows("Öffentliche Domain", "example.org. gibt es im Internet.")
	p.call("saveZone").notice("success", "Zone angelegt. 1 vorhandener Eintrag gehört jetzt zu ihr.")
	p.want("zoneEditing", "")
	same(t, w.apps.last("dns POST /api/zones"), step{"name": "example.org", "ttl": 300, "primary_ns": "", "enabled": true})

	w.answer("dns", step{"PUT /api/zones/1": step{}, "DELETE /api/zones/1": nothing})
	w.changes()
	p.call("editZone", 1).want("zoneForm.primary_ns", "ns.home.lan")
	p.send(step{"zoneForm.ttl": "eine Stunde"}, call("saveZone")).refuses("zoneForm.ttl")
	w.untouched()
	p.send(step{"zoneForm.ttl": "3600"}, call("saveZone")).refuses()
	same(t, w.apps.last("dns PUT /api/zones/1"), step{"name": "home.lan", "ttl": 3600, "primary_ns": "ns.home.lan", "enabled": true})
	p.call("toggleZone", 1)
	same(t, w.apps.last("dns PUT /api/zones/1"), step{"name": "home.lan", "ttl": 300, "primary_ns": "ns.home.lan", "enabled": false})
	p.call("showZone", "1").want("zone", "1")
	p.call("deleteZone", 1).notice("success", "Zone entfernt.")
	p.want("zone", "")
}

func TestDnsPublicZones(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "records").call("createZone")
	for _, name := range []string{"home.lan", "lan", "fritz.home", "nas.internal", "x.local", "localdomain", "a.home.arpa", "test", "b.example", "x.invalid", "intranet", "firma.corp", "my.private",
		"1.168.192.in-addr.arpa", "8.b.d.0.1.0.0.2.ip6.arpa", ""} {
		p.set("zoneForm.name", name).hides("Öffentliche Domain")
	}
	for _, name := range []string{"example.org", "meine-firma.de", "home.lan.de", "arpa", "other.arpa", "lan.example.com"} {
		p.set("zoneForm.name", name).shows("Öffentliche Domain")
	}
}

func TestDnsRecords(t *testing.T) {
	w := dnsPages(t)
	w.answer("dns", step{"POST /api/records": refusal{201, step{}}, "PUT /api/records/3": step{}, "PUT /api/records/4": step{}, "PUT /api/records/8": step{}, "DELETE /api/records/6": nothing})
	sent := func() step { return w.apps.last("dns POST /api/records") }
	whole := func(name, kind, value string, more step) step {
		out := dnsRecord(0, 0, name, kind, value, more)
		for _, key := range []string{"id", "zone_id", "created_at"} {
			delete(out, key)
		}
		return out
	}

	p := w.page("dns", "records").call("create")
	p.want("form.ttl", "300")
	p.shows("Rückwärtsauflösung (PTR)")
	p.send(step{"form.name": " NAS2.home.lan ", "form.value": "192.168.1.11", "form.ptr": true}, call("save")).notice("success", "Gespeichert.")
	p.want("editing", "")
	same(t, sent(), whole("nas2.home.lan", "A", "192.168.1.11", step{"ptr": true}))

	p.call("create").set("form.type", "MX").shows("Priorität", "Ziel")
	p.hides("Rückwärtsauflösung (PTR)")
	p.send(step{"form.name": "home.lan", "form.value": "mail2.home.lan", "form.ptr": true, "form.priority": "20"}, call("save"))
	same(t, sent(), whole("home.lan", "MX", "mail2.home.lan", step{"priority": 20}))

	p.call("create").set("form.type", "SRV").shows("Priorität", "Gewicht", "Port")
	w.changes()
	p.send(step{"form.name": "_sip._udp.home.lan", "form.value": "pbx.home.lan"}, call("save")).refuses("form.port")
	w.untouched()
	p.send(step{"form.port": "5060", "form.weight": "5"}, call("save")).refuses()
	same(t, sent(), whole("_sip._udp.home.lan", "SRV", "pbx.home.lan", step{"priority": 10, "weight": 5, "port": 5060}))

	p.call("create").set("form.type", "TXT").has("<textarea")
	p.send(step{"form.name": "home.lan", "form.value": "v=spf1 mx -all\n"}, call("save"))
	same(t, sent(), whole("home.lan", "TXT", "v=spf1 mx -all", nil))

	p.call("create").send(step{"form.type": "CNAME", "form.name": "files.home.lan", "form.value": "nas.home.lan", "form.ttl": "5 min"}, call("save")).refuses("form.ttl")
	p.send(step{"form.ttl": ""}, call("save")).refuses()
	same(t, sent()["ttl"], 300)
	w.answer("dns", step{"POST /api/records": invalid(step{"name": "Ein PTR-Eintrag braucht einen Rückwärts-Namen."})})
	p.call("create").send(step{"form.type": "PTR", "form.name": "nas.home.lan", "form.value": "nas.home.lan"}, call("save")).refuses("form.name")
	p.shows("Ein PTR-Eintrag braucht einen Rückwärts-Namen.")

	p.call("edit", 4).want("form.priority", "10")
	p.send(step{"form.value": "mx.home.lan"}, call("save"))
	same(t, w.apps.last("dns PUT /api/records/4"), whole("home.lan", "MX", "mx.home.lan", step{"priority": 10}))
	p.call("toggle", 3)
	same(t, w.apps.last("dns PUT /api/records/3"), whole("nas.home.lan", "A", "192.168.1.10", step{"ptr": true, "enabled": false}))
	p.call("delete", 6).notice("success", "Eintrag gelöscht.")
	p.call("edit", 66).notice("error", "Den Eintrag gibt es nicht mehr.")
	p.want("editing", "")
}

func TestDnsRecordsOfCore(t *testing.T) {
	w := dnsPages(t)
	w.answer("dns", step{"PUT /api/records/8": step{}})
	p := w.page("dns", "records")
	p.shows("von Core")
	p.has("Eintrag von Core löschen?", "Core kann ihn wieder anlegen")
	p.call("edit", 8).want("form.managed_by", "core")
	p.shows("Eintrag bearbeiten", "von Core", "für eine ausgerollte App angelegt")
	p.send(step{"form.ttl": "60"}, call("save"))
	body := w.apps.last("dns PUT /api/records/8")
	same(t, []any{body["ttl"], body["managed_by"]}, list{60, "core"})
	p.call("toggle", 8)
	same(t, w.apps.last("dns PUT /api/records/8")["managed_by"], "core")

	w.setting("time_dns_records", step{"name": "cloud.example.de", "ids": step{"A": 8}})
	p = w.page("dns", "records")
	p.shows("PK95 Time", "folgt der Adresse von PK95 Time")
	p.hides("von Core ")
	p.has("pflegt PK95 Core für PK95 Time. Core legt ihn beim nächsten Abgleich wieder an.")
	p.call("edit", 8).shows("PK95 Core pflegt diesen Eintrag für PK95 Time")
}

func TestDnsRecordFilters(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "records")
	asks := func(query url.Values, updates step) {
		t.Helper()
		w.asked("")
		p.send(updates)
		want := "/api/records"
		if len(query) > 0 {
			want += "?" + query.Encode()
		}
		if asked := w.asked("dns"); !slices.Contains(asked, want) {
			t.Errorf("gefragt: %v statt %s", asked, want)
		}
	}
	asks(url.Values{"zone_id": {"1"}}, step{"zone": "1"})
	asks(url.Values{"zone_id": {"0"}}, step{"zone": "0"})
	asks(url.Values{"type": {"AAAA"}, "q": {"printer"}}, step{"zone": "", "type": "AAAA", "q": " printer "})
	p.call("create").want("form.type", "AAAA")
	w.records = w.records[:0]
	p.call("cancel").call("resetFilters").want("type", "")
	w.answer("dns", step{"/api/records": list{}})
	p.set("q", "nichts").shows("Keine passenden Einträge")
	p.call("resetFilters").shows("Noch keine DNS-Einträge")
	p = w.open("/apps/dns/records?type=NS&zone=x", "dns.records")
	p.want("type", "")
	p.want("zone", "")
}

func TestDnsForwardsShowTheRuleOfTheDomain(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "records")
	p.shows("Weiterleitungen", "fritz.box", "192.168.178.1")
	p.has(`href="/apps/dns/settings#weiterleitung"`)
	p.lacks("data-forward-ad")
	w.page("dns", "settings").has(`id="weiterleitung"`)

	w.install("ad", apps.Running, map[string]any{"version": "1.5.0"})
	w.answer("ad", step{"/api/domain": step{"realm": "intern.example.de", "dns_port": 5300}})
	w.settings["conditional"] = list{step{"domain": "fritz.box", "upstream": "192.168.178.1"}, step{"domain": "Intern.Example.de.", "upstream": "127.0.0.1:5300"}, step{"domain": "lab.example.de", "upstream": "127.0.0.1:5301"}}
	p = w.page("dns", "records")
	p.shows("Intern.Example.de.", "PK95 AD", "lab.example.de")
	p.times(1, "data-forward-ad")
	p.times(3, "data-forward>")
	w.settings["conditional"] = list{}
	w.page("dns", "records").shows("Keine Weiterleitungen.")
}

func TestDnsServices(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "services").call("group", "gaming", true)
	p.want("blocked", list{"tiktok", "steam"})
	p.shows("2 Dienste ausgewählt · nicht gespeichert")
	p.call("save").notice("success", "2 Dienste blockiert.")
	p.hides("nicht gespeichert")
	same(t, w.apps.last("dns PUT /api/services"), step{"blocked": list{"tiktok", "steam"}})
	p.call("group", "social", false).want("blocked", list{"steam"})
	p.send(step{"blocked": list{}}, call("save")).notice("success", "Keine Dienste blockiert.")
	same(t, w.apps.last("dns PUT /api/services"), step{"blocked": list{}})
}

func TestDnsClients(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "clients").call("create", "192.168.1.30", "tablet")
	p.send(step{"form.use_global_services": false, "form.blocked_services": list{"porn"}})
	p.shows("Jugendschutz", "Pornoseiten")
	p.hides("Sonstige")
	p.call("save").want("editing", "")
	same(t, w.apps.last("dns POST /api/clients")["blocked_services"], list{"porn"})

	p = w.page("dns", "clients").call("create", "192.168.1.20", "laptop")
	p.want("form.ids", "192.168.1.20")
	p.send(step{"form.ids": "192.168.1.20\n192.168.1.40", "form.use_global_services": false, "form.blocked_services": list{"youtube"}}, call("save")).refuses("form.ids")
	p.shows("gehört schon zu Kinder-Tablet", "Soziale Netzwerke", "YouTube")
	p.send(step{"form.ids": "192.168.1.20, 192.168.60.0/24"}, call("save")).want("editing", "")
	same(t, w.apps.last("dns POST /api/clients"), step{"name": "laptop", "ids": list{"192.168.1.20", "192.168.60.0/24"}, "use_global_settings": true, "filtering_enabled": true, "safesearch": safeSearch(false),
		"use_global_services": false, "blocked_services": list{"youtube"}})

	p.call("edit", 2).want("form.safesearch.enabled", true)
	p.shows("Client bearbeiten", "Filtern", "SafeSearch erzwingen", "DuckDuckGo")
	p.send(step{"form.filtering_enabled": false, "form.safesearch.bing": false}, call("save"))
	body := w.apps.last("dns PUT /api/clients/2")
	same(t, []any{body["filtering_enabled"], body["safesearch"].(step)["bing"], body["safesearch"].(step)["google"]}, list{false, false, true})
	p.call("delete", 2).notice("success", "Client gelöscht.")
	p.call("edit", 9).notice("error", "Den Client gibt es nicht mehr.")
}

func TestDnsSettingsSendOnlyTheirSection(t *testing.T) {
	w := dnsPages(t)
	last := func() step { return w.apps.last("dns PUT /api/settings") }
	p := w.page("dns", "settings")
	p.want("s.upstreams", "https://dns.quad9.net/dns-query\n9.9.9.9")
	p.send(step{"s.ratelimit": "20", "s.upstreams": "9.9.9.9\nquatsch"}, call("save", "upstreams")).refuses("s.upstreams")
	p.shows("Ungültige Adresse: quatsch")
	p.send(step{"s.upstreams": "9.9.9.9\n tls://dns.quad9.net ", "s.upstream_timeout_ms": "2500"}, call("save", "upstreams")).refuses()
	p.notice("success", "Upstreams gespeichert.")
	p.want("s.ratelimit", "20") // typed, but in another section
	same(t, last(), step{"upstreams": list{"9.9.9.9", "tls://dns.quad9.net"}, "fallback": list{"1.1.1.1"}, "bootstrap": list{"9.9.9.9"}, "encrypted_only": false, "upstream_mode": "load_balance", "upstream_timeout_ms": 2500, "dnssec": false})

	p.call("addConditional").send(step{"s.conditional.1.domain": "lan", "s.conditional.1.upstream": "10.0.0.1"}, call("addConditional"), call("save", "routing"))
	rows := list{step{"domain": "fritz.box", "upstream": "192.168.178.1"}, step{"domain": "lan", "upstream": "10.0.0.1"}}
	same(t, last(), step{"conditional": rows, "private_ptr": true, "private_upstreams": list{"192.168.178.1"}})
	p.want("s.conditional", rows) // the empty one is gone

	p.set("s.allowed_clients", "").shows("Offener Resolver")
	p.call("save", "access")
	same(t, last(), step{"allowed_clients": list{}, "disallowed_clients": list{}, "ratelimit": 20, "refuse_any": true})
	p.send(step{"s.safesearch.enabled": true}, call("save", "safesearch")).shows("Google", "Pixabay")
	same(t, last(), step{"safesearch": safeSearch(true)})
	p.set("s.blocking_mode", "custom_ip").shows("IPv4-Adresse", "IPv6-Adresse")
	p.send(step{"s.blocking_ipv4": " 192.168.1.2 "}, call("save", "blocking"))
	same(t, last(), step{"blocking_mode": "custom_ip", "blocking_ipv4": "192.168.1.2", "blocking_ipv6": "", "blocked_ttl": 10, "disable_ipv6": false})
	w.changes()
	p.call("save", "gibtesnicht")
	w.untouched()

	p.call("clearCache").notice("success", "Cache geleert.")
	p.call("clearLog").notice("success", "Abfragelog geleert.")
	p.call("resetStats").notice("success", "Statistik zurückgesetzt.")
	same(t, w.changes(), list{"dns DELETE /api/cache", "dns DELETE /api/querylog", "dns DELETE /api/stats"})
}

func TestDnsForwardErrorsStandAtTheirRow(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "settings")
	row := func(domain, upstream string) step { return step{"domain": domain, "upstream": upstream} }
	p.send(step{"s.conditional": list{row("", ""), row("x.lan", "8.8.8.8")}}, call("save", "routing")).refuses("s.conditional.0.upstream")
	p.want("s.conditional", list{row("x.lan", "8.8.8.8")})
	p.send(step{"s.conditional": list{row("bad domain", "10.0.0.1"), row("fritz.box", "192.168.178.1")}}, call("save", "routing")).refuses("s.conditional.0.domain")
	p.shows("Ungültige Domain: bad domain")
	p.call("removeConditional", 0).refuses()
	p.want("s.conditional", list{row("fritz.box", "192.168.178.1")})
}

func TestDnsTestsTheTypedUpstreams(t *testing.T) {
	w := dnsPages(t)
	p := w.page("dns", "settings").send(step{"s.upstreams": "9.9.9.9\n9.9.9.9"}, call("test"))
	p.shows("8,5 ms", "1.1.1.1", "Zeitüberschreitung")
	same(t, w.apps.last("dns POST /api/upstreams/test"), step{"upstreams": list{"9.9.9.9", "1.1.1.1"}, "bootstrap": list{"9.9.9.9"}})
	w.changes()
	p.send(step{"s.upstreams": "", "s.fallback": ""}, call("test")).refuses("s.upstreams")
	w.untouched()
}

func TestDnsSavesNothingItCouldNotRead(t *testing.T) {
	w := dnsPages(t)
	rules, services := rulesAnswer("||ads.example.com^\n@@||good.example.com^"), step{"services": list{step{"id": "tiktok", "name": "TikTok", "group": "social"}}, "blocked": list{"tiktok"}}
	w.answer("dns", step{"/api/rules": 500, "/api/services": 500, "/api/settings": 500, "/api/status": 500, "/api/lists": 500, "/api/zones": 500, "/api/clients": 500})
	open := map[string]*screen{}
	for _, key := range []string{"overview", "lists", "records", "clients", "rules", "services", "settings"} {
		open[key] = w.page("dns", key)
		open[key].shows("PK95 DNS antwortet nicht")
	}
	for _, key := range []string{"rules", "services", "settings"} {
		open[key].shows("Erneut versuchen")
		open[key].hides("Speichern")
	}
	w.answer("dns", step{"/api/rules": rules, "/api/services": services, "/api/settings": w.settings})
	w.changes()
	open["rules"].send(step{"text": "||neu.example^"}, call("save"))
	open["services"].call("group", "social", true).call("save").shows("PK95 DNS antwortet nicht")
	open["settings"].send(step{"s.conditional": list{}}, call("save", "routing")).call("save", "safesearch").call("test")
	w.untouched()

	open["rules"].call("retry").want("text", "||ads.example.com^\n@@||good.example.com^")
	open["services"].call("retry").want("blocked", list{"tiktok"})
	open["settings"].call("retry").call("save", "routing")
	same(t, w.apps.last("dns PUT /api/settings")["conditional"], list{step{"domain": "fritz.box", "upstream": "192.168.178.1"}})
	for _, key := range []string{"rules", "services", "settings"} {
		open[key].shows("Speichern")
		open[key].hides("PK95 DNS antwortet nicht")
	}
}

func TestDnsCountryFilter(t *testing.T) {
	w := dnsPages(t)
	w.knowsCountries("block", list{"CN"})
	page := func() *screen { t.Helper(); return w.open("/apps/dns/countries", "dns.countries") }
	w.asked("")
	p := page()
	p.want("mode", "block")
	p.shows("Länder im Netz", "Deutschland", "8.123", "Vereinigte Staaten", "Niederlande", "China", "blockiert", "4 Länder, sortiert nach allen Anfragen · 123 Antworten ohne Land",
		"Das Land ist der Standort des antwortenden Servers.", "zurzeit blockiert 1 Land", "IP-Geolocation by DB-IP", "Stand 01.11.2026")
	p.lacks("data-allow-warning")
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/countries?hours=24") {
		t.Errorf("gefragt: %v", asked)
	}
	p.set("addCode", "RU").want("selected", list{"CN", "RU"})
	p.want("addCode", "")
	p.shows("Russland")
	p.call("save").notice("success", "Länderfilter gespeichert: blockiert 2 Länder.")
	same(t, w.apps.last("dns PUT /api/geo"), step{"mode": "block", "countries": list{"CN", "RU"}})
	p.send(step{"selected": list{"XX", "CN"}}, call("save")).refuses("country.XX")
	p.shows("Unbekanntes Land: XX")
	p.set("mode", "bogus").want("mode", "off")

	p.send(step{"hours": 168, "q": "nieder"}).shows("Niederlande")
	p.hides("Vereinigte Staaten")
	if asked := w.asked("dns"); !slices.Contains(asked, "/api/countries?hours=168") {
		t.Errorf("gefragt: %v", asked)
	}
	p.set("q", "zzz").shows("Keine Länder für „ zzz “ gefunden.", "Suche zurücksetzen")
	p.call("resetSearch").shows("Vereinigte Staaten")

	w.knowsCountries("off", list{})
	w.geo["available"] = false
	p = page()
	p.shows("Die Länder-Datenbank wird noch geladen.")
	p.has("data-geo-loading")
}

func TestDnsAllowModeMarksWhatWouldBeCutOff(t *testing.T) {
	w := dnsPages(t)
	w.knowsCountries("allow", list{"DE"})
	p := w.open("/apps/dns/countries", "dns.countries")
	p.shows("nicht erlaubt", "Alle anderen Länder werden blockiert, auch CDNs und Updates.", "3 Länder mit Anfragen wären dann blockiert")
	p.set("selected", list{"DE", "US"}).shows("2 Länder mit Anfragen wären dann blockiert")
	cut := regexp.MustCompile(`data-country="(\w+)"[^>]*data-cut-off`)
	var codes []string
	for _, m := range cut.FindAllStringSubmatch(p.html, -1) {
		codes = append(codes, m[1])
	}
	same(t, codes, list{"NL", "CN"})
}

func TestDnsCountriesSplitLetThroughAndBlocked(t *testing.T) {
	w := dnsPages(t)
	split := list{step{"code": "DE", "count": 8123, "list_blocked": 410}, step{"code": "US", "count": 2410, "list_blocked": 1650, "removed": 12}, step{"code": "NL", "count": 310, "list_blocked": 0}, step{"code": "RU", "count": 0, "list_blocked": 90}}
	w.knowsCountries("off", list{}, split...)
	w.geo["resolve_blocked"] = false
	w.answer("dns", step{"/api/countries": step{"countries": split, "unknown": 123, "unknown_blocked": 55}})
	p := w.open("/apps/dns/countries", "dns.countries")
	p.shows("Durchgelassen", "Geblockt", "Deutschland", "Vereinigte Staaten", "Niederlande", "Russland", "55 geblockt ohne bekanntes Land", "Länder geblockter Domains ermitteln",
		"Es wird keine Verbindung zu diesen Servern aufgebaut.", "Länderfilter (optional)")
	p.has("data-col-list-blocked")
	p.lacks("data-col-filter", "für den Länderfilter auswählen")
	p.call("toggleFilter").has("für den Länderfilter auswählen")
	p.shows("Ausgewählte Länder blockieren", "Ausgewählt: 0 Länder (Filter aus)")
	p.set("onlyBlocked", true).shows("Russland")
	p.hides("Niederlande ")

	p.send(step{"mode": "block", "resolveBlocked": true}).notice("success", "PK95 DNS ermittelt jetzt die Länder geblockter Domains.")
	same(t, w.apps.last("dns PUT /api/geo"), step{"mode": "off", "countries": list{}, "resolve_blocked": true}) // the filter as it is stored
	p.send(step{"selected": list{"RU"}}, call("save")).has("data-col-filter")
	same(t, w.apps.last("dns PUT /api/geo"), step{"mode": "block", "countries": list{"RU"}, "resolve_blocked": true})
	w.answer("dns", step{"PUT /api/geo": 500})
	p.set("resolveBlocked", false).want("resolveBlocked", true)

	w.knowsCountries("off", list{})
	p = w.open("/apps/dns/countries", "dns.countries")
	p.lacks("data-resolve-blocked")
	p.call("toggleFilter").call("save")
	same(t, w.apps.last("dns PUT /api/geo"), step{"mode": "off", "countries": list{}})
}

func TestDnsPagesNeedRecords(t *testing.T) {
	b := withPages(t, "dns", "1.0.3", step{}, "overview Übersicht", "records DNS-Einträge")
	for _, path := range []string{"overview", "records", "countries"} {
		if res, _ := b.get("/apps/dns/" + path); res.StatusCode != 404 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	b.open("/apps/dns", "app").shows("Seiten der App nicht verfügbar", "Das Core-Modul braucht PK95 DNS ab Version 1.1.0, installiert ist 1.0.3. PK95 DNS aktualisieren.")
}
