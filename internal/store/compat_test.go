package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pk95core/internal/laravel"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// testdata holds a database, its key and a cookie written by PK95 Core 1.43 (PHP), sample data only.
func openPHP(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "core.sqlite")
	if err := os.WriteFile(path, read(t, "core-1.43.sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	crypt, err := laravel.NewCrypt(strings.TrimSpace(string(read(t, "core-1.43.key"))))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, crypt, map[string]any{"idle_logout_minutes": 60, "maintenance_time": "03:30", "backup_keep": 7})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestReadsTheDataOfPHPCore(t *testing.T) {
	s, ctx := openPHP(t), context.Background()

	u, err := s.Authenticate(ctx, "beispiel", "beispiel-passwort-1")
	if err != nil {
		t.Fatalf("Anmeldung mit dem alten Passwort: %v", err)
	}
	if _, err := s.Authenticate(ctx, "beispiel", "falsch"); err == nil {
		t.Fatal("falsches Passwort angenommen")
	}

	var idle, keep int
	var clock string
	for key, dst := range map[string]any{"idle_logout_minutes": &idle, "maintenance_time": &clock, "backup_keep": &keep} {
		if err := s.Setting(ctx, key, dst); err != nil {
			t.Fatal(err)
		}
	}
	if idle != 30 || clock != "04:15" || keep != 7 {
		t.Fatalf("Einstellungen: %d, %q, %d", idle, clock, keep)
	}

	var token, channel string
	if err := s.DB.QueryRow(`SELECT token FROM installed_apps WHERE app_id = 'uptime'`).Scan(&token); err != nil {
		t.Fatal(err)
	}
	if plain, err := s.Crypt.Decrypt(token); err != nil || plain != "beispiel-token-äöü" {
		t.Fatalf("App-Token: %q, %v", plain, err)
	}
	if err := s.DB.QueryRow(`SELECT config FROM notification_channels`).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	if plain, err := s.Crypt.Decrypt(channel); err != nil || !strings.Contains(plain, `"mail.example.com"`) {
		t.Fatalf("Benachrichtigungskanal: %v", err)
	}

	rec, ok := s.Crypt.ReadRecaller(strings.TrimSpace(string(read(t, "core-1.43.cookie"))))
	if !ok || rec.UserID != u.ID || !s.Crypt.Matches(rec, u.RememberToken, u.PasswordHash) {
		t.Fatal("der Cookie von „Angemeldet bleiben“ gilt nicht mehr")
	}
	if s.Crypt.Matches(rec, u.RememberToken, u.PasswordHash+"x") || s.Crypt.Matches(rec, "", u.PasswordHash) {
		t.Fatal("der Cookie gilt auch nach einer Passwortänderung")
	}
}
