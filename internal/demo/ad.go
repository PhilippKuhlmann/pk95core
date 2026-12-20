package demo

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"pk95core/internal/format"
)

const (
	adVersion    = "1.5.0"
	adRealm      = "ad.muster.example"
	adNetBIOS    = "MUSTER"
	adDCHost     = "srv-dc01"
	adDCIP       = "192.168.10.10"
	adFileServer = "srv-file01"
	// adDomainSID is the SID of the domain; user and group SIDs add their RID.
	adDomainSID = "S-1-5-21-2847163950-1093826457-3920571846"
	adBaseDN    = "DC=ad,DC=muster,DC=example"
	adDay       = 86400
)

// ad is PK95 AD (Samba Active Directory): the domain ad.muster.example of the Muster GmbH with its OUs,
// staff accounts, department groups, computers, group policies, DNS zones and NETLOGON scripts.
// Writes succeed without changing anything, except those whose answer a page reads.
type ad struct{}

func (ad) Manifest() M {
	return M{
		"id": "ad", "name": "PK95 AD", "version": adVersion, "protocol": 1, "icon": "key",
		"menu": L{
			M{"key": "domain", "label": "Domäne", "icon": "server"},
			M{"key": "users", "label": "Benutzer", "icon": "user"},
			M{"key": "groups", "label": "Gruppen", "icon": "apps"},
			M{"key": "computers", "label": "Computer", "icon": "cpu"},
			M{"key": "ous", "label": "Organisationseinheiten", "icon": "box"},
			M{"key": "gpo", "label": "Gruppenrichtlinien", "icon": "lock"},
			M{"key": "dns", "label": "DNS", "icon": "globe"},
			M{"key": "scripts", "label": "Anmeldeskripte", "icon": "terminal"},
		},
		"capabilities": L{"events", "backup"},
		"events":       L{"ad.setup.done", "ad.setup.failed", "ad.samba.down", "ad.samba.up", "ad.user.locked_out", "ad.dbcheck.failed"},
	}
}

var (
	adItemPath = regexp.MustCompile(`^/api/(users|groups|computers|ous|gpos)/([\w-]+)(?:/(drives|local-groups|printers|shortcuts|gpo-inheritance))?$`)
	adZonePath = regexp.MustCompile(`^/api/dns/zones/([^/]+)/records$`)
	adPrefPath = regexp.MustCompile(`^/api/gpos/[\w-]+/(drives|local-groups|printers|shortcuts)$`)
)

func (ad) Get(r *Request) any {
	w := newAdWorld(r)
	q := r.Query
	switch r.Path {
	case "/api/setup":
		return adSetup(r)
	case "/api/status":
		return adStatus(r)
	case "/api/time":
		return adTime(r)
	case "/api/domain":
		return w.domain()
	case "/api/domain/password-policy":
		return adPasswordPolicy()
	case "/api/domain/dbcheck":
		return adDBCheck(r)
	case "/api/ous":
		return w.tree(w.ous[0])
	case "/api/users":
		users := slices.DeleteFunc(slices.Clone(w.users), func(u *adUser) bool { return u.username == "krbtgt" && adParam(q, "all") != "1" })
		return adListOf(w, q, users, func(u *adUser) string { return u.ou },
			func(u *adUser) string { return strings.Join([]string{u.username, u.display, u.email(), u.upn()}, " ") }, (*adUser).data)
	case "/api/groups":
		groups := slices.DeleteFunc(slices.Clone(w.groups), func(g *adGroup) bool {
			kind, scope := adParam(q, "type"), adParam(q, "scope")
			return kind != "" && kind != "security" || scope != "" && g.scope != scope
		})
		return adListOf(w, q, groups, func(g *adGroup) string { return g.ou },
			func(g *adGroup) string { return strings.Join([]string{g.name, g.description, g.email}, " ") }, w.groupData)
	case "/api/computers":
		return adListOf(w, q, w.computers, func(c *adComputer) string { return c.ou },
			func(c *adComputer) string {
				return strings.Join([]string{c.name, c.dnsHostname(), c.description, c.os}, " ")
			}, (*adComputer).data)
	case "/api/gpos":
		list := L{}
		for _, g := range w.gpos {
			list = append(list, g.item())
		}
		return list
	case "/api/gpos/catalog":
		return adCatalog()
	case "/api/dns/zones":
		return adZones()
	case "/api/scripts":
		list := L{}
		for _, s := range adScripts() {
			list = append(list, M{"name": s.name, "size": len(s.content), "changed_at": w.ms(s.age)})
		}
		return list
	}

	if m := adItemPath.FindStringSubmatch(r.Path); m != nil {
		kind, id, sub := m[1], m[2], m[3]
		switch {
		case kind == "users" && sub == "":
			if u := w.userByID[id]; u != nil {
				return w.userDetails(u)
			}
		case kind == "groups" && sub == "":
			if g := w.groupByID[id]; g != nil {
				return w.groupDetails(g)
			}
		case kind == "computers" && sub == "":
			if c := w.computerByID[id]; c != nil {
				return c.details()
			}
		case kind == "ous" && sub == "gpo-inheritance":
			if w.ouByID[id] != nil {
				return w.inheritance(id)
			}
		case kind == "gpos" && sub == "":
			if g := w.gpoByID[id]; g != nil {
				return g.details()
			}
		case kind == "gpos" && sub != "" && sub != "gpo-inheritance":
			if g := w.gpoByID[id]; g != nil {
				return M{"items": g.prefs[sub]}
			}
		}
		return nil
	}
	if m := adZonePath.FindStringSubmatch(r.Path); m != nil {
		return adRecords(m[1], q.Get("type"), q.Get("q"))
	}
	if name, ok := strings.CutPrefix(r.Path, "/api/scripts/"); ok && name != "" && !strings.Contains(name, "\n") {
		for _, s := range adScripts() {
			if s.name == name {
				return M{"name": s.name, "changed_at": w.ms(s.age), "content": s.content, "size": len(s.content)}
			}
		}
	}
	return nil
}

func (ad) Write(r *Request) any {
	w := newAdWorld(r)
	body, path := r.Body, r.Path
	switch {
	case path == "/api/domain/password-policy":
		policy := adPasswordPolicy()
		for key := range policy {
			if v, ok := body[key]; ok {
				policy[key] = v
			}
		}
		return policy
	case path == "/api/time":
		servers := L{}
		for _, v := range adList(body["servers"]) {
			servers = append(servers, adString(v))
		}
		t := adTime(r)
		t["servers"] = servers
		return t
	case path == "/api/domain/dbcheck":
		return created(M{"running": true})
	case path == "/api/computers/odj":
		return w.offlineJoin(body)
	case r.Method == http.MethodPut && adPrefPath.MatchString(path):
		return w.savedPreferences(adPrefPath.FindStringSubmatch(path)[1], body["items"])
	case r.Method == http.MethodPost && path == "/api/ous":
		parent := w.ouByID[adString(body["parent_id"])]
		if parent == nil {
			parent = w.ous[0]
		}
		name := adString(body["name"])
		child := strings.TrimLeft(parent.path+"/"+name, "/")
		return created(M{"id": adOUID(child), "name": name, "dn": "OU=" + name + "," + adOUDN(parent.path), "type": "ou",
			"description": adString(body["description"]), "path": child, "parent_id": parent.id,
			"protected": false, "block_inheritance": false, "children": L{}})
	case r.Method == http.MethodPost && path == "/api/users":
		username := adString(body["username"])
		display := adString(body["display_name"])
		if !adTruthy(body["display_name"]) {
			display = adTrim(adString(body["given_name"]) + " " + adString(body["surname"]))
		}
		return created(M{"id": adUserID(username), "username": username, "display_name": display})
	case r.Method == http.MethodPost && path == "/api/groups":
		name := adString(body["name"])
		return created(M{"id": adGroupID(name), "name": name})
	case r.Method == http.MethodPost && path == "/api/gpos":
		name := adString(body["name"])
		return created(M{"id": adGPOID(name), "name": name, "links": L{}})
	case r.Method == http.MethodDelete, strings.HasSuffix(path, "/unlock"), strings.HasSuffix(path, "/password"):
		return noContent
	}
	return M{"ok": true}
}

// offlineJoin is the answer of the offline domain join for PK95 File.
func (w *adWorld) offlineJoin(body M) M {
	name := adString(body["name"])
	if body["name"] == nil {
		name = adFileServer
	}
	name = adUpper(name)
	c := w.computerByID[adComputerID(name)]
	computer := M{"id": adComputerID(name), "name": name}
	if c != nil {
		computer = c.details()
	}
	return M{
		"computer": computer, "created": c == nil,
		"odj":    base64.StdEncoding.EncodeToString([]byte("PK95-DEMO-ODJ:" + name + ":" + adRealm + ":" + adMD5(name))),
		"domain": M{"realm": adRealm, "netbios_domain": adNetBIOS, "dc": M{"hostname": adDCHost, "ip": adDCIP}},
	}
}

// ---- domain, status, time -----------------------------------------------------------------

func adSetup(r *Request) M {
	done := adMS(r, 92*adDay)
	return M{
		"state": "ready", "error": "", "started_at": done - 71000, "finished_at": done, "log": L{},
		"defaults": M{"hostname": adDCHost, "host_ips": L{adDCIP}, "dns_forwarder": "127.0.0.1"},
		"domain":   M{"realm": adRealm, "netbios_domain": adNetBIOS, "hostname": adDCHost, "host_ip": adDCIP},
	}
}

func adStatus(r *Request) M {
	started := adMS(r, 26*adDay)
	return M{
		"version": adVersion, "core_mode": true, "state": "ready", "started_at": started,
		"samba": M{"state": "running", "pid": 41, "since": started + 3000, "restarts": 0, "last_exit": "",
			"services": M{"ldap": true, "kerberos": true, "smb": true, "dns": true}},
		"ntp":    adNTP(r),
		"domain": M{"realm": adRealm, "netbios_domain": adNetBIOS, "hostname": adDCHost, "host_ip": adDCIP},
	}
}

// adNTP is the ntp object of the status and the domain, with the compact clock.
func adNTP(r *Request) M {
	t, clock := adTime(r), M{}
	for _, key := range []string{"now", "offset_ms", "source", "synchronized", "status", "message"} {
		clock[key] = t[key]
	}
	return M{"running": true, "available": true, "message": "", "time": clock}
}

func adTime(r *Request) M {
	source := func(address, name string, stratum int, selected bool, offset float64, lastRx int) M {
		return M{"address": address, "name": name, "stratum": stratum, "reachable": true, "selected": selected, "offset_ms": offset, "last_rx_s": lastRx}
	}
	return M{
		"now":     r.Now.Format("2006-01-02T15:04:05.000Z"),
		"servers": L{"de.pool.ntp.org", "ptbtime1.ptb.de"},
		"sources": L{
			source("192.0.2.123", "de.pool.ntp.org", 2, true, 1.4, 33),
			source("198.51.100.17", "de.pool.ntp.org", 2, false, 2.9, 41),
			source("203.0.113.40", "de.pool.ntp.org", 3, false, -0.8, 58),
			source("192.0.2.108", "ptbtime1.ptb.de", 1, false, 1.6, 27),
		},
		"synchronized": true, "offset_ms": 1.4, "source": "de.pool.ntp.org", "status": "ok", "message": "",
		"serving": M{"running": true, "available": true, "message": ""},
	}
}

func (w *adWorld) domain() M {
	ous, users := 0, 0
	for _, o := range w.ous {
		if o.kind == "ou" {
			ous++
		}
	}
	for _, u := range w.users {
		if u.username != "krbtgt" {
			users++
		}
	}
	fsmo := M{}
	for _, role := range []string{"schema", "naming", "pdc", "rid", "infrastructure", "domain_dns", "forest_dns"} {
		fsmo[role] = adDCHost
	}
	return M{
		"realm": adRealm, "kerberos_realm": strings.ToUpper(adRealm), "netbios_domain": adNetBIOS, "base_dn": adBaseDN, "sid": adDomainSID,
		"dc":           M{"hostname": adDCHost, "fqdn": adDCHost + "." + adRealm, "ip": adDCIP},
		"domain_level": "2008_R2", "forest_level": "2008_R2", "samba_version": "4.22.3-Debian", "fsmo": fsmo,
		"upn_suffixes":  L{adRealm},
		"counts":        M{"users": users, "groups": len(w.groups), "computers": len(w.computers), "ous": ous, "gpos": len(w.gpos)},
		"dns_forwarder": "127.0.0.1", "dns_port": 5300, "ntp": adNTP(w.r), "warnings": L{},
		"resolver": M{"ok": true, "nameserver": "127.0.0.1", "message": ""},
		"idmap":    M{"xid_range": L{20000, 59999}, "rfc2307_range": L{10000, 19999}, "next_xid": 20087, "allocated": 87, "ok": true, "message": ""},
	}
}

func adPasswordPolicy() M {
	return M{"min_length": 10, "complexity": true, "history_length": 24, "max_age_days": 180, "min_age_days": 1,
		"lockout_threshold": 5, "lockout_duration_minutes": 15, "lockout_window_minutes": 15}
}

// adDBCheck is the daily check at 03:30 local time, last night.
func adDBCheck(r *Request) M {
	now := r.Now.In(format.Zone)
	at := time.Date(now.Year(), now.Month(), now.Day(), 3, 30, 0, 0, format.Zone)
	if at.After(now) {
		at = time.Date(now.Year(), now.Month(), now.Day()-1, 3, 30, 0, 0, format.Zone)
	}
	started := at.UnixMilli()
	return M{"running": false, "fix": false, "started_at": started, "finished_at": started + 14200, "ok": true, "errors": 0,
		"output": "Checking 4127 objects\nChecked 4127 objects (0 errors)\n"}
}

// ---- helpers --------------------------------------------------------------------------------

// adParam is a query parameter; one that is given twice matches nothing.
func adParam(q url.Values, key string) string {
	if len(q[key]) > 1 {
		return "\x00"
	}
	return q.Get(key)
}

// adMS is the time that many seconds before now, in milliseconds since 1970.
func adMS(r *Request, seconds int) int64 { return r.agoUnix(seconds) * 1000 }

// adID is the id of an object of the demo, shaped like a version 4 UUID.
func adID(key string) string {
	h := adMD5("pk95-demo-ad:" + key)
	return h[:8] + "-" + h[8:12] + "-4" + h[13:16] + "-a" + h[17:20] + "-" + h[20:32]
}

func adMD5(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func adOUID(path string) string       { return adID("ou:" + path) }
func adUserID(username string) string { return adID("user:" + adLower(username)) }
func adGroupID(name string) string    { return adID("group:" + name) }
func adComputerID(name string) string { return adID("computer:" + adUpper(name)) }
func adGPOID(name string) string {
	switch name {
	case "Default Domain Policy":
		return "31b2f340-016d-11d2-945f-00c04fb984f9"
	case "Default Domain Controllers Policy":
		return "6ac1786c-016f-11d2-945f-00c04fb984f9"
	}
	return adID("gpo:" + name)
}

// adOUDN is the distinguished name of a container path below the domain.
func adOUDN(path string) string {
	if path == "" {
		return adBaseDN
	}
	parts := strings.Split(path, "/")
	slices.Reverse(parts)
	for i, p := range parts {
		prefix := "OU="
		if p == "Users" || p == "Computers" || p == "Builtin" {
			prefix = "CN="
		}
		parts[i] = prefix + p
	}
	return strings.Join(parts, ",") + "," + adBaseDN
}

// adLower and adUpper change ASCII letters only, as the directory does.
func adLower(s string) string { return strings.Map(adCase('A', 'Z', 32), s) }
func adUpper(s string) string { return strings.Map(adCase('a', 'z', -32), s) }

func adCase(from, to rune, shift rune) func(rune) rune {
	return func(r rune) rune {
		if r >= from && r <= to {
			return r + shift
		}
		return r
	}
}

// adCompare compares two texts without regard to ASCII case.
func adCompare(a, b string) int { return strings.Compare(adLower(a), adLower(b)) }

var adSortKey = strings.NewReplacer("Ä", "A", "Ö", "O", "Ü", "U", "ä", "a", "ö", "o", "ü", "u", "ß", "ss")

// adMerge returns a copy of base with the fields of extra on top.
func adMerge(base, extra M) M {
	out := maps.Clone(base)
	maps.Copy(out, extra)
	return out
}
