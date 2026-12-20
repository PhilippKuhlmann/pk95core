package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/readonly"
	"pk95core/internal/version"
)

// updatesPage is the page "Updates": the rules for Core and every app in one place, the rule new apps
// start with, and what the next maintenance window installs, or why not.
type updatesPage struct {
	server *Server

	Core     string            `live:"corePolicy"`
	New      string            `live:"appPolicy"` // of newly installed apps
	All      string            `live:"allPolicy"` // "Für alle Apps setzen"
	PolicyOf map[string]string `live:"policyOf"`  // app → rule, saved on change

	list    []*apps.App
	plan    map[string]apps.Planned
	planned []apps.Planned // Core last
	waiting []apps.Planned
	core    *apps.CoreStatus
	coreNew string // version Core could get
	window  string
	time    string // of the window
	run     *apps.Run
	updates int
}

func (s *Server) registerUpdates() {
	live.Register(s.live, "updates", func() *updatesPage { return &updatesPage{server: s} }, live.Options[*updatesPage]{
		Actions: map[string]func(*updatesPage, *live.Ctx, live.Args) error{
			"setAll": (*updatesPage).setAll, "checkUpdates": (*updatesPage).checkUpdates, "updateAll": (*updatesPage).updateAll,
		},
	})
}

func (p *updatesPage) Mount(c *live.Ctx) error { return p.load(c) }

// load takes the fields from the database.
func (p *updatesPage) load(ctx context.Context) error {
	var err error
	if p.Core, err = p.server.Apps.CorePolicy(ctx); err != nil {
		return err
	}
	if p.New, err = p.server.Apps.AppPolicy(ctx); err != nil {
		return err
	}
	list, err := p.server.Apps.All(ctx)
	p.PolicyOf = map[string]string{}
	for _, a := range list {
		p.PolicyOf[a.AppID] = a.Policy
	}
	return err
}

func policyOf(list []apps.Policy, key string) string {
	for _, p := range list {
		if p.Key == key {
			return p.Label
		}
	}
	return key
}

// Updated saves a rule as soon as it is chosen; what is not on the list goes back.
func (p *updatesPage) Updated(c *live.Ctx, field string) error {
	if readonly.On(c) && field != "allPolicy" {
		return cmp.Or(p.load(c), readonly.Err)
	}
	save := func(list []apps.Policy, key, value, text string) error {
		if !known(list, value) {
			return p.load(c)
		}
		if err := p.server.store.PutSetting(c, key, value); err != nil {
			return err
		}
		c.Notice("success", fmt.Sprintf(text, policyOf(list, value)))
		return nil
	}
	switch field {
	case "corePolicy":
		return save(apps.CorePolicies, "core_update_policy", p.Core, "Core-Updates: %s.")
	case "appPolicy":
		return save(apps.Policies, "app_update_policy", p.New, "Neue Apps starten mit „%s“.")
	}
	app, ok := strings.CutPrefix(field, "policyOf.")
	if !ok {
		if field == "policyOf" {
			return p.load(c)
		}
		return nil
	}
	policy := p.PolicyOf[app]
	a, err := p.server.Apps.App(c, app)
	if live.StatusOf(notFound(err)) == 404 || !known(apps.Policies, policy) {
		return p.load(c)
	}
	if err != nil {
		return err
	}
	if err := p.server.Apps.SetPolicy(c, a, policy); err != nil {
		return err
	}
	c.Notice("success", p.server.Apps.Name(a)+": "+policyOf(apps.Policies, policy)+".")
	return nil
}

func (p *updatesPage) setAll(c *live.Ctx, _ live.Args) error {
	c.ClearErrors("allPolicy")
	if !known(apps.Policies, p.All) {
		c.Errors.Add("allPolicy", "Bitte eine Regel wählen.")
		return nil
	}
	list, err := p.server.Apps.All(c)
	if err != nil {
		return err
	}
	for _, a := range list {
		if err := p.server.Apps.SetPolicy(c, a, p.All); err != nil {
			return err
		}
	}
	count := "1 App"
	if len(list) != 1 {
		count = fmt.Sprintf("%d Apps", len(list))
	}
	c.Notice("success", count+": "+policyOf(apps.Policies, p.All)+".")
	p.All = ""
	return p.load(c)
}

func (p *updatesPage) checkUpdates(c *live.Ctx, _ live.Args) error {
	if err := p.server.lookForUpdates(c); err != nil {
		return err
	}
	c.Notice("success", "Nach Updates gesucht.")
	return nil
}

// updateAll starts the same run as the page "Apps", which shows how it goes on.
func (p *updatesPage) updateAll(c *live.Ctx, _ live.Args) error {
	if _, err := p.server.Apps.UpdateAll(c); err != nil {
		return report(c, err, "")
	}
	c.Redirect("/apps", true)
	return nil
}

func (p *updatesPage) Render(c *live.Ctx) (templ.Component, error) {
	s := p.server.Apps
	var problems [5]error
	p.list, problems[0] = s.All(c)
	p.core, problems[1] = s.CoreStatus(c)
	p.run, problems[2] = s.Run(c)
	rows, core, err := s.Plan(c)
	at, due, windowErr := s.NextWindow(c)
	problems[3], problems[4] = err, windowErr
	if err := errors.Join(problems[:]...); err != nil {
		return nil, err
	}
	if p.updates, err = p.server.updateCount(c, p.core); err != nil {
		return nil, err
	}

	p.plan = map[string]apps.Planned{}
	for _, row := range rows {
		p.plan[row.App.AppID] = row
	}
	p.coreNew = "aktuell"
	if core != nil {
		p.coreNew = core.To
		rows = append(rows, *core)
	}
	for _, row := range rows {
		switch row.Reason {
		case "":
			p.planned = append(p.planned, row)
		case "nur melden", "Updates aus": // that is how the user wants it
		default:
			p.waiting = append(p.waiting, row)
		}
	}

	p.time = at.Format("15:04")
	today := p.server.now().In(format.Zone)
	switch at.Format("2006-01-02") {
	case today.Format("2006-01-02"):
		p.window = "heute"
	case today.AddDate(0, 0, 1).Format("2006-01-02"):
		p.window = "morgen"
	default:
		p.window = at.Format("02.01.")
	}
	p.window += " " + p.time + " Uhr"
	if due {
		p.window = "läuft jetzt"
	}
	return updatesView(p), nil
}

// versionOf writes a version for a list, or the tag of an app without one.
func versionOf(a *apps.App) string {
	if version.Is(a.Version) {
		return version.Bare(a.Version)
	}
	return cmp.Or(a.Version, "„"+a.Tag+"“")
}

func (p *updatesPage) available(a *apps.App) string {
	if row, ok := p.plan[a.AppID]; ok {
		return row.To
	}
	if a.Checked.IsZero() {
		return "noch nicht geprüft"
	}
	return "aktuell"
}

func (p *updatesPage) coreVersion() string {
	if version.Is(p.core.Version) {
		return "Version " + version.Bare(p.core.Version)
	}
	return "„" + p.core.Version + "“"
}
