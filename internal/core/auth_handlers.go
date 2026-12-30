package core

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/authhelper"
	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/identity"
	"github.com/budstudio/nas-ecosystem/internal/session"
)

const maxLoginBody = 8 << 10

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)

	var req loginRequest
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/x-www-form-urlencoded") || strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseForm(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid form"})
			return
		}
		req.Username = strings.TrimSpace(r.PostFormValue("username"))
		req.Password = r.PostFormValue("password")
	} else {
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
			return
		}
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" || len(req.Username) > 64 || len(req.Password) > 1024 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "credentials required"})
		return
	}

	ip := clientIP(r)
	if !s.limiter.Allow(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many attempts, try again later"})
		return
	}

	if err := s.auth.Authenticate(r.Context(), req.Username, req.Password); err != nil {
		s.limiter.Fail(ip)
		if errors.Is(err, authhelper.ErrInvalidCredentials) {
			s.publishAuth("auth.login_failed", req.Username, ip)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
			return
		}
		s.log.Error("auth: helper failure", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "authentication service unavailable"})
		return
	}

	groups, err := s.groupsFor(req.Username)
	if err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "account not present in NSS"})
			return
		}
		s.log.Error("identity: lookup failed", "user", req.Username, "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "identity lookup failed"})
		return
	}

	token, sess, err := s.sessions.Create(req.Username, groups, s.cfg.SessionTTL)
	if err != nil {
		s.log.Error("sessions: create failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create session"})
		return
	}
	s.limiter.Reset(ip)
	http.SetCookie(w, s.cookie(r, token, int(s.cfg.SessionTTL.Seconds())))
	perms := s.permissionsFor(groups)
	s.publishAuth("auth.login", req.Username, ip)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"user":        sess.Username,
		"groups":      groups,
		"permissions": perms,
		"is_admin":    s.isAdmin(perms),
		"csrf_token":  sess.CSRF,
		"expires_at":  sess.ExpiresAt,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cfg.CookieName); err == nil && c.Value != "" {
		if sess, gerr := s.sessions.Get(c.Value); gerr == nil {
			s.publishAuth("auth.logout", sess.Username, clientIP(r))
		}
		if err := s.sessions.Revoke(c.Value); err != nil && !errors.Is(err, session.ErrNotFound) {
			s.log.Warn("sessions: revoke failed", "err", err)
		}
	}
	http.SetCookie(w, s.cookie(r, "", -1))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        sess.Username,
		"groups":      sess.Groups,
		"permissions": perms,
		"is_admin":    s.isAdmin(perms),
		"csrf_token":  sess.CSRF,
		"created_at":  sess.CreatedAt,
		"expires_at":  sess.ExpiresAt,
	})
}

type sessionView struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Current   bool      `json:"current"`
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	scope := sess.Username
	if s.isAdmin(perms) && r.URL.Query().Get("all") == "1" {
		scope = ""
	}
	list, err := s.sessions.List(scope)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not list sessions"})
		return
	}
	out := make([]sessionView, 0, len(list))
	for _, item := range list {
		out = append(out, sessionView{
			ID: item.ID, Username: item.Username, CreatedAt: item.CreatedAt,
			ExpiresAt: item.ExpiresAt, Current: item.ID == sess.ID,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid session id"})
		return
	}
	scope := sess.Username
	if s.isAdmin(perms) {
		scope = ""
	}
	if err := s.sessions.RevokeID(id, scope); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not revoke session"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePermissions(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	resp := map[string]any{"permissions": perms, "groups": sess.Groups}
	if s.isAdmin(perms) {
		resp["policy"] = s.policy.Groups
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleModules(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	type moduleView struct {
		ID                 string `json:"id"`
		Version            string `json:"version"`
		Name               string `json:"name"`
		Icon               string `json:"icon"`
		Route              string `json:"route"`
		APIBase            string `json:"api_base"`
		RequiredPermission string `json:"required_permission"`
		Order              int    `json:"order,omitempty"`
	}
	out := make([]moduleView, 0, len(s.modules))
	for _, m := range s.modules {
		if !s.policy.Can(perms, m.RequiredPermission) {
			continue
		}
		out = append(out, moduleView{
			ID: m.ID, Version: m.Version, Name: m.Name, Icon: m.Icon,
			Route: m.Route, APIBase: m.APIBase, RequiredPermission: m.RequiredPermission,
			Order: m.Order,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"modules": out})
}

func (s *Server) publishAuth(kind, username, ip string) {
	s.hub.Publish(events.Event{
		Type:       kind,
		Module:     "core",
		Permission: "core:admin",
		Data:       json.RawMessage(`{"user":` + quoteJSON(username) + `,"ip":` + quoteJSON(ip) + `}`),
	})
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func decodeLimited(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body must contain one json value")
	}
	return nil
}
