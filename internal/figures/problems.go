package figures

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/store"
)

// Problem needs a look; Href leads to the page that helps.
type Problem struct {
	Bad             bool
	Text, App, Href string
}

// recent: failed updates and backups that are older are history.
const recent = 7 * 24 * time.Hour

// Problems collects everything that needs a look, the worst first.
func (s *Service) Problems(ctx context.Context) ([]Problem, error) {
	list, err := s.apps.Find(ctx, `ORDER BY id`)
	if err != nil {
		return nil, err
	}
	// the apps are asked side by side, so a slow one does not hold up the others
	found := make([]*Figures, len(list))
	var wait sync.WaitGroup
	for i, a := range list {
		if a.Status == apps.Running {
			wait.Go(func() { found[i] = s.For(ctx, a) })
		}
	}
	wait.Wait()

	var out []Problem
	for i, a := range list {
		out = append(out, s.problemsOf(a, found[i])...)
	}
	since := s.now().Add(-recent)
	for _, a := range list {
		failed, err := s.recentFailures(ctx, a, since)
		if err != nil {
			return nil, err
		}
		out = append(out, failed...)
	}
	core, err := s.apps.CoreStatus(ctx)
	if err != nil {
		return nil, err
	}
	if l := core.Last; l != nil && (l.Result == "failed" || l.Result == "rolled_back") && !l.At.Before(since) {
		text := "Letztes Update von PK95 Core ist fehlgeschlagen."
		if l.Result == "rolled_back" {
			text = "Letztes Update von PK95 Core ist fehlgeschlagen, die vorige Version läuft wieder."
		}
		out = append(out, Problem{Text: text, App: "core", Href: "/apps"})
	}
	slices.SortStableFunc(out, func(a, b Problem) int {
		switch {
		case a.Bad == b.Bad:
			return 0
		case a.Bad:
			return -1
		}
		return 1
	})
	return out, nil
}

func (s *Service) problemsOf(a *apps.App, f *Figures) []Problem {
	name, home := s.apps.Name(a), "/apps/"+a.AppID
	var out []Problem
	add := func(bad bool, page, text string) {
		href := home
		if page != "" {
			href += "/" + page
		}
		out = append(out, Problem{bad, text, a.AppID, href})
	}
	switch a.Status {
	case apps.Failed, apps.Unhealthy, apps.Stopped:
		text := name + " läuft nicht"
		switch {
		case a.Error != "":
			text += ": " + a.Error
		case a.Status == apps.Stopped:
			text += " (gestoppt)"
		default:
			text += "."
		}
		add(a.Status != apps.Stopped, "", text)
		return out
	case apps.Running:
	default:
		return nil // installing or updating: the cards show that
	}
	if f.Error != "" {
		if def := s.apps.Catalog().Find(a.AppID); def != nil && def.Module != "" {
			add(false, "", name+" antwortet nicht: "+f.Error)
		}
		return out
	}
	for _, w := range f.Warnings {
		add(w.Bad, w.Page, w.Text)
	}
	if p := f.Proxy; p != nil {
		for _, h := range p.Down {
			text := "Proxy-Host " + h.Domain + " ist nicht erreichbar"
			if h.Error != "" {
				text += ": " + h.Error
			} else {
				text += "."
			}
			add(true, "hosts", text)
		}
		for _, c := range p.Expiring {
			switch {
			case c.Days < 0:
				add(true, "certificates", "Zertifikat für "+c.Domain+" ist abgelaufen.")
			case c.Days == 1:
				add(false, "certificates", "Zertifikat für "+c.Domain+" läuft in 1 Tag ab.")
			default:
				add(false, "certificates", fmt.Sprintf("Zertifikat für %s läuft in %d Tagen ab.", c.Domain, c.Days))
			}
		}
		switch {
		case p.Vulns == 1:
			add(true, "updates", name+": 1 bekannte Schwachstelle.")
		case p.Vulns > 1:
			add(true, "updates", fmt.Sprintf("%s: %d bekannte Schwachstellen.", name, p.Vulns))
		}
	}
	if u := f.Uptime; u != nil {
		for _, m := range u.DownMonitors {
			add(true, "monitors", "Monitor „"+m+"“ ist ausgefallen.")
		}
	}
	return out
}

// recentFailures: the last backup and the last update of the app, when they failed.
func (s *Service) recentFailures(ctx context.Context, a *apps.App, since time.Time) ([]Problem, error) {
	var out []Problem
	add := func(text string) { out = append(out, Problem{Text: text, App: a.AppID, Href: "/apps/" + a.AppID}) }
	backups, err := s.apps.FindBackups(ctx, `WHERE app_id = ? ORDER BY id DESC LIMIT 1`, a.AppID)
	if err != nil {
		return nil, err
	}
	if len(backups) > 0 && backups[0].Status == "failed" && !backups[0].Created.Before(since) {
		add("Letzte Sicherung von " + s.apps.Name(a) + " ist fehlgeschlagen.")
	}
	updates, err := s.events.Find(ctx, `WHERE app_id = ? AND type IN ('core.update.done', 'core.update.failed') AND occurred_at >= ?
		ORDER BY occurred_at DESC, id DESC LIMIT 1`, a.AppID, store.DBTime(since))
	if err != nil {
		return nil, err
	}
	if len(updates) > 0 && updates[0].Type == "core.update.failed" {
		add("Letztes Update von " + s.apps.Name(a) + " ist fehlgeschlagen.")
	}
	return out, nil
}
