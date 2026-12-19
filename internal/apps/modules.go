package apps

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"pk95core/internal/version"
)

// Module is the part of Core that shows the pages of one app. It knows which versions of the app it
// understands: from Min on, below Max; "" = no limit.
type Module struct{ Min, Max string }

// Modules of this Core.
var Modules = map[string]Module{
	"ad":       {"1.0.0", "2.0.0"},
	"dns":      {"1.1.0", "2.0.0"}, // 1.1.0 brought zones and records
	"dyndns":   {"1.0.0", "2.0.0"},
	"file":     {"1.0.0", "2.0.0"},
	"proxapps": {"1.0.0", "2.0.0"},
	"proxy":    {"1.0.0", "2.0.0"},
	"time":     {"1.0.0", "2.0.0"},
	"uptime":   {"0.1.0", "2.0.0"},
}

func (m Module) tooOld(v string) bool { return m.Min != "" && version.Compare(v, m.Min) < 0 }
func (m Module) tooNew(v string) bool { return m.Max != "" && version.Compare(v, m.Max) >= 0 }

func (s *Service) module(a *App) (Module, bool) {
	def := s.catalog.Find(a.AppID)
	if def == nil {
		return Module{}, false
	}
	m, ok := s.modules[def.Module]
	return m, ok
}

// WithPages returns the apps whose pages can be shown, by name.
func (s *Service) WithPages(ctx context.Context) ([]*App, error) {
	all, err := s.Find(ctx, `WHERE status IN (?, ?)`, Running, Unhealthy)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(a *App) bool { return s.catalog.Find(a.AppID) == nil })
	slices.SortStableFunc(all, func(a, b *App) int { return strings.Compare(strings.ToLower(s.Name(a)), strings.ToLower(s.Name(b))) })
	return all, nil
}

// Locked says why the pages of an app cannot be shown, "" when they can.
func (s *Service) Locked(a *App) string {
	if a.Manifest == nil {
		return "Die App hat noch kein Manifest geliefert."
	}
	m, ok := s.module(a)
	if !ok {
		return "Für diese App ist in dieser Core-Version noch kein Modul enthalten."
	}
	speaks := slices.Contains(protocols, a.Manifest.Protocol)
	switch v := a.Manifest.Version; {
	case speaks && !m.tooOld(v) && !m.tooNew(v):
		return ""
	case speaks && m.tooOld(v):
		name := s.Name(a)
		return fmt.Sprintf("Das Core-Modul braucht %s ab Version %s, installiert ist %s. %s aktualisieren.", name, m.Min, v, name)
	default:
		return fmt.Sprintf("Das Core-Modul unterstützt Version %s (Protokoll %d) dieser App nicht. Core oder App aktualisieren.", v, a.Manifest.Protocol)
	}
}

// fits says whether a version of the app would work with its module. Not known counts as yes.
func (s *Service) fits(a *App, v string) bool {
	m, ok := s.module(a)
	return !ok || !version.Is(v) || !m.tooOld(v) && !m.tooNew(v)
}

// Hint is a remark on an update.
type Hint struct {
	Warn bool
	Text string
}

// UpdateHint says whether an update unlocks the pages of an app, or why it does not fit this Core;
// nil when there is nothing to say.
func (s *Service) UpdateHint(a *App) *Hint {
	m, ok := s.module(a)
	if !ok {
		return nil
	}
	name := s.Name(a)
	installed, available := version.Bare(a.Version), ""
	if version.Is(a.Available) {
		available = version.Bare(a.Available)
	}
	known := version.Is(installed)
	warn := func(format string, args ...any) *Hint { return &Hint{true, fmt.Sprintf(format, args...)} }
	switch {
	case available != "" && m.tooNew(available):
		return warn("Version %s braucht ein neueres PK95 Core. Aktualisiere zuerst PK95 Core, sonst bleiben die Seiten von %s gesperrt.", available, name)
	case available != "" && m.tooOld(available):
		return warn("Das Core-Modul braucht %s ab Version %s. Auch %s ist älter, eine passende Version ist noch nicht veröffentlicht.", name, m.Min, available)
	case known && m.tooOld(installed):
		locked := fmt.Sprintf("Die Seiten von %s sind gesperrt: Das Core-Modul braucht Version %s oder neuer", name, m.Min)
		switch {
		case available != "":
			return &Hint{Text: locked + ". Das Update auf " + available + " behebt das."}
		case a.Available != "":
			return &Hint{Text: locked + ". Ob dieser Build reicht, zeigt sich nach dem Aktualisieren."}
		}
		return warn("%s, installiert ist %s. Eine passende Version ist noch nicht veröffentlicht.", locked, installed)
	case known && m.tooNew(installed):
		return warn("%s %s ist neuer, als dieses PK95 Core kennt. Aktualisiere PK95 Core.", name, installed)
	}
	return nil
}
