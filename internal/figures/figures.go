// Package figures reads what the apps report about the last 24 hours, for the dashboard.
package figures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/events"
	"pk95core/internal/store"
	"pk95core/internal/version"
)

// keep is how long an answer counts: the tiles and the list of problems share it.
const keep = 45 * time.Second

// Figures of one app. Exactly one of the pointers is set; none of them and no Error means that Core has
// no figures for this app: nothing to show, and nothing wrong.
type Figures struct {
	Error    string // why there are none
	Warnings []Warning

	DNS      *DNS
	Proxy    *Proxy
	Uptime   *Uptime
	ProxApps *ProxApps
	AD       *AD
	File     *File
	DynDNS   *DynDNS
	Time     *Time
}

// Warning belongs into "Probleme & Warnungen"; Page is the page of the app that helps.
type Warning struct {
	Text, Page string
	Bad        bool
}

// Service reads the figures.
type Service struct {
	apps   *apps.Service
	store  *store.Store
	events *events.Log
	now    func() time.Time

	mu    sync.Mutex
	known map[string]*entry
}

type entry struct {
	sync.Mutex // held while the app is asked, so it is asked once
	key        string
	at         time.Time
	figures    *Figures
}

func New(a *apps.Service, st *store.Store, log *events.Log, now func() time.Time) *Service {
	return &Service{apps: a, store: st, events: log, now: now, known: map[string]*entry{}}
}

type reader func(*Service, context.Context, *source) (*Figures, error)

var readers = map[string]reader{
	"dns": (*Service).dns, "proxy": (*Service).proxy, "uptime": (*Service).uptime, "proxapps": (*Service).proxapps,
	"ad": (*Service).ad, "file": (*Service).file, "dyndns": (*Service).dyndns, "time": (*Service).time,
}

// For returns the figures of an app. A failing app only has an Error, for its own tile.
func (s *Service) For(ctx context.Context, a *apps.App) *Figures {
	if a.Status != apps.Running {
		return &Figures{Error: "Die App läuft gerade nicht."}
	}
	read := readers[a.AppID]
	if read == nil {
		return &Figures{}
	}
	hidden, err := HiddenClients(ctx, s.store, a)
	if err != nil {
		slog.Error("Einstellung nicht lesbar", "err", err)
	}
	key := strings.Join(append([]string{a.Version}, hidden...), "\n")

	s.mu.Lock()
	e := s.known[a.AppID]
	if e == nil {
		e = &entry{}
		s.known[a.AppID] = e
	}
	s.mu.Unlock()
	e.Lock()
	defer e.Unlock()
	if e.figures != nil && e.key == key && s.now().Sub(e.at) < keep {
		return e.figures
	}

	client, err := s.apps.Client(a)
	var f *Figures
	if err == nil {
		f, err = read(s, ctx, &source{client: client, hidden: hidden})
	}
	if err != nil {
		f = &Figures{Error: err.Error()}
		if ctx.Err() != nil {
			return f // the browser is gone, this says nothing about the app
		}
	}
	e.key, e.at, e.figures = key, s.now(), f
	return f
}

// HiddenClients are left out on Proxy → Zugriffe and so in all figures of the Proxy too. An older Proxy does
// not know the filter and would count everything.
func HiddenClients(ctx context.Context, st *store.Store, a *apps.App) ([]string, error) {
	if a.AppID != "proxy" || a.Version == "" || version.Compare(a.Version, "1.3.0") < 0 {
		return nil, nil
	}
	var all []string
	_, err := st.State(ctx, "proxy_log_hidden_clients", &all)
	return slices.DeleteFunc(all, func(c string) bool { return c == "" }), err
}

// source is the app a reader asks.
type source struct {
	client *apps.Client
	hidden []string
}

var errUnreadable = errors.New("Die Antwort der App war nicht lesbar.")

// get reads an answer the figures need.
func get[T any](ctx context.Context, src *source, path string, query url.Values) (T, error) {
	return decode[T](src.client.Get(ctx, path, query))
}

func decode[T any](res *apps.Response, err error) (T, error) {
	var out T
	if err != nil {
		return out, err
	}
	if !res.OK() {
		var refused struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(res.Body, &refused) == nil && refused.Error != "" {
			return out, errors.New(refused.Error)
		}
		return out, fmt.Errorf("Die App antwortet mit HTTP %d.", res.Status)
	}
	if err := json.Unmarshal(res.Body, &out); err != nil {
		slog.Warn("Antwort der App nicht lesbar", "err", err)
		return out, errUnreadable
	}
	return out, nil
}

// bonus reads an answer the figures can do without: nil when it fails. That an older app does not know
// the question is normal.
func bonus[T any](ctx context.Context, src *source, path string, query url.Values) *T {
	res, err := src.client.Get(ctx, path, query)
	if err != nil && ctx.Err() == nil {
		slog.Warn("Teil der Zahlen fehlt", "path", path, "err", err)
	}
	out, err := decode[T](res, err)
	if err != nil {
		return nil
	}
	return &out
}
