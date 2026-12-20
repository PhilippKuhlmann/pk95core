package demo

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	adFileShare = `\\` + adFileServer
	adNetlogon  = `\\` + adRealm + `\NETLOGON`
	adIntranet  = "https://wiki.muster.example"
)

// adLink links a GPO to a container; order is its place among the links of that container.
type adLink struct {
	path              string
	order             int
	enforced, enabled bool
}

// adPref is an item of a preferences list. target is the department group it applies to ("" = everyone),
// not turns that around.
type adPref struct {
	fields M
	age    int // days since it changed
	target string
	not    bool
}

type adGPODef struct {
	name           string
	links          []adLink
	status         string
	computer, user int // version
	age            int // days since it changed
	settings       M
	prefs          map[string][]adPref
	security       int // version of the security settings of the computer, 0 = none
}

// adPrefDefaults are the fields every item of a list has besides its own.
var adPrefDefaults = map[string]M{
	"drives":    {"first_available": false, "action": "update", "reconnect": true, "visibility": "unchanged"},
	"printers":  {"action": "update"},
	"shortcuts": {"arguments": "", "icon_path": "", "icon_index": 0, "action": "update"},
}

var adGPODefs = []adGPODef{
	{name: "Default Domain Policy", links: []adLink{{"", 2, false, true}}, status: "enabled", computer: 6, age: 92, security: 3},
	{name: "Default Domain Controllers Policy", links: []adLink{{"Domain Controllers", 1, false, true}}, status: "enabled", computer: 2, age: 92, security: 11},
	{name: "Kennwortrichtlinie", links: []adLink{{"", 1, true, true}}, status: "enabled", computer: 9, user: 2, age: 41,
		settings: M{"screen_lock_minutes": 10, "hide_last_username": true}, security: 7},
	{name: "Basisschutz Clients", links: []adLink{{"Computer", 1, false, true}}, status: "user_disabled", computer: 14, age: 9,
		settings: M{
			"firewall_enabled": true, "defender_realtime": true, "defender_pua": true, "autorun_off": true,
			"llmnr_off": true, "netbios_off": true, "rdp_allow": true, "rdp_require_nla": true,
			"consumer_features_off": true, "telemetry_level": 1,
			"edge_homepage": adIntranet, "edge_startup_urls": adIntranet + "\nhttps://nextcloud.muster.example", "edge_password_manager_off": true,
			"logon_banner_title": "Muster GmbH – Hinweis zur Nutzung",
			"logon_banner_text":  "Dieses Gerät ist nur für Beschäftigte der Muster GmbH bestimmt. Anmeldungen werden protokolliert. Bei Fragen: IT, Durchwahl -150.",
			"startup_scripts":    L{M{"path": adNetlogon + `\inventar.ps1`, "parameters": "-Ziel " + adFileShare + `\Allgemein\IT\Inventar`}},
		},
		prefs: map[string][]adPref{"local-groups": {
			{fields: M{"group": "administrators", "members": []string{"IT-Admins", "Domain Admins"}, "remove_other_users": true, "remove_other_groups": false}, age: 9},
			{fields: M{"group": "remote_desktop_users", "members": []string{"IT-Admins"}, "remove_other_users": false, "remove_other_groups": false}, age: 30},
		}}},
	{name: "Windows Update", links: []adLink{{"Computer", 2, false, true}, {"Server", 1, false, true}}, status: "user_disabled", computer: 5, age: 63,
		settings: M{"windows_update_mode": "auto", "windows_update_day": 0, "windows_update_hour": 12}},
	{name: "Energie Notebooks", links: []adLink{{"Computer/Notebooks", 1, false, true}}, status: "user_disabled", computer: 3, age: 55,
		settings: M{"display_off_ac_minutes": 15, "display_off_dc_minutes": 5, "sleep_ac_minutes": 60, "sleep_dc_minutes": 20}},
	{name: "USB-Speicher sperren", links: []adLink{{"Computer/Arbeitsplätze", 1, false, false}}, status: "enabled", computer: 2, age: 17,
		settings: M{"removable_storage_deny": true}},
	{name: "Netzlaufwerke", links: []adLink{{"Benutzer", 1, false, true}}, status: "computer_disabled", user: 8, age: 12,
		prefs: map[string][]adPref{"drives": {
			{fields: M{"letter": "G", "path": adFileShare + `\Allgemein`, "label": "Allgemein"}, age: 80},
			{fields: M{"letter": "S", "path": adFileShare + `\Scans`, "label": "Scans"}, age: 80},
			{fields: M{"letter": "B", "path": adFileShare + `\Buchhaltung`, "label": "Buchhaltung"}, age: 79, target: "Buchhaltung"},
			{fields: M{"letter": "T", "path": adFileShare + `\Technik`, "label": "Technik"}, age: 12, target: "Technik"},
		}}},
	{name: "Laufwerke Vertrieb", links: []adLink{{"Benutzer", 2, false, true}}, status: "enabled", user: 4, age: 6,
		prefs: map[string][]adPref{"drives": {
			{fields: M{"letter": "V", "path": adFileShare + `\Vertrieb`, "label": "Vertrieb"}, age: 78, target: "Vertrieb"},
			{fields: M{"letter": "P", "path": adFileShare + `\Vertrieb\Preislisten`, "label": "Preislisten", "action": "replace"}, age: 6, target: "Vertrieb"},
		}}},
	{name: "Drucker EG", links: []adLink{{"Benutzer", 3, false, true}}, status: "enabled", user: 3, age: 21,
		prefs: map[string][]adPref{"printers": {
			{fields: M{"path": adFileShare + `\Drucker-EG`, "default": true}, age: 21, target: "Technik", not: true},
			{fields: M{"path": adFileShare + `\Farbe-EG`, "default": false}, age: 70},
		}}},
	{name: "Drucker OG", links: []adLink{{"Benutzer", 4, false, true}}, status: "enabled", user: 2, age: 70,
		prefs: map[string][]adPref{"printers": {
			{fields: M{"path": adFileShare + `\Drucker-OG`, "default": true}, age: 70, target: "Technik"},
		}}},
	{name: "Desktop und Verknüpfungen", links: []adLink{{"Benutzer", 5, false, true}}, status: "enabled", user: 11, age: 2,
		settings: M{
			"wallpaper_path": adNetlogon + `\hintergrund.jpg`, "wallpaper_style": "fill", "deny_registry_tools": true,
			"logon_scripts": L{M{"path": adNetlogon + `\logon.bat`, "parameters": ""}, M{"path": adNetlogon + `\signatur.ps1`, "parameters": ""}},
		},
		prefs: map[string][]adPref{"shortcuts": {
			{fields: adShortcut("Intranet", "url", adIntranet, "desktop"), age: 75},
			{fields: adShortcut("Nextcloud", "url", "https://nextcloud.muster.example", "desktop"), age: 75},
			{fields: adShortcut("Passwort-Tresor", "url", "https://vault.muster.example", "desktop"), age: 40},
			{fields: adShortcut("Allgemein", "file", adFileShare+`\Allgemein`, "desktop"), age: 75},
			{fields: adShortcut("Paperless", "url", "https://paperless.muster.example", "start_menu"), age: 2, target: "Buchhaltung"},
			{fields: adShortcut("Gitea", "url", "https://git.muster.example", "start_menu"), age: 33, target: "Technik"},
			{fields: adShortcut("Status der Dienste", "url", "https://status.muster.example", "start_menu"), age: 33},
		}}},
}

func adShortcut(name, kind, target, location string) M {
	return M{"name": name, "target_type": kind, "target_path": target, "location": location}
}

type adGPO struct {
	w       *adWorld
	def     adGPODef
	id      string
	created int64
	changed int64
	prefs   map[string]L // the items of each list in the API shape
	builtin bool
}

func (w *adWorld) buildGPOs() {
	for _, def := range adGPODefs {
		rng := newRandom("ad:gpo:" + def.name)
		g := &adGPO{w: w, def: def, id: adGPOID(def.name), builtin: strings.HasPrefix(def.name, "Default Domain"), prefs: map[string]L{}}
		created := 92
		if !g.builtin {
			created = max(def.age, rng.Int(def.age, 88))
		}
		g.created = w.ms(created * adDay)
		g.changed = w.ms(def.age*adDay - rng.Int(0, 6*3600))
		for _, list := range []string{"drives", "local-groups", "printers", "shortcuts"} {
			g.prefs[list] = L{}
			for i, p := range def.prefs[list] {
				g.prefs[list] = append(g.prefs[list], w.preference(list, def.name, i, p))
			}
		}
		w.gpos = append(w.gpos, g)
		w.gpoByID[g.id] = g
	}
	slices.SortStableFunc(w.gpos, func(a, b *adGPO) int { return adCompare(a.def.name, b.def.name) })
}

// groupTarget is the filter of a preference item.
func (w *adWorld) groupTarget(group string, not bool) any {
	if group == "" {
		return nil
	}
	return M{"group_id": adGroupID(group), "group_name": group, "not": not}
}

// preference is an item of a preferences list in the API shape.
func (w *adWorld) preference(list, gpo string, index int, p adPref) M {
	item := M{"uid": "{" + strings.ToUpper(adID(fmt.Sprintf("gpp:%s:%s:%d", gpo, list, index))) + "}"}
	maps.Copy(item, adPrefDefaults[list])
	maps.Copy(item, p.fields)
	if names, ok := p.fields["members"].([]string); ok {
		members := L{}
		for _, name := range names {
			members = append(members, M{"id": adGroupID(name), "name": adNetBIOS + `\` + name, "kind": "group", "action": "add"})
		}
		item["members"] = members
	}
	item["target"] = w.groupTarget(p.target, p.not)
	item["changed_at"] = w.ms(p.age*adDay + index*300)
	item["readonly"], item["warning"] = false, ""
	return item
}

func (g *adGPO) link(l adLink) M {
	ou := g.w.ouByID[adOUID(l.path)]
	return M{"target_id": ou.id, "target_name": ou.name, "target_type": ou.kind, "target_path": ou.path,
		"enabled": l.enabled, "enforced": l.enforced, "order": l.order}
}

// item is the GPO as the list shows it.
func (g *adGPO) item() M {
	links := L{}
	for _, l := range g.def.links {
		links = append(links, g.link(l))
	}
	count := func(list string) int { return len(g.prefs[list]) }
	return M{
		"id": g.id, "guid": "{" + strings.ToUpper(g.id) + "}", "name": g.def.name, "status": g.def.status, "builtin": g.builtin,
		"created_at": g.created, "changed_at": g.changed, "version": M{"computer": g.def.computer, "user": g.def.user},
		"links": links, "sysvol_ok": true, "drive_count": count("drives"),
		"preference_counts": M{"drives": count("drives"), "local_groups": count("local-groups"), "printers": count("printers"), "shortcuts": count("shortcuts")},
	}
}

func (g *adGPO) details() M {
	settings := M{}
	for _, c := range adCatalog() {
		settings[c.(M)["key"].(string)] = nil
	}
	maps.Copy(settings, g.def.settings)
	extensions := L{}
	if g.def.security > 0 {
		extensions = L{"Sicherheit"}
	}
	return adMerge(g.item(), M{"settings": settings,
		"other_settings": M{"computer": g.def.security, "user": 0, "extensions": extensions}})
}

// inheritance is the resulting GPO order for objects in a container, as the tab "Gruppenrichtlinienvererbung".
func (w *adWorld) inheritance(ouID string) M {
	var chain []*adOU
	for id := ouID; id != ""; id = w.ouByID[id].parentID {
		chain = append(chain, w.ouByID[id])
	}
	type entry struct {
		level int
		from  *adOU
		gpo   *adGPO
		link  adLink
	}
	// the links of a container by link order
	linksOn := func(container *adOU) []entry {
		var out []entry
		for _, g := range w.gpos {
			for _, l := range g.def.links {
				if adOUID(l.path) == container.id && l.enabled && g.def.status != "disabled" {
					out = append(out, entry{from: container, gpo: g, link: l})
				}
			}
		}
		slices.SortStableFunc(out, func(a, b entry) int { return a.link.order - b.link.order })
		return out
	}

	var enforced, normal []entry
	blocked := false
	for level, container := range chain {
		for _, e := range linksOn(container) {
			e.level = level
			if e.link.enforced {
				enforced = append(enforced, e)
			} else if !blocked {
				normal = append(normal, e)
			}
		}
		blocked = blocked || container.block
	}
	// enforced: the domain first (the highest level), then down
	slices.SortStableFunc(enforced, func(a, b entry) int { return b.level - a.level })

	items := L{}
	for i, e := range slices.Concat(enforced, normal) {
		items = append(items, M{"precedence": i + 1, "gpo_id": e.gpo.id, "name": e.gpo.def.name, "from_id": e.from.id,
			"from_name": e.from.name, "enforced": e.link.enforced, "enabled": true})
	}
	return M{"block_inheritance": w.ouByID[ouID].block, "items": items}
}

// savedPreferences is the answer of PUT /api/gpos/{id}/<list>: the items with uid, group names and changed_at.
func (w *adWorld) savedPreferences(list string, items any) M {
	out := L{}
	for i, v := range adList(items) {
		item := adObject(v)
		if uid := item["uid"]; adTruthy(uid) {
			item["uid"] = adString(uid)
		} else {
			item["uid"] = "{" + strings.ToUpper(adID(fmt.Sprintf("gpp:new:%s:%d:%s", list, i, adJSON(item)))) + "}"
		}
		var target any
		switch t := item["target"].(type) {
		case M, []any:
			obj := adObject(t)
			name := ""
			if g := w.groupByID[adString(obj["group_id"])]; g != nil {
				name = g.name
			}
			obj["group_name"] = name
			target = obj
		}
		item["target"] = target
		if list == "local-groups" {
			item["members"] = adMap(item["members"], func(m any) any {
				member := adObject(m)
				id := adString(member["id"])
				name, kind := id, "user"
				if g := w.groupByID[id]; g != nil {
					name, kind = g.name, "group"
				} else if u := w.userByID[id]; u != nil {
					name = u.username
				}
				action := "add"
				if member["action"] != nil {
					action = adString(member["action"])
				}
				return M{"id": id, "name": adNetBIOS + `\` + name, "kind": kind, "action": action}
			})
		}
		if at := item["changed_at"]; adTruthy(at) {
			item["changed_at"] = adInt(at)
		} else {
			item["changed_at"] = w.r.Now.UnixMilli()
		}
		item["readonly"], item["warning"] = false, ""
		out = append(out, item)
	}
	return M{"items": out, "version": M{"computer": 1, "user": 1}}
}
