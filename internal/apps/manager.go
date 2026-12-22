package apps

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pk95core/internal/catalog"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
	"pk95core/internal/version"
)

// Tasks of this package.
const (
	taskInstall = "install"
	taskBackup  = "backup"
	taskRestore = "restore"
	taskUpdate  = "update"
	taskClean   = "clean"
)

const interrupted = "Unterbrochen durch einen Neustart von Core."

// Activate installs an app in the background. For an installed one it makes a new container; the
// volumes with the data stay. tag "" = the installed version, for a new app the newest release.
func (s *Service) Activate(ctx context.Context, appID, tag string) (*App, error) {
	def, err := s.catalog.Get(appID)
	if err != nil {
		return nil, err
	}
	existing, err := s.App(ctx, appID)
	if err != nil && !missing(err) {
		return nil, err
	}
	if tag == "" && existing == nil && !version.Is(def.Tag) {
		// the released version behind the moving tag (latest → 1.4.2), so updates go by version
		// numbers and the update policy; without an answer the moving tag will do
		if tag, err = s.registry.Release(ctx, def.Image, def.Tag); err != nil {
			slog.Info("Version hinter dem Tag nicht bekannt", "app", appID, "err", err)
		}
	}
	encrypted, err := s.store.Crypt.Encrypt(randomToken())
	if err != nil {
		return nil, err
	}
	policy, err := s.AppPolicy(ctx)
	if err != nil {
		return nil, err
	}
	now := store.DBTime(s.store.Now())
	err = s.store.Tx(ctx, func(tx *sql.Tx) error {
		var status string
		var busy bool
		err := tx.QueryRowContext(ctx, `SELECT status, EXISTS (SELECT 1 FROM tasks t WHERE t.lane = ? AND t.app_id = a.app_id)
			FROM installed_apps a WHERE app_id = ?`, tasks.Apps, appID).Scan(&status, &busy)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.ExecContext(ctx, `INSERT INTO installed_apps (app_id, status, tag, token, step, update_policy, created_at, updated_at)
				VALUES (?, ?, coalesce(nullif(?, ''), ?), ?, 'Eingeplant', ?, ?, ?)`, appID, Installing, tag, def.Tag, encrypted, policy, now, now)
			return err
		case err != nil:
			return err
		case busy || (&App{Status: status}).Transitional():
			return fmt.Errorf("%s wird gerade bearbeitet.", def.Name)
		}
		_, err = tx.ExecContext(ctx, `UPDATE installed_apps SET status = ?, tag = coalesce(nullif(?, ''), tag), token = ?, step = 'Eingeplant',
			error = NULL, updated_at = ? WHERE app_id = ?`, Installing, tag, encrypted, now, appID)
		return err
	})
	if err != nil {
		return nil, err
	}
	a, err := s.App(ctx, appID)
	if err != nil {
		return nil, err
	}
	s.log(ctx, a, "info", "Aktivierung von %s eingeplant", def.ImageRef(a.Tag))
	if err := s.tasks.Add(ctx, taskInstall, appID, nil); err != nil {
		s.fail(ctx, a, err)
		return nil, err
	}
	return a, nil
}

func randomToken() string {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	out := make([]byte, 0, 48)
	for b := make([]byte, 64); len(out) < cap(out); {
		rand.Read(b)
		for _, v := range b {
			if int(v) < 4*len(letters) && len(out) < cap(out) { // all letters equally likely
				out = append(out, letters[int(v)%len(letters)])
			}
		}
	}
	return string(out)
}

func (s *Service) runInstall(ctx context.Context, t tasks.Task) {
	a, err := s.App(ctx, t.App)
	if err != nil || a.Status != Installing {
		if err != nil && !missing(err) {
			slog.Error("Aktivierung nicht begonnen", "app", t.App, "err", err)
		}
		return
	}
	err = errors.New("Die Aktivierung wurde abgebrochen.")
	defer func() { // also when deploy panics: an app must not stay "installing"
		if err != nil {
			s.fail(ctx, a, err)
			s.record(ctx, a.AppID, "core.app.failed", events.Critical, s.Name(a)+" konnte nicht gestartet werden", err.Error())
		}
	}()
	err = s.deploy(ctx, a, "")
}

func (s *Service) fail(ctx context.Context, a *App, cause error) {
	a.Status, a.Error = Failed, cause.Error()
	if err := s.save(ctx, a, "status", "error"); err != nil {
		slog.Error("Status nicht gespeichert", "app", a.AppID, "err", err)
	}
	s.log(ctx, a, "error", "%s", cause.Error())
}

// deploy loads the image, replaces the container, waits for the app to answer and reads its manifest.
// image runs that image instead of the one of the tag, without loading it (way back after a failed
// update).
func (s *Service) deploy(ctx context.Context, a *App, image string) error {
	def, err := s.catalog.Get(a.AppID)
	if err != nil {
		return err
	}
	if image == "" {
		image = def.ImageRef(a.Tag)
		if err := s.step(ctx, a, "Image laden", "Lade Image "+image); err != nil {
			return err
		}
		if err := s.pull(ctx, a, def); err != nil {
			return err
		}
	}

	if err := s.step(ctx, a, "Container anlegen", "Bereite Netzwerk und Volumes vor"); err != nil {
		return err
	}
	if !def.HostNetwork {
		if err := s.docker.EnsureNetwork(ctx, s.cfg.Network); err != nil {
			return err
		}
	}
	for _, v := range def.Volumes {
		if err := s.docker.EnsureVolume(ctx, def.Volume(v.Name), def.ID); err != nil {
			return err
		}
	}
	s.prepareBinds(ctx, a, def)
	old, err := s.docker.InspectContainer(ctx, def.Container())
	if err != nil {
		return err
	}
	if old != nil {
		s.log(ctx, a, "info", "Ersetze vorhandenen Container %s", def.Container())
		if err := s.docker.RemoveContainer(ctx, def.Container()); err != nil {
			return err
		}
	}
	if a.ContainerID, err = s.docker.CreateContainer(ctx, def.Container(), s.spec(ctx, def, a.Token, image)); err != nil {
		return err
	}
	if err := s.save(ctx, a, "container_id"); err != nil {
		return err
	}

	if err := s.step(ctx, a, "Starten", "Starte Container "+def.Container()); err != nil {
		return err
	}
	if err := s.docker.StartContainer(ctx, a.ContainerID); err != nil {
		return err
	}
	if err := s.step(ctx, a, "Funktionsprüfung", "Warte auf "+def.Health); err != nil {
		return err
	}
	if err := s.waitForHealth(ctx, a, def); err != nil {
		return err
	}
	m, err := s.readManifest(ctx, a)
	if err != nil {
		return err
	}
	s.logVersion(ctx, a, m)
	a.Manifest, a.Version = m, m.Version
	container, err := s.docker.InspectContainer(ctx, a.ContainerID)
	if err != nil {
		return err
	}
	if a.ImageID = ""; container != nil {
		a.ImageID = container.Image
	}
	a.Status, a.Step, a.Error, a.LastSeen = Running, "", "", s.store.Now()
	if err := s.save(ctx, a, "status", "step", "error", "last_seen_at", "image_id", "manifest", "version"); err != nil {
		return err
	}
	s.log(ctx, a, "success", "%s %s läuft", m.Name, m.Version)
	if a.AppID == "uptime" && s.LinkStatusPages != nil {
		if err := s.LinkStatusPages(ctx); err != nil {
			slog.Error("Statusseiten nicht eingerichtet", "err", err)
		}
	}
	return nil
}

func (s *Service) step(ctx context.Context, a *App, step, message string) error {
	a.Step = step
	s.log(ctx, a, "info", "%s", message)
	return s.save(ctx, a, "step")
}

var noSuchImage = regexp.MustCompile(`(?i)denied|not found|manifest unknown|does not exist`)

func (s *Service) pull(ctx context.Context, a *App, def *catalog.App) error {
	cause := s.docker.Pull(ctx, def.Image, a.Tag)
	if cause == nil {
		return nil
	}
	// the registry is down, or the image was built here: a local copy will do
	local, err := s.docker.InspectImage(ctx, def.ImageRef(a.Tag))
	if err != nil {
		return err
	}
	if local != nil {
		s.log(ctx, a, "warning", "Image nicht aus der Registry ladbar, nutze die lokale Kopie (%v)", cause)
		return nil
	}
	hint := ""
	if noSuchImage.MatchString(cause.Error()) { // GHCR says "denied" for both
		hint = " Das Image gibt es in der Registry nicht oder es ist nicht öffentlich – wurde es schon gebaut und veröffentlicht?"
	}
	return fmt.Errorf("Image %s konnte nicht geladen werden.%s (Docker: %s)", def.ImageRef(a.Tag), hint, strings.Join(strings.Fields(cause.Error()), " "))
}

// prepareBinds makes the folders of an app on the Docker host. A helper container does it, since Core
// does not see the host's files: the root folder open to pass through (an SFTP user fetches files
// there), the folders empty. Docker would create missing ones itself, so a failure is only logged.
func (s *Service) prepareBinds(ctx context.Context, a *App, def *catalog.App) {
	root := strings.TrimRight(s.cfg.BindRoot, "/")
	script := "chmod 0755 /bindroot && mkdir -p"
	found := false
	for _, b := range def.Binds {
		if b.Create {
			script, found = script+" "+quote("/bindroot"+strings.TrimPrefix(b.Source, root)), true
		}
	}
	if !found {
		return
	}
	exit, output, err := s.docker.Run(ctx, s.cfg.HelperImage, []string{"sh", "-c", script},
		[]docker.M{{"Type": "bind", "Source": root, "Target": "/bindroot", "BindOptions": docker.M{"CreateMountpoint": true}}}, time.Minute, "none")
	if err != nil {
		s.log(ctx, a, "warning", "Host-Ordner unter %s vorbereiten: %v", root, err)
	} else if exit != 0 {
		s.log(ctx, a, "warning", "Host-Ordner unter %s vorbereiten endete mit Code %d: %s", root, exit, output)
	}
}

// quote makes one word for the shell of any text.
func quote(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }

func (s *Service) waitForHealth(ctx context.Context, a *App, def *catalog.App) error {
	client, err := s.Client(a)
	if err != nil {
		return err
	}
	for deadline := time.Now().Add(s.cfg.HealthTimeout); ; {
		if client.healthy(ctx, def.Health) {
			return nil
		}
		c, err := s.docker.InspectContainer(ctx, a.ContainerID)
		if err != nil {
			return err
		}
		switch {
		// Docker starts a crashing app again and again, in between it looks as if it ran
		case c != nil && (c.RestartCount >= 3 || c.State.Restarting):
			return fmt.Errorf("Der Container stürzt immer wieder ab (Exit-Code %d). Siehe Container-Log.", c.State.ExitCode)
		case c != nil && !c.State.Running:
			return fmt.Errorf("Der Container hat sich beendet (Exit-Code %d). Siehe Container-Log.", c.State.ExitCode)
		case !time.Now().Before(deadline):
			return fmt.Errorf("Die App meldet sich nicht unter %s (Zeitlimit erreicht).", def.Health)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.cfg.PollInterval):
		}
	}
}

func (s *Service) readManifest(ctx context.Context, a *App) (*Manifest, error) {
	client, err := s.Client(a)
	if err != nil {
		return nil, err
	}
	m, err := client.manifest(ctx)
	if err != nil {
		return nil, err
	}
	if m.ID != a.AppID {
		return nil, fmt.Errorf("Manifest gehört zu „%s“, erwartet „%s“.", m.ID, a.AppID)
	}
	if !slices.Contains(protocols, m.Protocol) {
		return nil, fmt.Errorf("App spricht Protokoll %d, Core unterstützt %s.", m.Protocol, strings.Trim(fmt.Sprint(protocols), "[]"))
	}
	return m, nil
}

func (s *Service) logVersion(ctx context.Context, a *App, m *Manifest) {
	if a.Version != "" && a.Version != m.Version {
		s.log(ctx, a, "info", "Version %s → %s", a.Version, m.Version)
	}
}

// ---- container -----------------------------------------------------------------------------------

// spec is the container of an app for Docker.
func (s *Service) spec(ctx context.Context, def *catalog.App, token, image string) docker.M {
	coreURL := s.cfg.CoreURL
	if def.HostNetwork { // there the name pk95core does not exist: through Core's published port
		coreURL = s.cfg.HostCoreURL
	}
	env := map[string]string{"PK95_CORE_MODE": "1", "PK95_CORE_URL": coreURL, "PK95_CORE_TOKEN": token, "TZ": s.cfg.Location.String()}
	for key, v := range def.Env {
		env[key] = s.envValue(ctx, v)
	}
	var vars []string
	for _, key := range sortedKeys(env) {
		vars = append(vars, key+"="+env[key])
	}

	mounts := []docker.M{}
	for _, v := range def.Volumes {
		mounts = append(mounts, docker.M{"Type": "volume", "Source": def.Volume(v.Name), "Target": v.Target})
	}
	for _, b := range def.Binds { // one inside a volume lies on top of it
		m := docker.M{"Type": "bind", "Source": b.Source, "Target": b.Target}
		if b.Create {
			m["BindOptions"] = docker.M{"CreateMountpoint": true}
		}
		mounts = append(mounts, m)
	}
	host := docker.M{
		"RestartPolicy": docker.M{"Name": "unless-stopped"},
		"Mounts":        mounts,
		"LogConfig":     docker.M{"Type": "json-file", "Config": docker.M{"max-size": "10m", "max-file": "3"}},
		"NetworkMode":   "host",
	}
	if len(def.CapAdd) > 0 {
		host["CapAdd"] = def.CapAdd
	}
	if len(def.Sysctls) > 0 {
		host["Sysctls"] = def.Sysctls
	}
	spec := docker.M{
		"Image": image, "Env": vars,
		"Labels":     docker.M{"pk95.managed": "1", "pk95.app": def.ID},
		"HostConfig": host,
	}
	if def.HostNetwork {
		return spec
	}
	host["NetworkMode"] = s.cfg.Network
	spec["NetworkingConfig"] = docker.M{"EndpointsConfig": docker.M{s.cfg.Network: docker.M{"Aliases": []string{def.Container()}}}}
	if len(def.Ports) > 0 {
		exposed, bound := docker.M{}, docker.M{}
		for _, p := range def.Ports {
			outside, inside, _ := strings.Cut(p, ":")
			if !strings.Contains(inside, "/") {
				inside += "/tcp"
			}
			exposed[inside] = struct{}{}
			bound[inside] = []docker.M{{"HostPort": outside}}
		}
		spec["ExposedPorts"], host["PortBindings"] = exposed, bound
	}
	return spec
}

var settingValue = regexp.MustCompile(`^\{setting:([a-z0-9_]+)\|([^}]*)\}$`)

// envValue fills in "{setting:key|default}" from Core's settings; the default also counts for a value
// that would keep the container from starting.
func (s *Service) envValue(ctx context.Context, v string) string {
	m := settingValue.FindStringSubmatch(v)
	if m == nil {
		return v
	}
	var stored any
	if err := s.store.Setting(ctx, m[1], &stored); err != nil {
		slog.Warn("Einstellung für eine App nicht lesbar", "key", m[1], "err", err)
		return m[2]
	}
	text := ""
	switch stored := stored.(type) {
	case string:
		text = strings.TrimSpace(stored)
	case float64:
		text = strconv.FormatFloat(stored, 'f', -1, 64)
	}
	valid := text != ""
	switch m[1] {
	case "proxy_certs_gid":
		gid, err := strconv.Atoi(text)
		valid = err == nil && gid >= 1000 && gid <= 65534
	case "file_default_ip", "time_default_ip":
		ip, err := netip.ParseAddr(text)
		valid = err == nil && ip.Is4()
	}
	if !valid {
		return m[2]
	}
	return text
}

// Publishes says whether the container of an app has a port open on the host. known is false without a
// container, or when Docker does not answer.
func (s *Service) Publishes(ctx context.Context, appID string, port int) (open, known bool) {
	c, err := s.docker.InspectContainer(ctx, catalog.Prefix+appID)
	if err != nil || c == nil {
		return false, false
	}
	return len(c.HostConfig.PortBindings[strconv.Itoa(port)+"/tcp"]) > 0, true
}

func (s *Service) containerRef(a *App) string {
	if a.ContainerID != "" {
		return a.ContainerID
	}
	return catalog.Prefix + a.AppID
}

// lock is held while something is done with the container of an app outside of tasks.
func (s *Service) lock(appID string) *sync.Mutex {
	mu, _ := s.busy.LoadOrStore(appID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// guard keeps the buttons away from an app a task works on: its container stands still on purpose.
func (s *Service) guard(ctx context.Context, a *App) error {
	busy, err := s.tasks.Has(ctx, a.AppID)
	if err != nil {
		return err
	}
	if busy || a.Transitional() && a.Status != Starting {
		return fmt.Errorf("%s wird gerade bearbeitet.", s.Name(a))
	}
	return nil
}

func (s *Service) control(ctx context.Context, a *App, do func(context.Context, string) error, status, message string) error {
	if err := s.guard(ctx, a); err != nil {
		return err
	}
	mu := s.lock(a.AppID)
	mu.Lock()
	defer mu.Unlock()
	if err := do(ctx, s.containerRef(a)); err != nil {
		return err
	}
	a.Status, a.Error = status, ""
	if err := s.save(ctx, a, "status", "error"); err != nil {
		return err
	}
	s.log(ctx, a, "info", "%s", message)
	return nil
}

func (s *Service) Start(ctx context.Context, a *App) error {
	return s.control(ctx, a, s.docker.StartContainer, Starting, "Gestartet")
}

func (s *Service) Stop(ctx context.Context, a *App) error {
	return s.control(ctx, a, s.docker.StopContainer, Stopped, "Gestoppt")
}

func (s *Service) Restart(ctx context.Context, a *App) error {
	return s.control(ctx, a, s.docker.RestartContainer, Starting, "Neu gestartet")
}

// Remove deletes the container and forgets the app; its volumes only go without keepData.
func (s *Service) Remove(ctx context.Context, a *App, keepData bool) error {
	if err := s.guard(ctx, a); err != nil {
		return err
	}
	mu := s.lock(a.AppID)
	mu.Lock()
	defer mu.Unlock()
	a.Status = Removing
	if err := s.save(ctx, a, "status"); err != nil {
		return err
	}
	err := s.docker.RemoveContainer(ctx, s.containerRef(a))
	if def := s.catalog.Find(a.AppID); def != nil && !keepData {
		for _, v := range def.Volumes {
			if err == nil {
				err = s.docker.RemoveVolume(ctx, def.Volume(v.Name))
			}
		}
	}
	if err != nil {
		s.fail(context.WithoutCancel(ctx), a, fmt.Errorf("Entfernen fehlgeschlagen: %w", err))
		return err
	}
	if keepData {
		s.log(ctx, a, "info", "Entfernt, Daten behalten")
	} else {
		s.log(ctx, a, "info", "Entfernt samt Daten")
	}
	_, err = s.store.DB.ExecContext(ctx, `DELETE FROM installed_apps WHERE id = ?`, a.ID)
	return err
}

// ContainerLog returns what the app wrote last.
func (s *Service) ContainerLog(ctx context.Context, a *App, lines int) ([]docker.Line, error) {
	return s.docker.Logs(ctx, s.containerRef(a), lines)
}

// HasBind says whether the container of an app has a folder of its catalog entry. One from before the
// entry got that folder does not. known is false without a container or an answer of Docker.
func (s *Service) HasBind(ctx context.Context, appID string, bind catalog.Bind) (has, known bool) {
	c, err := s.docker.InspectContainer(ctx, catalog.Prefix+appID)
	if err != nil || c == nil {
		return false, false
	}
	return c.HasBind(bind.Source, bind.Target), true
}

// pause stops the container, for a backup; it says whether the container was running.
func (s *Service) pause(ctx context.Context, a *App) (bool, error) {
	c, err := s.docker.InspectContainer(ctx, s.containerRef(a))
	if err != nil || c == nil || !c.State.Running {
		return false, err
	}
	return true, s.docker.StopContainer(ctx, s.containerRef(a))
}

// ---- watching ------------------------------------------------------------------------------------

// Refresh compares the stored state of an app with its container and its health check.
func (s *Service) Refresh(ctx context.Context, a *App) error {
	def := s.catalog.Find(a.AppID)
	// while a task works on the app its container is stopped on purpose
	if def == nil || a.Status == Installing || a.Status == Removing || a.Step != "" {
		return nil
	}
	mu := s.lock(a.AppID)
	if !mu.TryLock() {
		return nil
	}
	defer mu.Unlock()

	next := *a
	next.Error = ""
	c, err := s.docker.InspectContainer(ctx, s.containerRef(a))
	if err != nil {
		return err
	}
	client, err := s.Client(a)
	if err != nil {
		return err
	}
	switch {
	case c == nil:
		next.Status, next.Error = Failed, "Der Container existiert nicht mehr. App neu aktivieren."
	case !c.State.Running:
		next.Status = Stopped
	case !client.healthy(ctx, def.Health):
		if a.Status == Starting && a.Updated.After(s.store.Now().Add(-s.cfg.HealthTimeout)) {
			return nil // it still has time
		}
		next.Status, next.Error = Unhealthy, "Die Funktionsprüfung schlägt fehl."
	default:
		m, err := s.readManifest(ctx, a)
		if err != nil {
			next.Status, next.Error = Unhealthy, err.Error()
			break
		}
		next.Status, next.Manifest, next.Version, next.LastSeen = Running, m, m.Version, s.store.Now()
	}

	// only if nobody has done anything with the app meanwhile
	saved, err := s.saveIf(ctx, &next, `step IS NULL AND status = ?`, []any{a.Status}, "status", "error", "manifest", "version", "last_seen_at")
	if err != nil || !saved {
		return err
	}
	if next.Manifest != nil {
		s.logVersion(ctx, a, next.Manifest)
	}
	before := a.Status
	*a = next
	s.reportChange(ctx, a, before)
	return nil
}

// reportChange logs a change nobody asked for and makes an event of it.
func (s *Service) reportChange(ctx context.Context, a *App, before string) {
	if a.Status != before {
		switch a.Status {
		case Running:
			s.log(ctx, a, "success", "Läuft wieder")
		case Stopped:
			s.log(ctx, a, "info", "Container ist gestoppt")
		default:
			s.log(ctx, a, "error", "%s", a.Error)
		}
	}
	bad := func(status string) bool { return status == Unhealthy || status == Failed }
	name := s.Name(a)
	switch {
	case bad(a.Status) && !bad(before):
		if a.Status == Failed {
			s.record(ctx, a.AppID, "core.app.failed", events.Critical, name+" ist gestört", a.Error)
		} else {
			s.record(ctx, a.AppID, "core.app.unhealthy", events.Warning, name+" ist gestört", a.Error)
		}
	case a.Status == Stopped && before == Running:
		s.record(ctx, a.AppID, "core.app.stopped", events.Warning, name+" wurde außerhalb von Core gestoppt", "")
	case a.Status == Running && (bad(before) || before == Stopped):
		s.record(ctx, a.AppID, "core.app.recovered", events.Info, name+" läuft wieder", "")
	}
}

// Sync does all that is due every minute: the state of the apps, the end of Core's own update and the
// next step of a run of updates.
func (s *Service) Sync(ctx context.Context) error {
	if !s.docker.Available(ctx) {
		return errors.New("Docker ist nicht erreichbar.")
	}
	var problems []error
	if _, err := s.FinishCoreUpdate(ctx); err != nil {
		problems = append(problems, fmt.Errorf("core: %w", err))
	}
	all, err := s.All(ctx)
	if err != nil {
		return err
	}
	for _, old := range all {
		a, err := s.App(ctx, old.AppID) // as it is now, the others may have taken a while
		if err == nil {
			err = s.Refresh(ctx, a)
		}
		if err != nil && !missing(err) {
			problems = append(problems, fmt.Errorf("%s: %w", old.AppID, err))
		}
	}
	if _, err := s.Tick(ctx); err != nil {
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}

// Recover cleans up after a stop of Core in the middle of something. Call it before the tasks start:
// those still waiting go on. Of those that were running, a restore and an update begin again, since the app
// stands still or has no container without them; the others are lost.
func (s *Service) Recover(ctx context.Context) error {
	// a helper may still work on a volume
	if err := s.docker.RemoveRuns(ctx); err != nil {
		slog.Warn("Hilfscontainer von vorher nicht entfernt", "err", err)
	}
	halted, err := s.Find(ctx, `WHERE step IN ('Sicherung', 'Update') AND status IN (?, ?)`, Running, Unhealthy)
	if err != nil {
		return err
	}
	for _, a := range halted { // the backup had stopped the container
		if err := s.docker.StartContainer(ctx, s.containerRef(a)); err != nil {
			slog.Warn("App nach unterbrochener Sicherung nicht gestartet", "app", a.AppID, "err", err)
		}
	}
	if err := s.tasks.Recover(ctx, taskRestore, taskUpdate); err != nil {
		return err
	}
	if err := s.dropHalfBackups(ctx); err != nil {
		return err
	}
	lost, err := s.Find(ctx, `WHERE (status IN (?, ?) OR step IS NOT NULL) AND app_id NOT IN (SELECT app_id FROM tasks)`, Installing, Removing)
	if err != nil {
		return err
	}
	for _, a := range lost {
		step := a.Step
		a.Step = ""
		if err := s.save(ctx, a, "step"); err != nil {
			return err
		}
		if step == "Wiederherstellung" { // given up after several attempts
			s.fail(ctx, a, errHalf)
			s.record(ctx, a.AppID, "core.backup.restore_failed", events.Critical, "Wiederherstellen von "+s.Name(a)+" fehlgeschlagen", interrupted+" "+errHalf.Error())
		} else if a.Status == Installing || a.Status == Removing {
			s.fail(ctx, a, errors.New(interrupted))
		}
	}
	return nil
}

// dropHalfBackups marks the backups that were being made when Core stopped and deletes what they have written.
func (s *Service) dropHalfBackups(ctx context.Context) error {
	half, err := s.FindBackups(ctx, `WHERE status = 'running'`)
	if err != nil {
		return err
	}
	for _, b := range half {
		files, err := filepath.Glob(filepath.Join(s.backupDir(), b.AppID, fmt.Sprintf("*-%d-*.tar.gz", b.ID)))
		if err != nil {
			return err
		}
		for _, f := range files {
			if err := os.Remove(f); err != nil {
				slog.Warn("Halbe Sicherungsdatei nicht gelöscht", "file", f, "err", err)
			}
		}
		b.Status, b.Error = "failed", interrupted
		if err := s.saveBackup(ctx, b); err != nil {
			return err
		}
	}
	return nil
}
