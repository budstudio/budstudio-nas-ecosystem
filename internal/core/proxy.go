package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/modules"
)

func unixTransport(socket string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConns:          16,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
}

func (s *Server) moduleHandler(m modules.Manifest) http.Handler {
	proxy := &httputil.ReverseProxy{
		Transport:     unixTransport(m.Socket),
		FlushInterval: 100 * time.Millisecond,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = "module"
			rest := strings.TrimPrefix(pr.In.URL.Path, m.APIBase)
			if rest == "" {
				rest = "/"
			}
			pr.Out.URL.Path = rest
			pr.Out.URL.RawPath = ""
			pr.Out.Host = "nas-" + m.ID
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			s.log.Error("proxy: module unavailable", "module", m.ID, "err", err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "module " + m.ID + " unavailable"})
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, err := s.currentSession(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		perms := s.permissionsFor(sess.Groups)
		if !s.csrfOK(w, r, sess, perms) {
			return
		}
		required := m.RequiredPermission
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			required = m.ID + ":write"
		}
		if strings.Contains(r.URL.Path, "/admin/") || strings.HasSuffix(r.URL.Path, "/admin") {
			required = m.ID + ":admin"
		}
		if !s.policy.Can(perms, required) {
			s.log.Warn("authz: denied", "module", m.ID, "user", sess.Username, "required", required)
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "permission denied: " + required})
			return
		}

		// Overwrite any client-supplied identity headers.
		r.Header.Del("X-Nas-User")
		r.Header.Del("X-Nas-Groups")
		r.Header.Del("X-Nas-Permissions")
		r.Header.Del("X-Nas-Session")
		r.Header.Set("X-NAS-User", sess.Username)
		r.Header.Set("X-NAS-Groups", strings.Join(sess.Groups, ","))
		r.Header.Set("X-NAS-Permissions", strings.Join(perms, ","))
		r.Header.Set("X-NAS-Session", sess.ID)
		r.Header.Set("X-Forwarded-For", clientIP(r))
		r.Header.Set("X-Real-IP", clientIP(r))
		proxy.ServeHTTP(w, r)
	})
}
