// Package webproxy shows the pages of PK95 Proxy: figures and the access log, hosts with their page views and
// availability, streams, access lists, certificates, security, the web firewall, error pages, maintenance and
// settings.
package webproxy

import (
	"math"
	"regexp"
	"strings"

	"pk95core/internal/format"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 Proxy"

// Register adds the pages.
func Register(h *modules.Host) {
	pageViews := &dailies{} // shared by hosts and views
	modules.Add(h, "proxy", "hosts", func() *hostsPage {
		return &hostsPage{Page: h.Page(modules.Head{Title: "Hosts", Lines: 1, Buttons: 1}, ui.SkFilters(2, "my-3"), skLine(), ui.SkTable(6, 5, 2)), views: pageViews}
	}, modules.Actions[*hostsPage]{
		"filter": (*hostsPage).filter, "resetSearch": (*hostsPage).resetSearch, "create": (*hostsPage).create, "edit": (*hostsPage).edit, "cancel": (*hostsPage).cancel, "save": (*hostsPage).save,
		"toggle": (*hostsPage).toggle, "maintenance": (*hostsPage).maintenance, "delete": (*hostsPage).delete, "deleteException": (*hostsPage).deleteException,
	})
	modules.Add(h, "proxy", "waf", func() *firewallPage {
		return newFirewallPage(h.Page(modules.Head{Title: "Web-Firewall", Lines: 1}, ui.SkTabs(4), ui.SkFilters(1, "mt-3"), ui.SkTiles(4, "grid-cols-2 lg:grid-cols-4", "h-[5.5rem]"), ui.SkCards(4, "h-72", "md:grid-cols-2")))
	}, modules.Actions[*firewallPage]{
		"show": (*firewallPage).show, "period": (*firewallPage).period, "filterBy": (*firewallPage).filterBy, "clearFilters": (*firewallPage).clearFilters, "older": (*firewallPage).older,
		"newException": (*firewallPage).newException, "cancel": (*firewallPage).cancel, "saveException": (*firewallPage).saveException, "saveSettings": (*firewallPage).saveSettings,
		"deleteCentralException": (*firewallPage).deleteCentralException, "deleteHostException": (*firewallPage).deleteHostException,
	})
	modules.Add(h, "proxy", "updates", func() *maintenance {
		return &maintenance{Page: h.Page(modules.Head{Title: "Wartung", Lines: 1, Buttons: 1}, ui.SkPanels(2, "h-64", "lg:grid-cols-2"), ui.SkPanel("h-40"))}
	}, modules.Actions[*maintenance]{"request": (*maintenance).request})
	modules.Add(h, "proxy", "settings", func() *settings {
		return &settings{Page: h.Page(modules.Head{Title: "Einstellungen"}, ui.SkPanels(4, "h-56", "lg:grid-cols-2")), Action: "404"}
	}, modules.Actions[*settings]{"saveGeneral": (*settings).saveGeneral, "saveDefault": (*settings).saveDefault})
}

// ---- times (the app sends milliseconds) and numbers --------------------------------------------

func date(ms int64) string     { return format.Millis(ms).Format("02.01.2006") }
func dateTime(ms int64) string { return format.Millis(ms).Format("02.01.2006, 15:04") }
func stamp(ms int64) string    { return format.DayClock(format.Millis(ms)) } // "08.11. 14:03:12"
func clock(ms int64) string    { return format.Millis(ms).Format("15:04") }

// uptime rounds down, so an outage never shows as 100 %.
func uptime(percent *float64) string {
	switch {
	case percent == nil:
		return "–"
	case *percent >= 100:
		return "100 %"
	}
	return format.Trim(math.Floor(*percent*100)/100, 2) + " %"
}

func plural(n int, one, many string) string {
	return format.Count(int64(n)) + " " + ui.When(n == 1, one, many)
}

// ---- colors ------------------------------------------------------------------------------------

// statusTone colors an HTTP status.
func statusTone(code int) string {
	switch {
	case code >= 500:
		return "text-rose-700 dark:text-rose-300"
	case code >= 400:
		return "text-amber-700 dark:text-amber-300"
	case code >= 300:
		return "text-cerulean-700 dark:text-cerulean-300"
	case code >= 200:
		return "text-green-700 dark:text-green-300"
	}
	return "text-gray-500"
}

var dots = map[string]string{"good": "bg-green-500", "warn": "bg-amber-500", "bad": "bg-rose-500", "maint": "bg-cerulean-500"}

func dotColor(tone string) string {
	if c, ok := dots[tone]; ok {
		return c
	}
	return "bg-gray-300 dark:bg-gray-600"
}

// ---- forms -------------------------------------------------------------------------------------

var breaks = regexp.MustCompile(`[\n,]+`)

// lines are the entries of a text, one per line or separated by commas.
func lines(text string) []string {
	out := []string{}
	for _, part := range breaks.Split(text, -1) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
