package integrations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestModule(t *testing.T) *Module {
	t.Helper()
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	state := filepath.Join(dir, "state")
	roots := filepath.Join(dir, "roots")
	for _, d := range []string{etc, state, roots} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(Options{EtcDir: etc, StateDir: state, Config: &Config{
		LocalRoots: []string{roots}, GDriveClientID: "env-id", GDriveClientSecret: "env-secret",
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func registerFakeProvider(t *testing.T) {
	t.Helper()
	registerProvider(&providerDefinition{
		descriptor: ProviderDescriptor{ID: "fake", Name: "Fake", Available: true, OAuth: true},
		authURL: func(_ OAuthCreds, redirectURI, state string) string {
			return "https://auth.example/?state=" + state + "&redirect=" + redirectURI
		},
		exchange: func(_ context.Context, _ OAuthCreds, _, code string) (*OAuthExchange, error) {
			if code != "good-code" {
				return nil, errors.New("bad code")
			}
			return &OAuthExchange{
				Tokens:      OAuthTokens{AccessToken: "access", RefreshToken: "refresh-secret", Expiry: time.Now().Add(time.Hour)},
				Email:       "fake@example.com",
				DisplayName: "Fake User",
			}, nil
		},
		revoke: func(context.Context, string) error { return nil },
	})
	t.Cleanup(func() {
		registryMu.Lock()
		delete(registry, "fake")
		registryMu.Unlock()
	})
}

// ---------- crypto ----------

func TestCipherRoundTrip(t *testing.T) {
	dir := t.TempDir()
	box, err := newCipherBox(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.Encrypt("super-secret")
	if err != nil {
		t.Fatal(err)
	}
	if enc == "" || strings.Contains(enc, "super-secret") {
		t.Fatalf("secret was not encrypted: %q", enc)
	}
	dec, err := box.Decrypt(enc)
	if err != nil || dec != "super-secret" {
		t.Fatalf("decrypt = %q, %v", dec, err)
	}
	if _, err := box.Decrypt(enc + "x"); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
	box2, err := newCipherBox(filepath.Join(dir, "key"))
	if err != nil {
		t.Fatal(err)
	}
	if dec, err := box2.Decrypt(enc); err != nil || dec != "super-secret" {
		t.Fatalf("reloaded key decrypt = %q, %v", dec, err)
	}
}

// ---------- OAuth ----------

func TestOAuthFlowAndStateReuse(t *testing.T) {
	m := newTestModule(t)
	registerFakeProvider(t)

	if err := m.setProviderCreds("fake", "client-id", "client-secret"); err != nil {
		t.Fatal(err)
	}
	authURL, state, err := m.startOAuth("fake", "https://nas.example/nas/api/integrations/providers/fake/callback", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(authURL, state) {
		t.Fatalf("auth URL missing state: %s", authURL)
	}
	account, err := m.completeOAuth(context.Background(), "fake", "good-code", state)
	if err != nil {
		t.Fatal(err)
	}
	if account.Email != "fake@example.com" || account.Provider != "fake" {
		t.Fatalf("unexpected account: %+v", account)
	}
	stored, err := m.store.GetAccount(account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.TokenEnc == "" || strings.Contains(stored.TokenEnc, "refresh-secret") {
		t.Fatal("token must be encrypted at rest")
	}
	tokenJSON, err := m.box.Decrypt(stored.TokenEnc)
	if err != nil || !strings.Contains(tokenJSON, "refresh-secret") {
		t.Fatalf("stored token = %q, %v", tokenJSON, err)
	}
	if got := refreshTokenFromJSON(tokenJSON); got != "refresh-secret" {
		t.Fatalf("refresh token from JSON = %q", got)
	}
	secret, err := m.box.Decrypt(stored.ClientSecretEnc)
	if err != nil || secret != "client-secret" {
		t.Fatalf("stored client secret = %q, %v", secret, err)
	}

	// State is single use.
	if _, err := m.completeOAuth(context.Background(), "fake", "good-code", state); !errors.Is(err, ErrInvalidOAuthState) {
		t.Fatalf("reused state must fail, got %v", err)
	}
	// Expired state is rejected.
	expired := &oauthStateRow{State: "expired", Provider: "fake", User: "admin", RedirectURI: "https://x/cb", ExpiresAt: time.Now().Add(-time.Minute)}
	if err := m.store.CreateOAuthState(expired); err != nil {
		t.Fatal(err)
	}
	if _, err := m.completeOAuth(context.Background(), "fake", "good-code", "expired"); !errors.Is(err, ErrInvalidOAuthState) {
		t.Fatalf("expired state must fail, got %v", err)
	}
}

func TestOAuthNeedsConfiguredClient(t *testing.T) {
	m := newTestModule(t)
	registerFakeProvider(t)
	if _, _, err := m.startOAuth("fake", "https://nas.example/cb", "admin"); !errors.Is(err, errProviderNotConfigured) {
		t.Fatalf("want errProviderNotConfigured, got %v", err)
	}
	if _, _, err := m.startOAuth(googleDriveID, "https://nas.example/cb", "admin"); err != nil {
		t.Fatalf("config env credentials should be accepted: %v", err)
	}
}

// ---------- rclone path helpers ----------

func TestRemotePathHelpers(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/", ""},
		{"root", ""},
		{"ROOT", ""},
		{"/Backups/Photos/", "Backups/Photos"},
		{"a/../b", "b"},
		{"../../etc", "etc"},
		{"\\\\server\\share", "server/share"},
	}
	for _, tc := range cases {
		if got := cleanRemoteRoot(tc.in); got != tc.want {
			t.Errorf("cleanRemoteRoot(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := joinRemote("Backups", "docs/a.txt"); got != "Backups/docs/a.txt" {
		t.Errorf("joinRemote = %q", got)
	}
	if got := joinRemote("", "a.txt"); got != "a.txt" {
		t.Errorf("joinRemote root = %q", got)
	}
}

func TestSyncChangeDetection(t *testing.T) {
	mtime := time.Now()
	lf := &localFile{size: 3, md5: "abc", mtime: mtime}
	rf := &remoteFile{size: 3, md5: "abc", mtime: mtime}
	if localChanged, remoteChanged := (&syncManager{}).changedFlags(&SyncTask{}, lf, rf, nil); localChanged || remoteChanged {
		t.Fatal("identical files must not be marked changed")
	}
	item := &SyncItem{MD5: "abc", RemoteMTime: mtime.Unix()}
	if !remoteMatchesItem(rf, item) {
		t.Fatal("matching md5 must match item")
	}
	rf.md5 = "def"
	if remoteMatchesItem(rf, item) {
		t.Fatal("different md5 must not match item")
	}
	name := conflictName("docs/a.txt", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if name != "docs/a_conflict_20260102-030405.txt" {
		t.Fatalf("conflict name = %q", name)
	}
}

func TestFilters(t *testing.T) {
	sm := &syncManager{}
	task := &SyncTask{MaxFileSize: 100, DenyPatterns: []string{"*.tmp"}, AllowPatterns: []string{"*.txt"}}
	if sm.allowed(task, ".DS_Store", ".DS_Store", 1) {
		t.Fatal("junk must be rejected")
	}
	if sm.allowed(task, "big.txt", "big.txt", 200) {
		t.Fatal("oversized file must be rejected")
	}
	if sm.allowed(task, "notes.pdf", "notes.pdf", 10) {
		t.Fatal("file outside allow list must be rejected")
	}
	if !sm.allowed(task, "notes.txt", "notes.txt", 10) {
		t.Fatal("allowed file must pass")
	}
}

// ---------- path safety ----------

func TestLocalRootRejectsTraversalAndSymlinkEscape(t *testing.T) {
	m := newTestModule(t)
	root := m.cfg.LocalRoots[0]
	outside := t.TempDir()
	sm := &syncManager{m: m}

	if _, err := sm.validateLocalRoot("/etc"); err == nil {
		t.Fatal("root outside allowed roots must be rejected")
	}
	if _, err := sm.validateLocalRoot(filepath.Join(root, "..", "etc")); err == nil {
		t.Fatal("traversal root must be rejected")
	}
	if _, err := sm.safeJoinRoot(root, "../../etc/passwd"); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("traversal rel path must be rejected, got %v", err)
	}
	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if _, err := sm.safeJoinRoot(root, "escape/secret.txt"); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("symlink escape must be rejected, got %v", err)
	}
}

// ---------- HTTP auth ----------

func TestHandlerPermissions(t *testing.T) {
	m := newTestModule(t)
	h := m.Handler()

	req := httptest.NewRequest(http.MethodGet, "/accounts", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request: got %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/accounts", nil)
	req.Header.Set("X-NAS-User", "bob")
	req.Header.Set("X-NAS-Permissions", "storage:read")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read without permission: got %d, want 403", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/accounts", nil)
	req.Header.Set("X-NAS-User", "bob")
	req.Header.Set("X-NAS-Permissions", "integrations:read")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("read with permission: got %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodDelete, "/accounts/acct1", strings.NewReader(""))
	req.Header.Set("X-NAS-User", "bob")
	req.Header.Set("X-NAS-Permissions", "integrations:write")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delete account without admin: got %d, want 403", rec.Code)
	}

	// Config requires admin.
	req = httptest.NewRequest(http.MethodPut, "/config", strings.NewReader(`{"provider":"google-drive","client_id":"x","client_secret":"y"}`))
	req.Header.Set("X-NAS-User", "bob")
	req.Header.Set("X-NAS-Permissions", "integrations:write")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("config write without admin: got %d, want 403", rec.Code)
	}
}

func TestProviderCatalog(t *testing.T) {
	list := Providers()
	ids := map[string]ProviderDescriptor{}
	for _, p := range list {
		ids[p.ID] = p
	}
	if g, ok := ids[googleDriveID]; !ok || !g.Available {
		t.Fatalf("google-drive must be available: %+v", list)
	}
	if o, ok := ids["onedrive"]; !ok || o.Available {
		t.Fatalf("onedrive must be listed as planned/unavailable: %+v", list)
	}
}
