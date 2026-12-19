package webproxy

import (
	"cmp"
	"net/http"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// maintenance is what remains of it under Core: Caddy, the panel and the system come with the image. Here are
// the database of countries, the check for known vulnerabilities and what ran.
type maintenance struct {
	modules.Page
	failed *modules.Failure
	data   *upkeep
}

type upkeep struct {
	Agent        *agent   `json:"agent"`
	AgentError   string   `json:"agent_error"`
	Queued       bool     `json:"queued"`
	GeoIP        int64    `json:"geoip_date"`
	Go           string   `json:"go_version"`
	Modules      []module `json:"modules"`
	CaddyGo      string   `json:"caddy_go_version"` // since 1.12.2
	CaddyModules []module `json:"caddy_modules"`
	Report       struct {
		At           int64  `json:"checked_at"`
		Error        string `json:"error"`
		Vulns        []vuln `json:"vulns"`
		CaddyChecked bool   `json:"caddy_checked"`
		CaddyError   string `json:"caddy_error"`
	} `json:"vulns"`
}

type agent struct {
	Running    string `json:"running"`
	At         int64  `json:"checked_at"`
	Debian     string `json:"debian"`
	Kernel     string `json:"kernel"`
	Components []struct {
		Name      string `json:"name"`
		Installed string `json:"installed"`
	} `json:"components"`
	Runs []run `json:"runs"`
}

type run struct {
	ID      int64  `json:"id"`
	Started int64  `json:"started"`
	Action  string `json:"action"`
	Trigger string `json:"trigger"`
	OK      bool   `json:"ok"`
	Changes []any  `json:"changes"`
	Error   string `json:"error"`
	Log     string `json:"log"`
}

func (r *run) result() string {
	switch {
	case !r.OK:
		return "Fehlgeschlagen"
	case len(r.Changes) > 0:
		return plural(len(r.Changes), "Paket", "Pakete")
	}
	return "Erledigt"
}

type module struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

type vuln struct {
	ID        string `json:"id"`
	Module    string `json:"module"`
	Version   string `json:"version"`
	Component string `json:"component"`
}

var runNames = map[string]string{"check": "Prüfung", "security": "Sicherheitsupdates", "all": "Alle Updates", "caddy": "Caddy", "panel": "PK95 Proxy",
	"geoip": "Länder-Datenbank", "firewall": "Ländersperre"}

func runName(action string) string { return cmp.Or(runNames[action], action) }

func (u *upkeep) busy() bool { return u.Queued || u.Agent != nil && u.Agent.Running != "" }

func (u *upkeep) activity() string {
	if u.Agent != nil && u.Agent.Running != "" {
		return runName(u.Agent.Running) + " läuft …"
	}
	return "Auftrag wartet auf den Update-Dienst …"
}

// program is one of the two the check looks at.
type program struct {
	Name, Go, Error string
	Modules         []module
	Vulns           []vuln
	At              int64 // 0 = not checked yet
}

func (p *program) tone() string {
	switch {
	case p.Error != "", len(p.Vulns) == 0 && p.At == 0:
		return "warn"
	case len(p.Vulns) > 0:
		return "bad"
	}
	return "good"
}

func (p *program) state() string {
	switch {
	case p.Error != "":
		return p.Error
	case p.At == 0:
		return "Schwachstellenprüfung steht noch aus"
	case len(p.Vulns) > 0:
		return plural(len(p.Vulns), "bekannte Schwachstelle", "bekannte Schwachstellen") + " laut OSV"
	}
	return "Keine bekannten Schwachstellen laut OSV (" + stamp(p.At) + ")"
}

// programs are the panel and, since 1.12.2, Caddy. A finding that names none belongs to the panel.
func (u *upkeep) programs() []program {
	panel := program{Name: app, Go: u.Go, Modules: u.Modules, Error: u.Report.Error, At: u.Report.At}
	caddy := program{Name: "Caddy", Go: u.CaddyGo, Modules: u.CaddyModules, Error: cmp.Or(u.Report.CaddyError, u.Report.Error)}
	if u.Report.CaddyChecked {
		caddy.At = u.Report.At
	}
	for _, v := range u.Report.Vulns {
		if v.Component == "caddy" {
			caddy.Vulns = append(caddy.Vulns, v)
		} else {
			panel.Vulns = append(panel.Vulns, v)
		}
	}
	if u.CaddyGo == "" && !u.Report.CaddyChecked && u.Report.CaddyError == "" {
		return []program{panel}
	}
	return []program{panel, caddy}
}

func (p *maintenance) Render(c *live.Ctx) (templ.Component, error) {
	if p.failed = p.Load(c, "/api/updates", nil, &p.data); p.failed != nil {
		p.data = nil
	}
	return maintenanceView(p), nil
}

func (p *maintenance) request(c *live.Ctx, args live.Args) error {
	action := args.String(0)
	if action != "check" && action != "geoip" {
		return nil // the others come with the image
	}
	_, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/updates/request", Body: map[string]any{"action": action}, Done: runName(action) + " angestoßen."})
	return err
}
