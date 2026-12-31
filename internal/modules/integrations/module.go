package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
)

// Config holds the module configuration loaded from /etc/nas/integrations.json.
type Config struct {
	LocalRoots         []string `json:"local_roots"`
	GDriveClientID     string   `json:"gdrive_client_id"`
	GDriveClientSecret string   `json:"gdrive_client_secret"`
}

// Options are the dependencies injected by nas-module.
type Options struct {
	EtcDir   string
	StateDir string
	Logger   *slog.Logger
	Bus      *events.Client
	Config   *Config
}

// Module is the integrations module (cloud sync providers via rclone).
type Module struct {
	cfg    *Config
	log    *slog.Logger
	bus    *events.Client
	store  *store
	box    *cipherBox
	sync   *syncManager
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	gdriveClientIDEnv     string
	gdriveClientSecretEnv string
}

// New builds the module: opens SQLite, loads the encryption key and config.
func New(opts Options) (*Module, error) {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	if err := os.MkdirAll(opts.StateDir, 0o750); err != nil {
		return nil, fmt.Errorf("creating state directory: %w", err)
	}
	cfg := opts.Config
	if cfg == nil {
		cfg = &Config{}
		if err := modulekit.LoadConfig(filepath.Join(opts.EtcDir, "integrations.json"), cfg); err != nil {
			log.Warn("integrations: invalid config, using defaults", "err", err)
		}
	}
	if len(cfg.LocalRoots) == 0 {
		cfg.LocalRoots = []string{"/srv", "/media", "/mnt", "/run/media", "/volume1"}
	}

	m := &Module{
		cfg:                   cfg,
		log:                   log,
		bus:                   opts.Bus,
		gdriveClientIDEnv:     os.Getenv("NAS_GDRIVE_CLIENT_ID"),
		gdriveClientSecretEnv: os.Getenv("NAS_GDRIVE_CLIENT_SECRET"),
	}
	st, err := openStore(filepath.Join(opts.StateDir, "integrations.db"))
	if err != nil {
		return nil, fmt.Errorf("opening store: %w", err)
	}
	m.store = st
	box, err := newCipherBox(filepath.Join(opts.StateDir, "integrations.key"))
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("loading encryption key: %w", err)
	}
	m.box = box
	m.sync = newSyncManager(m)
	return m, nil
}

func (m *Module) ID() string { return "integrations" }

// Start launches background workers (sync loops).
func (m *Module) Start(ctx context.Context) {
	m.ctx, m.cancel = context.WithCancel(ctx)
	m.sync.start(m.ctx)
}

// Close stops workers and closes the database.
func (m *Module) Close() error {
	if m.cancel != nil {
		m.cancel()
	}
	m.sync.stopAll()
	m.wg.Wait()
	return m.store.Close()
}

func (m *Module) publish(eventType string, data map[string]any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	modulekit.Publish(m.bus, events.Event{
		Type:       eventType,
		Permission: "integrations:read",
		Data:       raw,
	})
}

// Handler builds the HTTP handler mounted by nas-core under /api/integrations.
func (m *Module) Handler() http.Handler {
	publicMux := http.NewServeMux()
	publicMux.HandleFunc("GET /healthz", m.handleHealth)
	publicMux.HandleFunc("GET /gdrive/callback", m.handleOAuthCallback(googleDriveID))
	publicMux.HandleFunc("GET /providers/{provider}/callback", m.handleOAuthCallbackPath)

	protected := http.NewServeMux()
	m.registerProtectedRoutes(protected)
	protectedHandler := modulekit.RequireIdentity(protected)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicRoute(r.Method, r.URL.Path) {
			publicMux.ServeHTTP(w, r)
			return
		}
		protectedHandler.ServeHTTP(w, r)
	})
}

func isPublicRoute(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	if path == "/healthz" || path == "/gdrive/callback" {
		return true
	}
	return strings.HasPrefix(path, "/providers/") && strings.HasSuffix(path, "/callback")
}

func (m *Module) handleHealth(w http.ResponseWriter, _ *http.Request) {
	modulekit.JSON(w, http.StatusOK, map[string]any{
		"ok": true, "module": "integrations", "version": modulekit.Version,
		"providers": Providers(),
	})
}

func (m *Module) handleOAuthCallbackPath(w http.ResponseWriter, r *http.Request) {
	m.handleOAuthCallback(r.PathValue("provider"))(w, r)
}
