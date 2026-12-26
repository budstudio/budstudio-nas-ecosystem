package permissions

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, required string
		want              bool
	}{
		{"*", "files:write", true},
		{"network:read", "network:read", true},
		{"network:read", "network:write", false},
		{"network:*", "network:write", true},
		{"*:admin", "files:admin", true},
		{"*:read", "files:write", false},
		{"files", "files:read", false},
		{"storage:*", "network:*", false},
	}
	for _, c := range cases {
		if got := Match(c.pattern, c.required); got != c.want {
			t.Errorf("Match(%q,%q)=%v want %v", c.pattern, c.required, got, c.want)
		}
	}
}

func TestDefaultDeny(t *testing.T) {
	p := Default()
	if p.CanGroups([]string{"users"}, "dashboard:read") {
		t.Fatal("empty policy must deny")
	}
}

func TestLoadAndMerge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "permissions.json")
	body := `{"groups":{"users":["dashboard:read","network:read"],"admin":["*"],"dup":["dashboard:read"]}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	perms := p.PermissionsFor([]string{"users", "dup"})
	if len(perms) != 2 {
		t.Fatalf("expected dedup, got %v", perms)
	}
	if !p.CanGroups([]string{"admin"}, "files:admin") {
		t.Fatal("admin wildcard failed")
	}
	if p.CanGroups([]string{"users"}, "files:write") {
		t.Fatal("users must not write files")
	}
}

func TestLoadMissingIsDeny(t *testing.T) {
	p, err := Load(filepath.Join(t.TempDir(), "absent.json"))
	if err != ErrNoPolicy {
		t.Fatalf("err=%v", err)
	}
	if p.CanGroups([]string{"openmediavault-admin"}, "dashboard:read") {
		t.Fatal("missing policy must deny")
	}
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "permissions.json")
	p := &Policy{Groups: map[string][]string{"users": {"dashboard:read"}}}
	if err := p.WriteAtomic(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.CanGroups([]string{"users"}, "dashboard:read") {
		t.Fatal("roundtrip lost data")
	}
}
