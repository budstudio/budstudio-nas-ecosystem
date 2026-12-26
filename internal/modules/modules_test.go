package modules

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDir(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "network.json", `{"id":"network","version":"1.0.0","name":"Rede","icon":"network","route":"/network","api_base":"/api/network","socket":"/run/nas-network/api.sock","required_permission":"network:read","health":"/healthz"}`)
	write(t, dir, "storage.json", `{"id":"storage","version":"1.0.0","name":"Storage","icon":"hard-drive","route":"/storage","api_base":"/api/storage","socket":"/run/nas-storage/api.sock","required_permission":"storage:read","health":"/healthz","order":2}`)
	write(t, dir, "bad.json", `{"id":"Bad Id","version":"1","name":"x","route":"/x","api_base":"/api/x","socket":"rel","required_permission":"x","health":"/z"}`)

	list, errs := LoadDir(dir)
	if len(list) != 2 {
		t.Fatalf("want 2 modules, got %d (%v)", len(list), errs)
	}
	if len(errs) != 1 {
		t.Fatalf("want 1 error, got %v", errs)
	}
	if list[0].ID != "network" {
		t.Fatalf("sort order wrong: %+v", list)
	}
	if _, ok := Find(list, "storage"); !ok {
		t.Fatal("Find failed")
	}
}

func TestValidate(t *testing.T) {
	m := Manifest{ID: "files", Version: "1", Name: "Files", Route: "/files", APIBase: "/api/files", Socket: "/run/x.sock", RequiredPermission: "files:read", Health: "/healthz"}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Socket = "relative.sock"
	if err := m.Validate(); err == nil {
		t.Fatal("expected socket validation error")
	}
}

func TestLoadDirMissing(t *testing.T) {
	list, errs := LoadDir(filepath.Join(t.TempDir(), "nope"))
	if list != nil || errs != nil {
		t.Fatalf("missing dir must be empty, got %v %v", list, errs)
	}
}
