package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func TestHubPublishHistory(t *testing.T) {
	h := NewHub(2)
	ch, cancel := h.Subscribe()
	defer cancel()

	h.Publish(Event{Type: "a", Module: "network"})
	h.Publish(Event{Type: "b", Module: "network"})
	h.Publish(Event{Type: "c", Module: "network"})

	if got := h.History(); len(got) != 2 || got[1].Type != "c" {
		t.Fatalf("history=%+v", got)
	}
	for i := 0; i < 3; i++ {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("missing event")
		}
	}
}

func TestSocketRoundtrip(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "run", "events.sock")
	h := NewHub(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logger := slog.New(slog.NewTextHandler(testWriter{t}, nil))
	done := make(chan error, 1)
	go func() { done <- h.Serve(ctx, sock, logger) }()
	time.Sleep(100 * time.Millisecond)

	ch, unsub := h.Subscribe()
	defer unsub()

	c := &Client{Socket: sock, Module: "storage"}
	if err := c.Publish(Event{Type: "storage.alert", Permission: "storage:read", Data: json.RawMessage(`{"pct":91}`)}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		if ev.Module != "storage" || ev.Permission != "storage:read" {
			t.Fatalf("bad event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("event not received")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not stop")
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(string(p))
	return len(p), nil
}
