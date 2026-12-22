// Package store is Core's SQLite database. It is the database of Core 1.x: the tables keep the
// names, columns and formats Laravel gave them, additions never change what 1.43 reads. So the
// first start of 2.x takes over everything and going back stays possible.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"pk95core/internal/laravel"
	"pk95core/internal/readonly"
)

//go:embed schema.sql
var schema string

// The migrations of 1.43. They stand in the table "migrations" also for a database created by 2.x,
// otherwise 1.43 would try to create its tables again.
var migrations = []string{
	"0001_01_01_000000_create_users_table",
	"0001_01_01_000001_create_cache_table",
	"0001_01_01_000002_create_jobs_table",
	"2026_11_08_100000_create_core_tables",
	"2026_11_08_200000_create_phase3_tables",
	"2026_11_09_100000_create_app_links_table",
	"2026_11_09_200000_add_dns_record_to_app_links",
	"2026_11_10_100000_add_available_build_to_installed_apps",
	"2026_12_06_100000_add_preferences_to_users",
	"2026_12_09_100000_create_passkeys_table",
}

// Columns later 1.x versions added, for an update from an older one.
var addedColumns = [][3]string{
	{"installed_apps", "update_policy", "varchar not null default 'notify'"},
	{"installed_apps", "auto_backup", "tinyint(1) not null default '1'"},
	{"installed_apps", "image_id", "varchar"},
	{"installed_apps", "available_version", "varchar"},
	{"installed_apps", "update_checked_at", "datetime"},
	{"installed_apps", "available_build", "text"},
	{"app_links", "dns_record_id", "integer"},
	{"app_links", "dns_answer", "varchar not null default ''"},
	{"app_links", "dns_message", "text"},
	{"users", "preferences", "text"},
}

// Sessions of 2.x. Laravel's table "sessions" holds serialized PHP and stays as it is.
const ownSchema = `
CREATE TABLE IF NOT EXISTS web_sessions (
	id text primary key not null,           -- SHA-256 of the cookie, so a copy of the database signs nobody in
	user_id integer references users(id) on delete cascade,
	csrf text not null,
	data text not null default '{}',
	last_use integer not null,              -- last real use (clicks, pages), not the polls of an open page
	expires_at integer not null
);
CREATE INDEX IF NOT EXISTS web_sessions_expires_at on web_sessions (expires_at);
CREATE TABLE IF NOT EXISTS tasks (
	id integer primary key autoincrement,
	lane text not null,
	kind text not null,
	app_id text not null,
	options text not null,
	created_at integer not null,
	started_at integer                      -- set while it runs
);
CREATE TABLE IF NOT EXISTS outbox (             -- messages a channel has not taken yet
	id integer primary key autoincrement,
	channel_id integer not null references notification_channels(id) on delete cascade,
	event_id integer not null references app_events(id) on delete cascade,
	attempts integer not null default 0,
	next_at integer not null,
	created_at integer not null
);
`

// ErrNotFound says that there is no such record.
var ErrNotFound = errors.New("nicht gefunden")

type Store struct {
	DB       *sql.DB
	Crypt    *laravel.Crypt
	defaults map[string]any
	now      func() time.Time
}

// Open opens or creates the database and brings it to the current schema.
func Open(path string, crypt *laravel.Crypt, defaults map[string]any) (*Store, error) {
	q := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"busy_timeout(10000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)",
	}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath(), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	s := &Store{DB: db, Crypt: crypt, defaults: defaults, now: time.Now}
	if err := s.keepCopy(context.Background(), filepath.Join(filepath.Dir(path), CopyOf1x)); err != nil {
		db.Close()
		return nil, fmt.Errorf("Sicherheitskopie der Datenbank vor dem Umstieg: %w", err)
	}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("Datenbank vorbereiten: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// Now is the time all records get.
func (s *Store) Now() time.Time { return s.now() }

// SetClock replaces the clock in tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// CopyOf1x is the database as 1.x left it, next to the one in use.
const CopyOf1x = "database-vor-2.0.sqlite"

// keepCopy saves the database of 1.x once, before 2.x changes anything in it. Without the copy Core does not
// start, and its update returns to 1.x by itself. Going back does not need it: it is for the worst case.
func (s *Store) keepCopy(ctx context.Context, target string) error {
	var old, taken int
	if err := s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(name = 'migrations'), 0), coalesce(sum(name = 'web_sessions'), 0)
		FROM sqlite_master WHERE type = 'table'`).Scan(&old, &taken); err != nil || old == 0 || taken > 0 {
		return err
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	half := target + ".teil"
	if err := os.Remove(half); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// password hashes and keys of the apps: never readable by others, not even while it is written
	f, err := os.OpenFile(half, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `VACUUM INTO ?`, half); err != nil {
		return err
	}
	return os.Rename(half, target)
}

func (s *Store) migrate(ctx context.Context) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		// an older 1.x database first gets its missing columns: the schema has indexes on some of them
		for _, c := range addedColumns {
			table, column, err := hasColumn(ctx, tx, c[0], c[1])
			if err != nil {
				return err
			}
			if table && !column {
				if _, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE "%s" ADD COLUMN "%s" %s`, c[0], c[1], c[2])); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, schema+ownSchema); err != nil {
			return err
		}
		for _, name := range migrations {
			if _, err := tx.ExecContext(ctx, `INSERT INTO migrations (migration, batch)
				SELECT ?, coalesce((SELECT max(batch) FROM migrations), 0) + (SELECT count(*) = 0 FROM migrations)
				WHERE NOT EXISTS (SELECT 1 FROM migrations WHERE migration = ?)`, name, name); err != nil {
				return err
			}
		}
		return nil
	})
}

func hasColumn(ctx context.Context, tx *sql.Tx, table, column string) (tableExists, columnExists bool, err error) {
	var columns, found int
	err = tx.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(name = ?), 0) FROM pragma_table_info(?)`, column, table).Scan(&columns, &found)
	return columns > 0, found > 0, err
}

// Tx runs fn in a write transaction.
func (s *Store) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- times -----------------------------------------------------------------------------------

const timeFormat = "2006-01-02 15:04:05"

// Time is a time column of Laravel: UTC without a zone, or NULL (the zero time).
type Time struct{ time.Time }

func (t *Time) Scan(v any) error {
	switch v := v.(type) {
	case nil:
		t.Time = time.Time{}
	case time.Time:
		t.Time = time.Date(v.Year(), v.Month(), v.Day(), v.Hour(), v.Minute(), v.Second(), v.Nanosecond(), time.UTC)
	case string:
		for _, layout := range []string{timeFormat, "2006-01-02 15:04:05.999999", time.RFC3339Nano, "2006-01-02"} {
			if parsed, err := time.Parse(layout, v); err == nil {
				t.Time = parsed.UTC()
				return nil
			}
		}
		return fmt.Errorf("unbekannte Zeitangabe %q", v)
	default:
		return fmt.Errorf("unbekannte Zeitangabe vom Typ %T", v)
	}
	return nil
}

// DBTime is a time as the tables of 1.x hold it, NULL for the zero time.
func DBTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(timeFormat)
}

// ---- settings --------------------------------------------------------------------------------

// Setting reads a setting into dst (a pointer): the stored value, else the default.
func (s *Store) Setting(ctx context.Context, key string, dst any) error {
	raw, stored, err := s.rawSetting(ctx, key)
	if err != nil {
		return err
	}
	if !stored {
		def, ok := s.defaults[key]
		if !ok {
			return fmt.Errorf("unbekannte Einstellung %q", key)
		}
		encoded, err := json.Marshal(def)
		if err != nil {
			return err
		}
		raw = string(encoded)
	}
	if err := json.Unmarshal([]byte(raw), dst); err == nil {
		return nil
	}
	// 1.x stored some numbers as text and the other way round
	var text string
	if json.Unmarshal([]byte(raw), &text) == nil {
		if json.Unmarshal([]byte(strings.TrimSpace(text)), dst) == nil {
			return nil
		}
	} else if out, ok := dst.(*string); ok {
		*out = raw
		return nil
	}
	return fmt.Errorf("die Einstellung %q hat einen unerwarteten Wert", key)
}

// State reads a setting that has no default, such as a running update. false = there is none.
func (s *Store) State(ctx context.Context, key string, dst any) (bool, error) {
	raw, stored, err := s.rawSetting(ctx, key)
	if err != nil || !stored || raw == "null" {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return false, fmt.Errorf("die Einstellung %q hat einen unerwarteten Wert: %w", key, err)
	}
	return true, nil
}

func (s *Store) rawSetting(ctx context.Context, key string) (string, bool, error) {
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return raw, err == nil, err
}

// SettingStored says whether the setting was saved at all; the default does not count.
func (s *Store) SettingStored(ctx context.Context, key string) (bool, error) {
	_, stored, err := s.rawSetting(ctx, key)
	return stored, err
}

// PutSetting saves a setting, but not for the visitors of the demo.
func (s *Store) PutSetting(ctx context.Context, key string, value any) error {
	if readonly.On(ctx) {
		return readonly.Err
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, strings.TrimSpace(b.String()))
	return err
}
