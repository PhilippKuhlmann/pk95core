package directory

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"pk95core/internal/figures"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const maxServers = 5

// timeState is /api/time, from PK95 AD 1.4.0. The app never sets the clock, the domain controller runs on
// the one of the Proxmox host: it is only compared with the servers.
type timeState struct {
	figures.ADTime
	Servers []string     `json:"servers"`
	Sources []timeSource `json:"sources"`
	Serving ntpState     `json:"serving"`
}

// ntpState is the time service for the members of the domain.
type ntpState struct {
	Running   bool   `json:"running"`
	Available *bool  `json:"available"`
	Message   string `json:"message"`
}

func (n *ntpState) off() bool { return no(n.Available) }

func (n *ntpState) text() string {
	switch {
	case n.off():
		return "nicht verfügbar" + ui.When(n.Message != "", " ("+n.Message+")", "")
	case n.Running:
		return "wird verteilt"
	}
	return "aus"
}

// timeSource is a server the clock is compared with.
type timeSource struct {
	Address   string   `json:"address"`
	Name      string   `json:"name"`
	Stratum   *int     `json:"stratum"`
	Reachable bool     `json:"reachable"`
	Selected  bool     `json:"selected"`
	OffsetMS  *float64 `json:"offset_ms"`
	LastRx    *float64 `json:"last_rx_s"`
}

func (s *timeSource) stratum() string {
	if s.Stratum == nil {
		return "–"
	}
	return fmt.Sprint(*s.Stratum)
}

// answered: "vor 33 s", "vor 4 min", "vor 2 h".
func (s *timeSource) answered() string {
	if s.LastRx == nil {
		return "–"
	}
	switch seconds := int(*s.LastRx); {
	case seconds < 120:
		return fmt.Sprintf("vor %d s", seconds)
	case seconds < 7200:
		return fmt.Sprintf("vor %d min", seconds/60)
	default:
		return fmt.Sprintf("vor %d h", seconds/3600)
	}
}

// signed is an offset with its sign, or what stands there without one.
func signed(ms *float64, none string) string {
	if ms == nil {
		return none
	}
	return ui.When(*ms >= 0, "+", "−") + figures.Offset(*ms)
}

// light is the color of the check "Zeit (NTP)": green, amber or rose. A clock that is wrong counts as well.
func (p *domainPage) light(n ntpState) string {
	tone := "ok"
	if p.clock != nil {
		tone = p.clock.Tone()
	}
	switch {
	case n.Running && tone == "bad", !n.Running && !n.off():
		return "bad"
	case n.Running && tone != "warn":
		return "ok"
	}
	return "warn"
}

// lightHint explains it.
func (p *domainPage) lightHint(n ntpState) string {
	if n.off() {
		return n.Message
	}
	if p.clock != nil && (p.clock.Tone() == "warn" || p.clock.Tone() == "bad") {
		return p.clock.Message
	}
	return ""
}

// timeServer is the address clients use for PK95 Time, "" when it does not run or serve yet. It is the IPv4:
// the domain controller then needs no name for it.
func (p *domainPage) timeServer(ctx context.Context) string {
	a := p.Running(ctx, "time")
	if a == nil {
		return ""
	}
	client, err := p.Apps.Client(a)
	if err != nil {
		return ""
	}
	var info struct {
		Ready bool   `json:"ready"`
		IPv4  string `json:"ipv4"`
	}
	res, err := client.Within(3*time.Second).Get(ctx, "/api/client-setup", nil)
	if err != nil || !res.OK() || res.JSON(&info) != nil || !info.Ready {
		return ""
	}
	return info.IPv4
}

func (p *domainPage) addServer(*live.Ctx, live.Args) error {
	if len(p.Servers) < maxServers {
		p.Servers = append(p.Servers, "")
	}
	return nil
}

func (p *domainPage) removeServer(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	if i := args.Int(0); i >= 0 && i < int64(len(p.Servers)) {
		p.Servers = slices.Delete(p.Servers, int(i), int(i)+1)
	}
	return nil
}

func (p *domainPage) saveServers(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	servers := filled(p.Servers)
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/time", Field: modules.Under(""), Body: map[string]any{"servers": servers},
		Done: ui.When(len(servers) == 0, "Gespeichert: keine Referenz für die Uhr.", "Zeitserver gespeichert.")})
	if res == nil {
		return err
	}
	var t timeState
	if err := res.JSON(&t); err != nil {
		return err
	}
	p.Servers = append([]string{}, t.Servers...)
	return nil
}

func filled(rows []string) []string {
	out := []string{}
	for _, row := range rows {
		if row = strings.TrimSpace(row); row != "" {
			out = append(out, row)
		}
	}
	return out
}

// usePK95Time puts PK95 Time first. The other servers stay behind it: without PK95 Time the app goes on with
// them.
func (p *domainPage) usePK95Time(c *live.Ctx, args live.Args) error {
	address := p.timeServer(c)
	if address == "" {
		c.Notice("error", "PK95 Time ist nicht eingerichtet oder antwortet nicht.")
		return nil
	}
	rest := slices.DeleteFunc(filled(p.Servers), func(s string) bool { return s == address })
	p.Servers = append([]string{address}, rest...)
	p.Servers = p.Servers[:min(len(p.Servers), maxServers)]
	return p.saveServers(c, args)
}
