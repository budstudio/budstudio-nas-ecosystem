package integrations

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
)

// store is the SQLite persistence layer of the integrations module.
type store struct {
	db *sql.DB
}

type oauthStateRow struct {
	State       string
	Provider    string
	User        string
	RedirectURI string
	ExpiresAt   time.Time
}

func openStore(dbPath string) (*store, error) {
	db, err := modulekit.OpenDB(dbPath)
	if err != nil {
		return nil, err
	}
	s := &store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrating integrations schema: %w", err)
	}
	return s, nil
}

func (s *store) Close() error {
	return s.db.Close()
}

func (s *store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS settings (
			provider TEXT PRIMARY KEY,
			client_id TEXT NOT NULL DEFAULT '',
			client_secret_enc TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_states (
			state TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			user TEXT NOT NULL,
			redirect_uri TEXT NOT NULL,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS accounts (
			id TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			email TEXT NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			avatar_url TEXT NOT NULL DEFAULT '',
			client_id TEXT NOT NULL DEFAULT '',
			client_secret_enc TEXT NOT NULL DEFAULT '',
			token_enc TEXT NOT NULL DEFAULT '',
			storage_limit INTEGER NOT NULL DEFAULT 0,
			storage_usage INTEGER NOT NULL DEFAULT 0,
			storage_in_trash INTEGER NOT NULL DEFAULT 0,
			connected_at TEXT NOT NULL,
			last_synced_at TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			UNIQUE(provider, email)
		)`,
		`CREATE TABLE IF NOT EXISTS sync_tasks (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			provider TEXT NOT NULL DEFAULT '',
			account_id TEXT NOT NULL,
			local_root TEXT NOT NULL,
			remote_root TEXT NOT NULL DEFAULT '',
			direction TEXT NOT NULL DEFAULT 'bidirectional',
			resolution TEXT NOT NULL DEFAULT 'keep_both',
			doc_handling TEXT NOT NULL DEFAULT 'ignore',
			filter_policy TEXT NOT NULL DEFAULT 'deny',
			max_file_size INTEGER NOT NULL DEFAULT 0,
			allow_patterns TEXT NOT NULL DEFAULT '[]',
			deny_patterns TEXT NOT NULL DEFAULT '[]',
			concurrency INTEGER NOT NULL DEFAULT 3,
			debounce INTEGER NOT NULL DEFAULT 5,
			status TEXT NOT NULL DEFAULT 'pending',
			last_error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			last_sync_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS sync_items (
			id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL,
			local_rel_path TEXT NOT NULL,
			remote_id TEXT NOT NULL DEFAULT '',
			md5_checksum TEXT NOT NULL DEFAULT '',
			local_mtime INTEGER NOT NULL DEFAULT 0,
			remote_mtime INTEGER NOT NULL DEFAULT 0,
			size INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'synced',
			updated_at TEXT NOT NULL,
			UNIQUE(task_id, local_rel_path)
		)`,
		`CREATE TABLE IF NOT EXISTS logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL DEFAULT '',
			level TEXT NOT NULL DEFAULT 'info',
			message TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	// Databases created by earlier builds stored only the refresh token.
	return s.ensureColumn("accounts", "token_enc", "TEXT NOT NULL DEFAULT ''")
}

func (s *store) ensureColumn(table, column, definition string) error {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
			return err
		}
		if name == column {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
}

// ---------- provider settings ----------

func (s *store) GetSetting(provider string) (clientID, secretEnc string, err error) {
	err = s.db.QueryRow(`SELECT client_id, client_secret_enc FROM settings WHERE provider = ?`, provider).
		Scan(&clientID, &secretEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return clientID, secretEnc, err
}

func (s *store) SetSetting(provider, clientID, secretEnc string) error {
	_, err := s.db.Exec(`INSERT INTO settings(provider, client_id, client_secret_enc, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(provider) DO UPDATE SET client_id=excluded.client_id, client_secret_enc=excluded.client_secret_enc, updated_at=excluded.updated_at`,
		provider, clientID, secretEnc, nowRFC3339())
	return err
}

// ---------- oauth states ----------

func (s *store) CreateOAuthState(state *oauthStateRow) error {
	_, err := s.db.Exec(`INSERT INTO oauth_states(state, provider, user, redirect_uri, expires_at) VALUES(?,?,?,?,?)`,
		state.State, state.Provider, state.User, state.RedirectURI, state.ExpiresAt.Unix())
	return err
}

// ConsumeOAuthState validates and deletes a state in one step (single use).
func (s *store) ConsumeOAuthState(state string) (*oauthStateRow, error) {
	row := &oauthStateRow{}
	var expires int64
	err := s.db.QueryRow(`SELECT state, provider, user, redirect_uri, expires_at FROM oauth_states WHERE state = ?`, state).
		Scan(&row.State, &row.Provider, &row.User, &row.RedirectURI, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidOAuthState
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`DELETE FROM oauth_states WHERE state = ?`, state); err != nil {
		return nil, err
	}
	row.ExpiresAt = time.Unix(expires, 0)
	if time.Now().After(row.ExpiresAt) {
		return nil, ErrInvalidOAuthState
	}
	return row, nil
}

func (s *store) purgeExpiredStates() {
	_, _ = s.db.Exec(`DELETE FROM oauth_states WHERE expires_at < ?`, time.Now().Unix())
}

// ---------- accounts ----------

func (s *store) UpsertAccount(a *Account) error {
	_, err := s.db.Exec(`INSERT INTO accounts(id, provider, email, display_name, avatar_url, client_id, client_secret_enc, token_enc, storage_limit, storage_usage, storage_in_trash, connected_at, last_synced_at, last_error)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(provider, email) DO UPDATE SET
			display_name=excluded.display_name, avatar_url=excluded.avatar_url,
			client_id=excluded.client_id, client_secret_enc=excluded.client_secret_enc,
			token_enc=excluded.token_enc, storage_limit=excluded.storage_limit,
			storage_usage=excluded.storage_usage, storage_in_trash=excluded.storage_in_trash,
			last_error=''`,
		a.ID, a.Provider, a.Email, a.DisplayName, a.AvatarURL, a.ClientID, a.ClientSecretEnc, a.TokenEnc,
		a.StorageLimit, a.StorageUsage, a.StorageInTrash, a.ConnectedAt, a.LastSyncedAt, a.LastError)
	return err
}

const accountColumns = `id, provider, email, display_name, avatar_url, client_id, client_secret_enc, token_enc, storage_limit, storage_usage, storage_in_trash, connected_at, last_synced_at, last_error`

func scanAccount(sc interface{ Scan(...any) error }) (*Account, error) {
	a := &Account{}
	if err := sc.Scan(&a.ID, &a.Provider, &a.Email, &a.DisplayName, &a.AvatarURL, &a.ClientID, &a.ClientSecretEnc,
		&a.TokenEnc, &a.StorageLimit, &a.StorageUsage, &a.StorageInTrash,
		&a.ConnectedAt, &a.LastSyncedAt, &a.LastError); err != nil {
		return nil, err
	}
	return a, nil
}

func (s *store) GetAccount(id string) (*Account, error) {
	a, err := scanAccount(s.db.QueryRow(`SELECT `+accountColumns+` FROM accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAccountNotFound
	}
	return a, err
}

func (s *store) GetAccountByEmail(provider, email string) (*Account, error) {
	a, err := scanAccount(s.db.QueryRow(`SELECT `+accountColumns+` FROM accounts WHERE provider = ? AND email = ?`, provider, email))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return a, err
}

func (s *store) ListAccounts() ([]*Account, error) {
	rows, err := s.db.Query(`SELECT ` + accountColumns + ` FROM accounts ORDER BY connected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *store) DeleteAccount(id string) error {
	res, err := s.db.Exec(`DELETE FROM accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrAccountNotFound
	}
	return nil
}

func (s *store) UpdateAccountQuota(id string, about *AboutInfo) error {
	_, err := s.db.Exec(`UPDATE accounts SET storage_limit=?, storage_usage=?, storage_in_trash=? WHERE id=?`,
		about.StorageLimit, about.StorageUsage, about.StorageInTrash, id)
	return err
}

func (s *store) UpdateAccountToken(id, tokenEnc string) error {
	_, err := s.db.Exec(`UPDATE accounts SET token_enc=? WHERE id=?`, tokenEnc, id)
	return err
}

func (s *store) UpdateAccountSync(id, syncedAt, lastError string) error {
	_, err := s.db.Exec(`UPDATE accounts SET last_synced_at=?, last_error=? WHERE id=?`, syncedAt, lastError, id)
	return err
}

// ---------- sync tasks ----------

const taskColumns = `id, name, provider, account_id, local_root, remote_root, direction, resolution, doc_handling, filter_policy, max_file_size, allow_patterns, deny_patterns, concurrency, debounce, status, last_error, created_at, updated_at, last_sync_at`

func scanTask(sc interface{ Scan(...any) error }) (*SyncTask, error) {
	t := &SyncTask{}
	var allow, deny string
	if err := sc.Scan(&t.ID, &t.Name, &t.Provider, &t.AccountID, &t.LocalRoot, &t.RemoteRoot, &t.Direction,
		&t.Resolution, &t.DocHandling, &t.FilterPolicy, &t.MaxFileSize, &allow, &deny, &t.Concurrency, &t.Debounce,
		&t.Status, &t.LastError, &t.CreatedAt, &t.UpdatedAt, &t.LastSyncAt); err != nil {
		return nil, err
	}
	t.AllowPatterns = []string{}
	t.DenyPatterns = []string{}
	_ = json.Unmarshal([]byte(allow), &t.AllowPatterns)
	_ = json.Unmarshal([]byte(deny), &t.DenyPatterns)
	return t, nil
}

func (s *store) UpsertTask(t *SyncTask) error {
	allow, _ := json.Marshal(t.AllowPatterns)
	deny, _ := json.Marshal(t.DenyPatterns)
	_, err := s.db.Exec(`INSERT INTO sync_tasks(id, name, provider, account_id, local_root, remote_root, direction, resolution, doc_handling, filter_policy, max_file_size, allow_patterns, deny_patterns, concurrency, debounce, status, last_error, created_at, updated_at, last_sync_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, provider=excluded.provider, account_id=excluded.account_id,
			local_root=excluded.local_root, remote_root=excluded.remote_root, direction=excluded.direction,
			resolution=excluded.resolution, doc_handling=excluded.doc_handling, filter_policy=excluded.filter_policy,
			max_file_size=excluded.max_file_size, allow_patterns=excluded.allow_patterns, deny_patterns=excluded.deny_patterns,
			concurrency=excluded.concurrency, debounce=excluded.debounce, status=excluded.status,
			last_error=excluded.last_error, updated_at=excluded.updated_at, last_sync_at=excluded.last_sync_at`,
		t.ID, t.Name, t.Provider, t.AccountID, t.LocalRoot, t.RemoteRoot, t.Direction, t.Resolution, t.DocHandling,
		t.FilterPolicy, t.MaxFileSize, string(allow), string(deny), t.Concurrency, t.Debounce, t.Status, t.LastError,
		t.CreatedAt, t.UpdatedAt, t.LastSyncAt)
	return err
}

func (s *store) GetTask(id string) (*SyncTask, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT `+taskColumns+` FROM sync_tasks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	return t, err
}

func (s *store) ListTasks() ([]*SyncTask, error) {
	rows, err := s.db.Query(`SELECT ` + taskColumns + ` FROM sync_tasks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*SyncTask{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *store) ListTasksByAccount(accountID string) ([]*SyncTask, error) {
	rows, err := s.db.Query(`SELECT `+taskColumns+` FROM sync_tasks WHERE account_id = ?`, accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*SyncTask{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *store) DeleteTask(id string) error {
	res, err := s.db.Exec(`DELETE FROM sync_tasks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTaskNotFound
	}
	_, _ = s.db.Exec(`DELETE FROM sync_items WHERE task_id = ?`, id)
	return nil
}

func (s *store) UpdateTaskStatus(id, status, lastError, lastSyncAt string) error {
	_, err := s.db.Exec(`UPDATE sync_tasks SET status=?, last_error=?, updated_at=? WHERE id=?`, status, lastError, nowRFC3339(), id)
	if err != nil {
		return err
	}
	if lastSyncAt != "" {
		_, err = s.db.Exec(`UPDATE sync_tasks SET last_sync_at=? WHERE id=?`, lastSyncAt, id)
	}
	return err
}

// ---------- sync items ----------

func (s *store) UpsertItem(item *SyncItem) error {
	_, err := s.db.Exec(`INSERT INTO sync_items(id, task_id, local_rel_path, remote_id, md5_checksum, local_mtime, remote_mtime, size, status, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(task_id, local_rel_path) DO UPDATE SET
			remote_id=excluded.remote_id, md5_checksum=excluded.md5_checksum,
			local_mtime=excluded.local_mtime, remote_mtime=excluded.remote_mtime,
			size=excluded.size, status=excluded.status, updated_at=excluded.updated_at`,
		item.ID, item.TaskID, item.LocalRelPath, item.RemoteID, item.MD5, item.LocalMTime, item.RemoteMTime,
		item.Size, item.Status, nowRFC3339())
	return err
}

func (s *store) GetItem(taskID, relPath string) (*SyncItem, error) {
	item := &SyncItem{}
	err := s.db.QueryRow(`SELECT id, task_id, local_rel_path, remote_id, md5_checksum, local_mtime, remote_mtime, size, status, updated_at FROM sync_items WHERE task_id=? AND local_rel_path=?`, taskID, relPath).
		Scan(&item.ID, &item.TaskID, &item.LocalRelPath, &item.RemoteID, &item.MD5, &item.LocalMTime, &item.RemoteMTime, &item.Size, &item.Status, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (s *store) ListItems(taskID string) ([]*SyncItem, error) {
	rows, err := s.db.Query(`SELECT id, task_id, local_rel_path, remote_id, md5_checksum, local_mtime, remote_mtime, size, status, updated_at FROM sync_items WHERE task_id=? ORDER BY local_rel_path`, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*SyncItem{}
	for rows.Next() {
		item := &SyncItem{}
		if err := rows.Scan(&item.ID, &item.TaskID, &item.LocalRelPath, &item.RemoteID, &item.MD5, &item.LocalMTime, &item.RemoteMTime, &item.Size, &item.Status, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *store) DeleteItem(taskID, relPath string) error {
	_, err := s.db.Exec(`DELETE FROM sync_items WHERE task_id=? AND local_rel_path=?`, taskID, relPath)
	return err
}

// ---------- logs ----------

func (s *store) InsertLog(taskID, level, message string) {
	_, _ = s.db.Exec(`INSERT INTO logs(task_id, level, message, created_at) VALUES(?,?,?,?)`, taskID, level, message, nowRFC3339())
}

func (s *store) ListLogs(taskID string, limit int) ([]*SyncLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT id, task_id, level, message, created_at FROM logs`
	args := []any{}
	if taskID != "" {
		query += ` WHERE task_id = ?`
		args = append(args, taskID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*SyncLog{}
	for rows.Next() {
		l := &SyncLog{}
		if err := rows.Scan(&l.ID, &l.TaskID, &l.Level, &l.Message, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
