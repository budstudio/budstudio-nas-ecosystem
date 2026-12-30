package nasmods

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/safepath"
)

type integrationsConfig struct {
	RcloneBin string   `json:"rclone"`
	Remotes   []string `json:"remotes"`
	DestRoots []string `json:"dest_roots"`
}

type integrationsModule struct {
	db      *sql.DB
	log     *slog.Logger
	bus     *events.Client
	cfg     integrationsConfig
	mu      sync.Mutex
	running map[string]context.CancelFunc
}

type integrationJob struct {
	ID         string `json:"id"`
	Owner      string `json:"owner"`
	Remote     string `json:"remote"`
	Source     string `json:"source"`
	Dest       string `json:"dest"`
	Status     string `json:"status"`
	BWLimit    int    `json:"bwlimit_kbps"`
	Error      string `json:"error,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at"`
}

func newIntegrations(o Options) (*integrationsModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("integrations"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS jobs(
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  remote TEXT NOT NULL,
  source TEXT NOT NULL,
  dest TEXT NOT NULL,
  status TEXT NOT NULL,
  bwlimit_kbps INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0
);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := integrationsConfig{
		RcloneBin: "rclone",
		DestRoots: modulekit.EnvList("NAS_INTEGRATION_DEST_ROOTS", []string{"/srv"}),
	}
	if err := modulekit.LoadConfig(filepath.Join(o.EtcDir, "integrations.json"), &cfg); err != nil {
		o.Logger.Warn("integrations: invalid config, using defaults", "err", err)
	}
	if cfg.RcloneBin == "" {
		cfg.RcloneBin = "rclone"
	}
	_, _ = db.Exec(`UPDATE jobs SET status='interrupted', finished_at=? WHERE status='running'`, time.Now().Unix())
	return &integrationsModule{db: db, log: o.Logger, bus: o.Bus, cfg: cfg, running: map[string]context.CancelFunc{}}, nil
}

func (i *integrationsModule) ID() string { return "integrations" }

func (i *integrationsModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, err := exec.LookPath(i.cfg.RcloneBin)
		modulekit.JSON(w, http.StatusOK, map[string]any{
			"ok": true, "module": "integrations", "version": modulekit.Version,
			"rclone": i.cfg.RcloneBin, "rclone_available": err == nil,
		})
	})
	mux.HandleFunc("GET /remotes", i.handleRemotes)
	mux.HandleFunc("GET /jobs", i.handleJobs)
	mux.HandleFunc("POST /sync", i.handleSync)
	mux.HandleFunc("DELETE /jobs/{id}", i.handleCancel)
	return modulekit.RequireIdentity(mux)
}

func (i *integrationsModule) Start(_ context.Context) {}

func (i *integrationsModule) Close() error {
	i.mu.Lock()
	for _, cancel := range i.running {
		cancel()
	}
	i.mu.Unlock()
	return i.db.Close()
}

func (i *integrationsModule) handleRemotes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, i.cfg.RcloneBin, "listremotes").Output()
	if err != nil {
		modulekit.JSON(w, http.StatusOK, map[string]any{
			"available": false, "remotes": []string{}, "error": "rclone unavailable",
		})
		return
	}
	remotes := []string{}
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSuffix(strings.TrimSpace(line), ":")
		if name == "" {
			continue
		}
		if len(i.cfg.Remotes) > 0 && !contains(i.cfg.Remotes, name) {
			continue
		}
		remotes = append(remotes, name)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"available": true, "remotes": remotes})
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func (i *integrationsModule) handleJobs(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	query := `SELECT id, owner, remote, source, dest, status, bwlimit_kbps, error, created_at, finished_at FROM jobs`
	args := []any{}
	if !(id.IsAdmin() && r.URL.Query().Get("all") == "1") {
		query += ` WHERE owner = ?`
		args = append(args, id.User)
	}
	query += ` ORDER BY created_at DESC LIMIT 200`
	rows, err := i.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "job query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	out := []integrationJob{}
	for rows.Next() {
		var j integrationJob
		if err := rows.Scan(&j.ID, &j.Owner, &j.Remote, &j.Source, &j.Dest, &j.Status, &j.BWLimit, &j.Error, &j.CreatedAt, &j.FinishedAt); err != nil {
			continue
		}
		out = append(out, j)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"jobs": out})
}

var remoteNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

type syncRequest struct {
	Remote      string `json:"remote"`
	Source      string `json:"source"`
	DestDir     string `json:"dest_dir"`
	BWLimitKbps int    `json:"bwlimit_kbps"`
}

func (i *integrationsModule) validateSync(req syncRequest) (remote, source, dest string, err error) {
	remote = strings.TrimSuffix(strings.TrimSpace(req.Remote), ":")
	if !remoteNameRe.MatchString(remote) {
		return "", "", "", errors.New("invalid remote name")
	}
	if len(i.cfg.Remotes) > 0 && !contains(i.cfg.Remotes, remote) {
		return "", "", "", errors.New("remote is not allowed")
	}
	source = strings.TrimSpace(req.Source)
	if source == "" || len(source) > 1024 || strings.ContainsAny(source, "\x00\r\n") || strings.HasPrefix(source, "-") {
		return "", "", "", errors.New("invalid remote path")
	}
	clean := filepath.ToSlash(filepath.Clean(source))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", "", "", errors.New("invalid remote path")
	}
	dest, err = safepath.Resolve(i.cfg.DestRoots, req.DestDir)
	if err != nil {
		return "", "", "", errors.New("destination is outside the allowed roots")
	}
	info, statErr := os.Stat(dest)
	if statErr != nil || !info.IsDir() {
		return "", "", "", errors.New("destination must be an existing directory")
	}
	if req.BWLimitKbps < 0 || req.BWLimitKbps > 1_000_000 {
		return "", "", "", errors.New("invalid bandwidth limit")
	}
	return remote, source, dest, nil
}

func (i *integrationsModule) handleSync(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req syncRequest
	if err := modulekit.DecodeBody(w, r, 16<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	remote, source, dest, err := i.validateSync(req)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	jobID, err := newJobID()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create job id")
		return
	}
	if _, err := i.db.Exec(
		`INSERT INTO jobs(id, owner, remote, source, dest, status, bwlimit_kbps, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		jobID, id.User, remote, source, dest, "queued", req.BWLimitKbps, time.Now().Unix()); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not store job")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	i.mu.Lock()
	i.running[jobID] = cancel
	i.mu.Unlock()
	go i.run(ctx, jobID, remote, source, dest, req.BWLimitKbps)
	modulekit.PublishActivity(i.bus, id.User, "integrations", "sync.create", dest, "web", modulekit.ClientIP(r), remote+":"+source)
	modulekit.JSON(w, http.StatusAccepted, map[string]any{"ok": true, "id": jobID})
}

func (i *integrationsModule) handleCancel(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	jobID := r.PathValue("id")
	var owner, status string
	err := i.db.QueryRow(`SELECT owner, status FROM jobs WHERE id=?`, jobID).Scan(&owner, &status)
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
	i.mu.Lock()
	cancel := i.running[jobID]
	i.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	_, _ = i.db.Exec(`UPDATE jobs SET status='canceled', finished_at=? WHERE id=?`, time.Now().Unix(), jobID)
	modulekit.PublishActivity(i.bus, id.User, "integrations", "sync.cancel", jobID, "web", modulekit.ClientIP(r), owner)
	modulekit.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (i *integrationsModule) run(ctx context.Context, id, remote, source, dest string, bw int) {
	defer func() {
		i.mu.Lock()
		delete(i.running, id)
		i.mu.Unlock()
	}()
	_, _ = i.db.Exec(`UPDATE jobs SET status='running' WHERE id=?`, id)
	rclone, err := exec.LookPath(i.cfg.RcloneBin)
	if err != nil {
		i.finish(id, "failed", "rclone is not installed")
		return
	}
	args := []string{"copy", "--stats", "5s", "--stats-one-line"}
	if bw > 0 {
		args = append(args, "--bwlimit", itoa(bw)+"k")
	}
	args = append(args, "--", remote+":"+source, dest)

	cmd := exec.CommandContext(ctx, rclone, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		i.finish(id, "failed", "could not start rclone")
		return
	}
	if err := cmd.Start(); err != nil {
		i.finish(id, "failed", "could not start rclone")
		return
	}
	var tail strings.Builder
	sc := bufio.NewScanner(stderr)
	for sc.Scan() {
		line := sc.Text()
		if tail.Len() < 2048 {
			tail.WriteString(line)
			tail.WriteString("\n")
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		i.finish(id, "canceled", "")
		return
	}
	if err != nil {
		msg := strings.TrimSpace(tail.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		if msg == "" {
			msg = err.Error()
		}
		i.finish(id, "failed", msg)
		return
	}
	i.finish(id, "done", "")
}

func (i *integrationsModule) finish(id, status, msg string) {
	if _, err := i.db.Exec(`UPDATE jobs SET status=?, error=?, finished_at=? WHERE id=?`,
		status, msg, time.Now().Unix(), id); err != nil {
		i.log.Warn("integrations: finish update failed", "err", err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	pos := len(buf)
	for n > 0 {
		pos--
		buf[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[pos:])
}
