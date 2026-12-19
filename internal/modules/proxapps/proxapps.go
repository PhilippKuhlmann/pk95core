// Package proxapps shows the pages of PK95 ProxApps: the catalog, the form that rolls an app out as a
// container on Proxmox, the deployments with their updates, the connections and the settings.
// The API is described in docs/proxapps-api.md.
package proxapps

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"

	"pk95core/internal/automation"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 ProxApps"

// Register adds the pages.
func Register(h *modules.Host) {
	modules.Add(h, "proxapps", "dashboard", func() *start {
		return &start{page: page{Page: h.Page(modules.Head{Title: app, Buttons: 1}, ui.SkTiles(5, "grid-cols-2 sm:grid-cols-3 xl:grid-cols-5", ""), ui.SkCards(2, "h-48", "md:grid-cols-2"), ui.SkCards(4, "h-28", "md:grid-cols-2"))}}
	}, nil)
	live.Register(h.Live, "proxapps.connection-status", func() *connectionStatus {
		return &connectionStatus{Page: h.Page(modules.Head{})}
	}, live.Options[*connectionStatus]{Defer: true})
	modules.Add(h, "proxapps", "apps", func() *catalog {
		return &catalog{page: page{Page: h.Page(modules.Head{Title: "App-Katalog", Buttons: 1}, ui.SkCards(6, "h-44", "md:grid-cols-2 xl:grid-cols-3"))}}
	}, nil)
	modules.AddSub(h, "proxapps", "deploy", "App ausrollen", func() *deploy {
		return &deploy{page: page{Page: h.Page(modules.Head{Lines: 1, Buttons: 1}, ui.SkForm(10))}}
	}, modules.Actions[*deploy]{
		"loadNodes": (*deploy).loadNodes, "suggestIp": (*deploy).suggestIP, "suggestVmid": (*deploy).suggestVMID,
		"resetResources": (*deploy).resetResources, "setNetMode": (*deploy).setNetMode, "submit": (*deploy).submit,
	})
	modules.Add(h, "proxapps", "deployments", func() *deployments {
		return &deployments{page: page{Page: h.Page(modules.Head{Title: "Deployments", Lines: 1, Buttons: 1}, ui.SkCards(4, "h-36", "md:grid-cols-2 2xl:grid-cols-3"))}, Number: 1}
	}, modules.Actions[*deployments]{"goToPage": (*deployments).goToPage})
	modules.AddSub(h, "proxapps", "deployment", "Deployment", func() *single {
		return &single{page: page{Page: h.Page(modules.Head{Lines: 1, Buttons: 2}, ui.SkPanels(2, "h-96", "xl:grid-cols-[minmax(0,1fr)_24rem]"))}}
	}, modules.Actions[*single]{
		"refreshLive": (*single).refreshLive, "cancel": (*single).cancel, "action": (*single).action, "destroyContainer": (*single).destroyContainer,
		"deleteEntry": (*single).deleteEntry, "toggleReveal": (*single).toggleReveal,
		"checkUpdates": (*single).checkUpdates, "startUpdate": (*single).startUpdate, "rollback": (*single).rollback,
	})
	live.Register(h.Live, "proxapps.container-status", func() *containerStatus {
		return &containerStatus{Page: h.Page(modules.Head{})}
	}, live.Options[*containerStatus]{Defer: true, Listeners: map[string]string{statusEvent: "$refresh"}})
	modules.Add(h, "proxapps", "updates", func() *updates {
		return &updates{page: page{Page: h.Page(modules.Head{Title: "Updates", Buttons: 2}, ui.SkPanels(2, "h-80", "xl:grid-cols-[1fr_22rem]"))}}
	}, modules.Actions[*updates]{
		"checkAll": (*updates).checkAll, "checkOne": (*updates).checkOne, "update": (*updates).update, "updateAll": (*updates).updateAll,
		"saveSettings": (*updates).saveSettings,
	})
	modules.Add(h, "proxapps", "connections", func() *connections {
		return &connections{page: page{Page: h.Page(modules.Head{Title: "Proxmox-Verbindungen"}, ui.SkTable(3, 5, 1))}}
	}, modules.Actions[*connections]{"test": (*connections).test, "delete": (*connections).delete})
	modules.AddSub(h, "proxapps", "connection-form", "Proxmox-Verbindung", func() *connectionPage {
		return &connectionPage{page: page{Page: h.Page(modules.Head{}, ui.SkForm(8))}, Form: connectionForm{TLSMode: "pin"}}
	}, modules.Actions[*connectionPage]{
		"setTls": (*connectionPage).setTLS, "fetchFingerprint": (*connectionPage).fetchFingerprint, "accept": (*connectionPage).accept,
		"discard": (*connectionPage).discard, "save": (*connectionPage).save,
	})
	modules.Add(h, "proxapps", "settings", func() *settings {
		return &settings{page: page{Page: h.Page(modules.Head{Title: "Einstellungen"}, ui.SkPanels(2, "h-96", "xl:grid-cols-[minmax(0,1fr)_28rem]"), ui.SkTable(3, 4, 1))}}
	}, modules.Actions[*settings]{"save": (*settings).save, "regenerateKey": (*settings).regenerateKey, "deleteProfile": (*settings).deleteProfile})
	modules.AddSub(h, "proxapps", "profile-form", "Netzwerkprofil", func() *profilePage {
		return &profilePage{page: page{Page: h.Page(modules.Head{}, ui.SkForm(8))}, Form: profileForm{Bridge: "vmbr0"}}
	}, modules.Actions[*profilePage]{"save": (*profilePage).save})
}

// page is a page that keeps why ProxApps gave it nothing.
type page struct {
	modules.Page
	failed *modules.Failure
}

// read is Load for the main data of the page.
func (p *page) read(ctx context.Context, path string, query url.Values, dst any) bool {
	p.failed = p.Load(ctx, path, query, dst)
	return p.failed == nil
}

// to is the link to a page about one thing: to("deployment", "id", 12).
func (p *page) to(name, key string, value any) string {
	return p.Link(name) + "?" + url.Values{key: {fmt.Sprint(value)}}.Encode()
}

// links are what Core created for the deployments, by their id. Without them the pages only lack the domains.
func links(ctx context.Context, h *modules.Host) map[int64]*automation.Link {
	found, err := h.Automation.DeploymentLinks(ctx)
	if err != nil {
		slog.Error("Verknüpfungen von PK95 ProxApps", "err", err)
	}
	return found
}

// domainOf is the domain of a deployment while its host exists, "" without one.
func domainOf(l *automation.Link) string {
	if l == nil || l.State == automation.Removed {
		return ""
	}
	return l.PublicDomain()
}

func path(format string, id int64) string {
	return modules.Path(format, strconv.FormatInt(id, 10))
}

// ---- what ProxApps tells -----------------------------------------------------------------------

// text is a value that may be a text, a number or yes and no: an option or a setting of an app.
type text string

func (t *text) UnmarshalJSON(raw []byte) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case nil:
		*t = ""
	case string:
		*t = text(v)
	case bool:
		*t = text(ui.When(v, "1", ""))
	case float64:
		*t = text(strconv.FormatFloat(v, 'f', -1, 64))
	default:
		*t = text(raw)
	}
	return nil
}

// product is an app of the catalog.
type product struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Summary     string      `json:"summary"`
	Category    string      `json:"category"`
	Version     string      `json:"version"`
	Website     string      `json:"website"`
	Template    string      `json:"template"`
	HasIcon     bool        `json:"has_icon"`
	Deployed    int         `json:"deployed"`
	Resources   needs       `json:"resources"`
	Description string      `json:"description"`
	Source      string      `json:"source"`
	Proxy       bool        `json:"proxy"` // it has a web interface PK95 Proxy can lead to
	Tags        []string    `json:"tags"`
	Parameters  []parameter `json:"parameters"`
}

// needs are what a container of the app should have.
type needs struct {
	Cores  text `json:"cores"`
	Memory text `json:"memory"`
	Swap   text `json:"swap"`
	Disk   text `json:"disk"`
}

// parameter is a setting the app asks for when it is rolled out.
type parameter struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Help     string `json:"help"`
	Generate bool   `json:"generate"` // an empty password gets made up
	Min      text   `json:"min"`
	Max      text   `json:"max"`
	Options  []struct {
		Value text   `json:"value"`
		Label string `json:"label"`
	} `json:"options"`
}

// deployment is an app rolled out as a container.
type deployment struct {
	ID         int64  `json:"id"`
	AppID      string `json:"app_id"`
	AppName    string `json:"app_name"`
	HasIcon    bool   `json:"has_icon"`
	Connection *struct {
		Name string `json:"name"`
	} `json:"connection"`
	Node            string `json:"node"`
	VMID            int64  `json:"vmid"`
	Hostname        string `json:"hostname"`
	NetMode         string `json:"net_mode"`
	IP              string `json:"ip"`
	Status          string `json:"status"`
	Step            string `json:"step"`
	Error           string `json:"error"`
	CancelRequested bool   `json:"cancel_requested"`
	Active          bool   `json:"active"`
	Managed         bool   `json:"managed"`
	Version         string `json:"app_version"`
	Latest          string `json:"latest_version"`
	AppUpdate       bool   `json:"app_update"`
	OSUpdates       *int   `json:"os_updates"`
	HasUpdates      bool   `json:"has_updates"`
	Checked         int64  `json:"updates_checked_at"`
	CheckError      string `json:"update_check_error"`
	Created         int64  `json:"created_at"`
	Finished        int64  `json:"finished_at"`
}

// address is the IP, or that DHCP has not given one yet.
func (d *deployment) address() string {
	if d.IP == "" && d.NetMode == "dhcp" {
		return "DHCP"
	}
	return d.IP
}

// ended is when it was finished, or else created.
func (d *deployment) ended() int64 {
	if d.Finished != 0 {
		return d.Finished
	}
	return d.Created
}

// run is an update of a container or the way back.
type run struct {
	ID             int64  `json:"id"`
	Status         string `json:"status"`
	Label          string `json:"status_label"`
	Trigger        string `json:"trigger"`
	StepLabel      string `json:"step_label"`
	Snapshot       string `json:"snapshot"`
	SnapshotExists bool   `json:"snapshot_exists"`
	From           string `json:"from_version"`
	To             string `json:"to_version"`
	OSPackages     *int   `json:"os_packages"`
	Error          string `json:"error"`
	Active         bool   `json:"active"`
	Created        int64  `json:"created_at"`
	Finished       int64  `json:"finished_at"`
}

func (r *run) ended() int64 {
	if r.Finished != 0 {
		return r.Finished
	}
	return r.Created
}

// node is a server of Proxmox.
type node struct {
	Name   string   `json:"node"`
	Status string   `json:"status"`
	CPU    *float64 `json:"cpu"` // share that is used
	MaxCPU float64  `json:"maxcpu"`
	Mem    *float64 `json:"mem"`
	MaxMem float64  `json:"maxmem"`
}

func (n *node) online() bool { return n.Status == "online" }

// profile is a network containers can be put into.
type profile struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Bridge       string `json:"bridge"`
	VLAN         text   `json:"vlan"`
	CIDR         string `json:"cidr"`
	Gateway      string `json:"gateway"`
	DNS          string `json:"dns"`
	SearchDomain string `json:"searchdomain"`
	PoolStart    string `json:"pool_start"`
	PoolEnd      string `json:"pool_end"`
	Pattern      string `json:"vmid_pattern"`
	Firewall     bool   `json:"firewall"`
	Default      bool   `json:"is_default"`
}

// ---- numbers -----------------------------------------------------------------------------------

// when is a time of ProxApps: "14.11.2026 08:14".
func when(ms int64) string {
	if ms == 0 {
		return "—"
	}
	return format.DateTime(format.Millis(ms))
}

// share is the part in percent, nil when it is not known.
func share(part *float64, total float64) *int {
	if part == nil || total <= 0 {
		return nil
	}
	p := int(max(0, min(100, *part/total*100+0.5)))
	return &p
}

// bytes is a size, a dash when it is not known.
func bytes(n *float64) string {
	if n == nil {
		return "—"
	}
	return format.Bytes(*n)
}
