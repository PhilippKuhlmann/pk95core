package apps

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/catalog"
	"pk95core/internal/config"
	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/laravel"
	"pk95core/internal/registry"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

// world stands in for everything outside of Core: Docker, the registry and the apps. Tests change its
// fields directly.
type world struct {
	t  *testing.T
	mu sync.Mutex

	containers        map[string]*box // by name
	volumes, networks map[string]bool
	images            map[string]*image // by reference
	stored            []docker.Stored   // what "docker images" lists
	pullError         string
	dockerDown        bool
	helperExit        int
	helperOutput      string
	runs              []helperRun
	onRun             func(script string) int // the exit code of a helper
	startError        string
	onLogs            func() // once, while the log of a container is read

	broken    string // image whose app never answers
	unhealthy bool
	slow      int    // so many health checks fail after a start
	version   string // of all apps; "" = the tag of their image
	otherID   string // the manifest names this app
	prepares  bool   // capability "backup"
	requests  []string
	tokens    []string

	tags     []string
	labels   map[string]string
	digest   string
	noAccess bool
}

type box struct {
	name     string
	spec     docker.M
	running  bool
	restarts int
	waking   int
	log      []string
}

type image struct {
	id      string
	digests []string
	labels  map[string]string
}

type helperRun struct {
	script string
	mounts []any
}

func (w *world) imageID(ref string) string {
	if i := w.images[ref]; i != nil && i.id != "" {
		return i.id
	}
	if strings.HasPrefix(ref, "sha256:") {
		return ref
	}
	return fmt.Sprintf("sha256:%x", md5.Sum([]byte(ref)))
}

func (w *world) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	body := docker.M{}
	if r.Body != nil {
		json.NewDecoder(r.Body).Decode(&body)
	}
	switch host := r.URL.Hostname(); {
	case host == "docker":
		return w.docker(r, body)
	case strings.HasPrefix(host, "pk95-"):
		return w.app(r, host)
	case host == "auth.example":
		return answer(200, docker.M{"token": "anonym"}), nil
	case host == "registry-1.docker.io" || host == "ghcr.io":
		return w.registry(r)
	}
	w.t.Errorf("unerwartete Anfrage an %s", r.URL)
	return nil, fmt.Errorf("kein Netz")
}

func answer(status int, body any) *http.Response {
	var raw []byte
	switch body := body.(type) {
	case nil:
	case []byte:
		raw = body
	case string:
		raw = []byte(body)
	default:
		raw, _ = json.Marshal(body)
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}
}

func (w *world) docker(r *http.Request, body docker.M) (*http.Response, error) {
	if w.dockerDown {
		return nil, fmt.Errorf("connection refused")
	}
	notFound := answer(404, docker.M{"message": "No such object"})
	path := strings.TrimPrefix(r.URL.Path, "/v1.44/")
	kind, rest, _ := strings.Cut(path, "/")
	q := r.URL.Query()
	switch kind {
	case "_ping":
		return answer(200, "OK"), nil
	case "images":
		if rest == "create" {
			if w.pullError != "" {
				return answer(200, `{"status":"Pulling"}`+"\n"+`{"errorDetail":{"message":"`+w.pullError+`"},"error":"`+w.pullError+`"}`), nil
			}
			if ref := q.Get("fromImage") + ":" + q.Get("tag"); w.images[ref] == nil {
				w.images[ref] = &image{}
			}
			return answer(200, `{"status":"Pulling"}`+"\n"+`{"status":"Downloaded newer image"}`), nil
		}
		if rest == "json" {
			return answer(200, w.stored), nil
		}
		if r.Method == http.MethodDelete {
			w.stored = slices.DeleteFunc(w.stored, func(i docker.Stored) bool { return i.ID == rest })
			for n := range w.stored {
				is := func(name string) bool { return name == rest }
				w.stored[n].RepoTags = slices.DeleteFunc(w.stored[n].RepoTags, is)
				w.stored[n].RepoDigests = slices.DeleteFunc(w.stored[n].RepoDigests, is)
			}
			return answer(200, []docker.M{}), nil
		}
		ref := strings.TrimSuffix(rest, "/json")
		i := w.images[ref]
		if i == nil {
			return notFound, nil
		}
		return answer(200, docker.M{"Id": w.imageID(ref), "RepoDigests": i.digests, "Config": docker.M{"Labels": i.labels}}), nil
	case "volumes", "networks":
		known := w.volumes
		if kind == "networks" {
			known = w.networks
		}
		switch {
		case rest == "create":
			known[body["Name"].(string)] = true
		case r.Method == http.MethodDelete:
			delete(known, rest)
		case !known[rest]:
			return notFound, nil
		}
		return answer(200, docker.M{}), nil
	case "containers":
		if rest == "json" { // all, or the helpers of Run
			list := []docker.M{}
			for name, c := range w.containers {
				if q.Get("filters") == "" {
					ref, _ := c.spec["Image"].(string)
					list = append(list, docker.M{"Id": "cid-" + name, "ImageID": w.imageID(ref)})
				} else if labels, _ := c.spec["Labels"].(docker.M); labels["pk95.run"] != nil {
					list = append(list, docker.M{"Id": "cid-" + name})
				}
			}
			return answer(200, list), nil
		}
		if rest == "create" {
			name := q.Get("name")
			if name == "" {
				name = fmt.Sprintf("helper-%d", len(w.runs))
			}
			if w.containers[name] != nil {
				return answer(409, docker.M{"message": "name in use"}), nil
			}
			w.containers[name] = &box{name: name, spec: body}
			return answer(201, docker.M{"Id": "cid-" + name}), nil
		}
		ref, action, _ := strings.Cut(rest, "/")
		c := w.containers[strings.TrimPrefix(ref, "cid-")]
		if c == nil {
			return notFound, nil
		}
		return w.container(r, c, action)
	}
	w.t.Errorf("unerwartete Anfrage an Docker: %s %s", r.Method, path)
	return answer(500, nil), nil
}

func (w *world) container(r *http.Request, c *box, action string) (*http.Response, error) {
	host, _ := c.spec["HostConfig"].(docker.M)
	switch {
	case r.Method == http.MethodDelete:
		delete(w.containers, c.name)
	case action == "start" || action == "restart":
		if w.startError != "" {
			return answer(500, docker.M{"message": w.startError}), nil
		}
		c.running, c.waking = true, w.slow
	case action == "stop":
		c.running = false
	case action == "json":
		ref, _ := c.spec["Image"].(string)
		return answer(200, docker.M{"Id": "cid-" + c.name, "Name": "/" + c.name, "Image": w.imageID(ref), "RestartCount": c.restarts,
			"State": docker.M{"Running": c.running, "ExitCode": 0}, "Config": docker.M{"Image": ref, "Labels": c.spec["Labels"]}}), nil
	case action == "wait":
		mounts, _ := host["Mounts"].([]any)
		script := c.spec["Cmd"].([]any)[2].(string)
		w.runs = append(w.runs, helperRun{script, mounts})
		// tar czf: the file appears in the folder of the host
		if m := regexp.MustCompile(`tar czf '/backups/([^']+)'`).FindStringSubmatch(script); m != nil && w.helperExit == 0 {
			if err := os.WriteFile(filepath.Join(mounts[1].(docker.M)["Source"].(string), m[1]), make([]byte, 2048), 0o640); err != nil {
				w.t.Error(err)
			}
		}
		exit := w.helperExit
		if f := w.onRun; f != nil {
			exit = f(script)
		}
		return answer(200, docker.M{"StatusCode": exit}), nil
	case action == "logs":
		if f := w.onLogs; f != nil {
			w.onLogs = nil
			w.mu.Unlock()
			f()
			w.mu.Lock()
		}
		lines := c.log
		if strings.HasPrefix(c.name, "helper-") {
			lines = []string{w.helperOutput}
		}
		var raw []byte
		for _, l := range lines {
			raw = append(raw, 1, 0, 0, 0)
			raw = binary.BigEndian.AppendUint32(raw, uint32(len(l)+1))
			raw = append(raw, l+"\n"...)
		}
		return answer(200, raw), nil
	}
	return answer(204, nil), nil
}

var tagged = regexp.MustCompile(`:v?(\d+\.\d+\.\d+)$`)

func (w *world) app(r *http.Request, host string) (*http.Response, error) {
	c := w.containers[host]
	if c == nil || !c.running {
		return nil, fmt.Errorf("no such host")
	}
	w.requests = append(w.requests, r.URL.Path)
	w.tokens = append(w.tokens, r.Header.Get("Authorization"))
	ref := c.spec["Image"].(string)
	switch r.URL.Path {
	case "/core/health":
		if w.unhealthy || ref == w.broken {
			return answer(503, docker.M{"ok": false}), nil
		}
		if c.waking > 0 {
			c.waking--
			return answer(503, docker.M{"ok": false}), nil
		}
		return answer(200, docker.M{"ok": true}), nil
	case "/core/backup/prepare":
		return answer(204, nil), nil
	case "/core/manifest":
		id := strings.TrimPrefix(host, "pk95-")
		m := docker.M{"id": id, "name": "App " + id, "version": w.version, "protocol": 1, "icon": "list",
			"menu": []docker.M{{"key": "items", "label": "Einträge", "icon": "list"}}, "capabilities": []string{"events"}, "events": []string{}}
		if w.otherID != "" {
			m["id"] = w.otherID
		}
		if w.prepares {
			m["capabilities"] = []string{"events", "backup"}
		}
		if t := tagged.FindStringSubmatch(ref); w.version == "" {
			if m["version"] = "0.0.1"; t != nil {
				m["version"] = t[1]
			}
		}
		return answer(200, m), nil
	}
	return answer(404, docker.M{"error": "not found"}), nil
}

func (w *world) registry(r *http.Request) (*http.Response, error) {
	if w.noAccess {
		return answer(403, nil), nil
	}
	if r.Header.Get("Authorization") == "" {
		res := answer(401, nil)
		res.Header.Set("WWW-Authenticate", `Bearer realm="https://auth.example/token",service="registry",scope="repository:x:pull"`)
		return res, nil
	}
	switch path := r.URL.Path; {
	case strings.HasSuffix(path, "/tags/list"):
		return answer(200, docker.M{"tags": w.tags}), nil
	case strings.HasSuffix(path, "/manifests/sha256:amd"):
		return answer(200, docker.M{"config": docker.M{"digest": "sha256:config"}}), nil
	case strings.Contains(path, "/manifests/"):
		res := answer(200, docker.M{"manifests": []docker.M{
			{"digest": "sha256:arm", "platform": docker.M{"os": "linux", "architecture": "arm64"}},
			{"digest": "sha256:amd", "platform": docker.M{"os": "linux", "architecture": "amd64"}}}})
		res.Header.Set("Docker-Content-Digest", w.digest)
		return res, nil
	case strings.HasSuffix(path, "/blobs/sha256:config"):
		return answer(200, docker.M{"config": docker.M{"Labels": w.labels}}), nil
	}
	w.t.Errorf("unerwartete Anfrage an die Registry: %s", r.URL)
	return answer(500, nil), nil
}

// ---- a Core around it ----------------------------------------------------------------------------

const demoYAML = `id: demo
name: Demo-App
image: example/demo
tag: 1.0.0
port: 8080
volumes:
  - name: data
    target: /data
env:
  LOG_LEVEL: info
`

type bench struct {
	*Service
	*world
	t   *testing.T
	ctx context.Context
	now time.Time
}

// setup returns a Core with the app "demo". Tasks run at once, inside the call that adds them.
func setup(t *testing.T, change ...func(files fstest.MapFS, cfg *config.Config)) *bench {
	t.Helper()
	w := &world{t: t, containers: map[string]*box{}, volumes: map[string]bool{}, networks: map[string]bool{}, images: map[string]*image{},
		version: "1.2.0", tags: []string{"1.0.0", "1.0.3", "1.1.0", "2.0.0", "latest", "sha-abc"}, digest: "sha256:remote"}
	files := fstest.MapFS{"demo.yaml": {Data: []byte(demoYAML)}}
	crypt, err := laravel.NewCrypt(laravel.NewAppKey())
	if err != nil {
		t.Fatal(err)
	}
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Version: "1.14.0", DataDir: t.TempDir(), BindRoot: "/srv/pk95", Network: "pk95", Location: zone,
		CoreURL: "http://pk95core:8080", HostCoreURL: "http://127.0.0.1:8080", HostAddress: "host.docker.internal",
		CoreContainer: "pk95core", UpdaterImage: "docker:28-cli", HelperImage: "alpine:3.21",
		HealthTimeout: 20 * time.Millisecond, PollInterval: time.Millisecond, AppTimeout: time.Second}
	for _, f := range change {
		f(files, cfg)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite"), crypt, map[string]any{
		"app_update_policy": "notify", "core_update_policy": "notify", "maintenance_time": "03:30", "maintenance_last_run": "",
		"backup_keep": 7, "proxy_certs_gid": 2001, "file_default_ip": "", "time_default_ip": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	b := &bench{world: w, t: t, ctx: t.Context(), now: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)}
	st.SetClock(func() time.Time { return b.now })
	q := tasks.New(st)
	q.Direct = true
	b.Service = New(Options{Config: cfg, Store: st, Catalog: load(t, files, cfg), Events: events.New(st), Tasks: q,
		Modules: map[string]Module{"demo": {"1.0", "2.0"}},
		Docker:  docker.New("/var/run/docker.sock", "v1.44", time.Minute, w), Registry: registry.New(w), Transport: w})
	b.hostname = "entwicklung"
	return b
}

func load(t *testing.T, files fs.FS, cfg *config.Config) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load(files, catalog.Options{BindRoot: cfg.BindRoot, HostAddress: cfg.HostAddress})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (b *bench) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

// activate installs an app and returns it as it is afterwards.
func (b *bench) activate(id string) *App {
	b.t.Helper()
	if _, err := b.Activate(b.ctx, id, ""); err != nil {
		b.t.Fatal(err)
	}
	return b.app1(id)
}

func (b *bench) app1(id string) *App {
	b.t.Helper()
	a, err := b.App(b.ctx, id)
	b.must(err)
	return a
}

// put stores an app without a container.
func (b *bench) put(a App) *App {
	b.t.Helper()
	token, err := b.store.Crypt.Encrypt("geheim")
	b.must(err)
	if a.Manifest == nil {
		a.Manifest = &Manifest{ID: a.AppID, Name: "App " + a.AppID, Version: a.Version, Protocol: 1}
	}
	_, err = b.store.DB.Exec(`INSERT INTO installed_apps (app_id, status, tag, token, manifest, version, available_version, update_policy)
		VALUES (?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), ?)`, a.AppID, a.Status, a.Tag, token, jsonOrNull(a.Manifest), a.Version, a.Available, a.Policy)
	b.must(err)
	return b.app1(a.AppID)
}

func (b *bench) exec(query string, args ...any) {
	b.t.Helper()
	_, err := b.store.DB.Exec(query, args...)
	b.must(err)
}

func (b *bench) setting(key string, v any) {
	b.t.Helper()
	b.must(b.store.PutSetting(b.ctx, key, v))
}

// event returns the only event of a type.
func (b *bench) event(kind string) events.Event {
	b.t.Helper()
	list, err := b.events.Find(b.ctx, `WHERE type = ?`, kind)
	b.must(err)
	if len(list) != 1 {
		b.t.Fatalf("%d Ereignisse %s statt eines", len(list), kind)
	}
	return list[0]
}

func (b *bench) eventCount(kind string) int {
	b.t.Helper()
	list, err := b.events.Find(b.ctx, `WHERE type = ?`, kind)
	b.must(err)
	return len(list)
}

func (b *bench) logged(part string) bool {
	b.t.Helper()
	lines, err := b.Log(b.ctx, "demo", 1000)
	b.must(err)
	return slices.ContainsFunc(lines, func(l LogLine) bool { return strings.Contains(l.Message, part) })
}

func (b *bench) env(name string) []string {
	b.t.Helper()
	var out []string
	for _, v := range b.containers[name].spec["Env"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %v statt %v", what, got, want)
	}
}

func contains(t *testing.T, got, part string) {
	t.Helper()
	if !strings.Contains(got, part) {
		t.Errorf("%q enthält nicht %q", got, part)
	}
}
