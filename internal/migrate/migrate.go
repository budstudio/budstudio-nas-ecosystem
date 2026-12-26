// Package migrate imports legacy nasstatus.db history in read-only mode.
//
// Users and share links are intentionally not migrated (ADR-006): identity
// stays in NSS/OMV and links must be re-created with the new owner model.
package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Options configures the import.
type Options struct {
	Source    string
	NetworkDB string
	StorageDB string
	Apply     bool
}

// Result reports what was imported.
type Result struct {
	Applied     bool
	Source      string
	SHA256      string
	NetworkRows int64
	StorageRows int64
	Skipped     []string
	DryRunNote  string
}

// Run performs the migration. Without Apply it only counts rows.
func Run(ctx context.Context, opts Options) (Result, error) {
	if opts.Source == "" {
		return Result{}, errors.New("migrate: --source is required")
	}
	info, err := os.Stat(opts.Source)
	if err != nil {
		return Result{}, fmt.Errorf("migrate: source: %w", err)
	}
	if info.IsDir() {
		return Result{}, errors.New("migrate: source must be a file")
	}
	res := Result{Applied: opts.Apply, Source: opts.Source, Skipped: []string{"users", "links", "events", "ip_hourly", "user_hourly", "user_daily", "samples_hourly", "samples_daily"}}

	sum, err := fileSHA256(opts.Source)
	if err != nil {
		return res, err
	}
	res.SHA256 = sum

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", opts.Source)
	src, err := sql.Open("sqlite", dsn)
	if err != nil {
		return res, err
	}
	defer func() { _ = src.Close() }()
	src.SetMaxOpenConns(1)

	var integrity string
	if err := src.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&integrity); err != nil {
		return res, fmt.Errorf("migrate: quick_check: %w", err)
	}
	if integrity != "ok" {
		return res, fmt.Errorf("migrate: source integrity check failed: %s", integrity)
	}

	netRows, err := readNetwork(ctx, src, opts, &res)
	if err != nil {
		return res, err
	}
	res.NetworkRows = netRows
	storeRows, err := readStorage(ctx, src, opts, &res)
	if err != nil {
		return res, err
	}
	res.StorageRows = storeRows

	if !opts.Apply {
		res.DryRunNote = "dry-run: no database was written; re-run with --apply"
	}
	return res, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func tableColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func tableExists(ctx context.Context, db *sql.DB, table string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n)
	return n > 0, err
}

func openTarget(ctx context.Context, path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func readNetwork(ctx context.Context, src *sql.DB, opts Options, res *Result) (int64, error) {
	exists, err := tableExists(ctx, src, "samples")
	if err != nil || !exists {
		res.Skipped = append(res.Skipped, "network.samples (missing)")
		return 0, err
	}
	cols, err := tableColumns(ctx, src, "samples")
	if err != nil {
		return 0, err
	}
	query := `SELECT ts, rx, tx, util_pct`
	if cols["smb_sessions"] {
		query += `, smb_sessions`
	} else {
		query += `, 0`
	}
	if cols["capacity_bps"] {
		query += `, capacity_bps`
	} else {
		query += `, 0`
	}
	query += ` FROM samples WHERE ts > 0 ORDER BY ts`

	if !opts.Apply {
		var n int64
		if err := src.QueryRowContext(ctx, `SELECT COUNT(*) FROM samples WHERE ts > 0`).Scan(&n); err != nil {
			return 0, err
		}
		return n, nil
	}
	dst, err := openTarget(ctx, opts.NetworkDB)
	if err != nil {
		return 0, err
	}
	defer func() { _ = dst.Close() }()
	if _, err := dst.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS samples(
  ts INTEGER PRIMARY KEY,
  rx INTEGER NOT NULL,
  tx INTEGER NOT NULL,
  util_pct REAL NOT NULL,
  smb_sessions INTEGER NOT NULL DEFAULT 0,
  capacity_bps INTEGER NOT NULL DEFAULT 0
);`); err != nil {
		return 0, err
	}
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO samples(ts, rx, tx, util_pct, smb_sessions, capacity_bps) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = stmt.Close() }()

	rows, err := src.QueryContext(ctx, query)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var n int64
	for rows.Next() {
		var (
			ts       int64
			rx, txb  int64
			util     float64
			smb      int64
			capacity int64
		)
		if err := rows.Scan(&ts, &rx, &txb, &util, &smb, &capacity); err != nil {
			return n, err
		}
		if _, err := stmt.ExecContext(ctx, ts, rx, txb, util, smb, capacity); err != nil {
			return n, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	if err := tx.Commit(); err != nil {
		return n, err
	}
	return n, nil
}

func readStorage(ctx context.Context, src *sql.DB, opts Options, res *Result) (int64, error) {
	exists, err := tableExists(ctx, src, "vol_samples")
	if err != nil || !exists {
		res.Skipped = append(res.Skipped, "storage.vol_samples (missing)")
		return 0, err
	}
	if !opts.Apply {
		var n int64
		if err := src.QueryRowContext(ctx, `SELECT COUNT(*) FROM vol_samples WHERE ts > 0`).Scan(&n); err != nil {
			return 0, err
		}
		return n, nil
	}
	dst, err := openTarget(ctx, opts.StorageDB)
	if err != nil {
		return 0, err
	}
	defer func() { _ = dst.Close() }()
	if _, err := dst.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS samples(
  ts INTEGER NOT NULL,
  vol TEXT NOT NULL,
  used_pct REAL NOT NULL,
  read_bps REAL NOT NULL,
  write_bps REAL NOT NULL,
  PRIMARY KEY(ts, vol)
);`); err != nil {
		return 0, err
	}
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO samples(ts, vol, used_pct, read_bps, write_bps) VALUES(?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = stmt.Close() }()

	rows, err := src.QueryContext(ctx, `SELECT ts, vol, COALESCE(used_pct,0), COALESCE(read_mib,0), COALESCE(write_mib,0) FROM vol_samples WHERE ts > 0 AND vol <> '' ORDER BY ts`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var n int64
	for rows.Next() {
		var (
			ts       int64
			vol      string
			used     float64
			readMiB  float64
			writeMiB float64
		)
		if err := rows.Scan(&ts, &vol, &used, &readMiB, &writeMiB); err != nil {
			return n, err
		}
		if _, err := stmt.ExecContext(ctx, ts, vol, used, readMiB*1024*1024, writeMiB*1024*1024); err != nil {
			return n, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	if err := tx.Commit(); err != nil {
		return n, err
	}
	return n, nil
}

// Summary renders a human-readable report.
func (r Result) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "source: %s\n", r.Source)
	fmt.Fprintf(&b, "sha256: %s\n", r.SHA256)
	fmt.Fprintf(&b, "applied: %v\n", r.Applied)
	fmt.Fprintf(&b, "network rows: %d\n", r.NetworkRows)
	fmt.Fprintf(&b, "storage rows: %d\n", r.StorageRows)
	fmt.Fprintf(&b, "skipped: %s\n", strings.Join(r.Skipped, ", "))
	if r.DryRunNote != "" {
		fmt.Fprintf(&b, "%s\n", r.DryRunNote)
	}
	fmt.Fprintf(&b, "finished: %s\n", time.Now().UTC().Format(time.RFC3339))
	return b.String()
}
