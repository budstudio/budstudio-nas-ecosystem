package nasmods

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

type storageConfig struct {
	Mounts      []string `json:"mounts"`
	IncludeRoot bool     `json:"include_root"`
	AlertPct    float64  `json:"alert_pct"`
	SMBConf     string   `json:"smb_conf"`
}

type storageModule struct {
	db      *sql.DB
	log     *slog.Logger
	bus     *events.Client
	mounts  []string
	alert   float64
	smbConf string

	mu       sync.Mutex
	prevDisk map[string]sysinfo.DiskIO
	prevAt   time.Time
	rates    map[string]sysinfo.DiskIO
	lastFire map[string]time.Time
}

func newStorage(o Options) (*storageModule, error) {
	db, err := modulekit.OpenDB(o.DBPath("storage"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS samples(
  ts INTEGER NOT NULL,
  vol TEXT NOT NULL,
  used_pct REAL NOT NULL,
  read_bps REAL NOT NULL,
  write_bps REAL NOT NULL,
  PRIMARY KEY(ts, vol)
);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := storageConfig{IncludeRoot: true, AlertPct: 90, SMBConf: "/etc/samba/smb.conf"}
	if err := modulekit.LoadConfig(filepath.Join(o.EtcDir, "storage.json"), &cfg); err != nil {
		o.Logger.Warn("storage: invalid config, using defaults", "err", err)
	}
	if len(cfg.Mounts) == 0 {
		cfg.Mounts = discoverMounts(cfg.IncludeRoot)
	}
	if cfg.AlertPct <= 0 || cfg.AlertPct > 100 {
		cfg.AlertPct = 90
	}
	if strings.TrimSpace(cfg.SMBConf) == "" {
		cfg.SMBConf = "/etc/samba/smb.conf"
	}
	return &storageModule{
		db: db, log: o.Logger, bus: o.Bus, mounts: cfg.Mounts, alert: cfg.AlertPct,
		smbConf: cfg.SMBConf,
		rates:   map[string]sysinfo.DiskIO{}, lastFire: map[string]time.Time{},
	}, nil
}

func discoverMounts(includeRoot bool) []string {
	mounts, err := sysinfo.Mounts()
	if err != nil {
		if includeRoot {
			return []string{"/"}
		}
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, m := range mounts {
		if seen[m.Mountpoint] {
			continue
		}
		if strings.HasPrefix(m.Mountpoint, "/srv/") || strings.HasPrefix(m.Mountpoint, "/mnt/") ||
			(includeRoot && m.Mountpoint == "/") {
			seen[m.Mountpoint] = true
			out = append(out, m.Mountpoint)
		}
	}
	sort.Strings(out)
	return out
}

func (s *storageModule) ID() string { return "storage" }

func (s *storageModule) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "module": "storage", "version": modulekit.Version})
	})
	mux.HandleFunc("GET /summary", s.handleSummary)
	mux.HandleFunc("GET /history", s.handleHistory)
	mux.HandleFunc("GET /arrays", s.handleArrays)
	mux.HandleFunc("GET /disks", s.handleDisks)
	mux.HandleFunc("GET /shares", s.handleShares)
	return modulekit.RequireIdentity(mux)
}

func (s *storageModule) Start(ctx context.Context) {
	go func() {
		s.sample()
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.sample()
				s.prune()
			}
		}
	}()
}

func (s *storageModule) Close() error { return s.db.Close() }

func (s *storageModule) diskRates() map[string]sysinfo.DiskIO {
	cur, err := sysinfo.ReadDiskStats()
	if err != nil {
		return map[string]sysinfo.DiskIO{}
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prevDisk == nil {
		s.prevDisk = cur
		s.prevAt = now
		return map[string]sysinfo.DiskIO{}
	}
	dt := now.Sub(s.prevAt).Seconds()
	if dt < 0.5 {
		return s.rates
	}
	out := make(map[string]sysinfo.DiskIO, len(cur))
	for dev, c := range cur {
		p := s.prevDisk[dev]
		r := sysinfo.DiskIO{
			ReadBytes:  bpsDelta(c.ReadBytes, p.ReadBytes, dt),
			WriteBytes: bpsDelta(c.WriteBytes, p.WriteBytes, dt),
			Reads:      bpsDelta(c.Reads, p.Reads, dt),
			Writes:     bpsDelta(c.Writes, p.Writes, dt),
		}
		out[dev] = r
	}
	s.prevDisk = cur
	s.prevAt = now
	s.rates = out
	return out
}

func bpsDelta(now, old uint64, seconds float64) uint64 {
	if now < old || seconds <= 0 {
		return 0
	}
	return uint64(float64(now-old) / seconds)
}

type storageSnapshot struct {
	generated time.Time
	volumes   []volumeView
	arrays    []arrayView
	disks     []diskView
	shares    []shareView
	members   []map[string]any
	system    sysinfo.Usage
	alertPct  float64
}

type volumeView struct {
	Name      string            `json:"name"`
	Mount     string            `json:"mount"`
	Device    string            `json:"device"`
	FSType    string            `json:"fstype"`
	Usage     sysinfo.Usage     `json:"usage"`
	ReadBps   uint64            `json:"read_bps"`
	WriteBps  uint64            `json:"write_bps"`
	Online    bool              `json:"online"`
	Alert     bool              `json:"alert"`
	RAID      string            `json:"raid,omitempty"`
	RAIDState string            `json:"raid_state,omitempty"`
	Progress  *sysinfo.Progress `json:"progress,omitempty"`
}

func (s *storageModule) snapshot() storageSnapshot {
	rates := s.diskRates()
	mounts, _ := sysinfo.Mounts()
	fsOf := map[string]string{}
	devOf := map[string]string{}
	for _, m := range mounts {
		fsOf[m.Mountpoint] = m.FSType
		devOf[m.Mountpoint] = m.Device
	}

	arrays, _ := sysinfo.MDStat()
	byDevice := map[string]sysinfo.RAIDArray{}
	for _, a := range arrays {
		byDevice["/dev/"+a.Name] = a
	}

	volumes := make([]volumeView, 0, len(s.mounts))
	for _, mount := range s.mounts {
		u, err := sysinfo.StatFS(mount)
		dev := devOf[mount]
		name := filepath.Base(mount)
		if mount == "/" {
			name = "sistema"
		} else if a, ok := byDevice[dev]; ok {
			level := strings.ToUpper(strings.TrimPrefix(strings.ToLower(a.Level), "raid"))
			name = fmt.Sprintf("RAID %s (%s)", level, a.Name)
		} else if strings.HasPrefix(mount, "/mnt/") {
			name = filepath.Base(mount)
		}
		vol := volumeView{
			Name: name, Mount: mount, Device: dev, FSType: fsOf[mount],
			Usage: u, Online: err == nil,
			Alert:    err == nil && u.UsedPct >= s.alert,
			ReadBps:  rates[filepath.Base(dev)].ReadBytes,
			WriteBps: rates[filepath.Base(dev)].WriteBytes,
		}
		if a, ok := byDevice[dev]; ok {
			vol.RAID = a.Level
			vol.RAIDState = a.State
			vol.Progress = a.Progress
			if a.Progress != nil || strings.Contains(strings.ToLower(a.State), "degraded") {
				vol.Alert = true
			}
			vol.ReadBps = 0
			vol.WriteBps = 0
			for _, member := range a.Members {
				vol.ReadBps += rates[member].ReadBytes
				vol.WriteBps += rates[member].WriteBytes
			}
		}
		if err != nil {
			vol.Alert = false
		}
		volumes = append(volumes, vol)
		s.emitAlert(vol.Mount, vol.Alert, u.UsedPct)
	}

	blockDevices, _ := sysinfo.BlockDevices()
	arrayViews := buildArrays(arrays, mounts, blockDevices, rates)
	diskViews := buildDisks(blockDevices, arrays, rates)
	shares := buildShares(s.smbConf, mounts)

	members := []map[string]any{}
	for _, a := range arrays {
		for _, name := range a.Members {
			members = append(members, map[string]any{
				"array": a.Name, "name": name,
				"read_bps": rates[name].ReadBytes, "write_bps": rates[name].WriteBytes,
			})
		}
	}

	systemUsage, _ := sysinfo.StatFS("/")
	return storageSnapshot{
		generated: time.Now().UTC(), volumes: volumes, arrays: arrayViews,
		disks: diskViews, shares: shares, members: members,
		system: systemUsage, alertPct: s.alert,
	}
}

func (s *storageModule) handleSummary(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot()
	modulekit.JSON(w, http.StatusOK, map[string]any{
		"generated": snap.generated,
		"volumes":   snap.volumes,
		"arrays":    snap.arrays,
		"disks":     snap.disks,
		"shares":    snap.shares,
		"members":   snap.members,
		"system":    snap.system,
		"alert_pct": snap.alertPct,
	})
}

func (s *storageModule) handleArrays(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot()
	modulekit.JSON(w, http.StatusOK, map[string]any{"generated": snap.generated, "arrays": snap.arrays})
}

func (s *storageModule) handleDisks(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot()
	modulekit.JSON(w, http.StatusOK, map[string]any{"generated": snap.generated, "disks": snap.disks})
}

func (s *storageModule) handleShares(w http.ResponseWriter, r *http.Request) {
	snap := s.snapshot()
	modulekit.JSON(w, http.StatusOK, map[string]any{"generated": snap.generated, "shares": snap.shares})
}

func (s *storageModule) emitAlert(mount string, alert bool, pct float64) {
	if !alert {
		return
	}
	s.mu.Lock()
	last := s.lastFire[mount]
	if time.Since(last) < time.Hour {
		s.mu.Unlock()
		return
	}
	s.lastFire[mount] = time.Now()
	s.mu.Unlock()
	data, _ := json.Marshal(map[string]any{"mount": mount, "used_pct": pct})
	modulekit.Publish(s.bus, events.Event{Type: "storage.alert", Permission: "storage:read", Data: data})
}

func (s *storageModule) sample() {
	rates := s.diskRates()
	mounts, _ := sysinfo.Mounts()
	devOf := map[string]string{}
	for _, m := range mounts {
		devOf[m.Mountpoint] = m.Device
	}
	now := time.Now().Unix()
	for _, mount := range s.mounts {
		u, err := sysinfo.StatFS(mount)
		if err != nil {
			continue
		}
		dev := filepath.Base(devOf[mount])
		if _, err := s.db.Exec(
			`INSERT OR REPLACE INTO samples(ts, vol, used_pct, read_bps, write_bps) VALUES(?,?,?,?,?)`,
			now, mount, u.UsedPct, rates[dev].ReadBytes, rates[dev].WriteBytes); err != nil {
			s.log.Warn("storage: sample insert failed", "err", err)
		}
	}
}

func (s *storageModule) prune() {
	cutoff := time.Now().Add(-180 * 24 * time.Hour).Unix()
	if _, err := s.db.Exec(`DELETE FROM samples WHERE ts < ?`, cutoff); err != nil {
		s.log.Warn("storage: prune failed", "err", err)
	}
}

func (s *storageModule) handleHistory(w http.ResponseWriter, r *http.Request) {
	span := modulekit.ParseDurationRange(r.URL.Query().Get("range"), 24*time.Hour)
	since := time.Now().Add(-span).Unix()
	query := `SELECT ts, vol, used_pct, read_bps, write_bps FROM samples WHERE ts >= ?`
	args := []any{since}
	if vol := r.URL.Query().Get("vol"); vol != "" {
		query += ` AND vol = ?`
		args = append(args, vol)
	}
	query += ` ORDER BY ts LIMIT 20000`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "history query failed")
		return
	}
	defer func() { _ = rows.Close() }()
	type point struct {
		TS       int64   `json:"ts"`
		Vol      string  `json:"vol"`
		UsedPct  float64 `json:"used_pct"`
		ReadBps  float64 `json:"read_bps"`
		WriteBps float64 `json:"write_bps"`
	}
	points := []point{}
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.TS, &p.Vol, &p.UsedPct, &p.ReadBps, &p.WriteBps); err != nil {
			continue
		}
		points = append(points, p)
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"range": span.String(), "points": points})
}
