package migrate

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func legacyDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nasstatus.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	stmts := []string{
		`CREATE TABLE samples(ts INTEGER PRIMARY KEY, rx INTEGER, tx INTEGER, util_pct REAL, smb_sessions INTEGER, capacity_bps INTEGER)`,
		`CREATE TABLE vol_samples(ts INTEGER, vol TEXT, used_pct REAL, read_mib REAL, write_mib REAL, PRIMARY KEY(ts, vol))`,
		`CREATE TABLE users(name TEXT)`,
		`INSERT INTO samples VALUES(100, 10, 20, 1.5, 2, 1000)`,
		`INSERT INTO samples VALUES(160, 30, 40, 2.5, 3, 1000)`,
		`INSERT INTO vol_samples VALUES(100, '/srv/a', 55.5, 1.5, 2.5)`,
		`INSERT INTO users VALUES('amazon')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	return path
}

func TestDryRunDoesNotWrite(t *testing.T) {
	src := legacyDB(t)
	root := t.TempDir()
	res, err := Run(context.Background(), Options{
		Source: src, NetworkDB: filepath.Join(root, "n", "network.db"), StorageDB: filepath.Join(root, "s", "storage.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied || res.NetworkRows != 2 || res.StorageRows != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(res.SHA256) != 64 {
		t.Fatalf("bad checksum: %q", res.SHA256)
	}
	if _, err := os.Stat(filepath.Join(root, "n", "network.db")); !os.IsNotExist(err) {
		t.Fatal("dry-run must not create the target db")
	}
	if !strings.Contains(res.Summary(), "dry-run") {
		t.Fatal("summary must mention dry-run")
	}
}

func TestApplyImports(t *testing.T) {
	src := legacyDB(t)
	root := t.TempDir()
	netPath := filepath.Join(root, "n", "network.db")
	storePath := filepath.Join(root, "s", "storage.db")
	res, err := Run(context.Background(), Options{Source: src, NetworkDB: netPath, StorageDB: storePath, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.NetworkRows != 2 || res.StorageRows != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	for _, skipped := range []string{"users", "links"} {
		found := false
		for _, s := range res.Skipped {
			if s == skipped {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s must be listed as skipped: %v", skipped, res.Skipped)
		}
	}

	db, err := sql.Open("sqlite", "file:"+netPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("network rows=%d", n)
	}

	db2, err := sql.Open("sqlite", "file:"+storePath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	var readBps float64
	if err := db2.QueryRow(`SELECT read_bps FROM samples WHERE vol='/srv/a'`).Scan(&readBps); err != nil {
		t.Fatal(err)
	}
	if readBps != 1.5*1024*1024 {
		t.Fatalf("MiB conversion wrong: %f", readBps)
	}
}

func TestIdempotent(t *testing.T) {
	src := legacyDB(t)
	root := t.TempDir()
	opts := Options{Source: src, NetworkDB: filepath.Join(root, "n.db"), StorageDB: filepath.Join(root, "s.db"), Apply: true}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	db, _ := sql.Open("sqlite", "file:"+opts.NetworkDB+"?mode=ro")
	defer func() { _ = db.Close() }()
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n)
	if n != 2 {
		t.Fatalf("re-import duplicated rows: %d", n)
	}
}

func TestMissingSource(t *testing.T) {
	if _, err := Run(context.Background(), Options{Source: filepath.Join(t.TempDir(), "nope.db")}); err == nil {
		t.Fatal("expected error")
	}
}
