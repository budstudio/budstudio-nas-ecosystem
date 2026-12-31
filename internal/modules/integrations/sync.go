package integrations

import (
	"context"
	"crypto/md5" // #nosec G501 -- Drive exposes MD5 checksums for change detection.
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/safepath"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/hash"
	"github.com/rclone/rclone/fs/operations"
)

type taskRunner struct {
	cancel  context.CancelFunc
	trigger chan struct{}
	done    chan struct{}
}

type syncManager struct {
	m       *Module
	mu      sync.Mutex
	runners map[string]*taskRunner
	parent  context.Context
}

func newSyncManager(m *Module) *syncManager {
	return &syncManager{m: m, runners: map[string]*taskRunner{}, parent: context.Background()}
}

// start resumes any tasks that were running before a restart.
func (sm *syncManager) start(ctx context.Context) {
	sm.mu.Lock()
	sm.parent = ctx
	sm.mu.Unlock()
	tasks, err := sm.m.store.ListTasks()
	if err != nil {
		sm.m.log.Warn("integrations: cannot list tasks on start", "err", err)
		return
	}
	for _, t := range tasks {
		if t.Status == "running" {
			sm.startTask(t)
		}
	}
}

func (sm *syncManager) stopAll() {
	sm.mu.Lock()
	ids := make([]string, 0, len(sm.runners))
	for id := range sm.runners {
		ids = append(ids, id)
	}
	sm.mu.Unlock()
	for _, id := range ids {
		sm.stopTask(id)
	}
}

func (sm *syncManager) startTask(task *SyncTask) {
	sm.mu.Lock()
	if _, ok := sm.runners[task.ID]; ok {
		sm.mu.Unlock()
		sm.triggerTask(task.ID)
		return
	}
	ctx, cancel := context.WithCancel(sm.parent)
	runner := &taskRunner{cancel: cancel, trigger: make(chan struct{}, 1), done: make(chan struct{})}
	sm.runners[task.ID] = runner
	sm.mu.Unlock()

	go sm.loop(ctx, task.ID, runner)
}

func (sm *syncManager) stopTask(id string) {
	sm.mu.Lock()
	runner, ok := sm.runners[id]
	if ok {
		delete(sm.runners, id)
	}
	sm.mu.Unlock()
	if !ok {
		return
	}
	runner.cancel()
	select {
	case <-runner.done:
	case <-time.After(10 * time.Second):
	}
}

func (sm *syncManager) triggerTask(id string) {
	sm.mu.Lock()
	runner, ok := sm.runners[id]
	sm.mu.Unlock()
	if !ok {
		return
	}
	select {
	case runner.trigger <- struct{}{}:
	default:
	}
}

func (sm *syncManager) loop(ctx context.Context, taskID string, runner *taskRunner) {
	defer close(runner.done)
	sm.runCycle(ctx, taskID)
	for {
		task, err := sm.m.store.GetTask(taskID)
		if err != nil {
			return
		}
		interval := time.Duration(task.Debounce) * time.Second
		if interval < 2*time.Second {
			interval = 2 * time.Second
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-runner.trigger:
			timer.Stop()
		case <-timer.C:
		}
		sm.runCycle(ctx, taskID)
	}
}

func (sm *syncManager) runCycle(ctx context.Context, taskID string) {
	task, err := sm.m.store.GetTask(taskID)
	if err != nil {
		return
	}
	sm.m.store.InsertLog(taskID, "info", "iniciando ciclo de sincronização")
	if err := sm.runOnce(ctx, task); err != nil {
		if ctx.Err() != nil {
			return
		}
		msg := err.Error()
		sm.m.store.InsertLog(taskID, "error", msg)
		_ = sm.m.store.UpdateTaskStatus(taskID, "error", msg, "")
		sm.m.store.UpdateAccountSync(task.AccountID, nowRFC3339(), msg)
		sm.m.publish(EventTaskError, map[string]any{"task_id": taskID, "error": msg})
		return
	}
	_ = sm.m.store.UpdateTaskStatus(taskID, "running", "", nowRFC3339())
	sm.m.store.UpdateAccountSync(task.AccountID, nowRFC3339(), "")
	sm.m.publish(EventTaskFinished, map[string]any{"task_id": taskID})
}

type localFile struct {
	abs   string
	rel   string
	name  string
	size  int64
	mtime time.Time
	md5   string
}

type remoteFile struct {
	rel        string
	remotePath string
	size       int64
	mtime      time.Time
	md5        string
	id         string
}

// safeJoinRoot resolves a relative path inside the validated local root and
// refuses traversal and symlink escapes.
func (sm *syncManager) safeJoinRoot(root, rel string) (string, error) {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".." {
			return "", ErrPathOutsideRoot
		}
	}
	cleanRel := filepath.Clean("/" + rel)
	cleanRel = strings.TrimPrefix(cleanRel, string(filepath.Separator))
	if cleanRel == "" || cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, "../") {
		return "", ErrPathOutsideRoot
	}
	target := filepath.Join(root, cleanRel)
	if !safepath.Inside(root, target) {
		return "", ErrPathOutsideRoot
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", err
	}
	resolved, err := safepath.Resolve(sm.m.cfg.LocalRoots, target)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPathOutsideRoot, err)
	}
	return resolved, nil
}

func (sm *syncManager) validateLocalRoot(raw string) (string, error) {
	root, err := safepath.Resolve(sm.m.cfg.LocalRoots, strings.TrimSpace(raw))
	if err != nil {
		return "", ErrPathOutsideRoot
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", errors.New("local root must be an existing directory")
	}
	return root, nil
}

// remoteOptions maps task settings to rclone drive options.
func remoteOptions(task *SyncTask) map[string]string {
	opts := map[string]string{
		"skip_gdocs": "true",
		"use_trash":  "false",
	}
	if task.DocHandling == "export_office_pdf" {
		opts["skip_gdocs"] = "false"
	}
	return opts
}

func (sm *syncManager) runOnce(ctx context.Context, task *SyncTask) error {
	root, err := sm.validateLocalRoot(task.LocalRoot)
	if err != nil {
		return err
	}
	account, err := sm.m.store.GetAccount(task.AccountID)
	if err != nil {
		return err
	}
	remoteFs, err := sm.m.openRemote(ctx, account, "", remoteOptions(task))
	if err != nil {
		return fmt.Errorf("abrir remote rclone: %w", err)
	}
	localFs, err := openLocalFs(ctx, root)
	if err != nil {
		return fmt.Errorf("abrir filesystem local: %w", err)
	}

	localFiles, err := sm.scanLocal(root, task)
	if err != nil {
		return err
	}
	remoteFiles := map[string]*remoteFile{}
	remotePrefix := cleanRemoteRoot(task.RemoteRoot)
	if err := sm.scanRemote(ctx, remoteFs, task, remotePrefix, remoteFiles); err != nil {
		return fmt.Errorf("listando arquivos remotos via rclone: %w", err)
	}

	keys := make([]string, 0, len(localFiles)+len(remoteFiles))
	seen := map[string]bool{}
	for k := range localFiles {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for k := range remoteFiles {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	doUpload := task.Direction != "download_only"
	doDownload := task.Direction != "upload_only"

	for _, rel := range keys {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lf, hasLocal := localFiles[rel]
		rf, hasRemote := remoteFiles[rel]
		item, err := sm.m.store.GetItem(task.ID, rel)
		if err != nil {
			return err
		}

		switch {
		case hasLocal && !hasRemote:
			if !doUpload {
				continue
			}
			if item != nil && item.RemoteID != "" && task.Direction == "bidirectional" {
				if lf.md5 == item.MD5 {
					// Remote deletion propagated locally.
					if err := os.Remove(lf.abs); err == nil {
						_ = sm.m.store.DeleteItem(task.ID, rel)
						sm.m.store.InsertLog(task.ID, "info", "removido localmente: "+rel)
					}
					continue
				}
			}
			if err := sm.uploadFile(ctx, remoteFs, localFs, task, lf); err != nil {
				sm.m.store.InsertLog(task.ID, "error", "upload "+rel+": "+err.Error())
				continue
			}
			sm.m.store.InsertLog(task.ID, "info", "enviado: "+rel)

		case !hasLocal && hasRemote:
			if !doDownload {
				continue
			}
			if item != nil && item.RemoteID != "" && task.Direction == "bidirectional" {
				// Local file was deleted: propagate deletion if remote is unchanged.
				if remoteMatchesItem(rf, item) {
					if err := sm.deleteRemote(ctx, remoteFs, rf.remotePath); err == nil {
						_ = sm.m.store.DeleteItem(task.ID, rel)
						sm.m.store.InsertLog(task.ID, "info", "removido no remoto: "+rel)
						continue
					}
				}
			}
			if err := sm.downloadFile(ctx, remoteFs, task, root, rf, item); err != nil {
				sm.m.store.InsertLog(task.ID, "error", "download "+rel+": "+err.Error())
				continue
			}
			sm.m.store.InsertLog(task.ID, "info", "baixado: "+rel)

		case hasLocal && hasRemote:
			localChanged, remoteChanged := sm.changedFlags(task, lf, rf, item)
			if !localChanged && !remoteChanged {
				continue
			}
			if localChanged && remoteChanged {
				switch task.Resolution {
				case "remote_wins":
					if err := sm.downloadFile(ctx, remoteFs, task, root, rf, item); err == nil {
						sm.m.store.InsertLog(task.ID, "info", "conflito (remoto venceu): "+rel)
					}
				case "local_wins":
					if err := sm.uploadFile(ctx, remoteFs, localFs, task, lf); err == nil {
						sm.m.store.InsertLog(task.ID, "info", "conflito (local venceu): "+rel)
					}
				default: // keep_both
					conflictRel := conflictName(rel, time.Now())
					conflictRF := *rf
					conflictRF.rel = conflictRel
					conflictLF := *lf
					conflictLF.rel = conflictRel
					if err := sm.downloadFile(ctx, remoteFs, task, root, &conflictRF, nil); err == nil {
						_ = sm.uploadFile(ctx, remoteFs, localFs, task, &conflictLF)
						sm.m.store.InsertLog(task.ID, "info", "conflito preservado como: "+conflictRel)
					}
				}
				continue
			}
			if localChanged {
				if doUpload {
					if err := sm.uploadFile(ctx, remoteFs, localFs, task, lf); err == nil {
						sm.m.store.InsertLog(task.ID, "info", "atualizado no remoto: "+rel)
					} else {
						sm.m.store.InsertLog(task.ID, "error", "upload "+rel+": "+err.Error())
					}
				} else if doDownload {
					if err := sm.downloadFile(ctx, remoteFs, task, root, rf, item); err != nil {
						sm.m.store.InsertLog(task.ID, "error", "download "+rel+": "+err.Error())
					}
				}
				continue
			}
			// remoteChanged
			if doDownload {
				if err := sm.downloadFile(ctx, remoteFs, task, root, rf, item); err == nil {
					sm.m.store.InsertLog(task.ID, "info", "atualizado localmente: "+rel)
				} else {
					sm.m.store.InsertLog(task.ID, "error", "download "+rel+": "+err.Error())
				}
			} else if doUpload {
				if err := sm.uploadFile(ctx, remoteFs, localFs, task, lf); err != nil {
					sm.m.store.InsertLog(task.ID, "error", "upload "+rel+": "+err.Error())
				}
			}
		}
	}
	return nil
}

func (sm *syncManager) changedFlags(task *SyncTask, lf *localFile, rf *remoteFile, item *SyncItem) (localChanged, remoteChanged bool) {
	if item == nil {
		// First time we see this pair: equal content means already synced.
		if lf.size == rf.size && rf.md5 != "" && lf.md5 == rf.md5 {
			return false, false
		}
		if task.Direction == "upload_only" {
			return true, false
		}
		if task.Direction == "download_only" {
			return false, true
		}
		if rf.mtime.After(lf.mtime) {
			return false, true
		}
		return true, false
	}
	localChanged = lf.md5 != item.MD5
	remoteChanged = !remoteMatchesItem(rf, item)
	return localChanged, remoteChanged
}

func remoteMatchesItem(remote *remoteFile, item *SyncItem) bool {
	if item == nil {
		return false
	}
	if remote.md5 != "" && item.MD5 != "" {
		return remote.md5 == item.MD5
	}
	if item.RemoteMTime != 0 {
		return remote.mtime.Unix() == item.RemoteMTime
	}
	return false
}

func conflictName(rel string, now time.Time) string {
	ext := filepath.Ext(rel)
	base := strings.TrimSuffix(rel, ext)
	return fmt.Sprintf("%s_conflict_%s%s", base, now.Format("20060102-150405"), ext)
}

func isJunkName(name string) bool {
	lower := strings.ToLower(name)
	if lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini" {
		return true
	}
	if strings.HasPrefix(name, "~$") {
		return true
	}
	return strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".part") || strings.HasSuffix(lower, ".crdownload")
}

func matchAny(patterns []string, name, rel string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, name); ok {
			return true
		}
		if ok, _ := filepath.Match(p, rel); ok {
			return true
		}
	}
	return false
}

func (sm *syncManager) allowed(task *SyncTask, name, rel string, size int64) bool {
	if isJunkName(name) {
		return false
	}
	if task.MaxFileSize > 0 && size > task.MaxFileSize {
		return false
	}
	if matchAny(task.DenyPatterns, name, rel) {
		return false
	}
	if len(task.AllowPatterns) > 0 && !matchAny(task.AllowPatterns, name, rel) {
		return false
	}
	return true
}

func fileMD5(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := md5.New() // #nosec G401 -- compatibility with Drive checksums.
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (sm *syncManager) scanLocal(root string, task *SyncTask) (map[string]*localFile, error) {
	out := map[string]*localFile{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if isJunkName(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		if !sm.allowed(task, d.Name(), rel, info.Size()) {
			return nil
		}
		sum, md5Err := fileMD5(path)
		if md5Err != nil {
			return nil
		}
		out[rel] = &localFile{
			abs: path, rel: rel, name: d.Name(), size: info.Size(), mtime: info.ModTime(), md5: sum,
		}
		return nil
	})
	return out, err
}

// scanRemote walks a remote directory tree through rclone.
func (sm *syncManager) scanRemote(ctx context.Context, remoteFs fs.Fs, task *SyncTask, dir string, out map[string]*remoteFile) error {
	entries, err := remoteFs.List(rcloneContext(ctx), dir)
	if err != nil {
		if errors.Is(err, fs.ErrorDirNotFound) {
			return nil
		}
		return err
	}
	rootPrefix := cleanRemoteRoot(task.RemoteRoot)
	for _, entry := range entries {
		remotePath := cleanRemoteSubpath(entry.Remote())
		if _, isDir := entry.(fs.Directory); isDir {
			if isJunkName(path.Base(remotePath)) {
				continue
			}
			if err := sm.scanRemote(ctx, remoteFs, task, remotePath, out); err != nil {
				return err
			}
			continue
		}
		obj, ok := entry.(fs.Object)
		if !ok {
			continue
		}
		rel := remotePath
		if rootPrefix != "" {
			rel = strings.TrimPrefix(remotePath, rootPrefix+"/")
		}
		if rel == "" || strings.HasPrefix(rel, "../") {
			continue
		}
		name := path.Base(rel)
		if !sm.allowed(task, name, rel, obj.Size()) {
			continue
		}
		info := &remoteFile{
			rel:        rel,
			remotePath: remotePath,
			size:       obj.Size(),
			mtime:      obj.ModTime(rcloneContext(ctx)),
		}
		if sum, hashErr := obj.Hash(rcloneContext(ctx), hash.MD5); hashErr == nil {
			info.md5 = sum
		}
		if ider, ok := obj.(fs.IDer); ok {
			info.id = ider.ID()
		}
		out[rel] = info
	}
	return nil
}

func (sm *syncManager) uploadFile(ctx context.Context, remoteFs, localFs fs.Fs, task *SyncTask, lf *localFile) error {
	remotePath := joinRemote(task.RemoteRoot, lf.rel)
	opCtx := rcloneContext(ctx)
	if err := operations.CopyFile(opCtx, remoteFs, localFs, remotePath, lf.rel); err != nil {
		return fmt.Errorf("rclone copy: %w", err)
	}
	obj, err := remoteFs.NewObject(opCtx, remotePath)
	if err != nil {
		return fmt.Errorf("rclone new object: %w", err)
	}
	remoteID := remotePath
	if ider, ok := obj.(fs.IDer); ok && ider.ID() != "" {
		remoteID = ider.ID()
	}
	return sm.m.store.UpsertItem(&SyncItem{
		ID:           newItemID(task.ID, lf.rel),
		TaskID:       task.ID,
		LocalRelPath: lf.rel,
		RemoteID:     remoteID,
		MD5:          lf.md5,
		LocalMTime:   lf.mtime.Unix(),
		RemoteMTime:  obj.ModTime(opCtx).Unix(),
		Size:         lf.size,
		Status:       "synced",
	})
}

func (sm *syncManager) downloadFile(ctx context.Context, remoteFs fs.Fs, task *SyncTask, root string, rf *remoteFile, item *SyncItem) error {
	target, err := sm.safeJoinRoot(root, rf.rel)
	if err != nil {
		return err
	}
	opCtx := rcloneContext(ctx)
	obj, err := remoteFs.NewObject(opCtx, rf.remotePath)
	if err != nil {
		return fmt.Errorf("rclone new object: %w", err)
	}
	body, err := obj.Open(opCtx)
	if err != nil {
		return fmt.Errorf("rclone open: %w", err)
	}
	defer func() { _ = body.Close() }()

	tmp, err := os.CreateTemp(filepath.Dir(target), ".nas-sync-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := io.Copy(tmp, body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o640); err != nil {
		return err
	}
	if !rf.mtime.IsZero() {
		_ = os.Chtimes(tmpName, rf.mtime, rf.mtime)
	}
	// Re-check the path after the temp file exists to block symlink swaps.
	if _, err := safepath.Resolve(sm.m.cfg.LocalRoots, target); err != nil {
		return ErrPathOutsideRoot
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	sum, err := fileMD5(target)
	if err != nil {
		return err
	}
	st, _ := os.Stat(target)
	var size int64
	var localMTime int64
	if st != nil {
		size = st.Size()
		localMTime = st.ModTime().Unix()
	}
	remoteID := rf.remotePath
	if item != nil && item.RemoteID != "" {
		remoteID = item.RemoteID
	}
	return sm.m.store.UpsertItem(&SyncItem{
		ID:           newItemID(task.ID, rf.rel),
		TaskID:       task.ID,
		LocalRelPath: rf.rel,
		RemoteID:     remoteID,
		MD5:          sum,
		LocalMTime:   localMTime,
		RemoteMTime:  rf.mtime.Unix(),
		Size:         size,
		Status:       "synced",
	})
}

func (sm *syncManager) deleteRemote(ctx context.Context, remoteFs fs.Fs, remotePath string) error {
	opCtx := rcloneContext(ctx)
	obj, err := remoteFs.NewObject(opCtx, remotePath)
	if err != nil {
		if errors.Is(err, fs.ErrorObjectNotFound) {
			return nil
		}
		return err
	}
	if err := operations.DeleteFile(opCtx, obj); err != nil {
		return fmt.Errorf("rclone delete: %w", err)
	}
	return nil
}

func newItemID(taskID, rel string) string {
	sum := md5.Sum([]byte(taskID + "\x00" + rel)) // #nosec G401 -- stable local row key.
	return hex.EncodeToString(sum[:])
}
