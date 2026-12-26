package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveInside(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a", "file.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Resolve([]string{root}, file)
	if err != nil {
		t.Fatal(err)
	}
	if got != file {
		t.Fatalf("got %q want %q", got, file)
	}
}

func TestResolveTraversal(t *testing.T) {
	root := t.TempDir()
	_, err := Resolve([]string{root}, filepath.Join(root, "..", "etc", "passwd"))
	if !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("want outside root, got %v", err)
	}
	if _, err := Resolve([]string{root}, "relative/file"); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("relative must be rejected, got %v", err)
	}
	if _, err := Resolve(nil, "/etc/passwd"); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("no roots must deny, got %v", err)
	}
}

func TestResolveSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if _, err := Resolve([]string{root}, filepath.Join(link, "secret")); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("symlink escape allowed: %v", err)
	}
}

func TestResolveExistingInsideSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "alias")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	got, err := Resolve([]string{root}, filepath.Join(link, "f"))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(target, "f") {
		t.Fatalf("got %q", got)
	}
}

func TestCleanRel(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "/", "\x00"} {
		if _, err := CleanRel(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	got, err := CleanRel("/srv/dir/../file")
	if err != nil || got != "srv/file" {
		t.Fatalf("got %q %v", got, err)
	}
}
