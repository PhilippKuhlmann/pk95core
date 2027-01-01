package webproxy

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// hostsPage lists the hosts with certificate, target and page views. It has the maintenance switch and the form.
type hostsPage struct {
	modules.Page
	views *dailies

	Kind  string `live:"kindFilter" url:"kind" except:""`
	Query string `live:"q" url:"q" except:""`

	Editing string   `live:"editing,locked"` // "" = list only, "new" or the id of the host
	Form    hostForm `live:"form"`
	hostFirewall

	failed   *modules.Failure
	hosts    []panelHost
	found    []panelHost // by the search, the tabs count them
	shown    []panelHost // of these the kind of the open tab
	lists    []hostAccess
	checks   map[int64]hostCheck
	wafWrong map[int64]string
	daily    daily
}

// panelHost is a host as the panel sends it.
type panelHost struct {
	ID          int64       `json:"id"`
	Kind        string      `json:"kind"`
	Domains     []string    `json:"domains"`
	Enabled     bool        `json:"enabled"`
	Scheme      string      `json:"scheme"`
	Host        string      `json:"upstream_host"`
	Port        modules.Num `json:"upstream_port"`
	SkipVerify  bool        `json:"skip_verify"`
	HostHeader  bool        `json:"upstream_host_header"`
	AllowHTTP   bool        `json:"allow_http"`
	HSTS        bool        `json:"hsts"`
	TLS         string      `json:"tls_min"`
	BSI         bool        `json:"tls_bsi"`
	Headers     string      `json:"security_headers"`
	Access      int64       `json:"access_list_id"`
	Exploits    bool        `json:"block_exploits"`
	RedirectURL string      `json:"redirect_url"`
	Code        modules.Num `json:"redirect_code"`
	KeepPath    bool        `json:"redirect_keep_path"`
	Title       string      `json:"status_title"`
	Services    []int64     `json:"status_hosts"`
	Maintenance bool        `json:"maintenance"`
	Bypass      bool        `json:"maintenance_bypass"`
	Text        string      `json:"maintenance_text"`
	Notes       string      `json:"notes"`
	WAF         *string     `json:"waf_mode"` // only a Proxy with web firewall sends it
	WAFInherit  *bool       `json:"waf_inherit"`
}

// first is the domain a host goes by.
func (h *panelHost) first() string {
	if len(h.Domains) == 0 {
		return "?"
	}
	return h.Domains[0]
}

func (h *panelHost) target() string {
	host := h.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return h.Scheme + "://" + host + ":" + string(h.Port)
}

// firewall is the mode to show at the host, only a reverse proxy has one.
func (h *panelHost) firewall() string {
	if h.Kind != "proxy" || h.WAF == nil {
		return ""
	}
	return *h.WAF
}

type hostAccess struct {
	ID    int64             `json:"id"`
	Name  string            `json:"name"`
	Users []json.RawMessage `json:"users"`
}

type hostCheck struct {
	Host    int64  `json:"host_id"`
	Known   bool   `json:"upstream_known"`
	Up      bool   `json:"upstream_up"`
	Error   string `json:"upstream_error"`
	Domains []struct {
		Domain string `json:"domain"`
		Status string `json:"status"`
		Until  int64  `json:"not_after"` // seconds
		Issuer string `json:"issuer"`
	} `json:"domains"`
}

var hostKinds = []ui.Option{
	{Value: "proxy", Label: "Reverse Proxy", Hint: "Leitet die Domain an einen Dienst in deinem Netz weiter."},
	{Value: "redirect", Label: "Weiterleitung", Hint: "Schickt Besucher der Domain zu einer anderen Adresse."},
	{Value: "dead", Label: "404-Host", Hint: "Belegt die Domain mit gültigem Zertifikat und antwortet immer mit 404."},
	{Value: "status", Label: "Statusseite", Hint: "Zeigt öffentlich, welche deiner Dienste laufen."},
}

// noHosts is what stands there while a kind has no host: title and text.
var noHosts = map[string][2]string{
	"":         {"Noch keine Hosts", "Ein Host leitet eine Domain an einen Dienst in deinem Netz weiter. Lege ihn zunächst deaktiviert an und schalte ihn ein, wenn Port 80 und 443 auf diesen Server zeigen."},
	"proxy":    {"Noch keine Reverse Proxys", "Ein Reverse Proxy leitet eine Domain an einen Dienst in deinem Netz weiter."},
	"redirect": {"Noch keine Weiterleitungen", "Eine Weiterleitung schickt Besucher einer Domain zu einer anderen Adresse, zum Beispiel von einer alten auf eine neue Domain."},
	"dead":     {"Noch keine 404-Hosts", "Ein 404-Host belegt eine Domain mit gültigem Zertifikat und antwortet immer mit „Nicht gefunden“. Das hilft bei Domains, die du besitzt, aber nicht nutzt."},
	"status":   {"Noch keine Statusseiten", "Eine Statusseite zeigt Besuchern öffentlich, welche deiner Dienste laufen. Sie enthält nur Domains und Zustände, keine internen Adressen."},
}

// ---- the list ----------------------------------------------------------------------------------

func (p *hostsPage) Render(c *live.Ctx) (templ.Component, error) {
	if !known(hostKinds, p.Kind) {
		p.Kind = ""
	}
	if p.failed = p.Load(c, "/api/hosts", nil, &p.hosts); p.failed != nil {
		p.hosts = nil
	}
	if p.Load(c, "/api/access-lists", nil, &p.lists) != nil {
		p.lists = nil
	}
	var checks []hostCheck
	if p.Load(c, "/api/hosts/checks", nil, &checks) != nil {
		checks = nil
	}
	p.checks = map[int64]hostCheck{}
	for _, check := range checks {
		p.checks[check.Host] = check
	}
	p.wafWrong = nil
	if slices.ContainsFunc(p.hosts, func(h panelHost) bool { return h.WAF != nil }) {
		p.wafWrong = wafErrors(wafStatus(c, &p.Page))
	}
	p.found, p.shown = nil, nil
	for _, h := range p.hosts {
		if h.matches(p.Query, p.listName(h.Access)) {
			p.found = append(p.found, h)
			if p.Kind == "" || p.Kind == h.Kind {
				p.shown = append(p.shown, h)
			}
		}
	}
	var err error
	p.daily, err = p.views.load(c, &p.Page, 7)
	return hostsView(p), err
}

func (p *hostsPage) filter(_ *live.Ctx, a live.Args) error {
	p.Kind = a.String(0)
	return nil
}

func (p *hostsPage) resetSearch(*live.Ctx, live.Args) error {
	p.Query = ""
	return nil
}

func (p *hostsPage) searching() bool { return strings.TrimSpace(p.Query) != "" }

func (p *hostsPage) listName(id int64) string {
	for _, l := range p.lists {
		if l.ID == id {
			return l.Name
		}
	}
	return ""
}

// tabs are the kinds with the number of their hosts, while searching of the hits.
func (p *hostsPage) tabs() []ui.Option {
	count := map[string]int{}
	for _, h := range p.found {
		count[h.Kind]++
	}
	out := []ui.Option{{Label: "Alle (" + strconv.Itoa(len(p.found)) + ")"}}
	for _, k := range hostKinds {
		out = append(out, ui.Option{Value: k.Value, Label: k.Label + " (" + strconv.Itoa(count[k.Value]) + ")"})
	}
	return out
}

func (p *hostsPage) active() (n int) {
	for _, h := range p.hosts {
		if h.Enabled {
			n++
		}
	}
	return n
}

// matches: every word of the search is somewhere in the domains, the target, the title, the notes or the
// name of the access list.
func (h *panelHost) matches(query, list string) bool {
	target, whole := h.Host, ""
	if target != "" {
		if h.Port != "" && h.Port != "0" {
			target += ":" + string(h.Port)
		}
		whole = cmp.Or(h.Scheme, "http") + "://" + target
	}
	text := strings.ToLower(strings.Join(append(slices.Clone(h.Domains), target, whole, h.RedirectURL, h.Title, h.Notes, list), "\n"))
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// breakable is a text as HTML that wraps after a dot, not inside a word.
func breakable(s string) string { return strings.ReplaceAll(templ.EscapeString(s), ".", ".<wbr>") }

// marked is the text as HTML with the words of the search marked.
func marked(text, query string) string {
	words := strings.Fields(query)
	if len(words) == 0 {
		return breakable(text)
	}
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	find, err := regexp.Compile("(?i)" + strings.Join(words, "|"))
	if err != nil { // no text: half a character
		return breakable(text)
	}
	var out strings.Builder
	at := 0
	for _, hit := range find.FindAllStringIndex(text, -1) {
		out.WriteString(breakable(text[at:hit[0]]) + `<mark class="rounded-sm bg-yellow-line px-0.5 text-inherit">` + breakable(text[hit[0]:hit[1]]) + "</mark>")
		at = hit[1]
	}
	return out.String() + breakable(text[at:])
}

// siteURL opens a domain in the browser, "" for a wildcard. Always https: Caddy serves every host with TLS.
func siteURL(domain string) string {
	if domain = strings.TrimSpace(domain); domain == "" || strings.Contains(domain, "*") {
		return ""
	}
	return "https://" + domain
}

// site is the address the row opens: the first domain that has one, "" when the host only has wildcards.
func (h *panelHost) site() string {
	for _, domain := range h.Domains {
		if site := siteURL(domain); site != "" {
			return site
		}
	}
	return ""
}

func openTip(site string, enabled bool) string {
	return site + " in neuem Tab öffnen" + ui.When(enabled, "", " (Host ist deaktiviert)")
}

// logOf is the log of a domain.
func (p *hostsPage) logOf(domain string) templ.SafeURL {
	return templ.URL(p.Link("log") + "?host=" + url.QueryEscape(domain))
}

// protection are the words of the column "Zugriff".
func (p *hostsPage) protection(h *panelHost) string {
	var out []string
	if h.Access != 0 {
		out = append(out, cmp.Or(p.listName(h.Access), "Zugriffsliste"))
	}
	for _, v := range []struct {
		on   bool
		text string
	}{{h.Exploits && h.Kind == "proxy", "Angriffsfilter"}, {h.HSTS, "HSTS"}, {h.TLS == "1.3", "TLS 1.3"}, {h.BSI, "BSI"}, {h.AllowHTTP, "HTTP erlaubt"}} {
		if v.on {
			out = append(out, v.text)
		}
	}
	return strings.Join(out, ", ")
}

// fact is a part of the line below a domain.
type fact struct {
	text, tone string // tone: the class of its colour
	tip        string // more words for the tip, "" = text
	waf        string // what it says of the web firewall
	domain     string // comes after the text, with the search marked
}

// contains says that the text has a word of the search.
func contains(text, query string) bool {
	return slices.ContainsFunc(strings.Fields(strings.ToLower(query)), func(word string) bool { return strings.Contains(strings.ToLower(text), word) })
}

func factsText(facts []fact) string {
	out := make([]string, len(facts))
	for i, f := range facts {
		out[i] = cmp.Or(f.tip, f.text)
	}
	return strings.Join(out, " · ")
}

// facts of a host, what is wrong first.
func (p *hostsPage) facts(h *panelHost) (out []fact) {
	reason := p.wafWrong[h.ID]
	if reason != "" {
		out = append(out, fact{text: "WAF-Fehler", tone: "text-red-text", tip: "WAF-Fehler: " + reason, waf: "error"})
	}
	if h.Maintenance {
		out = append(out, fact{text: ui.When(h.Bypass, "Wartung, intern erreichbar", "Wartung"), tone: "text-yellow-text"})
	}
	if h.Kind != "proxy" {
		out = append(out, fact{text: ui.LabelOf(hostKinds, h.Kind)})
	}
	if n := len(h.Domains) - 1; n > 0 {
		more := fact{text: plural(n, "weitere Domain", "weitere Domains"), tip: "auch " + strings.Join(h.Domains[1:], ", ")}
		if i := slices.IndexFunc(h.Domains, func(d string) bool { return contains(d, p.Query) }); i > 0 { // the search found another one than the first
			more.text, more.domain = "auch ", h.Domains[i]
		}
		out = append(out, more)
	}
	if reason == "" {
		switch mode := h.firewall(); mode {
		case "block":
			out = append(out, fact{text: "WAF blockiert", waf: mode})
		case "detect":
			out = append(out, fact{text: "WAF erkennt", waf: mode})
		}
	}
	if h.Kind == "proxy" && h.WAFInherit != nil && !*h.WAFInherit {
		out = append(out, fact{text: "eigene Regeln"})
	}
	if h.Notes != "" {
		out = append(out, fact{text: h.Notes})
	}
	return out
}

// tip of the domain in the list.
func (h *panelHost) tip() string { return h.first() + ": Zugriffe ansehen" }

// certState is the certificate cell of a host in two lines; tip has every domain.
type certState struct{ tone, word, below, tip string }

// certificate picks what needs attention first: one that is still missing, then the one that ends soonest.
func (p *hostsPage) certificate(c hostCheck) (s certState) {
	var tips []string
	missing, until := 0, int64(0)
	for _, d := range c.Domains {
		if d.Status != "ok" {
			missing++
			tips = append(tips, d.Domain+": Zertifikat ausstehend")
			continue
		}
		if until == 0 || d.Until < until {
			until = d.Until
		}
		tips = append(tips, d.Domain+": gültig bis "+date(d.Until*1000)+", ausgestellt von "+d.Issuer)
	}
	if len(c.Domains) == 0 {
		return s
	}
	s.tip = strings.Join(tips, ". ")
	left := p.daysLeft(until)
	switch {
	case missing > 0:
		s.tone, s.word, s.tip = "warn", "ausstehend", s.tip+". "+pending
		if len(c.Domains) > 1 {
			s.below = fmt.Sprintf("%d von %d Domains", missing, len(c.Domains))
		}
		return s
	case left < 0:
		s.tone, s.word, s.below = "bad", "abgelaufen", "am "+date(until*1000)
		return s
	case left == 0:
		s.tone, s.word = "warn", "endet heute"
	case left < 14:
		s.tone, s.word = "warn", "noch "+plural(left, "Tag", "Tage")
	default:
		s.tone, s.word = "good", "gültig"
	}
	s.below = "bis " + date(until*1000)
	return s
}

// edited is the host whose dialog is open, nil for a new one.
func (p *hostsPage) edited() *panelHost {
	for i := range p.hosts {
		if fmt.Sprint(p.hosts[i].ID) == p.Editing {
			return &p.hosts[i]
		}
	}
	return nil
}

// daysLeft of a certificate, the time in seconds.
func (p *hostsPage) daysLeft(until int64) int {
	return int(math.Floor(float64(until-p.Now().Unix()) / 86400))
}

// dailyNote says what the page views leave out.
func (p *hostsPage) dailyNote() string {
	note := "Seitenaufrufe ohne Bots"
	switch n := len(p.daily.Hidden); {
	case n == 1:
		note += " und ohne den ausgeblendeten Client "
	case n > 1:
		note += " und ohne " + strconv.Itoa(n) + " ausgeblendete Clients: "
	}
	return note + strings.Join(p.daily.Hidden, ", ")
}

// ---- actions -----------------------------------------------------------------------------------

// find reads a host again before something is done with it. raw is all the panel keeps of it.
func (p *hostsPage) find(c *live.Ctx, id int64) (host *panelHost, raw map[string]json.RawMessage, err error) {
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/hosts"})
	if res == nil {
		return nil, nil, err
	}
	var list []json.RawMessage
	if err := res.JSON(&list); err != nil {
		return nil, nil, err
	}
	for _, one := range list {
		var h panelHost
		if err := json.Unmarshal(one, &h); err != nil {
			return nil, nil, err
		}
		if h.ID == id {
			err := json.Unmarshal(one, &raw)
			return &h, raw, err
		}
	}
	c.Notice("error", "Den Host gibt es nicht mehr.")
	return nil, nil, nil
}

func (p *hostsPage) toggle(c *live.Ctx, a live.Args) error {
	h, raw, err := p.find(c, a.Int(0))
	if h == nil || err != nil {
		return err
	}
	return p.put(c, h, raw, "enabled", !h.Enabled, h.first()+ui.When(h.Enabled, " ist deaktiviert.", " ist aktiv."))
}

func (p *hostsPage) maintenance(c *live.Ctx, a live.Args) error {
	h, raw, err := p.find(c, a.Int(0))
	if h == nil || err != nil {
		return err
	}
	return p.put(c, h, raw, "maintenance", !h.Maintenance, ui.When(h.Maintenance, "Wartung von "+h.first()+" beendet.", h.first()+" zeigt jetzt die Wartungsseite."))
}

// put changes one field. The panel takes a host only as a whole and refuses fields that are not for input,
// so the others go back as they came.
func (p *hostsPage) put(c *live.Ctx, h *panelHost, raw map[string]json.RawMessage, field string, value any, done string) error {
	body := map[string]any{}
	for _, f := range automation.HostFields {
		if v, has := raw[f]; has {
			body[f] = v
		}
	}
	body[field] = value
	_, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: hostPath(h.ID), Body: body, Done: done})
	return err
}

func hostPath(id int64) string { return modules.Path("/api/hosts/%s", strconv.FormatInt(id, 10)) }

func (p *hostsPage) delete(c *live.Ctx, a live.Args) error {
	h, _, err := p.find(c, a.Int(0))
	if h == nil || err != nil {
		return err
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: hostPath(h.ID), Done: h.first() + " wurde gelöscht."})
	if res != nil && p.Editing == strconv.FormatInt(h.ID, 10) {
		p.Editing = ""
	}
	return err
}
