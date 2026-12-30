// Package modulekit holds the shared plumbing for nas-module services.
package modulekit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/budstudio/nas-ecosystem/internal/events"
)

// Identity is the authenticated caller forwarded by nas-core.
type Identity struct {
	User        string
	Groups      []string
	Permissions []string
}

// IsAdmin reports whether the caller holds a wildcard or core:admin permission.
func (i Identity) IsAdmin() bool {
	for _, p := range i.Permissions {
		if p == "*" || p == "core:admin" || strings.HasSuffix(p, ":admin") {
			return true
		}
	}
	return false
}

// Can checks one permission against the forwarded list.
func (i Identity) Can(required string) bool {
	for _, p := range i.Permissions {
		if p == "*" || p == required {
			return true
		}
		parts := strings.SplitN(p, ":", 2)
		req := strings.SplitN(required, ":", 2)
		if len(parts) == 2 && len(req) == 2 && (parts[0] == "*" || parts[0] == req[0]) && parts[1] == req[1] {
			return true
		}
	}
	return false
}

type identityKey struct{}

// IdentityFrom returns the caller identity for a request.
func IdentityFrom(r *http.Request) Identity {
	if id, ok := r.Context().Value(identityKey{}).(Identity); ok {
		return id
	}
	return Identity{}
}

// WithIdentity attaches an identity to a context (used in tests).
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// RequireIdentity rejects requests that did not pass through nas-core.
func RequireIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := strings.TrimSpace(r.Header.Get("X-NAS-User"))
		if user == "" {
			Fail(w, http.StatusUnauthorized, "missing nas-core identity")
			return
		}
		id := Identity{
			User:        user,
			Groups:      splitList(r.Header.Get("X-NAS-Groups")),
			Permissions: splitList(r.Header.Get("X-NAS-Permissions")),
		}
		next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
	})
}

func splitList(raw string) []string {
	out := []string{}
	for _, v := range strings.Split(raw, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// OpenDB opens a module SQLite database with sane defaults.
func OpenDB(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// JSON writes a JSON response.
func JSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Fail writes a JSON error.
func Fail(w http.ResponseWriter, code int, msg string) {
	JSON(w, code, map[string]string{"error": msg})
}

// DecodeBody decodes a limited JSON body and rejects trailing data.
func DecodeBody(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("body must contain one json value")
	}
	return nil
}

// LoadConfig reads an optional JSON config file into def. A missing file is
// not an error.
func LoadConfig(path string, def any) error {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(def); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// EnvList reads a comma-separated environment list with a default.
func EnvList(key string, def []string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	out := []string{}
	for _, v := range strings.Split(raw, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Serve listens on a Unix socket until ctx is cancelled. The socket is 0660
// and, when possible, owned by the nas-core group.
func Serve(ctx context.Context, socket string, handler http.Handler, log *slog.Logger) error {
	if err := os.MkdirAll(filepath.Dir(socket), 0o750); err != nil {
		return err
	}
	_ = os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	if err := os.Chmod(socket, 0o660); err != nil {
		log.Warn("module: chmod socket failed", "err", err)
	}
	if g, err := user.LookupGroup("nas-core"); err == nil {
		if gid, err := strconv.Atoi(g.Gid); err == nil {
			if err := os.Chown(socket, -1, gid); err != nil {
				log.Warn("module: chown socket failed", "err", err)
			}
		}
	} else {
		log.Warn("module: group nas-core not found; socket access relies on mode 0660")
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Info("module listening", "socket", socket)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Publish sends an event to nas-core, ignoring a missing bus.
func Publish(bus *events.Client, ev events.Event) {
	if bus == nil {
		return
	}
	_ = bus.Publish(ev)
}

// PublishActivity sends a user-action event that nas-core records in the
// activity module.
func PublishActivity(bus *events.Client, user, kind, action, path, source, client, detail string) {
	if bus == nil {
		return
	}
	data, err := json.Marshal(map[string]string{
		"user": user, "kind": kind, "action": action, "path": path,
		"source": source, "client": client, "detail": detail,
	})
	if err != nil {
		return
	}
	Publish(bus, events.Event{Type: "activity.event", Permission: "activity:read", Data: data})
}

// ClientIP returns the caller address forwarded by nas-core.
func ClientIP(r *http.Request) string {
	if raw := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); raw != "" {
		if i := strings.Index(raw, ","); i >= 0 {
			raw = raw[:i]
		}
		if raw = strings.TrimSpace(raw); raw != "" {
			return raw
		}
	}
	if raw := strings.TrimSpace(r.Header.Get("X-Real-IP")); raw != "" {
		return raw
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

// ParseDurationRange maps a range token to a duration.
func ParseDurationRange(raw string, def time.Duration) time.Duration {
	switch raw {
	case "1h":
		return time.Hour
	case "24h":
		return 24 * time.Hour
	case "7d":
		return 7 * 24 * time.Hour
	case "30d":
		return 30 * 24 * time.Hour
	case "90d":
		return 90 * 24 * time.Hour
	default:
		return def
	}
}

// ClampInt parses an int query parameter inside bounds.
func ClampInt(raw string, def, min, max int) int {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

// Version is the module version reported by healthz.
const Version = "1.0.0"
