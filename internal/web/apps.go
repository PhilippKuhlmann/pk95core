package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/catalog"
	"pk95core/internal/live"
)

// appsPage is the page "Apps": Core itself, the installed apps and the rest of the catalog. Docker and
// the registry take a moment, so the page opens at once with its skeleton.
type appsPage struct {
	server *Server

	docker          bool
	core            *apps.CoreStatus
	mine            []appCard
	more            []*catalog.App
	running         int
	updates         int
	run             *apps.Run
	progress        []apps.Progress
	last            *apps.Summary
	polling         bool
	canUpdateCore   bool
	catalogIsFilled bool
}

// appCard is an installed app with what its card shows.
type appCard struct {
	*apps.App
	def  *catalog.App
	open string // its first page, "" = none
	hint *apps.Hint
}

func (s *Server) registerApps() {
	type action = func(*appsPage, *live.Ctx, live.Args) error
	live.Register(s.live, "apps", func() *appsPage { return &appsPage{server: s} }, live.Options[*appsPage]{
		Defer: true,
		Actions: map[string]action{
			"activate": (*appsPage).activate, "start": (*appsPage).start, "stop": (*appsPage).stop, "restart": (*appsPage).restart,
			"checkAll": (*appsPage).checkAll, "updateApp": (*appsPage).updateApp, "updateAll": (*appsPage).updateAll,
			"updateCore": (*appsPage).updateCore, "poll": (*appsPage).poll,
		},
	})
	type detail = func(*appPageView, *live.Ctx, live.Args) error
	live.Register(s.live, "app", func() *appPageView { return &appPageView{server: s} }, live.Options[*appPageView]{
		Actions: map[string]detail{
			"action": (*appPageView).action, "remove": (*appPageView).remove, "poll": (*appPageView).poll,
			"checkUpdates": (*appPageView).checkUpdates, "runUpdate": (*appPageView).runUpdate, "backupNow": (*appPageView).backupNow,
			"restore": (*appPageView).restore, "deleteBackup": (*appPageView).deleteBackup, "toggleLogs": (*appPageView).toggleLogs,
		},
	})
}

func (p *appsPage) Placeholder(*live.Ctx) templ.Component { return appsSkeleton(p.server.env) }

// report shows how an action went. What Docker or an app refuse is for the user, not a fault of Core.
func report(c *live.Ctx, err error, success string) error {
	if err != nil {
		if live.StatusOf(err) < http.StatusInternalServerError {
			return err
		}
		slog.Warn("Aktion fehlgeschlagen", "page", c.Name(), "err", err)
		c.Notice("error", err.Error())
		return nil
	}
	c.Notice("success", success)
	c.Dispatch("apps-changed", nil)
	return nil
}

// app returns an installed app, 404 without one.
func (s *Server) app(ctx context.Context, id string) (*apps.App, error) {
	a, err := s.Apps.App(ctx, id)
	return a, notFound(err)
}

func (p *appsPage) on(c *live.Ctx, args live.Args, do func(context.Context, *apps.App) error, success string) error {
	a, err := p.server.app(c, args.String(0))
	if err != nil {
		return err
	}
	return report(c, do(c, a), success)
}

func (p *appsPage) activate(c *live.Ctx, args live.Args) error {
	_, err := p.server.Apps.Activate(c, args.String(0), "")
	return report(c, err, "Aktivierung gestartet – das kann einen Moment dauern.")
}

func (p *appsPage) start(c *live.Ctx, args live.Args) error {
	return p.on(c, args, p.server.Apps.Start, "Gestartet.")
}

func (p *appsPage) stop(c *live.Ctx, args live.Args) error {
	return p.on(c, args, p.server.Apps.Stop, "Gestoppt.")
}

func (p *appsPage) restart(c *live.Ctx, args live.Args) error {
	return p.on(c, args, p.server.Apps.Restart, "Neustart ausgelöst.")
}

// lookForUpdates asks the registry about Core and every app, as happens by itself every six hours. An
// app that cannot be checked says so itself; the page goes on.
func (s *Server) lookForUpdates(c *live.Ctx) error {
	if err := s.Apps.CheckAll(c); err != nil {
		if c.Err() != nil {
			return err
		}
		slog.Warn("Suche nach Updates unvollständig", "err", err)
	}
	c.Dispatch("apps-changed", nil)
	return nil
}

// updateCount is the number of updates that can start now, Core included.
func (s *Server) updateCount(ctx context.Context, core *apps.CoreStatus) (int, error) {
	list, err := s.Apps.Updatable(ctx)
	n := len(list)
	if core.Updatable() {
		n++
	}
	return n, err
}

func (p *appsPage) checkAll(c *live.Ctx, _ live.Args) error {
	if err := p.server.lookForUpdates(c); err != nil {
		return err
	}
	core, err := p.server.Apps.CoreStatus(c)
	if err != nil {
		return err
	}
	n, err := p.server.updateCount(c, core)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("%d Updates gefunden.", n)
	switch n {
	case 0:
		text = "Alles aktuell."
	case 1:
		text = "1 Update gefunden."
	}
	c.Notice("success", text)
	return nil
}

func (p *appsPage) updateApp(c *live.Ctx, args live.Args) error {
	a, err := p.server.app(c, args.String(0))
	if err != nil || a.Available == "" {
		return err
	}
	return report(c, p.server.Apps.UpdateNow(c, a), "Update von "+p.server.Apps.Name(a)+" gestartet – vorher wird gesichert.")
}

func (p *appsPage) updateAll(c *live.Ctx, _ live.Args) error {
	run, err := p.server.Apps.UpdateAll(c)
	if err != nil {
		return report(c, err, "")
	}
	text := "Update gestartet."
	if n := len(run.Apps); n > 1 || n == 1 && run.Core {
		if run.Core {
			n++
		}
		text = fmt.Sprintf("%d Updates gestartet, eins nach dem anderen.", n)
	}
	c.Notice("success", text)
	return p.tick(c)
}

// tick moves a run on; the browser waits for the new Core when it comes to that.
func (p *appsPage) tick(c *live.Ctx) error {
	next, err := p.server.Apps.Tick(c)
	if next == "core" {
		c.Dispatch("core-restarting", nil)
	}
	return err
}

func (p *appsPage) updateCore(c *live.Ctx, _ live.Args) error {
	if err := p.server.Apps.UpdateCore(c); err != nil {
		return report(c, err, "")
	}
	c.Dispatch("core-restarting", nil)
	return nil
}

// poll runs every few seconds while something is in motion.
func (p *appsPage) poll(c *live.Ctx, _ live.Args) error {
	if err := p.tick(c); err != nil {
		slog.Warn("Updates gehen nicht weiter", "err", err)
	}
	starting, err := p.server.Apps.Find(c, `WHERE status = ?`, apps.Starting)
	if err != nil {
		return err
	}
	for _, a := range starting {
		p.server.Apps.Refresh(c, a) // what is wrong shows with the next regular check
	}
	c.Dispatch("apps-changed", nil) // an app may have finished: the sidebar follows
	return nil
}

func (p *appsPage) Render(c *live.Ctx) (templ.Component, error) {
	s := p.server.Apps
	if _, err := s.FinishCoreUpdate(c); err != nil {
		slog.Warn("Stand des Core-Updates nicht lesbar", "err", err)
	}
	list, err := s.All(c)
	if err != nil {
		return nil, err
	}
	installed := map[string]*apps.App{}
	for _, a := range list {
		installed[a.AppID] = a
		p.polling = p.polling || a.Transitional() || a.Step != ""
	}
	for _, def := range s.Catalog().All() {
		a := installed[def.ID]
		if a == nil {
			p.more = append(p.more, def)
			continue
		}
		p.mine = append(p.mine, appCard{App: a, def: def, open: p.server.openURL(a), hint: s.UpdateHint(a)})
		if a.Status == apps.Running {
			p.running++
		}
	}
	p.catalogIsFilled = len(s.Catalog().All()) > 0

	p.docker = s.DockerReady(c)
	var problems [6]error
	p.core, problems[0] = s.CoreStatus(c)
	p.run, problems[1] = s.Run(c)
	p.last, problems[2] = s.LastRun(c)
	if err := errors.Join(problems[:]...); err != nil {
		return nil, err
	}
	p.updates, problems[3] = p.server.updateCount(c, p.core)
	if p.run != nil {
		p.progress, problems[4] = s.Progress(c, p.run)
	}
	if err := errors.Join(problems[:]...); err != nil {
		return nil, err
	}
	p.canUpdateCore = p.core.Updatable() && p.run == nil
	p.polling = p.polling || p.core.Running != nil || p.run != nil
	return appsView(p), nil
}
