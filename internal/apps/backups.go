package apps

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"pk95core/internal/events"
	"pk95core/internal/format"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

// Backup holds the volumes of an app, one tar.gz each.
type Backup struct {
	ID      int64
	AppID   string
	Reason  string // manual, scheduled, update
	Status  string // running, done, failed
	Files   map[string]string
	Size    int64
	Version string
	Error   string
	Created time.Time
}

// ReasonLabel is the reason for people.
func (b *Backup) ReasonLabel() string {
	switch b.Reason {
	case "manual":
		return "Manuell"
	case "scheduled":
		return "Geplant"
	case "update":
		return "Vor Update"
	}
	return b.Reason
}

// FindBackups returns backups; where is the part of the query after SELECT … FROM backups.
func (s *Service) FindBackups(ctx context.Context, where string, args ...any) ([]*Backup, error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT id, app_id, reason, status, files, size, coalesce(version, ''), coalesce(error, ''), created_at
		FROM backups `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Backup
	for rows.Next() {
		b := &Backup{}
		var files sql.NullString
		var at store.Time
		if err := rows.Scan(&b.ID, &b.AppID, &b.Reason, &b.Status, &files, &b.Size, &b.Version, &b.Error, &at); err != nil {
			return nil, err
		}
		b.Created = at.Time
		if files.Valid && files.String != "[]" { // an empty list in 1.x
			if err := json.Unmarshal([]byte(files.String), &b.Files); err != nil {
				return nil, fmt.Errorf("Sicherung %d: %w", b.ID, err)
			}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Backup returns store.ErrNotFound when there is none with this id.
func (s *Service) Backup(ctx context.Context, id int64) (*Backup, error) {
	found, err := s.FindBackups(ctx, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, store.ErrNotFound
	}
	return found[0], nil
}

// ---- in the background ---------------------------------------------------------------------------

type backupOptions struct{ Reason string }
type restoreOptions struct {
	Backup  int64
	Resumed int `json:",omitempty"` // counted by tasks.Recover
}
type updateOptions struct {
	Tag     string
	Way     *wayBack `json:",omitempty"` // set before the old version is replaced
	Resumed int      `json:",omitempty"`
}

// QueueBackup backs an app up in the background.
func (s *Service) QueueBackup(ctx context.Context, appID, reason string) error {
	return s.tasks.Add(ctx, taskBackup, appID, backupOptions{reason})
}

// QueueRestore puts the data of a backup back in the background.
func (s *Service) QueueRestore(ctx context.Context, b *Backup) error {
	return s.tasks.Add(ctx, taskRestore, b.AppID, restoreOptions{Backup: b.ID})
}

// QueueUpdate updates an app in the background; tag "" = the version found last.
func (s *Service) QueueUpdate(ctx context.Context, appID, tag string) error {
	return s.tasks.Add(ctx, taskUpdate, appID, updateOptions{Tag: tag})
}

// UpdateNow, BackupNow and RestoreNow are the buttons of the pages. The app shows at once that something
// is coming, and a second click finds it taken.
func (s *Service) UpdateNow(ctx context.Context, a *App) error {
	return s.order(ctx, a, "Update eingeplant", func() error { return s.QueueUpdate(ctx, a.AppID, "") })
}

func (s *Service) BackupNow(ctx context.Context, a *App) error {
	return s.order(ctx, a, "Sicherung eingeplant", func() error { return s.QueueBackup(ctx, a.AppID, "manual") })
}

func (s *Service) RestoreNow(ctx context.Context, a *App, b *Backup) error {
	return s.order(ctx, a, "Wiederherstellung eingeplant", func() error { return s.QueueRestore(ctx, b) })
}

func (s *Service) order(ctx context.Context, a *App, step string, queue func() error) error {
	a.Step = step
	free, err := s.saveIf(ctx, a, `step IS NULL AND status NOT IN (?, ?, ?)`, []any{Installing, Starting, Removing}, "step")
	if err != nil {
		return err
	}
	if !free {
		return fmt.Errorf("%s wird gerade bearbeitet.", s.Name(a))
	}
	if err := queue(); err != nil {
		a.Step = ""
		return errors.Join(err, s.save(context.WithoutCancel(ctx), a, "step"))
	}
	return nil
}

// operation wraps a task on an installed app: pages show the step, and the regular check leaves the app
// alone meanwhile. What goes wrong is already in the log of the app and an event.
func (s *Service) operation(label string, do func(context.Context, *App, tasks.Task) error) tasks.Handler {
	return func(ctx context.Context, t tasks.Task) {
		a, err := s.App(ctx, t.App)
		if missing(err) {
			return
		}
		if err == nil {
			a.Step = label
			err = s.save(ctx, a, "step")
		}
		if err != nil {
			slog.Error("Auftrag nicht begonnen", "app", t.App, "kind", t.Kind, "err", err)
			return
		}
		defer func() {
			// an activation that was asked for meanwhile has its own step
			if _, err := s.store.DB.ExecContext(ctx, `UPDATE installed_apps SET step = NULL WHERE app_id = ? AND status <> ?`, t.App, Installing); err != nil {
				slog.Error("Auftrag nicht abgeschlossen", "app", t.App, "err", err)
			}
		}()
		if err := do(ctx, a, t); err != nil {
			slog.Warn("Auftrag fehlgeschlagen", "app", t.App, "kind", t.Kind, "err", err)
		}
	}
}

func (s *Service) runBackup(ctx context.Context, a *App, t tasks.Task) error {
	var o backupOptions
	if err := t.Options(&o); err != nil {
		return err
	}
	_, err := s.backUp(ctx, a, o.Reason)
	s.awaken(ctx, a)
	return err
}

// awaken waits until an app that was running answers again. The task holds the app that long: the regular
// check would take the start for a failure.
func (s *Service) awaken(ctx context.Context, a *App) {
	def, err := s.catalog.Get(a.AppID)
	if err != nil || a.Status != Running {
		return
	}
	if err := s.waitForHealth(ctx, a, def); err != nil { // the regular check reports it
		slog.Warn("App antwortet nach dem Auftrag noch nicht", "app", a.AppID, "err", err)
	}
}

func (s *Service) runRestore(ctx context.Context, a *App, t tasks.Task) error {
	var o restoreOptions
	if err := t.Options(&o); err != nil {
		return err
	}
	b, err := s.Backup(ctx, o.Backup)
	if err != nil {
		return err
	}
	up := a.Status == Running || a.Status == Unhealthy
	err = s.restore(ctx, b, a, o.Resumed > 0 && up, false)
	s.awaken(ctx, a)
	return err
}

func (s *Service) runUpdate(ctx context.Context, a *App, t tasks.Task) error {
	var o updateOptions
	if err := t.Options(&o); err != nil {
		return err
	}
	s.update(ctx, a, o, func(o updateOptions) error { return s.tasks.Keep(ctx, t, o) })
	return nil
}

// ---- backup and restore --------------------------------------------------------------------------

// backupDir has the same path in Core and on the Docker host, so Core can both hand it to a container
// and read it.
func (s *Service) backupDir() string { return filepath.Join(s.cfg.DataDir, "backups") }

// backUp stops the app, so its files fit together, and packs each volume with tar in a helper container.
func (s *Service) backUp(ctx context.Context, a *App, reason string) (*Backup, error) {
	def, err := s.catalog.Get(a.AppID)
	if err != nil {
		return nil, err
	}
	if len(def.Volumes) == 0 {
		return nil, fmt.Errorf("%s hat keine Daten, die sich sichern lassen.", def.Name)
	}
	now := s.store.Now()
	b := &Backup{AppID: a.AppID, Reason: reason, Status: "running", Version: a.Version, Files: map[string]string{}, Created: now}
	res, err := s.store.DB.ExecContext(ctx, `INSERT INTO backups (app_id, reason, status, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		b.AppID, b.Reason, b.Status, null(b.Version), store.DBTime(now), store.DBTime(now))
	if err != nil {
		return nil, err
	}
	if b.ID, err = res.LastInsertId(); err != nil {
		return nil, err
	}
	s.log(ctx, a, "info", "Sicherung gestartet")

	err = s.paused(ctx, a, false, func() error {
		dir := filepath.Join(s.backupDir(), a.AppID)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		for _, v := range def.Volumes {
			file := fmt.Sprintf("%s-%d-%s.tar.gz", now.UTC().Format("20060102-150405"), b.ID, v.Name)
			path := filepath.Join(dir, file)
			if err := s.pack(ctx, def, v, dir, file); err != nil {
				os.Remove(path) // half a file helps nobody
				return err
			}
			info, err := os.Stat(path)
			if err != nil {
				return fmt.Errorf("Die Sicherungsdatei ist nicht angekommen: %w", err)
			}
			b.Files[v.Name], b.Size = path, b.Size+info.Size()
		}
		return nil
	})
	if b.Status = "done"; err != nil {
		b.Status, b.Error = "failed", err.Error()
	}
	if serr := s.saveBackup(ctx, b); err == nil {
		err = serr
	}
	if err != nil {
		s.log(ctx, a, "error", "Sicherung fehlgeschlagen: %v", err)
		s.record(ctx, a.AppID, "core.backup.failed", events.Critical, "Sicherung von "+s.Name(a)+" fehlgeschlagen", err.Error())
		return nil, err
	}
	s.log(ctx, a, "success", "Sicherung erstellt (%s)", format.Size(b.Size))
	if err := s.prune(ctx, a.AppID); err != nil {
		slog.Warn("Alte Sicherungen nicht gelöscht", "app", a.AppID, "err", err)
	}
	return b, nil
}

func (s *Service) saveBackup(ctx context.Context, b *Backup) error {
	_, err := s.store.DB.ExecContext(ctx, `UPDATE backups SET status = ?, files = ?, size = ?, error = ?, updated_at = ? WHERE id = ?`,
		b.Status, jsonOrNull(&b.Files), b.Size, null(b.Error), store.DBTime(s.store.Now()), b.ID)
	return err
}

// paused does something while the container of the app stands still, and starts it again if it was
// running or start says so. With half of its data the app stays stopped.
func (s *Service) paused(ctx context.Context, a *App, start bool, do func() error) (err error) {
	if !start && a.Status == Running && a.Manifest.Has("backup") {
		// the app writes into its files what it still holds in memory
		client, err := s.Client(a)
		if err != nil {
			return err
		}
		if _, err := client.Post(ctx, "/core/backup/prepare", nil); err != nil {
			return err
		}
	}
	running, err := s.pause(ctx, a)
	if running || start {
		defer func() {
			if errors.Is(err, errHalf) {
				return
			}
			if serr := s.docker.StartContainer(ctx, s.containerRef(a)); serr != nil {
				err = errors.Join(err, fmt.Errorf("Die App startet nicht wieder: %w", serr))
			}
		}()
	}
	if err != nil {
		return err
	}
	return do()
}

// restore replaces the data of the app with those of a backup. again: a restart of Core cut the last attempt
// off, so the container stands still although the app was running. force: see replace.
func (s *Service) restore(ctx context.Context, b *Backup, a *App, again, force bool) error {
	if err := s.unpack(ctx, b, a, again, force); err != nil {
		s.log(ctx, a, "error", "Wiederherstellen fehlgeschlagen: %v", err)
		s.record(ctx, a.AppID, "core.backup.restore_failed", events.Critical, "Wiederherstellen von "+s.Name(a)+" fehlgeschlagen", err.Error())
		if errors.Is(err, errHalf) {
			s.fail(ctx, a, errHalf)
		}
		return err
	}
	s.log(ctx, a, "success", "Sicherung wiederhergestellt")
	return nil
}

func (s *Service) unpack(ctx context.Context, b *Backup, a *App, again, force bool) error {
	if b.Status != "done" || len(b.Files) == 0 {
		return errors.New("Diese Sicherung ist unvollständig und lässt sich nicht zurückspielen.")
	}
	def, err := s.catalog.Get(a.AppID)
	if err != nil {
		return err
	}
	for _, file := range b.Files { // all of them, before anything is replaced
		if _, err := os.Stat(file); err != nil {
			return fmt.Errorf("Die Sicherungsdatei %s fehlt.", filepath.Base(file))
		}
	}
	s.log(ctx, a, "info", "Stelle Sicherung vom %s wieder her", format.DateTime(b.Created))
	if err := s.paused(ctx, a, again, func() error { return s.replace(ctx, def, b, force) }); err != nil {
		return err
	}
	if a.AppID == "ad" {
		for _, file := range b.Files {
			// those also belong to root, so Core may not be able to look inside
			if ok, err := withPermissions(file); !ok && (err == nil || errors.Is(err, os.ErrPermission)) {
				s.log(ctx, a, "warning", "Diese Sicherung ist von einem Core vor 2.0.3 und enthält keine Windows-Berechtigungen. Bitte die Gruppenrichtlinien prüfen.")
				break
			}
		}
	}
	return nil
}

// DeleteBackup deletes a backup and its files.
func (s *Service) DeleteBackup(ctx context.Context, b *Backup) error {
	for _, file := range b.Files {
		// the path comes from the database: nothing outside of the backups
		if rel, err := filepath.Rel(s.backupDir(), file); err != nil || !filepath.IsLocal(rel) {
			slog.Warn("Sicherungsdatei liegt nicht im Sicherungsordner und bleibt", "file", file)
			continue
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	_, err := s.store.DB.ExecContext(ctx, `DELETE FROM backups WHERE id = ?`, b.ID)
	return err
}

// prune keeps the newest good backups of an app; failed ones go after a day.
func (s *Service) prune(ctx context.Context, appID string) error {
	var keep int
	if err := s.store.Setting(ctx, "backup_keep", &keep); err != nil {
		return err
	}
	old, err := s.FindBackups(ctx, `WHERE app_id = ?1 AND (
		status = 'done' AND id NOT IN (SELECT id FROM backups WHERE app_id = ?1 AND status = 'done' ORDER BY id DESC LIMIT ?2)
		OR status = 'failed' AND created_at < ?3)`, appID, max(1, keep), store.DBTime(s.store.Now().AddDate(0, 0, -1)))
	if err != nil {
		return err
	}
	for _, b := range old {
		if err := s.DeleteBackup(ctx, b); err != nil {
			return err
		}
	}
	return nil
}
