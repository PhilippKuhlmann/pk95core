package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"pk95core/internal/laravel"
)

func open(t *testing.T, path string) *Store {
	t.Helper()
	crypt, err := laravel.NewCrypt(laravel.NewAppKey())
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, crypt, map[string]any{"idle_logout_minutes": 60, "maintenance_time": "03:30"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestNewDatabaseKnowsTheOldMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mit leer#zeichen?.sqlite")
	open(t, path).Close()
	s := open(t, path) // a second start changes nothing
	var n, batches int
	if err := s.DB.QueryRow(`SELECT count(*), count(DISTINCT batch) FROM migrations`).Scan(&n, &batches); err != nil {
		t.Fatal(err)
	}
	if n != len(migrations) || batches != 1 {
		t.Fatalf("%d Migrationen in %d Durchläufen", n, batches)
	}
}

func TestOlderDatabaseGetsMissingColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alt.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE users (id integer primary key autoincrement not null, username varchar not null,
		password varchar not null, remember_token varchar, created_at datetime, updated_at datetime);
		INSERT INTO users (username, password) VALUES ('alt', 'x')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	u, err := open(t, path).UserByName(context.Background(), "alt")
	if err != nil || u.Username != "alt" {
		t.Fatalf("%v, %v", u, err)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "db.sqlite"))
	var minutes int
	if err := s.Setting(ctx, "idle_logout_minutes", &minutes); err != nil || minutes != 60 {
		t.Fatalf("Vorgabe: %d, %v", minutes, err)
	}
	if stored, _ := s.SettingStored(ctx, "idle_logout_minutes"); stored {
		t.Fatal("die Vorgabe gilt als gespeichert")
	}
	if err := s.PutSetting(ctx, "idle_logout_minutes", "15"); err != nil { // text, as 1.x sometimes did
		t.Fatal(err)
	}
	if err := s.Setting(ctx, "idle_logout_minutes", &minutes); err != nil || minutes != 15 {
		t.Fatalf("gespeichert: %d, %v", minutes, err)
	}
	if err := s.Setting(ctx, "gibt_es_nicht", &minutes); err == nil {
		t.Fatal("unbekannte Einstellung ohne Fehler")
	}
}

func TestOnlyOneFirstUser(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "db.sqlite"))
	if _, err := s.CreateFirstUser(ctx, "eins", "passwort-eins"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstUser(ctx, "zwei", "passwort-zwei"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("zweites erstes Konto: %v", err)
	}
	if _, err := s.Authenticate(ctx, "eins", "passwort-eins"); err != nil {
		t.Fatal(err)
	}
	for _, try := range [][2]string{{"eins", "falsch"}, {"zwei", "passwort-zwei"}} {
		if _, err := s.Authenticate(ctx, try[0], try[1]); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", try[0], err)
		}
	}
}

func TestSessionUseAndExpiry(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "db.sqlite"))
	now := time.Unix(1_800_000_000, 0)
	s.SetClock(func() time.Time { return now })
	started := now
	_, cookie, err := s.NewSession(ctx, 0, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(50 * time.Minute)
	sess, err := s.Session(ctx, cookie)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Touch(ctx, sess, false, time.Hour); err != nil { // a poll: the session goes on, the last use stays
		t.Fatal(err)
	}
	now = now.Add(50 * time.Minute)
	sess, err = s.Session(ctx, cookie)
	if err != nil {
		t.Fatalf("der Abruf hat die Sitzung nicht verlängert: %v", err)
	}
	if !sess.LastUse.Equal(started) {
		t.Fatalf("ein Abruf zählt als Bedienung: %v", sess.LastUse)
	}
	if err := s.Touch(ctx, sess, true, time.Hour); err != nil {
		t.Fatal(err)
	}
	if sess, _ = s.Session(ctx, cookie); !sess.LastUse.Equal(now) {
		t.Fatalf("Bedienung nicht gezählt: %v", sess.LastUse)
	}
	now = now.Add(time.Hour)
	if _, err := s.Session(ctx, cookie); !errors.Is(err, ErrNotFound) {
		t.Fatalf("abgelaufene Sitzung gilt noch: %v", err)
	}
}
