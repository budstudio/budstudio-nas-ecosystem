package nasmods

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/safepath"
	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

type filesConfig struct {
	Roots           []string `json:"roots"`
	MaxItems        int      `json:"max_items"`
	DefaultTTLHours int      `json:"default_ttl_hours"`
	MaxTTLHours     int      `json:"max_ttl_hours"`
}

type filesModule struct {
	db            *sql.DB
	log           *slog.Logger
	bus           *events.Client
	roots         []string
	rootInfos     []fileRoot
	cfg           filesConfig
	listRemovable func() ([]removableDevice, error)
	eject         func(removableDevice) error
}

type linkRecord struct {
	Token      string `json:"token"`
	Owner      string `json:"owner"`
	Path       string `json:"path"`
	Label      string `json:"label"`
	NItems     int64  `json:"n_items"`
	TotalBytes int64  `json:"total_bytes"`
	CreatedAt  int64  `json:"created_at"`
	ExpiresAt  int64  `json:"expires_at"`
	RevokedAt  int64  `json:"revoked_at"`
}

func newFiles(o Options) (*filesModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("files"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS links(
  token TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  path TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  n_items INTEGER NOT NULL DEFAULT 0,
  total_bytes INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS files_owner ON links(owner);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := filesConfig{
		Roots:    modulekit.EnvList("NAS_FILES_ROOTS", []string{"/srv"}),
		MaxItems: 250000, DefaultTTLHours: 168, MaxTTLHours: 8760,
	}
	if err := modulekit.LoadConfig(filepath.Join(o.EtcDir, "files.json"), &cfg); err != nil {
		o.Logger.Warn("files: invalid config, using defaults", "err", err)
	}
	if len(cfg.Roots) == 0 {
		cfg.Roots = []string{"/srv"}
	}
	if cfg.MaxItems <= 0 {
		cfg.MaxItems = 250000
	}
	resolved, infos := resolveFileRoots(cfg.Roots)
	if len(resolved) > 0 {
		cfg.Roots = resolved
	}
	return &filesModule{
		db: db, log: o.Logger, bus: o.Bus, roots: cfg.Roots, rootInfos: infos, cfg: cfg,
		listRemovable: listRemovableDevices, eject: ejectRemovableDevice,
	}, nil
}

func (f *filesModule) ID() string { return "files" }

func (f *filesModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "module": "files", "version": modulekit.Version})
	})
	mux.HandleFunc("GET /roots", f.handleRoots)
	mux.HandleFunc("GET /browse", f.handleBrowse)
	mux.HandleFunc("GET /raw", f.handleRaw)
	mux.HandleFunc("GET /text", f.handleText)
	mux.HandleFunc("POST /mkdir", f.handleMkdir)
	mux.HandleFunc("POST /rename", f.handleRename)
	mux.HandleFunc("POST /delete", f.handleDelete)
	mux.HandleFunc("POST /write", f.handleWrite)
	mux.HandleFunc("GET /archive", f.handleArchive)
	mux.HandleFunc("POST /compress", f.handleCompress)
	mux.HandleFunc("POST /extract", f.handleExtract)
	mux.HandleFunc("POST /copy", f.handleCopy)
	mux.HandleFunc("POST /move", f.handleMove)
	mux.HandleFunc("GET /removable", f.handleRemovable)
	mux.HandleFunc("POST /removable/eject", f.handleEject)
	mux.HandleFunc("GET /links", f.handleList)
	mux.HandleFunc("POST /links", f.handleCreate)
	mux.HandleFunc("GET /links/{token}", f.handleGet)
	mux.HandleFunc("DELETE /links/{token}", f.handleRevoke)
	mux.HandleFunc("GET /download/{token}", f.handleDownload)
	return modulekit.RequireIdentity(mux)
}

func (f *filesModule) Start(_ context.Context) {}

func (f *filesModule) Close() error { return f.db.Close() }

func (f *filesModule) handleRoots(w http.ResponseWriter, r *http.Request) {
	out := make([]fileRoot, 0, len(f.rootInfos))
	for _, root := range f.rootInfos {
		if u, err := sysinfo.StatFS(root.Path); err == nil {
			root.Usage = &u
		}
		out = append(out, root)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"roots": out})
}

func (f *filesModule) handleList(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	query := `SELECT token, owner, path, label, n_items, total_bytes, created_at, expires_at, revoked_at FROM links`
	args := []any{}
	if id.IsAdmin() && r.URL.Query().Get("all") == "1" {
		query += ` WHERE 1=1`
	} else {
		query += ` WHERE owner = ?`
		args = append(args, id.User)
	}
	if r.URL.Query().Get("include_revoked") != "1" {
		query += ` AND revoked_at = 0`
	}
	query += ` ORDER BY created_at DESC LIMIT 500`
	rows, err := f.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "link query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	out := []linkRecord{}
	for rows.Next() {
		var l linkRecord
		if err := rows.Scan(&l.Token, &l.Owner, &l.Path, &l.Label, &l.NItems, &l.TotalBytes, &l.CreatedAt, &l.ExpiresAt, &l.RevokedAt); err != nil {
			continue
		}
		out = append(out, l)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"links": out})
}

func (f *filesModule) handleCreate(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var body struct {
		Path           string `json:"path"`
		Label          string `json:"label"`
		ExpiresInHours int    `json:"expires_in_hours"`
	}
	if err := modulekit.DecodeBody(w, r, 16<<10, &body); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Label = strings.TrimSpace(body.Label)
	if len(body.Label) > 120 {
		modulekit.Fail(w, http.StatusBadRequest, "label too long")
		return
	}
	real, err := safepath.Resolve(f.roots, body.Path)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	info, err := os.Lstat(real)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "path not found")
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		modulekit.Fail(w, http.StatusBadRequest, "symlinks are not supported")
		return
	}
	items, total, err := walkStats(real, f.cfg.MaxItems)
	if err != nil {
		modulekit.Fail(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	ttl := body.ExpiresInHours
	if ttl == 0 {
		ttl = f.cfg.DefaultTTLHours
	}
	if ttl < 0 || ttl > f.cfg.MaxTTLHours {
		modulekit.Fail(w, http.StatusBadRequest, "invalid expiry")
		return
	}
	token, err := newShareToken()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create token")
		return
	}
	now := time.Now()
	expires := now.Add(time.Duration(ttl) * time.Hour)
	if _, err := f.db.Exec(
		`INSERT INTO links(token, owner, path, label, n_items, total_bytes, created_at, expires_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		token, id.User, real, body.Label, items, total, now.Unix(), expires.Unix()); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not store link")
		return
	}
	f.log.Info("files: link created", "owner", id.User, "path", real)
	modulekit.PublishActivity(f.bus, id.User, "files", "link.create", real, "web", modulekit.ClientIP(r), body.Label)
	modulekit.JSON(w, http.StatusCreated, map[string]any{
		"token": token, "owner": id.User, "path": real, "label": body.Label,
		"n_items": items, "total_bytes": total, "created_at": now.Unix(),
		"expires_at": expires.Unix(), "url": "/api/files/download/" + token,
	})
}

func (f *filesModule) linkByToken(token string) (linkRecord, error) {
	var l linkRecord
	err := f.db.QueryRow(
		`SELECT token, owner, path, label, n_items, total_bytes, created_at, expires_at, revoked_at
		 FROM links WHERE token = ?`, token,
	).Scan(&l.Token, &l.Owner, &l.Path, &l.Label, &l.NItems, &l.TotalBytes, &l.CreatedAt, &l.ExpiresAt, &l.RevokedAt)
	return l, err
}

func (f *filesModule) handleGet(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	l, err := f.linkByToken(token)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "link not found")
		return
	}
	if l.RevokedAt > 0 {
		modulekit.Fail(w, http.StatusGone, "link revoked")
		return
	}
	if l.ExpiresAt > 0 && time.Now().Unix() >= l.ExpiresAt {
		modulekit.Fail(w, http.StatusGone, "link expired")
		return
	}
	modulekit.JSON(w, http.StatusOK, l)
}

func (f *filesModule) handleRevoke(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	token := r.PathValue("token")
	l, err := f.linkByToken(token)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "link not found")
		return
	}
	if l.Owner != id.User && !id.IsAdmin() {
		modulekit.Fail(w, http.StatusForbidden, "not the link owner")
		return
	}
	if _, err := f.db.Exec(`UPDATE links SET revoked_at = ? WHERE token = ? AND revoked_at = 0`, time.Now().Unix(), token); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not revoke link")
		return
	}
	modulekit.PublishActivity(f.bus, id.User, "files", "link.revoke", l.Path, "web", modulekit.ClientIP(r), l.Label)
	modulekit.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (f *filesModule) handleDownload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	l, err := f.linkByToken(token)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "link not found")
		return
	}
	if l.RevokedAt > 0 {
		modulekit.Fail(w, http.StatusGone, "link revoked")
		return
	}
	if l.ExpiresAt > 0 && time.Now().Unix() >= l.ExpiresAt {
		modulekit.Fail(w, http.StatusGone, "link expired")
		return
	}
	real, err := safepath.Resolve(f.roots, l.Path)
	if err != nil {
		modulekit.Fail(w, http.StatusForbidden, "link path is no longer allowed")
		return
	}
	info, err := os.Stat(real)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "path not found")
		return
	}
	name := l.Label
	if name == "" {
		name = filepath.Base(real)
	}
	modulekit.PublishActivity(f.bus, l.Owner, "files", "download", l.Path, "link", modulekit.ClientIP(r), name)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	if !info.IsDir() {
		http.ServeFile(w, r, real)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	zw := zip.NewWriter(w)
	defer func() { _ = zw.Close() }()
	count := 0
	walkErr := filepath.WalkDir(real, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		count++
		if count > f.cfg.MaxItems {
			return fmt.Errorf("too many items")
		}
		rel, err := filepath.Rel(real, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		info := infoOf(d)
		if info == nil {
			return nil
		}
		fh, err := zip.FileInfoHeader(info)
		if err != nil {
			return nil
		}
		fh.Name = filepath.ToSlash(rel)
		fh.Method = zip.Store
		dst, err := zw.CreateHeader(fh)
		if err != nil {
			return err
		}
		src, err := os.Open(filepath.Clean(path))
		if err != nil {
			return nil
		}
		_, copyErr := io.Copy(dst, src)
		_ = src.Close()
		if copyErr != nil {
			return nil
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, io.EOF) {
		f.log.Warn("files: zip walk stopped", "err", walkErr)
	}
}

func infoOf(d os.DirEntry) os.FileInfo {
	info, err := d.Info()
	if err != nil {
		return nil
	}
	return info
}

func newShareToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func walkStats(root string, maxItems int) (int64, int64, error) {
	var items, total int64
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		items++
		total += info.Size()
		if items > int64(maxItems) {
			return fmt.Errorf("directory has more than %d items", maxItems)
		}
		return nil
	})
	return items, total, err
}
