package demo

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// dyndns is the sample of PK95 DynDNS (version 1.0.0): the office line of the Muster GmbH (public IPv4
// 198.51.100.24, IPv6 from 2001:db8:4711::/48, LAN prefix 2001:db8:4711:10::/64), detected by the FRITZ!Box
// and web services, with names at Cloudflare, deSEC and an old DuckDNS name switched off. The history is
// made of IP changes every few days back to the installation. Times are Unix milliseconds.
type dyndns struct{}

const (
	dynVersion = "1.0.0"
	dynIPv4    = "198.51.100.24"
	// the LAN's /64 of the /48 the router gets
	dynPrefix   = "2001:db8:4711:10"
	dynPrefix64 = "2001:db8:4711:10::/64"
	// the PK95 LXC's own address (Proxmox MAC bc:24:11:4a:1c:05)
	dynIPv6 = "2001:db8:4711:10:be24:11ff:fe4a:1c05"

	// installed (and first detection) this long ago, in seconds
	dynInstalled = 47*86400 + 6*3600
	// the DuckDNS name was switched off this long ago (before the history starts)
	dynDisabledAgo = 33*86400 + 5*3600
)

type dynAccount struct {
	id       int
	name     string
	provider string
	config   M
	secrets  []string
	age      int // seconds
}

var dynAccounts = []dynAccount{
	{1, "Cloudflare (muster.example)", "cloudflare", M{}, []string{"token"}, 47*86400 + 5*3600},
	{2, "deSEC Ausweichname", "desec", M{"username": ""}, []string{"token"}, 47*86400 + 4*3600},
	{3, "DuckDNS (alt)", "duckdns", M{}, []string{"token"}, 46*86400 + 2*3600},
}

type dynEntry struct {
	id      int
	host    string
	account int
	version string // ip version
	mode    string // IPv6 mode
	iid     string // interface ID
	options M
	enabled bool
}

var dynEntries = []dynEntry{
	{1, "home.muster.example", 1, "both", "prefix", "::5054:ff:fe3c:a160", dynCloudflare(60, false), true},
	{2, "vpn.muster.example", 1, "both", "prefix", "::3a10:d5ff:fe8e:2a01", dynCloudflare(60, false), true},
	{3, "nas.muster.example", 1, "both", "prefix", "::211:32ff:fe7b:4c20", dynCloudflare(60, false), true},
	{4, "pk95.muster.example", 1, "both", "host", "", dynCloudflare(1, true), true},
	{5, "muster-gmbh.dedyn.io", 2, "both", "host", "", M{}, true},
	{6, "muster-vpn.duckdns.org", 3, "ipv4", "", "", M{}, false},
}

func dynCloudflare(ttl int, create bool) M {
	return M{"zone": "muster.example", "ttl": ttl, "proxied": "off", "create_missing": create}
}

var (
	dynSourcesV4 = []string{"https://api.ipify.org", "https://ipv4.icanhazip.com", "https://v4.ident.me", "https://1.1.1.1/cdn-cgi/trace"}
	dynSourcesV6 = []string{"https://api6.ipify.org", "https://ipv6.icanhazip.com", "https://v6.ident.me"}
)

func dynAccountOf(id int) (dynAccount, bool) {
	i := slices.IndexFunc(dynAccounts, func(a dynAccount) bool { return a.id == id })
	if i < 0 {
		return dynAccount{}, false
	}
	return dynAccounts[i], true
}

func dynEntryOf(id int) (dynEntry, bool) {
	i := slices.IndexFunc(dynEntries, func(e dynEntry) bool { return e.id == id })
	if i < 0 {
		return dynEntry{}, false
	}
	return dynEntries[i], true
}

// dynMS is the time that many seconds before now, in milliseconds since 1970.
func dynMS(r *Request, secondsAgo int) int64 { return (r.Now.Unix() - int64(secondsAgo)) * 1000 }

func (dyndns) Manifest() M {
	return M{
		"id": "dyndns", "name": "PK95 DynDNS", "version": dynVersion, "protocol": 1, "icon": "globe",
		"menu": L{
			M{"key": "overview", "label": "Übersicht", "icon": "globe"},
			M{"key": "entries", "label": "Einträge", "icon": "list"},
			M{"key": "accounts", "label": "Konten", "icon": "key"},
			M{"key": "history", "label": "Verlauf", "icon": "clock"},
			M{"key": "settings", "label": "Einstellungen", "icon": "cog"},
		},
		"capabilities": L{"events", "backup"},
		"events":       L{},
	}
}

var (
	dynAccountPath = regexp.MustCompile(`^/api/accounts/(\d+)$`)
	dynEntryPath   = regexp.MustCompile(`^/api/entries/(\d+)$`)
	dynTestPath    = regexp.MustCompile(`^/api/accounts/(\d+)/test$`)
	dynEntryAction = regexp.MustCompile(`^/api/entries/(\d+)(/update|/reset)?$`)
	dynInterfaceID = regexp.MustCompile(`(?i)^::[0-9a-f]{1,4}(:[0-9a-f]{1,4}){0,3}\n?$`)
)

func (d dyndns) Get(r *Request) any {
	if m := dynAccountPath.FindStringSubmatch(r.Path); m != nil {
		if a, ok := dynAccountOf(dnsInt(m[1])); ok {
			return d.account(r, a)
		}
		return nil
	}
	if m := dynEntryPath.FindStringSubmatch(r.Path); m != nil {
		if e, ok := dynEntryOf(dnsInt(m[1])); ok {
			return d.entry(r, d.history(r), e)
		}
		return nil
	}
	switch r.Path {
	case "/api/providers":
		return dynProviders()
	case "/api/status":
		return d.status(r)
	case "/api/dashboard":
		return d.dashboard(r)
	case "/api/ip":
		return d.status(r)["ip"]
	case "/api/interfaces":
		return dynInterfaces(dnsParam(r, "iid", ""))
	case "/api/accounts":
		out := L{}
		for _, a := range dynAccounts {
			out = append(out, d.account(r, a))
		}
		return out
	case "/api/entries":
		return d.entries(r)
	case "/api/history":
		return d.historyPage(r)
	case "/api/settings":
		return dynSettings()
	}
	return nil
}

func (d dyndns) Write(r *Request) any {
	body := r.Body
	switch {
	case r.Path == "/api/ip/detect" && r.Method == http.MethodPost:
		return d.detect()
	case r.Path == "/api/settings" && r.Method == http.MethodPut:
		settings := dynSettings()
		for key, value := range body {
			if _, ok := settings[key]; !ok {
				continue
			}
			if key == "fritzbox" {
				value = dynFritzbox(value, settings["fritzbox"].(M))
			}
			settings[key] = value
		}
		return settings
	case r.Path == "/api/settings/fritzbox/test" && r.Method == http.MethodPost:
		return M{"ok": true, "ipv4": dynIPv4, "ipv6_prefix": "2001:db8:4711::/48", "message": ""}
	}
	if m := dynTestPath.FindStringSubmatch(r.Path); m != nil {
		if a, ok := dynAccountOf(dnsInt(m[1])); ok {
			if a.provider == "cloudflare" {
				return M{"ok": true, "message": "Token gültig, 1 Zone sichtbar (muster.example)."}
			}
			return M{"ok": nil, "message": "Dieser Anbieter kann Zugangsdaten nur mit einer Aktualisierung prüfen."}
		}
	}
	if m := dynAccountPath.FindStringSubmatch(r.Path); m != nil {
		if a, ok := dynAccountOf(dnsInt(m[1])); ok {
			switch r.Method {
			case http.MethodDelete:
				used := d.used(a.id)
				if used == 0 {
					return noContent
				}
				text := "Das Konto wird von einem Eintrag verwendet."
				if used > 1 {
					text = "Das Konto wird von " + strconv.Itoa(used) + " Einträgen verwendet."
				}
				return Answer{Status: http.StatusConflict, Body: M{"error": text}}
			case http.MethodPut:
				name := a.name
				if v, ok := body["name"]; ok && v != nil {
					name = dnsText(v)
				}
				account := d.account(r, a)
				account["name"], account["state"] = name, "ok"
				return account
			}
			return M{"ok": true}
		}
	}
	if r.Path == "/api/accounts" && r.Method == http.MethodPost {
		var config any = M{}
		switch v := body["config"].(type) {
		case nil:
		case M, L:
			config = v
		default:
			config = L{v}
		}
		return created(M{"id": 4, "name": dnsText(body["name"]), "provider": dnsText(body["provider"]), "config": config,
			"secrets": M{}, "state": "ok", "state_message": "", "state_at": 0, "entries": 0,
			"created_at": dynMS(r, 0), "updated_at": dynMS(r, 0)})
	}
	if m := dynEntryAction.FindStringSubmatch(r.Path); m != nil {
		if e, ok := dynEntryOf(dnsInt(m[1])); ok {
			switch {
			case m[2] == "/update":
				return Answer{Status: http.StatusAccepted, Body: M{"queued": true}}
			case m[2] == "/reset":
				return d.entry(r, d.history(r), e)
			case r.Method == http.MethodPut:
				entry := d.entry(r, d.history(r), e)
				for _, key := range []string{"hostname", "ip_version", "ipv6_mode", "ipv6_iid", "options", "enabled"} {
					if v, ok := body[key]; ok {
						entry[key] = v
					}
				}
				return entry
			case r.Method == http.MethodDelete:
				return noContent
			}
			return M{"ok": true}
		}
	}
	switch {
	case r.Path == "/api/entries" && r.Method == http.MethodPost:
		first, _ := dynEntryOf(1)
		entry := d.entry(r, d.history(r), first)
		entry["id"], entry["hostname"], entry["account_id"], entry["state"] = 7, dnsText(body["hostname"]), dnsInt(body["account_id"]), "pending"
		return created(entry)
	case r.Path == "/api/history" && r.Method == http.MethodDelete:
		return noContent
	}
	return M{"ok": true}
}

// ---- status ------------------------------------------------------------------------------------------

func (d dyndns) status(r *Request) M {
	history := d.history(r)
	states := map[string]int{}
	for _, e := range dynEntries {
		states[dynState(e)]++
	}
	last, next := dynChecks(r)
	return M{
		"version": dynVersion, "core_mode": true, "started_at": dynMS(r, 11*86400+4*3600+40),
		"scheduler": M{"state": "running", "last_check_at": last, "next_check_at": next},
		"ip": M{
			"ipv4": M{"address": dynIPv4, "source": "fritzbox", "since": d.lastChange(r, history), "checked_at": last, "state": "ok", "error": ""},
			"ipv6": M{"address": dynIPv6, "source": "interface:eth0", "prefix": dynPrefix64, "since": dynMS(r, dynInstalled),
				"checked_at": last, "state": "ok", "error": ""},
		},
		"entries": M{"total": len(dynEntries), "ok": states["ok"], "pending": states["pending"], "retrying": states["retrying"],
			"blocked": states["blocked"], "disabled": states["disabled"]},
		"warnings": L{},
	}
}

func dynState(e dynEntry) string {
	if e.enabled {
		return "ok"
	}
	return "disabled"
}

func (d dyndns) dashboard(r *Request) M {
	status := d.status(r)
	history := d.history(r)
	var day, failed int
	for _, h := range history {
		if h.Kind == "update" && h.At >= dynMS(r, 86400) {
			day++
			if h.Result != "ok" {
				failed++
			}
		}
	}
	entries := status["entries"].(M)
	scheduler := status["scheduler"].(M)
	return M{
		"ipv4": dynIPv4, "ipv6": dynIPv6, "ipv6_prefix": dynPrefix64, "last_ip_change_at": d.lastChange(r, history),
		"entries":       M{"total": entries["total"], "ok": entries["ok"], "problems": entries["retrying"].(int) + entries["blocked"].(int)},
		"accounts":      M{"total": len(dynAccounts), "auth_failed": 0},
		"updates_24h":   M{"ok": day - failed, "failed": failed},
		"last_check_at": scheduler["last_check_at"], "next_check_at": scheduler["next_check_at"],
		"warnings": L{},
	}
}

// detect answers every source ("Adressen jetzt ermitteln").
func (dyndns) detect() M {
	rng := newRandom("dyndns.detect")
	source := func(id, address string, from, to int) M {
		ms := 0
		if to > 0 {
			ms = rng.Int(from, to)
		}
		return M{"id": id, "address": address, "code": "ok", "ms": ms}
	}
	return M{
		"ipv4": M{"address": dynIPv4, "state": "ok", "source": "fritzbox", "sources": L{
			source("fritzbox", dynIPv4, 18, 45),
			source("http:api.ipify.org", dynIPv4, 90, 180),
			source("http:ipv4.icanhazip.com", dynIPv4, 60, 140),
		}},
		"ipv6": M{"address": dynIPv6, "prefix": dynPrefix64, "state": "ok", "source": "interface:eth0", "sources": L{
			source("interface:eth0", dynIPv6, 0, 0),
			source("http:api6.ipify.org", dynIPv6, 110, 210),
		}},
	}
}

// dynInterfaces answers 422 for a bad interface ID.
func dynInterfaces(iid string) any {
	if iid != "" && !dynInterfaceID.MatchString(iid) {
		return Answer{Status: http.StatusUnprocessableEntity, Body: M{"error": "Bitte Eingaben prüfen.", "fields": M{"iid": "Ungültige Interface-ID."}}}
	}
	preview := ""
	if iid != "" {
		preview = dynWithPrefix(iid)
	}
	return M{
		"default_ipv6_interface": "eth0",
		"interfaces": L{M{"name": "eth0", "ipv6": L{
			M{"address": dynIPv6, "prefix_len": 64, "flags": L{"stable"}, "usable": true},
			M{"address": dynPrefix + ":5d1e:83a0:2b7c:91f4", "prefix_len": 64, "flags": L{"temporary"}, "usable": false},
		}}},
		"preview": preview,
	}
}

// dynWithPrefix turns "::5054:ff:fe3c:a160" into the address in the LAN prefix.
func dynWithPrefix(iid string) string {
	groups := strings.Split(strings.TrimLeft(iid, ":"), ":")
	if len(groups) == 4 {
		return dynPrefix + ":" + strings.Join(groups, ":")
	}
	return dynPrefix + "::" + strings.Join(groups, ":")
}

// dynChecks are the last and the next check (every 5 minutes).
func dynChecks(r *Request) (last, next int64) {
	now := r.Now.Unix()
	last = now/300*300 + 3
	if last > now {
		last -= 300
	}
	return last * 1000, (last + 300) * 1000
}

// ---- accounts and entries ------------------------------------------------------------------------------

// used is the number of entries that use an account.
func (dyndns) used(id int) int {
	n := 0
	for _, e := range dynEntries {
		if e.account == id {
			n++
		}
	}
	return n
}

func (d dyndns) account(r *Request, a dynAccount) M {
	secrets := M{}
	for _, key := range a.secrets {
		secrets[key] = M{"set": true}
	}
	return M{"id": a.id, "name": a.name, "provider": a.provider, "config": a.config, "secrets": secrets,
		"state": "ok", "state_message": "", "state_at": 0, "entries": d.used(a.id),
		"created_at": dynMS(r, a.age), "updated_at": dynMS(r, a.age)}
}

func (d dyndns) entries(r *Request) L {
	state, account := dnsParam(r, "state", ""), dnsParam(r, "account_id", "")
	history := d.history(r)
	out := L{}
	for _, e := range dynEntries {
		if (state == "" || dynState(e) == state) && (account == "" || strconv.Itoa(e.account) == account) {
			out = append(out, d.entry(r, history, e))
		}
	}
	return out
}

func (dyndns) entry(r *Request, history []dynEvent, e dynEntry) M {
	ipv6 := ""
	switch {
	case e.version == "ipv4":
	case e.mode == "prefix":
		ipv6 = dynWithPrefix(e.iid)
	default:
		ipv6 = dynIPv6
	}
	var last int64
	lastIPv4 := ""
	if i := slices.IndexFunc(history, func(h dynEvent) bool { return h.EntryID == e.id && h.Result == "ok" }); i >= 0 {
		last, lastIPv4 = history[i].At, history[i].NewIP
	}
	created := dynMS(r, dynInstalled-3600-e.id*240)
	updated := created
	lastIPv6 := ipv6
	if !e.enabled {
		updated, lastIPv6 = dynMS(r, dynDisabledAgo), ""
	}
	account, _ := dynAccountOf(e.account)
	return M{
		"id": e.id, "hostname": e.host, "account_id": e.account, "provider": account.provider,
		"ip_version": e.version, "ipv6_mode": e.mode, "ipv6_iid": e.iid, "options": e.options, "enabled": e.enabled,
		"state": dynState(e), "block_reason": "",
		"target":    M{"ipv4": dynIPv4, "ipv6": ipv6},
		"last_ipv4": lastIPv4, "last_ipv6": lastIPv6,
		"last_update_at": last, "last_attempt_at": last, "next_attempt_at": 0, "fail_count": 0, "last_error": "",
		"created_at": created, "updated_at": updated,
	}
}

// ---- settings ------------------------------------------------------------------------------------------

func dynSettings() M {
	return M{
		"check_interval_minutes": 5, "force_update_days": 7, "max_updates_per_day": 48, "dns_verify": true, "history_days": 90,
		"ipv4_sources": L{"fritzbox", "http"}, "ipv6_sources": L{"interface", "http"},
		"ipv4_services": dynSourcesV4, "ipv6_services": dynSourcesV6, "ipv6_interface": "",
		"fritzbox": M{"url": "http://192.168.10.1:49000", "mode": "tr064", "username": "pk95-dyndns", "password": M{"set": true}},
	}
}

// dynFritzbox lays the fields of a request over the FRITZ!Box settings. A password sent as null is removed.
func dynFritzbox(sent any, old M) M {
	fields, _ := sent.(M)
	set := old["password"].(M)["set"]
	if password, ok := fields["password"]; ok {
		set = password != nil
	}
	out := M{"password": M{"set": set}}
	for _, key := range []string{"url", "mode", "username"} {
		out[key] = old[key]
		if v := fields[key]; v != nil {
			out[key] = dnsText(v)
		}
	}
	return out
}
