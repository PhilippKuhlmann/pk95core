// Package catalog reads which apps there are and how to run them: one YAML file per app.
package catalog

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Prefix of all container and volume names.
const Prefix = "pk95-"

// App is one app of the catalog.
type App struct {
	ID, Name, Summary string
	Image, Tag        string
	Port              int
	Health            string
	Protocol          int
	HostNetwork       bool
	Volumes           []Volume
	Binds             []Bind
	Env               map[string]string
	CapAdd            []string
	Ports             []string // "host:container[/proto]"
	Sysctls           map[string]string
	Icon              string
	Module            string // the Core module with its pages, "" = none

	hostAddress string
}

// Volume is a named Docker volume, pk95-<id>-<name>.
type Volume struct{ Name, Target string }

// Bind is a folder of the Docker host, below the bind root.
type Bind struct {
	Source, Target string
	Create         bool
}

func (a *App) Container() string          { return Prefix + a.ID }
func (a *App) Volume(name string) string  { return Prefix + a.ID + "-" + name }
func (a *App) ImageRef(tag string) string { return a.Image + ":" + tag }

// BaseURL is where Core reaches the app's API.
func (a *App) BaseURL() string {
	host := a.Container()
	if a.HostNetwork {
		host = a.hostAddress
	}
	return fmt.Sprintf("http://%s:%d", host, a.Port)
}

// Options are the parts of Core's configuration the catalog depends on.
type Options struct {
	BindRoot    string // binds must lie below it, so an entry cannot hand out any host path
	HostAddress string // the Docker host as Core reaches it
}

type Catalog struct {
	apps map[string]*App
	list []*App
}

// Load reads all *.yaml files of a folder.
func Load(dir fs.FS, opt Options) (*Catalog, error) {
	files, err := fs.Glob(dir, "*.yaml")
	if err != nil {
		return nil, err
	}
	c := &Catalog{apps: map[string]*App{}}
	for _, file := range files {
		raw, err := fs.ReadFile(dir, file)
		if err != nil {
			return nil, err
		}
		app, err := parse(raw, opt)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if file != app.ID+".yaml" {
			return nil, fmt.Errorf("%s: Dateiname passt nicht zur id %s", file, app.ID)
		}
		c.apps[app.ID] = app
	}
	c.list = slices.SortedFunc(maps.Values(c.apps), func(a, b *App) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return c, nil
}

// All returns the apps sorted by name.
func (c *Catalog) All() []*App { return c.list }

// Find returns nil for an unknown app.
func (c *Catalog) Find(id string) *App { return c.apps[id] }

func (c *Catalog) Get(id string) (*App, error) {
	if a := c.apps[id]; a != nil {
		return a, nil
	}
	return nil, fmt.Errorf("App %s ist nicht im Katalog", id)
}

var (
	idPattern     = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)
	volumePattern = regexp.MustCompile(`^[a-z0-9-]{1,30}$`)
	envPattern    = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	portPattern   = regexp.MustCompile(`^\d{1,5}:\d{1,5}(/(tcp|udp))?$`)
	sysctlPattern = regexp.MustCompile(`^net\.[a-z0-9_.]+$`)
	pathPattern   = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+/?$`)
	dotsPattern   = regexp.MustCompile(`/\.{1,2}(/|$)`)
)

func parse(raw []byte, opt Options) (*App, error) {
	var y struct {
		ID, Name, Summary, Image, Tag string
		Port                          int
		Health                        string
		Protocol                      int
		NetworkMode                   string `yaml:"network_mode"`
		Volumes                       []Volume
		Binds                         []Bind
		Env                           map[string]string
		CapAdd                        []string `yaml:"cap_add"`
		Ports                         []string
		Sysctls                       map[string]string
		Icon                          string
		Module                        yaml.Node
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&y); err != nil {
		return nil, err
	}
	fail := func(format string, args ...any) (*App, error) { return nil, fmt.Errorf(format, args...) }
	or := func(v, def string) string {
		if v == "" {
			return def
		}
		return v
	}

	a := &App{
		ID: y.ID, Name: strings.TrimSpace(y.Name), Summary: strings.TrimSpace(y.Summary),
		Image: strings.TrimSpace(y.Image), Tag: or(y.Tag, "latest"), Port: y.Port,
		Health: or(y.Health, "/core/health"), Protocol: max(y.Protocol, 1), HostNetwork: y.NetworkMode == "host",
		Volumes: y.Volumes, Env: y.Env, CapAdd: y.CapAdd, Ports: y.Ports, Sysctls: y.Sysctls,
		Icon: or(y.Icon, "box"), Module: y.ID, hostAddress: opt.HostAddress,
	}
	if !y.Module.IsZero() { // "module:" without a value means no module
		if a.Module = y.Module.Value; y.Module.Tag == "!!null" {
			a.Module = ""
		}
	}
	if !idPattern.MatchString(a.ID) {
		return fail("id fehlt oder ist ungültig (a-z, 0-9, -; 2–31 Zeichen)")
	}
	if a.Name == "" {
		return fail("name fehlt")
	}
	if a.Image == "" {
		return fail("image fehlt")
	}
	if a.Port < 1 || a.Port > 65535 {
		return fail("port fehlt oder ist ungültig")
	}
	if y.NetworkMode != "" && y.NetworkMode != "bridge" && y.NetworkMode != "host" {
		return fail("network_mode muss bridge oder host sein")
	}
	if !strings.HasPrefix(a.Health, "/") {
		return fail("health muss mit / beginnen")
	}
	for i, v := range a.Volumes {
		if !volumePattern.MatchString(v.Name) || !strings.HasPrefix(v.Target, "/") {
			return fail("volumes[%d] braucht name (a-z, 0-9, -) und einen absoluten target-Pfad", i)
		}
	}
	for key := range a.Env {
		if !envPattern.MatchString(key) {
			return fail("env-Schlüssel %s ist ungültig", key)
		}
		if strings.HasPrefix(key, "PK95_CORE_") {
			return fail("env %s ist für Core reserviert", key)
		}
	}
	for _, p := range a.Ports {
		if !portPattern.MatchString(p) {
			return fail("ports-Eintrag %s ist ungültig (host:container[/tcp|udp])", p)
		}
	}
	for key := range a.Sysctls {
		if !sysctlPattern.MatchString(key) {
			return fail("sysctls: %s ist nicht erlaubt (nur net.*)", key)
		}
		if a.HostNetwork {
			return fail("sysctls gehen nicht mit network_mode host")
		}
	}
	root := strings.TrimRight(opt.BindRoot, "/") + "/"
	clean := func(p string) bool { return pathPattern.MatchString(p) && !dotsPattern.MatchString(p) }
	for i, b := range y.Binds {
		if !clean(b.Source) || !clean(b.Target) {
			return fail("binds[%d] braucht absolute source- und target-Pfade (ohne . und ..)", i)
		}
		b.Source, b.Target = strings.TrimRight(b.Source, "/"), strings.TrimRight(b.Target, "/")
		if !strings.HasPrefix(b.Source, root) {
			return fail("binds[%d]: source muss unter %s liegen", i, root)
		}
		a.Binds = append(a.Binds, b)
	}
	return a, nil
}
