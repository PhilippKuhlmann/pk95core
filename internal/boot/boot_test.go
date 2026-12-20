package boot

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// Changing owners needs root, tools/upgrade checks that in a container.
func TestFilesAreForCoreAlone(t *testing.T) {
	id := -1 // keeps the owner
	dir, outside := filepath.Join(t.TempDir(), "storage"), filepath.Join(t.TempDir(), "fremd")
	for path, perm := range map[string]os.FileMode{"app/private/app.key": 0o644, "database.sqlite": 0o666, "logs/laravel.log": 0o600} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte("x"), perm); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(outside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := own(dir, id); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{"": 0o750, "app/private": 0o750, "app/private/app.key": 0o600, "database.sqlite": 0o640, "logs/laravel.log": 0o640} {
		if got := mode(t, filepath.Join(dir, path)); got != want {
			t.Errorf("%s: %o statt %o", path, got, want)
		}
	}
	if got := mode(t, outside); got != 0o644 {
		t.Errorf("ein Link führte aus dem Datenordner: %o", got)
	}
}

func TestBackupsFolder(t *testing.T) {
	data := t.TempDir()
	if err := backups(filepath.Join(data, "fehlt"), -1); err != nil {
		t.Error("ohne Datenordner:", err)
	}
	old := filepath.Join(data, "backups", "uptime")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "a.tar.gz"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := backups(data, -1); err != nil {
		t.Fatal(err)
	}
	if mode(t, old) != 0o750 || mode(t, filepath.Join(old, "a.tar.gz")) != 0o640 {
		t.Error("die Sicherungen sind für alle lesbar")
	}
}

func TestSocketGroup(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "pk95") // the path of a socket must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if gid, err := socket(filepath.Join(dir, "fehlt"), 82); gid != 0 || err != nil {
		t.Error("ohne Socket:", gid, err)
	}
	path := filepath.Join(dir, "docker.sock")
	if err := os.Chown(dir, -1, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.Chown(path, -1, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if gid, err := socket(path, 82); err != nil || os.Getgid() != 0 && gid != os.Getgid() {
		t.Error("Gruppe des Sockets:", gid, err)
	}
}
