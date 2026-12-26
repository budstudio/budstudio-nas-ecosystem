package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/session"
	"github.com/coder/websocket"
)

func (s *Server) eventAllowed(ev events.Event, perms []string) bool {
	if ev.Permission == "" {
		return true
	}
	return s.policy.Can(perms, ev.Permission)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch, unsub := s.hub.Subscribe()
	defer unsub()

	send := func(ev events.Event) {
		if !s.eventAllowed(ev, perms) {
			return
		}
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, data)
	}

	for _, ev := range s.hub.History() {
		send(ev)
	}
	flusher.Flush()

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			send(ev)
			flusher.Flush()
		case <-ping.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request, sess session.Session, perms []string) {
	if !originAllowed(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin websocket denied"})
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // origin checked above (r.Host comparison)
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()

	ctx := r.Context()
	ch, unsub := s.hub.Subscribe()
	defer unsub()

	// Read side detects client disconnects; messages are ignored.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	write := func(ev events.Event) bool {
		data, err := json.Marshal(ev)
		if err != nil {
			return true
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return conn.Write(wctx, websocket.MessageText, data) == nil
	}
	for _, ev := range s.hub.History() {
		if s.eventAllowed(ev, perms) && !write(ev) {
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if s.eventAllowed(ev, perms) && !write(ev) {
				return
			}
		}
	}
}
