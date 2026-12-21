// Package boot prepares what Core needs of its container: the rights of its files and access to the Docker
// socket. Core starts as root for that and gives root up before it opens the database or a port.
package boot

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"pk95core/internal/config"
)

// www-data in Alpine. The files of 1.x belong to it, and 1.x finds them unchanged when somebody goes back.
const user = 82

// Files in the storage volume that nobody but Core reads, not even its group.
var secret = map[string]bool{"app.key": true, "setup.token": true}

// Prepare does nothing unless Core runs as root, so not in development.
func Prepare(cfg *config.Config) error {
	if os.Geteuid() != 0 {
		return nil
	}
	groups := []int{user}
	if !cfg.Demo { // the demo has neither files nor Docker
		if err := own(cfg.Storage, user); err != nil {
			return fmt.Errorf("Datenordner vorbereiten: %w", err)
		}
		if err := backups(cfg.DataDir, user); err != nil {
			return fmt.Errorf("Ordner der Sicherungen vorbereiten: %w", err)
		}
		gid, err := socket(cfg.DockerSocket, user)
		if err != nil {
			return fmt.Errorf("Docker-Socket vorbereiten: %w", err)
		}
		if gid > 0 && gid != user {
			groups = append(groups, gid)
		}
	}
	return errors.Join(syscall.Setgroups(groups), syscall.Setgid(user), syscall.Setuid(user))
}

// own gives the storage volume to Core alone: folders 0750, files 0640. The database holds app tokens and
// password hashes, and SQLite copies its mode to the files next to it.
func own(dir string, id int) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return errors.Join(os.Lchown(path, id, id), os.Chmod(path, 0o750))
		case d.Type().IsRegular():
			mode := fs.FileMode(0o640)
			if secret[d.Name()] {
				mode = 0o600
			}
			return errors.Join(os.Lchown(path, id, id), os.Chmod(path, mode))
		}
		return nil // never follow a link out of the volume
	})
}

// backups: the archives are written by helper containers as root and stay theirs, Core only deletes them. The
// folders are Core's, each app's too: Core must look into them to find a new archive. One that Docker or
// an older Core made as root would make every backup of that app fail.
func backups(data string, id int) error {
	if _, err := os.Stat(data); err != nil {
		return nil // not mounted: backups say so themselves
	}
	dir := filepath.Join(data, "backups")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return errors.Join(os.Lchown(path, id, id), os.Chmod(path, 0o750))
		case d.Type().IsRegular():
			return os.Chmod(path, 0o640)
		}
		return nil
	})
}

// socket returns the group that may use the Docker socket; its number differs from host to host.
func socket(path string, id int) (int, error) {
	info, err := os.Stat(path)
	if err != nil || info.Mode()&fs.ModeSocket == 0 {
		slog.Warn("Kein Docker-Socket, Apps können nicht gestartet werden", "pfad", path)
		return 0, nil
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Gid != 0 {
		return int(st.Gid), nil
	}
	// a socket of root without a docker group
	return id, errors.Join(os.Chown(path, -1, id), os.Chmod(path, info.Mode().Perm()|0o060))
}
