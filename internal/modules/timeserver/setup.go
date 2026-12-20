package timeserver

import (
	"cmp"
	"context"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// setup explains how the devices get the time from PK95 Time, with its address filled in. With PK95 DNS
// it also shows the records Core keeps there for the name.
type setup struct {
	modules.Page

	failed *modules.Failure
	info   *setupInfo
	dns    *automation.TimeDNS
	ad     bool // PK95 AD is installed
}

type setupInfo struct {
	Ready        bool     `json:"ready"`
	Message      string   `json:"message"`
	IPv4         string   `json:"ipv4"`
	IPv6         string   `json:"ipv6"`
	DNSName      string   `json:"dns_name"`
	Port         int      `json:"port"`
	Allow        []string `json:"allow"`
	Synchronized *bool    `json:"synchronized"`
	Stratum      int      `json:"stratum"`
}

// address is the one for systems that can resolve names; the router and DHCP get the IPv4 address.
func (i *setupInfo) address() string { return cmp.Or(i.DNSName, i.IPv4) }

func (p *setup) Render(c *live.Ctx) (templ.Component, error) {
	var info setupInfo
	if p.failed = p.Load(c, "/api/client-setup", nil, &info); p.failed != nil {
		return setupView(p), nil
	}
	p.info = &info
	p.dns = timeDNS(c, &p.Page, info.DNSName)
	p.ad = installed(c, &p.Page, "ad")
	return setupView(p), nil
}

// syncDNS is "Jetzt abgleichen", adoptDNS "Von Core pflegen lassen".
func (p *setup) syncDNS(c *live.Ctx, _ live.Args) error { return report(c, p.Automation.SyncTimeDNS) }

func (p *setup) adoptDNS(c *live.Ctx, _ live.Args) error { return report(c, p.Automation.AdoptTimeDNS) }

func report(c *live.Ctx, do func(context.Context) (automation.TimeDNS, error)) error {
	r, err := do(c)
	if err != nil {
		return err
	}
	ok, text := r.Notice()
	if !ok {
		c.Notice("error", text)
		return nil
	}
	c.Notice("success", text)
	return nil
}
