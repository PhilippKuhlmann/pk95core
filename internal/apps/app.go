// Package apps runs the PK95 apps: it installs, updates, backs up and removes their containers and
// keeps an eye on them. It also updates Core itself.
package apps

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"pk95core/internal/catalog"
	"pk95core/internal/config"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/registry"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

// What an app is doing.
const (
	Installing = "installing"
	Starting   = "starting"
	Running    = "running"
	Unhealthy  = "unhealthy"
	Stopped    = "stopped"
	Failed     = "failed"
	Removing   = "removing"
)

// App is an app of the catalog that has been activated.
type App struct {
	ID          int64
	AppID       string
	Status      string
	Tag         string
	ContainerID string
	Token       string // the app and Core know each other by it
	Manifest    *Manifest
	Version     string
	Step        string // what a task is doing with the app right now
	Error       string
	LastSeen    time.Time
	Updated     time.Time
	Policy      string // update policy
	AutoBackup  bool
	ImageID     string
	Available   string // newer version, or the moving tag when it points to a newer build
	Build       *Build // that build, when it is no released version
	Checked     time.Time
}

// Build is an image without a version number.
type Build struct {
	Revision nullable `json:"revision"`
	Created  nullable `json:"created"`
}

// nullable is a text that 1.x stores as null when it is empty.
type nullable string

func (n nullable) MarshalJSON() ([]byte, error) {
	if n == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(n))
}

// Transitional says that the state is about to change by itself, so pages look again.
func (a *App) Transitional() bool {
	return a.Status == Installing || a.Status == Starting || a.Status == Removing
}

// Active says that the app has a container that works or could.
func (a *App) Active() bool {
	return a.Status == Running || a.Status == Unhealthy || a.Status == Stopped
}

// Manifest is what an app says about itself at /core/manifest.
type Manifest struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Protocol     int      `json:"protocol"`
	Icon         string   `json:"icon"`
	Menu         []Menu   `json:"menu"`
	Capabilities []string `json:"capabilities"`
	Events       []string `json:"events"`
}

type Menu struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Icon  string `json:"icon"`
}

// Has says whether the app announces a capability.
func (m *Manifest) Has(capability string) bool {
	return m != nil && slices.Contains(m.Capabilities, capability)
}

var menuKey = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func parseManifest(raw []byte) (*Manifest, error) {
	m := Manifest{Icon: "box", Menu: []Menu{}, Capabilities: []string{}, Events: []string{}}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("Manifest nicht lesbar: %w", err)
	}
	for _, f := range []struct {
		name  string
		value *string
	}{{"id", &m.ID}, {"name", &m.Name}, {"version", &m.Version}} {
		if *f.value = strings.TrimSpace(*f.value); *f.value == "" {
			return nil, fmt.Errorf("Manifest: %s fehlt", f.name)
		}
	}
	if m.Protocol == 0 {
		return nil, errors.New("Manifest: protocol fehlt")
	}
	for i := range m.Menu {
		e := &m.Menu[i]
		if e.Label = strings.TrimSpace(e.Label); e.Label == "" || !menuKey.MatchString(e.Key) {
			return nil, fmt.Errorf("Manifest: menu[%d] braucht key (a-z, 0-9, -) und label", i)
		}
		if e.Icon == "" {
			e.Icon = "box"
		}
	}
	return &m, nil
}

// Protocols this Core speaks with the apps.
var protocols = []int{1}

// Service does all of it.
type Service struct {
	cfg      *config.Config
	store    *store.Store
	docker   *docker.Client
	registry *registry.Client
	catalog  *catalog.Catalog
	events   *events.Log
	tasks    *tasks.Queue
	modules  map[string]Module
	http     http.RoundTripper
	hostname string

	// LinkStatusPages gives the public pages of PK95 Uptime their proxy host and DNS record. Called
	// after each start of a new container; what goes wrong there never fails the installation.
	LinkStatusPages func(context.Context) error

	busy   sync.Map   // app id → *sync.Mutex, held while its container is started, stopped or looked at
	runMu  sync.Mutex // held while the run of updates moves on
	coreMu sync.Mutex // held while Core's own update starts or ends
}

// Options are the parts of a Service.
type Options struct {
	Config   *config.Config
	Store    *store.Store
	Docker   *docker.Client
	Registry *registry.Client
	Catalog  *catalog.Catalog
	Events   *events.Log
	Tasks    *tasks.Queue
	Modules  map[string]Module
	// Transport replaces the network to the apps in tests and in the demo, normally nil.
	Transport http.RoundTripper
}

// New returns the service and registers its tasks.
func New(o Options) *Service {
	if o.Transport == nil {
		o.Transport = &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			IdleConnTimeout:     time.Minute,
			MaxIdleConnsPerHost: 4,
		}
	}
	s := &Service{cfg: o.Config, store: o.Store, docker: o.Docker, registry: o.Registry, catalog: o.Catalog,
		events: o.Events, tasks: o.Tasks, modules: o.Modules, http: o.Transport}
	s.hostname, _ = os.Hostname()
	s.tasks.Hold = s.updating
	s.tasks.Handle(taskInstall, tasks.Apps, s.runInstall)
	s.tasks.Handle(taskBackup, tasks.Apps, s.operation("Sicherung", s.runBackup))
	s.tasks.Handle(taskRestore, tasks.Apps, s.operation("Wiederherstellung", s.runRestore))
	// one after another: an update of PK95 DNS or Proxy can cut off the others' downloads
	s.tasks.HandleSerial(taskUpdate, tasks.Apps, s.operation("Update", s.runUpdate))
	s.tasks.Handle(taskClean, tasks.Quick, s.runClean)
	return s
}

// Catalog is what can be installed.
func (s *Service) Catalog() *catalog.Catalog { return s.catalog }

// DockerReady says whether Docker answers.
func (s *Service) DockerReady(ctx context.Context) bool { return s.docker.Available(ctx) }

// Name of an app for people.
func (s *Service) Name(a *App) string {
	if a.Manifest != nil && a.Manifest.Name != "" {
		return a.Manifest.Name
	}
	if def := s.catalog.Find(a.AppID); def != nil {
		return def.Name
	}
	return a.AppID
}

// NameOf is Name by id; an app that is gone keeps its id.
func (s *Service) NameOf(ctx context.Context, appID string) string {
	a, err := s.App(ctx, appID)
	if err != nil {
		return appID
	}
	return s.Name(a)
}

// ---- table installed_apps --------------------------------------------------------------------------

// fields are the columns Core writes, with their value in an App.
var fields = map[string]func(*App) any{
	"status":            func(a *App) any { return a.Status },
	"tag":               func(a *App) any { return a.Tag },
	"container_id":      func(a *App) any { return null(a.ContainerID) },
	"manifest":          func(a *App) any { return jsonOrNull(a.Manifest) },
	"version":           func(a *App) any { return null(a.Version) },
	"step":              func(a *App) any { return null(a.Step) },
	"error":             func(a *App) any { return null(a.Error) },
	"last_seen_at":      func(a *App) any { return store.DBTime(a.LastSeen) },
	"update_policy":     func(a *App) any { return a.Policy },
	"auto_backup":       func(a *App) any { return a.AutoBackup },
	"image_id":          func(a *App) any { return null(a.ImageID) },
	"available_version": func(a *App) any { return null(a.Available) },
	"available_build":   func(a *App) any { return jsonOrNull(a.Build) },
	"update_checked_at": func(a *App) any { return store.DBTime(a.Checked) },
}

func null(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func jsonOrNull[T any](v *T) any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // only plain texts and numbers
	}
	return string(raw)
}

const columns = `id, app_id, status, tag, coalesce(container_id, ''), token, manifest, coalesce(version, ''), coalesce(step, ''),
	coalesce(error, ''), last_seen_at, updated_at, update_policy, auto_backup, coalesce(image_id, ''), coalesce(available_version, ''),
	available_build, update_checked_at`

// Find returns installed apps; where is the part of the query after SELECT … FROM installed_apps.
func (s *Service) Find(ctx context.Context, where string, args ...any) ([]*App, error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT `+columns+` FROM installed_apps `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*App
	for rows.Next() {
		a := &App{}
		var manifest, build sql.NullString
		var seen, updated, checked store.Time
		if err := rows.Scan(&a.ID, &a.AppID, &a.Status, &a.Tag, &a.ContainerID, &a.Token, &manifest, &a.Version, &a.Step, &a.Error,
			&seen, &updated, &a.Policy, &a.AutoBackup, &a.ImageID, &a.Available, &build, &checked); err != nil {
			return nil, err
		}
		a.LastSeen, a.Updated, a.Checked = seen.Time, updated.Time, checked.Time
		if a.Token, err = s.store.Crypt.Decrypt(a.Token); err != nil {
			return nil, fmt.Errorf("Zugangsschlüssel von %s: %w", a.AppID, err)
		}
		if manifest.Valid {
			if a.Manifest, err = parseManifest([]byte(manifest.String)); err != nil {
				slog.Warn("Gespeichertes Manifest nicht lesbar", "app", a.AppID, "err", err)
			}
		}
		if build.Valid && build.String != "null" {
			if err := json.Unmarshal([]byte(build.String), &a.Build); err != nil {
				slog.Warn("Gespeicherter Build nicht lesbar", "app", a.AppID, "err", err)
			}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// All returns the installed apps by id.
func (s *Service) All(ctx context.Context) ([]*App, error) { return s.Find(ctx, `ORDER BY app_id`) }

// App returns store.ErrNotFound when the app is not installed.
func (s *Service) App(ctx context.Context, appID string) (*App, error) {
	found, err := s.Find(ctx, `WHERE app_id = ?`, appID)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, store.ErrNotFound
	}
	return found[0], nil
}

// ByToken returns the app a token belongs to, nil for an unknown one. The tokens are stored encrypted,
// and there are only a handful of apps.
func (s *Service) ByToken(ctx context.Context, token string) (*App, error) {
	if len(token) < 32 {
		return nil, nil
	}
	list, err := s.All(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		if subtle.ConstantTimeCompare([]byte(a.Token), []byte(token)) == 1 {
			return a, nil
		}
	}
	return nil, nil
}

// save writes the named columns.
func (s *Service) save(ctx context.Context, a *App, names ...string) error {
	_, err := s.saveIf(ctx, a, "", nil, names...)
	return err
}

// saveIf writes them only while a condition on the stored row still holds.
func (s *Service) saveIf(ctx context.Context, a *App, condition string, args []any, names ...string) (bool, error) {
	a.Updated = s.store.Now()
	set, values := `updated_at = ?`, []any{store.DBTime(a.Updated)}
	for _, n := range names {
		set += `, ` + n + ` = ?`
		values = append(values, fields[n](a))
	}
	if condition != "" {
		condition = ` AND ` + condition
	}
	res, err := s.store.DB.ExecContext(ctx, `UPDATE installed_apps SET `+set+` WHERE id = ?`+condition, append(append(values, a.ID), args...)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetPolicy changes how an app is updated.
func (s *Service) SetPolicy(ctx context.Context, a *App, policy string) error {
	if !slices.ContainsFunc(Policies, func(p Policy) bool { return p.Key == policy }) {
		return errors.New("Diese Update-Regel gibt es nicht.")
	}
	a.Policy = policy
	return s.save(ctx, a, "update_policy")
}

// SetAutoBackup switches the daily backup on or off.
func (s *Service) SetAutoBackup(ctx context.Context, a *App, on bool) error {
	a.AutoBackup = on
	return s.save(ctx, a, "auto_backup")
}

// ---- log of an app -----------------------------------------------------------------------------------

// LogLine is a step in the life of an app. The log stays when the app is removed.
type LogLine struct {
	Level   string // info, success, warning, error
	Message string
	Created time.Time
}

func (s *Service) log(ctx context.Context, a *App, level, format string, args ...any) {
	message := format
	if len(args) > 0 {
		message = fmt.Sprintf(format, args...)
	}
	if _, err := s.store.DB.ExecContext(ctx, `INSERT INTO app_logs (app_id, level, message, created_at) VALUES (?, ?, ?, ?)`,
		a.AppID, level, message, store.DBTime(s.store.Now())); err != nil {
		slog.Error("App-Log nicht geschrieben", "app", a.AppID, "err", err)
	}
}

// Log returns the newest lines first.
func (s *Service) Log(ctx context.Context, appID string, limit int) ([]LogLine, error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT level, message, created_at FROM app_logs WHERE app_id = ? ORDER BY id DESC LIMIT ?`, appID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogLine
	for rows.Next() {
		var l LogLine
		var at store.Time
		if err := rows.Scan(&l.Level, &l.Message, &at); err != nil {
			return nil, err
		}
		l.Created = at.Time
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) record(ctx context.Context, app, kind, severity, title, body string) {
	s.events.Record(ctx, events.Event{App: app, Type: kind, Severity: severity, Title: title, Body: body})
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
