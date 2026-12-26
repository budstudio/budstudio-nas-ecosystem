package nasmods

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
)

func testOptions(t *testing.T) (Options, string) {
	t.Helper()
	root := t.TempDir()
	etc := filepath.Join(root, "etc")
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o750); err != nil {
		t.Fatal(err)
	}
	return Options{
		EtcDir: etc, StateDir: state, RunDir: filepath.Join(root, "run"),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, root
}

func writeConfig(t *testing.T, o Options, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(o.EtcDir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

type caller struct {
	user  string
	perms string
}

func request(t *testing.T, url, method string, c caller, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-NAS-User", c.user)
	req.Header.Set("X-NAS-Groups", "users")
	req.Header.Set("X-NAS-Permissions", c.perms)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func TestFilesLinksTraversalAndOwnership(t *testing.T) {
	o, root := testOptions(t)
	share := filepath.Join(root, "share")
	if err := os.MkdirAll(filepath.Join(share, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(share, "dir", "movie.mkv")
	if err := os.WriteFile(file, bytes.Repeat([]byte("x"), 100), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, o, "files.json", `{"roots":["`+share+`"],"default_ttl_hours":24,"max_ttl_hours":720}`)

	mod, err := newFiles(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)

	owner := caller{"bob", "files:read,files:write"}
	other := caller{"alice", "files:read,files:write"}

	// Traversal and symlink escape are rejected.
	if resp, _ := request(t, ts.URL+"/links", http.MethodPost, owner, map[string]any{"path": outside}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("outside path accepted: %d", resp.StatusCode)
	}
	linkPath := filepath.Join(share, "escape")
	if err := os.Symlink(outside, linkPath); err == nil {
		if resp, _ := request(t, ts.URL+"/links", http.MethodPost, owner, map[string]any{"path": linkPath}); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("symlink escape accepted: %d", resp.StatusCode)
		}
	}

	resp, created := request(t, ts.URL+"/links", http.MethodPost, owner, map[string]any{
		"path": filepath.Join(share, "dir"), "label": "release",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create link: %d %v", resp.StatusCode, created)
	}
	token, _ := created["token"].(string)
	if token == "" {
		t.Fatalf("missing token: %v", created)
	}

	// Owner sees the link; another user does not.
	_, bobLinks := request(t, ts.URL+"/links", http.MethodGet, owner, nil)
	if list, _ := bobLinks["links"].([]any); len(list) != 1 {
		t.Fatalf("owner links: %v", bobLinks)
	}
	_, aliceLinks := request(t, ts.URL+"/links", http.MethodGet, other, nil)
	if list, _ := aliceLinks["links"].([]any); len(list) != 0 {
		t.Fatalf("cross-user leak: %v", aliceLinks)
	}

	// Cross-user revocation is denied.
	if resp, _ := request(t, ts.URL+"/links/"+token, http.MethodDelete, other, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-user revoke allowed: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/links/"+token, http.MethodDelete, owner, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("owner revoke failed: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/download/"+token, http.MethodGet, owner, nil); resp.StatusCode != http.StatusGone {
		t.Fatalf("revoked download should be 410: %d", resp.StatusCode)
	}
}

func TestFilesExpiredLink(t *testing.T) {
	o, root := testOptions(t)
	share := filepath.Join(root, "share")
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(share, "a.txt")
	if err := os.WriteFile(file, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, o, "files.json", `{"roots":["`+share+`"]}`)
	mod, err := newFiles(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })

	if _, err := mod.db.Exec(
		`INSERT INTO links(token, owner, path, label, n_items, total_bytes, created_at, expires_at)
		 VALUES('expired1','bob',?, '', 1, 1, ?, ?)`,
		file, time.Now().Add(-2*time.Hour).Unix(), time.Now().Add(-time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)
	if resp, _ := request(t, ts.URL+"/download/expired1", http.MethodGet, caller{"bob", "files:read"}, nil); resp.StatusCode != http.StatusGone {
		t.Fatalf("expired link should be 410: %d", resp.StatusCode)
	}
}

func TestTransfersValidation(t *testing.T) {
	o, root := testOptions(t)
	src := filepath.Join(root, "src")
	dest := filepath.Join(root, "dest")
	for _, d := range []string{src, dest} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(src, "clip.mov"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, o, "transfers.json", `{"source_roots":["`+src+`"],"dest_roots":["`+dest+`"]}`)
	mod, err := newTransfers(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })

	valid := createJobRequest{Source: filepath.Join(src, "clip.mov"), DestDir: dest}
	if _, target, _, err := mod.validateCreate(valid); err != nil || filepath.Dir(target) != dest {
		t.Fatalf("valid job rejected: %v %q", err, target)
	}
	bad := []createJobRequest{
		{Source: filepath.Join(root, "etc", "passwd"), DestDir: dest},
		{Source: filepath.Join(src, "clip.mov"), DestDir: root},
		{Source: filepath.Join(src, "clip.mov"), DestDir: dest, Name: "../escape"},
		{Source: filepath.Join(src, "clip.mov"), DestDir: dest, Name: "-rf"},
		{Source: filepath.Join(src, "clip.mov"), DestDir: dest, BWLimitKbps: -1},
	}
	for _, req := range bad {
		if _, _, _, err := mod.validateCreate(req); err == nil {
			t.Errorf("accepted invalid request: %+v", req)
		}
	}
}

func TestIntegrationsValidation(t *testing.T) {
	o, root := testOptions(t)
	dest := filepath.Join(root, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, o, "integrations.json", `{"dest_roots":["`+dest+`"],"remotes":["gdrive"]}`)
	mod, err := newIntegrations(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })

	if _, _, _, err := mod.validateSync(syncRequest{Remote: "gdrive", Source: "backups", DestDir: dest}); err != nil {
		t.Fatalf("valid sync rejected: %v", err)
	}
	for _, req := range []syncRequest{
		{Remote: "other", Source: "x", DestDir: dest},
		{Remote: "gdrive", Source: "--config=/tmp/x", DestDir: dest},
		{Remote: "gdrive", Source: "x", DestDir: root},
		{Remote: "gdrive", Source: "x", DestDir: dest, BWLimitKbps: -5},
	} {
		if _, _, _, err := mod.validateSync(req); err == nil {
			t.Errorf("accepted invalid sync: %+v", req)
		}
	}
}

func TestActivityIngestPermissionAndFilter(t *testing.T) {
	o, _ := testOptions(t)
	mod, err := newActivity(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)

	bob := caller{"bob", "activity:read,activity:write"}
	if resp, _ := request(t, ts.URL+"/events", http.MethodPost, bob, map[string]any{
		"user": "bob", "kind": "download", "path": "/srv/a",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("ingest failed: %d", resp.StatusCode)
	}
	readOnly := caller{"bob", "activity:read"}
	if resp, _ := request(t, ts.URL+"/events", http.MethodPost, readOnly, map[string]any{"kind": "x"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("write without permission allowed: %d", resp.StatusCode)
	}
	_, events := request(t, ts.URL+"/events", http.MethodGet, readOnly, nil)
	list, _ := events["events"].([]any)
	if len(list) != 1 {
		t.Fatalf("events: %v", events)
	}
	_, other := request(t, ts.URL+"/events", http.MethodGet, caller{"alice", "activity:read"}, nil)
	if list, _ := other["events"].([]any); len(list) != 0 {
		t.Fatalf("cross-user events leaked: %v", other)
	}
}

func TestNetworkSampleAndHistory(t *testing.T) {
	o, _ := testOptions(t)
	mod, err := newNetwork(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	mod.sample()
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)
	resp, summary := request(t, ts.URL+"/summary", http.MethodGet, caller{"bob", "network:read"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("summary: %d %v", resp.StatusCode, summary)
	}
	if _, ok := summary["interfaces"]; !ok {
		t.Fatalf("summary missing interfaces: %v", summary)
	}
	_, hist := request(t, ts.URL+"/history?range=24h", http.MethodGet, caller{"bob", "network:read"}, nil)
	if _, ok := hist["points"]; !ok {
		t.Fatalf("history missing points: %v", hist)
	}
}

func TestRequireIdentity(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/x", func(w http.ResponseWriter, r *http.Request) {
		if modulekit.IdentityFrom(r).User == "" {
			t.Error("missing identity")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	ts := httptest.NewServer(modulekit.RequireIdentity(mux))
	t.Cleanup(ts.Close)
	if resp, _ := request(t, ts.URL+"/x", http.MethodGet, caller{"", ""}, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous must be 401, got %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/x", http.MethodGet, caller{"bob", ""}, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("identity rejected: %d", resp.StatusCode)
	}
}
