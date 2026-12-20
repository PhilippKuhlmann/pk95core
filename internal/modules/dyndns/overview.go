package dyndns

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// overview shows the addresses of this connection, the state of the entries and the latest changes.
type overview struct {
	page
	Detected *detected `live:"detected,locked"` // what every source answered, only to look at

	failed *modules.Failure
	status *status
	recent []change
	list   providers
}

// status is /api/status.
type status struct {
	Scheduler struct {
		State string `json:"state"`
		Last  int64  `json:"last_check_at"`
		Next  int64  `json:"next_check_at"`
	} `json:"scheduler"`
	IP       addresses         `json:"ip"`
	Entries  map[string]int    `json:"entries"` // by state, and "total"
	Warnings []modules.Warning `json:"warnings"`
}

type addresses struct {
	IPv4 address `json:"ipv4"`
	IPv6 address `json:"ipv6"`
}

// address is one of this connection.
type address struct {
	Address string `json:"address"`
	Prefix  string `json:"prefix"` // of the home network, only IPv6
	Source  string `json:"source"`
	Since   int64  `json:"since"`
	State   string `json:"state"`
	Error   string `json:"error"`
}

// detected are the answers of the sources.
type detected struct {
	IPv4 answers `json:"ipv4"`
	IPv6 answers `json:"ipv6"`
}

type answers struct {
	Sources []struct {
		ID      string `json:"id"`
		Address string `json:"address"`
		Code    string `json:"code"`
		Took    int64  `json:"ms"`
	} `json:"sources"`
}

var codes = []ui.Option{{Value: "ok", Label: "In Ordnung"}, {Value: "timeout", Label: "Keine Antwort"}, {Value: "invalid", Label: "Keine gültige Adresse"},
	{Value: "private", Label: "Private Adresse"}, {Value: "cgnat", Label: "CGNAT-Adresse"}, {Value: "wrong_family", Label: "Falsche Adressfamilie"}, {Value: "disagree", Label: "Weicht ab"},
	{Value: "no_address", Label: "Keine Adresse"}, {Value: "network", Label: "Nicht erreichbar"}, {Value: "badauth", Label: "Anmeldung abgelehnt"}}

func codeText(code string) string {
	if number, ok := strings.CutPrefix(code, "http_"); ok {
		return "HTTP " + number
	}
	return ui.LabelOf(codes, code)
}

// sourceText: "http:api.ipify.org" → "Webdienst api.ipify.org".
func sourceText(id string) string {
	kind, name, _ := strings.Cut(id, ":")
	switch kind {
	case "http":
		return "Webdienst " + name
	case "interface":
		return "Schnittstelle " + name
	case "fritzbox":
		return "FRITZ!Box"
	case "":
		return "–"
	}
	return id
}

// remedy is the page that deals with a warning, with the words of the link.
func remedy(code string) (page, link string) {
	switch code {
	case "auth_failed":
		return "accounts", "Zu den Konten"
	case "blocked", "retrying":
		return "entries", "Zu den Einträgen"
	case "detection_failed", "sources_disagree", "no_ipv6":
		return "settings", "Zu den Einstellungen"
	}
	return "", ""
}

func (p *overview) Render(c *live.Ctx) (templ.Component, error) {
	var st status
	if p.failed = p.Load(c, "/api/status", nil, &st); p.failed == nil {
		p.status = &st
	}
	var latest changes
	p.Load(c, "/api/history", url.Values{"limit": {"8"}}, &latest) // without it the list is empty
	p.recent = latest.Items
	return overviewView(p), nil
}

// detect asks every source at once; the entries stay as they are.
func (p *overview) detect(c *live.Ctx, _ live.Args) error {
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/ip/detect"})
	if res == nil {
		return err
	}
	var found detected
	if err := res.JSON(&found); err != nil {
		return err
	}
	p.Detected = &found
	return nil
}

func (p *overview) closeDetect(_ *live.Ctx, _ live.Args) error {
	p.Detected = nil
	return nil
}
