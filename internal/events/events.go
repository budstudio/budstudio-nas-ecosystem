// Package events implements the internal event bus over a Unix socket.
//
// Modules publish newline-delimited JSON events to /run/nas-core/events.sock.
// nas-core fans them out to SSE/WebSocket subscribers after permission
// filtering.
package events

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"
)

// Event is a single bus message.
type Event struct {
	ID         int64           `json:"id"`
	Type       string          `json:"type"`
	Module     string          `json:"module"`
	Permission string          `json:"permission,omitempty"`
	At         time.Time       `json:"at"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// Hub fans events out to subscribers and keeps a short history.
type Hub struct {
	mu      sync.RWMutex
	subs    map[int64]chan Event
	nextSub int64
	nextID  int64
	history []Event
	max     int
}

// NewHub returns a hub that keeps the last max events.
func NewHub(max int) *Hub {
	if max <= 0 {
		max = 100
	}
	return &Hub{subs: map[int64]chan Event{}, max: max}
}

// Publish broadcasts an event and appends it to history.
func (h *Hub) Publish(ev Event) {
	h.mu.Lock()
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	h.nextID++
	ev.ID = h.nextID
	if ev.Data == nil {
		ev.Data = json.RawMessage(`{}`)
	}
	h.history = append(h.history, ev)
	if len(h.history) > h.max {
		h.history = append([]Event(nil), h.history[len(h.history)-h.max:]...)
	}
	subs := make([]chan Event, 0, len(h.subs))
	for _, ch := range h.subs {
		subs = append(subs, ch)
	}
	h.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default: // slow subscriber: drop, do not block publishers
		}
	}
}

// Subscribe returns a channel and a cancel function.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)
	h.mu.Lock()
	h.nextSub++
	id := h.nextSub
	h.subs[id] = ch
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, id)
		h.mu.Unlock()
		close(ch)
	}
}

// History returns a copy of the recent events.
func (h *Hub) History() []Event {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]Event(nil), h.history...)
}

// Serve reads events from the Unix socket until ctx is done.
func (h *Hub) Serve(ctx context.Context, path string, log *slog.Logger) error {
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		return err
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	if err := os.Chmod(path, 0o660); err != nil {
		log.Warn("events: chmod socket failed", "err", err)
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			log.Warn("events: accept failed", "err", err)
			continue
		}
		go h.handleConn(conn, log)
	}
}

func (h *Hub) handleConn(conn net.Conn, log *slog.Logger) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	r := bufio.NewReader(io.LimitReader(conn, 1<<20))
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var ev Event
			if jerr := json.Unmarshal(line, &ev); jerr != nil {
				log.Warn("events: invalid message", "err", jerr)
			} else if ev.Type != "" {
				h.Publish(ev)
			}
		}
		if err != nil {
			return
		}
	}
}

// Client publishes events to the hub.
type Client struct {
	Socket string
	Module string
}

// Publish writes one event to the core socket.
func (c *Client) Publish(ev Event) error {
	if c == nil || c.Socket == "" {
		return nil
	}
	if ev.Module == "" {
		ev.Module = c.Module
	}
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", c.Socket, 2*time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = conn.Write(append(line, '\n'))
	return err
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			return path[:i]
		}
	}
	return "."
}
