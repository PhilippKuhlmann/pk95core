package web

import (
	"cmp"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"pk95core/internal/apps"
	"pk95core/internal/events"
)

// The API for the apps (docs/app-protocol.md, section 4). An app signs in with the token Core gave its
// container; the token decides which app it is.

func (s *Server) api(h func(w http.ResponseWriter, r *http.Request, a *apps.App)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		a, err := s.Apps.ByToken(r.Context(), token)
		if err != nil {
			s.apiFailed(w, r, err)
			return
		}
		if a == nil {
			reply(w, http.StatusUnauthorized, map[string]any{"error": "Ungültiger Service-Token"})
			return
		}
		h(w, r, a)
	}
}

func (s *Server) apiFailed(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("Anfrage einer App fehlgeschlagen", "path", r.URL.Path, "err", err)
	reply(w, http.StatusInternalServerError, map[string]any{"error": "Interner Fehler in PK95 Core"})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(body)
}

// receiveEvent is POST /api/v1/events: an app reports that something happened.
func (s *Server) receiveEvent(w http.ResponseWriter, r *http.Request, a *apps.App) {
	if now := s.now(); s.reports.blocked(now, a.AppID) {
		reply(w, http.StatusTooManyRequests, map[string]any{"error": "Zu viele Ereignisse"})
		return
	} else {
		s.reports.hit(now, a.AppID)
	}
	var input map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		input = nil // the fields below say what is missing
	}
	e, problems := readEvent(input, s.now())
	if len(problems) > 0 {
		reply(w, http.StatusUnprocessableEntity, map[string]any{"error": "Ungültiges Ereignis", "fields": problems})
		return
	}
	e.App = a.AppID
	id, err := s.Events.Add(r.Context(), e)
	if err == nil {
		err = s.Automation.React(r.Context(), e)
	}
	if err != nil {
		s.apiFailed(w, r, err)
		return
	}
	reply(w, http.StatusAccepted, map[string]any{"id": id})
}

var eventType = regexp.MustCompile(`^[a-z0-9_.-]+$`)

func readEvent(input map[string]any, now time.Time) (events.Event, map[string]string) {
	problems := map[string]string{}
	text := func(key string, max int, required bool) string {
		v, isText := input[key].(string)
		v = strings.TrimSpace(v)
		switch {
		case !isText && input[key] != nil:
			problems[key] = "Muss ein Text sein."
		case v == "" && required:
			problems[key] = "Fehlt."
		case utf8.RuneCountInString(v) > max:
			problems[key] = "Höchstens " + strconv.Itoa(max) + " Zeichen."
		}
		return v
	}
	e := events.Event{Type: text("type", 100, true), Severity: text("severity", 20, true), Title: text("title", 255, true),
		Body: text("body", 5000, false), Occurred: now}
	if problems["type"] == "" && !eventType.MatchString(e.Type) {
		problems["type"] = "Nur a-z, 0-9, Punkt, Unterstrich und Bindestrich."
	}
	if problems["severity"] == "" && e.Severity != events.Info && e.Severity != events.Warning && e.Severity != events.Critical {
		problems["severity"] = "Erlaubt sind info, warning und critical."
	}
	switch data := input["data"].(type) {
	case nil:
	case map[string]any:
		e.Data = data
	case []any:
		e.Data = map[string]any{}
		for i, v := range data {
			e.Data[strconv.Itoa(i)] = v
		}
	default:
		problems["data"] = "Muss ein Objekt sein."
	}
	if at := text("occurred_at", 100, false); at != "" {
		occurred, ok := parseTime(at)
		if !ok {
			problems["occurred_at"] = "Keine gültige Zeitangabe."
		} else if occurred.Before(now) { // an app whose clock is ahead must not put events into the future
			e.Occurred = occurred
		}
	}
	return e, problems
}

// parseTime reads the usual ways to write a time; without a zone it is UTC.
func parseTime(v string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05", time.DateOnly} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// appContext is GET /api/v1/context: the settings of Core an app needs. PK95 ProxApps builds the domain
// of a deployment from the base domain.
func (s *Server) appContext(w http.ResponseWriter, r *http.Request, _ *apps.App) {
	ctx := r.Context()
	base := ""
	err := s.store.Setting(ctx, "automation_base_domain", &base)
	linked := func(id string) bool {
		on := false
		running, failed := s.Apps.Find(ctx, `WHERE app_id = ? AND status = ?`, id, apps.Running)
		err = cmp.Or(err, failed, s.store.Setting(ctx, "automation_"+id, &on))
		return on && len(running) > 0
	}
	proxy, uptime := linked("proxy"), linked("uptime")
	if err != nil {
		s.apiFailed(w, r, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"base_domain": base, "proxy": proxy, "uptime": uptime})
}
