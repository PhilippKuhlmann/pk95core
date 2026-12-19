// Package fileserver shows the pages of PK95 File: the server with its way into the domain, the shares, and
// who is connected.
package fileserver

import (
	"context"
	"net/http"
	"net/url"

	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 File"

// Register adds the pages.
func Register(h *modules.Host) {
	modules.Add(h, "file", "server", func() *server {
		return &server{Page: h.Page(modules.Head{Title: "Dateiserver", Lines: 1}, ui.SkPanel("h-36"), ui.SkTiles(4, "grid-cols-2 md:grid-cols-4", "h-32"), ui.SkPanel("h-60"), ui.SkPanel("h-[28rem]")),
			Form: setupForm{Hostname: "files", IPMode: managed}, JoinUser: "Administrator"}
	}, modules.Actions[*server]{
		"checkIp": (*server).checkIP, "startSetup": (*server).startSetup, "rejoin": (*server).rejoin, "joinWithPassword": (*server).joinWithPassword,
		"saveSettings": (*server).saveSettings,
	})
	modules.Add(h, "file", "shares", func() *shares {
		return &shares{page: page{Page: h.Page(modules.Head{Title: "Freigaben", Lines: 2, Buttons: 1}, ui.SkTable(5, 5, 2))}}
	}, modules.Actions[*shares]{
		"create": (*shares).create, "edit": (*shares).edit, "cancel": (*shares).cancel, "save": (*shares).save, "adopt": (*shares).adopt,
		"addPermission": (*shares).addPermission, "removePermission": (*shares).removePermission,
		"confirmDelete": (*shares).confirmDelete, "deleteShare": (*shares).delete,
		"openSnapshots": (*shares).openSnapshots, "snapshotNow": (*shares).snapshotNow, "deleteSnapshot": (*shares).deleteSnapshot,
	})
	modules.Add(h, "file", "sessions", func() *sessions {
		return &sessions{page: page{Page: h.Page(modules.Head{Title: "Sitzungen", Lines: 1}, ui.SkTable(4, 4, 1), ui.SkFilters(1, "mt-6"), ui.SkTable(3, 4, 1))}}
	}, modules.Actions[*sessions]{"disconnect": (*sessions).disconnect})
}

// page is a page that only has something to show once the server is in the domain.
type page struct {
	modules.Page
	notReady bool
	failed   *modules.Failure
}

// read is Load for the main data of the page; it keeps why there is none.
func (p *page) read(ctx context.Context, path string, query url.Values, dst any) bool {
	p.failed = p.Load(ctx, path, query, dst)
	if p.failed != nil && p.failed.Status == http.StatusConflict {
		p.notReady, p.failed = true, nil
		return false
	}
	return p.failed == nil
}

// access to a share
var access = []ui.Option{{Value: "read", Label: "Lesen"}, {Value: "change", Label: "Ändern"}, {Value: "full", Label: "Vollzugriff"}}
