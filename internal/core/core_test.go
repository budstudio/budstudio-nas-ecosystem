package core

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/authhelper"
)

type testEnv struct {
	srv    *httptest.Server
	client *http.Client
}

func newTestServer(t *testing.T) *testEnv {
	t.Helper()
	root := t.TempDir()
	etc := filepath.Join(root, "etc")
	state := filepath.Join(root, "state")
	run := filepath.Join(root, "run")
	web := filepath.Join(root, "web")
	for _, d := range []string{filepath.Join(etc, "modules.d"), state, run, web} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("<html>ok</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	perms := `{"groups":{"openmediavault-admin":["*"],"users":["dashboard:read","network:read"]}}`
	if err := os.WriteFile(filepath.Join(etc, "permissions.json"), []byte(perms), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fake module serving both network and files over one socket.
	sock := filepath.Join(root, "module.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"user":   r.Header.Get("X-NAS-User"),
			"groups": r.Header.Get("X-NAS-Groups"),
			"path":   r.URL.Path,
			"method": r.Method,
		})
	})
	modSrv := &http.Server{Handler: mux}
	go func() { _ = modSrv.Serve(ln) }()
	t.Cleanup(func() { _ = modSrv.Close() })

	manifests := map[string]string{
		"network": `{"id":"network","version":"1.0.0","name":"Rede","icon":"network","route":"/network","api_base":"/api/network","socket":"` + sock + `","required_permission":"network:read","health":"/healthz"}`,
		"files":   `{"id":"files","version":"1.0.0","name":"Arquivos","icon":"folder","route":"/files","api_base":"/api/files","socket":"` + sock + `","required_permission":"files:read","health":"/healthz"}`,
	}
	for id, m := range manifests {
		if err := os.WriteFile(filepath.Join(etc, "modules.d", id+".json"), []byte(m), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	dev := authhelper.NewDev("admin:admin:openmediavault-admin;bob:bob:users")
	cfg := Config{
		EtcDir: etc, StateDir: state, RunDir: run, WebDir: web,
		DevMode: true, DevGroups: dev.Groups, Auth: dev,
		SessionTTL: time.Hour, LoginAttempts: 50,
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	core, err := New(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	ts := httptest.NewServer(core.Handler())
	t.Cleanup(ts.Close)

	jar, _ := cookiejar.New(nil)
	return &testEnv{srv: ts, client: &http.Client{Jar: jar}}
}

func (e *testEnv) do(t *testing.T, method, path string, body []byte, headers map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func (e *testEnv) login(t *testing.T, user, pass string) (int, map[string]any) {
	resp, body := e.do(t, http.MethodPost, "/api/auth/login",
		[]byte(`{"username":"`+user+`","password":"`+pass+`"}`), nil)
	return resp.StatusCode, body
}

func TestSecurityHeadersAllowDocumentWasm(t *testing.T) {
	e := newTestServer(t)
	resp, _ := e.do(t, http.MethodGet, "/", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("index status: %d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, directive := range []string{"'wasm-unsafe-eval'", "worker-src 'self' blob:"} {
		if !strings.Contains(csp, directive) {
			t.Fatalf("CSP missing %q: %q", directive, csp)
		}
	}
}

func TestAuthFlowAndAuthorization(t *testing.T) {
	e := newTestServer(t)

	if code, _ := e.login(t, "admin", "wrong"); code != http.StatusUnauthorized {
		t.Fatalf("bad login code=%d", code)
	}
	code, body := e.login(t, "admin", "admin")
	if code != http.StatusOK {
		t.Fatalf("login code=%d body=%v", code, body)
	}
	csrf, _ := body["csrf_token"].(string)
	if csrf == "" || body["is_admin"] != true {
		t.Fatalf("bad login body: %v", body)
	}

	resp, me := e.do(t, http.MethodGet, "/api/auth/me", nil, nil)
	if resp.StatusCode != http.StatusOK || me["user"] != "admin" {
		t.Fatalf("me: %d %v", resp.StatusCode, me)
	}

	// Proxy GET injects identity headers.
	resp, proxied := e.do(t, http.MethodGet, "/api/network/summary", nil, nil)
	if resp.StatusCode != http.StatusOK || proxied["user"] != "admin" || proxied["path"] != "/summary" {
		t.Fatalf("proxy: %d %v", resp.StatusCode, proxied)
	}

	// Write requires CSRF.
	if resp, _ := e.do(t, http.MethodPost, "/api/network/jobs", []byte(`{}`), nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing csrf should be 403, got %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, http.MethodPost, "/api/network/jobs", []byte(`{"x":1}`), map[string]string{"X-CSRF-Token": csrf}); resp.StatusCode != http.StatusOK {
		t.Fatalf("with csrf should be 200, got %d", resp.StatusCode)
	}

	// Admin branding update is persisted.
	newBrand := `{"name":"Studio","defaultTheme":"dark","logos":{}}`
	if resp, _ := e.do(t, http.MethodPut, "/api/branding", []byte(newBrand), map[string]string{"X-CSRF-Token": csrf}); resp.StatusCode != http.StatusOK {
		t.Fatalf("branding update failed: %d", resp.StatusCode)
	}
	resp, brand := e.do(t, http.MethodGet, "/api/branding", nil, nil)
	if resp.StatusCode != http.StatusOK || brand["name"] != "Studio" {
		t.Fatalf("branding get: %d %v", resp.StatusCode, brand)
	}

	// Logout revokes the session.
	if resp, _ := e.do(t, http.MethodPost, "/api/auth/logout", nil, map[string]string{"X-CSRF-Token": csrf}); resp.StatusCode != http.StatusOK {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, http.MethodGet, "/api/auth/me", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session should be gone, got %d", resp.StatusCode)
	}
}

func TestNonAdminPermissions(t *testing.T) {
	e := newTestServer(t)
	code, body := e.login(t, "bob", "bob")
	if code != http.StatusOK {
		t.Fatalf("bob login: %d %v", code, body)
	}
	csrf, _ := body["csrf_token"].(string)

	// network:read is granted to users.
	if resp, _ := e.do(t, http.MethodGet, "/api/network/summary", nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("network read should pass: %d", resp.StatusCode)
	}
	// files:read is not granted (default deny).
	if resp, _ := e.do(t, http.MethodGet, "/api/files/links", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("files read should be denied: %d", resp.StatusCode)
	}
	// Writes need network:write, which users lacks.
	if resp, _ := e.do(t, http.MethodPost, "/api/network/jobs", []byte(`{}`), map[string]string{"X-CSRF-Token": csrf}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("network write should be denied: %d", resp.StatusCode)
	}
	// Admin endpoints are denied.
	if resp, _ := e.do(t, http.MethodPut, "/api/branding", []byte(`{"name":"x","defaultTheme":"dark","logos":{}}`), map[string]string{"X-CSRF-Token": csrf}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("branding write should be denied: %d", resp.StatusCode)
	}

	resp, mods := e.do(t, http.MethodGet, "/api/modules", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("modules: %d", resp.StatusCode)
	}
	list, _ := mods["modules"].([]any)
	if len(list) != 1 {
		t.Fatalf("bob should see 1 module, saw %v", mods)
	}
}

func TestAnonymousAccessDenied(t *testing.T) {
	e := newTestServer(t)
	for _, path := range []string{"/api/network/summary", "/api/auth/me", "/api/modules", "/api/sessions"} {
		if resp, _ := e.do(t, http.MethodGet, path, nil, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s should be 401, got %d", path, resp.StatusCode)
		}
	}
	// Branding is public for the login screen.
	if resp, _ := e.do(t, http.MethodGet, "/api/branding", nil, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("branding should be public, got %d", resp.StatusCode)
	}
}

func TestSpoofedIdentityHeaderStripped(t *testing.T) {
	e := newTestServer(t)
	if code, _ := e.login(t, "admin", "admin"); code != http.StatusOK {
		t.Fatal("login failed")
	}
	_, proxied := e.do(t, http.MethodGet, "/api/network/summary", nil,
		map[string]string{"X-NAS-User": "root"})
	if proxied["user"] != "admin" {
		t.Fatalf("spoofed header reached module: %v", proxied)
	}
}
