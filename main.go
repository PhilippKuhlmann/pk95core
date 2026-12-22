// PK95 Core: the web interface that starts the PK95 apps as Docker containers and shows their pages.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/automation"
	"pk95core/internal/boot"
	"pk95core/internal/catalog"
	"pk95core/internal/certsync"
	"pk95core/internal/config"
	"pk95core/internal/demo"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/format"
	"pk95core/internal/laravel"
	"pk95core/internal/notify"
	"pk95core/internal/registry"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
	"pk95core/internal/web"
)

// The built interface: npm run build writes public/build.
//
//go:embed all:public
var embedded embed.FS

// The apps that can be installed.
//
//go:embed catalog/*.yaml
var catalogFiles embed.FS

// version is set when the image is built.
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "health" { // HEALTHCHECK of the image
		if err := healthy(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("PK95 Core beendet sich", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// the database holds app tokens and password hashes: new files are for owner and group only
	syscall.Umask(0o027)
	cfg, err := config.Load(func(key string) string {
		if v := os.Getenv(key); v != "" || key != "PK95_VERSION" {
			return v
		}
		return version
	})
	if err != nil {
		return err
	}
	if err := boot.Prepare(cfg); err != nil {
		return err
	}
	format.Zone = cfg.Location
	crypt, err := laravel.NewCrypt(cfg.AppKey)
	if err != nil {
		return err
	}
	if cfg.Demo {
		slog.Info("Demo-Modus: Beispieldaten, bei jedem Start neu")
		dir, err := os.MkdirTemp("", "pk95-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		cfg.Storage, cfg.Database, cfg.DataDir = dir, filepath.Join(dir, "database.sqlite"), filepath.Join(dir, "data")
		cfg.HealthTimeout, cfg.PollInterval = 5*time.Second, 200*time.Millisecond
	}
	if err := os.MkdirAll(filepath.Dir(cfg.Database), 0o750); err != nil {
		return err
	}
	st, err := store.Open(cfg.Database, crypt, defaults(os.Getenv))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	public, err := fs.Sub(embedded, "public")
	if err != nil {
		return err
	}
	go every(ctx, time.Hour, func() {
		if err := st.PruneSessions(ctx); err != nil {
			slog.Warn("Abgelaufene Sitzungen nicht gelöscht", "err", err)
		}
	})

	queue := tasks.New(st)
	list, err := loadCatalog(cfg)
	if err != nil {
		return err
	}
	var network http.RoundTripper // nil = the real one
	if cfg.Demo {
		backend := demo.New(list)
		if err := backend.Seed(ctx, st, cfg.DataDir); err != nil {
			return err
		}
		network = backend
	}
	services := newServices(cfg, st, queue, list, network)
	code, err := web.EnsureSetupCode(ctx, cfg, st)
	if err != nil {
		return err
	}
	if code != "" {
		fmt.Printf("==> Einrichtungscode: %s\n", code) // install/proxmox.sh looks for this line
	}

	if err := services.Apps.Recover(ctx); err != nil {
		return err
	}
	queue.Start(ctx)
	schedule(ctx, time.Minute, "Abgleich mit Docker", services.Apps.Sync)
	if !cfg.Demo { // the sample data needs no backups, updates or checks
		schedule(ctx, time.Minute, "Wartungsfenster", func(ctx context.Context) error { return services.Apps.Maintain(ctx, false) })
		schedule(ctx, time.Minute, "Wiederholen der Benachrichtigungen", services.Notify.Retry)
		schedule(ctx, 10*time.Minute, "Automatik", services.Automation.Run)
		schedule(ctx, 6*time.Hour, "Suche nach Updates", services.Apps.CheckAll)
	}
	server, err := web.New(cfg, st, public, services)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr: cfg.Listen, Handler: server.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, WriteTimeout: 3 * time.Minute, IdleTimeout: 2 * time.Minute,
	}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	slog.Info("PK95 Core läuft", "adresse", cfg.Listen, "version", cfg.Version)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if !queue.Wait(5 * time.Second) {
		slog.Warn("Ein Auftrag läuft noch und wird abgebrochen")
	}
	return nil
}

// healthy asks the running Core whether it answers.
func healthy() error {
	listen := os.Getenv("PK95_LISTEN")
	if listen == "" {
		listen = ":8080"
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Timeout: 4 * time.Second}).Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/up")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return nil
}

func loadCatalog(cfg *config.Config) (*catalog.Catalog, error) {
	files, err := fs.Sub(catalogFiles, "catalog")
	if err != nil {
		return nil, err
	}
	if cfg.CatalogDir != "" {
		files = os.DirFS(cfg.CatalogDir)
	}
	list, err := catalog.Load(files, catalog.Options{BindRoot: cfg.BindRoot, HostAddress: cfg.HostAddress})
	if err != nil {
		return nil, fmt.Errorf("Katalog: %w", err)
	}
	return list, nil
}

// newServices connects the parts of Core; network replaces everything outside of it in the demo.
func newServices(cfg *config.Config, st *store.Store, queue *tasks.Queue, list *catalog.Catalog, network http.RoundTripper) (s web.Services) {
	engine := docker.New(cfg.DockerSocket, cfg.DockerAPI, cfg.PullTimeout, network)
	s.Events = events.New(st)
	s.Apps = apps.New(apps.Options{
		Config: cfg, Store: st, Catalog: list, Events: s.Events, Tasks: queue, Modules: apps.Modules,
		Docker: engine, Registry: registry.New(network), Transport: network,
	})
	s.Certsync = certsync.New(cfg.DataDir, engine, cfg.HelperImage)
	s.Notify = notify.New(st, s.Events, queue, s.Apps.NameOf, network)
	s.Automation = automation.New(automation.Options{
		Store: st, Apps: s.Apps, Events: s.Events, Tasks: queue, Docker: engine, HelperImage: cfg.HelperImage, Transport: network,
	})
	s.Apps.LinkStatusPages = func(ctx context.Context) error {
		_, err := s.Automation.LinkStatusPages(ctx)
		return err
	}
	return s
}

// schedule runs fn at every full minute, hour and so on (UTC), never twice at the same time. The same
// failure is logged once, not every minute.
func schedule(ctx context.Context, d time.Duration, what string, fn func(context.Context) error) {
	go func() {
		last := ""
		for {
			now := time.Now()
			select {
			case <-ctx.Done():
				return
			case <-time.After(now.Truncate(d).Add(d).Sub(now)):
			}
			problem := ""
			if err := fn(ctx); err != nil && ctx.Err() == nil {
				problem = err.Error()
			}
			if problem != "" && problem != last {
				slog.Warn(what+" fehlgeschlagen", "err", problem)
			} else if problem == "" && last != "" {
				slog.Info(what + " geht wieder")
			}
			last = problem
		}
	}()
}

func every(ctx context.Context, d time.Duration, fn func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		fn()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// defaults are the settings nobody has changed. LAN addresses only come from the environment: they
// belong to an installation, never into this repository.
func defaults(get func(string) string) map[string]any {
	return map[string]any{
		"maintenance_time":       "03:30", // daily window for backups and automatic updates
		"maintenance_last_run":   "",
		"core_update_policy":     "notify",
		"app_update_policy":      "notify",
		"idle_logout_minutes":    60,
		"backup_keep":            7,
		"automation_base_domain": "",
		"automation_proxy":       true,
		"automation_uptime":      true,
		"automation_public_ip":   "",
		"automation_dns":         true,
		"automation_lan_ip":      "",
		"uptime_public_url":      get("PK95_UPTIME_PUBLIC_URL"),
		"proxy_certs_gid":        2001,
		"file_default_ip":        get("PK95FILE_DEFAULT_IP"),
		"time_default_ip":        get("PK95TIME_DEFAULT_IP"),
	}
}
