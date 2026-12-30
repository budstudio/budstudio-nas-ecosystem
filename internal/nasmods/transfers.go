package nasmods

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/budstudio/nas-ecosystem/internal/events"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/safepath"
)

type transfersConfig struct {
	SourceRoots []string `json:"source_roots"`
	DestRoots   []string `json:"dest_roots"`
	RsyncBin    string   `json:"rsync"`
}

type jobRecord struct {
	ID         string  `json:"id"`
	Owner      string  `json:"owner"`
	Source     string  `json:"source"`
	Dest       string  `json:"dest"`
	Status     string  `json:"status"`
	BWLimit    int     `json:"bwlimit_kbps"`
	BytesDone  int64   `json:"bytes_done"`
	Percent    float64 `json:"percent"`
	Error      string  `json:"error,omitempty"`
	CreatedAt  int64   `json:"created_at"`
	StartedAt  int64   `json:"started_at"`
	FinishedAt int64   `json:"finished_at"`
}

type transfersModule struct {
	db      *sql.DB
	log     *slog.Logger
	bus     *events.Client
	cfg     transfersConfig
	mu      sync.Mutex
	running map[string]context.CancelFunc
}

func newTransfers(o Options) (*transfersModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("transfers"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS jobs(
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  source TEXT NOT NULL,
  dest TEXT NOT NULL,
  status TEXT NOT NULL,
  bwlimit_kbps INTEGER NOT NULL DEFAULT 0,
  bytes_done INTEGER NOT NULL DEFAULT 0,
  percent REAL NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS jobs_owner ON jobs(owner);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := transfersConfig{
		SourceRoots: modulekit.EnvList("NAS_TRANSFER_SOURCE_ROOTS", []string{"/media", "/mnt", "/run/media", "/srv"}),
		DestRoots:   modulekit.EnvList("NAS_TRANSFER_DEST_ROOTS", []string{"/srv"}),
		RsyncBin:    "rsync",
	}
	if err := modulekit.LoadConfig(filepath.Join(o.EtcDir, "transfers.json"), &cfg); err != nil {
		o.Logger.Warn("transfers: invalid config, using defaults", "err", err)
	}
	if len(cfg.SourceRoots) == 0 || len(cfg.DestRoots) == 0 {
		return nil, errors.New("transfers: source and dest roots are required")
	}
	if cfg.RsyncBin == "" {
		cfg.RsyncBin = "rsync"
	}
	// Mark jobs interrupted by a restart.
	_, _ = db.Exec(`UPDATE jobs SET status='interrupted', finished_at=? WHERE status IN ('running','queued')`, time.Now().Unix())
	return &transfersModule{db: db, log: o.Logger, bus: o.Bus, cfg: cfg, running: map[string]context.CancelFunc{}}, nil
}

func (t *transfersModule) ID() string { return "transfers" }

func (t *transfersModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, rsyncErr := exec.LookPath(t.cfg.RsyncBin)
		modulekit.JSON(w, http.StatusOK, map[string]any{
			"ok": true, "module": "transfers", "version": modulekit.Version,
			"rsync": t.cfg.RsyncBin, "rsync_available": rsyncErr == nil,
			"source_roots": t.cfg.SourceRoots, "dest_roots": t.cfg.DestRoots,
		})
	})
	mux.HandleFunc("GET /jobs", t.handleJobs)
	mux.HandleFunc("GET /history", t.handleHistory)
	mux.HandleFunc("POST /jobs", t.handleCreate)
	mux.HandleFunc("DELETE /jobs/{id}", t.handleCancel)
	return modulekit.RequireIdentity(mux)
}

func (t *transfersModule) Start(_ context.Context) {}

func (t *transfersModule) Close() error {
	t.mu.Lock()
	for _, cancel := range t.running {
		cancel()
	}
	t.mu.Unlock()
	return t.db.Close()
}

func (t *transfersModule) handleJobs(w http.ResponseWriter, r *http.Request) {
	t.listJobs(w, r, false)
}

func (t *transfersModule) handleHistory(w http.ResponseWriter, r *http.Request) {
	t.listJobs(w, r, true)
}

func (t *transfersModule) listJobs(w http.ResponseWriter, r *http.Request, history bool) {
	id := modulekit.IdentityFrom(r)
	query := `SELECT id, owner, source, dest, status, bwlimit_kbps, bytes_done, percent, error, created_at, started_at, finished_at FROM jobs`
	args := []any{}
	where := []string{}
	if history {
		where = append(where, `status IN ('done','failed','canceled','interrupted')`)
	} else {
		where = append(where, `status IN ('queued','running')`)
	}
	if !(id.IsAdmin() && r.URL.Query().Get("all") == "1") {
		where = append(where, `owner = ?`)
		args = append(args, id.User)
	}
	query += ` WHERE ` + strings.Join(where, ` AND `) + ` ORDER BY created_at DESC LIMIT 200`
	rows, err := t.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "job query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	out := []jobRecord{}
	for rows.Next() {
		var j jobRecord
		if err := rows.Scan(&j.ID, &j.Owner, &j.Source, &j.Dest, &j.Status, &j.BWLimit, &j.BytesDone, &j.Percent, &j.Error, &j.CreatedAt, &j.StartedAt, &j.FinishedAt); err != nil {
			continue
		}
		out = append(out, j)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"jobs": out})
}

var safeJobName = regexp.MustCompile(`^[^/\x00][^/\x00]{0,254}$`)

type createJobRequest struct {
	Source      string `json:"source"`
	DestDir     string `json:"dest_dir"`
	Name        string `json:"name"`
	BWLimitKbps int    `json:"bwlimit_kbps"`
}

func (t *transfersModule) validateCreate(req createJobRequest) (source, dest string, bw int, err error) {
	source, err = safepath.Resolve(t.cfg.SourceRoots, req.Source)
	if err != nil {
		return "", "", 0, errors.New("source is outside the allowed roots")
	}
	if _, err := os.Stat(source); err != nil {
		return "", "", 0, errors.New("source not found")
	}
	destDir, err := safepath.Resolve(t.cfg.DestRoots, req.DestDir)
	if err != nil {
		return "", "", 0, errors.New("destination is outside the allowed roots")
	}
	info, err := os.Stat(destDir)
	if err != nil || !info.IsDir() {
		return "", "", 0, errors.New("destination must be an existing directory")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = filepath.Base(source)
	}
	if !safeJobName.MatchString(name) || name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return "", "", 0, errors.New("invalid destination name")
	}
	if req.BWLimitKbps < 0 || req.BWLimitKbps > 1_000_000 {
		return "", "", 0, errors.New("invalid bandwidth limit")
	}
	return source, safepath.UniqueBasename(destDir, name), req.BWLimitKbps, nil
}

func (t *transfersModule) handleCreate(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req createJobRequest
	if err := modulekit.DecodeBody(w, r, 16<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	source, dest, bw, err := t.validateCreate(req)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	jobID, err := newJobID()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create job id")
		return
	}
	now := time.Now().Unix()
	if _, err := t.db.Exec(
		`INSERT INTO jobs(id, owner, source, dest, status, bwlimit_kbps, created_at) VALUES(?,?,?,?,?,?,?)`,
		jobID, id.User, source, dest, "queued", bw, now); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not store job")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.mu.Lock()
	t.running[jobID] = cancel
	t.mu.Unlock()
	go t.run(ctx, jobID, source, dest, bw)
	modulekit.PublishActivity(t.bus, id.User, "transfers", "transfer.create", dest, "web", modulekit.ClientIP(r), source)
	modulekit.JSON(w, http.StatusAccepted, map[string]any{"ok": true, "id": jobID, "dest": dest})
}

func (t *transfersModule) handleCancel(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	jobID := r.PathValue("id")
	var owner, status string
	err := t.db.QueryRow(`SELECT owner, status FROM jobs WHERE id = ?`, jobID).Scan(&owner, &status)
	if errors.Is(err, sql.ErrNoRows) {
		modulekit.Fail(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "job query failed")
		return
	}
	if owner != id.User && !id.IsAdmin() {
		modulekit.Fail(w, http.StatusForbidden, "not the job owner")
		return
	}
	if status != "queued" && status != "running" {
		modulekit.Fail(w, http.StatusConflict, "job is not active")
		return
	}
	t.mu.Lock()
	cancel := t.running[jobID]
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if _, err := t.db.Exec(`UPDATE jobs SET status='canceled', finished_at=? WHERE id=?`, time.Now().Unix(), jobID); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not cancel job")
		return
	}
	modulekit.PublishActivity(t.bus, id.User, "transfers", "transfer.cancel", jobID, "web", modulekit.ClientIP(r), owner)
	modulekit.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (t *transfersModule) run(ctx context.Context, id, source, dest string, bw int) {
	defer func() {
		t.mu.Lock()
		delete(t.running, id)
		t.mu.Unlock()
	}()
	_, _ = t.db.Exec(`UPDATE jobs SET status='running', started_at=? WHERE id=?`, time.Now().Unix(), id)

	rsync, err := exec.LookPath(t.cfg.RsyncBin)
	if err != nil {
		t.finish(id, "failed", "rsync is not installed", 0)
		return
	}
	args := []string{"-a", "--info=progress2", "--no-inc-recursive"}
	if bw > 0 {
		args = append(args, fmt.Sprintf("--bwlimit=%d", bw))
	}
	args = append(args, source, dest)

	cmd := exec.CommandContext(ctx, rsync, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.finish(id, "failed", "could not start rsync", 0)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.finish(id, "failed", "could not start rsync", 0)
		return
	}
	if err := cmd.Start(); err != nil {
		t.finish(id, "failed", "could not start rsync", 0)
		return
	}

	var errBuf strings.Builder
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		buf := make([]byte, 4096)
		for {
			n, rerr := stderr.Read(buf)
			if n > 0 && errBuf.Len() < 4096 {
				errBuf.Write(buf[:n])
			}
			if rerr != nil {
				return
			}
		}
	}()

	lastUpdate := time.Now()
	reader := bufio.NewReaderSize(stdout, 64<<10)
	for {
		chunk, rerr := reader.ReadString('\r')
		if chunk != "" {
			if pct, bytes, ok := parseProgress(chunk); ok {
				if time.Since(lastUpdate) > time.Second {
					_, _ = t.db.Exec(`UPDATE jobs SET percent=?, bytes_done=? WHERE id=?`, pct, bytes, id)
					lastUpdate = time.Now()
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	<-stderrDone
	err = cmd.Wait()
	if ctx.Err() != nil {
		t.finish(id, "canceled", "", 0)
		return
	}
	if err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if len(msg) > 500 {
			msg = msg[:500]
		}
		if msg == "" {
			msg = err.Error()
		}
		t.finish(id, "failed", msg, 0)
		return
	}
	t.finish(id, "done", "", 100)
}

func (t *transfersModule) finish(id, status, msg string, pct float64) {
	if _, err := t.db.Exec(
		`UPDATE jobs SET status=?, error=?, percent=?, finished_at=? WHERE id=?`,
		status, msg, pct, time.Now().Unix(), id); err != nil {
		t.log.Warn("transfers: finish update failed", "id", id, "err", err)
	}
}

var progressRe = regexp.MustCompile(`([\d,.]+)%`)

func parseProgress(line string) (float64, int64, bool) {
	m := progressRe.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false
	}
	pct, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if err != nil {
		return 0, 0, false
	}
	var bytes int64
	for _, field := range strings.Fields(line) {
		clean := strings.ReplaceAll(field, ",", "")
		if v, err := strconv.ParseInt(clean, 10, 64); err == nil && v > 0 {
			bytes = v
			break
		}
	}
	return pct, bytes, true
}

func newJobID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
