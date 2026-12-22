package proxapps

import (
	"net/http"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// settings are what new deployments start with, and the networks to choose from.
type settings struct {
	page
	Form   settingsForm `live:"form"`
	Loaded bool         `live:"loaded,locked"`

	profiles []profile
	key      string
}

type settingsForm struct {
	VMIDMin       modules.Num `json:"vmid_min"`
	VMIDMax       modules.Num `json:"vmid_max"`
	Pattern       string      `json:"vmid_pattern"`
	Timezone      string      `json:"timezone"`
	Tags          string      `json:"default_tags"`
	AptUpgrade    bool        `json:"apt_upgrade"`
	DestroyOnFail bool        `json:"destroy_on_failure"`
	Keys          string      `json:"authorized_keys"`
}

type deployerKey struct {
	Public string `json:"public_key"`
}

func (p *settings) Render(c *live.Ctx) (templ.Component, error) {
	var list struct {
		Profiles []profile `json:"profiles"`
	}
	if !p.Loaded {
		p.Loaded = p.read(c, "/api/settings", nil, &p.Form)
	}
	if !p.Loaded || !p.read(c, "/api/profiles", nil, &list) {
		return unreachable(&p.page), nil
	}
	p.profiles = list.Profiles
	var key deployerKey
	p.Load(c, "/api/deployer-key", nil, &key) // without it the page says that it cannot be read
	p.key = key.Public
	return settingsView(p), nil
}

func (p *settings) Updated(c *live.Ctx, field string) error {
	modules.Forget(c, field)
	return nil
}

func (p *settings) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	f := p.Form
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/settings", Done: "Einstellungen gespeichert.", Body: map[string]any{
		"vmid_min": f.VMIDMin.Typed(), "vmid_max": f.VMIDMax.Typed(), "vmid_pattern": f.Pattern, "timezone": f.Timezone, "default_tags": f.Tags,
		"apt_upgrade": f.AptUpgrade, "destroy_on_failure": f.DestroyOnFail, "authorized_keys": f.Keys,
	}})
	if res == nil || err != nil {
		return err
	}
	return res.JSON(&p.Form) // as it was stored: without what tags may not hold
}

func (p *settings) regenerateKey(c *live.Ctx, _ live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/deployer-key", Done: "Neues Deployer-Schlüsselpaar erzeugt. Bestehende Container bekommen es, sobald PK95 ProxApps sie das nächste Mal erreicht."})
	return err
}

func (p *settings) deleteProfile(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: path("/api/profiles/%s", args.Int(0)), Done: "Netzwerkprofil gelöscht."})
	return err
}

// ---- a network profile -------------------------------------------------------------------------

type profilePage struct {
	page
	ID     int64       `live:"profileId,locked" url:"id" except:"0"` // 0 = a new one
	Loaded bool        `live:"loaded,locked"`
	Form   profileForm `live:"form"`

	preview string
}

type profileForm struct {
	Name         string      `json:"name"`
	Bridge       string      `json:"bridge"`
	VLAN         modules.Num `json:"vlan"`
	CIDR         string      `json:"cidr"`
	Gateway      string      `json:"gateway"`
	DNS          string      `json:"dns"`
	SearchDomain string      `json:"searchdomain"`
	PoolStart    string      `json:"pool_start"`
	PoolEnd      string      `json:"pool_end"`
	Pattern      string      `json:"vmid_pattern"`
	Firewall     bool        `json:"firewall"`
	Default      bool        `json:"is_default"`
}

// vlan is the number for ProxApps, nil without one; what is none goes as it was typed.
func vlan(n modules.Num) any {
	if v := n.Typed(); v != "" {
		return v
	}
	return nil
}

func (p *profilePage) Render(c *live.Ctx) (templ.Component, error) {
	if p.ID != 0 && !p.Loaded {
		if p.Loaded = p.read(c, path("/api/profiles/%s", p.ID), nil, &p.Form); !p.Loaded {
			return unreachable(&p.page), nil
		}
	}
	if f := p.Form; f.Pattern != "" {
		p.preview = p.example(c)
	}
	return profileView(p), nil
}

// example is a VMID the pattern makes, "" when ProxApps does not answer: the form works without it.
func (p *profilePage) example(c *live.Ctx) string {
	client, err := p.Client(c)
	if err != nil {
		return ""
	}
	f := p.Form
	res, err := client.Post(c, "/api/profiles/preview", map[string]any{"vmid_pattern": f.Pattern, "cidr": f.CIDR, "pool_start": f.PoolStart, "vlan": vlan(f.VLAN)})
	var answer struct {
		Text string `json:"text"`
	}
	if err != nil || !res.OK() || res.JSON(&answer) != nil {
		return ""
	}
	return answer.Text
}

func (p *profilePage) Updated(c *live.Ctx, field string) error {
	modules.Forget(c, field)
	return nil
}

func (p *profilePage) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	f := p.Form
	r := modules.Request{Method: http.MethodPost, Path: "/api/profiles", Body: map[string]any{
		"name": f.Name, "bridge": f.Bridge, "vlan": vlan(f.VLAN), "cidr": f.CIDR, "gateway": f.Gateway, "dns": f.DNS, "searchdomain": f.SearchDomain,
		"pool_start": f.PoolStart, "pool_end": f.PoolEnd, "vmid_pattern": f.Pattern, "firewall": f.Firewall, "is_default": f.Default,
	}}
	if p.ID != 0 {
		r.Method, r.Path = http.MethodPut, path("/api/profiles/%s", p.ID)
	}
	res, err := p.Send(c, r)
	if res == nil || err != nil {
		return err
	}
	p.Later(c.Request, "Netzwerkprofil „"+f.Name+"“ gespeichert.")
	c.Redirect(p.Link("settings"), false)
	return nil
}
