package demo

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// timeserver is PK95 Time: the time server of Muster GmbH on its own address next to the PK95 LXC, synced
// to the PTB servers with the German NTP pool as a second source and the FRITZ!Box as a spare that is
// switched off. Its clients are the PCs, notebooks and servers of the other samples. Times are Unix
// milliseconds.
type timeserver struct{}

// What the demo network looks like: the time server has an address of its own next to the PK95 LXC.
const (
	ntpVersion   = "1.0.0"
	ntpIPv4      = "192.168.10.13"
	ntpIPv6      = "2001:db8:4711:10::123"
	ntpName      = "zeit.muster.internal"
	ntpInstalled = 12*86400 + 3*3600 // seconds ago
)

var (
	// ntpHostIPs are the own addresses of the PK95 LXC.
	ntpHostIPs = []string{"192.168.10.5", "2001:db8:4711:10:be24:11ff:fe4a:1c05"}
	// ntpTaken are the addresses that answer ARP and NDP in the LAN, with their MAC.
	ntpTaken = map[string]string{
		"192.168.10.1": "b0:f2:08:4c:1a:01", "192.168.10.5": "bc:24:11:4a:1c:05", "192.168.10.10": "bc:24:11:7e:20:0a",
		"192.168.10.12": "bc:24:11:5d:93:0c", "192.168.10.20": "00:11:32:7b:4c:20", "192.168.10.40": "00:80:77:3e:91:40",
	}
	ntpAllow = []string{"192.168.10.0/24", "2001:db8:4711::/48", "fe80::/10"}

	// ntpOffice is the zone of the office hours that shape the traffic.
	ntpOffice = func() *time.Location {
		z, err := time.LoadLocation("Europe/Berlin")
		if err != nil {
			panic(err)
		}
		return z
	}()

	sourcePath = regexp.MustCompile(`^/api/sources/(\d+)$`)
)

func (timeserver) Manifest() M {
	return M{
		"id": "time", "name": "PK95 Time", "version": ntpVersion, "protocol": 1, "icon": "clock",
		"menu": L{
			M{"key": "overview", "label": "Übersicht", "icon": "clock"},
			M{"key": "sources", "label": "Zeitquellen", "icon": "signal"},
			M{"key": "clients", "label": "Clients", "icon": "list"},
			M{"key": "client-setup", "label": "Clients einrichten", "icon": "info"},
			M{"key": "settings", "label": "Einstellungen", "icon": "cog"},
		},
		"capabilities": L{"events", "backup"},
		"events": L{"time.synced", "time.unsynced", "time.source_unreachable", "time.source_reachable",
			"time.offset_high", "time.offset_ok", "time.port_in_use", "time.serving", "time.ip_conflict"},
	}
}

func (t timeserver) Get(r *Request) any {
	if match := sourcePath.FindStringSubmatch(r.Path); match != nil {
		id, _ := strconv.Atoi(match[1])
		if s, ok := ntpSource(id); ok {
			return t.source(r, s)
		}
		return nil
	}
	switch r.Path {
	case "/api/status":
		return t.status(r)
	case "/api/dashboard":
		return t.dashboard(r)
	case "/api/network":
		return t.defaultNetwork()
	case "/api/network/check":
		return t.check(asText(param(r.Query, "ip"), ""), asText(param(r.Query, "mode"), "managed"))
	case "/api/sources":
		items := L{}
		for _, s := range ntpSources {
			items = append(items, t.source(r, s))
		}
		return M{"items": items, "min_sources": 1}
	case "/api/sources/presets":
		return ntpPresets
	case "/api/server":
		return t.server()
	case "/api/clients":
		hours := max(1, min(720, asInt(param(r.Query, "hours"), 24)))
		items := t.clients(r, hours, asText(param(r.Query, "search"), ""))
		return M{"items": items, "total": len(items), "hours": hours}
	case "/api/stats":
		return t.stats(r, asText(param(r.Query, "range"), "24h"))
	case "/api/client-setup":
		return t.clientSetup(r)
	case "/api/settings":
		return t.settings()
	}
	return nil
}

// Action: removing the network settings leaves the addresses empty; clearing the counters changes nothing
// the demo could show, so the list of clients stays as it is.
func (timeserver) Action(r *Request) (string, M) {
	switch r.Method + " " + r.Path {
	case "DELETE /api/network":
		return "/api/network", M{"ipv4": "", "ipv6": "", "dns_name": ""}
	case "DELETE /api/clients":
		return "/api/clients", M{}
	}
	return "", nil
}

func (t timeserver) Write(r *Request) any {
	switch {
	case r.Path == "/api/network":
		switch r.Method {
		case http.MethodPut:
			return t.pick(t.defaultNetwork(), r.Body, "ip_mode", "ipv4", "ipv6", "dns_name")
		case http.MethodDelete:
			return noContent
		}
		return nil
	case r.Method == http.MethodPost && r.Path == "/api/sources/test":
		return t.testSource(r)
	case r.Method == http.MethodPost && r.Path == "/api/sources":
		return t.newSource(r)
	}
	if match := sourcePath.FindStringSubmatch(r.Path); match != nil {
		id, _ := strconv.Atoi(match[1])
		if s, ok := ntpSource(id); ok {
			switch r.Method {
			case http.MethodPut:
				source := t.source(r, s)
				for key, v := range r.Body {
					if key != "kind" && key != "preset" && key != "id" {
						source[key] = v
					}
				}
				return source
			case http.MethodDelete:
				return noContent
			}
			return nil
		}
	}
	switch {
	case r.Method == http.MethodPut && r.Path == "/api/server":
		restart := slices.ContainsFunc([]string{"enabled", "ratelimit", "local"}, func(key string) bool { _, ok := r.Body[key]; return ok })
		server := overlay(t.server(), r.Body).(M)
		if _, ok := server["restarted"]; !ok {
			server["restarted"] = restart
		}
		return server
	case r.Method == http.MethodPut && r.Path == "/api/settings":
		settings := t.settings()
		return t.pick(settings, r.Body, slices.Collect(maps.Keys(settings))...)
	case r.Method == http.MethodDelete && r.Path == "/api/clients":
		return noContent
	}
	return M{"ok": true}
}

// pick puts the listed keys of from into base.
func (timeserver) pick(base, from M, keys ...string) M {
	for _, key := range keys {
		if v, ok := from[key]; ok {
			base[key] = v
		}
	}
	return base
}

// overlay puts changes over base: objects key by key, lists element by element (a list that meets an
// object becomes one, keyed by position), anything else replaces.
func overlay(base, changes any) any {
	b, c := asObject(base), asObject(changes)
	if b == nil || c == nil {
		return changes
	}
	if bl, ok := base.(L); ok {
		if cl, ok := changes.(L); ok {
			out := slices.Clone(bl)
			for i, v := range cl {
				if i < len(out) {
					v = overlay(out[i], v)
					out[i] = v
				} else {
					out = append(out, v)
				}
			}
			return out
		}
	}
	out := maps.Clone(b)
	for key, v := range c {
		if was, ok := out[key]; ok {
			v = overlay(was, v)
		}
		out[key] = v
	}
	return out
}

// asObject is a list or object as an object (a list keyed by position), nil for anything else.
func asObject(v any) M {
	switch v := v.(type) {
	case M:
		out := M{}
		maps.Copy(out, v)
		return out
	case L:
		out := M{}
		for i, item := range v {
			out[strconv.Itoa(i)] = item
		}
		return out
	}
	return nil
}

// ms is Unix milliseconds of the time that many seconds before now.
func (timeserver) ms(r *Request, ago int) int64 { return r.Now.UnixMilli() - int64(ago)*1000 }

// ---- status ------------------------------------------------------------------------------------

// network is the network with the changes made to it.
func (t timeserver) network(r *Request) M {
	net := t.defaultNetwork()
	maps.Copy(net, r.remembered("/api/network"))
	return net
}

func (timeserver) defaultNetwork() M {
	return M{
		"ip_mode": "managed", "ipv4": ntpIPv4, "ipv6": ntpIPv6, "dns_name": ntpName,
		"defaults": M{
			"interface": "eth0", "subnet4": "192.168.10.0/24", "prefixes6": L{"2001:db8:4711:10::/64"},
			"host_ips": ntpHostIPs, "ipv4": ntpIPv4, "ipv4_source": "env",
		},
	}
}

// serverState is "serving" once an address is set.
func (timeserver) serverState(net M) string {
	if asText(net["ipv4"], "") == "" {
		return "unconfigured"
	}
	return "serving"
}

func (t timeserver) status(r *Request) M {
	net := t.network(r)
	state := t.serverState(net)
	address := func(ip string) M {
		return M{"address": ip, "present": state == "serving", "listening": state == "serving", "error": ""}
	}
	var ipv6 any
	if v6 := asText(net["ipv6"], ""); v6 != "" {
		ipv6 = address(v6)
	}
	return M{
		"version": ntpVersion, "core_mode": true, "started_at": t.ms(r, 3*86400+7*3600),
		"chronyd": M{"state": "running", "pid": 41, "since": t.ms(r, 3*86400+7*3600-1), "restarts": 0, "last_exit": "",
			"version": "4.6.1", "clock_control": false},
		"server": M{"state": state, "message": "", "ip_mode": asText(net["ip_mode"], ""), "interface": "eth0",
			"ipv4": address(asText(net["ipv4"], "")), "ipv6": ipv6},
		"sync":     t.sync(r),
		"now":      r.Now.Format("2006-01-02T15:04:05.000Z"),
		"warnings": L{},
	}
}

func (t timeserver) sync(r *Request) M {
	return M{
		"state": "synced", "synchronized": true, "reference": "ptbtime1.ptb.de", "reference_ip": "198.51.100.17",
		"reference_id": "C6336411", "stratum": 2, "offset_ms": 0.412, "last_offset_ms": 0.038, "rms_offset_ms": 0.121,
		"frequency_ppm": -12.304, "residual_freq_ppm": 0.002, "skew_ppm": 0.041, "root_delay_ms": 18.2,
		"root_dispersion_ms": 0.9, "update_interval_s": 1031.4, "leap": "normal",
		"last_sync_at": t.ms(r, 33), "since": t.ms(r, 3*86400+7*3600-65),
	}
}

func (t timeserver) dashboard(r *Request) M {
	net := t.network(r)
	requests, dropped := 0, 0
	items := t.clients(r, 24, "")
	for _, c := range items {
		requests += c.Requests
		dropped += c.Dropped
	}
	return M{
		"sync":     t.pick(M{}, t.sync(r), "state", "reference", "stratum", "offset_ms", "rms_offset_ms", "last_sync_at"),
		"server":   M{"state": t.serverState(net), "ipv4": asText(net["ipv4"], ""), "ipv6": asText(net["ipv6"], "")},
		"sources":  M{"total": len(ntpSources), "reachable": 2, "selected": 1},
		"clients":  M{"active_24h": len(items), "requests_24h": requests, "dropped_24h": dropped},
		"warnings": L{},
	}
}

func (t timeserver) clientSetup(r *Request) M {
	net := t.network(r)
	ready := t.serverState(net) == "serving"
	message := ""
	if !ready {
		message = "Der Zeitserver ist noch nicht eingerichtet."
	}
	return M{
		"ready": ready, "message": message, "ipv4": asText(net["ipv4"], ""), "ipv6": asText(net["ipv6"], ""),
		"dns_name": asText(net["dns_name"], ""), "port": 123, "nts": false, "allow": ntpAllow, "stratum": 2, "synchronized": true,
	}
}

func (timeserver) check(ip, mode string) M {
	answer := func(ok, portInUse bool, message string) M {
		return M{"ip": ip, "ok": ok, "port_in_use": portInUse, "message": message}
	}
	own := slices.Contains(ntpHostIPs, ip)
	if mode == "existing" {
		if own {
			return answer(true, false, "")
		}
		return answer(false, false, "Die Adresse "+ip+" ist auf keiner Schnittstelle des LXC eingerichtet.")
	}
	if own {
		return answer(false, true, "Die Adresse "+ip+" gehört schon dem LXC. Port 123 auf "+ip+" ist belegt.")
	}
	if mac, ok := ntpTaken[ip]; ok {
		return answer(false, false, "Die Adresse "+ip+" ist im Netz bereits vergeben (MAC "+mac+").")
	}
	if strings.HasPrefix(ip, "192.168.10.") || strings.HasPrefix(ip, "2001:db8:4711:10:") || ip == ntpIPv4 || ip == ntpIPv6 {
		return answer(true, false, "")
	}
	return answer(false, false, "Die Adresse "+ip+" liegt nicht im Netz von eth0.")
}

// ---- sources -----------------------------------------------------------------------------------

// ntpServer is a server of a source. With reach 0 it never answered: no last answer, no offset.
type ntpServer struct {
	name, address, state string
	stratum, reach       int
	lastRx               int     // seconds ago
	offset               float64 // ms
}

type ntpSourceData struct {
	id                          int
	kind, preset, address, name string
	prefer, enabled             bool
	maxSources                  int
	servers                     []ntpServer
}

var ntpSources = []ntpSourceData{
	{id: 1, kind: "preset", preset: "ptb", name: "PTB (amtliche Zeit Deutschlands)", prefer: true, enabled: true, servers: []ntpServer{
		{"ptbtime1.ptb.de", "198.51.100.17", "selected", 1, 255, 33, 0.218},
		{"ptbtime2.ptb.de", "198.51.100.18", "candidate", 1, 255, 412, 0.304},
		{"ptbtime3.ptb.de", "198.51.100.19", "candidate", 1, 251, 870, -0.127},
	}},
	{id: 2, kind: "preset", preset: "pool-de", name: "NTP-Pool Deutschland", maxSources: 4, enabled: true, servers: []ntpServer{
		{"de.pool.ntp.org", "203.0.113.41", "candidate", 2, 255, 120, 0.611},
		{"de.pool.ntp.org", "203.0.113.87", "candidate", 2, 255, 260, -0.442},
		{"de.pool.ntp.org", "198.51.100.140", "outlier", 3, 247, 515, 4.873},
		{"de.pool.ntp.org", "203.0.113.152", "unreachable", 0, 0, 0, 0},
	}},
	{id: 3, kind: "server", address: "192.168.10.1", name: "FRITZ!Box (Reserve)", servers: []ntpServer{}},
}

func ntpSource(id int) (ntpSourceData, bool) {
	i := slices.IndexFunc(ntpSources, func(s ntpSourceData) bool { return s.id == id })
	if i < 0 {
		return ntpSourceData{}, false
	}
	return ntpSources[i], true
}

// blankSource is a source without settings, as a new one starts.
func (t timeserver) blankSource(r *Request, id int) M {
	return M{
		"id": id, "kind": "server", "preset": "", "address": "", "name": "", "nts": false, "iburst": true, "prefer": false,
		"max_sources": 0, "min_poll": 6, "max_poll": 10, "enabled": true, "state": "pending", "servers": L{},
		"created_at": t.ms(r, 0), "updated_at": t.ms(r, 0),
	}
}

func (t timeserver) source(r *Request, s ntpSourceData) M {
	servers := L{}
	for _, u := range s.servers {
		v := M{
			"name": u.name, "address": u.address, "state": u.state, "stratum": u.stratum, "poll_s": 1024, "reach": u.reach,
			"last_rx_s": nil, "offset_ms": nil, "error_ms": nil, "samples": 12, "std_dev_ms": nil,
			"freq_ppm": 0.003, "skew_ppm": 0.021, "nts": nil,
		}
		if u.reach == 0 {
			v["poll_s"], v["samples"] = 64, 0
		} else {
			v["last_rx_s"], v["offset_ms"], v["error_ms"], v["std_dev_ms"] = u.lastRx, u.offset, roundTo(math.Abs(u.offset)/4+2.4, 1), 0.094
		}
		servers = append(servers, v)
	}
	state, updated := "disabled", 9*86400
	if s.enabled {
		state = "ok"
	}
	if s.id != 3 {
		updated = ntpInstalled - (s.id-1)*60
	}
	source := t.blankSource(r, s.id)
	maps.Copy(source, M{
		"kind": s.kind, "preset": s.preset, "address": s.address, "name": s.name, "prefer": s.prefer, "max_sources": s.maxSources,
		"enabled": s.enabled, "state": state, "servers": servers,
		"created_at": t.ms(r, ntpInstalled-(s.id-1)*60), "updated_at": t.ms(r, updated),
	})
	return source
}

func (timeserver) testSource(r *Request) any {
	address := strings.Trim(asText(r.Body["address"], ""), " \t\n\r\x00\x0b")
	switch {
	case address == "":
		return Answer{Status: http.StatusUnprocessableEntity, Body: M{"error": "Bitte eine Adresse angeben.", "fields": M{"address": "Bitte eine Adresse angeben."}}}
	case strings.HasSuffix(address, ".invalid"):
		return M{"ok": false, "message": "Keine Antwort von " + address + " (Zeitüberschreitung)."}
	}
	return M{"ok": true, "address": "203.0.113.40", "stratum": 2, "offset_ms": 1.214, "delay_ms": 14.8,
		"nts": asFlag(r.Body["nts"], false), "message": ""}
}

// newSource is the answer to a new source: still pending.
func (t timeserver) newSource(r *Request) Answer {
	body := r.Body
	kind := asText(body["kind"], "server")
	preset := asText(body["preset"], "")
	var name any = body["name"]
	if !asFlag(name, false) {
		name = body["address"]
		if kind == "preset" {
			i := slices.IndexFunc(ntpPresets, func(p ntpPreset) bool { return p.ID == preset })
			name = ""
			if i >= 0 {
				name = ntpPresets[i].Name
			}
		}
	}
	source := t.blankSource(r, 4)
	maps.Copy(source, M{
		"kind": kind, "preset": "", "address": "", "name": asText(name, ""), "nts": asFlag(body["nts"], false),
		"iburst": asFlag(body["iburst"], true), "prefer": asFlag(body["prefer"], false), "max_sources": 0,
		"min_poll": asInt(body["min_poll"], 6), "max_poll": asInt(body["max_poll"], 10),
	})
	if kind == "preset" {
		source["preset"] = preset
	} else {
		source["address"] = asText(body["address"], "")
	}
	if kind == "pool" {
		source["max_sources"] = asInt(body["max_sources"], 4)
	}
	return created(source)
}

type ntpPreset struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Pool    bool     `json:"pool"`
	Servers []string `json:"servers"`
	NTS     bool     `json:"nts"`
	Smear   bool     `json:"smear"`
	Help    string   `json:"help"`
}

var ntpPresets = []ntpPreset{
	{"ptb", "PTB (amtliche Zeit Deutschlands)", false, []string{"ptbtime1.ptb.de", "ptbtime2.ptb.de", "ptbtime3.ptb.de"},
		false, false, "Gesetzliche Zeit für Deutschland, Stratum 1."},
	{"cloudflare", "Cloudflare", false, []string{"time.cloudflare.com"}, true, false, "Anycast, unterstützt NTS."},
	{"google", "Google", false, []string{"time1.google.com", "time2.google.com", "time3.google.com", "time4.google.com"},
		false, true, "Verschmiert Schaltsekunden. Nicht mit anderen Quellen mischen."},
	{"pool-de", "NTP-Pool Deutschland", true, []string{"de.pool.ntp.org"}, false, false, "Freiwillige Server, wechseln laufend."},
}

// ---- server, clients, stats, settings ----------------------------------------------------------

func (timeserver) server() M {
	return M{
		"enabled": true, "allow": L{"192.168.10.0/24", "2001:db8:4711::/48", "fe80::/10"}, "deny": L{},
		"ratelimit": M{"enabled": true, "interval": 3, "burst": 8, "leak": 2},
		"local":     M{"enabled": true, "stratum": 10, "orphan": true},
		"nts":       M{"enabled": false},
	}
}

func (timeserver) settings() M {
	return M{
		"min_sources": 1, "offset_warn_ms": 100, "unsync_grace_minutes": 10, "source_unreachable_minutes": 30,
		"stats_days": 90, "resolve_client_names": true,
	}
}

// ntpHosts are the clients; poll is their request interval as a power of two in seconds.
var ntpHosts = []struct {
	address, name            string
	poll, seenAgo, firstDays int
}{
	{"192.168.10.10", "srv-dc01.muster.internal", 6, 20, 12},
	{"192.168.10.12", "srv-file01.muster.internal", 6, 45, 12},
	{"192.168.10.20", "nas.muster.internal", 10, 300, 12},
	{"192.168.10.101", "pc-empfang.muster.internal", 10, 600, 11},
	{"192.168.10.102", "pc-buchhaltung1.muster.internal", 10, 840, 11},
	{"192.168.10.103", "pc-buchhaltung2.muster.internal", 10, 1250, 11},
	{"192.168.10.104", "pc-technik1.muster.internal", 10, 95, 10},
	{"192.168.10.121", "nb-schmidt.muster.internal", 10, 3 * 3600, 10},
	{"192.168.10.122", "nb-weber.muster.internal", 10, 2 * 86400, 10},
	{"192.168.10.123", "nb-wagner.muster.internal", 10, 1900, 9},
	{"192.168.10.124", "nb-hoffmann.muster.internal", 10, 75, 9},
	{"192.168.10.125", "nb-koch.muster.internal", 10, 5 * 86400, 9},
	{"192.168.10.126", "mac-becker.muster.internal", 11, 2400, 8},
	{"192.168.10.40", "drucker-eg.muster.internal", 12, 4000, 12},
	{"192.168.10.41", "drucker-og.muster.internal", 12, 9000, 12},
	{"192.168.10.60", "", 8, 30, 6},
	{"192.168.10.61", "", 8, 50, 6},
	{"2001:db8:4711:10::51", "nextcloud.muster.internal", 7, 40, 7},
	{"2001:db8:4711:10::52", "vault.muster.internal", 7, 70, 7},
	{"2001:db8:4711:10:5054:ff:fe3c:a160", "", 10, 16 * 86400, 12},
}

type ntpClient struct {
	Address       string `json:"address"`
	Name          string `json:"name"`
	Family        string `json:"family"`
	Requests      int    `json:"requests"`
	Dropped       int    `json:"dropped"`
	IntervalS     int    `json:"interval_s"`
	RequestsTotal int    `json:"requests_total"`
	DroppedTotal  int    `json:"dropped_total"`
	FirstSeenAt   int64  `json:"first_seen_at"`
	LastSeenAt    int64  `json:"last_seen_at"`
	LastSeenS     int    `json:"last_seen_s"`
}

// clients are the clients seen in the last hours, the busiest first.
func (t timeserver) clients(r *Request, hours int, search string) []ntpClient {
	window := hours * 3600
	items := []ntpClient{}
	for _, h := range ntpHosts {
		if h.seenAgo > window {
			continue
		}
		if search != "" && !strings.Contains(h.address, search) && !strings.Contains(h.name, strings.ToLower(search)) {
			continue
		}
		interval := 1 << h.poll
		active := min(window, h.firstDays*86400) - h.seenAgo
		// notebooks and PCs are switched off at night: about 40 % of the window
		share := 1.0
		if strings.HasPrefix(h.name, "pc-") || strings.HasPrefix(h.name, "nb-") || strings.HasPrefix(h.name, "mac-") {
			share = 0.4
		}
		requests := max(1, int(math.Round(float64(max(0, active))*share/float64(interval))))
		dropped := 0
		if h.address == "192.168.10.60" {
			dropped = int(math.Round(float64(requests) * 0.02))
		}
		family := "ipv4"
		if strings.Contains(h.address, ":") {
			family = "ipv6"
		}
		items = append(items, ntpClient{
			Address: h.address, Name: h.name, Family: family, Requests: requests, Dropped: dropped, IntervalS: interval,
			RequestsTotal: int(math.Round(float64(h.firstDays*86400) * share / float64(interval))), DroppedTotal: dropped * 3,
			FirstSeenAt: t.ms(r, h.firstDays*86400), LastSeenAt: t.ms(r, h.seenAgo), LastSeenS: h.seenAgo,
		})
	}
	slices.SortStableFunc(items, func(a, b ntpClient) int { return cmp.Compare(b.Requests, a.Requests) })
	return items
}

type ntpOffset struct {
	At           int     `json:"at"`
	OffsetMs     float64 `json:"offset_ms"`
	RMSOffsetMs  float64 `json:"rms_offset_ms"`
	FrequencyPPM float64 `json:"frequency_ppm"`
	Stratum      int     `json:"stratum"`
	State        string  `json:"state"`
}

type ntpTraffic struct {
	At       int `json:"at"`
	Requests int `json:"requests"`
	Dropped  int `json:"dropped"`
	Clients  int `json:"clients"`
}

// stats are the offset and the traffic over a span, one point per step.
func (timeserver) stats(r *Request, span string) M {
	step, count := 300, 288
	switch span {
	case "7d":
		step, count = 3600, 168
	case "30d":
		step, count = 3600, 720
	case "90d":
		step, count = 86400, 90
	default:
		span = "24h"
	}
	now := int(r.Now.Unix())
	installed := now - ntpInstalled
	last := now / step * step
	offsets, traffic := []ntpOffset{}, []ntpTraffic{}
	for i := count - 1; i >= 0; i-- {
		at := last - i*step
		if at < installed {
			continue
		}
		rng := newRandom(fmt.Sprintf("time %d %d", step, at))
		local := time.Unix(int64(at), 0).In(ntpOffice)
		workday := local.Weekday() >= time.Monday && local.Weekday() <= time.Friday
		// a short outage of the internet line five days ago: the server ran on its own clock
		gap, limit := at-(now-5*86400-3*3600), max(step, 1200)
		onItsOwn := -limit < gap && gap < limit
		jitter := float64(rng.Int(-350, 350)) / 1000
		offset, stratum, state := 0.35, 2, "synced"
		if onItsOwn {
			offset, stratum, state = 6.8, 10, "local"
		}
		offsets = append(offsets, ntpOffset{
			At: at * 1000, OffsetMs: roundTo(offset+jitter, 3), RMSOffsetMs: roundTo(0.1+math.Abs(jitter)/5, 3),
			FrequencyPPM: roundTo(-12.3+float64(rng.Int(-20, 20))/1000, 3), Stratum: stratum, State: state,
		})
		work := 0.35
		switch {
		case step >= 86400:
			work = 0.6
		case workday && local.Hour() >= 7 && local.Hour() < 18:
			work = 1.0
		}
		perHour := int(math.Round((900 + float64(1400*work)) * (float64(rng.Int(90, 110)) / 100)))
		point := ntpTraffic{At: at * 1000, Requests: int(math.Round(float64(perHour*step) / 3600))}
		if rng.Int(0, 20) == 0 {
			point.Dropped = step / 300
		}
		switch {
		case step >= 86400:
			point.Clients = 19
		case work >= 1.0:
			point.Clients = rng.Int(15, 19)
		default:
			point.Clients = rng.Int(7, 10)
		}
		traffic = append(traffic, point)
	}
	return M{"range": span, "offset": offsets, "requests": traffic}
}
