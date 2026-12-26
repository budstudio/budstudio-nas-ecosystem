package nasmods

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
)

// ErrUnknownModule is returned for an unknown module id.
var ErrUnknownModule = errors.New("nasmods: unknown module")

type activityConfig struct {
	AuditLog    string `json:"audit_log"`
	PollSeconds int    `json:"poll_seconds"`
}

type activityModule struct {
	db     *sql.DB
	log    *slog.Logger
	cfg    activityConfig
	offset int64
}

func newActivity(o Options) (*activityModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("activity"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS events(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  user TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  path TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS activity_ts ON events(ts);
CREATE INDEX IF NOT EXISTS activity_user ON events(user);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := activityConfig{AuditLog: "/var/log/audit/audit.log", PollSeconds: 5}
	if err := modulekit.LoadConfig(filepath.Join(o.EtcDir, "activity.json"), &cfg); err != nil {
		o.Logger.Warn("activity: invalid config, using defaults", "err", err)
	}
	if cfg.PollSeconds < 2 {
		cfg.PollSeconds = 2
	}
	return &activityModule{db: db, log: o.Logger, cfg: cfg}, nil
}

func (a *activityModule) ID() string { return "activity" }

func (a *activityModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		modulekit.JSON(w, http.StatusOK, map[string]any{
			"ok": true, "module": "activity", "version": modulekit.Version,
			"audit_log": a.cfg.AuditLog,
		})
	})
	mux.HandleFunc("GET /events", a.handleEvents)
	mux.HandleFunc("GET /summary", a.handleSummary)
	mux.HandleFunc("POST /events", a.handleIngest)
	return modulekit.RequireIdentity(mux)
}

func (a *activityModule) Start(ctx context.Context) {
	go a.tailAudit(ctx)
}

func (a *activityModule) Close() error { return a.db.Close() }

func (a *activityModule) tailAudit(ctx context.Context) {
	info, err := os.Stat(a.cfg.AuditLog)
	if err != nil {
		a.log.Info("activity: audit log not available; ingestion idle", "path", a.cfg.AuditLog)
		return
	}
	// Start at EOF: do not import the backlog into the new database.
	a.offset = info.Size()
	t := time.NewTicker(time.Duration(a.cfg.PollSeconds) * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.pollAudit()
		}
	}
}

func (a *activityModule) pollAudit() {
	f, err := os.Open(filepath.Clean(a.cfg.AuditLog))
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.Size() < a.offset {
		if err == nil {
			a.offset = 0 // rotated
		} else {
			return
		}
	}
	if info.Size() == a.offset {
		return
	}
	if _, err := f.Seek(a.offset, 0); err != nil {
		return
	}
	buf := make([]byte, 1<<20)
	n, _ := f.Read(buf)
	if n <= 0 {
		return
	}
	chunk := string(buf[:n])
	a.offset += int64(n)
	lines := strings.Split(chunk, "\n")
	for _, line := range lines[:len(lines)-1] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		a.recordAuditLine(line)
	}
}

var (
	auidRe = regexp.MustCompile(`\bauid=(\d+)`)
	uidRe  = regexp.MustCompile(`\buid=(\d+)`)
	nameRe = regexp.MustCompile(`\bname="([^"]*)"`)
	exeRe  = regexp.MustCompile(`\bexe="([^"]*)"`)
)

func (a *activityModule) recordAuditLine(line string) {
	kind := "audit"
	if strings.Contains(line, "type=AVC") {
		kind = "denied"
	}
	user := ""
	if m := auidRe.FindStringSubmatch(line); m != nil && m[1] != "4294967295" && m[1] != "0" {
		user = resolveUID(m[1])
	}
	if user == "" {
		if m := uidRe.FindStringSubmatch(line); m != nil && m[1] != "0" {
			user = resolveUID(m[1])
		}
	}
	path := ""
	if m := nameRe.FindStringSubmatch(line); m != nil {
		path = m[1]
	}
	source := ""
	if m := exeRe.FindStringSubmatch(line); m != nil {
		source = m[1]
	}
	detail := line
	if len(detail) > 500 {
		detail = detail[:500]
	}
	if _, err := a.db.Exec(
		`INSERT INTO events(ts, user, kind, path, source, detail) VALUES(?,?,?,?,?,?)`,
		time.Now().Unix(), user, kind, path, source, detail); err != nil {
		a.log.Warn("activity: insert failed", "err", err)
	}
}

func resolveUID(raw string) string {
	uid, err := strconv.Atoi(raw)
	if err != nil || uid < 0 {
		return ""
	}
	if u, err := userByUID(uid); err == nil {
		return u
	}
	return "uid:" + raw
}

func (a *activityModule) handleEvents(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	limit := modulekit.ClampInt(r.URL.Query().Get("limit"), 100, 1, 1000)
	query := `SELECT id, ts, user, kind, path, source FROM events WHERE 1=1`
	args := []any{}
	if !(id.IsAdmin() && r.URL.Query().Get("all") == "1") {
		query += ` AND user = ?`
		args = append(args, id.User)
	}
	if kind := r.URL.Query().Get("kind"); kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY ts DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := a.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "event query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	type eventView struct {
		ID     int64  `json:"id"`
		TS     int64  `json:"ts"`
		User   string `json:"user"`
		Kind   string `json:"kind"`
		Path   string `json:"path"`
		Source string `json:"source"`
	}
	out := []eventView{}
	for rows.Next() {
		var e eventView
		if err := rows.Scan(&e.ID, &e.TS, &e.User, &e.Kind, &e.Path, &e.Source); err != nil {
			continue
		}
		out = append(out, e)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"events": out})
}

func (a *activityModule) handleSummary(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	since := time.Now().Add(-24 * time.Hour).Unix()
	query := `SELECT kind, COUNT(*) FROM events WHERE ts >= ?`
	args := []any{since}
	if !id.IsAdmin() {
		query += ` AND user = ?`
		args = append(args, id.User)
	}
	query += ` GROUP BY kind`
	rows, err := a.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "summary query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	counts := map[string]int{}
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			continue
		}
		counts[kind] = n
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"window": "24h", "counts": counts})
}

func (a *activityModule) handleIngest(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	if !id.Can("activity:write") {
		modulekit.Fail(w, http.StatusForbidden, "activity:write required")
		return
	}
	var body struct {
		User   string `json:"user"`
		Kind   string `json:"kind"`
		Path   string `json:"path"`
		Source string `json:"source"`
		Detail string `json:"detail"`
	}
	if err := modulekit.DecodeBody(w, r, 16<<10, &body); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Kind = strings.TrimSpace(body.Kind)
	if body.Kind == "" || len(body.Kind) > 64 {
		modulekit.Fail(w, http.StatusBadRequest, "kind is required")
		return
	}
	if body.Detail == "" {
		body.Detail = body.Path
	}
	if len(body.Detail) > 500 {
		body.Detail = body.Detail[:500]
	}
	if _, err := a.db.Exec(
		`INSERT INTO events(ts, user, kind, path, source, detail) VALUES(?,?,?,?,?,?)`,
		time.Now().Unix(), body.User, body.Kind, body.Path, body.Source, body.Detail); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not store event")
		return
	}
	modulekit.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
}
