package demo

import (
	"bytes"
	"cmp"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// uptime is PK95 Uptime: the monitors of Muster GmbH (public apps, servers, network), their 24 h bars,
// incidents and the status pages. drucker-eg is down since a few minutes, paperless had an outage about
// 6 h ago, the certificate of wiki expires soon.
type uptime struct{}

const halfHour = 1_800_000 // ms

var (
	monitorPath   = regexp.MustCompile(`^/api/monitors/([\w-]+)(/incidents)?$`)
	monitorChange = regexp.MustCompile(`^/api/monitors/([\w-]+)(?:/(pause|resume|check-now))?$`)
	pausePath     = regexp.MustCompile(`^(/api/monitors/[\w-]+)/(pause|resume)$`)
	pagePath      = regexp.MustCompile(`^/api/status-pages/([\w-]+)$`)
)

func (uptime) Manifest() M {
	return M{
		"id": "uptime", "name": "PK95 Uptime", "version": "1.2.4", "protocol": 1, "icon": "signal",
		"menu": L{
			M{"key": "monitors", "label": "Monitore", "icon": "signal"},
			M{"key": "status-pages", "label": "Statusseiten", "icon": "globe"},
		},
		"capabilities": L{"events", "backup"},
		"events":       L{"monitor.down", "monitor.up", "certificate.expiring", "certificate.renewed"},
	}
}

func (uptime) Get(r *Request) any {
	now := int(r.Now.UnixMilli())
	switch r.Path {
	case "/api/monitors":
		list := L{}
		for _, m := range monitors() {
			s := m.summary(now)
			s["bars24h"] = m.bars(now)
			list = append(list, s)
		}
		return list
	case "/api/status-pages":
		return statusPages(r)
	case "/api/channels":
		return channels(r)
	}
	if match := monitorPath.FindStringSubmatch(r.Path); match != nil {
		m, ok := findMonitor(match[1])
		switch {
		case !ok:
			return nil
		case match[2] != "":
			list := m.incidents(now)
			return list[:min(max(1, asInt(param(r.Query, "limit"), 50)), len(list))]
		}
		return m.detail(now)
	}
	if match := pagePath.FindStringSubmatch(r.Path); match != nil {
		for _, p := range statusPages(r) {
			if p.ID == match[1] {
				return p
			}
		}
	}
	return nil
}

// Action: pausing and resuming change the status of the monitor.
func (uptime) Action(r *Request) (string, M) {
	if match := pausePath.FindStringSubmatch(r.Path); match != nil && r.Method == http.MethodPost {
		if match[2] == "pause" {
			return match[1], M{"status": "paused"}
		}
		return match[1], M{"status": "up"}
	}
	return "", nil
}

func (uptime) Write(r *Request) any {
	now := int(r.Now.UnixMilli())
	switch {
	case r.Method == http.MethodPost && r.Path == "/api/monitors":
		return newMonitor(r, now)
	case r.Method == http.MethodPost && r.Path == "/api/monitors/test":
		return M{"status": "up", "latencyMs": 42, "message": "Statuscode 200", "certExpiresAt": nil}
	case r.Method == http.MethodPost && r.Path == "/api/status-pages":
		slug := md5.Sum([]byte(asText(r.Body["slug"], "")))
		return created(withBody(r, "sp-"+hex.EncodeToString(slug[:])[:8], r.agoUnix(0)*1000))
	}
	if match := monitorChange.FindStringSubmatch(r.Path); match != nil {
		m, ok := findMonitor(match[1])
		switch {
		case r.Method == http.MethodDelete:
			return M{"ok": true}
		case !ok:
			return nil
		}
		detail := m.detail(now)
		if r.Method == http.MethodPut {
			for _, key := range []string{"name", "group", "intervalSeconds", "timeoutSeconds", "retries", "retryIntervalSeconds"} {
				if v, ok := r.Body[key]; ok {
					detail[key] = v
				}
			}
		}
		if match[2] == "pause" {
			detail["status"] = "paused"
		}
		return detail
	}
	if match := pagePath.FindStringSubmatch(r.Path); match != nil {
		if r.Method == http.MethodDelete {
			return M{"ok": true}
		}
		return withBody(r, match[1], r.agoUnix(40*86400)*1000)
	}
	return M{"ok": true}
}

// withBody is the body of the request as a status page with its id and creation time.
func withBody(r *Request, id string, createdAt int64) M {
	page := M{}
	maps.Copy(page, r.Body)
	page["id"], page["createdAt"] = id, createdAt
	return page
}

// newMonitor is the answer to a new monitor of Core's automation: still pending.
func newMonitor(r *Request, now int) Answer {
	config := M{}
	if c, ok := r.Body["config"].(M); ok {
		maps.Copy(config, c)
	}
	sum := md5.Sum([]byte(asText(r.Body["name"], "") + encodeForID(config)))
	if _, ok := config["type"]; !ok {
		config["type"] = "http"
	}
	m := monitor{
		id: "m-" + hex.EncodeToString(sum[:])[:8], name: asText(r.Body["name"], "Neuer Monitor"), group: asText(r.Body["group"], ""),
		config: config, interval: asInt(r.Body["intervalSeconds"], 60), latency: 40, up7d: 100, up30d: 100, up90d: 100,
	}
	detail := m.detail(now)
	maps.Copy(detail, M{"status": "pending", "lastCheckAt": nil, "lastLatencyMs": nil, "lastMessage": nil, "uptime24h": nil, "beats": L{}})
	return created(detail)
}

// encodeForID is the config as JSON in the form an id is made of: "/" and non-ASCII characters escaped.
func encodeForID(config M) string {
	if len(config) == 0 {
		return "[]"
	}
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(config)
	var out strings.Builder
	for _, c := range strings.TrimSuffix(raw.String(), "\n") {
		switch {
		case c == '/':
			out.WriteString(`\/`)
		case c < 0x80:
			out.WriteRune(c)
		default:
			for _, u := range utf16.Encode([]rune{c}) {
				fmt.Fprintf(&out, `\u%04x`, u)
			}
		}
	}
	return out.String()
}

// ---- monitors ----------------------------------------------------------------------------------

// period is a stretch of time in seconds ago, from → to; to is 0 while it goes on.
type period struct {
	from, to int
	cause    string
}

// lasted is an outage that began ago seconds ago and took d seconds.
func lasted(ago, d int, cause string) period { return period{ago, ago - d, cause} }

// monitor is a monitor with what drives its numbers.
type monitor struct {
	id, name, group    string
	config             M
	interval           int // seconds between two checks
	latency            int // usual latency in ms
	cert               int // seconds until the certificate expires, 0 = no certificate
	created            int // seconds ago
	warnSince          int // seconds ago the certificate warning began, 0 = none
	up7d, up30d, up90d float64
	down               []period // outages that are or were in the last 24 h
	older              []period // earlier outages
}

func httpCheck(host, path, accepted string) M {
	return M{"type": "http", "url": "https://" + host + path, "method": "GET", "acceptedStatus": accepted, "keyword": "",
		"keywordInverted": false, "followRedirects": true, "ignoreTlsErrors": false, "certWarnDays": 14}
}

func dnsCheck(host, expected, resolver string) M {
	return M{"type": "dns", "host": host, "recordType": "A", "expected": expected, "resolver": resolver}
}

// monitors are the sample monitors, in the order of the list.
func monitors() []monitor {
	const minute, hour, day = 60, 3600, 86400
	const badGateway = "Statuscode 502, erwartet 200-399"
	list := []monitor{
		// public apps (PK95 Proxy), created by Core's automation when the apps were rolled out
		{id: "nextcloud", name: "Nextcloud (nextcloud.muster.example)", group: "Apps", config: httpCheck("nextcloud.muster.example", "/", "200-399"),
			latency: 212, cert: 89*day - 14*hour, created: 45 * day, up7d: 99.95, up30d: 99.91, up90d: 99.94,
			older: []period{lasted(12*day+3*hour, 7*minute, "Statuscode 503, erwartet 200-399")}},
		{id: "vault", name: "Vaultwarden (vault.muster.example)", group: "Apps", config: httpCheck("vault.muster.example", "/alive", "200-399"),
			latency: 38, cert: 61 * day, created: 44 * day, up7d: 100, up30d: 100, up90d: 99.99},
		{id: "git", name: "Gitea (git.muster.example)", group: "Apps", config: httpCheck("git.muster.example", "/api/healthz", "200-399"),
			latency: 57, cert: 47 * day, created: 38 * day, up7d: 100, up30d: 99.98, up90d: 99.98,
			older: []period{lasted(23*day+2*hour, 3*minute, badGateway)}},
		{id: "wiki", name: "BookStack (wiki.muster.example)", group: "Apps", config: httpCheck("wiki.muster.example", "/status", "200-399"),
			latency: 94, cert: 8*day + 5*hour, created: 31 * day, up7d: 100, up30d: 99.99, up90d: 99.99, warnSince: 4*day + 2*hour},
		{id: "paperless", name: "Paperless-ngx (paperless.muster.example)", group: "Apps", config: httpCheck("paperless.muster.example", "/", "200-399"),
			latency: 148, cert: 88*day + 20*hour, created: 26 * hour, up7d: 99.72, up30d: 99.72, up90d: 99.72,
			down: []period{lasted(6*hour+4*minute, 4*minute, badGateway)}},
		{id: "status", name: "Statusseiten (status.muster.example)", group: "Apps", config: httpCheck("status.muster.example", "/api/public/status", "200-299"),
			latency: 29, cert: 72 * day, created: 52 * day, up7d: 100, up30d: 100, up90d: 99.99},

		// servers
		{id: "dc01", name: "srv-dc01 (LDAP)", group: "Server", config: M{"type": "tcp", "host": "192.168.10.10", "port": 389},
			latency: 1, created: 58 * day, up7d: 100, up30d: 100, up90d: 99.98},
		{id: "file01", name: "srv-file01 (SMB)", group: "Server", config: M{"type": "tcp", "host": "192.168.10.12", "port": 445},
			latency: 1, created: 58 * day, up7d: 100, up30d: 99.99, up90d: 99.97},
		{id: "nas01", name: "nas01", group: "Server", config: M{"type": "ping", "host": "192.168.10.20"},
			latency: 1, created: 58 * day, up7d: 99.97, up30d: 99.96, up90d: 99.95,
			down: []period{lasted(19*hour+7*minute, 3*minute, "Keine Antwort von 192.168.10.20")}},

		// network and devices
		{id: "router", name: "Router (FRITZ!Box)", group: "Netzwerk", config: M{"type": "ping", "host": "192.168.10.1"},
			latency: 1, created: 58 * day, up7d: 100, up30d: 100, up90d: 99.99},
		{id: "dns", name: "Interner DNS (192.168.10.5)", group: "Netzwerk", config: dnsCheck("nextcloud.muster.example", "192.168.10.5", "192.168.10.5"),
			latency: 3, created: 57 * day, up7d: 100, up30d: 100, up90d: 100},
		{id: "dyndns", name: "DynDNS home.muster.example", group: "Netzwerk", config: dnsCheck("home.muster.example", "198.51.100.24", "1.1.1.1"),
			latency: 14, created: 50 * day, interval: 300, up7d: 100, up30d: 99.93, up90d: 99.96},
		{id: "drucker-eg", name: "drucker-eg", group: "Netzwerk", config: M{"type": "ping", "host": "192.168.10.40"},
			latency: 2, created: 56 * day, up7d: 99.21, up30d: 98.87, up90d: 99.12,
			down: []period{{12 * minute, 0, "Keine Antwort von 192.168.10.40"}},
			older: []period{
				lasted(3*day+5*hour, 41*minute, "Keine Antwort von 192.168.10.40"),
				lasted(9*day+7*hour, 2*hour+15*minute, "Keine Antwort von 192.168.10.40"),
			}},
	}
	for i := range list {
		if list[i].interval == 0 {
			list[i].interval = 60
		}
	}
	return list
}

func findMonitor(id string) (monitor, bool) {
	list := monitors()
	i := slices.IndexFunc(list, func(m monitor) bool { return m.id == id })
	if i < 0 {
		return monitor{}, false
	}
	return list[i], true
}

func (m monitor) kind() string {
	t, _ := m.config["type"].(string)
	return t
}

// stateAt is "down" in a down period, "warn" with the certificate warning, else "up"; ago is in ms.
func (m monitor) stateAt(ago int) (status, cause string) {
	for _, d := range m.down {
		if ago <= d.from*1000 && ago >= d.to*1000 {
			return "down", d.cause
		}
	}
	if m.warnSince != 0 && ago <= m.warnSince*1000 {
		return "warn", ""
	}
	return "up", ""
}

func (m monitor) lastCheckAt(now int) int {
	return now - newRandom("uptime-last-"+m.id).Int(4, max(5, m.interval-5))*1000
}

func (m monitor) certExpiresAt(now int) any {
	if m.cert == 0 {
		return nil
	}
	return now + m.cert*1000
}

func (m monitor) message(status, cause string) string {
	if status == "down" {
		return cause
	}
	switch m.kind() {
	case "http":
		if status == "warn" && m.cert != 0 {
			return "Statuscode 200, Zertifikat läuft in " + strconv.Itoa(m.cert/86400) + " Tagen ab"
		}
		return "Statuscode 200"
	case "tcp":
		return "Verbindung hergestellt"
	case "ping":
		return "Antwort erhalten"
	case "dns":
		return asText(m.config["recordType"], "") + "-Eintrag: " + asText(m.config["expected"], "")
	}
	return "OK"
}

func (m monitor) target() string {
	host := asText(m.config["host"], "")
	switch m.kind() {
	case "http":
		return asText(m.config["url"], "")
	case "tcp", "certificate":
		return host + ":" + asText(m.config["port"], "")
	case "ping":
		return host
	case "dns":
		return host + " (" + asText(m.config["recordType"], "") + ")"
	}
	return "Push"
}

// latencyAt is a latency around the usual one, the same for the same key.
func (m monitor) latencyAt(key string) int {
	jitter := newRandom("uptime-lat-"+m.id+"-"+key).Int(-25, 45)
	return max(1, (m.latency*(100+jitter)+50)/100)
}

// statusSince is when the current status began, in epoch ms.
func (m monitor) statusSince(now int, status string) int {
	if status == "down" {
		for _, d := range m.down {
			if d.to == 0 {
				return now - d.from*1000
			}
		}
	}
	if status == "warn" {
		return now - m.warnSince*1000
	}
	since := now - m.created*1000
	for _, d := range m.down {
		if d.to != 0 {
			since = max(since, now-d.to*1000)
		}
	}
	return since
}

// bar is a section of 30 minutes in the 24 h overview.
type bar struct {
	At   int `json:"at"`
	End  int `json:"end"`
	Up   int `json:"up"`
	Warn int `json:"warn"`
	Down int `json:"down"`
}

// bars are 48 sections, oldest first, the last one still running.
func (m monitor) bars(now int) []bar {
	interval := m.interval * 1000
	lastStart := now / halfHour * halfHour
	created := now - m.created*1000
	bars := make([]bar, 48)
	for i := range bars {
		at := lastStart - (47-i)*halfHour
		end := at + halfHour
		from, until := max(at, created), min(end, now)
		checks := 0
		if until > from {
			checks = (until - from) / interval
		}
		down := 0
		for _, d := range m.down {
			if overlap := min(until, now-d.to*1000) - max(from, now-d.from*1000); overlap > 0 {
				down += max(1, overlap/interval)
			}
		}
		down = min(down, checks)
		warn := 0
		if m.warnSince != 0 && from >= now-m.warnSince*1000 {
			warn = checks - down
		}
		bars[i] = bar{at, end, checks - down - warn, warn, down}
	}
	return bars
}

func (m monitor) uptime24h(now int) any {
	ok, all := 0, 0
	for _, b := range m.bars(now) {
		ok += b.Up + b.Warn
		all += b.Up + b.Warn + b.Down
	}
	if all == 0 {
		return nil
	}
	return roundTo(float64(ok)/float64(all)*100, 2)
}

// beat is one check.
type beat struct {
	At        int    `json:"at"`
	Status    string `json:"status"`
	LatencyMs any    `json:"latencyMs"`
	Message   any    `json:"message"`
}

// beats are the latest 60 checks, oldest first.
func (m monitor) beats(now int) []beat {
	last := m.lastCheckAt(now)
	beats := []beat{}
	for k := range 60 {
		at := last - (59-k)*m.interval*1000
		if at < now-m.created*1000 {
			continue
		}
		status, cause := m.stateAt(now - at)
		b := beat{At: at, Status: status}
		if status != "down" || m.kind() == "http" {
			b.LatencyMs = m.latencyAt("b" + strconv.Itoa(k))
		}
		if status != "up" {
			b.Message = m.message(status, cause)
		}
		beats = append(beats, b)
	}
	return beats
}

// summary is an entry of the monitor list.
func (m monitor) summary(now int) M {
	status, cause := m.stateAt(0)
	var latency any
	if status != "down" || m.kind() == "http" {
		latency = m.latencyAt("last")
	}
	return M{
		"id": m.id, "name": m.name, "type": m.config["type"], "target": m.target(), "group": m.group,
		"status": status, "statusSince": m.statusSince(now, status), "retrying": 0,
		"lastCheckAt": m.lastCheckAt(now), "lastLatencyMs": latency, "lastMessage": m.message(status, cause),
		"certExpiresAt": m.certExpiresAt(now), "uptime24h": m.uptime24h(now), "beats": m.beats(now),
	}
}

func (m monitor) detail(now int) M {
	d := m.summary(now)
	sum := 0
	for k := 1; k <= 24; k++ {
		sum += m.latencyAt("avg" + strconv.Itoa(k))
	}
	timeout, retries := 5, 1
	if m.kind() == "http" {
		timeout = 10
	}
	if m.kind() == "ping" {
		retries = 2
	}
	maps.Copy(d, M{
		"intervalSeconds": m.interval, "timeoutSeconds": timeout, "retries": retries, "retryIntervalSeconds": 30,
		"config": m.config, "channelIds": L{}, "pushUrl": nil,
		"uptime7d": m.up7d, "uptime30d": m.up30d, "uptime90d": m.up90d,
		"avgLatency24hMs": (sum + 12) / 24, "createdAt": now - m.created*1000,
	})
	return d
}

// incident is an outage of a monitor.
type incident struct {
	ID         string `json:"id"`
	MonitorID  string `json:"monitorId"`
	StartedAt  int    `json:"startedAt"`
	ResolvedAt any    `json:"resolvedAt"`
	Cause      string `json:"cause"`
}

// incidents are the down periods and older outages, newest first.
func (m monitor) incidents(now int) []incident {
	list := []incident{}
	for _, p := range slices.Concat(m.down, m.older) {
		i := incident{StartedAt: now - p.from*1000, Cause: p.cause}
		if p.to != 0 {
			i.ResolvedAt = now - p.to*1000
		}
		list = append(list, i)
	}
	slices.SortStableFunc(list, func(a, b incident) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	for n := range list {
		list[n].ID, list[n].MonitorID = m.id+"-i"+strconv.Itoa(len(list)-n), m.id
	}
	return list
}

// ---- status pages and channels -----------------------------------------------------------------

type pageMonitor struct {
	MonitorID  string `json:"monitorId"`
	PublicName string `json:"publicName"`
	Group      string `json:"group"`
}

type statusPage struct {
	ID          string        `json:"id"`
	Slug        string        `json:"slug"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Enabled     bool          `json:"enabled"`
	Range       string        `json:"range"`
	Monitors    []pageMonitor `json:"monitors"`
	CreatedAt   int64         `json:"createdAt"`
}

func statusPages(r *Request) []statusPage {
	return []statusPage{
		{ID: "sp-muster", Slug: "muster-gmbh", Title: "Muster GmbH – Systemstatus",
			Description: "Aktueller Status unserer Online-Dienste für Mitarbeitende, Kunden und Partner.",
			Enabled:     true, Range: "30d",
			Monitors: []pageMonitor{
				{"nextcloud", "Nextcloud (Dateien & Kalender)", "Zusammenarbeit"},
				{"wiki", "Wiki", "Zusammenarbeit"},
				{"paperless", "Dokumentenarchiv", "Zusammenarbeit"},
				{"vault", "Passwort-Tresor", "Werkzeuge"},
				{"git", "Git-Server", "Werkzeuge"},
			},
			CreatedAt: r.agoUnix(40*86400) * 1000},
		{ID: "sp-intern", Slug: "it-intern", Title: "IT intern", Description: "Server, Netzwerk und Drucker im Büro Musterstadt.",
			Enabled: false, Range: "7d",
			Monitors: []pageMonitor{
				{"dc01", "Anmeldung (Domäne)", "Server"},
				{"file01", "Dateiserver", "Server"},
				{"nas01", "NAS / Sicherungen", "Server"},
				{"router", "Internet", "Netzwerk"},
				{"drucker-eg", "Drucker Erdgeschoss", "Geräte"},
			},
			CreatedAt: r.agoUnix(33*86400) * 1000},
	}
}

// channels are the notification channels of Uptime itself (with Core the alerts go to Core instead).
func channels(r *Request) L {
	return L{
		M{"id": "ch-telegram", "name": "IT-Bereitschaft (Telegram)", "enabled": false, "defaultForNewMonitors": false,
			"config": M{"type": "telegram", "chatId": "-1001234567890"}, "secretsSet": L{"botToken"},
			"lastSuccessAt": r.agoUnix(61*86400) * 1000, "lastErrorAt": nil, "lastError": nil},
		M{"id": "ch-mail", "name": "it@muster.example", "enabled": false, "defaultForNewMonitors": false,
			"config": M{"type": "email", "host": "mail.muster.example", "port": 587, "secure": false, "username": "uptime",
				"from": "uptime@muster.example", "to": "it@muster.example"}, "secretsSet": L{"password"},
			"lastSuccessAt": r.agoUnix(61*86400) * 1000, "lastErrorAt": nil, "lastError": nil},
	}
}
