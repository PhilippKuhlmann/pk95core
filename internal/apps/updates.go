package apps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"pk95core/internal/catalog"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/format"
	"pk95core/internal/registry"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
	"pk95core/internal/version"
)

// Policy says which updates are installed without asking.
type Policy struct{ Key, Label string }

// Policies of the apps. "off" does not even look for new versions.
var Policies = []Policy{
	{"off", "Aus"},
	{"notify", "Nur melden"},
	{"patch", "Automatisch: nur Fehlerbehebungen (x.y.Z)"},
	{"minor", "Automatisch: neue Funktionen (x.Y.z)"},
	{"all", "Automatisch: alle Versionen"},
}

// CorePolicies are those of Core itself. A new major version is never installed without asking: the
// versions of the apps it understands change with it.
var CorePolicies = []Policy{
	{"notify", "Nur melden"},
	{"patch", "Automatisch: nur Fehlerbehebungen (x.y.Z)"},
	{"minor", "Automatisch: neue Funktionen (x.Y.z)"},
	{"all", "Automatisch: alle Versionen derselben Hauptversion"},
}

func automatic(policy string) bool { return policy == "patch" || policy == "minor" || policy == "all" }

// AppPolicy is what a newly installed app starts with.
func (s *Service) AppPolicy(ctx context.Context) (string, error) {
	return s.policy(ctx, "app_update_policy", Policies)
}

// CorePolicy is the one of Core.
func (s *Service) CorePolicy(ctx context.Context) (string, error) {
	return s.policy(ctx, "core_update_policy", CorePolicies)
}

func (s *Service) policy(ctx context.Context, key string, allowed []Policy) (string, error) {
	var v string
	if err := s.store.Setting(ctx, key, &v); err != nil {
		return "", err
	}
	for _, p := range allowed {
		if p.Key == v {
			return v, nil
		}
	}
	return "notify", nil
}

// missing says that an app is not installed (any more).
func missing(err error) bool { return errors.Is(err, store.ErrNotFound) }

// Change is the installed and the offered version in words.
func Change(a *App) (from, to string) {
	if from = "„" + a.Tag + "“"; a.Version != "" {
		from = "Version " + version.Bare(a.Version)
	}
	switch {
	case version.Is(a.Available):
		to = "Version " + version.Bare(a.Available)
	case a.Build != nil && a.Build.Revision != "":
		to = "Build " + string(a.Build.Revision)
		if at := format.Parse(string(a.Build.Created)); !at.IsZero() {
			to += " vom " + format.Date(at)
		}
	default:
		to = "neuer Build von „" + a.Available + "“"
	}
	return from, to
}

func shortRevision(v string) string { return v[:min(7, len(v))] }

// Check looks for a newer version of an app and remembers it.
//
// A version (1.4.2) is compared with the tags of the registry, within the policy. A moving tag (latest)
// is newer when it points to another image than the one here. If that is a released version, Core offers
// the version, and the app goes by version numbers from then on.
func (s *Service) Check(ctx context.Context, a *App) error {
	available, build, err := s.newer(ctx, a)
	if err != nil {
		a.Checked = s.store.Now()
		return errors.Join(err, s.save(ctx, a, "update_checked_at"))
	}
	same := a.Available == available && (a.Build == nil) == (build == nil) && (build == nil || *a.Build == *build)
	a.Available, a.Build, a.Checked = available, build, s.store.Now()
	if err := s.save(ctx, a, "available_version", "available_build", "update_checked_at"); err != nil {
		return err
	}
	if available != "" && !same {
		_, to := Change(a)
		s.events.Record(ctx, events.Event{App: a.AppID, Type: "core.update.available", Severity: events.Info,
			Title: "Für " + s.Name(a) + " gibt es " + to, Data: map[string]any{"version": available}})
	}
	return nil
}

func (s *Service) newer(ctx context.Context, a *App) (string, *Build, error) {
	if a.Policy == "off" {
		return "", nil, nil
	}
	def, err := s.catalog.Get(a.AppID)
	if err != nil {
		return "", nil, err
	}
	if version.Is(a.Tag) {
		tags, err := s.registry.Tags(ctx, def.Image)
		return version.Pick(tags, a.Tag, a.Policy), nil, err
	}
	digest, err := s.registry.Digest(ctx, def.Image, a.Tag)
	if err != nil {
		return "", nil, err
	}
	image, err := s.docker.InspectImage(ctx, def.ImageRef(a.Tag))
	if err != nil || image.HasDigest(digest) {
		return "", nil, err
	}
	// there is a newer build; which one it is only matters for the words
	labels, err := s.registry.Labels(ctx, def.Image, a.Tag)
	if err != nil {
		slog.Info("Build ohne Angaben", "app", a.AppID, "err", err)
	}
	release, err := s.registry.ReleaseOf(ctx, def.Image, labels)
	if err != nil {
		slog.Info("Version des Builds nicht bekannt", "app", a.AppID, "err", err)
	}
	switch {
	case release == "":
		return a.Tag, &Build{Revision: nullable(shortRevision(labels[registry.LabelRevision])), Created: nullable(labels[registry.LabelCreated])}, nil
	case !version.Is(a.Version) || version.Compare(release, a.Version) == 0: // the same version: only change to its tag
		return release, nil, nil
	}
	return version.Pick([]string{release}, a.Version, a.Policy), nil, nil // never an older one
}

// CheckAll looks for new versions of Core and all apps. One that fails does not stop the others.
func (s *Service) CheckAll(ctx context.Context) error {
	var problems []error
	if _, err := s.CheckCore(ctx); err != nil && !errors.Is(err, errNotInDocker) {
		problems = append(problems, fmt.Errorf("core: %w", err))
	}
	all, err := s.All(ctx)
	if err != nil {
		return err
	}
	for _, a := range all {
		if err := s.Check(ctx, a); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", a.AppID, err))
		}
	}
	return errors.Join(problems...)
}

// wayBack is what an update needs to return to the old version. The task keeps it, so an update that a restart
// of Core has cut off knows where it was.
type wayBack struct {
	Target              string // the new tag
	Tag, Version, Image string // the old ones
	Backup              int64
	Back                bool   // already on the way back
	Cause               string `json:",omitempty"` // why
}

// update loads the new version, backs the app up and replaces it. If that does not work, the old version comes
// back with the old data. keep stores how far it is. Says whether the new version runs; what happened is in the
// log and the events.
func (s *Service) update(ctx context.Context, a *App, o updateOptions, keep func(updateOptions) error) bool {
	name := s.Name(a)
	aborted := func(title string, err error) bool {
		s.log(ctx, a, "error", "%s: %v", title, err)
		s.record(ctx, a.AppID, "core.update.failed", events.Critical, title, err.Error())
		return false
	}
	def, err := s.catalog.Get(a.AppID)
	if err != nil {
		return aborted("Update von "+name+" abgebrochen", err)
	}
	if o.Way != nil {
		s.log(ctx, a, "info", "Core wurde während des Updates neu gestartet, es geht weiter")
		return s.exchange(ctx, a, def, o, keep)
	}
	target := o.Tag
	if target == "" {
		target = a.Available
	}
	if target == "" {
		target = a.Tag
	}
	if !version.Is(target) { // there may be a release by now
		if release, err := s.registry.Release(ctx, def.Image, target); err != nil {
			slog.Info("Version hinter dem Tag nicht bekannt", "app", a.AppID, "err", err)
		} else if release != "" {
			target = release
		}
	}
	way := &wayBack{Target: target, Tag: a.Tag, Version: a.Version, Image: a.ImageID}
	if way.Image == "" {
		if c, err := s.docker.InspectContainer(ctx, def.Container()); err == nil && c != nil {
			way.Image = c.Image
		}
	}
	// first of all, while the app still runs: without the image there is nothing to replace
	s.log(ctx, a, "info", "Update auf %s: lade das Image", def.ImageRef(target))
	next := *a
	next.Tag = target
	if err := s.pull(ctx, &next, def); err != nil {
		return aborted("Update von "+name+" abgebrochen: Image nicht geladen", err)
	}
	if len(def.Volumes) > 0 {
		b, err := s.backUp(ctx, a, "update")
		if err != nil {
			return aborted("Update von "+name+" abgebrochen: Sicherung fehlgeschlagen", err)
		}
		way.Backup = b.ID
	}
	o.Way = way
	if err := keep(o); err != nil {
		return aborted("Update von "+name+" abgebrochen", err)
	}
	return s.exchange(ctx, a, def, o, keep)
}

// exchange is the part of an update from which on the old version is gone.
func (s *Service) exchange(ctx context.Context, a *App, def *catalog.App, o updateOptions, keep func(updateOptions) error) bool {
	way, name := o.Way, s.Name(a)
	err := errors.New(way.Cause)
	if !way.Back {
		a.Tag, a.Status, a.Step = way.Target, Installing, "Update"
		if err = s.save(ctx, a, "tag", "status", "step"); err == nil {
			err = s.deploy(ctx, a, def.ImageRef(way.Target))
		}
		if err == nil {
			a.Available, a.Build = "", nil
			if err := s.save(ctx, a, "available_version", "available_build"); err != nil {
				slog.Error("Update nicht abgehakt", "app", a.AppID, "err", err)
			}
			from := way.Version
			if from == "" {
				from = way.Tag
			}
			s.record(ctx, a.AppID, "core.update.done", events.Info, name+" wurde aktualisiert", from+" → "+a.Version)
			if n := s.dropImages(ctx, def.Image, a.ImageID, way.Image); n > 0 {
				s.log(ctx, a, "info", "Alte Images gelöscht: %d", n)
			}
			return true
		}
		way.Back, way.Cause = true, err.Error()
		if err := keep(o); err != nil {
			slog.Error("Stand des Updates nicht gespeichert", "app", a.AppID, "err", err)
		}
	}

	s.log(ctx, a, "error", "Update fehlgeschlagen, stelle die vorige Version wieder her: %v", err)
	if back := s.rollBack(ctx, a, way); back != nil {
		a.Step = ""
		if err := s.save(ctx, a, "step"); err != nil {
			slog.Error("Schritt nicht gelöscht", "app", a.AppID, "err", err)
		}
		s.fail(ctx, a, fmt.Errorf("Update und Rückkehr zur vorigen Version fehlgeschlagen: %w", back))
		s.record(ctx, a.AppID, "core.update.failed", events.Critical, "Update von "+name+" fehlgeschlagen, Rückkehr ebenfalls", err.Error()+"\n"+back.Error())
		return false
	}
	s.record(ctx, a.AppID, "core.update.failed", events.Critical, "Update von "+name+" fehlgeschlagen – vorige Version läuft wieder", err.Error())
	return false
}

// dropImages deletes the images of a repository that updates have left over and says how many. The one in use
// and the one before stay, and so does every image with a container. previous "" = the newest of the others.
// A failure only costs space.
func (s *Service) dropImages(ctx context.Context, repository, current, previous string) (n int) {
	list, err := s.docker.Images(ctx)
	if err != nil {
		slog.Warn("Alte Images nicht gelöscht", "image", repository, "err", err)
		return 0
	}
	used, err := s.docker.ImagesInUse(ctx)
	if err != nil {
		slog.Warn("Alte Images nicht gelöscht", "image", repository, "err", err)
		return 0
	}
	at := slices.IndexFunc(list, func(i docker.Stored) bool { return i.ID == current })
	if at < 0 {
		return 0
	}
	source := list[at].Labels[docker.LabelSource]
	old := slices.DeleteFunc(list, func(i docker.Stored) bool { return i.ID == current || len(i.Of(repository, source)) == 0 })
	slices.SortStableFunc(old, func(a, b docker.Stored) int { return cmp.Compare(b.Created, a.Created) })
	if len(old) > 0 && (previous == "" || previous == current) {
		previous = old[0].ID
	}
	for _, i := range old {
		if i.ID == previous || used[i.ID] {
			continue
		}
		var err error
		for _, name := range i.Of(repository, source) {
			if err = s.docker.RemoveImage(ctx, name); err != nil {
				slog.Warn("Altes Image nicht gelöscht", "image", name, "err", err)
				break
			}
		}
		if err == nil {
			n++
		}
	}
	return n
}

// runClean is dropImages for Core itself. There may be many, the page waiting for the update does not.
func (s *Service) runClean(ctx context.Context, t tasks.Task) {
	var previous string
	err := t.Options(&previous)
	if err == nil {
		var c *docker.Container
		if c, err = s.coreContainer(ctx); err == nil && c != nil && !s.updating(ctx) {
			name, _ := docker.SplitRef(c.Config.Image)
			if n := s.dropImages(ctx, name, c.Image, previous); n > 0 {
				slog.Info("Alte Images von PK95 Core gelöscht", "anzahl", n)
			}
		}
	}
	if err != nil {
		slog.Warn("Alte Images von PK95 Core nicht gelöscht", "err", err)
	}
}

func (s *Service) rollBack(ctx context.Context, a *App, way *wayBack) error {
	tag, image := way.Tag, way.Image
	if image == "" {
		return errors.New("Das vorige Image ist nicht bekannt.")
	}
	def, err := s.catalog.Get(a.AppID)
	if err != nil {
		return err
	}
	a.Tag, a.Status = tag, Installing
	if err := s.save(ctx, a, "tag", "status"); err != nil {
		return err
	}
	if way.Backup != 0 {
		backup, err := s.Backup(ctx, way.Backup)
		if err != nil {
			return err
		}
		if _, err := s.pause(ctx, a); err != nil { // and it stays stopped: deploy replaces it
			return err
		}
		if err := s.restore(ctx, backup, a, false, true); err != nil {
			return err
		}
	}
	// by its tag if that still points to the old image: easier to read in "docker ps"
	if tagged, err := s.docker.InspectImage(ctx, def.ImageRef(tag)); err != nil {
		return err
	} else if tagged != nil && tagged.ID == image {
		image = def.ImageRef(tag)
	}
	return s.deploy(ctx, a, image)
}

// ---- what is installed without asking ------------------------------------------------------------

// coreBlocker says why Core does not update itself to a build, "" when it does.
func coreBlocker(current string, b *CoreBuild, policy string) string {
	switch {
	case b == nil:
		return "kein Update"
	case !automatic(policy):
		return "nur melden"
	case !version.Is(string(b.Version)) || !version.Is(current):
		return "ohne Versionsnummer – nur von Hand"
	case version.Major(string(b.Version)) != version.Major(current):
		return "neue Hauptversion – nur von Hand"
	case version.Pick([]string{string(b.Version)}, current, policy) == "":
		return "außerhalb der Update-Regel"
	}
	return ""
}

func (s *Service) coreReason(ctx context.Context, status *CoreStatus) (string, error) {
	policy, err := s.CorePolicy(ctx)
	if err != nil {
		return "", err
	}
	reason := coreBlocker(status.Version, status.Available, policy)
	if reason == "" && status.Compose == nil {
		reason = "nicht mit docker compose gestartet – nur von Hand"
	}
	return reason, nil
}

// blocker says why the maintenance window does not update an app, "" when it does.
func (s *Service) blocker(a *App) string {
	switch {
	case a.Available == "":
		return "kein Update"
	case a.Policy == "off":
		return "Updates aus"
	case !automatic(a.Policy):
		return "nur melden"
	case !a.Active():
		return "App ist nicht bereit"
	}
	// the policy may have become stricter since the last check
	installed := a.Tag
	if !version.Is(installed) {
		installed = a.Version
	}
	if version.Is(a.Available) && version.Is(installed) && version.Pick([]string{a.Available}, installed, a.Policy) == "" {
		return "außerhalb der Update-Regel"
	}
	if !s.fits(a, a.Available) {
		if m, _ := s.module(a); m.tooNew(a.Available) {
			return "wartet auf Core-Update"
		}
		return "passt nicht zum Core-Modul"
	}
	return ""
}

// Planned is an update and whether the next maintenance window installs it.
type Planned struct {
	App            *App // nil = Core
	Name, From, To string
	Reason         string // why not, "" = it does
}

// Plan returns all updates there are: the apps in the order they are updated in, then Core or nil.
func (s *Service) Plan(ctx context.Context) ([]Planned, *Planned, error) {
	found, err := s.Find(ctx, `WHERE available_version IS NOT NULL ORDER BY app_id`)
	if err != nil {
		return nil, nil, err
	}
	var rows []Planned
	for _, a := range inOrder(found) {
		from, to := Change(a)
		rows = append(rows, Planned{App: a, Name: s.Name(a), From: from, To: to, Reason: s.blocker(a)})
	}
	status, err := s.CoreStatus(ctx)
	if err != nil || status.Available == nil {
		return rows, nil, err
	}
	core := &Planned{Name: "PK95 Core", From: "„" + status.Version + "“", To: status.Available.Describe()}
	if version.Is(status.Version) {
		core.From = "Version " + version.Bare(status.Version)
	}
	if v := status.Available.Version; v != "" {
		core.To = "Version " + string(v)
	}
	core.Reason, err = s.coreReason(ctx, status)
	return rows, core, err
}

// Maintain does the daily work when its time has come: the updates that need no asking, and a backup of
// the other apps. force does it at any time. The time of day is the local one; it counts for an hour, so
// a minute that Core missed or that the clocks skipped in spring does not cost the day.
func (s *Service) Maintain(ctx context.Context, force bool) error {
	local := s.store.Now().In(s.cfg.Location)
	today := local.Format("2006-01-02")
	start, last, err := s.window(ctx)
	if err != nil {
		return err
	}
	since := local.Hour()*60 + local.Minute() - start
	if !force && (since < 0 || since >= 60 || last == today) {
		return nil
	}
	if err := s.store.PutSetting(ctx, "maintenance_last_run", today); err != nil {
		return err
	}

	// nobody moves the run on before the backups are queued too: Core's own update comes after them
	s.runMu.Lock()
	defer s.runMu.Unlock()
	rows, core, err := s.Plan(ctx)
	if err != nil {
		return err
	}
	var updates []*App
	updating := map[string]bool{}
	for _, row := range rows {
		if row.Reason == "" {
			updates = append(updates, row.App)
			updating[row.App.AppID] = true
		} else {
			slog.Info("Wartungsfenster: kein automatisches Update", "app", row.App.AppID, "grund", row.Reason)
		}
	}
	withCore := core != nil && core.Reason == ""
	if core != nil && !withCore {
		slog.Info("Wartungsfenster: kein automatisches Update", "app", "core", "grund", core.Reason)
	}
	if len(updates) > 0 || withCore {
		if err := s.startRun(ctx, updates, withCore, true); err != nil {
			slog.Warn("Automatische Updates übersprungen", "err", err)
			clear(updating)
		} else {
			slog.Info("Wartungsfenster: Updates eingeplant", "apps", sortedKeys(updating), "core", withCore)
		}
	}
	all, err := s.All(ctx)
	if err != nil {
		return err
	}
	for _, a := range all {
		def := s.catalog.Find(a.AppID)
		if updating[a.AppID] || !a.Active() || !a.AutoBackup || def == nil || len(def.Volumes) == 0 {
			continue // an update backs up by itself
		}
		if err := s.QueueBackup(ctx, a.AppID, "scheduled"); err != nil {
			return err
		}
		slog.Info("Wartungsfenster: Sicherung eingeplant", "app", a.AppID)
	}
	return nil
}

// NextWindow is when the daily work starts next; due = it may start at any moment.
func (s *Service) NextWindow(ctx context.Context) (at time.Time, due bool, err error) {
	start, last, err := s.window(ctx)
	if err != nil {
		return at, false, err
	}
	now := s.store.Now().In(s.cfg.Location)
	on := func(day int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+day, start/60, start%60, 0, 0, s.cfg.Location)
	}
	done := last == now.Format("2006-01-02")
	switch at = on(0); {
	case !done && !now.Before(at) && now.Before(at.Add(time.Hour)):
		return at, true, nil
	case done || !now.Before(at):
		return on(1), false, nil
	}
	return at, false, nil
}

// window is the start of the daily work in minutes of the day, and the day it was done last.
func (s *Service) window(ctx context.Context) (start int, last string, err error) {
	var at string
	if err := s.store.Setting(ctx, "maintenance_time", &at); err != nil {
		return 0, "", err
	}
	if err := s.store.Setting(ctx, "maintenance_last_run", &last); err != nil {
		return 0, "", err
	}
	var hour, minute int
	if n, _ := fmt.Sscanf(strings.TrimSpace(at), "%d:%d", &hour, &minute); n == 0 {
		slog.Warn("Wartungszeit nicht lesbar", "value", at)
	}
	return hour*60 + minute, last, nil
}
