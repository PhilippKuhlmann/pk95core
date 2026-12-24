package web

import (
	"cmp"
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/catalog"
	"pk95core/internal/docker"
	"pk95core/internal/live"
	"pk95core/internal/readonly"
)

// appPageView is Core's own page of an app: container, manifest, updates, backups and logs. Every
// installed app has it, with or without a module.
type appPageView struct {
	server *Server

	App        string `live:"app,locked"`
	ShowLogs   bool   `live:"showLogs" url:"logs" except:"false"`
	Policy     string `live:"updatePolicy"`
	AutoBackup bool   `live:"autoBackup"`

	app      *apps.App
	def      *catalog.App // nil = no longer in the catalog
	reason   string       // why its pages are locked
	pages    []apps.Menu
	history  []apps.LogLine
	backups  []*apps.Backup
	log      []docker.Line
	logError string
}

func (p *appPageView) Mount(c *live.Ctx) error {
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	p.Policy, p.AutoBackup = a.Policy, a.AutoBackup
	return nil
}

// Updated saves what is set with a single control.
func (p *appPageView) Updated(c *live.Ctx, field string) error {
	if field != "updatePolicy" && field != "autoBackup" {
		return nil
	}
	if readonly.On(c) {
		return cmp.Or(p.Mount(c), readonly.Err)
	}
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	if field == "autoBackup" {
		if err := p.server.Apps.SetAutoBackup(c, a, p.AutoBackup); err != nil {
			return err
		}
		c.Notice("success", "Tägliche Sicherung "+map[bool]string{true: "an.", false: "aus."}[p.AutoBackup])
		return nil
	}
	if !known(apps.Policies, p.Policy) {
		p.Policy = a.Policy
		return nil
	}
	if err := p.server.Apps.SetPolicy(c, a, p.Policy); err != nil {
		return err
	}
	c.Notice("success", "Update-Regel gespeichert.")
	return nil
}

func known(list []apps.Policy, key string) bool {
	return slices.ContainsFunc(list, func(p apps.Policy) bool { return p.Key == key })
}

func (p *appPageView) action(c *live.Ctx, args live.Args) error {
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	s := p.server.Apps
	do, text := s.Refresh, "Status aktualisiert."
	switch args.String(0) {
	case "refresh":
	case "start":
		do, text = s.Start, "Gestartet."
	case "stop":
		do, text = s.Stop, "Gestoppt."
	case "restart":
		do, text = s.Restart, "Neustart ausgelöst."
	case "reactivate":
		text = "Container wird neu erstellt."
		do = func(ctx context.Context, a *apps.App) error { _, err := s.Activate(ctx, a.AppID, ""); return err }
	default:
		return live.Status(http.StatusNotFound, "Unbekannte Aktion.")
	}
	return report(c, do(c, a), text)
}

// remove keeps the data: whoever wants them gone too removes the volumes in Docker.
func (p *appPageView) remove(c *live.Ctx, _ live.Args) error {
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	if err := p.server.Apps.Remove(c, a, true); err != nil {
		return report(c, err, "")
	}
	p.server.put(c.Request, "success", p.server.Apps.Name(a)+" wurde entfernt.")
	c.Redirect("/apps", false)
	return nil
}

func (p *appPageView) poll(c *live.Ctx, _ live.Args) error {
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	if a.Status == apps.Starting {
		p.server.Apps.Refresh(c, a) // what is wrong shows with the next regular check
	}
	c.Dispatch("apps-changed", nil)
	return nil
}

func (p *appPageView) checkUpdates(c *live.Ctx, _ live.Args) error {
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	if err := p.server.Apps.Check(c, a); err != nil {
		c.Notice("error", "Update-Prüfung fehlgeschlagen: "+err.Error())
		return nil
	}
	text := "Kein Update gefunden."
	if a.Available != "" {
		text = "Update verfügbar: " + a.Available
	}
	c.Notice("success", text)
	return nil
}

func (p *appPageView) runUpdate(c *live.Ctx, _ live.Args) error {
	a, err := p.server.app(c, p.App)
	if err != nil || a.Available == "" {
		return err
	}
	return report(c, p.server.Apps.UpdateNow(c, a), "Update gestartet – vorher wird gesichert.")
}

func (p *appPageView) backupNow(c *live.Ctx, _ live.Args) error {
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	return report(c, p.server.Apps.BackupNow(c, a), "Sicherung gestartet.")
}

// backup is one of this app.
func (p *appPageView) backup(ctx context.Context, id int64) (*apps.Backup, error) {
	b, err := p.server.Apps.Backup(ctx, id)
	if err == nil && b.AppID != p.App {
		return nil, live.Status(http.StatusNotFound, "Nicht gefunden.")
	}
	return b, notFound(err)
}

func (p *appPageView) restore(c *live.Ctx, args live.Args) error {
	b, err := p.backup(c, args.Int(0))
	if err != nil {
		return err
	}
	a, err := p.server.app(c, p.App)
	if err != nil {
		return err
	}
	return report(c, p.server.Apps.RestoreNow(c, a, b), "Wiederherstellung gestartet.")
}

func (p *appPageView) deleteBackup(c *live.Ctx, args live.Args) error {
	b, err := p.backup(c, args.Int(0))
	if err != nil {
		return err
	}
	return report(c, p.server.Apps.DeleteBackup(c, b), "Sicherung gelöscht.")
}

func (p *appPageView) toggleLogs(*live.Ctx, live.Args) error {
	p.ShowLogs = !p.ShowLogs
	return nil
}

func (p *appPageView) Render(c *live.Ctx) (templ.Component, error) {
	var err error
	if p.app, err = p.server.app(c, p.App); err != nil {
		return nil, err
	}
	s := p.server.Apps
	p.def, p.reason, p.pages = s.Catalog().Find(p.App), s.Locked(p.app), p.server.pagesOf(p.app)
	if p.history, err = s.Log(c, p.App, 50); err != nil {
		return nil, err
	}
	if p.backups, err = s.FindBackups(c, `WHERE app_id = ? ORDER BY id DESC LIMIT 30`, p.App); err != nil {
		return nil, err
	}
	if p.ShowLogs && p.app.ContainerID != "" {
		if p.log, err = s.ContainerLog(c, p.app, 300); err != nil {
			p.logError = err.Error()
		}
	}
	return appView(p), nil
}

func (p *appPageView) has(page string) bool {
	return slices.ContainsFunc(p.pages, func(m apps.Menu) bool { return m.Key == page })
}

// ---- routes ------------------------------------------------------------------------------------

func (s *Server) showApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("app")
	s.component("app", s.Apps.NameOf(r.Context(), id), "", func(*http.Request) live.Params { return live.Params{"app": id} })(w, r)
}

// showAppPage shows a page of a running app, from its module.
func (s *Server) showAppPage(w http.ResponseWriter, r *http.Request) {
	id, page := r.PathValue("app"), r.PathValue("page")
	a, err := s.Apps.App(r.Context(), id)
	if err != nil {
		s.failWith(w, r, notFound(err))
		return
	}
	name, title := s.modulePage(a, page)
	if name != "" {
		s.component(name, strings.TrimPrefix(s.Apps.Name(a), "PK95 ")+" - "+title, "", func(*http.Request) live.Params { return live.Params{"app": id} })(w, r)
		return
	}
	s.fail(w, r, http.StatusNotFound, "")
}

// modulePage is the live component of a page and its title, "" when there is none now.
func (s *Server) modulePage(a *apps.App, page string) (name, title string) {
	if sub, ok := s.modules.Subs[a.AppID][page]; ok && s.shows(a) {
		return sub.Component, sub.Title
	}
	for _, m := range s.pagesOf(a) {
		if m.Key == page {
			return s.modules.Pages[a.AppID][page], m.Label
		}
	}
	return "", ""
}

// failWith answers with the status of an error and logs what is Core's own fault.
func (s *Server) failWith(w http.ResponseWriter, r *http.Request, err error) {
	code := live.StatusOf(err)
	if code >= http.StatusInternalServerError {
		slog.Error("Seite nicht darstellbar", "path", r.URL.Path, "err", err)
	}
	s.fail(w, r, code, "")
}

var iconName = regexp.MustCompile(`^[a-z0-9-]{1,60}$`)

var imageTypes = []string{"image/svg+xml", "image/png", "image/jpeg", "image/webp"}

// remoteIcon passes an icon from the catalog of an app on: the app only answers with Core's token. Only
// images, and an SVG may not run scripts.
func (s *Server) remoteIcon(w http.ResponseWriter, r *http.Request) {
	a, err := s.Apps.App(r.Context(), r.PathValue("app"))
	if err != nil {
		s.failWith(w, r, notFound(err))
		return
	}
	icon := r.PathValue("icon")
	client, err := s.Apps.Client(a)
	if err != nil || !iconName.MatchString(icon) {
		s.fail(w, r, http.StatusNotFound, "")
		return
	}
	res, err := client.Get(r.Context(), "/api/apps/"+icon+"/icon", nil)
	if err != nil || !res.OK() {
		s.fail(w, r, http.StatusNotFound, "")
		return
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if !slices.Contains(imageTypes, kind) {
		s.fail(w, r, http.StatusNotFound, "")
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	io.WriteString(w, string(res.Body))
}

// sidebar is the app menu, with the page that is open marked.
func (s *Server) sidebar(r *http.Request) templ.Component {
	c, err := s.live.Page(r, "app-menu", live.Params{"app": r.PathValue("app"), "page": r.PathValue("page")})
	if err != nil {
		slog.Error("Seitenmenü nicht darstellbar", "err", err)
		return nil
	}
	return c
}
