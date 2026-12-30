package nasmods

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

func TestParseSMBConfig(t *testing.T) {
	conf := `
[global]
   workgroup = WORKGROUP
[printers]
   path = /var/spool/samba
[midia]
   path = /srv/share/midia
   comment = Filmes e series
   read only = yes
   browseable = yes
[publico]
   path = /srv/share/publico
   writeable = yes
   browseable = no
[quebrado]
   comment = sem path
`
	shares := parseSMBConfig(conf)
	if len(shares) != 2 {
		t.Fatalf("got %d shares: %+v", len(shares), shares)
	}
	if shares[0].Name != "midia" || shares[0].Path != "/srv/share/midia" || !shares[0].ReadOnly || !shares[0].Browseable {
		t.Fatalf("bad midia share: %+v", shares[0])
	}
	if shares[1].Name != "publico" || shares[1].ReadOnly || shares[1].Browseable {
		t.Fatalf("bad publico share: %+v", shares[1])
	}
}

func TestBuildSharesOnlineAndUsage(t *testing.T) {
	root := t.TempDir()
	share := filepath.Join(root, "midia")
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(root, "smb.conf")
	body := "[midia]\n path = " + share + "\n read only = yes\n"
	if err := os.WriteFile(conf, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	shares := buildShares(conf, nil)
	if len(shares) != 1 || !shares[0].Online || shares[0].Usage == nil || shares[0].Usage.Total == 0 {
		t.Fatalf("bad share view: %+v", shares)
	}
}

func TestActivitySambaAndIngest(t *testing.T) {
	o, _ := testOptions(t)
	mod, err := newActivity(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	line := `Dec 29 10:00:00 nas smbd_audit: alice|192.168.1.50|note|midia|open|ok|r|/Filmes/a.mkv`
	mod.recordSambaLine(line)
	mod.insertEvent(1, "bob", "auth", "login", "", "web", "10.0.0.2", "login web")
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)

	_, alice := request(t, ts.URL+"/events", http.MethodGet, caller{"alice", "activity:read"}, nil)
	list, _ := alice["events"].([]any)
	if len(list) != 1 {
		t.Fatalf("alice events: %v", alice)
	}
	ev, _ := list[0].(map[string]any)
	if ev["action"] != "open" || ev["user"] != "alice" || ev["client"] != "192.168.1.50" || !strings.Contains(ev["path"].(string), "//midia/") {
		t.Fatalf("bad samba event: %v", ev)
	}
	_, all := request(t, ts.URL+"/events?all=1", http.MethodGet, caller{"admin", "*"}, nil)
	if l, _ := all["events"].([]any); len(l) != 2 {
		t.Fatalf("admin should see all events: %v", all)
	}
	_, filtered := request(t, ts.URL+"/events?all=1&user=bob&kind=auth", http.MethodGet, caller{"admin", "*"}, nil)
	if l, _ := filtered["events"].([]any); len(l) != 1 {
		t.Fatalf("filters failed: %v", filtered)
	}
	// Ingest needs activity:write.
	body := map[string]any{"user": "alice", "kind": "files", "action": "mkdir", "path": "/srv/x"}
	if resp, _ := request(t, ts.URL+"/events", http.MethodPost, caller{"alice", "activity:read"}, body); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("ingest without write: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/events", http.MethodPost, caller{"core", "activity:write"}, body); resp.StatusCode != http.StatusCreated {
		t.Fatalf("ingest with write: %d", resp.StatusCode)
	}
	_, summary := request(t, ts.URL+"/summary", http.MethodGet, caller{"alice", "activity:read"}, nil)
	if summary["total"].(float64) != 2 {
		t.Fatalf("alice summary total should count own events only: %v", summary)
	}
}

func TestFilesBrowseAndOperations(t *testing.T) {
	o, root := testOptions(t)
	share := filepath.Join(root, "share")
	if err := os.MkdirAll(filepath.Join(share, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(share, "docs", "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, o, "files.json", `{"roots":["`+share+`"]}`)
	mod, err := newFiles(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)
	user := caller{"bob", "files:read,files:write"}

	_, roots := request(t, ts.URL+"/browse", http.MethodGet, user, nil)
	rootEntries, _ := roots["entries"].([]any)
	foundRoot := false
	for _, item := range rootEntries {
		entry, _ := item.(map[string]any)
		if entry["path"] == share {
			foundRoot = true
			if entry["label"] != "share" {
				t.Fatalf("root missing label: %v", entry)
			}
		}
	}
	if !foundRoot {
		t.Fatalf("configured root missing: %v", roots)
	}
	if err := os.WriteFile(filepath.Join(share, "docs", ".hidden"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, listing := request(t, ts.URL+"/browse?path="+filepath.Join(share, "docs"), http.MethodGet, user, nil)
	entries, _ := listing["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("dir browse: %v", listing)
	}
	if resp, _ := request(t, ts.URL+"/browse?path=/etc", http.MethodGet, user, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal browse should fail: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/raw?path=/etc/passwd", http.MethodGet, user, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal raw should fail: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/raw?path="+filepath.Join(share, "docs", "a.txt"), http.MethodGet, user, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("raw file: %d", resp.StatusCode)
	}

	doWrite := func(target string, body string, headers bool) int {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/write?path="+url.QueryEscape(target), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if headers {
			req.Header.Set("X-NAS-User", user.user)
			req.Header.Set("X-NAS-Groups", "users")
			req.Header.Set("X-NAS-Permissions", user.perms)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	aFile := filepath.Join(share, "docs", "a.txt")
	if status := doWrite(aFile, "updated", true); status != http.StatusOK {
		t.Fatalf("write file: %d", status)
	}
	if got, _ := os.ReadFile(aFile); string(got) != "updated" {
		t.Fatalf("write content: %q", got)
	}
	if status := doWrite("/etc/passwd", "x", true); status != http.StatusBadRequest {
		t.Fatalf("write traversal should fail: %d", status)
	}
	if status := doWrite(aFile, "x", false); status != http.StatusUnauthorized {
		t.Fatalf("write without identity should fail: %d", status)
	}
	link := filepath.Join(share, "docs", "link.txt")
	if err := os.Symlink(filepath.Join(root, "outside.txt"), link); err != nil {
		t.Fatal(err)
	}
	if status := doWrite(link, "x", true); status != http.StatusBadRequest {
		t.Fatalf("write symlink should fail: %d", status)
	}

	if resp, _ := request(t, ts.URL+"/mkdir", http.MethodPost, user, map[string]any{"path": share, "name": "novo"}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("mkdir: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/mkdir", http.MethodPost, user, map[string]any{"path": share, "name": "../fora"}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("mkdir traversal should fail: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/rename", http.MethodPost, user, map[string]any{"path": filepath.Join(share, "novo"), "name": "renomeado"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{"path": share}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("root delete should fail: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{"path": filepath.Join(share, "renomeado")}); resp.StatusCode != http.StatusOK {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(share, ".recycle", "bob")); err != nil {
		t.Fatalf("recycle dir missing: %v", err)
	}
}

func TestBuildArraysAndDisksWithUsage(t *testing.T) {
	root := t.TempDir()
	mounts := []sysinfo.Mount{{Device: "/dev/md0", Mountpoint: root, FSType: "xfs"}}
	disks := []sysinfo.BlockDevice{
		{Name: "sdb", Model: "Disk A", SizeBytes: 2 << 40, Rotational: true, Type: "HDD"},
		{Name: "sdc", Model: "Disk B", SizeBytes: 2 << 40, Rotational: true, Type: "HDD"},
		{Name: "sdd", Model: "Disk C", SizeBytes: 2 << 40, Rotational: false, Type: "SSD"},
	}
	arrays := []sysinfo.RAIDArray{{
		Name: "md0", Level: "raid5", State: "active", Members: []string{"sdb", "sdc", "sdd"},
		MemberDetails: []sysinfo.RAIDMember{{Name: "sdb", Slot: 0, State: "active"}, {Name: "sdc", Slot: 1, State: "active"}, {Name: "sdd", Slot: 2, State: "faulty"}},
		Expected:      3, Active: 2, SizeBytes: 4 << 40,
	}}
	rates := map[string]sysinfo.DiskIO{"sdb": {ReadBytes: 100, WriteBytes: 50}}
	av := buildArrays(arrays, mounts, disks, rates)
	if len(av) != 1 || av[0].Usage == nil || !av[0].Online || !av[0].Degraded || av[0].Mount != root {
		t.Fatalf("bad array view: %+v", av)
	}
	if len(av[0].MemberDetails) != 3 || av[0].MemberDetails[2].State != "faulty" || av[0].MemberDetails[0].Model != "Disk A" || av[0].MemberDetails[0].ReadBps != 100 {
		t.Fatalf("bad member details: %+v", av[0].MemberDetails)
	}
	dv := buildDisks(disks, arrays, rates)
	if len(dv) != 3 {
		t.Fatalf("got %d disks: %+v", len(dv), dv)
	}
	if dv[0].Name != "sdb" || dv[0].Status != "degraded" || len(dv[0].Arrays) != 1 || dv[0].Arrays[0] != "md0" {
		t.Fatalf("bad disk view: %+v", dv[0])
	}
	if dv[0].Type != "HDD" || dv[2].Type != "SSD" {
		t.Fatalf("bad disk types: %+v", dv)
	}
}

func TestStorageSummaryShape(t *testing.T) {
	o, root := testOptions(t)
	share := filepath.Join(root, "share")
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(root, "smb.conf")
	if err := os.WriteFile(conf, []byte("[share]\n path = "+share+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, o, "storage.json", `{"mounts":["`+share+`"],"include_root":false,"smb_conf":"`+conf+`"}`)
	mod, err := newStorage(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)
	user := caller{"bob", "storage:read"}
	resp, summary := request(t, ts.URL+"/summary", http.MethodGet, user, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("summary: %d", resp.StatusCode)
	}
	for _, key := range []string{"volumes", "arrays", "disks", "shares", "system"} {
		if _, ok := summary[key]; !ok {
			t.Fatalf("summary missing %s: %v", key, summary)
		}
	}
	shares, _ := summary["shares"].([]any)
	if len(shares) != 1 {
		t.Fatalf("summary shares: %v", summary)
	}
	for _, path := range []string{"/arrays", "/disks", "/shares"} {
		if resp, _ := request(t, ts.URL+path, http.MethodGet, user, nil); resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
	}
}
