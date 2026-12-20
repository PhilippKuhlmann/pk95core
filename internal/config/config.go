// Package config reads Core's environment variables. They are those of 1.x, so an existing
// docker-compose.yml and .env keep working.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"pk95core/internal/laravel"
)

type Config struct {
	Version  string // 2.0.0, "main" or "dev"
	Listen   string
	Storage  string // volume: database, app key, setup code
	Database string
	AppKey   string
	AppURL   *url.URL // address of Core for passkeys

	Demo         bool // sample data, nothing leaves Core
	DemoWritable bool // local development only

	Location        *time.Location // for everything shown; stored times are UTC
	SessionLifetime time.Duration
	SecureCookies   bool // always; otherwise as the request came in
	TrustedProxies  Proxies

	DataDir  string // /opt/pk95, the same path inside and outside the container
	BindRoot string // host folders of the apps lie below it

	DockerSocket  string
	DockerAPI     string
	PullTimeout   time.Duration // a large image can take a while on a slow line
	Network       string        // shared by Core and the apps
	CoreURL       string        // where the apps reach Core
	HostCoreURL   string        // where apps on the host's network reach Core
	HostAddress   string        // where Core reaches apps on the host's network
	CoreContainer string        // Core's own container, when the hostname does not say it
	UpdaterImage  string        // runs "docker compose" for Core's own update
	HelperImage   string        // runs tar for backups
	CatalogDir    string        // "" = the built-in catalog
	HealthTimeout time.Duration // for a started app to answer
	PollInterval  time.Duration
	AppTimeout    time.Duration // for an answer of an app
}

// Load reads the environment; get is os.Getenv outside of tests.
func Load(get func(string) string) (*Config, error) {
	or := func(key, def string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return def
	}
	c := &Config{
		Version: or("PK95_VERSION", "dev"),
		Listen:  or("PK95_LISTEN", ":8080"),
		Storage: or("PK95_STORAGE", "/app/storage"),
		DataDir: or("PK95_DATA_DIR", "/opt/pk95"),

		BindRoot:      or("PK95_BIND_ROOT", "/srv/pk95"),
		DockerSocket:  or("PK95_DOCKER_SOCKET", "/var/run/docker.sock"),
		DockerAPI:     or("PK95_DOCKER_API", "v1.44"),
		Network:       or("PK95_NETWORK", "pk95"),
		CoreURL:       or("PK95_CORE_URL", "http://pk95core:8080"),
		HostCoreURL:   or("PK95_HOST_CORE_URL", "http://127.0.0.1:8080"),
		HostAddress:   or("PK95_HOST_ADDRESS", "host.docker.internal"),
		CoreContainer: or("PK95_CORE_CONTAINER", "pk95core"),
		UpdaterImage:  or("PK95_UPDATER_IMAGE", "docker:28-cli"),
		HelperImage:   or("PK95_HELPER_IMAGE", "alpine:3.21"),
		CatalogDir:    or("PK95_CATALOG", ""),

		Demo:          flag(get("PK95_DEMO")),
		DemoWritable:  flag(get("PK95_DEMO_WRITABLE")),
		SecureCookies: flag(get("SESSION_SECURE_COOKIE")),
	}
	c.Database = or("DB_DATABASE", filepath.Join(c.Storage, "database.sqlite"))

	for _, t := range []struct {
		key, def string
		dst      *time.Duration
	}{
		{"PK95_PULL_TIMEOUT", "900", &c.PullTimeout}, {"PK95_HEALTH_TIMEOUT", "120", &c.HealthTimeout},
		{"PK95_POLL_INTERVAL", "2", &c.PollInterval}, {"PK95_APP_TIMEOUT", "10", &c.AppTimeout},
	} {
		seconds, err := strconv.ParseFloat(or(t.key, t.def), 64)
		if err != nil || seconds <= 0 {
			return nil, fmt.Errorf("%s: keine Sekundenzahl", t.key)
		}
		*t.dst = time.Duration(seconds * float64(time.Second))
	}

	minutes, err := strconv.Atoi(or("SESSION_LIFETIME", "720"))
	if err != nil || minutes < 1 {
		return nil, fmt.Errorf("SESSION_LIFETIME: keine Minutenzahl")
	}
	c.SessionLifetime = time.Duration(minutes) * time.Minute

	if c.Location, err = time.LoadLocation(or("PK95_TIMEZONE", or("TZ", "Europe/Berlin"))); err != nil {
		if c.Location, err = time.LoadLocation("Europe/Berlin"); err != nil {
			return nil, err
		}
	}
	if c.TrustedProxies, err = parseProxies(get("TRUSTED_PROXIES")); err != nil {
		return nil, err
	}
	if c.AppURL, err = url.Parse(or("APP_URL", "http://localhost")); err != nil || c.AppURL.Host == "" {
		return nil, fmt.Errorf("APP_URL: keine vollständige Adresse")
	}
	if c.AppKey, err = appKey(or("APP_KEY", ""), filepath.Join(c.Storage, "app", "private", "app.key"), c.Demo); err != nil {
		return nil, err
	}
	return c, nil
}

func flag(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// appKey returns the key from the environment or the volume and creates it on the first start. It
// encrypts the app tokens: never in the image, and lost with it all apps would have to be set up anew.
func appKey(fromEnv, file string, demo bool) (string, error) {
	if fromEnv != "" {
		return fromEnv, nil
	}
	if demo {
		return laravel.NewAppKey(), nil
	}
	raw, err := os.ReadFile(file)
	if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		return strings.TrimSpace(string(raw)), nil
	}
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("Anwendungsschlüssel lesen: %w", err) // never replace a key that exists
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return "", err
	}
	key := laravel.NewAppKey()
	return key, os.WriteFile(file, []byte(key), 0o600)
}

// VersionLabel is the version as the pages show it: "v2.0.0", but "dev" and "main" as they are.
func (c *Config) VersionLabel() string {
	v := strings.TrimPrefix(c.Version, "v")
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return c.Version
}

// Proxies are the reverse proxies whose X-Forwarded-… headers count. Nobody else's do, so that an
// address for the sign-in limit cannot be made up.
type Proxies struct {
	all  bool
	nets []netip.Prefix
}

func parseProxies(v string) (Proxies, error) {
	var p Proxies
	for part := range strings.SplitSeq(v, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case part == "*" || part == "**":
			p.all = true
		case strings.Contains(part, "/"):
			n, err := netip.ParsePrefix(part)
			if err != nil {
				return p, fmt.Errorf("TRUSTED_PROXIES: %q ist kein Netz", part)
			}
			p.nets = append(p.nets, n.Masked())
		default:
			a, err := netip.ParseAddr(part)
			if err != nil {
				return p, fmt.Errorf("TRUSTED_PROXIES: %q ist keine Adresse", part)
			}
			p.nets = append(p.nets, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		}
	}
	return p, nil
}

// Trust says whether the headers of a connection from addr count.
func (p Proxies) Trust(addr netip.Addr) bool {
	if p.all {
		return true
	}
	for _, n := range p.nets {
		if n.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

// Client is the address of the browser: the nearest one in X-Forwarded-For that is no trusted proxy.
func (p Proxies) Client(remote netip.Addr, forwarded []string) netip.Addr {
	if !p.Trust(remote) {
		return remote.Unmap()
	}
	hops := strings.Split(strings.Join(forwarded, ","), ",")
	client := remote.Unmap()
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		client = a.Unmap()
		if p.all || !p.Trust(client) {
			break
		}
	}
	return client
}
