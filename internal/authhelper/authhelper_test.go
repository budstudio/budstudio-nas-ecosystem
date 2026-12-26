package authhelper

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestHelperAuth(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "auth.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	mux := http.NewServeMux()
	mux.HandleFunc("/authenticate", func(w http.ResponseWriter, r *http.Request) {
		var c credentials
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if c.Username == "admin" && c.Password == "s3cret" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	h := NewHelper(sock)
	if err := h.Authenticate(context.Background(), "admin", "s3cret"); err != nil {
		t.Fatalf("valid credentials rejected: %v", err)
	}
	if err := h.Authenticate(context.Background(), "admin", "wrong"); err != ErrInvalidCredentials {
		t.Fatalf("want invalid credentials, got %v", err)
	}
	if err := h.Authenticate(context.Background(), "", ""); err != ErrInvalidCredentials {
		t.Fatalf("want invalid credentials, got %v", err)
	}
}

func TestDevAuth(t *testing.T) {
	d := NewDev("admin:admin:openmediavault-admin;amazon:pw:users")
	if err := d.Authenticate(context.Background(), "admin", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := d.Authenticate(context.Background(), "amazon", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := d.Authenticate(context.Background(), "amazon", "bad"); err != ErrInvalidCredentials {
		t.Fatal("expected rejection")
	}
	groups := d.Groups("admin")
	if len(groups) != 1 || groups[0] != "openmediavault-admin" {
		t.Fatalf("groups=%v", groups)
	}
}
