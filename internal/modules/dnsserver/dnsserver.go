// Package dnsserver shows the pages of PK95 DNS: how the network asks, the log of the queries, what is
// blocked, the own zones and records, the clients, the countries and the settings.
package dnsserver

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 DNS"

// versions of PK95 DNS that brought something the pages explain
const (
	countriesSince = "1.2.0"
	splitSince     = "1.3.0"
)

// Register adds the pages.
func Register(h *modules.Host) {
	modules.Add(h, "dns", "overview", func() *overview {
		return &overview{Hours: 24, Page: h.Page(modules.Head{Title: "Übersicht", Lines: 1, Buttons: 1, Wide: "w-56"}, ui.SkPanel("h-36"), ui.SkTiles(4, "grid-cols-2 md:grid-cols-4", "h-[46px]"), ui.SkPanel("h-72"),
			ui.SkPanels(4, "h-64", "md:grid-cols-2"))}
	}, modules.Actions[*overview]{"setRange": (*overview).setRange, "enable": (*overview).enable, "pause": (*overview).pause})
	modules.Add(h, "dns", "log", func() *queryLog {
		return &queryLog{Status: allQueries, Page: h.Page(modules.Head{Title: "Abfragen", Buttons: 3}, ui.SkFilters(3, "mt-2"), ui.SkTable(10, 5, 1))}
	}, modules.Actions[*queryLog]{
		"reload": (*queryLog).reload, "more": (*queryLog).more, "toggleAuto": (*queryLog).toggleAuto, "filterClient": (*queryLog).filterClient,
		"resetFilters": (*queryLog).resetFilters, "quick": (*queryLog).quick, "clear": (*queryLog).clear,
	})
	modules.Add(h, "dns", "lists", func() *lists {
		return &lists{Page: h.Page(modules.Head{Title: "Blocklisten", Buttons: 2}, ui.SkTable(4, 4, 1), ui.SkTable(3, 4, 1))}
	}, modules.Actions[*lists]{
		"create": (*lists).create, "edit": (*lists).edit, "pick": (*lists).pick, "cancel": (*lists).cancel, "save": (*lists).save,
		"toggle": (*lists).toggle, "refresh": (*lists).refresh, "delete": (*lists).delete,
	})
	modules.Add(h, "dns", "rules", func() *rules {
		return &rules{Check: question{Type: "A"}, Page: h.Page(modules.Head{Title: "Eigene Regeln", Lines: 1}, ui.SkPanels(2, "h-80", "xl:grid-cols-[3fr_2fr]"))}
	}, modules.Actions[*rules]{"retry": (*rules).retry, "save": (*rules).save, "runCheck": (*rules).runCheck})
	modules.Add(h, "dns", "records", func() *records {
		return &records{Form: newRecord("A"), Page: h.Page(modules.Head{Title: "DNS-Einträge", Lines: 1, Buttons: 2}, ui.SkTable(3, 4, 1), ui.SkFilters(3, "mt-2"), ui.SkTable(8, 4, 1))}
	}, modules.Actions[*records]{
		"resetFilters": (*records).resetFilters, "showZone": (*records).showZone, "cancel": (*records).cancel,
		"create": (*records).create, "edit": (*records).edit, "save": (*records).save, "toggle": (*records).toggle, "delete": (*records).delete,
		"createZone": (*records).createZone, "editZone": (*records).editZone, "saveZone": (*records).saveZone, "toggleZone": (*records).toggleZone, "deleteZone": (*records).deleteZone,
	})
	modules.Add(h, "dns", "services", func() *services {
		return &services{Page: h.Page(modules.Head{Title: "Dienste", Lines: 1}, ui.SkPanels(6, "h-40", "md:grid-cols-2 xl:grid-cols-3"))}
	}, modules.Actions[*services]{"retry": (*services).retry, "group": (*services).group, "save": (*services).save})
	modules.Add(h, "dns", "clients", func() *clients {
		return &clients{Page: h.Page(modules.Head{Title: "Clients", Lines: 1, Buttons: 1}, ui.SkTable(4, 4, 1), ui.SkTable(6, 4, 1))}
	}, modules.Actions[*clients]{
		"create": (*clients).create, "edit": (*clients).edit, "cancel": (*clients).cancel, "save": (*clients).save, "delete": (*clients).delete,
	})
	modules.Add(h, "dns", "settings", func() *settings {
		return &settings{Page: h.Page(modules.Head{Title: "Einstellungen"}, ui.SkPanels(6, "h-64", "xl:grid-cols-2"))}
	}, modules.Actions[*settings]{
		"retry": (*settings).retry, "save": (*settings).save, "test": (*settings).test,
		"addConditional": (*settings).addConditional, "removeConditional": (*settings).removeConditional,
		"clearCache": (*settings).clearCache, "clearLog": (*settings).clearLog, "resetStats": (*settings).resetStats,
	})
	// the overview and the dashboard link here, also while the app has no entry for it in its menu
	modules.AddSub(h, "dns", "countries", "Länder", func() *countries {
		return &countries{Mode: geoOff, Hours: 24, Page: h.Page(modules.Head{Title: "Länder", Lines: 1}, ui.SkTable(10, 4, 1), ui.SkPanel("h-32"))}
	}, modules.Actions[*countries]{"toggleFilter": (*countries).toggleFilter, "resetSearch": (*countries).resetSearch, "save": (*countries).save})
}

// ---- words of the app --------------------------------------------------------------------------

var (
	// what became of a query
	statuses = []ui.Option{{Value: "ok", Label: "Weitergeleitet"}, {Value: "allowed", Label: "Erlaubt"}, {Value: "blocked", Label: "Blockiert"}, {Value: "blocked_service", Label: "Dienst blockiert"},
		{Value: "blocked_country", Label: "Land blockiert"}, {Value: "safesearch", Label: "SafeSearch"}, {Value: "rewrite", Label: "Eigener Eintrag"}, {Value: "refused", Label: "Abgelehnt"},
		{Value: "error", Label: "Fehler"}}

	reasons = []ui.Option{{Value: "list", Label: "Liste"}, {Value: "custom", Label: "Eigene Regel"}, {Value: "service", Label: "Dienst"}, {Value: "safesearch", Label: "SafeSearch"},
		{Value: "record", Label: "DNS-Eintrag"}, {Value: "zone", Label: "Eigene Zone"}, {Value: "access", Label: "Zugriff nicht erlaubt"}, {Value: "any", Label: "ANY-Anfrage"},
		{Value: "ratelimit", Label: "Ratenlimit"}, {Value: "upstream", Label: "Upstream nicht erreichbar"}, {Value: "country", Label: "Länderfilter"}}

	// groups of the services, in this order
	serviceGroups = []ui.Option{{Value: "social", Label: "Soziale Netzwerke"}, {Value: "messenger", Label: "Messenger"}, {Value: "video", Label: "Video und Streaming"}, {Value: "music", Label: "Musik"},
		{Value: "gaming", Label: "Spiele"}, {Value: "shopping", Label: "Shopping"}, {Value: "ai", Label: "KI-Dienste"}, {Value: "other", Label: "Sonstige"}}

	// engines SafeSearch knows
	engines = []ui.Option{{Value: "google", Label: "Google"}, {Value: "bing", Label: "Bing"}, {Value: "duckduckgo", Label: "DuckDuckGo"}, {Value: "youtube", Label: "YouTube"},
		{Value: "yandex", Label: "Yandex"}, {Value: "pixabay", Label: "Pixabay"}}

	// periods in hours
	periods = []ui.Option{{Value: "24", Label: "24 Std."}, {Value: "168", Label: "7 Tage"}, {Value: "720", Label: "30 Tage"}}
)

// period is one of the periods, else a day.
func period(hours int64) int64 {
	if hours == 168 || hours == 720 {
		return hours
	}
	return 24
}

func offers(list []ui.Option, value string) bool {
	return slices.ContainsFunc(list, func(o ui.Option) bool { return o.Value == value })
}

// blocked says that nobody got an answer because of a rule.
func blocked(status string) bool {
	return status == "blocked" || status == "blocked_service" || status == "blocked_country"
}

// badge is the color of a status.
func badge(status string) string {
	switch {
	case blocked(status):
		return "bg-rose-100 text-rose-800 dark:bg-rose-900/70 dark:text-rose-100"
	case status == "allowed":
		return "bg-green-100 text-green-800 dark:bg-green-900/70 dark:text-green-100"
	case status == "safesearch" || status == "rewrite":
		return "bg-cerulean-100 text-cerulean-800 dark:bg-cerulean-900 dark:text-cerulean-100"
	case status == "refused" || status == "error":
		return "bg-amber-100 text-amber-900 dark:bg-amber-900/70 dark:text-amber-100"
	}
	return ui.Tone("gray")
}

// safeSearch is "enabled" and a switch for each engine; what the app does not name is on.
func safeSearch(stored map[string]bool) map[string]bool {
	out := map[string]bool{"enabled": false}
	for _, e := range engines {
		out[e.Value] = true
	}
	for key, on := range stored {
		out[key] = on
	}
	return out
}

// ---- texts -------------------------------------------------------------------------------------

// upstream is a server PK95 DNS asks, with how it answered since the start.
type upstream struct {
	Address   string   `json:"address"`
	OK        bool     `json:"ok"`
	Average   *float64 `json:"avg_ms"`
	Queries   int64    `json:"queries"`
	Failures  int64    `json:"failures"`
	LastError string   `json:"last_error"`
}

// idle: just added and never asked, which is no failure.
func (u upstream) idle() bool    { return !u.OK && u.Queries == 0 && u.LastError == "" }
func (u upstream) failing() bool { return !u.OK && !u.idle() }

func (u upstream) dot() string {
	switch {
	case u.OK:
		return "bg-green-500"
	case u.idle():
		return "bg-gray-400 dark:bg-gray-500"
	}
	return "bg-rose-500"
}

// status is what PK95 DNS says about itself.
type status struct {
	Version string `json:"version"`
	DNS     struct {
		Listen string `json:"listen"`
		Error  string `json:"error"`
	} `json:"dns"`
	Protection protection `json:"protection"`
	Rules      struct {
		Lists int64 `json:"lists"`
		List  int64 `json:"list_rules"`
		Own   int64 `json:"custom_rules"`
	} `json:"rules"`
	Cache struct {
		Entries int64 `json:"entries"`
		Hits    int64 `json:"hits"`
		Misses  int64 `json:"misses"`
	} `json:"cache"`
	Upstreams []upstream `json:"upstreams"`
}

func share(part, all int64) string {
	if all <= 0 {
		return format.Percent(0)
	}
	return format.Percent(float64(part) / float64(all) * 100)
}

func plural(n int, one, many string) string {
	return format.Count(int64(n)) + " " + ui.When(n == 1, one, many)
}

// took is the time of an answer, "–" when nobody knows it.
func took(ms *float64) string {
	if ms == nil {
		return "–"
	}
	return format.AnswerTime(*ms)
}

// clock is a time of the last day or so: only the time when it was today.
func clock(ms int64, now time.Time) string {
	at := format.Millis(ms)
	if at.Format(time.DateOnly) == now.In(format.Zone).Format(time.DateOnly) {
		return at.Format("15:04")
	}
	return at.Format("02.01., 15:04")
}

// lines are the entries of a text field, one on each line; commas separate them too.
func lines(text string) []string {
	out := []string{} // the app wants a list
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' }) {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

var dots = strings.NewReplacer(".", ".<wbr>", ":", ":<wbr>")

// breakable is a name or an address that only wraps after a dot or a colon: with break-all a table would
// squeeze its column to a few pixels.
func breakable(text string) templ.Component { return templ.Raw(dots.Replace(templ.EscapeString(text))) }

// remove deletes something.
func remove(p *modules.Page, c *live.Ctx, path, done string) (bool, error) {
	res, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: path, Done: done})
	return res != nil, err
}
