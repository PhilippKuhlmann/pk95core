package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"pk95core/internal/readonly"
)

// The demo is read-only: its visitors share one account, so nobody may change what the next one sees.
// Package readonly marks their requests, and these places refuse to store anything for them: the routes
// and actions below, store.PutSetting, and demo.Backend for what would go to the apps or Docker.

// openActions are the actions of Core's own pages that store nothing; all others are locked.
var openActions = map[string][]string{
	"apps":          {"poll"},
	"app":           {"poll", "toggleLogs"},
	"automation":    {"loadLanIp"},
	"events":        {"more"},
	"notifications": {"create", "edit", "cancel"},
}

// lockedActions are the actions on the pages of the apps that store something in Core itself.
var lockedActions = map[string][]string{
	"proxy.certificates":  {"addKey", "removeKey"},
	"time.client-setup":   {"syncDns", "adoptDns"},
	"uptime.status-pages": {"savePublicUrl", "setupPublic"},
}

func lockedAction(component, action string) bool {
	if strings.Contains(component, ".") {
		return slices.Contains(lockedActions[component], action)
	}
	return !slices.Contains(openActions[component], action)
}

// lockedRoute says whether a visitor of the demo may not send this request: everything that could store
// something except signing in and out and the actions of the pages, which are checked one by one.
func (s *Server) lockedRoute(r *http.Request, safe bool) bool {
	if !readonly.On(r.Context()) {
		return false
	}
	if safe {
		return r.URL.Path == "/user/passkeys/options" // it only starts adding a passkey
	}
	return !slices.Contains([]string{"/login", "/logout", s.live.Prefix + "/update"}, r.URL.Path)
}

// refuse says so: scripts get a reason, forms go back to their page with a message.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request) {
	text := readonly.Err.Error()
	if r.Header.Get("X-Requested-With") != "" || strings.Contains(r.Header.Get("Accept"), "json") || r.Method == http.MethodGet {
		reply(w, http.StatusForbidden, map[string]any{"error": text})
		return
	}
	to := "/"
	if from, err := url.Parse(r.Referer()); err == nil && from.Host == r.Host && strings.HasPrefix(from.Path, "/") && !strings.HasPrefix(from.Path, "//") {
		to = from.RequestURI()
	}
	s.put(r, "error", text)
	http.Redirect(w, r, to, http.StatusFound)
}
