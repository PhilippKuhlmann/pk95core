package webproxy

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"pk95core/internal/figures"
	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// hostForm is a host in the form.
type hostForm struct {
	Kind        string      `json:"kind"`
	Domains     string      `json:"domains"`
	Scheme      string      `json:"scheme"`
	Host        string      `json:"upstream_host"`
	Port        modules.Num `json:"upstream_port"`
	SkipVerify  bool        `json:"skip_verify"`
	HostHeader  bool        `json:"upstream_host_header"`
	HTTPS       bool        `json:"force_https"`
	HSTS        bool        `json:"hsts"`
	TLS         string      `json:"tls_min"`
	BSI         bool        `json:"tls_bsi"`
	Headers     string      `json:"security_headers"`
	Access      modules.Num `json:"access_list_id"`
	Exploits    bool        `json:"block_exploits"`
	RedirectURL string      `json:"redirect_url"`
	Code        modules.Num `json:"redirect_code"`
	KeepPath    bool        `json:"redirect_keep_path"`
	Title       string      `json:"status_title"`
	Services    []string    `json:"status_hosts"`
	Maintenance bool        `json:"maintenance"`
	Bypass      bool        `json:"maintenance_bypass"`
	Text        string      `json:"maintenance_text"`
	Enabled     bool        `json:"enabled"`
	Notes       string      `json:"notes"`
}

func newHost(kind string) hostForm {
	return hostForm{Kind: cmp.Or(kind, "proxy"), Scheme: "http", HTTPS: true, TLS: "1.2", Headers: "basic", Access: "0", Code: "302", KeepPath: true, Services: []string{}}
}

func (h *panelHost) form() hostForm {
	f := hostForm{Kind: h.Kind, Domains: strings.Join(h.Domains, "\n"), Scheme: cmp.Or(h.Scheme, "http"), Host: h.Host, Port: h.Port, SkipVerify: h.SkipVerify, HostHeader: h.HostHeader,
		HTTPS: !h.AllowHTTP, HSTS: h.HSTS, TLS: cmp.Or(h.TLS, "1.2"), BSI: h.BSI, Headers: cmp.Or(h.Headers, "basic"), Access: modules.Num(strconv.FormatInt(h.Access, 10)), Exploits: h.Exploits,
		RedirectURL: h.RedirectURL, Code: h.Code, KeepPath: h.KeepPath, Title: h.Title, Maintenance: h.Maintenance, Bypass: h.Bypass, Text: h.Text, Enabled: h.Enabled, Notes: h.Notes, Services: []string{}}
	if f.Port == "0" {
		f.Port = ""
	}
	if f.Code == "" || f.Code == "0" {
		f.Code = "302"
	}
	for _, id := range h.Services {
		f.Services = append(f.Services, strconv.FormatInt(id, 10))
	}
	return f
}

// body is what the panel gets: all its fields, see automation.HostFields.
func (f *hostForm) body() map[string]any {
	number := func(n modules.Num) int64 { // the panel says what is wrong with a 0
		if v := n.Int(); v != nil {
			return *v
		}
		return 0
	}
	tls, headers, access, services := "1.2", f.Headers, number(f.Access), []int64{}
	if f.TLS == "1.3" {
		tls = f.TLS
	}
	if !slices.Contains([]string{"off", "basic", "strict"}, headers) {
		headers = "basic"
	}
	if f.Kind == "redirect" || f.Kind == "dead" { // everyone may see that
		access = 0
	}
	for _, id := range f.Services {
		if n, err := strconv.ParseInt(id, 10, 64); err == nil {
			services = append(services, n)
		}
	}
	scheme := "http"
	if f.Scheme == "https" {
		scheme = "https"
	}
	return map[string]any{
		"domains": lines(f.Domains), "scheme": scheme, "upstream_host": strings.TrimSpace(f.Host), "upstream_port": number(f.Port), "skip_verify": scheme == "https" && f.SkipVerify,
		"upstream_host_header": f.HostHeader, "hsts": f.HTTPS && f.HSTS, "tls_min": tls, "tls_bsi": f.BSI, "allow_http": !f.HTTPS, "block_exploits": f.Exploits, "security_headers": headers,
		"enabled": f.Enabled, "notes": f.Notes, "access_list_id": access, "kind": f.Kind, "redirect_url": strings.TrimSpace(f.RedirectURL), "redirect_code": number(f.Code),
		"redirect_keep_path": f.KeepPath, "status_title": f.Title, "status_hosts": services, "maintenance": f.Maintenance, "maintenance_bypass": f.Bypass, "maintenance_text": f.Text,
	}
}

// hostFirewall is the web firewall in the form. A Proxy without one shows nothing of it.
type hostFirewall struct {
	WAFOn      bool           `live:"wafOn,locked"`
	WAF        wafForm        `live:"waf"`
	Exceptions []wafException `live:"wafExceptions,locked"` // only deleted here
	WAFError   string         `live:"wafError,locked"`      // why the rules did not load, the host runs without them
	Profiles   []wafProfile   `live:"wafProfiles,locked"`

	// since PK95 Proxy 1.9.0: four levels, groups, limits and central settings
	Central   bool         `live:"wafV19,locked"`
	Groups    []ruleGroup  `live:"wafGroups,locked"`
	Defaults  *limitValues `live:"wafDefaults,locked"` // nil = unknown, a new host
	Suggested limitNumbers `live:"wafSuggested,locked"`
	Inherit   bool         `live:"wafInherit"`
	Effective tuningForm   `live:"wafEffective,locked"` // what holds while the host inherits
	Rules     *limitValues `live:"wafCentralDefaults,locked"`
}

// wafProfile takes back the rules that are wrong about an application.
type wafProfile struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// wafSettings are the central ones.
type wafSettings struct {
	Internal   bool           `json:"use_internal_networks"`
	Bypass     []string       `json:"bypass_cidrs"`
	NewMode    string         `json:"new_host_mode"`
	Central    *tuningValues  `json:"central"`
	Defaults   *limitValues   `json:"defaults"`
	Suggested  limitNumbers   `json:"suggested"`
	Exceptions []wafException `json:"exceptions"`
}

func limitsOrNone(v *limitValues) *limitValues {
	if v == nil {
		return &limitValues{}
	}
	return v
}

// ---- actions -----------------------------------------------------------------------------------

func (p *hostsPage) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Editing = newHost(p.Kind), "new"
	p.loadWAF(c, nil)
	return nil
}

func (p *hostsPage) edit(c *live.Ctx, a live.Args) error {
	h, _, err := p.find(c, a.Int(0))
	if h == nil || err != nil {
		return err
	}
	c.ClearErrors()
	p.Form, p.Editing = h.form(), strconv.FormatInt(h.ID, 10)
	p.loadWAF(c, h)
	return nil
}

func (p *hostsPage) cancel(c *live.Ctx, _ live.Args) error {
	p.Editing = ""
	c.ClearErrors()
	return nil
}

func (p *hostsPage) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	r := modules.Request{Method: http.MethodPost, Path: "/api/hosts", Body: p.Form.body()}
	if p.Editing != "new" {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/hosts/%s", p.Editing)
	}
	res, err := p.Send(c, r)
	if res == nil {
		return err
	}
	if p.Editing == "new" {
		var made struct {
			ID int64 `json:"id"`
		}
		if res.JSON(&made) == nil && made.ID > 0 {
			// it exists now: saving again must not create a second one
			p.Editing = strconv.FormatInt(made.ID, 10)
		}
	}
	if p.Editing != "new" && p.WAFOn && p.Form.Kind == "proxy" {
		res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/hosts/%s/waf", p.Editing), Body: p.WAF.body(p.Central, p.Inherit, p.Defaults), Field: modules.Under("waf.")})
		if res == nil {
			nameLines(c.Errors)
			return err
		}
	}
	c.Notice("success", "Gespeichert und in Caddy übernommen.")
	p.Editing = ""
	return nil
}

func (p *hostsPage) Updated(_ *live.Ctx, path string) error {
	if path == "waf.paranoia" {
		p.WAF.follow()
	}
	return nil
}

// deleteException works at once, not only on saving.
func (p *hostsPage) deleteException(c *live.Ctx, a live.Args) error {
	if p.Editing == "" || p.Editing == "new" {
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/hosts/%s/waf/exceptions/%s", p.Editing, a.String(0)), Done: "Ausnahme gelöscht.", Field: modules.Under("waf.")})
	if res != nil {
		p.Exceptions = without(p.Exceptions, a.String(0))
	}
	return err
}

// loadWAF reads the firewall for the form. A new host gets what the central settings say.
func (p *hostsPage) loadWAF(c *live.Ctx, h *panelHost) {
	p.hostFirewall = hostFirewall{Inherit: true, WAF: (&hostWAF{}).form(), Effective: formOf(tuningValues{}, nil)}
	status := wafStatus(c, &p.Page)
	if status == nil || h != nil && h.WAF == nil {
		return
	}
	p.WAFOn, p.Central = true, status.Targets != nil
	p.Load(c, "/api/waf/profiles", nil, &p.Profiles)
	if p.Central {
		p.Load(c, "/api/waf/groups", nil, &p.Groups)
		var s wafSettings
		if p.Load(c, "/api/waf/settings", nil, &s) == nil {
			p.Rules, p.Suggested = limitsOrNone(s.Defaults), s.Suggested
			if s.Central != nil {
				p.Effective = formOf(*s.Central, p.Rules)
			}
			// the Proxy starts a new host in this mode too: saving must not change it
			if h == nil && known(wafModes, s.NewMode) {
				p.WAF.Mode = s.NewMode
			}
		}
	}
	if h != nil && h.Kind == "proxy" {
		p.loadHostWAF(c, h.ID, status)
	}
}

func (p *hostsPage) loadHostWAF(c *live.Ctx, id int64, status *figures.WAFStatus) {
	var w hostWAF
	if f := p.Load(c, hostPath(id)+"/waf", nil, &w); f != nil {
		if p.WAFOn = false; f.Status == 0 {
			c.Notice("error", f.Text)
		}
		return
	}
	p.WAF, p.Exceptions = w.form(), w.Exceptions
	p.WAFError = cmp.Or(strings.TrimSpace(w.Error), wafErrors(status)[id])
	if p.Central && w.Limits != nil {
		p.Defaults, p.Suggested, p.Inherit = limitsOrNone(w.Defaults), w.Suggested, w.Inherit
		if w.Effective != nil {
			p.Effective = formOf(*w.Effective, p.Defaults)
		}
	}
}
