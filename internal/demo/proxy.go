package demo

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"maps"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pk95core/internal/format"
)

// proxy is PK95 Proxy in the demo: the reverse proxy of Muster GmbH with its hosts, access log, statistics,
// page views, web firewall, bans, certificates and streams. Its traffic comes from one request generator
// (proxy_traffic.go): the access log draws it minute by minute, the statistics take their shares from a
// fixed sample of it and their volume from the same counts per minute.
type proxy struct{}

// proxyVersion is the newest PK95 Proxy the module fully supports (web firewall with central settings: 1.9.0+).
const proxyVersion = "1.10.2"

const proxyDay = 86_400_000 // ms

func (proxy) Manifest() M {
	menu := L{}
	for _, m := range [][3]string{{"overview", "Übersicht", "home"}, {"log", "Zugriffe", "list"}, {"hosts", "Hosts", "globe"}, {"views", "Aufrufe", "eye"},
		{"health", "Erreichbarkeit", "signal"}, {"streams", "Streams", "arrow-right"}, {"access-lists", "Zugriffslisten", "lock"},
		{"certificates", "Zertifikate", "key"}, {"security", "Sicherheit", "shield"}, {"waf", "Web-Firewall", "fire"},
		{"error-pages", "Fehlerseiten", "warn"}, {"updates", "Wartung", "refresh"}, {"settings", "Einstellungen", "cog"}} {
		menu = append(menu, M{"key": m[0], "label": m[1], "icon": m[2]})
	}
	return M{"id": "proxy", "name": "PK95 Proxy", "version": proxyVersion, "protocol": 1, "icon": "globe", "menu": menu,
		"capabilities": L{"events", "backup"},
		"events": L{"host.down", "host.up", "certificate.issued", "vulnerability.found", "update.done", "update.failed",
			"proxy.waf.spike", "proxy.waf.mode_changed", "proxy.waf.rules_failed", "proxy.waf.rules_updated", "proxy.waf.central_changed"}}
}

var (
	proxyHostID     = regexp.MustCompile(`^/api/hosts/(\d+)$`)
	proxyHostWaf    = regexp.MustCompile(`^/api/hosts/(\d+)/waf$`)
	proxyHostExcept = regexp.MustCompile(`^/api/hosts/(\d+)/waf/exceptions$`)
	proxyPemPath    = regexp.MustCompile(`^/api/acme-certs/(\d+)/(fullchain|privkey)\.pem$`)
	proxyPreview    = regexp.MustCompile(`^/api/error-pages/preview/([a-z_]+)$`)
)

func (proxy) Get(r *Request) any {
	q, now := newProxyQuery(r), r.Now.UnixMilli()
	t := newProxyTraffic(now)
	switch p := r.Path; p {
	case "/api/stats":
		return t.stats(q)
	case "/api/requests":
		return t.requests(q)
	case "/api/requests/clients":
		return t.clients(q)
	case "/api/hosts":
		list := L{}
		for _, h := range proxyHosts {
			list = append(list, h.json(now))
		}
		return list
	case "/api/hosts/checks":
		return proxyChecks(r)
	case "/api/hosts/daily":
		return t.daily(q)
	case "/api/hosts/visitors":
		return t.visitors(q)
	case "/api/health":
		return proxyHealth(now)
	case "/api/streams":
		return proxyStreams(now)
	case "/api/access-lists":
		return proxyAccessLists
	case "/api/certificates":
		return proxyCertificates(r)
	case "/api/acme-certs":
		return proxyAcmeCerts(r)
	case "/api/error-pages":
		return M{"defaults": proxyErrorDefaults, "config": proxyErrorConfig()}
	case "/api/settings":
		return M{"acme_email": "it@muster.example", "retention_days": 30, "trusted_proxies": L{}, "default_action": "404", "default_html": "", "default_redirect": ""}
	case "/api/status":
		return M{"caddy_ok": true, "geoip": true, "rows": 1_684_213 + r.Now.Unix()/60%997, "oldest_ts": now - 30*proxyDay, "db_bytes": 412_336_128}
	case "/api/updates":
		return proxyUpdates(now)
	case "/api/security":
		return proxySecurity(now)
	case "/api/blocklists":
		return proxyBlocklists(now)
	case "/api/waf/status":
		return t.wafStatus()
	case "/api/waf/stats":
		return t.wafStats(q)
	case "/api/waf/events":
		return t.wafEvents(q)
	case "/api/waf/profiles":
		return proxyWafProfiles
	case "/api/waf/groups":
		return proxyWafGroups
	case "/api/waf/settings":
		return proxyWafSettings(now)
	default:
		if m := proxyPemPath.FindStringSubmatch(p); m != nil {
			return proxyPem(proxyInt(m[1]), m[2])
		}
		if m := proxyPreview.FindStringSubmatch(p); m != nil {
			return proxyErrorPreview(m[1])
		}
		if m := proxyHostWaf.FindStringSubmatch(p); m != nil {
			if h, ok := proxyHostByID(proxyInt(m[1])); ok {
				return h.waf(now)
			}
		}
	}
	return nil
}

func (proxy) Write(r *Request) any {
	now, body, path := r.Now.UnixMilli(), r.Body, r.Path
	if body == nil {
		body = M{}
	}
	hostNo, onHost := proxyHostNumber(proxyHostID, path)
	wafNo, onWaf := proxyHostNumber(proxyHostWaf, path)
	_, onException := proxyHostNumber(proxyHostExcept, path)
	post, put := r.Method == http.MethodPost, r.Method == http.MethodPut
	switch {
	case r.Method == http.MethodDelete:
		return noContent
	case post && path == "/api/hosts":
		return created(proxyBeside(M{"id": 12, "created_at": now, "updated_at": now}, body))
	case put && onHost:
		return proxyBeside(M{"id": hostNo, "created_at": now, "updated_at": now}, body)
	case put && onWaf:
		var waf M
		if h, ok := proxyHostByID(wafNo); ok {
			waf = h.waf(now)
		}
		return proxyReplace(waf, body)
	case post && onException:
		return created(proxyException(90, body, now))
	case post && path == "/api/waf/settings/exceptions":
		return created(proxyException(9, body, now))
	case put && path == "/api/waf/settings":
		central := proxyReplace(proxyCentral(), proxyArray(body["central"]))
		return proxyReplace(proxyReplace(proxyWafSettings(now), body), M{"central": central})
	case put && (path == "/api/security/guard" || path == "/api/error-pages" || path == "/api/settings"):
		return body
	case post && path == "/api/security/guard/scan":
		return M{"added": 1, "matches": L{M{"ip": "203.0.113.119", "country": "UA", "reason": "scan", "detail": "/.git/config", "host": "wiki.muster.example"}}}
	case post && path == "/api/security/bans":
		return M{"ip": proxyText(body["ip"]), "ok": true}
	case post && path == "/api/blocklists":
		return created(M{"id": "custom-3f9a1c0d2b7e4a51", "name": proxyText(body["name"]), "url": proxyText(body["url"])})
	case post && path == "/api/acme-certs":
		return created(M{"id": 3, "domain": proxyText(body["domain"]), "note": proxyText(body["note"]), "created_at": now})
	case post && path == "/api/certificates":
		name := "Eigenes Zertifikat"
		if proxyTruthy(body["name"]) {
			name = proxyText(body["name"])
		}
		return created(M{"id": "c2", "name": name})
	case post && (path == "/api/streams" || path == "/api/access-lists"):
		return created(proxyBeside(M{"id": 9}, body))
	case post && path == "/api/updates/request":
		return Answer{Status: http.StatusAccepted, Body: M{"ok": true}}
	}
	return M{"ok": true}
}

// proxyHostNumber is the number a path names, if it matches re.
func proxyHostNumber(re *regexp.Regexp, path string) (int, bool) {
	m := re.FindStringSubmatch(path)
	if m == nil {
		return 0, false
	}
	return proxyInt(m[1]), true
}

// ---- hosts -------------------------------------------------------------------------------------

// proxyHost is a host of the proxy. Ids 1 to 6 are fixed: the automation of Core links to them.
type proxyHost struct {
	id                     int
	domains                []string
	kind, scheme, upstream string
	port                   int
	mode                   string // of the web firewall
	inherit                bool   // the web firewall takes the central settings
	extra                  M      // what differs from the defaults
	created                int    // days ago
	certDays               int    // days until the certificate is renewed
	latency                int    // ms
}

var proxyHosts = []proxyHost{
	{1, []string{"nextcloud.muster.example"}, "proxy", "https", "192.168.10.51", 443, "block", true, M{"skip_verify": true, "notes": "Automatisch: Nextcloud (nextcloud)", "security_headers": "strict"},
		58, 89, 38},
	{2, []string{"vault.muster.example"}, "proxy", "http", "192.168.10.52", 80, "block", true, M{"notes": "Automatisch: Vaultwarden (vaultwarden)", "security_headers": "strict", "tls_min": "1.3"},
		57, 64, 6},
	{3, []string{"git.muster.example"}, "proxy", "http", "192.168.10.53", 3000, "detect", false, M{"notes": "Automatisch: Gitea (gitea)"},
		41, 47, 14},
	{4, []string{"wiki.muster.example"}, "proxy", "http", "192.168.10.54", 80, "block", true, M{"notes": "Automatisch: BookStack (bookstack)"},
		40, 8, 22},
	{5, []string{"paperless.muster.example"}, "proxy", "http", "192.168.10.55", 8000, "detect", true, M{"notes": "Automatisch: Paperless-ngx (paperless)", "access_list_id": 3},
		1, 89, 31},
	{6, []string{"status.muster.example"}, "proxy", "http", "192.168.10.5", 3002, "block", true, M{"notes": "Statusseiten von PK95 Uptime"},
		55, 71, 4},
	{7, []string{"home.muster.example"}, "proxy", "http", "192.168.10.60", 8123, "detect", true, M{"notes": "Home Assistant (Haustechnik)", "upstream_host_header": true},
		33, 53, 11},
	{8, []string{"cloud.muster.example"}, "redirect", "http", "", 0, "off", true, M{"redirect_url": "https://nextcloud.muster.example", "redirect_code": 301, "notes": "Alte Adresse aus dem Briefkopf"},
		58, 76, 0},
	{9, []string{"nas.muster.example"}, "proxy", "https", "192.168.10.20", 5001, "off", true, M{"skip_verify": true, "access_list_id": 1, "notes": "Synology DSM, nur im Büro und per VPN"},
		50, 38, 19},
	{10, []string{"shop.muster.example"}, "dead", "http", "", 0, "off", true, M{"notes": "Domain reserviert, noch kein Shop"},
		21, 69, 0},
	{11, []string{"crm.muster.example"}, "proxy", "http", "192.168.10.56", 80, "detect", true, M{"enabled": false, "access_list_id": 2, "notes": "Testinstallation, noch nicht freigegeben"},
		6, 84, 0},
}

func proxyHostByID(id int) (proxyHost, bool) {
	if id < 1 || id > len(proxyHosts) {
		return proxyHost{}, false
	}
	return proxyHosts[id-1], true
}

func (h proxyHost) enabled() bool { return h.extra["enabled"] != false }

func (h proxyHost) wafMode() string {
	if h.kind == "proxy" {
		return h.mode
	}
	return "off"
}

// json is the host as GET /api/hosts sends it, with the read-only fields of the web firewall.
func (h proxyHost) json(now int64) M {
	created := now - int64(h.created)*proxyDay - int64(h.id)*3_600_000
	m := M{"id": h.id, "access_list_id": 0, "tls_min": "1.2", "tls_bsi": false, "allow_http": false, "block_exploits": true,
		"maintenance": false, "maintenance_bypass": false, "maintenance_text": "", "kind": h.kind, "redirect_url": "",
		"redirect_code": 302, "redirect_keep_path": true, "status_title": "", "status_hosts": L{}, "domains": h.domains,
		"scheme": h.scheme, "upstream_host": h.upstream, "upstream_port": h.port, "skip_verify": false, "upstream_host_header": false,
		"hsts": h.kind == "proxy", "security_headers": "basic", "enabled": true, "notes": "", "created_at": created,
		"updated_at": created + int64(h.id%3)*proxyDay}
	maps.Copy(m, h.extra)
	m["waf_mode"], m["waf_inherit"] = h.wafMode(), h.inherit
	return m
}

// proxyDomainHost is the host that has a domain.
func proxyDomainHost(domain string) (proxyHost, bool) {
	for _, h := range proxyHosts {
		for _, d := range h.domains {
			if d == domain {
				return h, true
			}
		}
	}
	return proxyHost{}, false
}

// certExpiry is when the certificate ends in unix seconds: Caddy renews 30 days before, spread so that
// the certificates do not all look alike.
func (h proxyHost) certExpiry(r *Request) int64 {
	return r.agoUnix(-h.certDays*86400 - 3600*(h.id+2))
}

func proxyChecks(r *Request) L {
	list := L{}
	for _, h := range proxyHosts {
		domains := L{}
		for _, d := range h.domains {
			domains = append(domains, M{"domain": d, "status": "ok", "issuer": "Let's Encrypt", "not_after": h.certExpiry(r)})
		}
		list = append(list, M{"host_id": h.id, "upstream_known": h.kind == "proxy" && h.enabled(), "upstream_up": true, "domains": domains})
	}
	return list
}

var proxyAccessLists = L{
	M{"id": 1, "name": "Intern", "title": "", "mode": "any", "allow": L{"192.168.10.0/24", "10.8.0.0/24"}, "deny": L{},
		"session_hours": 12, "users": L{}, "is_internal": true, "used_by": L{"nas.muster.example"}},
	M{"id": 2, "name": "IT-Admins", "title": "Muster GmbH – IT-Zugang", "mode": "any", "allow": L{"192.168.10.0/24"}, "deny": L{},
		"session_hours": 12, "users": L{M{"username": "t.becker"}, M{"username": "d.koch"}}, "is_internal": false, "used_by": L{"crm.muster.example"}},
	M{"id": 3, "name": "Buchhaltung", "title": "Paperless – Anmeldung Buchhaltung", "mode": "any", "allow": L{"192.168.10.0/24", "10.8.0.0/24"},
		"deny": L{"203.0.113.77"}, "session_hours": 168, "users": L{M{"username": "a.schmidt"}, M{"username": "l.fischer"}, M{"username": "j.schaefer"}},
		"is_internal": false, "used_by": L{"paperless.muster.example"}},
}

// ---- streams -----------------------------------------------------------------------------------

func proxyStreams(now int64) M {
	streams := L{
		M{"id": 1, "name": "Gitea SSH", "protocol": "tcp", "listen_port": 2222, "target_host": "192.168.10.53", "target_port": 22,
			"access_mode": "public", "ip_allow": L{}, "enabled": true, "notes": "git clone und push über SSH",
			"status": M{"active": 1, "total": 412, "denied": 0, "bytes_in": 38_400_000, "bytes_out": 912_000_000}},
		M{"id": 2, "name": "Nextcloud Talk (TURN)", "protocol": "both", "listen_port": 3478, "target_host": "192.168.10.51", "target_port": 3478,
			"access_mode": "public", "ip_allow": L{}, "enabled": true, "notes": "Videokonferenzen mit Kunden",
			"status": M{"active": 2, "total": 186, "denied": 0, "bytes_in": 2_810_000_000, "bytes_out": 3_040_000_000}},
		M{"id": 3, "name": "Fernwartung Buchhaltung", "protocol": "tcp", "listen_port": 3390, "target_host": "192.168.10.111", "target_port": 3389,
			"access_mode": "custom", "ip_allow": L{"192.0.2.77"}, "enabled": true, "notes": "Nur die feste IP des Steuerbüros",
			"status": M{"active": 0, "total": 9, "denied": 143, "bytes_in": 61_000_000, "bytes_out": 742_000_000}},
		M{"id": 4, "name": "Syslog NAS", "protocol": "udp", "listen_port": 5514, "target_host": "192.168.10.20", "target_port": 514,
			"access_mode": "internal", "ip_allow": L{}, "enabled": false, "notes": "Nur bei der Fehlersuche einschalten"},
	}
	r := newRandom("proxy-streams-" + strconv.FormatInt(now/600_000, 10))
	recent, ago := L{}, 40
	for range 22 {
		pick := r.Int(1, 10)
		id, name, proto := 3, "Fernwartung Buchhaltung", "tcp"
		switch {
		case pick <= 5:
			id, name = 1, "Gitea SSH"
		case pick <= 7:
			id, name, proto = 2, "Nextcloud Talk (TURN)", "udp"
		}
		denied := id == 3 && pick < 10
		var ip, country, reason string
		switch {
		case denied:
			reason = "nicht freigegeben"
			p := proxyOne(r, proxyScanners)
			ip, country = p.ip, p.country
		case id == 3:
			ip, country = "192.0.2.77", "DE"
		default:
			ip, country = proxyRemote[r.Int(0, 7)].ip, "DE"
		}
		seconds, in, out := 0, 0, 0
		if !denied {
			switch id {
			case 1:
				seconds = r.Int(2, 40)
			case 2:
				seconds = r.Int(600, 3900)
			default:
				seconds = r.Int(900, 5400)
			}
			in, out = r.Int(4000, 900_000), r.Int(9000, 4_000_000)
			if id != 1 {
				in, out = in*40, out*30
			}
		}
		recent = append(recent, M{"ts": now - int64(ago)*1000, "stream_id": id, "name": name, "protocol": proto, "ip": ip, "country": country,
			"bytes_in": in, "bytes_out": out, "seconds": seconds, "denied": reason})
		ago += r.Int(240, 2600)
	}
	return M{"service_ok": true, "streams": streams, "recent": recent}
}

// ---- certificates ------------------------------------------------------------------------------

func proxyCertificates(r *Request) M {
	hosts := L{}
	for _, h := range proxyHosts {
		for _, d := range h.domains {
			hosts = append(hosts, M{"host_id": h.id, "domain": d, "kind": h.kind, "enabled": h.enabled(), "status": "ok", "source": "auto",
				"issuer": "Let's Encrypt", "not_after": h.certExpiry(r)})
		}
	}
	return M{"hosts": hosts, "custom": L{
		M{"id": "c1", "name": "Firmen-CA intern", "domains": L{"*.intern.muster.example"}, "issuer": "Muster GmbH Root CA",
			"not_before": r.agoUnix(125 * 86400), "not_after": r.agoUnix(-240 * 86400), "fingerprint": "4F:1A:9C:2E:77:B0:5D:13",
			"trusted": false, "created_at": r.Now.UnixMilli() - 125*proxyDay},
	}}
}

// proxyAcmeDomains are the certificates that are issued for other systems, by id.
var proxyAcmeDomains = []struct{ domain, note string }{
	{"pve1.muster.example", "Proxmox-Knoten pve1 (Weboberfläche)"},
	{"pve2.muster.example", "Proxmox-Knoten pve2 (Weboberfläche)"},
}

func proxyAcmeCerts(r *Request) L {
	now, list := r.Now.UnixMilli(), L{}
	const age, left = 52, 74 // days since created, days to go
	for i, c := range proxyAcmeDomains {
		sum := sha256.Sum256([]byte(c.domain))
		list = append(list, M{"id": i + 1, "domain": c.domain, "note": c.note, "created_at": now - age*proxyDay, "path": "/var/lib/pk95proxy/acme-export/" + c.domain,
			"status": M{"not_before": r.agoUnix((90 - left) * 86400), "not_after": r.agoUnix(-left * 86400), "issuer": "Let's Encrypt",
				"fingerprint": strings.ToUpper(hex.EncodeToString(sum[:]))[:40], "updated_at": now - (90-left)*proxyDay}})
	}
	return list
}

func proxyPem(id int, file string) any {
	if id < 1 || id > len(proxyAcmeDomains) {
		return nil
	}
	kind := "CERTIFICATE"
	if file == "privkey" {
		kind = "PRIVATE KEY"
	}
	return File{Type: "application/x-pem-file", Content: []byte("-----BEGIN " + kind + "-----\nRGVtby1Nb2R1czoga2VpbiBlY2h0ZXMgWmVydGlmaWthdCwga2VpbiBlY2h0ZXIgU2NobMO8c3NlbC4=\n-----END " + kind + "-----\n")}
}

// ---- error pages, settings, maintenance ----------------------------------------------------------

type proxyErrorPage struct{ key, title, text string }

var proxyErrorDefaultList = []proxyErrorPage{
	{"unavailable", "Dienst gerade nicht verfügbar", "Dieser Dienst antwortet im Moment nicht. Die Seite versucht es automatisch weiter."},
	{"forbidden", "Kein Zugriff", "Du hast von hier aus keinen Zugriff auf diesen Dienst."},
	{"not_found", "Seite nicht gefunden", "Unter dieser Adresse gibt es nichts."},
	{"other", "Etwas ist schiefgelaufen", "Die Anfrage konnte nicht bearbeitet werden."},
	{"maintenance", "Wartungsarbeiten", "Dieser Dienst wird gerade gewartet und ist bald wieder da. Die Seite lädt sich automatisch neu."},
}

// proxyErrorOwn are the pages Muster GmbH has written itself.
var proxyErrorOwn = []proxyErrorPage{
	{"unavailable", "Dienst kurz nicht verfügbar", "Dieser Dienst der Muster GmbH antwortet gerade nicht. Die IT ist informiert, die Seite versucht es automatisch weiter."},
	{"forbidden", "Nur im Firmennetz", "Dieser Dienst ist nur im Büro oder über das VPN der Muster GmbH erreichbar. Fragen? it@muster.example"},
	{"maintenance", "Wartungsarbeiten", "Wir spielen gerade ein Update ein. In wenigen Minuten ist der Dienst wieder da."},
}

var proxyErrorDefaults = func() M {
	m := M{}
	for _, p := range proxyErrorDefaultList {
		m[p.key] = M{"title": p.title, "text": p.text}
	}
	return m
}()

func proxyErrorConfig() M {
	pages := M{}
	for _, p := range append(append([]proxyErrorPage{}, proxyErrorDefaultList...), proxyErrorOwn...) {
		pages[p.key] = M{"title": p.title, "text": p.text, "html": ""}
	}
	return M{"enabled": true, "pages": pages}
}

func proxyErrorPreview(key string) any {
	page, ok := proxyErrorConfig()["pages"].(M)[key].(M)
	if !ok {
		return nil
	}
	code := map[string]string{"unavailable": "502", "forbidden": "403", "not_found": "404", "other": "500", "maintenance": "503"}[key]
	label := "Fehler " + code
	if key == "maintenance" {
		label = "Wartung"
	}
	title, text := html.EscapeString(page["title"].(string)), html.EscapeString(page["text"].(string))
	return File{Type: "text/html; charset=utf-8", Content: []byte(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + title + `</title>` +
		`<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;font-family:system-ui,sans-serif;background:#f3f4f6;color:#111827}` +
		`main{max-width:30rem;padding:2.5rem;background:#fff;border-radius:1rem;box-shadow:0 1px 3px rgba(0,0,0,.1);text-align:center}` +
		`small{color:#6b7280;text-transform:uppercase;letter-spacing:.08em}h1{font-size:1.5rem;margin:.5rem 0 1rem}p{color:#4b5563;line-height:1.5}</style></head>` +
		`<body><main><small>` + label + `</small><h1>` + title + `</h1><p>` + text + `</p></main></body></html>`)}
}

// ---- maintenance -------------------------------------------------------------------------------

func proxyUpdates(now int64) M {
	// the geo database is renewed on the first of the month at 4:12
	month := time.Date(time.UnixMilli(now).In(format.Zone).Year(), time.UnixMilli(now).In(format.Zone).Month(), 1, 4, 12, 0, 0, format.Zone)
	if month.UnixMilli() >= now {
		month = month.AddDate(0, -1, 0)
	}
	geoip := month.UnixMilli()
	run := func(ago int64, action, trigger, log string) M {
		return M{"id": now - ago, "started": now - ago, "finished": now - ago + 41_000, "action": action, "trigger": trigger, "ok": true, "changes": L{}, "log": log}
	}
	module := func(path, version string) M { return M{"path": path, "version": version} }
	return M{
		"agent": M{
			"checked_at": now - 3*3_600_000 - 720_000, "debian": "13.2", "kernel": "6.17.2-1-pve", "running": "",
			"components": L{
				M{"name": "Caddy", "package": "caddy", "installed": "v2.11.4"},
				M{"name": "PK95 Proxy", "package": "pk95proxy", "installed": proxyVersion + " (go1.26.11)"},
				M{"name": "Coraza (WAF)", "package": "coraza", "installed": "v2.6.2"},
				M{"name": "OWASP CRS", "package": "crs", "installed": "4.25.0"},
			},
			"upgrades": L{},
			"runs": L{
				run(3*3_600_000+720_000, "check", "automatisch", "Komponenten geprüft\nCaddy v2.11.4, Coraza v2.6.2, CRS 4.25.0"),
				run(2*proxyDay+5_400_000, "firewall", "automatisch", "Ländersperre neu geladen: 4 Länder, 9.843 Netzbereiche"),
				run(now-geoip, "geoip", "automatisch", "Länder-Datenbank geladen (DB-IP Lite, "+time.UnixMilli(geoip).In(format.Zone).Format("01/2006")+")"),
				run(9*proxyDay+3_000_000, "check", "manuell", "Komponenten geprüft"),
			},
		},
		"queued":     false,
		"policy":     M{"os": "off", "caddy": false, "panel": false},
		"go_version": "go1.26.12",
		"modules": L{
			module("github.com/caddyserver/caddy/v2", "v2.11.4"), module("github.com/corazawaf/coraza/v3", "v3.8.1"),
			module("github.com/oschwald/maxminddb-golang/v2", "v2.1.0"), module("golang.org/x/crypto", "v0.59.0"),
			module("golang.org/x/net", "v0.47.0"), module("golang.org/x/sys", "v0.38.0"),
			module("modernc.org/sqlite", "v1.40.1"), module("github.com/google/nftables", "v0.3.0"),
		},
		"caddy_go_version": "go1.26.12",
		"caddy_modules": L{
			module("github.com/caddyserver/caddy/v2", "v2.11.9"), module("github.com/klauspost/compress", "v1.20.5"),
			module("go.opentelemetry.io/otel", "v1.48.0"),
		},
		"vulns":      M{"checked_at": now - 5*3_600_000 - 1_260_000, "caddy_checked": true, "vulns": L{}},
		"geoip_date": geoip,
		"core_mode":  true,
	}
}

// ---- reading what the apps get as text ------------------------------------------------------------

// proxyQuery are the parameters of a request as PK95 Proxy reads them: "k[]" is "k", and a key that is
// given twice has no single value.
type proxyQuery map[string][]string

func newProxyQuery(r *Request) proxyQuery {
	q := proxyQuery{}
	for k, v := range r.Query {
		k = strings.TrimSuffix(k, "[]")
		q[k] = append(q[k], v...)
	}
	return q
}

// get is the value of a key, "" when it is missing or given more than once.
func (q proxyQuery) get(key string) string {
	if v := q[key]; len(v) == 1 {
		return v[0]
	}
	return ""
}

// excluded are the clients the statistics hide.
func (q proxyQuery) excluded() []string {
	var out []string
	for _, c := range q["exclude_client"] {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func (q proxyQuery) hideBots() bool { return q.get("hide_bots") == "1" || q.get("hide_bots") == "true" }

var proxyNumber = regexp.MustCompile(`^[ \t\n\r\v\f]*[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?`)

// proxyInt reads the number a text starts with, 0 without one; too large ones are cut off.
func proxyInt(s string) int {
	num := strings.TrimLeft(proxyNumber.FindString(s), " \t\n\r\v\f")
	if n, err := strconv.ParseInt(num, 10, 64); err == nil {
		return int(n)
	}
	f, _ := strconv.ParseFloat(num, 64)
	switch {
	case math.IsNaN(f) || num == "":
		return 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int(f)
}

// proxyIsNumber says whether a text is a number, with spaces around it.
func proxyIsNumber(s string) bool {
	return proxyNumber.MatchString(s) && strings.Trim(s[len(proxyNumber.FindString(s)):], " \t\n\r\v\f") == ""
}

// proxyText is a value of a body as text.
func proxyText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1<<63 {
			return strconv.FormatInt(int64(v), 10)
		}
		return proxyFloatText(v)
	case bool:
		if v {
			return "1"
		}
	case M, L:
		return "Array"
	}
	return ""
}

// proxyFloatText writes a fraction with 14 significant digits, with an exponent from 1e15 and below 1e-4.
func proxyFloatText(v float64) string {
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(v, 'e', 13, 64), "e")
	e, _ := strconv.Atoi(exponent)
	if e >= -4 && e < 15 {
		rounded, _ := strconv.ParseFloat(mantissa+"e"+exponent, 64)
		return strconv.FormatFloat(rounded, 'f', -1, 64)
	}
	if mantissa = strings.TrimRight(mantissa, "0"); strings.HasSuffix(mantissa, ".") {
		mantissa += "0"
	}
	return mantissa + "E" + map[bool]string{true: "-", false: "+"}[e < 0] + strconv.Itoa(max(e, -e))
}

// proxyValueInt is a value of a body as a whole number.
func proxyValueInt(v any) int {
	switch v := v.(type) {
	case string:
		return proxyInt(v)
	case float64:
		return int(v)
	case bool:
		if v {
			return 1
		}
	case M:
		return min(len(v), 1)
	case L:
		return min(len(v), 1)
	}
	return 0
}

// proxyTruthy says whether a value of a body counts as filled.
func proxyTruthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case string:
		return v != "" && v != "0"
	case float64:
		return v != 0
	case bool:
		return v
	case M:
		return len(v) > 0
	case L:
		return len(v) > 0
	}
	return true
}

// proxyArray is a value as an object: a list has its positions as keys, any other value one key "0".
func proxyArray(v any) M {
	switch v := v.(type) {
	case nil:
		return M{}
	case M:
		return v
	case L:
		m := M{}
		for i, item := range v {
			m[strconv.Itoa(i)] = item
		}
		return m
	}
	return M{"0": v}
}

// proxyBeside is base with what a body adds; what base has already stays.
func proxyBeside(base, body M) M {
	out := maps.Clone(body)
	maps.Copy(out, base)
	return out
}

// proxyReplace is base with the fields of changes put over it.
func proxyReplace(base, changes M) M {
	out := maps.Clone(base)
	if out == nil {
		out = M{}
	}
	maps.Copy(out, changes)
	return out
}

func proxyException(id int, body M, now int64) M {
	return M{"id": id, "rule_id": proxyValueInt(body["rule_id"]), "path_prefix": proxyText(body["path_prefix"]), "note": proxyText(body["note"]),
		"target": proxyText(body["target"]), "created_at": now}
}
