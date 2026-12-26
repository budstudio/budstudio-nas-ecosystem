// Package safepath confines user-supplied paths to configured roots.
package safepath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrOutsideRoot = errors.New("safepath: path outside allowed roots")
	ErrNotFound    = errors.New("safepath: path not found")
)

// CleanRel validates a relative path from the API (no absolute traversal).
func CleanRel(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", errors.New("safepath: empty path")
	}
	clean := filepath.Clean("/" + rel)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return "", errors.New("safepath: invalid path")
	}
	return clean, nil
}

// Resolve resolves p (absolute or relative to a root when rel is true) and
// guarantees the real path is inside one of roots. Symlinks are evaluated;
// for not-yet-existing paths the parent is evaluated.
func Resolve(roots []string, p string) (string, error) {
	if len(roots) == 0 {
		return "", ErrOutsideRoot
	}
	if strings.TrimSpace(p) == "" || strings.ContainsRune(p, 0) {
		return "", errors.New("safepath: empty path")
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", ErrOutsideRoot
	}

	// Lexical guard first: reject obvious traversal before touching disk.
	lexicalOK := false
	for _, r := range roots {
		if Inside(filepath.Clean(r), clean) {
			lexicalOK = true
			break
		}
	}
	if !lexicalOK {
		return "", fmt.Errorf("%w: %s", ErrOutsideRoot, p)
	}

	realRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		rr, err := filepath.EvalSymlinks(filepath.Clean(r))
		if err != nil {
			continue
		}
		realRoots = append(realRoots, rr)
	}
	if len(realRoots) == 0 {
		return "", ErrOutsideRoot
	}

	real := clean
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		real = resolved
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	} else {
		// Resolve the deepest existing ancestor and re-append the rest.
		parent := filepath.Dir(clean)
		base := filepath.Base(clean)
		resolvedParent, perr := filepath.EvalSymlinks(parent)
		if perr != nil {
			return "", ErrNotFound
		}
		real = filepath.Join(resolvedParent, base)
	}

	for _, root := range realRoots {
		if Inside(root, real) {
			return real, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrOutsideRoot, p)
}

// Inside reports whether path equals root or is below it.
func Inside(root, path string) bool {
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

// UniqueBasename avoids collisions such as "a/file (1).mp4".
func UniqueBasename(dir, name string) string {
	candidate := filepath.Join(dir, name)
	if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, os.Getpid(), ext))
}
