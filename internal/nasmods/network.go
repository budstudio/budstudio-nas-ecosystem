// Package nasmods implements the data modules served by nas-module.
package nasmods

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

type networkModule struct {
	db       *sql.DB
	log      *slog.Logger
	bus      *events.Client
	capacity float64
	hostname string

	mu      sync.Mutex
	prev    sysinfo.NetCounters
	prevAt  time.Time
	cpu     sysinfo.CPUTimes
	cpuAt   time.Time
	cpuPct  float64
	lastBar time.Time
}

func newNetwork(o Options) (*networkModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("network"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS samples(
  ts INTEGER PRIMARY KEY,
  rx INTEGER NOT NULL,
  tx INTEGER NOT NULL,
  util_pct REAL NOT NULL,
  smb_sessions INTEGER NOT NULL DEFAULT 0,
  capacity_bps INTEGER NOT NULL DEFAULT 0
);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	host, _, _ := sysinfo.Uname()
	capBps := 0.0
	if raw := os.Getenv("NAS_NET_CAPACITY_BPS"); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			capBps = v
		}
	}
	if capBps <= 0 {
		if raw := os.Getenv("NAS_NET_CAPACITY_GBPS"); raw != "" {
			if v, err := strconv.ParseFloat(raw, 64); err == nil {
				capBps = v * 1e9
			}
		}
	}
	return &networkModule{db: db, log: o.Logger, bus: o.Bus, capacity: capBps, hostname: host}, nil
}

func (n *networkModule) ID() string { return "network" }

func (n *networkModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "module": "network", "version": modulekit.Version})
	})
	mux.HandleFunc("GET /summary", n.handleSummary)
	mux.HandleFunc("GET /history", n.handleHistory)
	return modulekit.RequireIdentity(mux)
}

func (n *networkModule) Start(ctx context.Context) {
	go func() {
		n.sample()
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				n.sample()
				n.prune()
			}
		}
	}()
}

func (n *networkModule) Close() error { return n.db.Close() }

func (n *networkModule) handleSummary(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	counters, err := sysinfo.ReadNetDev()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "cannot read /proc/net/dev")
		return
	}
	n.mu.Lock()
	var rates []sysinfo.IfaceRate
	if n.prev != nil {
		elapsed := now.Sub(n.prevAt).Seconds()
		if elapsed > 0.2 {
			rates = sysinfo.Rates(n.prev, counters, elapsed)
		}
	}
	if rates == nil {
		rates = sysinfo.Rates(counters, counters, 1)
	}
	totalRX, totalTX := sumRates(rates)
	n.prev = counters
	n.prevAt = now
	cpuPct := n.cpuPercentLocked(now)
	n.mu.Unlock()

	used := totalRX + totalTX
	util := 0.0
	if n.capacity > 0 {
		util = used / n.capacity * 100
		if util > 100 {
			util = 100
		}
	}

	mem, _ := sysinfo.Mem()
	uptime, _ := sysinfo.Uptime()
	smb := smbSessionCount(r.Context())
	n.emitIfHot(util, smb)

	modulekit.JSON(w, http.StatusOK, map[string]any{
		"generated":       now.UTC(),
		"host":            n.hostname,
		"rx_bps":          totalRX,
		"tx_bps":          totalTX,
		"util_pct":        util,
		"capacity_bps":    n.capacity,
		"interfaces":      rates,
		"smb_sessions":    smb,
		"uptime_seconds":  uptime,
		"cpu_pct":         cpuPct,
		"memory":          mem,
		"accounting":      false,
		"accounting_note": "per-IP accounting moved to Samba full_audit in nas-activity",
	})
}

func (n *networkModule) cpuPercentLocked(now time.Time) float64 {
	cur, err := sysinfo.ReadCPUTimes()
	if err != nil {
		return n.cpuPct
	}
	if n.cpuAt.IsZero() || now.Sub(n.cpuAt) < 100*time.Millisecond {
		if n.cpuAt.IsZero() {
			n.cpu = cur
			n.cpuAt = now
		}
		return n.cpuPct
	}
	n.cpuPct = sysinfo.CPUPercent(n.cpu, cur)
	n.cpu = cur
	n.cpuAt = now
	return n.cpuPct
}

func (n *networkModule) emitIfHot(util float64, smb int) {
	n.mu.Lock()
	allow := time.Since(n.lastBar) > 15*time.Minute
	if allow {
		n.lastBar = time.Now()
	}
	n.mu.Unlock()
	if util >= 90 && allow {
		data, _ := json.Marshal(map[string]any{"util_pct": util, "smb_sessions": smb})
		modulekit.Publish(n.bus, events.Event{Type: "network.saturated", Permission: "network:read", Data: data})
	}
}

func (n *networkModule) sample() {
	counters, err := sysinfo.ReadNetDev()
	if err != nil {
		return
	}
	now := time.Now()
	n.mu.Lock()
	prev, prevAt := n.prev, n.prevAt
	n.prev = counters
	n.prevAt = now
	n.mu.Unlock()

	rx, tx, util := 0.0, 0.0, 0.0
	if prev != nil && now.Sub(prevAt).Seconds() > 0.2 {
		rates := sysinfo.Rates(prev, counters, now.Sub(prevAt).Seconds())
		rx, tx = sumRates(rates)
		if n.capacity > 0 {
			util = (rx + tx) / n.capacity * 100
		}
	}
	if _, err := n.db.Exec(
		`INSERT OR REPLACE INTO samples(ts, rx, tx, util_pct, smb_sessions, capacity_bps) VALUES(?,?,?,?,?,?)`,
		now.Unix(), int64(rx), int64(tx), util, 0, int64(n.capacity)); err != nil {
		n.log.Warn("network: sample insert failed", "err", err)
	}
}

func (n *networkModule) prune() {
	cutoff := time.Now().Add(-180 * 24 * time.Hour).Unix()
	if _, err := n.db.Exec(`DELETE FROM samples WHERE ts < ?`, cutoff); err != nil {
		n.log.Warn("network: prune failed", "err", err)
	}
}

func (n *networkModule) handleHistory(w http.ResponseWriter, r *http.Request) {
	span := modulekit.ParseDurationRange(r.URL.Query().Get("range"), 24*time.Hour)
	since := time.Now().Add(-span).Unix()
	rows, err := n.db.Query(`SELECT ts, rx, tx, util_pct FROM samples WHERE ts >= ? ORDER BY ts LIMIT 20000`, since)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "history query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	type point struct {
		TS   int64   `json:"ts"`
		RX   int64   `json:"rx"`
		TX   int64   `json:"tx"`
		Util float64 `json:"util_pct"`
	}
	points := []point{}
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.TS, &p.RX, &p.TX, &p.Util); err != nil {
			continue
		}
		points = append(points, p)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"range": span.String(), "points": points})
}

func sumRates(rates []sysinfo.IfaceRate) (rx, tx float64) {
	for _, r := range rates {
		if virtualIface(r.Name) {
			continue
		}
		rx += r.RXBps
		tx += r.TXBps
	}
	return rx, tx
}

func virtualIface(name string) bool {
	prefixes := []string{"lo", "veth", "docker", "br-", "virbr", "tap", "tun", "wg", "vnet"}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func smbSessionCount(ctx context.Context) int {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "smbstatus", "-b").Output()
	if err != nil {
		return 0
	}
	count := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "PID") && strings.Contains(line, "Username") {
			continue
		}
		if strings.TrimSpace(line) != "" && len(strings.Fields(line)) >= 6 {
			count++
		}
	}
	return count
}
