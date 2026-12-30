package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modules"
)

type activityPayload struct {
	User   string `json:"user"`
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Path   string `json:"path"`
	Source string `json:"source"`
	Client string `json:"client"`
	Detail string `json:"detail"`
}

// recordEventsLoop turns bus events into persisted activity rows.
func (s *Server) recordEventsLoop(ctx context.Context) {
	ch, unsub := s.hub.Subscribe()
	defer unsub()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			s.handleActivityBusEvent(ev)
		}
	}
}

func (s *Server) handleActivityBusEvent(ev events.Event) {
	switch ev.Type {
	case "activity.event":
		var p activityPayload
		if err := json.Unmarshal(ev.Data, &p); err != nil {
			return
		}
		if p.User == "" {
			p.User = "system"
		}
		s.recordActivity(p)
	case "auth.login", "auth.login_failed", "auth.logout":
		var data struct {
			User string `json:"user"`
			IP   string `json:"ip"`
		}
		_ = json.Unmarshal(ev.Data, &data)
		action := strings.TrimPrefix(ev.Type, "auth.")
		kind := "auth"
		if action == "login_failed" {
			kind = "denied"
		}
		s.recordActivity(activityPayload{
			User: data.User, Kind: kind, Action: action,
			Source: "web", Client: data.IP,
			Detail: action + " via painel web",
		})
	}
}

func (s *Server) recordActivityAsync(p activityPayload) {
	go s.recordActivity(p)
}

func (s *Server) recordActivity(p activityPayload) {
	m, ok := findModule(s.modules, "activity")
	if !ok {
		return
	}
	if p.User == "" {
		p.User = "system"
	}
	body, err := json.Marshal(p)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://nas-activity/events", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-NAS-User", p.User)
	req.Header.Set("X-NAS-Groups", "openmediavault-admin")
	req.Header.Set("X-NAS-Permissions", "activity:write")
	client := &http.Client{Transport: unixTransport(m.Socket), Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		s.log.Debug("activity: record failed", "err", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		s.log.Warn("activity: module rejected event", "status", resp.StatusCode, "action", p.Action)
	}
}

func findModule(list []modules.Manifest, id string) (modules.Manifest, bool) {
	for _, m := range list {
		if m.ID == id {
			return m, true
		}
	}
	return modules.Manifest{}, false
}
