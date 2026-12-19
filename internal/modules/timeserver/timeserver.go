// Package timeserver shows the pages of PK95 Time: the state of the clock, its sources, the devices that
// ask for the time, how to set them up, and the settings.
package timeserver

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"pk95core/internal/automation"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

const app = "PK95 Time"

// Register adds the pages.
func Register(h *modules.Host) {
	modules.Add(h, "time", "overview", func() *overview {
		return &overview{wizard: wizard{Page: h.Page(modules.Head{Title: "Übersicht", Lines: 1}, ui.SkTiles(3, "grid-cols-1 md:grid-cols-3", "h-40"), ui.SkPanel("h-64"))}, Range: day}
	}, modules.Actions[*overview]{"setRange": (*overview).setRange, "setup": (*overview).setup, "checkIp": (*overview).checkIP})

	known := &presetCache{}
	modules.Add(h, "time", "sources", func() *sources {
		return &sources{Page: h.Page(modules.Head{Title: "Zeitquellen", Lines: 1, Buttons: 1}, ui.SkPanel("h-56"), ui.SkPanel("h-56")), known: known}
	}, modules.Actions[*sources]{
		"create": (*sources).create, "edit": (*sources).edit, "cancel": (*sources).cancel, "save": (*sources).save, "toggle": (*sources).toggle,
		"deleteSource": (*sources).delete, "test": (*sources).test, "testForm": (*sources).testForm, "closeTest": (*sources).closeTest,
	})
	modules.Add(h, "time", "clients", func() *clients {
		return &clients{Page: h.Page(modules.Head{Title: "Clients", Lines: 1, Buttons: 1}, ui.SkPanel("h-52"), ui.SkFilters(2), ui.SkTable(8, 5, 1)), Hours: 24, Range: day}
	}, modules.Actions[*clients]{"setRange": (*clients).setRange, "clearCounters": (*clients).clearCounters})
	modules.Add(h, "time", "client-setup", func() *setup {
		return &setup{Page: h.Page(modules.Head{Title: "Clients einrichten", Lines: 1}, ui.SkPanel("h-32"), ui.SkPanels(4, "h-48", "xl:grid-cols-2"))}
	}, modules.Actions[*setup]{"syncDns": (*setup).syncDNS, "adoptDns": (*setup).adoptDNS})
	modules.Add(h, "time", "settings", func() *settings {
		return &settings{wizard: wizard{Page: h.Page(modules.Head{Title: "Einstellungen"}, ui.SkPanels(4, "h-64", "xl:grid-cols-2"))}}
	}, modules.Actions[*settings]{
		"retry": (*settings).retry, "saveServer": (*settings).saveServer, "openWizard": (*settings).openWizard, "closeWizard": (*settings).closeWizard,
		"saveAddress": (*settings).saveAddress, "removeNetwork": (*settings).removeNetwork, "saveDnsName": (*settings).saveDNSName, "saveSettings": (*settings).saveSettings,
		"checkIp": (*settings).checkIP,
	})
}

// ---- words of the app --------------------------------------------------------------------------

type state struct{ label, tone string }

type states map[string]state

func (s states) of(key string) state {
	if v, ok := s[key]; ok {
		return v
	}
	return state{cmp.Or(key, "–"), "gray"}
}

var (
	syncStates = states{"starting": {"Startet", "blue"}, "synced": {"Synchron", "green"}, "local": {"Lokale Uhr", "amber"}, "unsynced": {"Nicht synchron", "rose"}}

	serverStates = states{"serving": {"Antwortet", "green"}, "port_in_use": {"Port 123 belegt", "rose"}, "ip_missing": {"Adresse fehlt", "rose"},
		"ip_conflict": {"Adresse doppelt vergeben", "rose"}, "unconfigured": {"Nicht eingerichtet", "amber"}, "disabled": {"Ausgeschaltet", "gray"}}
)

// SyncState is the state of the clock in words, with its tone.
func SyncState(key string) (label, tone string) {
	s := syncStates.of(key)
	return s.label, s.tone
}

// periods of the statistics
const day = "24h"

var periods = []ui.Option{{Value: day, Label: "24 Stunden"}, {Value: "7d", Label: "7 Tage"}, {Value: "30d", Label: "30 Tage"}, {Value: "90d", Label: "90 Tage"}}

func periodOf(args live.Args) string {
	period := args.String(0)
	if !slices.ContainsFunc(periods, func(o ui.Option) bool { return o.Value == period }) {
		return day
	}
	return period
}

// warning is something PK95 Time noticed.
type warning struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// page is the page that deals with it, with the words of the link.
func (w warning) page() (key, link string) {
	switch w.Code {
	case "ip_missing", "ip_conflict":
		return "settings", "Zu den Einstellungen"
	case "unsynced", "local", "source_unreachable", "few_sources", "mixed_smear":
		return "sources", "Zu den Zeitquellen"
	}
	return "", ""
}

// status is /api/status.
type status struct {
	Now     string `json:"now"`
	Chronyd struct {
		State    string `json:"state"`
		Version  string `json:"version"`
		LastExit string `json:"last_exit"`
	} `json:"chronyd"`
	Server struct {
		State     string   `json:"state"`
		Message   string   `json:"message"`
		IPMode    string   `json:"ip_mode"`
		Interface string   `json:"interface"`
		IPv4      *address `json:"ipv4"`
		IPv6      *address `json:"ipv6"`
	} `json:"server"`
	Sync struct {
		State       string   `json:"state"`
		Reference   string   `json:"reference"`
		ReferenceIP string   `json:"reference_ip"`
		Leap        string   `json:"leap"`
		Stratum     int      `json:"stratum"`
		Offset      *float64 `json:"offset_ms"`
		RMS         float64  `json:"rms_offset_ms"`
		Frequency   *float64 `json:"frequency_ppm"`
		LastSync    int64    `json:"last_sync_at"`
		Since       int64    `json:"since"`
	} `json:"sync"`
	Warnings []warning `json:"warnings"`
}

// address is one the server answers on.
type address struct {
	Address   string `json:"address"`
	Present   bool   `json:"present"`
	Listening bool   `json:"listening"`
	Error     string `json:"error"`
}

func (a *address) state() string {
	switch {
	case a.Listening:
		return "antwortet"
	case a.Present:
		return "antwortet nicht"
	}
	return "nicht vorhanden"
}

// ---- formats -----------------------------------------------------------------------------------

// when: "14.11.2026, 08:14", "–" for never.
func when(ms int64) string {
	if ms == 0 {
		return "–"
	}
	return format.Millis(ms).Format("02.01.2006, 15:04")
}

func ago(ms int64, now time.Time) string {
	if ms == 0 {
		return "–"
	}
	return format.Ago(format.Millis(ms), now)
}

func ppm(v *float64) string {
	if v == nil {
		return "–"
	}
	sign := ""
	if *v < 0 {
		sign = "−"
	}
	return sign + format.Number(math.Abs(*v), 3) + " ppm"
}

// seconds: "33 s", "17 min", "2 h", "3 Tage".
func seconds(v float64) string {
	switch s := int64(math.Round(v)); {
	case s < 120:
		return fmt.Sprintf("%d s", s)
	case s < 7200:
		return fmt.Sprintf("%d min", s/60)
	case s < 172800:
		return fmt.Sprintf("%d h", s/3600)
	default:
		return fmt.Sprintf("%d Tage", s/86400)
	}
}

func stratum(n int) string {
	if n == 0 {
		return "–"
	}
	return fmt.Sprint(n)
}

// axisTime is the time below a chart, tipTime the one of a point.
func axisTime(ms int64, period string) string {
	if period == day {
		return format.Millis(ms).Format("15:04")
	}
	return format.Millis(ms).Format("02.01.")
}

func tipTime(ms int64, period string) string {
	if period == "90d" {
		return format.Millis(ms).Format("02.01.2006")
	}
	return format.Millis(ms).Format("02.01. 15:04")
}

// ---- presets of sources ------------------------------------------------------------------------

// preset is a well-known time server.
type preset struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Pool    bool     `json:"pool"`
	Servers []string `json:"servers"`
	NTS     bool     `json:"nts"`
	Smear   bool     `json:"smear"`
	Help    string   `json:"help"`
}

// presetCache keeps the presets: they only change with the version of the app.
type presetCache struct {
	mu   sync.Mutex
	key  string
	list []preset
}

func (k *presetCache) get(ctx context.Context, p *modules.Page) ([]preset, *modules.Failure) {
	key := ""
	if a, err := p.Apps.App(ctx, p.App); err == nil {
		key = fmt.Sprint(a.ID, " ", a.Version)
	}
	k.mu.Lock()
	list, same := k.list, key != "" && k.key == key
	k.mu.Unlock()
	if same {
		return list, nil
	}
	list = nil
	if f := p.Load(ctx, "/api/sources/presets", nil, &list); f != nil {
		return nil, f
	}
	k.mu.Lock()
	k.key, k.list = key, list
	k.mu.Unlock()
	return list, nil
}

// ---- PK95 DNS ----------------------------------------------------------------------------------

// timeDNS compares the records of the name in PK95 DNS, nil without a name or without PK95 DNS.
func timeDNS(ctx context.Context, p *modules.Page, name string) *automation.TimeDNS {
	if strings.TrimSpace(name) == "" || !installed(ctx, p, "dns") {
		return nil
	}
	r := p.Automation.CheckTimeDNS(ctx)
	return &r
}

func installed(ctx context.Context, p *modules.Page, id string) bool {
	_, err := p.Apps.App(ctx, id)
	return err == nil
}

// foreign says that a record is not Core's, but Core may take it over.
func foreign(r *automation.TimeDNS) bool {
	return slices.ContainsFunc(r.Records, func(rec automation.TimeRecord) bool { return rec.Adoptable })
}

// dnsNote brings PK95 DNS in line and says for the message what changed there.
func dnsNote(c *live.Ctx, p *modules.Page) (string, error) {
	r, err := p.Automation.SyncTimeDNS(c)
	if err != nil {
		return "", err
	}
	switch {
	case len(r.Changed) > 0:
		return " In PK95 DNS: " + strings.Join(r.Changed, ", ") + ".", nil
	case r.State == automation.TimeConflict:
		return " Den DNS-Eintrag in PK95 DNS hat nicht Core angelegt; er bleibt unverändert.", nil
	case r.State == automation.TimeError:
		return " PK95 DNS ließ sich nicht anpassen; Core versucht es erneut.", nil
	}
	return "", nil
}
