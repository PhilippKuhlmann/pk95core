package demo

import (
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pk95core/internal/format"
)

// proxapps is PK95 ProxApps with one cluster (pve1, pve2) and the apps of Muster GmbH as containers 201 to
// 205. Core's links lead to them, see seeder.links. A Stirling-PDF was tried and removed, an Immich failed
// and a Jellyfin is being rolled out right now. The API is described in docs/proxapps-api.md.
type proxapps struct{}

//go:embed proxapps
var proxappsFiles embed.FS

// product is an app of the catalog as proxapps/catalog.json has it.
type product struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Summary     string      `json:"summary"`
	Description string      `json:"description"`
	Category    string      `json:"category"`
	Website     string      `json:"website"`
	Source      string      `json:"source"`
	Hostname    string      `json:"hostname"`
	Template    string      `json:"template"`
	Resources   resources   `json:"resources"`
	Tags        []string    `json:"tags"`
	Parameters  []parameter `json:"parameters"`
	Ports       L           `json:"ports"`
	Proxy       bool        `json:"proxy"`
}

type resources struct {
	Cores  int `json:"cores"`
	Memory int `json:"memory"`
	Swap   int `json:"swap"`
	Disk   int `json:"disk"`
}

type parameter struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Type      string `json:"type"`
	Default   any    `json:"default"`
	Required  bool   `json:"required"`
	Help      string `json:"help"`
	Generate  bool   `json:"generate"`
	MinLength int    `json:"min_length"`
	Min       any    `json:"min"`
	Max       any    `json:"max"`
	Options   []M    `json:"options"`
}

var products = func() (list []product) {
	raw, err := proxappsFiles.ReadFile("proxapps/catalog.json")
	if err == nil {
		err = json.Unmarshal(raw, &list)
	}
	if err != nil {
		panic(err)
	}
	return list
}()

func productOf(id string) *product {
	i := slices.IndexFunc(products, func(p product) bool { return p.ID == id })
	if i < 0 {
		return nil
	}
	return &products[i]
}

const (
	debianTemplate = "debian-13-standard_13.1-2_amd64.tar.zst"
	gib            = 1 << 30
	seconds        = 1
	hours          = 3600 * seconds
	days           = 24 * hours
)

func (proxapps) Manifest() M {
	item := func(key, label, icon string) M { return M{"key": key, "label": label, "icon": icon} }
	return M{
		"id": "proxapps", "name": "PK95 ProxApps", "version": "2.0.0", "protocol": 1, "icon": "server",
		"menu": L{item("dashboard", "Start", "home"), item("apps", "App-Katalog", "apps"), item("deployments", "Deployments", "rocket"),
			item("updates", "Updates", "refresh"), item("connections", "Proxmox-Verbindungen", "server"), item("settings", "Einstellungen", "cog")},
		"capabilities": L{"events", "backup"},
		"events": L{"deployment.succeeded", "deployment.failed", "deployment.cancelled", "deployment.removed", "update.succeeded",
			"update.failed"},
	}
}

func (p proxapps) Get(r *Request) any {
	switch r.Path {
	case "/api/summary":
		counts := M{"queued": 0, "running": 0, "removing": 0, "success": 0, "failed": 0, "cancelled": 0, "removed": 0}
		for _, d := range deployments {
			counts[d.status] = counts[d.status].(int) + 1
		}
		return M{"deployments": counts, "connections": 1, "profiles": len(profiles()), "apps": len(products), "updates": pending()}
	case "/api/steps":
		return M{"deploy": stepList(deploySteps), "remove": stepList(removeSteps), "update": stepList(updateSteps)}
	case "/api/apps":
		list := L{}
		for i := range products {
			list = append(list, products[i].short())
		}
		return M{"apps": list, "errors": L{}}
	case "/api/deployments":
		return p.deployments(r)
	case "/api/updates":
		list := L{}
		for i := range deployments {
			if d := &deployments[i]; d.managed() {
				entry := d.short(r)
				entry["last_run"] = nil
				if runs := d.runs(r); len(runs) > 0 {
					entry["last_run"] = runs[0]
				}
				list = append(list, entry)
			}
		}
		return M{"deployments": list, "active": false, "pending": pending(), "timezone": "Europe/Berlin"}
	case "/api/connections":
		return M{"connections": L{connection()}}
	case "/api/profiles":
		return M{"profiles": profiles()}
	case "/api/settings":
		return M{"vmid_min": 200, "vmid_max": 299, "vmid_pattern": "", "timezone": "Europe/Berlin", "default_tags": "pk95",
			"apt_upgrade": true, "destroy_on_failure": true, "authorized_keys": adminKey(), "auto_update_enabled": true,
			"auto_update_time": "03:30", "snapshot_before_update": true, "auto_rollback": true, "keep_snapshots": 3}
	case "/api/deployer-key":
		return M{"public_key": deployerKey()}
	}
	kind, id, part := split(r.Path)
	number, _ := strconv.Atoi(id)
	switch {
	case kind == "apps":
		a := productOf(id)
		switch {
		case a == nil:
		case part == "":
			return a.full()
		case part == "icon":
			svg, err := proxappsFiles.ReadFile("proxapps/icons/" + id + ".svg")
			if err != nil {
				return nil
			}
			return Answer{Status: http.StatusOK, Body: File{Type: "image/svg+xml", Content: svg}}
		case part == "form/lists":
			c := connection()
			return M{"connections": L{M{"id": c["id"], "name": c["name"], "url": c["url"]}}, "profiles": profiles(), "public_key": deployerKey(), "ports": a.Ports}
		}
	case kind == "deployments" && number >= 1 && number <= len(deployments):
		d := &deployments[number-1]
		switch part {
		case "":
			return d.full(r)
		case "logs":
			return d.log(r)
		case "status":
			return d.live()
		case "secrets":
			return M{"root_password": "", "password": d.password()}
		}
	case kind == "connections" && number == 1:
		switch part {
		case "":
			return connection()
		case "status":
			return M{"ok": true, "error": nil, "version": "9.1.2", "nodes": nodes(), "guests": 14}
		}
	case kind == "profiles" && part == "":
		for _, v := range profiles() {
			if v.(M)["id"] == number {
				return v
			}
		}
	}
	return nil
}

// split takes /api/<kind>/<id>/<part> apart.
func split(path string) (kind, id, part string) {
	kind, rest, _ := strings.Cut(strings.TrimPrefix(path, "/api/"), "/")
	id, part, _ = strings.Cut(rest, "/")
	return kind, id, part
}

func (p proxapps) Write(r *Request) any {
	accepted := func(body any) Answer { return Answer{Status: http.StatusAccepted, Body: body} }
	refused := func(text string) Answer { return Answer{Status: http.StatusConflict, Body: M{"error": text}} }
	kind, id, part := split(r.Path)
	switch {
	case kind == "apps" && part == "form" && productOf(id) != nil:
		return p.form(r, productOf(id))
	case r.Path == "/api/deployments":
		name := "Die App"
		if a := productOf(text(r.Body["app_id"])); a != nil {
			name = a.Name
		}
		return refused("Demo-Modus: " + name + " wird nicht wirklich ausgerollt.")
	case r.Path == "/api/profiles/preview":
		return M{"text": preview(r.Body)}
	case r.Path == "/api/connections/fingerprint":
		c := connection()
		return M{"url": c["url"], "fingerprint": c["fingerprint"]}
	case r.Path == "/api/settings":
		return merge(object(p.Get(r)), r.Body)
	case r.Path == "/api/deployer-key":
		return M{"public_key": deployerKey()}
	case kind == "connections" && r.Method != http.MethodDelete:
		return M{"id": 1, "version": "9.1.2", "nodes": L{"pve1", "pve2"}}
	case kind == "connections":
		return refused("Die Verbindung wird noch von Deployments benutzt.")
	case kind == "profiles" && id == "":
		return created(merge(M{"id": len(profiles()) + 1, "prefix": 24}, r.Body))
	case kind == "updates" && id == "check", kind == "deployments" && part == "check":
		return accepted(nil)
	case kind == "updates", kind == "deployments" && (part != "" || r.Method != http.MethodDelete):
		return refused("Demo-Modus: Es wurde nichts verändert.")
	case r.Method == http.MethodDelete:
		return noContent
	}
	number, _ := strconv.Atoi(id)
	return M{"id": number}
}

// ---- catalog and form --------------------------------------------------------------------------

func (a *product) short() M {
	deployed := 0
	for _, d := range deployments {
		if d.app == a.ID && d.managed() {
			deployed++
		}
	}
	return M{"id": a.ID, "name": a.Name, "summary": a.Summary, "category": a.Category, "version": "latest", "website": a.Website,
		"tags": a.Tags, "has_icon": true, "resources": a.Resources, "deployed": deployed, "template": a.Template}
}

func (a *product) full() M {
	parameters := L{}
	for _, p := range a.Parameters {
		entry := object(p)
		delete(entry, "default")
		if p.Options == nil {
			entry["options"] = L{}
		}
		parameters = append(parameters, entry)
	}
	return merge(object(a.short()), M{"description": a.Description, "source": a.Source, "hostname": a.Hostname, "has_app_update": true,
		"proxy": a.Proxy, "parameters": parameters})
}

// form fills the deploy form: a new one, or what follows from a changed field.
func (p proxapps) form(r *Request, a *product) any {
	free := M{"ok": true, "msg": "frei"}
	answer := M{"cloned_from": nil, "checks": M{"vmid": free, "ip": free}, "fields": M{}, "problem": "", "vmid_pattern": nil}
	change, isChange := r.Body["values"].(M)
	what := text(r.Body["changed"]) + text(r.Body["action"])
	v := change
	if !isChange {
		v = a.defaults()
		if from, _ := r.Body["from"].(float64); from >= 1 && int(from) <= len(deployments) && deployments[int(from)-1].app == a.ID {
			d := &deployments[int(from)-1]
			spec := d.spec()
			for _, key := range []string{"node", "hostname", "cores", "memory", "swap", "disk", "rootfs_storage", "template_storage", "tags", "subdomain"} {
				v[key] = spec[key]
			}
			v["params"] = merge(v["params"].(M), spec["params"].(M))
			answer["cloned_from"] = d.id
		}
	}
	var net M
	for _, n := range profiles() {
		if n := n.(M); text(v["profile_id"]) == text(n["id"]) {
			net = n
		}
	}
	if what == "profile_id" && net != nil {
		for _, key := range []string{"gateway", "bridge", "dns", "searchdomain", "firewall", "prefix"} {
			v[key] = net[key]
		}
		v["net_mode"], v["vlan"] = "static", text(net["vlan"])
	}
	if what == "profile_id" || what == "suggest_ip" {
		v["ip"] = firstFree(net)
	}
	if n := vmidFor(net, text(v["ip"])); n != 0 && (what == "profile_id" || what == "ip" || what == "suggest_ip" || what == "suggest_vmid") {
		v["vmid"] = n
	} else if what == "suggest_vmid" {
		v["vmid"] = 207
	}
	if !isChange || what == "connection_id" || what == "node" || what == "reload" {
		answer["nodes"], answer["options"] = nodes(), storages()
	}
	if v["net_mode"] == "static" {
		if net != nil && net["vmid_pattern"] != "" {
			answer["vmid_pattern"] = net["vmid_pattern"]
		}
	} else {
		answer["checks"] = M{"vmid": free, "ip": nil}
	}
	answer["values"] = v
	return answer
}

func (a *product) defaults() M {
	params := M{}
	for _, p := range a.Parameters {
		if p.Type != "password" {
			params[p.Key] = p.Default
		}
	}
	subdomain := ""
	if a.Proxy {
		subdomain = a.Hostname + ".muster.example"
	}
	return M{
		"connection_id": 1, "node": "pve2", "hostname": a.Hostname, "vmid": 207, "cores": a.Resources.Cores, "memory": a.Resources.Memory,
		"swap": a.Resources.Swap, "disk": a.Resources.Disk, "rootfs_storage": "local-zfs", "template_storage": "local", "template": "",
		"profile_id": 1, "net_mode": "static", "ip": "192.168.10.57", "prefix": 24, "gateway": "192.168.10.1", "bridge": "vmbr0",
		"vlan": "", "dns": "192.168.10.5", "searchdomain": "muster.example", "firewall": false, "unprivileged": true, "nesting": true,
		"onboot": true, "tags": "pk95", "ssh_keys": adminKey(), "apt_upgrade": true, "destroy_on_failure": true,
		"subdomain": subdomain, "proxy": a.Proxy, "params": params,
	}
}

// text is a value of a form as text, "" for nothing.
func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// ---- Proxmox -----------------------------------------------------------------------------------

func connection() M {
	sum := strings.ToUpper(hex.EncodeToString(newRandom("proxapps-fingerprint").Bytes(32)))
	parts := []string{}
	for part := range slices.Chunk([]byte(sum), 2) {
		parts = append(parts, string(part))
	}
	return M{"id": 1, "name": "Proxmox-Cluster Musterstadt", "url": "https://192.168.10.2:8006", "token_id": "pk95proxapps@pve!pk95",
		"has_secret": true, "tls_mode": "pin", "fingerprint": strings.Join(parts, ":"), "pool": "pk95-apps",
		"deployments": len(deployments), "active_deployments": 1}
}

func nodes() L {
	node := func(name string, cpu float64, cpus, memory int, used float64) M {
		return M{"node": name, "status": "online", "cpu": cpu, "maxcpu": cpus, "mem": int(float64(memory*gib) * used), "maxmem": memory * gib}
	}
	return L{node("pve1", 0.14, 16, 64, 0.46), node("pve2", 0.09, 12, 48, 0.41)}
}

func storages() M {
	template := func(storage string) L {
		return L{M{"volid": storage + ":vztmpl/" + debianTemplate, "name": debianTemplate, "size": 131498342}}
	}
	return M{
		"rootdir": L{M{"storage": "local-zfs", "type": "zfspool", "avail": 612 * gib, "total": 860 * gib},
			M{"storage": "nvme-thin", "type": "lvmthin", "avail": 1340 * gib, "total": 1800 * gib}},
		"vztmpl": L{M{"storage": "local", "type": "dir"}, M{"storage": "nas01-pve", "type": "nfs"}},
		"bridges": L{M{"iface": "vmbr0", "comments": "LAN 192.168.10.0/24", "cidr": nil, "vlan_aware": true},
			M{"iface": "vmbr1", "comments": "Storage (10 GbE)", "cidr": nil, "vlan_aware": false}},
		"templates": M{
			"local":     M{"local": template("local"), "downloadable": L{M{"name": "debian-13-standard_13.2-1_amd64.tar.zst", "version": "13.2-1"}}},
			"nas01-pve": M{"local": template("nas01-pve"), "downloadable": L{}},
		},
	}
}

func profiles() L {
	return L{
		M{"id": 1, "name": "Server-LAN", "bridge": "vmbr0", "vlan": nil, "cidr": "192.168.10.0/24", "prefix": 24, "gateway": "192.168.10.1",
			"dns": "192.168.10.5", "searchdomain": "muster.example", "pool_start": "192.168.10.50", "pool_end": "192.168.10.99",
			"vmid_pattern": "", "firewall": false, "is_default": true},
		M{"id": 2, "name": "DMZ (VLAN 20)", "bridge": "vmbr0", "vlan": 20, "cidr": "192.168.20.0/24", "prefix": 24, "gateway": "192.168.20.1",
			"dns": "192.168.10.5", "searchdomain": "muster.example", "pool_start": "192.168.20.10", "pool_end": "192.168.20.49",
			"vmid_pattern": "{o3}{o4:03}", "firewall": true, "is_default": false},
	}
}

func firstFree(net M) string {
	if net == nil || net["id"] == 1 {
		return "192.168.10.57"
	}
	return net["pool_start"].(string)
}

var octet = regexp.MustCompile(`\{o([1-4])(?::(\d+))?\}`)

// vmidFor makes the number of a container from its address and the pattern of the profile, 0 without one:
// {o3}{o4:03} and 192.168.20.10 give 20010.
func vmidFor(net M, ip string) int {
	pattern, octets := text(net["vmid_pattern"]), strings.Split(ip, ".")
	if pattern == "" || len(octets) != 4 {
		return 0
	}
	n, _ := strconv.Atoi(octet.ReplaceAllStringFunc(pattern, func(part string) string {
		m := octet.FindStringSubmatch(part)
		i, _ := strconv.Atoi(m[1])
		width, _ := strconv.Atoi(m[2])
		return strings.Repeat("0", max(0, width-len(octets[i-1]))) + octets[i-1]
	}))
	return n
}

func preview(form M) string {
	pattern, ip := strings.TrimSpace(text(form["vmid_pattern"])), strings.TrimSpace(text(form["pool_start"]))
	if pattern == "" {
		return ""
	}
	if network, _, ok := strings.Cut(text(form["cidr"]), ".0/"); ip == "" && ok {
		ip = network + ".1"
	}
	if ip == "" {
		ip = "192.168.10.89"
	}
	vlan := strings.TrimSpace(text(form["vlan"]))
	where := ip
	if n, err := strconv.Atoi(vlan); err == nil && n > 0 {
		where += " in VLAN " + vlan
	}
	if n := vmidFor(M{"vmid_pattern": strings.ReplaceAll(pattern, "{vlan}", vlan)}, ip); n >= 100 {
		return where + " → VMID " + strconv.Itoa(n)
	}
	return "Ergibt mit " + where + " keine gültige VMID."
}

func publicKey(key, comment string) string {
	return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI" + base64.StdEncoding.EncodeToString(newRandom(key).Bytes(33))[:43] + " " + comment
}

func deployerKey() string { return publicKey("pk95proxapps-deployer", "pk95proxapps-deployer") }
func adminKey() string    { return publicKey("proxapps-admin-key", "t.becker@MAC-BECKER") }

// ---- deployments -------------------------------------------------------------------------------

type demoDeployment struct {
	id                int
	app, host         string
	vmid              int
	node              string
	ip                int // last part of the address
	status, step      string
	created, took     int // seconds ago, seconds
	version, latest   string
	packages          int // pending updates of the system
	memory            int // other than the app needs
	user, notes, show string
	uptime            int // days
}

var deployments = []demoDeployment{
	{id: 1, app: "nextcloud", host: "nextcloud", vmid: 201, node: "pve1", ip: 51, status: "success", step: "done", created: 45*days + 5*hours + 1260, took: 734,
		version: "34.0.2", latest: "34.0.3", packages: 12, uptime: 9, user: "admin", show: "ADMIN_PASSWORD",
		notes: "Kalender, Kontakte, Talk und Nextcloud Office sind aktiviert.\nHintergrundjobs laufen per systemd-Timer alle 5 Minuten; Redis dient als Cache und für Dateisperren."},
	{id: 2, app: "vaultwarden", host: "vault", vmid: 202, node: "pve1", ip: 52, status: "success", step: "done", created: 44*days + 2*hours + 420, took: 188,
		version: "1.35.2", latest: "1.35.2", uptime: 2, show: "ADMIN_TOKEN",
		notes: "Admin-Seite: /admin (mit dem Admin-Token oben).\nRegistrierung ist abgeschaltet – neue Konten über „Benutzer einladen“ in der Admin-Seite anlegen."},
	{id: 3, app: "gitea", host: "git", vmid: 203, node: "pve2", ip: 53, status: "success", step: "done", created: 38*days + 6*hours + 2040, took: 241,
		version: "1.26.3", latest: "1.27.0", packages: 3, uptime: 23, user: "gitadmin", show: "ADMIN_PASSWORD",
		notes: "Klonen per SSH: git@git.muster.example:<organisation>/<repository>.git\nActions-Runner sind noch nicht eingerichtet."},
	{id: 4, app: "bookstack", host: "wiki", vmid: 204, node: "pve2", ip: 54, status: "success", step: "done", created: 31*days + 3*hours + 900, took: 392,
		version: "v26.10.2", latest: "v26.10.2", uptime: 2, user: "admin@admin.com", show: "ADMIN_PASSWORD",
		notes: "Bitte nach der ersten Anmeldung E-Mail-Adresse und Namen des Admin-Kontos ändern."},
	{id: 5, app: "paperless-ngx", host: "paperless", vmid: 205, node: "pve2", ip: 55, status: "success", step: "done", created: 26*hours + 540, took: 506,
		version: "2.21.4", latest: "2.21.4", uptime: 1, user: "admin", show: "ADMIN_PASSWORD",
		notes: "Eingangsordner: /opt/paperless/consume – dort abgelegte PDFs und Scans werden automatisch verarbeitet.\nOCR-Sprachen: Deutsch und Englisch."},
	{id: 6, app: "stirling-pdf", host: "pdf", vmid: 206, node: "pve1", ip: 56, status: "removed", step: "removed", created: 22*hours + 1800, took: 297},
	{id: 7, app: "immich", host: "fotos", vmid: 207, node: "pve1", ip: 57, status: "failed", step: "verify", created: 18*hours + 720, took: 1023, memory: 4096},
	{id: 8, app: "jellyfin", host: "medien", vmid: 206, node: "pve1", ip: 56, status: "running", step: "install", created: 190},
}

const removedBefore = 5*hours + 610 // seconds ago

func (d *demoDeployment) managed() bool    { return d.status == "success" }
func (d *demoDeployment) appUpdate() bool  { return d.version != d.latest }
func (d *demoDeployment) hasUpdates() bool { return d.appUpdate() || d.packages > 0 }
func (d *demoDeployment) address() string  { return "192.168.10." + strconv.Itoa(d.ip) }

func pending() (n int) {
	for i := range deployments {
		if deployments[i].hasUpdates() {
			n++
		}
	}
	return n
}

// finished is how many seconds ago the last work on it ended, 0 while it runs.
func (d *demoDeployment) finished() int {
	switch {
	case d.took == 0:
		return 0
	case d.status == "removed":
		return removedBefore
	}
	return d.created - d.took
}

func (d *demoDeployment) problem() string {
	if d.status != "failed" {
		return ""
	}
	return "Funktionsprüfung fehlgeschlagen: http://192.168.10.57:2283/ antwortet nach 600 s nicht (Verbindung abgelehnt). " +
		"Immich braucht für die Gesichtserkennung mindestens 6144 MB RAM – der Container hatte 4096 MB."
}

func millis(r *Request, secondsAgo int) any {
	if secondsAgo == 0 {
		return nil
	}
	return r.agoUnix(secondsAgo) * 1000
}

func (d *demoDeployment) short(r *Request) M {
	var checked, packages any
	if d.managed() {
		checked, packages = millis(r, 2*hours+1140+d.id*37), d.packages
	}
	return M{
		"id": d.id, "app_id": d.app, "app_name": productOf(d.app).Name, "has_icon": true,
		"connection": M{"id": 1, "name": "Proxmox-Cluster Musterstadt"}, "node": d.node, "vmid": d.vmid, "hostname": d.host,
		"net_mode": "static", "ip": d.address(), "status": d.status, "step": d.step, "error": d.problem(), "cancel_requested": false,
		"active": d.status == "running", "managed": d.managed(), "app_version": d.version, "latest_version": d.latest,
		"app_update": d.appUpdate(), "os_updates": packages, "has_updates": d.hasUpdates(), "updates_checked_at": checked,
		"update_check_error": "", "created_at": millis(r, d.created), "finished_at": millis(r, d.finished()),
	}
}

func (d *demoDeployment) spec() M {
	a, domain := productOf(d.app), d.host+".muster.example"
	params := M{}
	for _, p := range a.Parameters {
		switch {
		case p.Type == "password":
		case p.Key == "ROOT_URL" || p.Key == "APP_URL" || p.Key == "DOMAIN":
			params[p.Key] = "https://" + domain
		case p.Key == "TRUSTED_DOMAINS":
			params[p.Key] = domain
		case p.Key == "SIGNUPS_ALLOWED":
			params[p.Key] = false
		default:
			params[p.Key] = p.Default
		}
	}
	memory := a.Resources.Memory
	if d.memory != 0 {
		memory = d.memory
	}
	return M{
		"hostname": d.host, "vmid": d.vmid, "node": d.node, "cores": a.Resources.Cores, "memory": memory, "swap": a.Resources.Swap,
		"disk": a.Resources.Disk, "rootfs_storage": "local-zfs", "template_storage": "local", "template": "", "unprivileged": true,
		"nesting": true, "onboot": true, "tags": "pk95", "apt_upgrade": true, "destroy_on_failure": true,
		"net": M{"mode": "static", "ip": d.address(), "prefix": 24, "gateway": "192.168.10.1", "bridge": "vmbr0", "vlan": nil,
			"dns": "192.168.10.5", "searchdomain": "muster.example", "firewall": false},
		"profile_id": 1, "params": params, "proxy": true, "subdomain": d.host,
	}
}

func (d *demoDeployment) url() string {
	switch d.app {
	case "nextcloud":
		return "https://" + d.address() + "/"
	case "bookstack":
		return "http://" + d.address() + "/"
	}
	return "http://" + d.address() + ":" + text(d.spec()["params"].(M)["WEB_PORT"]) + "/"
}

func (d *demoDeployment) full(r *Request) M {
	result := M{}
	switch d.status {
	case "success":
		result = M{"url": d.url(), "notes": d.notes, "container_created": true}
		if d.user != "" {
			result["user"] = d.user
		}
	case "removed":
		result = M{"url": d.url(), "container_created": true, "container_removed": true}
	case "failed":
		result = M{"container_created": true, "container_removed": true}
	}
	lines := d.lines(r)
	return merge(d.short(r), M{
		"spec": d.spec(), "result": result, "secrets": M{"root_password": false, "password": d.show != ""}, "can_manage": d.managed(),
		"steps": d.progress(deploySteps), "remove_steps": d.progress(removeSteps), "update_runs": d.runs(r), "update_active": false,
		"rollback_active": false, "action_running": "", "last_log_id": lines[len(lines)-1].(M)["id"],
	})
}

// deployments answers the three parts of the page, or one list with a filter.
func (proxapps) deployments(r *Request) any {
	pick := func(fits func(*demoDeployment) bool) L {
		list := L{}
		for i := len(deployments) - 1; i >= 0; i-- {
			if d := &deployments[i]; fits(d) {
				list = append(list, d.short(r))
			}
		}
		return list
	}
	page := func(list L) M { return M{"items": list, "page": 1, "pages": 1, "total": len(list)} }
	running := func(d *demoDeployment) bool { return d.status == "running" }
	if status := r.Query.Get("status"); status != "" || r.Query.Has("limit") {
		return M{"active": true, "list": page(pick(func(d *demoDeployment) bool {
			return status == "" || status == d.status || status == "active" && running(d)
		}))}
	}
	return M{
		"running": pick(running), "live": pick((*demoDeployment).managed),
		"history": page(pick(func(d *demoDeployment) bool { return !running(d) && !d.managed() })),
	}
}

// live is what Proxmox says about the container.
func (d *demoDeployment) live() M {
	if !d.managed() {
		return M{"status": nil}
	}
	r, spec := newRandom("proxapps-ct-"+strconv.Itoa(d.id)), d.spec()
	uptime := d.uptime*days + r.Int(600, 20000)
	memory := spec["memory"].(int) << 20
	used := memory * r.Int(28, 64) / 100
	return M{"status": "running", "uptime": uptime, "mem": used, "maxmem": memory, "cpu": float64(r.Int(2, 19)) / 100, "cpus": spec["cores"]}
}

// password is a made-up one to show, always the same.
func (d *demoDeployment) password() string {
	if d.show == "" {
		return ""
	}
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	r, out := newRandom("proxapps-secret-"+strconv.Itoa(d.id)), ""
	for i := range 20 {
		if i > 0 && i%5 == 0 {
			out += "-"
		}
		out += string(letters[r.Int(0, len(letters)-1)])
	}
	return out
}

// ---- steps and updates -------------------------------------------------------------------------

type demoStep struct{ key, label string }

var (
	deploySteps = []demoStep{{"validate", "Prüfungen"}, {"template", "Debian-Vorlage"}, {"create", "Container anlegen"}, {"start", "Container starten"},
		{"network", "Netzwerk & SSH"}, {"base", "Grundsystem"}, {"install", "App installieren"}, {"verify", "Funktionsprüfung"}}
	removeSteps = []demoStep{{"r_check", "Prüfungen"}, {"r_stop", "Container stoppen"}, {"r_destroy", "Container löschen"}, {"r_cleanup", "Aufräumen"}}
	updateSteps = []demoStep{{"u_check", "Prüfen"}, {"u_snapshot", "Snapshot"}, {"u_os", "Systempakete"}, {"u_app", "App aktualisieren"},
		{"u_verify", "Funktionsprüfung"}, {"u_cleanup", "Aufräumen"}}
)

func stepList(steps []demoStep) L {
	list := L{}
	for _, s := range steps {
		list = append(list, M{"key": s.key, "label": s.label})
	}
	return list
}

func (d *demoDeployment) progress(steps []demoStep) L {
	list := stepList(steps)
	at := slices.IndexFunc(steps, func(s demoStep) bool { return s.key == d.step })
	for i, s := range list {
		state := "pending"
		switch {
		case d.status == "removed", d.managed() && steps[0].key == "validate", i < at:
			state = "done"
		case i == at && d.status == "running":
			state = "active"
		case i == at:
			state = "error"
		}
		s.(M)["state"] = state
	}
	return list
}

var updateRuns = []struct {
	id, deployment           int
	status, label, trigger   string
	days                     int
	from, to                 string
	packages                 int
	kept                     bool // its snapshot still exists
	step, stepLabel, problem string
}{
	{9, 2, "success", "Erfolgreich", "schedule", 2, "1.35.1", "1.35.2", 7, true, "u_cleanup", "Aufräumen", ""},
	{8, 4, "success", "Erfolgreich", "schedule", 2, "v26.10.2", "v26.10.2", 4, true, "u_cleanup", "Aufräumen", ""},
	{7, 1, "success", "Erfolgreich", "manual", 9, "34.0.1", "34.0.2", 21, true, "u_cleanup", "Aufräumen", ""},
	{6, 3, "success", "Erfolgreich", "manual", 23, "1.26.2", "1.26.3", 9, true, "u_cleanup", "Aufräumen", ""},
	{5, 1, "rolled_back", "Zurückgerollt", "schedule", 16, "34.0.0", "34.0.1", 14, false, "u_rollback", "Rollback",
		"Funktionsprüfung fehlgeschlagen: https://192.168.10.51/ antwortet mit HTTP 503 (Wartungsmodus). Snapshot wiederhergestellt."},
	{4, 2, "success", "Erfolgreich", "schedule", 19, "1.35.0", "1.35.1", 11, false, "u_cleanup", "Aufräumen", ""},
	{3, 4, "success", "Erfolgreich", "schedule", 19, "v26.10.1", "v26.10.2", 6, false, "u_cleanup", "Aufräumen", ""},
	{2, 1, "success", "Erfolgreich", "schedule", 30, "33.0.4", "34.0.0", 18, false, "u_cleanup", "Aufräumen", ""},
}

// runs are the updates of a deployment, the newest first.
func (d *demoDeployment) runs(r *Request) L {
	list := L{}
	for _, u := range updateRuns {
		if u.deployment != d.id {
			continue
		}
		hour, minute := 3, 30
		if u.trigger == "manual" {
			hour, minute = 17, 12
		}
		y, m, day := r.Now.In(format.Zone).AddDate(0, 0, -u.days).Date()
		started := time.Date(y, m, day, hour, minute, 4+u.id, 0, format.Zone)
		list = append(list, M{
			"id": u.id, "deployment_id": d.id, "status": u.status, "status_label": u.label, "trigger": u.trigger, "step": u.step,
			"step_label": u.stepLabel, "snapshot": "pk95proxapps_upd_" + started.Format("20060102_150405"), "snapshot_exists": u.kept,
			"from_version": u.from, "to_version": u.to, "os_packages": u.packages, "error": u.problem, "active": false,
			"created_at": started.UnixMilli(), "started_at": started.UnixMilli(),
			"finished_at": started.Add(time.Duration(180+u.packages*9) * time.Second).UnixMilli(),
		})
	}
	return list
}

// ---- log ---------------------------------------------------------------------------------------

func (d *demoDeployment) log(r *Request) any {
	after, _ := strconv.Atoi(r.Query.Get("after"))
	all := d.lines(r)
	list := L{}
	for _, l := range all {
		if l.(M)["id"].(int) > after {
			list = append(list, l)
		}
	}
	return M{"lines": list, "last_id": all[len(all)-1].(M)["id"]}
}

// lines is the log of the deployment, spread over the time it took; a removal has its own time.
func (d *demoDeployment) lines(r *Request) L {
	type line struct{ level, step, message string }
	spec, name := d.spec(), productOf(d.app).Name
	lines := []line{
		{"step", "validate", "── Prüfungen"},
		{"info", "validate", "Verbindung zu " + d.node + " steht (Proxmox VE 9.1.2)."},
		{"info", "validate", fmt.Sprintf("VMID %d ist frei.", d.vmid)},
		{"info", "validate", "IP " + d.address() + " ist frei."},
		{"step", "template", "── Debian-Vorlage"},
		{"info", "template", "Verwende vorhandene Vorlage local:vztmpl/" + debianTemplate},
		{"step", "create", "── Container anlegen"},
		{"info", "create", fmt.Sprintf("Lege CT %d '%s' auf %s an (%v Kerne, %v MB RAM, %v GB auf local-zfs) …", d.vmid, d.host, d.node,
			spec["cores"], spec["memory"], spec["disk"])},
		{"task", "create", "extracting archive '/var/lib/vz/template/cache/" + debianTemplate + "'"},
		{"task", "create", "Total bytes read: 539238400 (515MiB, 172MiB/s)"},
		{"task", "create", "Detected container architecture: amd64"},
		{"task", "create", "TASK OK"},
		{"info", "create", "Tags gesetzt: pk95proxapps, pk95"},
		{"step", "start", "── Container starten"},
		{"info", "start", "Container läuft."},
		{"step", "network", "── Netzwerk & SSH"},
		{"info", "network", "Erwartete SSH-Hostschlüssel: SHA256:" +
			base64.StdEncoding.EncodeToString(newRandom("proxapps-hostkey-" + strconv.Itoa(d.id)).Bytes(32))[:43]},
		{"info", "network", "Verbinde per SSH mit root@" + d.address() + " …"},
		{"info", "network", "SSH-Verbindung steht."},
		{"step", "base", "── Grundsystem"},
		{"out", "base", "Hit:1 http://deb.debian.org/debian trixie InRelease"},
		{"out", "base", "Get:2 http://security.debian.org/debian-security trixie-security InRelease [43.4 kB]"},
		{"out", "base", "Get:3 http://deb.debian.org/debian trixie-updates InRelease [47.1 kB]"},
		{"out", "base", "Reading package lists..."},
		{"out", "base", "14 upgraded, 0 newly installed, 0 to remove and 0 not upgraded."},
		{"info", "base", "Zeitzone Europe/Berlin gesetzt, Pakete aktuell."},
		{"step", "install", "── App installieren"},
	}
	if d.show != "" {
		lines = append(lines, line{"info", "install", "Geheimer Wert " + d.show + " übernommen (verschlüsselt gespeichert)."})
	}
	for _, text := range installing[d.app] {
		// what ProxApps itself says is marked with "> "
		own, found := strings.CutPrefix(text, "> ")
		level := "out"
		if found {
			level = "info"
		}
		lines = append(lines, line{level, "install", strings.TrimLeft(own, " ")})
	}
	if d.status != "running" {
		lines = append(lines, line{"step", "verify", "── Funktionsprüfung"}, line{"info", "verify", "Prüfe " + d.url() + " …"})
	}
	if d.managed() || d.status == "removed" {
		lines = append(lines, line{"info", "verify", "Antwort HTTP 200 – Dienst erreichbar."}, line{"success", "done", "✔ " + name + " ist bereit: " + d.url()})
	}
	if d.status == "failed" {
		waiting := line{"info", "verify", "Noch keine Antwort (Verbindung abgelehnt) – warte …"}
		lines = append(lines, waiting, waiting, line{"error", "verify", "✖ " + d.problem()},
			line{"info", "verify", fmt.Sprintf("Entferne Container %d …", d.vmid)}, line{"info", "verify", "Container entfernt."})
	}
	removal := len(lines) // first line of the removal
	if d.status == "removed" {
		lines = append(lines,
			line{"step", "r_check", "── Prüfungen"},
			line{"info", "r_check", fmt.Sprintf("CT %d trägt den Tag pk95proxapps und heißt %s – passt.", d.vmid, d.host)},
			line{"step", "r_stop", "── Container stoppen"},
			line{"info", "r_stop", fmt.Sprintf("Fahre CT %d herunter …", d.vmid)},
			line{"task", "r_stop", "TASK OK"},
			line{"step", "r_destroy", "── Container löschen"},
			line{"info", "r_destroy", fmt.Sprintf("Lösche CT %d samt Disks …", d.vmid)},
			line{"task", "r_destroy", "Removing image: 100% complete...done.\nTASK OK"},
			line{"step", "r_cleanup", "── Aufräumen"},
			line{"success", "removed", "Container entfernt."})
	}
	took := d.took
	if took == 0 {
		took = 185
	}
	list := L{}
	for i, l := range lines {
		at := r.agoUnix(d.created) + int64(math.Round(float64(took)*math.Pow(float64(i)/float64(len(lines)-1), 1.4)))
		if i >= removal {
			at = r.agoUnix(removedBefore) - 40 + int64(i-removal)*4
		}
		list = append(list, M{"id": d.id*1000 + i + 1, "level": l.level, "step": l.step, "message": l.message, "at": at * 1000, "update_run_id": nil})
	}
	return list
}

// installing is what the install scripts of the apps print.
var installing = map[string][]string{
	"nextcloud": {"Installiere PostgreSQL 17, Redis und PHP 8.4 …", "Setting up postgresql-17 (17.6-1) ...", "Setting up redis-server (5:8.0.2-3) ...",
		"Lade Nextcloud 34.0.2 herunter und prüfe die Signatur …", "occ maintenance:install --database pgsql --admin-user admin",
		"Nextcloud was successfully installed", "occ app:enable calendar contacts spreed richdocumentscode", "calendar 6.1.2 enabled",
		"contacts 8.1.0 enabled", "spreed 22.0.4 enabled", "> ADMIN_USER = admin"},
	"vaultwarden": {"Installiere Docker Engine …", "docker pull vaultwarden/server:1.35.2", "1.35.2: Pulling from vaultwarden/server",
		"Status: Downloaded newer image for vaultwarden/server:1.35.2", "Admin-Token als Argon2-Hash gespeichert.", "Container vaultwarden gestartet."},
	"gitea": {"Lade gitea 1.26.2 (linux-amd64) herunter …", "Lege Benutzer git und /var/lib/gitea an …", "Setting up postgresql-17 (17.6-1) ...",
		"gitea admin user create --admin --username gitadmin", "New user 'gitadmin' has been successfully created!", "systemctl enable --now gitea"},
	"bookstack": {"Installiere PHP 8.4, MariaDB und nginx …", "composer install --no-dev --no-interaction", "Generating optimized autoload files",
		"php artisan migrate --force", "INFO  Running migrations.", "php artisan bookstack:create-admin --email=admin@admin.com"},
	"paperless-ngx": {"Installiere Docker Engine …", "docker compose pull", " broker Pulled", " db Pulled", " gotenberg Pulled", " tika Pulled",
		" webserver Pulled", "docker compose up -d", "Superuser admin angelegt.", "> OCR_LANGUAGE = deu+eng"},
	"stirling-pdf": {"Installiere Docker Engine …", "docker pull stirlingtools/stirling-pdf:latest",
		"Status: Downloaded newer image for stirlingtools/stirling-pdf:latest", "Container stirling-pdf gestartet."},
	"immich": {"Installiere Docker Engine …", "docker compose pull", " database Pulled", " redis Pulled", " immich-machine-learning Pulled",
		" immich-server Pulled", "docker compose up -d", " Container immich_postgres  Started", " Container immich_machine_learning  Started",
		" Container immich_server  Started"},
	"jellyfin": {"Füge die Paketquelle repo.jellyfin.org hinzu …", "Get:5 https://repo.jellyfin.org/debian trixie InRelease [6,126 B]",
		"Reading package lists...", "apt-get install -y jellyfin", "The following NEW packages will be installed:",
		"  jellyfin jellyfin-ffmpeg7 jellyfin-server jellyfin-web", "Get:12 https://repo.jellyfin.org/debian trixie/main amd64 jellyfin-ffmpeg7 7.1.2-1 [79.1 MB]"},
}
