// Package core implements nas-core: authentication, authorization, branding,
// module proxying and the event stream.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/authhelper"
	"github.com/budstudio/nas-ecosystem/internal/branding"
	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/identity"
	"github.com/budstudio/nas-ecosystem/internal/modules"
	"github.com/budstudio/nas-ecosystem/internal/permissions"
	"github.com/budstudio/nas-ecosystem/internal/session"
)

// Config configures nas-core.
type Config struct {
	Listen        string // e.g. 127.0.0.1:9100
	EtcDir        string // /etc/nas
	StateDir      string // /var/lib/nas-core
	RunDir        string // /run/nas-core
	WebDir        string // built SPA
	HelperSocket  string // /run/nas-auth/auth.sock
	SessionTTL    time.Duration
	CookieName    string
	SecureCookie  string // auto|always|never
	Auth          authhelper.Authenticator
	DevMode       bool
	DevGroups     func(username string) []string
	TrustedProxy  bool // read X-Forwarded-Proto
	LoginAttempts int  // attempts per minute per IP
}

func (c *Config) defaults() {
	if c.Listen == "" {
		c.Listen = "127.0.0.1:9100"
	}
	if c.EtcDir == "" {
		c.EtcDir = "/etc/nas"
	}
	if c.StateDir == "" {
		c.StateDir = "/var/lib/nas-core"
	}
	if c.RunDir == "" {
		c.RunDir = "/run/nas-core"
	}
	if c.WebDir == "" {
		c.WebDir = "/usr/lib/nas/web"
	}
	if c.HelperSocket == "" {
		c.HelperSocket = "/run/nas-auth/auth.sock"
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 24 * time.Hour
	}
	if c.CookieName == "" {
		c.CookieName = "nas_session"
	}
	if c.SecureCookie == "" {
		c.SecureCookie = "auto"
	}
	if c.LoginAttempts <= 0 {
		c.LoginAttempts = 10
	}
}

// Server is the nas-core instance.
type Server struct {
	cfg        Config
	log        *slog.Logger
	sessions   *session.Store
	policyMu   sync.RWMutex
	policyPath string
	policyMod  time.Time
	policy     *permissions.Policy
	identity   *identity.NSS
	hub        *events.Hub
	modules    []modules.Manifest
	auth       authhelper.Authenticator
	limiter    *loginLimiter
	web        http.Handler

	brandMu  sync.RWMutex
	branding branding.Branding

	mux *http.ServeMux
}

// New builds the core server and its routes.
func New(cfg Config, log *slog.Logger) (*Server, error) {
	cfg.defaults()
	if log == nil {
		log = slog.Default()
	}
	if cfg.Auth == nil {
		cfg.Auth = authhelper.NewHelper(cfg.HelperSocket)
	}
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.RunDir, 0o755); err != nil {
		return nil, err
	}

	store, err := session.Open(filepath.Join(cfg.StateDir, "sessions.db"))
	if err != nil {
		return nil, err
	}

	policyPath := filepath.Join(cfg.EtcDir, "permissions.json")
	policy, perr := permissions.Load(policyPath)
	if perr != nil {
		if errors.Is(perr, permissions.ErrNoPolicy) {
			log.Warn("permissions: no policy file, denying all module access", "path", filepath.Join(cfg.EtcDir, "permissions.json"))
		} else {
			log.Error("permissions: invalid policy, denying all", "err", perr)
		}
	}

	brand, berr := branding.Load(filepath.Join(cfg.EtcDir, "branding.json"))
	if berr != nil {
		log.Error("branding: invalid file, using defaults", "err", berr)
	}

	srv := &Server{
		cfg:        cfg,
		log:        log,
		sessions:   store,
		policyPath: policyPath,
		policy:     policy,
		identity:   identity.NewNSS(time.Minute),
		hub:        events.NewHub(200),
		auth:       cfg.Auth,
		limiter:    newLoginLimiter(cfg.LoginAttempts, time.Minute),
		mux:        http.NewServeMux(),
	}
	if policy != nil {
		if info, err := os.Stat(policyPath); err == nil {
			srv.policyMod = info.ModTime()
		}
	}

	mods, modErrs := modules.LoadDir(filepath.Join(cfg.EtcDir, "modules.d"))
	for _, e := range modErrs {
		log.Error("modules: skipped manifest", "err", e)
	}

	srv.modules = mods
	srv.branding = brand
	srv.buildWeb()
	srv.routes()
	return srv, nil
}

// Close releases resources.
func (s *Server) Close() error { return s.sessions.Close() }

func (s *Server) buildWeb() {
	dir := s.cfg.WebDir
	fs := http.FileServer(http.Dir(dir))
	s.web = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		full := filepath.Join(dir, clean)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fs.ServeHTTP(w, r)
			return
		}
		index := filepath.Join(dir, "index.html")
		if _, err := os.Stat(index); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error": "web bundle not installed; run pnpm build (set NAS_WEB_DIR for dev)",
			})
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	})
}

func (s *Server) routes() {
	mux := http.NewServeMux()
	s.mux = mux

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "nas-core"})
	})

	// Auth.
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.Handle("GET /api/auth/me", s.requireUser(s.handleMe))

	// Sessions and permissions.
	mux.Handle("GET /api/sessions", s.requireUser(s.handleListSessions))
	mux.Handle("DELETE /api/sessions/{id}", s.requireUser(s.handleRevokeSession))
	mux.Handle("GET /api/permissions", s.requireUser(s.handlePermissions))

	// Modules.
	mux.Handle("GET /api/modules", s.requireUser(s.handleModules))

	// Branding.
	mux.HandleFunc("GET /api/branding", s.handleBrandingGet)
	mux.Handle("PUT /api/branding", s.requireAdmin(s.handleBrandingPut))
	mux.HandleFunc("GET /api/branding/assets/{path...}", s.handleBrandingAsset)
	mux.Handle("PUT /api/branding/assets/{path...}", s.requireAdmin(s.handleBrandingAssetPut))

	// Events.
	mux.Handle("GET /api/events/stream", s.requireUser(s.handleSSE))
	mux.Handle("GET /api/ws", s.requireUser(s.handleWS))

	// Legacy redirects (nginx also handles these).
	legacy := map[string]string{
		"/apps": "/", "/nas-status": "/network", "/transfer": "/transfers",
		"/explorer": "/files", "/dl": "/files", "/gdrive-backup-tool": "/integrations",
	}
	for from, to := range legacy {
		from, to := from, to
		mux.HandleFunc("GET "+from, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to, http.StatusMovedPermanently)
		})
	}

	// Module proxies: exact base and prefix.
	for _, m := range s.modules {
		m := m
		handler := s.moduleHandler(m)
		mux.Handle(m.APIBase, handler)
		mux.Handle(m.APIBase+"/", handler)
	}

	mux.Handle("/", s.web)
}

// Handler returns the core handler with security headers.
func (s *Server) Handler() http.Handler {
	return s.securityHeaders(s.mux)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/branding/assets/") {
			h.Set("Content-Security-Policy",
				"default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self' blob:; "+
					"style-src 'self' 'unsafe-inline'; "+
					"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; "+
					"media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'")
		}
		next.ServeHTTP(w, r)
	})
}

// Run starts the event bus and HTTP server until ctx is done.
func (s *Server) Run(ctx context.Context) error {
	busCtx, cancelBus := context.WithCancel(ctx)
	defer cancelBus()
	go func() {
		if err := s.hub.Serve(busCtx, filepath.Join(s.cfg.RunDir, "events.sock"), s.log); err != nil && busCtx.Err() == nil {
			s.log.Error("events: bus stopped", "err", err)
		}
	}()
	go s.recordEventsLoop(busCtx)
	go s.cleanupLoop(busCtx)

	srv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      0, // SSE and WebSocket streams
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	s.log.Info("nas-core listening", "addr", s.cfg.Listen, "modules", len(s.modules),
		"dev_auth", s.cfg.DevMode)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) cleanupLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.sessions.Cleanup(); err != nil {
				s.log.Warn("sessions: cleanup failed", "err", err)
			}
			s.limiter.sweep()
		}
	}
}

// --- helpers ---

func (s *Server) currentPolicy() *permissions.Policy {
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	if s.policyPath != "" {
		if info, err := os.Stat(s.policyPath); err == nil {
			if s.policy == nil || info.ModTime().After(s.policyMod) {
				if loaded, err := permissions.Load(s.policyPath); err == nil {
					s.policy = loaded
					s.policyMod = info.ModTime()
				} else {
					s.log.Warn("permissions: reload failed", "err", err)
				}
			}
		}
	}
	if s.policy == nil {
		s.policy = permissions.Default()
	}
	return s.policy
}

func (s *Server) permissionsFor(groups []string) []string {
	return s.currentPolicy().PermissionsFor(groups)
}

func (s *Server) isAdmin(perms []string) bool {
	return s.currentPolicy().Can(perms, "core:admin")
}

func (s *Server) groupsFor(username string) ([]string, error) {
	if s.cfg.DevMode {
		if s.cfg.DevGroups != nil {
			return s.cfg.DevGroups(username), nil
		}
		return nil, fmt.Errorf("core: dev mode without group resolver")
	}
	u, err := s.identity.Lookup(username)
	if err != nil {
		return nil, err
	}
	return u.Groups, nil
}

func (s *Server) cookie(r *http.Request, value string, maxAge int) *http.Cookie {
	secure := false
	switch s.cfg.SecureCookie {
	case "always":
		secure = true
	case "never":
		secure = false
	default:
		secure = r.TLS != nil
		if !secure && s.cfg.TrustedProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			secure = true
		}
	}
	return &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	}
}

func (s *Server) currentSession(r *http.Request) (session.Session, error) {
	c, err := r.Cookie(s.cfg.CookieName)
	if err != nil || c.Value == "" {
		return session.Session{}, session.ErrNotFound
	}
	return s.sessions.Get(c.Value)
}

type authedHandler func(http.ResponseWriter, *http.Request, session.Session, []string)

func (s *Server) requireUser(next authedHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, err := s.currentSession(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		perms := s.permissionsFor(sess.Groups)
		if !s.csrfOK(w, r, sess, perms) {
			return
		}
		next(w, r, sess, perms)
	})
}

func (s *Server) requireAdmin(next authedHandler) http.Handler {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
		if !s.isAdmin(perms) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin permission required"})
			return
		}
		next(w, r, sess, perms)
	})
}

// csrfOK enforces the CSRF header on mutating requests and writes the error
// itself when the check fails.
func (s *Server) csrfOK(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	// Admin sessions may use any CSRF token; everyone else must match theirs.
	if s.isAdmin(perms) && r.Header.Get("X-CSRF-Token") != "" {
		return true
	}
	if sess.VerifyCSRF(r.Header.Get("X-CSRF-Token")) {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "invalid csrf token"})
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// originAllowed validates same-origin WebSocket upgrades.
func originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}
