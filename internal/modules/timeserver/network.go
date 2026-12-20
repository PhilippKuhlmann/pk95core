package timeserver

import (
	"cmp"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// wizard asks for the server's own address: IPv4, if wanted IPv6, and the name for the instructions. It
// is on the overview until there is an address, later in the settings. Each address is checked with the
// app first; a port 123 in use does not stop it, the app then says so.
type wizard struct {
	modules.Page
	Net      network          `live:"net"`
	Defaults *defaults        `live:"netDefaults,locked"` // nil until they were read
	Checks   map[string]check `live:"ipChecks,locked"`    // by "ipv4" and "ipv6"
}

type network struct {
	IPMode  string `json:"ip_mode"`
	IPv4    string `json:"ipv4"`
	IPv6    string `json:"ipv6"`
	DNSName string `json:"dns_name"`
}

// defaults is what the app knows about the network around it.
type defaults struct {
	Interface string   `json:"interface"`
	Subnet4   string   `json:"subnet4"`
	Prefixes6 []string `json:"prefixes6"`
	HostIPs   []string `json:"host_ips"`
	IPv4      string   `json:"ipv4"`        // its suggestion
	Source    string   `json:"ipv4_source"` // env, probe or nothing
	Existing  *string  `json:"existing_ipv4"`
}

type check struct {
	IP        string `json:"ip"`
	OK        bool   `json:"ok"`
	PortInUse bool   `json:"port_in_use"`
	Message   string `json:"message"`
}

const existing = "existing"

func modeOf(mode string) string {
	if mode == existing {
		return existing
	}
	return "managed"
}

func nameOf(name string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(name)), ".")
}

// hostIPs are the addresses the LXC already has.
func (d *defaults) hostIPs(family string) []string {
	var out []string
	for _, ip := range d.HostIPs {
		if validIP(ip, family) {
			out = append(out, ip)
		}
	}
	return out
}

func validIP(ip, family string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Zone() == "" && a.Is4() == (family == "ipv4")
}

// suggestion is the address to start with. Versions before 1.0.2 do not name one of the LXC.
func (d *defaults) suggestion(mode string) string {
	if mode != existing {
		return d.IPv4
	}
	if d.Existing != nil {
		return *d.Existing
	}
	if ips := d.hostIPs("ipv4"); len(ips) > 0 {
		return ips[0]
	}
	return ""
}

// network reads the saved network.
func (w *wizard) network(c *live.Ctx) (*network, *defaults, *modules.Failure) {
	var n struct {
		network
		Defaults defaults `json:"defaults"`
	}
	if f := w.Load(c, "/api/network", nil, &n); f != nil {
		return nil, nil, f
	}
	return &n.network, &n.Defaults, nil
}

// open fills the form with the saved network; a server without an address gets the suggestion.
func (w *wizard) open(c *live.Ctx) *modules.Failure {
	n, d, failed := w.network(c)
	if failed != nil {
		return failed
	}
	n.IPMode = modeOf(n.IPMode)
	if n.IPv4 == "" {
		n.IPv4 = d.suggestion(n.IPMode)
	}
	w.Net, w.Defaults, w.Checks = *n, d, nil
	return nil
}

func (w *wizard) Updated(c *live.Ctx, path string) error {
	switch path {
	case "net.ip_mode":
		w.Net.IPMode = modeOf(w.Net.IPMode)
		w.Net.IPv4, w.Net.IPv6, w.Checks = "", "", nil
		if w.Defaults != nil {
			w.Net.IPv4 = w.Defaults.suggestion(w.Net.IPMode)
		}
		c.ClearErrors("net.ipv4", "net.ipv6")
	case "net.ipv4":
		w.Net.IPv4 = strings.TrimSpace(w.Net.IPv4)
		delete(w.Checks, "ipv4")
	case "net.ipv6":
		w.Net.IPv6 = strings.TrimSpace(w.Net.IPv6)
		delete(w.Checks, "ipv6")
	case "net.dns_name":
		w.Net.DNSName = nameOf(w.Net.DNSName)
	}
	return nil
}

// ask has the app check an address; false = that did not work.
func (w *wizard) ask(c *live.Ctx, family, ip string) (bool, error) {
	query := url.Values{"ip": {ip}, "mode": {modeOf(w.Net.IPMode)}}
	res, err := w.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/network/check?" + query.Encode(), Field: modules.Under("net.")})
	if res == nil {
		return false, err
	}
	var r check
	if err := res.JSON(&r); err != nil {
		return false, err
	}
	r.IP = cmp.Or(r.IP, ip)
	if w.Checks == nil {
		w.Checks = map[string]check{}
	}
	w.Checks[family] = r
	return true, nil
}

// checkIP is "Prüfen" next to an address.
func (w *wizard) checkIP(c *live.Ctx, args live.Args) error {
	family, ip := args.String(0), ""
	switch family {
	case "ipv4":
		ip = strings.TrimSpace(w.Net.IPv4)
	case "ipv6":
		ip = strings.TrimSpace(w.Net.IPv6)
	default:
		return nil
	}
	c.ClearErrors("net." + family)
	if ip == "" {
		c.Errors.Add("net."+family, "Bitte eine Adresse angeben.")
		return nil
	}
	_, err := w.ask(c, family, ip)
	return err
}

// saveNetwork checks the addresses that changed and saves; true when it worked.
func (w *wizard) saveNetwork(c *live.Ctx) (bool, error) {
	c.ClearErrors()
	n := network{IPMode: modeOf(w.Net.IPMode), IPv4: strings.TrimSpace(w.Net.IPv4), IPv6: strings.TrimSpace(w.Net.IPv6), DNSName: nameOf(w.Net.DNSName)}
	if !validIP(n.IPv4, "ipv4") {
		c.Errors.Add("net.ipv4", "Bitte eine IPv4-Adresse angeben.")
	}
	if n.IPv6 != "" && !validIP(n.IPv6, "ipv6") {
		c.Errors.Add("net.ipv6", "Bitte eine IPv6-Adresse angeben oder das Feld leer lassen.")
	}
	if len(c.Errors) > 0 {
		return false, nil
	}
	old, _, _ := w.network(c)
	if old == nil {
		old = &network{}
	}
	for _, a := range []struct{ family, ip, before string }{{"ipv4", n.IPv4, old.IPv4}, {"ipv6", n.IPv6, old.IPv6}} {
		if a.ip == "" || a.ip == a.before && n.IPMode == old.IPMode {
			continue
		}
		if ok, err := w.ask(c, a.family, a.ip); !ok {
			return false, err
		}
		if r := w.Checks[a.family]; !r.OK {
			c.Errors.Add("net."+a.family, cmp.Or(r.Message, "Die Adresse ist nicht frei."))
		}
	}
	if len(c.Errors) > 0 {
		return false, nil
	}
	if res, err := w.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/network", Body: n, Field: modules.Under("net.")}); res == nil {
		return false, err
	}
	w.Net, w.Checks = n, nil
	done := "DNS-Name gespeichert."
	if old.IPv4 != n.IPv4 || old.IPv6 != n.IPv6 || old.IPMode != n.IPMode {
		done = "Adresse gespeichert. chronyd startet neu, nach wenigen Sekunden antwortet der Zeitserver auf " + n.IPv4 + "."
	}
	note, err := dnsNote(c, &w.Page)
	c.Notice("success", done+note)
	return true, err
}
