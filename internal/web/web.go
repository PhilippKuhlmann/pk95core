// Package web answers the browser: sign-in, Core's own pages and the files they need.
package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/apps"
	"pk95core/internal/automation"
	"pk95core/internal/certsync"
	"pk95core/internal/config"
	"pk95core/internal/events"
	"pk95core/internal/figures"
	"pk95core/internal/laravel"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/modules/directory"
	"pk95core/internal/modules/dnsserver"
	"pk95core/internal/modules/dyndns"
	"pk95core/internal/modules/fileserver"
	"pk95core/internal/modules/proxapps"
	"pk95core/internal/modules/timeserver"
	"pk95core/internal/modules/uptime"
	"pk95core/internal/modules/webproxy"
	"pk95core/internal/notify"
	"pk95core/internal/passkeys"
	"pk95core/internal/readonly"
	"pk95core/internal/store"
	"pk95core/internal/ui"
)

const sessionCookie = "pk95core"

type Server struct {
	cfg    *config.Config
	store  *store.Store
	live   *live.Engine
	env    *ui.Env
	public fs.FS
	logins *limiter
	now    func() time.Time

	Services
	figures  *figures.Service
	passkeys *passkeys.Service
	reports  *limiter // events per app
	asks     *limiter // passkey requests per client

	modules *modules.Host // the pages of the apps
}

// Services are what the pages and the API work with.
type Services struct {
	Apps       *apps.Service
	Events     *events.Log
	Notify     *notify.Service
	Automation *automation.Service
	Certsync   *certsync.Service
}

// New puts the server together. public is the folder with the built files, images and fonts.
func New(cfg *config.Config, st *store.Store, public fs.FS, services Services) (*Server, error) {
	env, err := ui.NewEnv(public)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, store: st, env: env, public: public, now: time.Now, logins: newLimiter(8, 10*time.Minute),
		Services: services, reports: newLimiter(120, time.Minute), asks: newLimiter(30, time.Minute)}
	s.passkeys = passkeys.New(st, cfg.AppURL, cfg.AppKey, func() time.Time { return s.now() })
	s.live = live.New(st.Crypt.Derive("live"))
	// The address 1.x had: a page still open after an update, or after going back, is asked to reload (419).
	address := sha256.Sum256([]byte(cfg.AppKey + "livewire-endpoint"))
	s.live.Prefix = "/livewire-" + hex.EncodeToString(address[:4])
	s.live.CheckToken = func(r *http.Request, token string) bool { return validToken(r, token) }
	s.live.Locked = lockedAction
	env.LivePrefix, env.Version, env.Demo = s.live.Prefix, cfg.VersionLabel(), cfg.Demo
	env.LiveScript = s.live.Prefix + "/livewire.min.js?id=" + live.ScriptVersion
	env.IconOf = s.iconOf
	if s.Apps != nil {
		s.figures = figures.New(s.Apps, st, s.Events, func() time.Time { return s.now() })
		s.registerDashboard()
	}
	s.modules = &modules.Host{Live: s.live, Env: env, Store: st, Apps: s.Apps, Automation: s.Automation, Certsync: s.Certsync, Now: func() time.Time { return s.now() }, Secure: s.secure,
		Later: func(r *http.Request, text string) { s.put(r, "success", text) },
		Pages: map[string]map[string]string{}, Subs: map[string]map[string]modules.Sub{}}
	uptime.Register(s.modules)
	timeserver.Register(s.modules)
	dyndns.Register(s.modules)
	fileserver.Register(s.modules)
	directory.Register(s.modules)
	webproxy.Register(s.modules)
	proxapps.Register(s.modules)
	dnsserver.Register(s.modules)
	s.registerSettings()
	s.registerProfile()
	s.registerEvents()
	s.registerNotifications()
	s.registerAutomation()
	s.registerMenu()
	s.registerApps()
	s.registerUpdates()
	return s, nil
}

// Handler is the whole web interface.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /up", s.up)
	files := http.FileServerFS(s.public)
	for _, dir := range []string{"/build/", "/fonts/", "/img/", "/modules/", "/favicon.ico", "/robots.txt"} {
		mux.Handle("GET "+dir, static(files))
	}
	mux.HandleFunc("GET "+s.live.Prefix+"/livewire.min.js", live.ServeScript)

	if s.Apps != nil {
		mux.HandleFunc("POST /api/v1/events", s.api(s.receiveEvent))
		mux.HandleFunc("GET /api/v1/context", s.api(s.appContext))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusNotFound, map[string]any{"error": "Nicht gefunden"})
	})

	page := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.session(h)) }
	member := func(pattern string, h http.HandlerFunc) { page(pattern, s.signedIn(h)) }

	page("GET /setup", s.showSetup)
	page("POST /setup", s.setup)
	page("GET /login", s.showLogin)
	page("POST /login", s.login)
	page("POST /logout/idle", s.idleLogout)
	member("POST /activity", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	member("POST /logout", s.logout)
	member("POST "+s.live.Prefix+"/update", s.live.ServeHTTP)

	member("GET /profile", s.showProfile)
	member("POST /profile", s.changePassword)
	member("POST /profile/confirm", s.confirmPassword)
	page("GET /passkeys/login/options", s.limited(s.passkeyLoginOptions))
	page("POST /passkeys/login", s.limited(s.passkeyLogin))
	member("GET /user/passkeys/options", s.confirmed(s.limited(s.passkeyOptions)))
	member("POST /user/passkeys", s.confirmed(s.limited(s.addPasskey)))
	member("DELETE /user/passkeys/{id}", s.confirmed(s.removePasskey))

	member("GET /settings", s.component("settings", "Einstellungen", "settings", nil))
	if s.Apps != nil {
		member("GET /{$}", s.component("dashboard", "Dashboard", "dashboard", nil))
		member("GET /events", s.component("events", "Ereignisse", "events", nil))
		member("GET /notifications", s.component("notifications", "Benachrichtigungen", "notifications", nil))
		member("GET /automation", s.component("automation", "Automatik", "automation", nil))
		member("GET /settings/updates", s.component("updates", "Updates", "updates", nil))
		member("GET /apps", s.component("apps", "Apps", "apps", nil))
		member("GET /apps/{app}", s.showApp)
		member("GET /apps/{app}/{page}", s.showAppPage)
		member("GET /apps/{app}/icon/{icon}", s.remoteIcon)
	}

	page("/", s.signedIn(func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, http.StatusNotFound, "") }))
	return s.recovered(headers(mux))
}

// id writes the number of a record for an attribute or a call.
func id(n int64) string { return strconv.FormatInt(n, 10) }

// notFound answers with 404 when a record does not exist (any more).
func notFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return live.Status(http.StatusNotFound, "Nicht gefunden.")
	}
	return err
}

func (s *Server) up(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DB.PingContext(r.Context()); err != nil {
		http.Error(w, "Datenbank nicht erreichbar", http.StatusInternalServerError)
		return
	}
	w.Write([]byte("ok\n"))
}

// static serves files; those in build/ carry their hash in the name and never change. Folders are not listed.
func static(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		age := "public, max-age=3600"
		if strings.HasPrefix(r.URL.Path, "/build/assets/") {
			age = "public, max-age=31536000, immutable"
		}
		w.Header().Set("Cache-Control", age)
		files.ServeHTTP(w, r)
	})
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recovered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("Unerwarteter Fehler", "path", r.URL.Path, "err", v)
				s.fail(w, r, http.StatusInternalServerError, "")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---- session -----------------------------------------------------------------------------------

// visit is what is known about the browser of a request.
type visit struct {
	session    *store.Session
	user       *store.User // nil = not signed in
	remembered bool        // valid "Angemeldet bleiben" cookie
}

type visitKey struct{}

func visitOf(r *http.Request) *visit {
	v, _ := r.Context().Value(visitKey{}).(*visit)
	return v
}

func validToken(r *http.Request, token string) bool {
	v := visitOf(r)
	return v != nil && token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(v.session.CSRF)) == 1
}

// Requests the pages make by themselves do not count as use.
func (s *Server) background(r *http.Request) bool {
	return r.Header.Get("X-Livewire") != "" || r.URL.Path == "/logout/idle" || strings.HasPrefix(r.URL.Path, "/apps/") && strings.Contains(r.URL.Path, "/icons/")
}

// session finds or starts the session, ends an unused one and checks the token of forms.
func (s *Server) session(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if s.cfg.Demo && !s.cfg.DemoWritable {
			ctx = readonly.Mark(ctx)
		}
		v, err := s.visit(w, r)
		if err != nil {
			slog.Error("Sitzung nicht lesbar", "err", err)
			s.fail(w, r, http.StatusInternalServerError, "")
			return
		}
		if v.user != nil {
			minutes, err := s.idleMinutes(ctx, v)
			if err != nil {
				slog.Error("Einstellung nicht lesbar", "err", err)
				s.fail(w, r, http.StatusInternalServerError, "")
				return
			}
			if minutes > 0 && s.now().Sub(v.session.LastUse) >= time.Duration(minutes)*time.Minute {
				if v, err = s.endIdle(w, r, v); err != nil {
					s.fail(w, r, http.StatusInternalServerError, "")
					return
				}
			}
		}
		used := v.user != nil && !s.background(r)
		// a poll renews the session at most once a minute, that is often enough
		if used || s.now().Add(s.cfg.SessionLifetime).Sub(v.session.Expires) > time.Minute {
			if err := s.store.Touch(ctx, v.session, used, s.cfg.SessionLifetime); err != nil {
				slog.Error("Sitzung nicht verlängert", "err", err)
			}
		}
		r = r.WithContext(store.WithUser(context.WithValue(ctx, visitKey{}, v), v.user))
		w.Header().Set("Cache-Control", "no-store")

		safe := r.Method == http.MethodGet || r.Method == http.MethodHead
		if !safe && !strings.HasPrefix(r.URL.Path, s.live.Prefix+"/") { // the live engine checks its own
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			token := r.Header.Get("X-CSRF-TOKEN")
			if token == "" {
				token = r.PostFormValue("_token")
			}
			if !validToken(r, token) {
				s.fail(w, r, 419, "Die Seite war zu lange offen. Bitte lade sie neu und versuche es noch einmal.")
				return
			}
		}
		if s.lockedRoute(r, safe) {
			s.refuse(w, r)
			return
		}
		next(w, r)
	})
}

func (s *Server) visit(w http.ResponseWriter, r *http.Request) (*visit, error) {
	ctx := r.Context()
	v := &visit{}
	if c, err := r.Cookie(sessionCookie); err == nil {
		sess, err := s.store.Session(ctx, c.Value)
		switch {
		case err == nil:
			v.session = sess
			s.setSessionCookie(w, r, c.Value)
		case !errors.Is(err, store.ErrNotFound):
			return nil, err
		}
	}
	var remembered *store.User
	if c, err := r.Cookie(laravel.RememberCookie); err == nil {
		if rec, ok := s.store.Crypt.ReadRecaller(cookieValue(c.Value)); ok {
			u, err := s.store.User(ctx, rec.UserID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			if err == nil && s.store.Crypt.Matches(rec, u.RememberToken, u.PasswordHash) {
				remembered = u
			}
		}
	}
	if v.session != nil && v.session.UserID != 0 {
		u, err := s.store.User(ctx, v.session.UserID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		v.user = u
	}
	if v.user == nil && remembered != nil {
		if err := s.start(w, r, v, remembered); err != nil {
			return nil, err
		}
	}
	v.remembered = v.user != nil && remembered != nil && remembered.ID == v.user.ID
	if v.session == nil {
		if err := s.start(w, r, v, nil); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// cookieValue undoes Laravel's URL encoding of cookies ("%3D" at the end).
func cookieValue(v string) string {
	if plain, err := url.PathUnescape(v); err == nil {
		return plain
	}
	return v
}

// start begins a new session, for a user or (nil) a guest. The old one ends: an id known before the
// sign-in must not become a signed-in one.
func (s *Server) start(w http.ResponseWriter, r *http.Request, v *visit, u *store.User) error {
	ctx := r.Context()
	if v.session != nil {
		if err := s.store.EndSession(ctx, v.session); err != nil {
			return err
		}
	}
	var id int64
	if u != nil {
		id = u.ID
	}
	sess, cookie, err := s.store.NewSession(ctx, id, s.cfg.SessionLifetime)
	if err != nil {
		return err
	}
	v.session, v.user = sess, u
	s.setSessionCookie(w, r, cookie)
	return nil
}

func (s *Server) secure(r *http.Request) bool {
	if s.cfg.SecureCookies || r.TLS != nil {
		return true
	}
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && s.cfg.TrustedProxies.Trust(remote.Addr()) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, value string) {
	w.Header().Del("Set-Cookie") // only the latest session counts
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: int(s.cfg.SessionLifetime.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secure(r),
	})
}

func (s *Server) clientIP(r *http.Request) string {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return s.cfg.TrustedProxies.Client(remote.Addr(), r.Header.Values("X-Forwarded-For")).String()
}

// put keeps a value for the next request of this browser, take reads and removes it.
func (s *Server) put(r *http.Request, key string, value any) {
	v := visitOf(r)
	raw, err := json.Marshal(value)
	if err == nil {
		v.session.Data[key] = raw
		err = s.store.PutSessionData(r.Context(), v.session)
	}
	if err != nil {
		slog.Error("Sitzung nicht gespeichert", "err", err)
	}
}

func (s *Server) take(r *http.Request, key string, dst any) bool {
	v := visitOf(r)
	raw, ok := v.session.Data[key]
	if !ok {
		return false
	}
	delete(v.session.Data, key)
	if err := s.store.PutSessionData(r.Context(), v.session); err != nil {
		slog.Error("Sitzung nicht gespeichert", "err", err)
	}
	return json.Unmarshal(raw, dst) == nil
}

// signedIn lets only signed-in users through; others sign in first and come back.
func (s *Server) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if visitOf(r).user != nil {
			next(w, r)
			return
		}
		if r.Header.Get("X-Livewire") != "" { // what the page knows is no longer valid: it reloads
			w.WriteHeader(419)
			return
		}
		if wantsJSON(r) {
			s.fail(w, r, http.StatusUnauthorized, "Nicht angemeldet.")
			return
		}
		has, err := s.store.HasUsers(r.Context())
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, "")
			return
		}
		if !has {
			http.Redirect(w, r, "/setup", http.StatusFound)
			return
		}
		if r.Method == http.MethodGet {
			s.put(r, "intended", r.URL.RequestURI())
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	}
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json") || strings.HasPrefix(r.URL.Path, "/api/")
}

// ---- pages -------------------------------------------------------------------------------------

func (s *Server) page(r *http.Request, title, active string) ui.Page {
	p := ui.Page{Env: s.env, Title: title, Active: active}
	v := visitOf(r)
	if v == nil {
		return p
	}
	p.CSRF = v.session.CSRF
	if v.user != nil {
		p.User = v.user.Username
		p.IdleMinutes, _ = s.idleMinutes(r.Context(), v)
		s.take(r, "error", &p.Error)
		s.take(r, "success", &p.Success)
		if s.Apps != nil {
			p.Menu = s.sidebar(r)
		}
	}
	return p
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	var b strings.Builder
	if err := c.Render(r.Context(), &b); err != nil {
		slog.Error("Seite nicht darstellbar", "path", r.URL.Path, "err", err)
		http.Error(w, "Die Seite lässt sich gerade nicht anzeigen.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte(b.String()))
}

// component is a page that consists of one live component.
func (s *Server) component(name, title, active string, params func(*http.Request) live.Params) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p live.Params
		if params != nil {
			p = params(r)
		}
		content, err := s.live.Page(r, name, p)
		var to live.RedirectError
		switch {
		case errors.As(err, &to):
			http.Redirect(w, r, to.To, http.StatusFound)
		case err != nil:
			code := live.StatusOf(err)
			if code >= 500 {
				slog.Error("Seite nicht darstellbar", "path", r.URL.Path, "err", err)
			}
			s.fail(w, r, code, "")
		default:
			s.render(w, r, http.StatusOK, withContent(ui.Layout(s.page(r, title, active)), content))
		}
	}
}

func withContent(layout, content templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w ioWriter) error {
		return layout.Render(templ.WithChildren(ctx, content), w)
	})
}

var errorTitles = map[int]string{
	http.StatusForbidden: "Kein Zugriff", http.StatusNotFound: "Seite nicht gefunden", 419: "Seite abgelaufen",
	http.StatusTooManyRequests: "Zu viele Anfragen", http.StatusInternalServerError: "Interner Fehler",
}

// fail answers with an error page, or JSON for scripts. Server errors name no details.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, code int, text string) {
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]string{"message": text})
		return
	}
	title, ok := errorTitles[code]
	if !ok {
		title = http.StatusText(code)
	}
	s.render(w, r, code, ui.ErrorPage(ui.Page{Env: s.env}, itoa(code), title, text))
}

// ---- limit for wrong passwords -----------------------------------------------------------------

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*hits
}

type hits struct {
	n     int
	until time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*hits{}}
}

func (l *limiter) blocked(now time.Time, keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if h := l.hits[k]; h != nil && now.Before(h.until) && h.n >= l.max {
			return true
		}
	}
	return false
}

func (l *limiter) hit(now time.Time, keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) > 10000 { // many addresses at once: forget the expired ones
		for k, h := range l.hits {
			if !now.Before(h.until) {
				delete(l.hits, k)
			}
		}
	}
	for _, k := range keys {
		h := l.hits[k]
		if h == nil || !now.Before(h.until) {
			h = &hits{until: now.Add(l.window)}
			l.hits[k] = h
		}
		h.n++
	}
}

func (l *limiter) clear(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.hits, k)
	}
}
