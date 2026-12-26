// Package authhelper authenticates credentials through the PAM helper.
package authhelper

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// ErrInvalidCredentials means PAM rejected the credentials.
var ErrInvalidCredentials = errors.New("auth: invalid credentials")

// Authenticator verifies a username/password pair.
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) error
}

// Helper talks to nas-auth-helper over a Unix socket.
type Helper struct {
	Socket  string
	Timeout time.Duration
}

// NewHelper returns a client for the PAM helper socket.
func NewHelper(socket string) *Helper {
	return &Helper{Socket: socket, Timeout: 15 * time.Second}
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Authenticate sends the credentials to the helper and maps its reply.
func (h *Helper) Authenticate(ctx context.Context, username, password string) error {
	if username == "" || password == "" {
		return ErrInvalidCredentials
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	body, err := json.Marshal(credentials{Username: username, Password: password})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://nas-auth/authenticate", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", h.Socket)
			},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("auth: helper unavailable: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return ErrInvalidCredentials
	default:
		return fmt.Errorf("auth: helper status %d", resp.StatusCode)
	}
}

// Dev is a development authenticator. It must never be enabled in production.
type Dev struct {
	// Users maps username -> "password:group1,group2".
	Users map[string]string
}

// NewDev parses a NAS_DEV_USERS specification:
// "admin:secret:openmediavault-admin;amazon:pw:users".
func NewDev(spec string) *Dev {
	users := map[string]string{}
	for _, entry := range strings.Split(spec, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, ":", 3)
		if len(parts) != 3 || parts[0] == "" {
			continue
		}
		users[parts[0]] = parts[1] + ":" + parts[2]
	}
	return &Dev{Users: users}
}

// Authenticate checks the development credential list.
func (d *Dev) Authenticate(ctx context.Context, username, password string) error {
	entry, ok := d.Users[username]
	if !ok {
		// Constant-ish work to avoid a trivial user oracle.
		subtle.ConstantTimeCompare([]byte(password), []byte(password))
		return ErrInvalidCredentials
	}
	parts := strings.SplitN(entry, ":", 2)
	want := parts[0]
	if subtle.ConstantTimeCompare([]byte(password), []byte(want)) != 1 {
		return ErrInvalidCredentials
	}
	return nil
}

// Groups returns the development groups for a user (helper for /api/auth/me
// in dev mode). PAM mode resolves groups through NSS instead.
func (d *Dev) Groups(username string) []string {
	entry, ok := d.Users[username]
	if !ok {
		return nil
	}
	parts := strings.SplitN(entry, ":", 2)
	if len(parts) != 2 || parts[1] == "" {
		return nil
	}
	out := []string{}
	for _, g := range strings.Split(parts[1], ",") {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}
