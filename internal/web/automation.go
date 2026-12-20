package web

import (
	"cmp"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/format"
	"pk95core/internal/live"
)

// automationPage is the page "Automatik": what Core connects by itself, and the apps it did it for.
type automationPage struct {
	server *Server

	BaseDomain string `live:"baseDomain"`
	Proxy      bool   `live:"proxy"`
	DNS        bool   `live:"dns"`
	Uptime     bool   `live:"uptime"`
	PublicIP   string `live:"publicIp"`
	Detected   string `live:"detectedIp,locked"` // public address Core found itself
	LANIP      string `live:"lanIp"`

	storedDomain string
	storedLAN    string
	lan          automation.Detection
	links        []*automation.Link
}

func (s *Server) registerAutomation() {
	type action = func(*automationPage, *live.Ctx, live.Args) error
	live.Register(s.live, "automation", func() *automationPage { return &automationPage{server: s} }, live.Options[*automationPage]{
		Actions: map[string]action{
			"save": (*automationPage).save, "loadLanIp": (*automationPage).loadLAN, "detectLanIp": (*automationPage).detectLAN,
			"syncDns": (*automationPage).syncDNS, "recheck": (*automationPage).recheck, "forget": (*automationPage).forget,
		},
	})
}

// settings are the keys in the database with their fields.
func (p *automationPage) settings() map[string]any {
	return map[string]any{
		"automation_base_domain": &p.BaseDomain, "automation_proxy": &p.Proxy, "automation_dns": &p.DNS,
		"automation_uptime": &p.Uptime, "automation_public_ip": &p.PublicIP, "automation_lan_ip": &p.LANIP,
	}
}

func (p *automationPage) Mount(c *live.Ctx) error {
	for key, dst := range p.settings() {
		if err := p.server.store.Setting(c, key, dst); err != nil {
			return err
		}
	}
	if p.PublicIP == "" {
		p.Detected, _ = p.server.Automation.PublicAddress(c) // the page also works without
	}
	return nil
}

func (p *automationPage) Render(c *live.Ctx) (templ.Component, error) {
	for key, dst := range map[string]any{"automation_base_domain": &p.storedDomain, "automation_lan_ip": &p.storedLAN} {
		if err := p.server.store.Setting(c, key, dst); err != nil {
			return nil, err
		}
	}
	var err error
	if p.links, err = p.server.Automation.Links(c); err != nil {
		return nil, err
	}
	// only what is known: looking again starts a container
	p.lan = p.server.Automation.LastDetection()
	return automationView(p), nil
}

var domain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func ipv4(v string) bool {
	a, err := netip.ParseAddr(v)
	return err == nil && a.Is4()
}

func (p *automationPage) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.BaseDomain = strings.ToLower(strings.Trim(p.BaseDomain, " .\t\n"))
	p.PublicIP, p.LANIP = strings.TrimSpace(p.PublicIP), strings.TrimSpace(p.LANIP)
	if p.BaseDomain != "" && !domain.MatchString(p.BaseDomain) {
		c.Errors.Add("baseDomain", "Eine Domain wie example.de, ohne https:// und ohne Pfad.")
	}
	if p.PublicIP != "" && !ipv4(p.PublicIP) {
		c.Errors.Add("publicIp", "Eine IPv4-Adresse wie 203.0.113.10.")
	}
	if p.LANIP != "" && !ipv4(p.LANIP) {
		c.Errors.Add("lanIp", "Eine IPv4-Adresse aus deinem Netz wie 192.168.1.20.")
	}
	if len(c.Errors) > 0 {
		return nil
	}
	for key, value := range map[string]any{
		"automation_base_domain": p.BaseDomain, "automation_proxy": p.Proxy, "automation_dns": p.DNS,
		"automation_uptime": p.Uptime, "automation_public_ip": p.PublicIP, "automation_lan_ip": p.LANIP,
	} {
		if err := p.server.store.PutSetting(c, key, value); err != nil {
			return err
		}
	}
	c.Notice("success", "Automatik gespeichert.")
	return nil
}

// loadLAN looks for the LAN address once, on the first visit.
func (p *automationPage) loadLAN(c *live.Ctx, _ live.Args) error {
	p.server.Automation.DetectLAN(c, false)
	return nil
}

func (p *automationPage) detectLAN(c *live.Ctx, _ live.Args) error {
	if d := p.server.Automation.DetectLAN(c, true); d.IP != "" {
		c.Notice("success", "Erkannt: "+d.IP+".")
	} else {
		c.Notice("error", "LAN-IP nicht erkannt: "+d.Error)
	}
	return nil
}

// syncDNS catches up the local records of all apps, also those of PK95 Time.
func (p *automationPage) syncDNS(c *live.Ctx, _ live.Args) error {
	changed, open, err := p.server.Automation.SyncDNS(c)
	if err != nil {
		return err
	}
	time, err := p.server.Automation.SyncTimeDNS(c)
	if err != nil {
		return err
	}
	changed += len(time.Changed)
	if (time.State == automation.TimeConflict || time.State == automation.TimeError) && time.Name != "" {
		open = append(open, time.Name)
	}
	switch {
	case len(open) > 0:
		text := "Noch offen: " + strings.Join(open, ", ") + ". Den Grund siehst du in der Liste."
		if changed > 0 {
			text = fmt.Sprintf("%d angelegt oder angepasst. ", changed) + text
		}
		c.Notice("error", text)
	case changed == 1:
		c.Notice("success", "1 DNS-Eintrag angelegt oder angepasst.")
	case changed > 1:
		c.Notice("success", fmt.Sprintf("%d DNS-Einträge angelegt oder angepasst.", changed))
	default:
		c.Notice("success", "Alle DNS-Einträge sind aktuell.")
	}
	return nil
}

func (p *automationPage) recheck(c *live.Ctx, args live.Args) error {
	l, err := p.server.Automation.Recheck(c, args.Int(0))
	if err != nil {
		return notFound(err)
	}
	if l.State == automation.Active {
		c.Notice("success", l.Domain+" ist jetzt aktiv.")
	} else {
		c.Notice("error", cmp.Or(l.Message, "DNS passt noch nicht."))
	}
	return nil
}

func (p *automationPage) forget(c *live.Ctx, args live.Args) error {
	return p.server.Automation.Forget(c, args.Int(0))
}

// looking says that nobody has looked for the LAN address yet.
func (p *automationPage) looking() bool { return p.lan.At.IsZero() }

func (p *automationPage) publicHelp() string {
	found := ""
	if p.Detected != "" {
		found = " (gerade " + p.Detected + ")"
	}
	return "Leer lassen: Core ermittelt sie selbst" + found + ". Nötig nur bei mehreren Anschlüssen oder wenn die Ermittlung scheitert."
}

func (p *automationPage) lanHelp() string {
	switch {
	case p.looking():
		return "Leer lassen: Core ermittelt sie selbst, das läuft gerade."
	case p.lan.IP != "":
		return "Leer lassen: Core nimmt die erkannte Adresse " + p.lan.IP + " (Route des LXC ins Internet, geprüft " + format.DateTime(p.lan.At) +
			"). Ein Eintrag hier hat immer Vorrang."
	}
	return "Nicht erkannt: " + cmp.Or(p.lan.Error, "unbekannter Fehler") + " Trag die Adresse von Hand ein."
}

func linkTone(state string) string {
	switch state {
	case automation.Active:
		return "bg-green-500"
	case automation.PendingDNS:
		return "bg-amber-500"
	case automation.Failed:
		return "bg-rose-500"
	}
	return "bg-gray-300 dark:bg-gray-600"
}

// linkParts says what Core created for an app.
func linkParts(l *automation.Link) string {
	host, record, monitors := "kein Proxy-Host", "kein DNS-Eintrag", "Monitore"
	if l.HostID != 0 {
		host = "Proxy-Host"
	}
	if l.RecordID != 0 {
		record = "DNS → " + l.Answer
	}
	if len(l.Monitors) == 1 {
		monitors = "Monitor"
	}
	return fmt.Sprintf("%s · %s · %d %s", host, record, len(l.Monitors), monitors)
}
