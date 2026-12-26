// Package session stores opaque server-side sessions in SQLite.
//
// Only a SHA-256 hash of the 256-bit token is persisted, so a database leak
// does not yield usable cookies. Revocation is immediate and central.
package session

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound     = errors.New("session: not found")
	ErrExpired      = errors.New("session: expired")
	ErrRevoked      = errors.New("session: revoked")
	ErrInvalidToken = errors.New("session: invalid token")
)

// Session is a resolved session. ID is the token hash (safe to expose).
type Session struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Groups    []string  `json:"groups"`
	CSRF      string    `json:"csrf_token"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Revoked   bool      `json:"revoked"`
}

// Store wraps the sessions database.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens (or creates) the sessions database.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	const schema = `
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  username   TEXT NOT NULL,
  groups     TEXT NOT NULL,
  csrf       TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS sessions_user ON sessions(username);`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("session: init schema: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// NewToken returns a fresh 256-bit URL-safe token.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Create stores a new session and returns the raw token.
func (s *Store) Create(username string, groups []string, ttl time.Duration) (string, Session, error) {
	token, err := NewToken()
	if err != nil {
		return "", Session{}, err
	}
	csrf, err := NewToken()
	if err != nil {
		return "", Session{}, err
	}
	now := s.now().UTC()
	sess := Session{
		ID:        hashToken(token),
		Username:  username,
		Groups:    groups,
		CSRF:      csrf,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}
	rawGroups, err := json.Marshal(groups)
	if err != nil {
		return "", Session{}, err
	}
	_, err = s.db.Exec(
		`INSERT INTO sessions(token_hash, username, groups, csrf, created_at, expires_at)
		 VALUES(?,?,?,?,?,?)`,
		sess.ID, sess.Username, string(rawGroups), sess.CSRF,
		sess.CreatedAt.Unix(), sess.ExpiresAt.Unix(),
	)
	if err != nil {
		return "", Session{}, fmt.Errorf("session: insert: %w", err)
	}
	return token, sess, nil
}

// Get resolves a raw token, enforcing expiry and revocation.
func (s *Store) Get(token string) (Session, error) {
	if token == "" || len(token) > 256 {
		return Session{}, ErrInvalidToken
	}
	var (
		sess      Session
		rawGroups string
		created   int64
		expires   int64
		revoked   int64
	)
	err := s.db.QueryRow(
		`SELECT token_hash, username, groups, csrf, created_at, expires_at, revoked_at
		 FROM sessions WHERE token_hash = ?`, hashToken(token),
	).Scan(&sess.ID, &sess.Username, &rawGroups, &sess.CSRF, &created, &expires, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	if err := json.Unmarshal([]byte(rawGroups), &sess.Groups); err != nil {
		return Session{}, err
	}
	sess.CreatedAt = time.Unix(created, 0).UTC()
	sess.ExpiresAt = time.Unix(expires, 0).UTC()
	sess.Revoked = revoked != 0
	if sess.Revoked {
		return Session{}, ErrRevoked
	}
	if !s.now().UTC().Before(sess.ExpiresAt) {
		return Session{}, ErrExpired
	}
	return sess, nil
}

// VerifyCSRF compares the header token with the session token in constant time.
func (s Session) VerifyCSRF(token string) bool {
	if token == "" || s.CSRF == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.CSRF)) == 1
}

// Revoke marks a raw token as revoked.
func (s *Store) Revoke(token string) error {
	res, err := s.db.Exec(`UPDATE sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at = 0`,
		s.now().UTC().Unix(), hashToken(token))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeID revokes by session ID. When username is not empty, the session
// must belong to that user (cross-user protection).
func (s *Store) RevokeID(id, username string) error {
	q := `UPDATE sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at = 0`
	args := []any{s.now().UTC().Unix(), id}
	if username != "" {
		q += ` AND username = ?`
		args = append(args, username)
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// List returns active sessions. When username is empty it lists all users
// (admin only).
func (s *Store) List(username string) ([]Session, error) {
	q := `SELECT token_hash, username, groups, csrf, created_at, expires_at
	      FROM sessions WHERE revoked_at = 0 AND expires_at > ?`
	args := []any{s.now().UTC().Unix()}
	if username != "" {
		q += ` AND username = ?`
		args = append(args, username)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Session{}
	for rows.Next() {
		var (
			sess      Session
			rawGroups string
			created   int64
			expires   int64
		)
		if err := rows.Scan(&sess.ID, &sess.Username, &rawGroups, &sess.CSRF, &created, &expires); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(rawGroups), &sess.Groups)
		sess.CreatedAt = time.Unix(created, 0).UTC()
		sess.ExpiresAt = time.Unix(expires, 0).UTC()
		out = append(out, sess)
	}
	return out, rows.Err()
}

// Cleanup deletes sessions that expired more than one day ago or were revoked
// more than one day ago.
func (s *Store) Cleanup() error {
	cutoff := s.now().UTC().Add(-24 * time.Hour).Unix()
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at < ? OR (revoked_at > 0 AND revoked_at < ?)`,
		cutoff, cutoff)
	return err
}
