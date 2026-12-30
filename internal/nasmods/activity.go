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
	"sync"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
)

// ErrUnknownModule is returned for an unknown module id.
var ErrUnknownModule = errors.New("nasmods: unknown module")

type activityConfig struct {
	AuditLog    string   `json:"audit_log"`
	SambaLogs   []string `json:"samba_logs"`
	PollSeconds int      `json:"poll_seconds"`
}

type activityModule struct {
	db     *sql.DB
	log    *slog.Logger
	cfg    activityConfig
	mu     sync.Mutex
	active map[string]int64
	bufs   map[string]string
}

func newActivity(o Options) (*activityModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("activity"))
	if err != nil {
		return nil, err
	}
	if err := initActivitySchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := activityConfig{
		AuditLog:    "/var/log/audit/audit.log",
		SambaLogs:   []string{"/var/log/samba/full_audit.log", "/var/log/samba/log.smbd"},
		PollSeconds: 5,
	}
	if err := modulekit.LoadConfig(filepath.Join(o.EtcDir, "activity.json"), &cfg); err != nil {
		o.Logger.Warn("activity: invalid config, using defaults", "err", err)
	}
	if cfg.PollSeconds < 2 {
		cfg.PollSeconds = 2
	}
	return &activityModule{
		db: db, log: o.Logger, cfg: cfg,
		active: map[string]int64{}, bufs: map[string]string{},
	}, nil
}

func initActivitySchema(db *sql.DB) error {
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS events(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  user TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  action TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT '',
  client TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS activity_ts ON events(ts);
CREATE INDEX IF NOT EXISTS activity_user ON events(user);
CREATE INDEX IF NOT EXISTS activity_kind ON events(kind);`); err != nil {
		return err
	}
	for _, col := range []string{"action", "client"} {
		exists, err := activityColumnExists(db, "events", col)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := db.Exec(`ALTER TABLE events ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	return nil
}

func activityColumnExists(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			continue
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (a *activityModule) ID() string { return "activity" }

func (a *activityModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		modulekit.JSON(w, http.StatusOK, map[string]any{
			"ok": true, "module": "activity", "version": modulekit.Version,
			"audit_log": a.cfg.AuditLog, "samba_logs": a.cfg.SambaLogs,
		})
	})
	mux.HandleFunc("GET /events", a.handleEvents)
	mux.HandleFunc("GET /summary", a.handleSummary)
	mux.HandleFunc("POST /events", a.handleIngest)
	return modulekit.RequireIdentity(mux)
}

func (a *activityModule) Start(ctx context.Context) {
	go a.tailLogs(ctx)
}

func (a *activityModule) Close() error { return a.db.Close() }

func (a *activityModule) tailLogs(ctx context.Context) {
	patterns := append([]string{a.cfg.AuditLog}, a.cfg.SambaLogs...)
	// Start at EOF for files that already exist: do not import the backlog.
	for _, pattern := range patterns {
		for _, path := range expandLogPattern(pattern) {
			if info, err := os.Stat(path); err == nil {
				a.active[path] = info.Size()
			}
		}
	}
	t := time.NewTicker(time.Duration(a.cfg.PollSeconds) * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, pattern := range patterns {
				for _, path := range expandLogPattern(pattern) {
					a.pollLogFile(path)
				}
			}
		}
	}
}

func expandLogPattern(pattern string) []string {
	if strings.TrimSpace(pattern) == "" {
		return nil
	}
	if strings.ContainsAny(pattern, "*?[") {
		matches, _ := filepath.Glob(pattern)
		return matches
	}
	return []string{pattern}
}

func (a *activityModule) pollLogFile(path string) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return
	}
	a.mu.Lock()
	offset := a.active[path]
	if info.Size() < offset {
		offset = 0 // rotated or truncated
		a.bufs[path] = ""
	}
	if info.Size() == offset {
		a.mu.Unlock()
		return
	}
	if _, err := f.Seek(offset, 0); err != nil {
		a.mu.Unlock()
		return
	}
	buf := make([]byte, 1<<20)
	n, _ := f.Read(buf)
	if n <= 0 {
		a.mu.Unlock()
		return
	}
	a.active[path] = offset + int64(n)
	chunk := a.bufs[path] + string(buf[:n])
	a.mu.Unlock()

	lines := strings.Split(chunk, "\n")
	rest := ""
	if !strings.HasSuffix(chunk, "\n") {
		rest = lines[len(lines)-1]
		lines = lines[:len(lines)-1]
	}
	a.mu.Lock()
	a.bufs[path] = rest
	a.mu.Unlock()
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if path == a.cfg.AuditLog {
			a.recordAuditLine(line)
		} else {
			a.recordSambaLine(line)
		}
	}
}

var (
	auidRe  = regexp.MustCompile(`\bauid=(\d+)`)
	uidRe   = regexp.MustCompile(`\buid=(\d+)`)
	nameRe  = regexp.MustCompile(`\bname="([^"]*)"`)
	exeRe   = regexp.MustCompile(`\bexe="([^"]*)"`)
	commRe  = regexp.MustCompile(`\bcomm="([^"]*)"`)
	sysRe   = regexp.MustCompile(`\bsyscall=(\w+)`)
	sambaRe = regexp.MustCompile(`smbd_audit:\s*(.*)$`)
)

func (a *activityModule) recordAuditLine(line string) {
	kind := "audit"
	action := "syscall"
	if strings.Contains(line, "type=AVC") {
		kind = "denied"
		action = "denied"
	}
	if m := sysRe.FindStringSubmatch(line); m != nil && m[1] != "" {
		action = m[1]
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
	if m := commRe.FindStringSubmatch(line); m != nil && action == "syscall" {
		action = m[1]
	}
	detail := line
	if len(detail) > 500 {
		detail = detail[:500]
	}
	a.insertEvent(time.Now().Unix(), user, kind, action, path, source, "", detail)
}

func (a *activityModule) recordSambaLine(line string) {
	m := sambaRe.FindStringSubmatch(line)
	if m == nil {
		return
	}
	payload := strings.TrimSpace(m[1])
	fields := strings.Split(payload, "|")
	if len(fields) < 4 {
		return
	}
	trim := func(i int) string {
		if i < len(fields) {
			return strings.TrimSpace(fields[i])
		}
		return ""
	}
	user := trim(0)
	ip := trim(1)
	machine := trim(2)
	share := trim(3)
	action := trim(4)
	status := trim(5)
	target := ""
	if len(fields) > 6 {
		target = strings.TrimSpace(fields[len(fields)-1])
	}
	kind := "samba"
	if status != "" && !strings.EqualFold(status, "ok") && !strings.EqualFold(status, "success") {
		kind = "denied"
	}
	path := target
	if share != "" {
		if target != "" {
			path = "//" + share + "/" + strings.TrimPrefix(target, "/")
		} else {
			path = "//" + share
		}
	}
	source := "smb"
	if ip != "" {
		source += ":" + ip
	}
	if machine != "" {
		source += " (" + machine + ")"
	}
	detail := strings.TrimSpace(line)
	if len(detail) > 500 {
		detail = detail[:500]
	}
	a.insertEvent(time.Now().Unix(), user, kind, action, path, source, ip, detail)
}

func (a *activityModule) insertEvent(ts int64, user, kind, action, path, source, client, detail string) {
	if _, err := a.db.Exec(
		`INSERT INTO events(ts, user, kind, action, path, source, client, detail) VALUES(?,?,?,?,?,?,?,?)`,
		ts, user, kind, action, path, source, client, detail); err != nil {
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
	query := `SELECT id, ts, user, kind, action, path, source, client, detail FROM events WHERE 1=1`
	args := []any{}
	if !(id.IsAdmin() && r.URL.Query().Get("all") == "1") {
		query += ` AND user = ?`
		args = append(args, id.User)
	} else if user := strings.TrimSpace(r.URL.Query().Get("user")); user != "" {
		query += ` AND user = ?`
		args = append(args, user)
	}
	if kind := strings.TrimSpace(r.URL.Query().Get("kind")); kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	if action := strings.TrimSpace(r.URL.Query().Get("action")); action != "" {
		query += ` AND action = ?`
		args = append(args, action)
	}
	if since := modulekit.ClampInt(r.URL.Query().Get("since_hours"), 0, 0, 24*365); since > 0 {
		query += ` AND ts >= ?`
		args = append(args, time.Now().Add(-time.Duration(since)*time.Hour).Unix())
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
		Action string `json:"action"`
		Path   string `json:"path"`
		Source string `json:"source"`
		Client string `json:"client"`
		Detail string `json:"detail"`
	}
	out := []eventView{}
	for rows.Next() {
		var e eventView
		if err := rows.Scan(&e.ID, &e.TS, &e.User, &e.Kind, &e.Action, &e.Path, &e.Source, &e.Client, &e.Detail); err != nil {
			continue
		}
		out = append(out, e)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"events": out})
}

func (a *activityModule) handleSummary(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	since := time.Now().Add(-24 * time.Hour).Unix()
	where := ` WHERE ts >= ?`
	args := []any{since}
	if !id.IsAdmin() {
		where += ` AND user = ?`
		args = append(args, id.User)
	}
	query := `SELECT kind, COUNT(*) FROM events` + where + ` GROUP BY kind`
	rows, err := a.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "summary query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	counts := map[string]int{}
	total := 0
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			continue
		}
		counts[kind] = n
		total += n
	}
	byUser := map[string]int{}
	if rows, err := a.db.Query(`SELECT user, COUNT(*) FROM events`+where+` GROUP BY user ORDER BY COUNT(*) DESC LIMIT 20`, args...); err == nil {
		for rows.Next() {
			var u string
			var n int
			if rows.Scan(&u, &n) == nil && u != "" {
				byUser[u] = n
			}
		}
		_ = rows.Close()
	}
	byAction := map[string]int{}
	if rows, err := a.db.Query(`SELECT action, COUNT(*) FROM events`+where+` AND action != '' GROUP BY action ORDER BY COUNT(*) DESC LIMIT 20`, args...); err == nil {
		for rows.Next() {
			var action string
			var n int
			if rows.Scan(&action, &n) == nil && action != "" {
				byAction[action] = n
			}
		}
		_ = rows.Close()
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{
		"window": "24h", "counts": counts, "total": total,
		"by_user": byUser, "by_action": byAction,
	})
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
		Action string `json:"action"`
		Path   string `json:"path"`
		Source string `json:"source"`
		Client string `json:"client"`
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
	if body.User == "" {
		body.User = id.User
	}
	if len(body.User) > 128 || len(body.Action) > 128 || len(body.Path) > 1024 || len(body.Source) > 256 || len(body.Client) > 128 {
		modulekit.Fail(w, http.StatusBadRequest, "field too long")
		return
	}
	if body.Detail == "" {
		body.Detail = body.Path
	}
	if len(body.Detail) > 500 {
		body.Detail = body.Detail[:500]
	}
	a.insertEvent(time.Now().Unix(), body.User, body.Kind, body.Action, body.Path, body.Source, body.Client, body.Detail)
	modulekit.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
}
