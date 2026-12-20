package demo

import (
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pk95core/internal/format"
)

// dns is the sample of PK95 DNS (version 1.4.0) of the Muster GmbH: a network-wide filter for about 35
// employees in 192.168.10.0/24, a local zone muster.internal, records Core made for the deployed apps, the
// AD realm forwarded to PK95 AD and a country filter.
//
// The statistics come from one function per hour (office hours on weekdays, quiet nights and weekends), so
// every range, total and chart agrees. The query log is endless: entry N has its own content and time.
type dns struct{}

const (
	dnsVersion = "1.4.0"
	dnsQuad9   = "https://dns.quad9.net/dns-query"
	dnsCloud   = "https://cloudflare-dns.com/dns-query"
	dnsADUp    = "127.0.0.1:5300"
	dnsPrinter = "192.168.10.40"

	// seconds since drucker-eg (down in PK95 Uptime) last asked
	dnsPrinterDown = 3*3600 + 14*60
)

func (dns) Manifest() M {
	return M{
		"id": "dns", "name": "PK95 DNS", "version": dnsVersion, "protocol": 1, "icon": "shield",
		"menu": L{
			M{"key": "overview", "label": "Übersicht", "icon": "home"},
			M{"key": "log", "label": "Abfragen", "icon": "list"},
			M{"key": "lists", "label": "Blocklisten", "icon": "shield"},
			M{"key": "rules", "label": "Eigene Regeln", "icon": "pencil"},
			M{"key": "records", "label": "DNS-Einträge", "icon": "link"},
			M{"key": "services", "label": "Dienste", "icon": "lock"},
			M{"key": "countries", "label": "Länder", "icon": "globe"},
			M{"key": "clients", "label": "Clients", "icon": "user"},
			M{"key": "settings", "label": "Einstellungen", "icon": "cog"},
		},
		"capabilities": L{"events", "backup"},
		"events":       L{"upstream.down", "upstream.up", "lists.update_failed", "dns.listen_failed", "dns.listen_ok"},
	}
}

func (d dns) Get(r *Request) any {
	switch r.Path {
	case "/api/status":
		return d.status(r)
	case "/api/stats":
		return d.stats(r, dnsInt(dnsParam(r, "hours", "24")))
	case "/api/querylog":
		return d.querylog(r)
	case "/api/lists":
		return d.lists(r)
	case "/api/lists/catalog":
		return dnsCatalog
	case "/api/rules":
		return dnsRulesAnswer(dnsRules)
	case "/api/check":
		return d.check(r)
	case "/api/zones":
		return L{d.zone(r)}
	case "/api/records":
		return d.records(r)
	case "/api/services":
		return dnsServicesAnswer(dnsBlockedServices)
	case "/api/clients":
		return M{"clients": d.clients(r), "recent": d.recent(r)}
	case "/api/settings":
		return dnsSettings()
	case "/api/geo":
		return dnsGeo(r)
	case "/api/countries":
		return d.countries(r, dnsInt(dnsParam(r, "hours", "24")))
	}
	return nil
}

var (
	dnsRefresh = regexp.MustCompile(`^/api/lists(/\d+)?/refresh$`)
	dnsItem    = regexp.MustCompile(`^/api/(lists|records|zones|clients)/(\d+)$`)
)

func (d dns) Write(r *Request) any {
	if r.Method == http.MethodDelete {
		return noContent
	}
	if dnsRefresh.MatchString(r.Path) {
		return Answer{Status: http.StatusAccepted, Body: M{"ok": true}}
	}
	body := r.Body
	if m := dnsItem.FindStringSubmatch(r.Path); m != nil && r.Method == http.MethodPut {
		id, _ := strconv.Atoi(m[2])
		switch m[1] {
		case "lists":
			return dnsListRow(r, id, body)
		case "records":
			return dnsUnion(M{"id": id, "zone_id": dnsZoneOf(dnsText(body["name"]))}, body, M{"created_at": dnsMS(r, 86400*30)})
		case "zones":
			return dnsUnion(M{"id": id}, body, M{"serial": dnsSerial(r, 0), "created_at": dnsMS(r, 86400*60), "record_count": 14})
		}
		return dnsUnion(M{"id": id}, body, M{"created_at": dnsMS(r, 86400*30)})
	}
	switch r.Method + " " + r.Path {
	case "POST /api/protection":
		if dnsTruthy(body["enabled"]) {
			return M{"enabled": true, "paused_until": 0}
		}
		var until int64
		if minutes := dnsInt(body["minutes"]); minutes > 0 {
			until = dnsMS(r, -60*minutes)
		}
		return M{"enabled": false, "paused_until": until}
	case "PUT /api/rules":
		return dnsRulesAnswer(dnsText(body["text"]))
	case "POST /api/rules/quick":
		return dnsRulesAnswer(dnsQuick(dnsText(body["domain"]), dnsText(body["action"])))
	case "POST /api/lists":
		enabled := true
		if v, ok := body["enabled"]; ok && v != nil {
			enabled = dnsTruthy(v)
		}
		return created(dnsUnion(M{"id": 7}, body, M{"rule_count": 0, "updated_at": 0, "last_error": "", "updating": enabled}))
	case "POST /api/records":
		return created(dnsUnion(M{"id": 140, "zone_id": dnsZoneOf(dnsText(body["name"]))}, body, M{"created_at": dnsMS(r, 0)}))
	case "POST /api/zones":
		return created(dnsUnion(M{"id": 2}, body, M{"serial": dnsSerial(r, 0), "created_at": dnsMS(r, 0), "record_count": 0}))
	case "PUT /api/services":
		return dnsServicesAnswer(dnsValues(body["blocked"]))
	case "POST /api/clients":
		return created(dnsUnion(M{"id": 4}, body, M{"created_at": dnsMS(r, 0)}))
	case "PUT /api/settings":
		settings := dnsSettings()
		maps.Copy(settings, body)
		return settings
	case "PUT /api/geo":
		geo := dnsGeo(r)
		for _, key := range []string{"mode", "countries", "resolve_blocked"} {
			if v, ok := body[key]; ok {
				geo[key] = v
			}
		}
		return geo
	case "POST /api/upstreams/test":
		results := L{}
		for _, u := range dnsValues(body["upstreams"]) {
			ms := dnsRound(newRandom("dns.test."+dnsText(u)).Float(7, 24), 1)
			results = append(results, M{"upstream": dnsText(u), "ok": true, "ms": ms, "error": ""})
		}
		return M{"results": results}
	}
	return M{"ok": true}
}

// ---- status and settings -----------------------------------------------------------------------

func (d dns) status(r *Request) M {
	var lists, listRules int
	for _, l := range dnsLists {
		if l.enabled {
			lists++
			listRules += l.rules
		}
	}
	var records, rewrites int
	for _, rec := range dnsAllRecords(r) {
		if rec["enabled"] == true {
			records++
			if slices.Contains([]string{"A", "AAAA", "CNAME"}, rec["type"].(string)) {
				rewrites++
			}
		}
	}
	q, b, c := d.sums(r, 168)
	cached := int(math.Round(float64(c) * 1.31))
	forwarded := int(math.Round(float64(q-b-c) * 1.31))
	share := func(f float64) int { return int(math.Round(float64(forwarded) * f)) }
	return M{
		"version": dnsVersion, "core_mode": true, "started_at": dnsMS(r, 9*86400+4*3600+1260),
		"dns":        M{"listen": "0.0.0.0:53", "udp": true, "tcp": true, "error": ""},
		"protection": M{"enabled": true, "paused_until": 0},
		"rules": M{"lists": lists, "list_rules": listRules, "custom_rules": dnsRulesAnswer(dnsRules)["rule_count"],
			"rewrites": rewrites, "zones": 1, "records": records, "services": len(dnsBlockedServices)},
		"cache": M{"enabled": true, "entries": 6824, "hits": cached, "misses": forwarded},
		"upstreams": L{
			M{"address": dnsQuad9, "ok": true, "avg_ms": 15.6, "queries": share(0.58), "failures": 3, "last_error": ""},
			M{"address": dnsCloud, "ok": true, "avg_ms": 11.9, "queries": share(0.42), "failures": 1, "last_error": ""},
		},
	}
}

func dnsGeo(r *Request) M {
	return M{"mode": "block", "countries": dnsGeoBlocked, "resolve_blocked": true, "available": true,
		"db_date": r.Now.Format("2006-01") + "-01", "attribution": "IP-Geolocation by DB-IP (https://db-ip.com)"}
}

func dnsSettings() M {
	safesearch := func(enabled bool) M {
		return M{"enabled": enabled, "google": true, "bing": true, "duckduckgo": true, "youtube": true, "yandex": true, "pixabay": true}
	}
	return M{
		"upstreams":           L{dnsQuad9, dnsCloud},
		"fallback":            L{"https://9.9.9.9/dns-query", "https://1.1.1.1/dns-query"},
		"bootstrap":           L{"9.9.9.9", "1.1.1.1"},
		"encrypted_only":      true,
		"upstream_mode":       "load_balance",
		"upstream_timeout_ms": 4000,
		"conditional": L{
			M{"domain": "ad.muster.example", "upstream": dnsADUp},
			M{"domain": "fritz.box", "upstream": "192.168.10.1"},
		},
		"private_ptr": true, "private_upstreams": L{"192.168.10.1"},
		"cache_enabled": true, "cache_size": 20000, "cache_min_ttl": 60, "cache_max_ttl": 86400,
		"blocking_mode": "null_ip", "blocking_ipv4": "", "blocking_ipv6": "", "blocked_ttl": 10,
		"ratelimit": 100, "refuse_any": true, "dnssec": true, "disable_ipv6": false,
		"allowed_clients":    L{"192.168.10.0/24", "2001:db8:4711::/48", "127.0.0.0/8", "::1/128", "fe80::/10"},
		"disallowed_clients": L{},
		"querylog_enabled":   true, "querylog_hours": 168, "anonymize_ip": false,
		"stats_days":         30,
		"lists_update_hours": 24,
		"safesearch":         safesearch(false),
	}
}

// ---- helpers -------------------------------------------------------------------------------------

// dnsMS is the time that many seconds before now (negative: after), in milliseconds since 1970.
func dnsMS(r *Request, secondsAgo int) int64 { return r.Now.UnixMilli() - int64(secondsAgo)*1000 }

// dnsParam is a query value, def when the key is missing.
func dnsParam(r *Request, key, def string) string {
	if v := r.Query[key]; len(v) > 0 {
		return v[len(v)-1]
	}
	return def
}

// dnsUnion is the first value of every key; earlier parts win.
func dnsUnion(parts ...M) M {
	out := M{}
	for _, p := range parts {
		for k, v := range p {
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	return out
}

// dnsRound rounds half away from zero to that many digits.
func dnsRound(x float64, digits int) float64 {
	f := math.Pow10(digits)
	return math.Round(x*f) / f
}

var dnsNumber = regexp.MustCompile(`^[ \t\n\r\v\f]*([+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?)`)

// dnsInt is a request value as a whole number: the number a text starts with, else 0.
func dnsInt(v any) int {
	switch v := v.(type) {
	case string:
		if m := dnsNumber.FindStringSubmatch(v); m != nil {
			f, _ := strconv.ParseFloat(m[1], 64)
			return int(f)
		}
	case float64:
		return int(v)
	case bool:
		if v {
			return 1
		}
	case L:
		return min(len(v), 1)
	case M:
		return min(len(v), 1)
	}
	return 0
}

// dnsText is a request value as text, "" when missing.
func dnsText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1e15 {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'g', 14, 64)
	case bool:
		if v {
			return "1"
		}
	case L, M:
		return "Array"
	}
	return ""
}

// dnsTruthy is whether a request value counts as set: not empty, not 0, not "0".
func dnsTruthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0"
	case L:
		return len(v) > 0
	case M:
		return len(v) > 0
	}
	return true
}

// dnsValues is a request value as a list: a list as it is, an object by its values, else the one value.
func dnsValues(v any) L {
	switch v := v.(type) {
	case nil:
		return L{}
	case L:
		return v
	case M:
		out := L{}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = append(out, v[k])
		}
		return out
	}
	return L{v}
}

// dnsLower and dnsUpper change ASCII letters only.
func dnsLower(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'A' && c <= 'Z' {
			return c + 'a' - 'A'
		}
		return c
	}, s)
}

func dnsUpper(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' {
			return c - 'a' + 'A'
		}
		return c
	}, s)
}

// dnsTrim cuts the characters around a text that count as blank.
func dnsTrim(s string) string { return strings.Trim(s, " \t\n\r\x00\x0b") }

// dnsLocal is a time in the display zone.
func dnsLocal(ms int64) time.Time { return time.UnixMilli(ms).In(format.Zone) }

// dnsWeekdayOf is the day of the week, Monday 1 to Sunday 7.
func dnsWeekdayOf(t time.Time) int { return (int(t.Weekday())+6)%7 + 1 }
