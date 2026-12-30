package nasmods

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	slashpath "path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/bodgit/sevenzip"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/safepath"
	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
	"github.com/nwaples/rardecode/v2"
)

type browseEntry struct {
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	IsDir    bool           `json:"is_dir"`
	Size     int64          `json:"size"`
	Modified int64          `json:"modified"`
	Mime     string         `json:"mime,omitempty"`
	Symlink  bool           `json:"symlink,omitempty"`
	Label    string         `json:"label,omitempty"`
	Sublabel string         `json:"sublabel,omitempty"`
	Raid     string         `json:"raid,omitempty"`
	Proto    string         `json:"proto,omitempty"`
	Dev      string         `json:"dev,omitempty"`
	Network  bool           `json:"network,omitempty"`
	External bool           `json:"external,omitempty"`
	ReadOnly bool           `json:"read_only,omitempty"`
	Usage    *sysinfo.Usage `json:"usage,omitempty"`
}

var junkNames = map[string]bool{
	"thumbs.db": true, "desktop.ini": true, "autorun.inf": true, "@eadir": true,
	"system volume information": true, "$recycle.bin": true, "recycler": true,
	".ds_store": true, ".spotlight-v100": true, ".trashes": true, ".fseventsd": true,
	".apdisk": true, ".appledouble": true, ".recycle": true, "#recycle": true,
	"@recycle": true, "network trash folder": true, "thevolumesettingsfolder": true,
}

func isJunkEntry(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	return junkNames[strings.ToLower(name)]
}

func (f *filesModule) handleBrowse(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		entries := make([]browseEntry, 0, len(f.rootInfos))
		for _, root := range f.rootInfos {
			info, err := os.Stat(root.Path)
			if err != nil || !info.IsDir() {
				continue
			}
			usage := root.Usage
			if u, serr := sysinfo.StatFS(root.Path); serr == nil {
				usage = &u
			}
			name := root.Label
			if name == "" {
				name = filepath.Base(root.Path)
			}
			entries = append(entries, browseEntry{
				Name: name, Label: root.Label, Path: filepath.Clean(root.Path),
				IsDir: true, Modified: info.ModTime().Unix(),
				Sublabel: root.Sublabel, Raid: root.Raid, Proto: root.Proto,
				Dev: root.Dev, Network: root.Network, External: root.External,
				ReadOnly: root.ReadOnly, Usage: usage,
			})
		}
		modulekit.JSON(w, http.StatusOK, map[string]any{
			"path": "", "parent": "", "root": "", "entries": entries,
		})
		return
	}
	real, err := safepath.Resolve(f.roots, rawPath)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	info, err := os.Stat(real)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "path not found")
		return
	}
	if !info.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "path is not a directory")
		return
	}
	dirEntries, err := os.ReadDir(real)
	if err != nil {
		modulekit.Fail(w, http.StatusForbidden, "could not read directory")
		return
	}
	entries := make([]browseEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		if len(entries) >= 5000 {
			break
		}
		name := de.Name()
		if isJunkEntry(name) {
			continue
		}
		full := filepath.Join(real, name)
		info, ierr := de.Info()
		if ierr != nil {
			continue
		}
		entry := browseEntry{
			Name: name, Path: full, IsDir: info.IsDir(),
			Size: info.Size(), Modified: info.ModTime().Unix(),
			Symlink: de.Type()&os.ModeSymlink != 0,
		}
		if !entry.IsDir {
			entry.Mime = mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	root := f.rootForPath(real)
	parent := ""
	if root != "" && filepath.Clean(real) != filepath.Clean(root) {
		p := filepath.Dir(real)
		if safepath.Inside(root, p) {
			parent = p
		}
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{
		"path": real, "parent": parent, "root": root, "entries": entries,
	})
}

func (f *filesModule) rootForPath(real string) string {
	best := ""
	for _, root := range f.roots {
		clean := filepath.Clean(root)
		resolved := clean
		if rr, err := filepath.EvalSymlinks(clean); err == nil {
			resolved = rr
		}
		if safepath.Inside(clean, real) || safepath.Inside(resolved, real) {
			if len(clean) > len(best) {
				best = clean
			}
		}
	}
	return best
}

func (f *filesModule) handleRaw(w http.ResponseWriter, r *http.Request) {
	real, err := safepath.Resolve(f.roots, strings.TrimSpace(r.URL.Query().Get("path")))
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	info, err := os.Stat(real)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "path not found")
		return
	}
	if info.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "path is a directory")
		return
	}
	name := filepath.Base(real)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	} else {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, real)
}

func (f *filesModule) handleText(w http.ResponseWriter, r *http.Request) {
	real, err := safepath.Resolve(f.roots, strings.TrimSpace(r.URL.Query().Get("path")))
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	info, err := os.Stat(real)
	if err != nil {
		modulekit.Fail(w, http.StatusNotFound, "path not found")
		return
	}
	if info.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "path is a directory")
		return
	}
	const limit = 128 << 10
	fh, err := os.Open(real)
	if err != nil {
		modulekit.Fail(w, http.StatusForbidden, "could not open file")
		return
	}
	defer func() { _ = fh.Close() }()
	buf, _ := io.ReadAll(io.LimitReader(fh, limit+1))
	truncated := len(buf) > limit
	if truncated {
		buf = buf[:limit]
	}
	if !utf8.Valid(buf) || strings.ContainsRune(string(buf), 0) {
		modulekit.Fail(w, http.StatusUnsupportedMediaType, "file is not text")
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{
		"path": real, "content": string(buf), "truncated": truncated, "size": info.Size(),
	})
}

type fileOpRequest struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Paths   []string `json:"paths"`
	DestDir string   `json:"dest_dir"`
}

func (f *filesModule) handleMkdir(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 16<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	parent, err := safepath.Resolve(f.roots, req.Path)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "parent must be an existing directory")
		return
	}
	name, ok := cleanFileName(req.Name)
	if !ok {
		modulekit.Fail(w, http.StatusBadRequest, "invalid name")
		return
	}
	target, err := safepath.Resolve(f.roots, filepath.Join(parent, name))
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if _, err := os.Lstat(target); err == nil {
		modulekit.Fail(w, http.StatusConflict, "name already exists")
		return
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create directory")
		return
	}
	modulekit.PublishActivity(f.bus, id.User, "files", "mkdir", target, "web", modulekit.ClientIP(r), name)
	modulekit.JSON(w, http.StatusCreated, map[string]any{"ok": true, "path": target})
}

func (f *filesModule) handleRename(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 16<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	real, err := safepath.Resolve(f.roots, req.Path)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if f.isRoot(real) {
		modulekit.Fail(w, http.StatusBadRequest, "cannot rename a root")
		return
	}
	if _, err := os.Lstat(real); err != nil {
		modulekit.Fail(w, http.StatusNotFound, "path not found")
		return
	}
	name, ok := cleanFileName(req.Name)
	if !ok {
		modulekit.Fail(w, http.StatusBadRequest, "invalid name")
		return
	}
	target, err := safepath.Resolve(f.roots, filepath.Join(filepath.Dir(real), name))
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if target == real {
		modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "path": target})
		return
	}
	if _, err := os.Lstat(target); err == nil {
		modulekit.Fail(w, http.StatusConflict, "name already exists")
		return
	}
	if err := os.Rename(real, target); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not rename")
		return
	}
	modulekit.PublishActivity(f.bus, id.User, "files", "rename", real, "web", modulekit.ClientIP(r), name)
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "path": target})
}

func (f *filesModule) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 32<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	rawPaths := req.Paths
	if len(rawPaths) == 0 && req.Path != "" {
		rawPaths = []string{req.Path}
	}
	if len(rawPaths) == 0 || len(rawPaths) > 200 {
		modulekit.Fail(w, http.StatusBadRequest, "paths are required")
		return
	}
	type deletePlan struct {
		real string
		root string
	}
	plans := make([]deletePlan, 0, len(rawPaths))
	seen := map[string]bool{}
	for _, raw := range rawPaths {
		real, err := safepath.Resolve(f.roots, raw)
		if err != nil {
			modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
			return
		}
		if f.isRoot(real) {
			modulekit.Fail(w, http.StatusBadRequest, "cannot delete a root")
			return
		}
		if _, err := os.Lstat(real); err != nil {
			modulekit.Fail(w, http.StatusNotFound, "path not found")
			return
		}
		root := f.rootForPath(real)
		if root == "" {
			modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
			return
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		plans = append(plans, deletePlan{real: real, root: root})
	}
	recycled := make([]string, 0, len(plans))
	for _, plan := range plans {
		recycleDir := filepath.Join(plan.root, ".recycle", id.User)
		if err := os.MkdirAll(recycleDir, 0o750); err != nil {
			modulekit.Fail(w, http.StatusInternalServerError, "could not create recycle directory")
			return
		}
		dest := safepath.UniqueBasename(recycleDir, filepath.Base(plan.real))
		if err := os.Rename(plan.real, dest); err != nil {
			modulekit.Fail(w, http.StatusInternalServerError, "could not move to recycle")
			return
		}
		recycled = append(recycled, dest)
		modulekit.PublishActivity(f.bus, id.User, "files", "delete", plan.real, "web", modulekit.ClientIP(r), "movido para "+dest)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "recycled": recycled})
}

func (f *filesModule) handleWrite(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		modulekit.Fail(w, http.StatusBadRequest, "path is required")
		return
	}
	real, err := safepath.Resolve(f.roots, rawPath)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if f.isRoot(real) {
		modulekit.Fail(w, http.StatusBadRequest, "cannot write to a root")
		return
	}
	info, statErr := os.Lstat(real)
	if statErr == nil {
		if info.IsDir() {
			modulekit.Fail(w, http.StatusBadRequest, "path is a directory")
			return
		}
		if info.Mode()&os.ModeSymlink != 0 {
			modulekit.Fail(w, http.StatusBadRequest, "symlinks are not supported")
			return
		}
	} else if !os.IsNotExist(statErr) {
		modulekit.Fail(w, http.StatusInternalServerError, "could not stat file")
		return
	}
	parent := filepath.Dir(real)
	if pinfo, err := os.Stat(parent); err != nil || !pinfo.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "parent directory does not exist")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<30)
	tmp, err := os.CreateTemp(parent, ".nas-save-*")
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create temporary file")
		return
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	n, copyErr := io.Copy(tmp, r.Body)
	if copyErr != nil {
		cleanup()
		var tooLarge *http.MaxBytesError
		if errors.As(copyErr, &tooLarge) {
			modulekit.Fail(w, http.StatusRequestEntityTooLarge, "file is too large")
			return
		}
		modulekit.Fail(w, http.StatusInternalServerError, "could not write file")
		return
	}
	mode := os.FileMode(0o644)
	if statErr == nil {
		mode = info.Mode().Perm()
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		modulekit.Fail(w, http.StatusInternalServerError, "could not set permissions")
		return
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		modulekit.Fail(w, http.StatusInternalServerError, "could not flush file")
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		modulekit.Fail(w, http.StatusInternalServerError, "could not close file")
		return
	}
	if err := os.Rename(tmpName, real); err != nil {
		_ = os.Remove(tmpName)
		modulekit.Fail(w, http.StatusInternalServerError, "could not save file")
		return
	}
	modulekit.PublishActivity(f.bus, id.User, "files", "write", real, "web", modulekit.ClientIP(r), filepath.Base(real))
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "path": real, "size": n})
}

func (f *filesModule) handleArchive(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	rawPaths := make([]string, 0, len(r.URL.Query()["path"]))
	for _, raw := range r.URL.Query()["path"] {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			rawPaths = append(rawPaths, trimmed)
		}
	}
	if len(rawPaths) == 0 || len(rawPaths) > 200 {
		modulekit.Fail(w, http.StatusBadRequest, "path is required")
		return
	}
	type archiveItem struct {
		real string
		info os.FileInfo
		name string
	}
	items := make([]archiveItem, 0, len(rawPaths))
	seen := map[string]bool{}
	usedNames := map[string]bool{}
	for _, raw := range rawPaths {
		real, err := safepath.Resolve(f.roots, raw)
		if err != nil {
			modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
			return
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		info, err := os.Stat(real)
		if err != nil {
			modulekit.Fail(w, http.StatusNotFound, "path not found")
			return
		}
		items = append(items, archiveItem{
			real: real,
			info: info,
			name: uniqueZipName(usedNames, filepath.Base(real)),
		})
	}
	if len(items) == 0 {
		modulekit.Fail(w, http.StatusBadRequest, "path is required")
		return
	}
	downloadName := "arquivos.zip"
	if len(items) == 1 {
		downloadName = items[0].name + ".zip"
		if !items[0].info.IsDir() {
			downloadName = items[0].name
		}
	}
	modulekit.PublishActivity(f.bus, id.User, "files", "download", items[0].real, "web", modulekit.ClientIP(r), downloadName)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": downloadName}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if len(items) == 1 && !items[0].info.IsDir() {
		http.ServeFile(w, r, items[0].real)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	zw := zip.NewWriter(w)
	defer func() { _ = zw.Close() }()
	count := 0
	for _, item := range items {
		if err := f.addZipPath(zw, item.real, item.name, item.info, &count); err != nil {
			f.log.Warn("files: archive failed", "err", err)
			return
		}
	}
}

func uniqueZipName(used map[string]bool, name string) string {
	if name == "" || name == "." || name == "/" {
		name = "item"
	}
	if !used[name] {
		used[name] = true
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
	candidate := fmt.Sprintf("%s (%d)%s", base, os.Getpid(), ext)
	used[candidate] = true
	return candidate
}

func (f *filesModule) addZipPath(zw *zip.Writer, real, topName string, info os.FileInfo, count *int) error {
	if !info.IsDir() {
		return addZipFile(zw, real, topName, info)
	}
	return filepath.WalkDir(real, func(current string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(real, current)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		entryName := topName
		if rel != "." {
			entryName = filepath.ToSlash(filepath.Join(topName, rel))
		}
		di, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		if d.IsDir() {
			fh, headerErr := zip.FileInfoHeader(di)
			if headerErr != nil {
				return headerErr
			}
			fh.Name = entryName + "/"
			fh.Method = zip.Store
			_, createErr := zw.CreateHeader(fh)
			return createErr
		}
		*count = *count + 1
		if *count > f.cfg.MaxItems {
			return fmt.Errorf("too many items")
		}
		return addZipFile(zw, current, entryName, di)
	})
}

func addZipFile(zw *zip.Writer, real, name string, info os.FileInfo) error {
	fh, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	fh.Name = filepath.ToSlash(name)
	fh.Method = zip.Store
	dst, err := zw.CreateHeader(fh)
	if err != nil {
		return err
	}
	src, err := os.Open(filepath.Clean(real))
	if err != nil {
		return nil
	}
	defer func() { _ = src.Close() }()
	_, err = io.Copy(dst, src)
	return err
}

func (f *filesModule) handleCompress(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 32<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	rawPaths := req.Paths
	if len(rawPaths) == 0 && req.Path != "" {
		rawPaths = []string{req.Path}
	}
	if len(rawPaths) == 0 || len(rawPaths) > 200 {
		modulekit.Fail(w, http.StatusBadRequest, "paths are required")
		return
	}
	type compressItem struct {
		real string
		info os.FileInfo
		name string
	}
	items := make([]compressItem, 0, len(rawPaths))
	seen := map[string]bool{}
	usedNames := map[string]bool{}
	parent := ""
	for _, raw := range rawPaths {
		real, err := safepath.Resolve(f.roots, raw)
		if err != nil {
			modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
			return
		}
		if f.isRoot(real) {
			modulekit.Fail(w, http.StatusBadRequest, "cannot compress a root")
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
		if parent == "" {
			parent = filepath.Dir(real)
		} else if filepath.Dir(real) != parent {
			modulekit.Fail(w, http.StatusBadRequest, "all items must share the same folder")
			return
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		items = append(items, compressItem{
			real: real,
			info: info,
			name: uniqueZipName(usedNames, filepath.Base(real)),
		})
	}
	baseName := "arquivos"
	if len(items) == 1 {
		baseName = items[0].name
	}
	target, err := safepath.Resolve(f.roots, safepath.UniqueBasename(parent, baseName+".zip"))
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	tmp, err := os.CreateTemp(parent, ".nas-zip-*")
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create archive")
		return
	}
	tmpName := tmp.Name()
	zw := zip.NewWriter(tmp)
	count := 0
	writeErr := error(nil)
	for _, item := range items {
		if err := f.addZipPath(zw, item.real, item.name, item.info, &count); err != nil {
			writeErr = err
			break
		}
	}
	if closeErr := zw.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		modulekit.Fail(w, http.StatusInternalServerError, "could not create archive")
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		modulekit.Fail(w, http.StatusInternalServerError, "could not close archive")
		return
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		modulekit.Fail(w, http.StatusInternalServerError, "could not save archive")
		return
	}
	modulekit.PublishActivity(f.bus, id.User, "files", "compress", items[0].real, "web", modulekit.ClientIP(r), filepath.Base(target))
	modulekit.JSON(w, http.StatusCreated, map[string]any{"ok": true, "path": target})
}

const maxExtractBytes int64 = 8 << 30

func safeArchiveEntryName(name string) (string, bool) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", false
	}
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return "", false
	}
	// Reject Windows volume-style prefixes like C:
	if len(name) >= 2 && name[1] == ':' {
		return "", false
	}
	clean := slashpath.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", false
	}
	if strings.HasPrefix(clean, "/") {
		return "", false
	}
	return clean, true
}

func archiveFormatFromName(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return "tar.gz"
	case strings.HasSuffix(lower, ".tar.bz2") || strings.HasSuffix(lower, ".tbz2"):
		return "tar.bz2"
	case strings.HasSuffix(lower, ".tar"):
		return "tar"
	case strings.HasSuffix(lower, ".zip"):
		return "zip"
	case strings.HasSuffix(lower, ".rar"):
		return "rar"
	case strings.HasSuffix(lower, ".7z") || strings.HasSuffix(lower, ".7zip"):
		return "7z"
	default:
		return ""
	}
}

func extractFolderName(base string) string {
	lower := strings.ToLower(base)
	for _, suffix := range []string{".tar.gz", ".tar.bz2", ".tgz", ".tbz2", ".zip", ".rar", ".7zip", ".7z", ".tar"} {
		if strings.HasSuffix(lower, suffix) {
			name := base[:len(base)-len(suffix)]
			if name != "" && name != "." && name != ".." {
				return name
			}
			return "extraido"
		}
	}
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if name == "" || name == "." || name == ".." {
		return "extraido"
	}
	return name
}

func (f *filesModule) handleExtract(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 16<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	real, err := safepath.Resolve(f.roots, req.Path)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if f.isRoot(real) {
		modulekit.Fail(w, http.StatusBadRequest, "cannot extract a root")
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
	if !info.Mode().IsRegular() {
		modulekit.Fail(w, http.StatusBadRequest, "path is not a file")
		return
	}
	format := archiveFormatFromName(filepath.Base(real))
	if format == "" {
		modulekit.Fail(w, http.StatusBadRequest, "unsupported archive format")
		return
	}
	parent := filepath.Dir(real)
	folderName := extractFolderName(filepath.Base(real))
	dest, err := safepath.Resolve(f.roots, safepath.UniqueBasename(parent, folderName))
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
		return
	}
	if _, err := os.Lstat(dest); err == nil {
		modulekit.Fail(w, http.StatusConflict, "destination already exists")
		return
	}
	tmpDir, err := os.MkdirTemp(parent, ".nas-extract-*")
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create extraction folder")
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	var extractErr error
	switch format {
	case "zip":
		extractErr = f.extractZipArchive(real, tmpDir)
	case "rar":
		extractErr = f.extractRarArchive(real, tmpDir)
	case "7z":
		extractErr = f.extract7zArchive(real, tmpDir)
	case "tar":
		extractErr = f.extractTarArchive(real, tmpDir, "")
	case "tar.gz":
		extractErr = f.extractTarArchive(real, tmpDir, "gz")
	case "tar.bz2":
		extractErr = f.extractTarArchive(real, tmpDir, "bz2")
	default:
		extractErr = fmt.Errorf("unsupported archive format")
	}
	if extractErr != nil {
		status, msg := extractErrorStatus(extractErr)
		modulekit.Fail(w, status, msg)
		return
	}

	if err := os.Rename(tmpDir, dest); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not finish extraction")
		return
	}
	cleanup = false
	modulekit.PublishActivity(f.bus, id.User, "files", "extract", real, "web", modulekit.ClientIP(r), filepath.Base(dest))
	modulekit.JSON(w, http.StatusCreated, map[string]any{"ok": true, "path": dest})
}

type extractLimitError struct {
	msg string
}

func (e extractLimitError) Error() string { return e.msg }

func extractErrorStatus(err error) (int, string) {
	var lim extractLimitError
	if errors.As(err, &lim) {
		return http.StatusRequestEntityTooLarge, lim.msg
	}
	var szErr *sevenzip.ReadError
	if errors.As(err, &szErr) && szErr.Encrypted {
		return http.StatusBadRequest, "archive is password-protected"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, rardecode.ErrArchiveEncrypted),
		errors.Is(err, rardecode.ErrArchivedFileEncrypted),
		errors.Is(err, rardecode.ErrBadPassword):
		return http.StatusBadRequest, "archive is password-protected"
	case strings.Contains(msg, "password"):
		return http.StatusBadRequest, "archive is password-protected"
	case strings.Contains(msg, "encrypted"):
		return http.StatusBadRequest, "encrypted archives are not supported"
	case strings.Contains(msg, "unsafe path"):
		return http.StatusBadRequest, "archive contains an unsafe path"
	case strings.Contains(msg, "unsupported entry type"),
		strings.Contains(msg, "symlink"):
		return http.StatusBadRequest, "archive contains unsupported entry types"
	case strings.Contains(msg, "too many items"):
		return http.StatusRequestEntityTooLarge, "archive has too many items"
	case strings.Contains(msg, "too large"):
		return http.StatusRequestEntityTooLarge, "archive is too large"
	case strings.Contains(msg, "not a valid"),
		strings.Contains(msg, "corrupt"),
		strings.Contains(msg, "unexpected eof"),
		strings.Contains(msg, "checksum"):
		return http.StatusBadRequest, "not a valid or supported archive"
	default:
		return http.StatusBadRequest, "could not extract archive"
	}
}

func (f *filesModule) extractWriteFile(dst string, src io.Reader, total *int64, count *int) error {
	*count++
	if *count > f.cfg.MaxItems {
		return extractLimitError{msg: "archive has too many items"}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create folder: %w", err)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("archive contains duplicate entries")
		}
		return err
	}
	remaining := maxExtractBytes - *total
	if remaining <= 0 {
		_ = out.Close()
		_ = os.Remove(dst)
		return extractLimitError{msg: "archive is too large"}
	}
	written, copyErr := io.Copy(out, io.LimitReader(src, remaining+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || written > remaining {
		_ = os.Remove(dst)
		if written > remaining {
			return extractLimitError{msg: "archive is too large"}
		}
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	*total += written
	return nil
}

func (f *filesModule) extractMkdir(target string) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("create folder: %w", err)
	}
	return nil
}

func (f *filesModule) extractTarget(tmpDir, entryName string) (string, error) {
	name, ok := safeArchiveEntryName(entryName)
	if !ok {
		return "", fmt.Errorf("unsafe path")
	}
	target := filepath.Join(tmpDir, filepath.FromSlash(name))
	if !safepath.Inside(tmpDir, target) || target == tmpDir {
		return "", fmt.Errorf("unsafe path")
	}
	return target, nil
}

func (f *filesModule) extractZipArchive(real, tmpDir string) error {
	zf, err := zip.OpenReader(real)
	if err != nil {
		return fmt.Errorf("not a valid zip archive: %w", err)
	}
	defer func() { _ = zf.Close() }()
	var total int64
	count := 0
	for _, entry := range zf.File {
		if entry.Flags&0x1 != 0 {
			return fmt.Errorf("encrypted archive")
		}
		mode := entry.Mode()
		if mode&(os.ModeSymlink|os.ModeNamedPipe|os.ModeSocket|os.ModeDevice) != 0 {
			return fmt.Errorf("unsupported entry type")
		}
		target, err := f.extractTarget(tmpDir, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() || strings.HasSuffix(entry.Name, "/") {
			if err := f.extractMkdir(target); err != nil {
				return err
			}
			continue
		}
		if entry.UncompressedSize64 > uint64(maxExtractBytes) || total+int64(entry.UncompressedSize64) > maxExtractBytes {
			return extractLimitError{msg: "archive is too large"}
		}
		src, err := entry.Open()
		if err != nil {
			return fmt.Errorf("could not read archive entry: %w", err)
		}
		err = f.extractWriteFile(target, src, &total, &count)
		_ = src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (f *filesModule) extractRarArchive(real, tmpDir string) error {
	rf, err := rardecode.OpenReader(real, rardecode.MaxDictionarySize(1<<30))
	if err != nil {
		return err
	}
	defer func() { _ = rf.Close() }()
	var total int64
	count := 0
	for {
		hdr, err := rf.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.LinkType != rardecode.LinkTypeNone {
			return fmt.Errorf("unsupported entry type")
		}
		target, err := f.extractTarget(tmpDir, hdr.Name)
		if err != nil {
			return err
		}
		if hdr.IsDir {
			if err := f.extractMkdir(target); err != nil {
				return err
			}
			continue
		}
		mode := hdr.Mode()
		if mode&os.ModeSymlink != 0 || !mode.IsRegular() {
			// treat non-regular as unsupported
			if mode.IsDir() {
				if err := f.extractMkdir(target); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("unsupported entry type")
		}
		if hdr.UnPackedSize > maxExtractBytes || total+hdr.UnPackedSize > maxExtractBytes {
			return extractLimitError{msg: "archive is too large"}
		}
		if err := f.extractWriteFile(target, rf, &total, &count); err != nil {
			return err
		}
	}
	return nil
}

func (f *filesModule) extract7zArchive(real, tmpDir string) error {
	zr, err := sevenzip.OpenReader(real)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	var total int64
	count := 0
	for _, file := range zr.File {
		target, err := f.extractTarget(tmpDir, file.Name)
		if err != nil {
			return err
		}
		info := file.FileInfo()
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 || mode&(os.ModeNamedPipe|os.ModeSocket|os.ModeDevice) != 0 {
			return fmt.Errorf("unsupported entry type")
		}
		if info.IsDir() {
			if err := f.extractMkdir(target); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() {
			return fmt.Errorf("unsupported entry type")
		}
		if file.UncompressedSize > uint64(maxExtractBytes) || total+int64(file.UncompressedSize) > maxExtractBytes {
			return extractLimitError{msg: "archive is too large"}
		}
		rc, err := file.Open()
		if err != nil {
			return err
		}
		err = f.extractWriteFile(target, rc, &total, &count)
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (f *filesModule) extractTarArchive(real, tmpDir, compression string) error {
	fh, err := os.Open(real)
	if err != nil {
		return err
	}
	defer func() { _ = fh.Close() }()

	var src io.Reader = fh
	switch compression {
	case "gz":
		gr, err := gzip.NewReader(fh)
		if err != nil {
			return fmt.Errorf("not a valid archive: %w", err)
		}
		defer func() { _ = gr.Close() }()
		src = gr
	case "bz2":
		src = bzip2.NewReader(fh)
	case "":
		// plain tar
	default:
		return fmt.Errorf("unsupported archive format")
	}

	tr := tar.NewReader(src)
	var total int64
	count := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := hdr.Name
		if name == "" {
			continue
		}
		target, err := f.extractTarget(tmpDir, name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := f.extractMkdir(target); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 {
				return fmt.Errorf("not a valid archive")
			}
			if hdr.Size > maxExtractBytes || total+hdr.Size > maxExtractBytes {
				return extractLimitError{msg: "archive is too large"}
			}
			if err := f.extractWriteFile(target, tr, &total, &count); err != nil {
				return err
			}
		case tar.TypeSymlink, tar.TypeLink, tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			return fmt.Errorf("unsupported entry type")
		default:
			// skip unknown pax/global headers etc.
			continue
		}
	}
	return nil
}

func (f *filesModule) handleCopy(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 32<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	if len(req.Paths) == 0 || len(req.Paths) > 200 {
		modulekit.Fail(w, http.StatusBadRequest, "paths are required")
		return
	}
	destDir, err := safepath.Resolve(f.roots, req.DestDir)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "destination is outside the allowed roots")
		return
	}
	if info, err := os.Stat(destDir); err != nil || !info.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "destination must be an existing directory")
		return
	}
	copied := make([]string, 0, len(req.Paths))
	for _, raw := range req.Paths {
		src, err := safepath.Resolve(f.roots, raw)
		if err != nil {
			modulekit.Fail(w, http.StatusBadRequest, "source is outside the allowed roots")
			return
		}
		if f.isRoot(src) {
			modulekit.Fail(w, http.StatusBadRequest, "cannot copy a root")
			return
		}
		if destDir == src || safepath.Inside(src, destDir) {
			modulekit.Fail(w, http.StatusBadRequest, "destination cannot be inside the source")
			return
		}
		info, err := os.Lstat(src)
		if err != nil {
			modulekit.Fail(w, http.StatusNotFound, "source not found")
			return
		}
		if info.Mode()&os.ModeSymlink != 0 {
			modulekit.Fail(w, http.StatusBadRequest, "symlinks are not supported")
			return
		}
		target, err := safepath.Resolve(f.roots, safepath.UniqueBasename(destDir, filepath.Base(src)))
		if err != nil {
			modulekit.Fail(w, http.StatusBadRequest, "path is outside the allowed roots")
			return
		}
		if err := f.copyPath(src, target, info); err != nil {
			modulekit.Fail(w, http.StatusInternalServerError, "could not copy item")
			return
		}
		copied = append(copied, target)
		modulekit.PublishActivity(f.bus, id.User, "files", "copy", src, "web", modulekit.ClientIP(r), target)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "copied": copied})
}

func (f *filesModule) copyPath(src, dst string, info os.FileInfo) error {
	if !info.IsDir() {
		return copyFile(src, dst, info.Mode())
	}
	if err := os.Mkdir(dst, info.Mode().Perm()); err != nil {
		return err
	}
	count := 0
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == src {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			di, err := d.Info()
			if err != nil {
				return nil
			}
			return os.MkdirAll(target, di.Mode().Perm())
		}
		count++
		if count > f.cfg.MaxItems {
			return fmt.Errorf("too many items")
		}
		di, err := d.Info()
		if err != nil {
			return nil
		}
		return copyFile(path, target, di.Mode())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	sh, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = sh.Close() }()
	dh, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(dh, sh); err != nil {
		_ = dh.Close()
		return err
	}
	return dh.Close()
}

func (f *filesModule) handleMove(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req fileOpRequest
	if err := modulekit.DecodeBody(w, r, 32<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	if len(req.Paths) == 0 || len(req.Paths) > 200 {
		modulekit.Fail(w, http.StatusBadRequest, "paths are required")
		return
	}
	destDir, err := safepath.Resolve(f.roots, req.DestDir)
	if err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "destination is outside the allowed roots")
		return
	}
	if info, err := os.Stat(destDir); err != nil || !info.IsDir() {
		modulekit.Fail(w, http.StatusBadRequest, "destination must be an existing directory")
		return
	}
	moved := make([]string, 0, len(req.Paths))
	for _, raw := range req.Paths {
		src, err := safepath.Resolve(f.roots, raw)
		if err != nil {
			modulekit.Fail(w, http.StatusBadRequest, "source is outside the allowed roots")
			return
		}
		if f.isRoot(src) || src == destDir || safepath.Inside(src, destDir) {
			modulekit.Fail(w, http.StatusBadRequest, "invalid move source")
			return
		}
		if _, err := os.Lstat(src); err != nil {
			modulekit.Fail(w, http.StatusNotFound, "source not found")
			return
		}
		target := safepath.UniqueBasename(destDir, filepath.Base(src))
		if err := os.Rename(src, target); err != nil {
			modulekit.Fail(w, http.StatusInternalServerError, "could not move item")
			return
		}
		moved = append(moved, target)
		modulekit.PublishActivity(f.bus, id.User, "files", "move", src, "web", modulekit.ClientIP(r), target)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "moved": moved})
}

func (f *filesModule) isRoot(real string) bool {
	for _, root := range f.roots {
		clean := filepath.Clean(root)
		if filepath.Clean(real) == clean {
			return true
		}
		if rr, err := filepath.EvalSymlinks(clean); err == nil && filepath.Clean(real) == filepath.Clean(rr) {
			return true
		}
	}
	return false
}

func cleanFileName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return "", false
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return "", false
	}
	return name, true
}
