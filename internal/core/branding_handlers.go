package core

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/budstudio/nas-ecosystem/internal/branding"
	"github.com/budstudio/nas-ecosystem/internal/safepath"
	"github.com/budstudio/nas-ecosystem/internal/session"
)

const maxAssetSize = 2 << 20

func (s *Server) handleBrandingGet(w http.ResponseWriter, r *http.Request) {
	s.brandMu.RLock()
	b := s.branding
	s.brandMu.RUnlock()
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleBrandingPut(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	var b branding.Branding
	if err := decodeLimited(w, r, 64<<10, &b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid branding json: " + err.Error()})
		return
	}
	path := filepath.Join(s.cfg.EtcDir, "branding.json")
	if err := branding.Save(path, b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.brandMu.Lock()
	s.branding = b
	s.brandMu.Unlock()
	s.log.Info("branding: updated", "user", sess.Username)
	s.recordActivityAsync(activityPayload{
		User: sess.Username, Kind: "config", Action: "branding.update",
		Path: path, Source: "web", Client: clientIP(r),
		Detail: "branding atualizado",
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "branding": b})
}

func (s *Server) handleBrandingAsset(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	clean, ok := branding.SafeAssetRel(rel)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid asset path"})
		return
	}
	base := filepath.Join(s.cfg.EtcDir, "branding")
	full := filepath.Join(base, clean)
	if !safepath.Inside(base, full) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid asset path"})
		return
	}
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "asset not found"})
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeFile(w, r, full)
}

func (s *Server) handleBrandingAssetPut(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	rel := r.PathValue("path")
	clean, ok := branding.SafeAssetRel(rel)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid asset path"})
		return
	}
	base := filepath.Join(s.cfg.EtcDir, "branding")
	full := filepath.Join(base, clean)
	if !safepath.Inside(base, full) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid asset path"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAssetSize)
	data, err := io.ReadAll(r.Body)
	if err != nil || len(data) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty or oversized asset"})
		return
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create asset directory"})
		return
	}
	if err := writeFileAtomic(full, data, 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not store asset"})
		return
	}
	s.log.Info("branding: asset uploaded", "user", sess.Username, "path", clean, "bytes", len(data))
	s.recordActivityAsync(activityPayload{
		User: sess.Username, Kind: "config", Action: "branding.asset_upload",
		Path: full, Source: "web", Client: clientIP(r),
		Detail: clean,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": clean})
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".asset-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	return nil
}
