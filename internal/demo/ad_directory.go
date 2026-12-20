package demo

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// adWorld is the directory as of one request.
type adWorld struct {
	r            *Request
	ous          []*adOU
	ouByID       map[string]*adOU
	users        []*adUser // sorted by display name
	userByID     map[string]*adUser
	groups       []*adGroup
	groupByID    map[string]*adGroup
	computers    []*adComputer
	computerByID map[string]*adComputer
	gpos         []*adGPO // sorted by name
	gpoByID      map[string]*adGPO
	members      map[string][]string // group name → direct members
}

func (w *adWorld) ms(seconds int) int64 { return adMS(w.r, seconds) }

func newAdWorld(r *Request) *adWorld {
	w := &adWorld{r: r, ouByID: map[string]*adOU{}, userByID: map[string]*adUser{}, groupByID: map[string]*adGroup{},
		computerByID: map[string]*adComputer{}, gpoByID: map[string]*adGPO{}, members: map[string][]string{}}

	for _, o := range adOUs {
		ou := &adOU{id: adOUID(o.path), name: adRealm, dn: adBaseDN, kind: o.kind, description: o.description, path: o.path,
			protected: o.kind != "ou" || o.path == "Domain Controllers", block: o.block}
		if o.path != "" {
			parent := ""
			if i := strings.LastIndex(o.path, "/"); i >= 0 {
				parent = o.path[:i]
			}
			ou.name, ou.dn, ou.parentID = o.path[strings.LastIndex(o.path, "/")+1:], adOUDN(o.path), adOUID(parent)
		}
		w.ous = append(w.ous, ou)
		w.ouByID[ou.id] = ou
	}

	for group, refs := range adMembers {
		w.members[group] = slices.Clone(refs)
	}
	for _, a := range adAccounts {
		w.addUser(a.username, a.given, a.surname, a.description, a.display, a.ou, a.rid, a.flags)
	}
	for i, p := range adPeople {
		flags := adStaff | adStaffFlags[p.username]
		w.addUser(p.username, p.given, p.surname, p.description, p.given+" "+p.surname, "Benutzer", 1110+i, flags)
		if p.groups != "" {
			for _, group := range strings.Split(p.groups, ",") {
				w.members[group] = append(w.members[group], "u:"+p.username)
			}
		}
	}
	slices.SortStableFunc(w.users, func(a, b *adUser) int { return adCompare(adSortKey.Replace(a.display), adSortKey.Replace(b.display)) })

	for _, g := range adGroups {
		group := &adGroup{name: g.name, description: g.description, email: g.email, scope: g.scope, ou: g.ou, rid: g.rid, builtin: g.builtin}
		w.groups = append(w.groups, group)
		w.groupByID[adGroupID(g.name)] = group
	}

	for _, c := range adComputers {
		rng := newRandom("ad:computer:" + c.name)
		computer := &adComputer{name: c.name, ou: c.ou, os: c.os, osVersion: c.osVersion, description: c.description, rid: c.rid}
		switch c.name {
		case "SRV-DC01", "SRV-FILE01":
			computer.lastLogon = w.ms(rng.Int(2*3600, 5*adDay))
		case "PC-TECHNIK2":
			computer.lastLogon = w.ms(3*3600 + 1200)
		default:
			computer.lastLogon = w.ms(rng.Int(15*60, 4*adDay))
		}
		switch c.name {
		case "SRV-DC01":
			computer.created = w.ms(92 * adDay)
		case "SRV-FILE01":
			computer.created = w.ms(91 * adDay)
		case "PC-TECHNIK2":
			computer.created = w.ms(4 * 3600)
		default:
			computer.created = w.ms(rng.Int(60, 88) * adDay)
		}
		w.computers = append(w.computers, computer)
		w.computerByID[adComputerID(c.name)] = computer
	}

	w.buildGPOs()
	for _, g := range w.groups {
		g.memberCount = len(w.groupMembers(g.name))
	}
	return w
}

func (w *adWorld) addUser(username, given, surname, description, display, ou string, rid int, flags adFlag) {
	rng := newRandom("ad:user:" + username)
	u := &adUser{username: username, given: given, surname: surname, description: description, display: display, ou: ou, rid: rid, flags: flags}
	switch {
	case flags&adNeverLoggedOn != 0:
	case !u.enabled():
		u.lastLogon = w.ms(rng.Int(60, 75) * adDay)
	case username == "Administrator":
		u.lastLogon = w.ms(12*adDay + 3600)
	case username == "svc-scanner":
		u.lastLogon = w.ms(rng.Int(10*60, 3*3600))
	default:
		u.lastLogon = w.ms(rng.Int(20*60, 3*adDay))
	}
	switch {
	case flags&adBuiltin != 0:
		u.created = 92 * adDay
	case username == "e.vogel":
		u.created = 2*adDay + 5*3600
	default:
		u.created = rng.Int(85, 91) * adDay
	}
	w.users = append(w.users, u)
	w.userByID[adUserID(username)] = u
}

// adListOf is {items, total} with the search, ou_id and recursive parameters the list routes know.
func adListOf[T any](w *adWorld, q url.Values, items []T, ou, text func(T) string, data func(T) M) M {
	search := strings.ToLower(adTrim(q.Get("search")))
	ouID := q.Get("ou_id")
	in := w.ouByID[ouID]
	recursive := adParam(q, "recursive") == "1"

	out := L{}
	for _, item := range items {
		if search != "" && !strings.Contains(strings.ToLower(text(item)), search) {
			continue
		}
		if ouID != "" {
			path := ou(item)
			if in == nil || path != in.path && !(recursive && (in.path == "" || strings.HasPrefix(path+"/", in.path+"/"))) {
				continue
			}
		}
		out = append(out, data(item))
	}
	return M{"items": out, "total": len(out)}
}

// tree is an OU with its children, sorted by name.
func (w *adWorld) tree(o *adOU) M {
	var children []*adOU
	for _, c := range w.ous {
		if c.parentID == o.id && c.id != o.id {
			children = append(children, c)
		}
	}
	slices.SortStableFunc(children, func(a, b *adOU) int { return adCompare(a.name, b.name) })
	list := L{}
	for _, c := range children {
		list = append(list, w.tree(c))
	}
	return adMerge(o.data(), M{"children": list})
}

// groupMembers are the direct members of a group as references, with the accounts that have it as their
// primary group ("p:" prefix).
func (w *adWorld) groupMembers(group string) []string {
	refs := slices.Clone(w.members[group])
	switch group {
	case "Domain Users":
		for _, u := range w.users {
			if u.username != "Guest" {
				refs = append(refs, "p:u:"+u.username)
			}
		}
	case "Domain Guests":
		refs = append(refs, "p:u:Guest")
	case "Domain Computers", "Domain Controllers":
		for _, c := range w.computers {
			if c.isDC() == (group == "Domain Controllers") {
				refs = append(refs, "p:c:"+c.name)
			}
		}
	}
	return refs
}

// member is a reference as the API shows it, nil when it points nowhere.
func (w *adWorld) member(ref string) M {
	ref, primary := strings.CutPrefix(ref, "p:")
	kind, name, _ := strings.Cut(ref, ":")
	var out M
	switch kind {
	case "u":
		if u := w.userByID[adUserID(name)]; u != nil {
			out = M{"id": adUserID(name), "name": u.display, "username": u.username, "kind": "user", "builtin": u.flags&adBuiltin != 0}
		}
	case "g":
		if g := w.groupByID[adGroupID(name)]; g != nil {
			out = M{"id": adGroupID(name), "name": g.name, "kind": "group", "builtin": g.builtin}
		}
	case "c":
		if c := w.computerByID[adComputerID(name)]; c != nil {
			out = M{"id": adComputerID(name), "name": c.name, "username": c.name + "$", "kind": "computer", "builtin": false}
		}
	}
	if out != nil && primary {
		out["primary"] = true
	}
	return out
}

// memberOf are the names of the groups a reference is a direct member of, sorted.
func (w *adWorld) memberOf(ref string) []string {
	var out []string
	for group, refs := range w.members {
		if slices.Contains(refs, ref) {
			out = append(out, group)
		}
	}
	slices.Sort(out)
	return out
}

func (w *adWorld) groupData(g *adGroup) M {
	return M{
		"id": adGroupID(g.name), "name": g.name, "description": g.description, "email": g.email, "type": "security", "scope": g.scope,
		"ou_id": adOUID(g.ou), "ou_path": g.ou, "member_count": g.memberCount, "sid": g.sid(), "builtin": g.builtin, "protected": g.builtin,
	}
}

func (w *adWorld) userDetails(u *adUser) M {
	rng := newRandom("ad:user-details:" + u.username)
	created := w.ms(u.created)
	passwordSet := created
	if u.username != "e.vogel" {
		passwordSet = w.ms(min(u.created, rng.Int(3, 170)*adDay))
	}
	changedAt, badPasswords, lockedAt := w.ms(9*3600), 5, w.ms(9*3600)
	if !u.locked() {
		changedAt, badPasswords, lockedAt = w.ms(rng.Int(1, 20)*adDay), 0, 0
		if rng.Int(0, 9) == 0 {
			badPasswords = 1
		}
	}
	home, drive, script := "", "", ""
	if u.flags&adStaff != 0 {
		home, drive, script = `\\`+adFileServer+`\home\`+u.username, "H:", "logon.bat"
	}
	primary := "Domain Users"
	if u.username == "Guest" {
		primary = "Domain Guests"
	}
	groups := L{}
	for _, name := range w.memberOf("u:" + u.username) {
		groups = append(groups, w.groupByID[adGroupID(name)].ref())
	}
	return adMerge(u.data(), M{
		"dn": "CN=" + u.display + "," + adOUDN(u.ou), "sid": adDomainSID + "-" + strconv.Itoa(u.rid), "created_at": created,
		"changed_at": changedAt, "password_last_set": passwordSet, "bad_password_count": badPasswords, "locked_at": lockedAt,
		"profile_path": "", "home_directory": home, "home_drive": drive, "script_path": script,
		"primary_group": M{"id": adGroupID(primary), "name": primary}, "groups": groups,
	})
}

func (w *adWorld) groupDetails(g *adGroup) M {
	members := []M{}
	for _, ref := range w.groupMembers(g.name) {
		if m := w.member(ref); m != nil {
			members = append(members, m)
		}
	}
	// groups first, then by name
	rank := func(m M) int {
		if m["kind"] == "group" {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(members, func(a, b M) int {
		if c := rank(a) - rank(b); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(adSortKey.Replace(a["name"].(string))), strings.ToLower(adSortKey.Replace(b["name"].(string))))
	})
	list := L{}
	for _, m := range members {
		list = append(list, m)
	}

	var effective []*adUser
	w.collectUsers(g.name, map[string]bool{}, &effective)
	slices.SortStableFunc(effective, func(a, b *adUser) int { return adCompare(adSortKey.Replace(a.display), adSortKey.Replace(b.display)) })
	users := L{}
	for _, u := range effective {
		users = append(users, M{"id": adUserID(u.username), "name": u.display, "username": u.username})
	}

	memberOf := L{}
	for _, name := range w.memberOf("g:" + g.name) {
		memberOf = append(memberOf, M{"id": adGroupID(name), "name": name})
	}
	return adMerge(w.groupData(g), M{"dn": "CN=" + g.name + "," + adOUDN(g.ou), "members": list, "member_of": memberOf, "effective_users": users})
}

// collectUsers adds the users of a group and of the groups in it, in the order they are found.
func (w *adWorld) collectUsers(group string, seen map[string]bool, out *[]*adUser) {
	if seen[group] {
		return
	}
	seen[group] = true
	for _, ref := range w.groupMembers(group) {
		kind, name, _ := strings.Cut(strings.TrimPrefix(ref, "p:"), ":")
		if kind == "g" {
			w.collectUsers(name, seen, out)
		} else if u := w.userByID[adUserID(name)]; kind == "u" && u != nil && !slices.Contains(*out, u) {
			*out = append(*out, u)
		}
	}
}
