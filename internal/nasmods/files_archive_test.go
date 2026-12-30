package nasmods

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func requestRaw(t *testing.T, method, target string, c caller, body any) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, target, rdr)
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
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func TestFilesBatchDeleteCompressArchiveExtract(t *testing.T) {
	o, root := testOptions(t)
	share := filepath.Join(root, "share")
	dir := filepath.Join(share, "docs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	aFile := filepath.Join(share, "a.txt")
	bFile := filepath.Join(share, "b.txt")
	cFile := filepath.Join(dir, "c.txt")
	for path, body := range map[string]string{aFile: "alpha", bFile: "beta", cFile: "gamma"} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(share, "escape")
	if err := os.Symlink(outside, link); err != nil {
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

	// Batch delete rejects roots, traversal, and symlink escapes, then
	// recycles every valid selected path.
	if resp, _ := request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{
		"paths": []string{aFile, share},
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("batch delete with root should fail: %d", resp.StatusCode)
	}
	if _, err := os.Stat(aFile); err != nil {
		t.Fatalf("partial batch delete must not move files: %v", err)
	}
	if resp, _ := request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{
		"paths": []string{"/etc/passwd"},
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("batch delete traversal should fail: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{
		"paths": []string{link},
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("batch delete symlink escape should fail: %d", resp.StatusCode)
	}
	resp, out := request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{
		"paths": []string{aFile, bFile, aFile},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("batch delete: %d %v", resp.StatusCode, out)
	}
	recycled, _ := out["recycled"].([]any)
	if len(recycled) != 2 {
		t.Fatalf("expected two recycled entries, got %v", out["recycled"])
	}
	for _, path := range []string{aFile, bFile} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("deleted path still exists: %s", path)
		}
	}

	// Multi-item compression produces one archive in the shared parent.
	eFile := filepath.Join(share, "e.txt")
	fFile := filepath.Join(share, "f.txt")
	for path, body := range map[string]string{eFile: "echo", fFile: "foxtrot"} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resp, out = request(t, ts.URL+"/compress", http.MethodPost, user, map[string]any{
		"paths": []string{cFile, eFile},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("compress across different folders should fail: %d", resp.StatusCode)
	}
	resp, out = request(t, ts.URL+"/compress", http.MethodPost, user, map[string]any{
		"paths": []string{eFile, fFile},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("compress multi: %d %v", resp.StatusCode, out)
	}
	created, _ := out["path"].(string)
	zr, err := zip.OpenReader(created)
	if err != nil {
		t.Fatalf("open created zip: %v", err)
	}
	zipNames := map[string]bool{}
	for _, f := range zr.File {
		zipNames[f.Name] = true
	}
	_ = zr.Close()
	if !zipNames["e.txt"] || !zipNames["f.txt"] {
		t.Fatalf("compressed archive entries missing: %v", zipNames)
	}

	resp, out = request(t, ts.URL+"/delete", http.MethodPost, user, map[string]any{
		"path": created,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete created zip: %d %v", resp.StatusCode, out)
	}

	// Multi-item archive download streams a single zip with every top-level
	// item and deduplicates colliding names.
	otherDir := filepath.Join(share, "other")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherDir, "c.txt"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	archiveURL := ts.URL + "/archive?path=" + url.QueryEscape(dir) + "&path=" + url.QueryEscape(cFile)
	resp, raw := requestRaw(t, http.MethodGet, archiveURL, user, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("archive download: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	zr2, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	names := map[string]bool{}
	for _, f := range zr2.File {
		names[f.Name] = true
	}
	if !names["docs/c.txt"] || !names["c.txt"] {
		t.Fatalf("archive entries missing: %v", names)
	}

	// Extract creates a sibling folder with the archive contents.
	zipPath := filepath.Join(share, "bundle.zip")
	if err := os.WriteFile(zipPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	resp, out = request(t, ts.URL+"/extract", http.MethodPost, user, map[string]any{
		"path": zipPath,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("extract: %d %v", resp.StatusCode, out)
	}
	extracted, _ := out["path"].(string)
	if extracted != filepath.Join(share, "bundle") {
		t.Fatalf("unexpected extract path: %q", extracted)
	}
	got, err := os.ReadFile(filepath.Join(extracted, "docs", "c.txt"))
	if err != nil || string(got) != "gamma" {
		t.Fatalf("extracted content: %q %v", got, err)
	}
}

func writeZipFile(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(file)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFilesExtractRejectsUnsafeArchives(t *testing.T) {
	o, root := testOptions(t)
	share := filepath.Join(root, "share")
	if err := os.MkdirAll(share, 0o755); err != nil {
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

	for name, entries := range map[string]map[string]string{
		"slip":      {"../evil.txt": "x"},
		"abs":       {"/etc/evil.txt": "x"},
		"backslash": {"..\\evil.txt": "x"},
	} {
		zipPath := filepath.Join(share, name+".zip")
		writeZipFile(t, zipPath, entries)
		if resp, _ := request(t, ts.URL+"/extract", http.MethodPost, user, map[string]any{
			"path": zipPath,
		}); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s archive accepted: %d", name, resp.StatusCode)
		}
		if _, err := os.Lstat(filepath.Join(share, name)); !os.IsNotExist(err) {
			t.Fatalf("%s extraction folder should not remain", name)
		}
		if _, err := os.Lstat(filepath.Join(root, "evil.txt")); !os.IsNotExist(err) {
			t.Fatalf("%s escaped root", name)
		}
	}

	symlinkZip := filepath.Join(share, "symlink.zip")
	file, err := os.Create(symlinkZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(file)
	header := &zip.FileHeader{Name: "link"}
	header.SetMode(os.ModeSymlink | 0o777)
	w, err := zw.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "/etc/passwd"); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if resp, _ := request(t, ts.URL+"/extract", http.MethodPost, user, map[string]any{
		"path": symlinkZip,
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("symlink entry accepted: %d", resp.StatusCode)
	}

	notZip := filepath.Join(share, "not.zip")
	if err := os.WriteFile(notZip, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if resp, _ := request(t, ts.URL+"/extract", http.MethodPost, user, map[string]any{
		"path": notZip,
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-zip accepted: %d", resp.StatusCode)
	}
	if resp, _ := request(t, ts.URL+"/extract", http.MethodPost, user, map[string]any{
		"path": "/etc/passwd",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("extract outside root accepted: %d", resp.StatusCode)
	}
}
