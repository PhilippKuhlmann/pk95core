// PK95 Core: the web interface that starts the PK95 apps as Docker containers and shows their pages.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/laravel"
	"pk95core/internal/store"
	"pk95core/internal/web"
)

// The built interface: npm run build writes public/build.
//
//go:embed all:public
var embedded embed.FS

// version is set when the image is built.
var version = "dev"

func main() {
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
	crypt, err := laravel.NewCrypt(cfg.AppKey)
	if err != nil {
		return err
	}
	if cfg.Demo {
		dir, err := os.MkdirTemp("", "pk95-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		cfg.Storage, cfg.Database = dir, filepath.Join(dir, "database.sqlite")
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

	code, err := web.EnsureSetupCode(ctx, cfg, st)
	if err != nil {
		return err
	}
	if code != "" {
		fmt.Printf("\n  Einrichtungscode für das erste Konto: %s\n\n", code)
	}

	public, err := fs.Sub(embedded, "public")
	if err != nil {
		return err
	}
	server, err := web.New(cfg, st, public)
	if err != nil {
		return err
	}
	go every(ctx, time.Hour, func() {
		if err := st.PruneSessions(ctx); err != nil {
			slog.Warn("Abgelaufene Sitzungen nicht gelöscht", "err", err)
		}
	})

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
	return nil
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
