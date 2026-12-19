package proxapps

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/automation"
	"pk95core/internal/live"
	"pk95core/internal/modules"
)

// start shows the connections, the newest deployments and the catalog.
type start struct {
	page
	counts      map[string]int
	profiles    int
	connections []connection
	recent      []deployment
	apps        []product
	links       map[int64]*automation.Link
}

// shelf is the catalog as the app gives it.
type shelf struct {
	Apps   []product `json:"apps"`
	Errors []struct {
		File  string `json:"file"`
		Error string `json:"error"`
	} `json:"errors"`
}

func (p *start) Render(c *live.Ctx) (templ.Component, error) {
	if !p.load(c) {
		return unreachable(&p.page), nil
	}
	p.links = links(c, p.Host)
	return startView(c, p), nil
}

func (p *start) load(ctx context.Context) bool {
	var summary struct {
		Deployments map[string]int `json:"deployments"`
		Profiles    int            `json:"profiles"`
	}
	var apps shelf
	var newest struct {
		List list `json:"list"`
	}
	ok := p.read(ctx, "/api/summary", nil, &summary) && p.readConnections(ctx, &p.connections) &&
		p.read(ctx, "/api/apps", nil, &apps) && p.read(ctx, "/api/deployments", url.Values{"limit": {"8"}}, &newest)
	p.counts, p.profiles, p.apps, p.recent = summary.Deployments, summary.Profiles, apps.Apps, newest.List.Items
	return ok
}

// connectionStatus is one connection with its servers. It loads by itself: a server that does not answer
// would hold up the page.
type connectionStatus struct {
	modules.Page
	ID   int64  `live:"connectionId,locked"`
	Name string `live:"name,locked"`
	URL  string `live:"url,locked"`
}

// server is what Proxmox said.
type server struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Version string `json:"version"`
	Nodes   []node `json:"nodes"`
	Guests  int    `json:"guests"`
}

// proxmox is how long a question may take that ProxApps has to ask Proxmox.
const proxmox = 30 * time.Second

func (p *connectionStatus) Placeholder(*live.Ctx) templ.Component { return connectionWaits() }

func (p *connectionStatus) Render(c *live.Ctx) (templ.Component, error) {
	var s server
	if f := p.LoadWithin(c, proxmox, path("/api/connections/%s/status", p.ID), nil, &s); f != nil {
		return connectionSilent(f.Text), nil
	}
	return connectionView(p, &s), nil
}

// catalog are the apps ProxApps can roll out.
type catalog struct {
	page
	Search string `live:"search"`

	shelf shelf
}

func (p *catalog) Render(c *live.Ctx) (templ.Component, error) {
	if !p.read(c, "/api/apps", nil, &p.shelf) {
		return unreachable(&p.page), nil
	}
	return catalogView(p), nil
}

// found are the apps the search leaves.
func (p *catalog) found() []product {
	q := strings.ToLower(strings.TrimSpace(p.Search))
	if q == "" {
		return p.shelf.Apps
	}
	var out []product
	for _, a := range p.shelf.Apps {
		if strings.Contains(strings.ToLower(a.Name+" "+a.Summary+" "+a.Category+" "+strings.Join(a.Tags, " ")), q) {
			out = append(out, a)
		}
	}
	return out
}
