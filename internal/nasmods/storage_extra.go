package nasmods

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

// shareView is one active SMB share from smb.conf with its backing volume.
type shareView struct {
	Name       string         `json:"name"`
	Path       string         `json:"path"`
	Comment    string         `json:"comment,omitempty"`
	ReadOnly   bool           `json:"read_only"`
	Browseable bool           `json:"browseable"`
	Mount      string         `json:"mount,omitempty"`
	FSType     string         `json:"fstype,omitempty"`
	Online     bool           `json:"online"`
	Usage      *sysinfo.Usage `json:"usage,omitempty"`
}

type smbShareConfig struct {
	Name       string
	Path       string
	Comment    string
	ReadOnly   bool
	Browseable bool
}

// parseSMBConfig extracts active file shares from an smb.conf file.
func parseSMBConfig(data string) []smbShareConfig {
	var out []smbShareConfig
	var cur *smbShareConfig
	flush := func() {
		if cur != nil && cur.Path != "" {
			out = append(out, *cur)
		}
		cur = nil
	}
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			name := strings.TrimSpace(line[1 : len(line)-1])
			lower := strings.ToLower(name)
			if lower == "global" || lower == "printers" || lower == "print$" || lower == "homes" {
				continue
			}
			cur = &smbShareConfig{Name: name, Browseable: true}
			continue
		}
		if cur == nil {
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:eq]))
		val := strings.TrimSpace(line[eq+1:])
		switch key {
		case "path":
			cur.Path = val
		case "comment":
			cur.Comment = val
		case "read only":
			cur.ReadOnly = parseBool(val)
		case "browseable", "browsable":
			cur.Browseable = parseBool(val)
		case "writeable", "writable":
			if !parseBool(val) {
				cur.ReadOnly = true
			}
		}
	}
	flush()
	return out
}

func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "yes", "true", "on":
		return true
	}
	return false
}

func buildShares(confPath string, mounts []sysinfo.Mount) []shareView {
	raw, err := os.ReadFile(filepath.Clean(confPath))
	if err != nil {
		return []shareView{}
	}
	configs := parseSMBConfig(string(raw))
	out := make([]shareView, 0, len(configs))
	for _, cfg := range configs {
		view := shareView{
			Name: cfg.Name, Path: cfg.Path, Comment: cfg.Comment,
			ReadOnly: cfg.ReadOnly, Browseable: cfg.Browseable,
		}
		mount, fstype := matchMount(cfg.Path, mounts)
		view.Mount = mount
		view.FSType = fstype
		statPath := cfg.Path
		if mount != "" {
			statPath = mount
		}
		if u, err := sysinfo.StatFS(statPath); err == nil {
			view.Usage = &u
		}
		if info, err := os.Stat(cfg.Path); err == nil && info.IsDir() {
			view.Online = true
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func matchMount(path string, mounts []sysinfo.Mount) (string, string) {
	clean := filepath.Clean(path)
	best := ""
	bestFS := ""
	for _, m := range mounts {
		mp := filepath.Clean(m.Mountpoint)
		if mp == "." || mp == "/proc" || mp == "/sys" || mp == "/dev" {
			continue
		}
		if clean == mp || strings.HasPrefix(clean, mp+"/") {
			if len(mp) > len(best) {
				best = mp
				bestFS = m.FSType
			}
		}
	}
	return best, bestFS
}

type arrayMemberView struct {
	Name        string `json:"name"`
	Slot        int    `json:"slot"`
	State       string `json:"state"`
	Device      string `json:"device"`
	SizeBytes   uint64 `json:"size_bytes,omitempty"`
	Model       string `json:"model,omitempty"`
	Serial      string `json:"serial,omitempty"`
	Vendor      string `json:"vendor,omitempty"`
	Type        string `json:"type,omitempty"`
	Temperature int    `json:"temperature,omitempty"`
	ReadBps     uint64 `json:"read_bps"`
	WriteBps    uint64 `json:"write_bps"`
	ArrayState  string `json:"array_state"`
}

type arrayView struct {
	Name          string            `json:"name"`
	Level         string            `json:"level"`
	State         string            `json:"state"`
	Degraded      bool              `json:"degraded"`
	Online        bool              `json:"online"`
	Members       []string          `json:"members"`
	MemberDetails []arrayMemberView `json:"member_details"`
	Expected      int               `json:"expected"`
	Active        int               `json:"active"`
	SizeBytes     uint64            `json:"size_bytes,omitempty"`
	Device        string            `json:"device"`
	Mount         string            `json:"mount,omitempty"`
	FSType        string            `json:"fstype,omitempty"`
	Usage         *sysinfo.Usage    `json:"usage,omitempty"`
	Progress      *sysinfo.Progress `json:"progress,omitempty"`
}

func buildArrays(arrays []sysinfo.RAIDArray, mounts []sysinfo.Mount, disks []sysinfo.BlockDevice, rates map[string]sysinfo.DiskIO) []arrayView {
	diskByName := map[string]sysinfo.BlockDevice{}
	for _, d := range disks {
		diskByName[d.Name] = d
	}
	out := make([]arrayView, 0, len(arrays))
	for _, a := range arrays {
		dev := "/dev/" + a.Name
		view := arrayView{
			Name: a.Name, Level: a.Level, State: a.State,
			Members: a.Members, Expected: a.Expected, Active: a.Active,
			SizeBytes: a.SizeBytes, Progress: a.Progress, Device: dev,
			Degraded: strings.Contains(strings.ToLower(a.State), "degraded") || (a.Expected > 0 && a.Active < a.Expected),
		}
		for _, m := range mounts {
			if filepath.Base(m.Device) == a.Name || m.Device == dev || m.Device == "/dev/md/"+strings.TrimPrefix(a.Name, "md") {
				view.Mount = m.Mountpoint
				view.FSType = m.FSType
				if u, err := sysinfo.StatFS(m.Mountpoint); err == nil {
					view.Usage = &u
					view.Online = true
					if view.SizeBytes == 0 {
						view.SizeBytes = u.Total
					}
				}
				break
			}
		}
		details := a.MemberDetails
		if len(details) == 0 {
			for i, name := range a.Members {
				details = append(details, sysinfo.RAIDMember{Name: name, Slot: i, State: "active"})
			}
		}
		view.MemberDetails = make([]arrayMemberView, 0, len(details))
		for _, m := range details {
			mv := arrayMemberView{
				Name: m.Name, Slot: m.Slot, State: m.State, Device: "/dev/" + m.Name,
				ReadBps: rates[m.Name].ReadBytes, WriteBps: rates[m.Name].WriteBytes,
				ArrayState: a.State, SizeBytes: sysinfo.BlockSizeBytes(m.Name),
			}
			for _, d := range disks {
				if d.Name == m.Name || isPartitionOf(m.Name, d.Name) {
					mv.Model = d.Model
					mv.Serial = d.Serial
					mv.Vendor = d.Vendor
					mv.Type = d.Type
					mv.SizeBytes = d.SizeBytes
					mv.Temperature = d.Temperature
					break
				}
			}
			view.MemberDetails = append(view.MemberDetails, mv)
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

type diskView struct {
	Name        string   `json:"name"`
	Device      string   `json:"device"`
	Model       string   `json:"model,omitempty"`
	Serial      string   `json:"serial,omitempty"`
	Vendor      string   `json:"vendor,omitempty"`
	SizeBytes   uint64   `json:"size_bytes"`
	Rotational  bool     `json:"rotational"`
	Type        string   `json:"type"`
	Temperature int      `json:"temperature,omitempty"`
	Arrays      []string `json:"arrays"`
	ArrayState  string   `json:"array_state,omitempty"`
	Status      string   `json:"status"`
	ReadBps     uint64   `json:"read_bps"`
	WriteBps    uint64   `json:"write_bps"`
}

func buildDisks(disks []sysinfo.BlockDevice, arrays []sysinfo.RAIDArray, rates map[string]sysinfo.DiskIO) []diskView {
	out := make([]diskView, 0, len(disks))
	// Devices referenced by an md array but not present in /sys/block (for
	// example a partition) still get a row.
	seen := map[string]bool{}
	for _, d := range disks {
		seen[d.Name] = true
	}
	var extra []sysinfo.BlockDevice
	for _, a := range arrays {
		for _, m := range a.Members {
			if !seen[m] {
				// Partition member: map to its parent disk if known.
				parent := parentDiskName(m, disks)
				if parent == "" {
					extra = append(extra, sysinfo.BlockDevice{Name: m, Type: "desconhecido"})
					seen[m] = true
				}
			}
		}
	}
	all := append(append([]sysinfo.BlockDevice{}, disks...), extra...)
	for _, d := range all {
		view := diskView{
			Name: d.Name, Device: "/dev/" + d.Name, Model: d.Model, Serial: d.Serial,
			Vendor: d.Vendor, SizeBytes: d.SizeBytes, Rotational: d.Rotational, Type: d.Type,
			Temperature: d.Temperature,
			Arrays:      []string{}, Status: "standby",
			ReadBps: rates[d.Name].ReadBytes, WriteBps: rates[d.Name].WriteBytes,
		}
		degraded := false
		for _, a := range arrays {
			for _, m := range a.Members {
				if m == d.Name || isPartitionOf(m, d.Name) {
					view.Arrays = append(view.Arrays, a.Name)
					view.ArrayState = a.State
					if strings.Contains(strings.ToLower(a.State), "degraded") || (a.Expected > 0 && a.Active < a.Expected) {
						degraded = true
					}
					break
				}
			}
		}
		if len(view.Arrays) > 0 {
			if degraded {
				view.Status = "degraded"
			} else {
				view.Status = "active"
			}
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func isPartitionOf(part, disk string) bool {
	if part == disk {
		return true
	}
	if !strings.HasPrefix(part, disk) {
		return false
	}
	rest := strings.TrimPrefix(part, disk)
	if rest == "" {
		return true
	}
	if strings.HasPrefix(rest, "p") {
		rest = strings.TrimPrefix(rest, "p")
	}
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parentDiskName(part string, disks []sysinfo.BlockDevice) string {
	for _, d := range disks {
		if d.Name != part && isPartitionOf(part, d.Name) {
			return d.Name
		}
	}
	return ""
}
