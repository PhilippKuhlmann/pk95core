// Package directory shows the pages of PK95 AD: the domain with its setup, users, groups, computers, the tree
// of organizational units, group policies, the DNS of the domain and the logon scripts.
package directory

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 AD"

// Register adds the pages.
func Register(h *modules.Host) {
	modules.Add(h, "ad", "domain", func() *domainPage {
		return &domainPage{Page: h.Page(modules.Head{Title: "Domäne", Lines: 1}, ui.SkTiles(4, "grid-cols-1 md:grid-cols-2 xl:grid-cols-4", "h-20"),
			ui.SkPanel("h-28"), ui.SkPanel("h-48"), ui.SkPanel("h-36"), ui.SkCards(4, "h-40", "lg:grid-cols-2"))}
	}, modules.Actions[*domainPage]{
		"startSetup": (*domainPage).startSetup, "saveForwarder": (*domainPage).saveForwarder, "savePolicy": (*domainPage).savePolicy, "runDbcheck": (*domainPage).runDbcheck,
		"addDnsForward": (*domainPage).addDNSForward, "addServer": (*domainPage).addServer, "removeServer": (*domainPage).removeServer, "saveServers": (*domainPage).saveServers,
		"usePk95Time": (*domainPage).usePK95Time,
	})
	modules.Add(h, "ad", "users", func() *users {
		return &users{page: page{Page: h.Page(modules.Head{Title: "Benutzer", Lines: 1, Buttons: 1}, ui.SkFilters(2, ""), ui.SkTable(8, 5, 2))}}
	}, modules.Actions[*users]{
		"create": (*users).create, "edit": (*users).edit, "cancel": (*users).cancel, "save": (*users).save,
		"toggle": (*users).toggle, "unlock": (*users).unlock, "delete": (*users).delete,
		"password": (*users).password, "savePassword": (*users).savePassword, "resetFilters": (*users).resetFilters,
	})
	modules.Add(h, "ad", "groups", func() *groups {
		return &groups{page: page{Page: h.Page(modules.Head{Title: "Gruppen", Lines: 1, Buttons: 1}, ui.SkFilters(4, ""), ui.SkTable(8, 5, 2))}}
	}, modules.Actions[*groups]{
		"create": (*groups).create, "edit": (*groups).edit, "cancel": (*groups).cancel, "save": (*groups).save, "delete": (*groups).delete,
		"resetFilters": (*groups).resetFilters,
	})
	modules.Add(h, "ad", "computers", func() *computers {
		return &computers{page: page{Page: h.Page(modules.Head{Title: "Computer", Lines: 1}, ui.SkFilters(2, ""), ui.SkTable(8, 4, 2))}}
	}, modules.Actions[*computers]{
		"edit": (*computers).edit, "cancel": (*computers).cancel, "save": (*computers).save, "toggle": (*computers).toggle, "delete": (*computers).delete,
		"resetFilters": (*computers).resetFilters,
	})
	modules.Add(h, "ad", "ous", func() *ous {
		return &ous{page: page{Page: h.Page(modules.Head{Title: "Organisationseinheiten", Lines: 1, Buttons: 1}, ui.SkTable(8, 4, 1))}}
	}, modules.Actions[*ous]{
		"create": (*ous).create, "edit": (*ous).edit, "cancel": (*ous).cancel, "save": (*ous).save,
		"confirmDelete": (*ous).confirmDelete, "delete": (*ous).delete, "inheritance": (*ous).inheritance,
	})
	modules.Add(h, "ad", "dns", func() *records {
		return &records{page: page{Page: h.Page(modules.Head{Title: "DNS der Domäne", Lines: 1, Buttons: 1}, ui.SkFilters(3, ""), ui.SkTable(8, 4, 1))}}
	}, modules.Actions[*records]{
		"create": (*records).create, "edit": (*records).edit, "cancel": (*records).cancel, "save": (*records).save, "delete": (*records).delete,
		"resetFilters": (*records).resetFilters,
	})
	modules.Add(h, "ad", "scripts", func() *logonScripts {
		return &logonScripts{page: page{Page: h.Page(modules.Head{Title: "Skripte", Lines: 1, Buttons: 1}, ui.SkTable(6, 4, 1))}}
	}, modules.Actions[*logonScripts]{
		"create": (*logonScripts).create, "edit": (*logonScripts).edit, "cancel": (*logonScripts).cancel, "save": (*logonScripts).save, "delete": (*logonScripts).delete,
	})
	modules.Add(h, "ad", "gpo", func() *policies {
		return &policies{page: page{Page: h.Page(modules.Head{Title: "Gruppenrichtlinien", Lines: 1, Buttons: 1}, ui.SkTable(6, 5, 2), ui.SkPanel("h-40"))},
			Tab: computerScope, Form: policyForm{Status: "enabled"}}
	}, modules.Actions[*policies]{
		"create": (*policies).create, "edit": (*policies).edit, "cancel": (*policies).cancel, "save": (*policies).save, "delete": (*policies).delete,
		"links": (*policies).openLinks, "addLink": (*policies).addLink, "updateLink": (*policies).updateLink, "removeLink": (*policies).removeLink,
		"blockInheritance": (*policies).blockInheritance,
		"openSettings":     (*policies).openSettings, "saveSettings": (*policies).saveSettings, "discardSettings": (*policies).discardSettings,
		"forgetDriveMap": (*policies).forgetDriveMap, "addScript": (*policies).addScript, "removeScript": (*policies).removeScript,
		"addGpp": (*policies).addPreference, "editGpp": (*policies).editPreference, "closeGpp": (*policies).closePreference,
		"removeGpp": (*policies).removePreference, "moveGpp": (*policies).movePreference,
	})
}

// page is a page that only has something to show once the domain is set up.
type page struct {
	modules.Page
	notReady bool
	failed   *modules.Failure
	tree     []unit
}

// read is Load for the main data of the page; it keeps why there is none.
func (p *page) read(ctx context.Context, path string, query url.Values, dst any) bool {
	p.failed = p.Load(ctx, path, query, dst)
	if p.failed != nil && p.failed.Status == http.StatusConflict {
		p.notReady, p.failed = true, nil
		return false
	}
	return p.failed == nil
}

// ---- organizational units ----------------------------------------------------------------------

// unit is a node of the directory tree: the domain, an organizational unit or a container.
type unit struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Path             string `json:"path"` // "" for the domain
	Type             string `json:"type"` // domain, ou, container, builtin
	Description      string `json:"description"`
	Parent           string `json:"parent_id"`
	Protected        bool   `json:"protected"`
	BlockInheritance bool   `json:"block_inheritance"`
	Children         []unit `json:"children"`
	Depth            int    `json:"-"`
}

// flat are the node and all below it, parents before children.
func (u unit) flat(depth int) []unit {
	children := u.Children
	u.Type, u.Depth, u.Children = cmp.Or(u.Type, "ou"), depth, nil
	out := []unit{u}
	for _, child := range children {
		child.Parent = u.ID
		out = append(out, child.flat(depth+1)...)
	}
	return out
}

// readTree reads the tree. Pages that only offer it as a choice go on without it.
func (p *page) readTree(ctx context.Context) bool {
	var root *unit
	if !p.read(ctx, "/api/ous", nil, &root) {
		return false
	}
	if root != nil {
		p.tree = root.flat(0)
	}
	return true
}

// units offers the domain, its organizational units and containers, without Builtin.
func (p *page) units() []ui.Option { return p.offer("domain", "ou", "container") }

// linkTargets are the places a group policy can be linked to.
func (p *page) linkTargets() []ui.Option { return p.offer("domain", "ou") }

func (p *page) offer(types ...string) []ui.Option {
	var out []ui.Option
	for _, u := range p.tree {
		if slices.Contains(types, u.Type) {
			out = append(out, ui.Option{Value: u.ID, Label: u.label()})
		}
	}
	return out
}

func (u *unit) label() string { return cmp.Or(u.Path, u.Name+" (Domäne)") }

// ---- forms -------------------------------------------------------------------------------------

// ref is another object of the directory.
type ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func ids(list []ref) []string {
	out := []string{}
	for _, r := range list {
		out = append(out, r.ID)
	}
	return out
}

func names(list []ref) string {
	out := []string{}
	for _, r := range list {
		out = append(out, r.Name)
	}
	return strings.Join(out, ", ")
}

// fields are the named fields of a form as the app calls them.
func fields(form any, names ...string) map[string]any {
	raw, _ := json.Marshal(form)
	var all map[string]any
	json.Unmarshal(raw, &all)
	out := map[string]any{}
	for _, name := range names {
		out[name] = all[name]
	}
	return out
}

// changed are those of the named fields that differ from the form as it was loaded.
func changed(form, loaded any, names ...string) map[string]any {
	now, before := fields(form, names...), fields(loaded, names...)
	for name, value := range now {
		if reflect.DeepEqual(value, before[name]) {
			delete(now, name)
		}
	}
	return now
}

// differ tells whether two selections hold different ids, in whatever order.
func differ(a, b []string) bool {
	return !slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// move puts an object into another organizational unit.
func (p *page) move(c *live.Ctx, id, target string, field func(string) string) (bool, error) {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/move", Field: field,
		Body: map[string]any{"ids": []string{id}, "target_id": target}})
	return res != nil, err
}
