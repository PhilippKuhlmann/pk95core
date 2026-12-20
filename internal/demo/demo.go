// Package demo is Core with sample data (PK95_DEMO=1): no Docker, no apps. Every request Core would send
// is answered here instead of leaving the machine. Everything is made up: Muster GmbH, 192.168.10.x.
package demo

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"pk95core/internal/catalog"
	"pk95core/internal/readonly"
)

// M and L are JSON objects and lists.
type (
	M = map[string]any
	L = []any
)

// samples are the apps of the demo in the order of their installation.
var samples = []struct {
	id  string
	new func() sample
}{
	{"proxy", func() sample { return proxy{} }},
	{"dns", func() sample { return dns{} }},
	{"dyndns", func() sample { return dyndns{} }},
	{"ad", func() sample { return ad{} }},
	{"file", func() sample { return file{} }},
	{"uptime", func() sample { return uptime{} }},
	{"proxapps", func() sample { return proxapps{} }},
	{"time", func() sample { return timeserver{} }},
}

// Backend is the network of Core in the demo.
type Backend struct {
	Now func() time.Time

	apps  map[string]*app   // id → app
	hosts map[string]string // "host:port" → id
}

// New returns a backend for the apps of the catalog.
func New(list *catalog.Catalog) *Backend {
	b := &Backend{Now: time.Now, apps: map[string]*app{}, hosts: map[string]string{}}
	for _, s := range samples {
		def := list.Find(s.id)
		if def == nil {
			continue
		}
		b.apps[s.id] = &app{sample: s.new(), put: M{}, deleted: map[string]bool{}, created: map[string][]M{}}
		if u, err := url.Parse(def.BaseURL()); err == nil {
			b.hosts[u.Host] = s.id
		}
	}
	return b
}

// These writes only show a made-up result, so visitors may try them.
var harmless = regexp.MustCompile(`^/api/((sources|upstreams|monitors|settings/fritzbox|accounts/\d+)/test|ip/detect|apps/[\w-]+/form|profiles/preview|connections/fingerprint)$`)

// RoundTrip answers a request to Docker or an app. Registries, notification services and everything else
// outside do not exist in the demo.
func (b *Backend) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	write := r.Method != http.MethodGet && r.Method != http.MethodHead
	if write && readonly.On(r.Context()) && !(r.Method == http.MethodPost && harmless.MatchString(r.URL.Path)) {
		text := readonly.Err.Error()
		return response(r, http.StatusForbidden, M{"error": text, "message": text}), nil
	}
	if r.URL.Host == "docker" {
		return b.docker(r), nil
	}
	a := b.apps[b.hosts[r.URL.Host]]
	if a == nil {
		return response(r, http.StatusNotFound, M{"error": "Im Demo-Modus nicht verfügbar."}), nil
	}
	q := &Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Now: b.Now().UTC(), app: a}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&q.Body) // an unreadable body counts as an empty one
	}
	status, body := a.answer(q)
	return response(r, status, body), nil
}

// response is an answer with a body: text as it is, anything else as JSON, nothing for nil.
func response(r *http.Request, status int, body any) *http.Response {
	text, kind := "", ""
	switch v := body.(type) {
	case nil:
	case string:
		text, kind = v, "text/plain; charset=utf-8"
	case File:
		text, kind = string(v.Content), v.Type
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			panic(err) // the sample data is at fault
		}
		text, kind = string(raw), "application/json"
	}
	h := http.Header{}
	if kind != "" {
		h.Set("Content-Type", kind)
	}
	return &http.Response{
		Status: http.StatusText(status), StatusCode: status, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: h, Body: io.NopCloser(strings.NewReader(text)), ContentLength: int64(len(text)), Request: r,
	}
}
