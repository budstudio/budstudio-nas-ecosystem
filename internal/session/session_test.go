package session

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestCreateGetRevoke(t *testing.T) {
	s := newStore(t)
	token, created, err := s.Create("amazon", []string{"users"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) < 40 {
		t.Fatalf("token too short: %d", len(token))
	}
	got, err := s.Get(token)
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != "amazon" || len(got.Groups) != 1 || got.Groups[0] != "users" {
		t.Fatalf("bad session: %+v", got)
	}
	if got.ID == token {
		t.Fatal("token must not be stored in clear")
	}
	if !got.VerifyCSRF(created.CSRF) {
		t.Fatal("csrf mismatch")
	}
	if got.VerifyCSRF("wrong") {
		t.Fatal("csrf accepted wrong token")
	}
	if err := s.Revoke(token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(token); !errors.Is(err, ErrRevoked) {
		t.Fatalf("want ErrRevoked, got %v", err)
	}
}

func TestExpired(t *testing.T) {
	s := newStore(t)
	token, _, err := s.Create("amazon", nil, -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(token); !errors.Is(err, ErrExpired) {
		t.Fatalf("want ErrExpired, got %v", err)
	}
}

func TestListAndScopedRevoke(t *testing.T) {
	s := newStore(t)
	t1, sess1, _ := s.Create("a", nil, time.Hour)
	_, _, _ = s.Create("b", nil, time.Hour)

	all, err := s.List("")
	if err != nil || len(all) != 2 {
		t.Fatalf("list all: %v %d", err, len(all))
	}
	if err := s.RevokeID(sess1.ID, "b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user revoke must fail, got %v", err)
	}
	if err := s.RevokeID(sess1.ID, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(t1); !errors.Is(err, ErrRevoked) {
		t.Fatalf("want revoked, got %v", err)
	}
}

func TestGetUnknown(t *testing.T) {
	s := newStore(t)
	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
