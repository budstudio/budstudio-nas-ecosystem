// Package sysinfo reads kernel and system data used by the modules.
package sysinfo

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// Iface holds absolute counters for one network interface.
type Iface struct {
	RXBytes   uint64 `json:"rx_bytes"`
	TXBytes   uint64 `json:"tx_bytes"`
	RXPackets uint64 `json:"rx_packets"`
	TXPackets uint64 `json:"tx_packets"`
	RXErrors  uint64 `json:"rx_errors"`
	TXErrors  uint64 `json:"tx_errors"`
}

// NetCounters maps interface name to counters.
type NetCounters map[string]Iface

// ReadNetDev parses /proc/net/dev.
func ReadNetDev() (NetCounters, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := NetCounters{}
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		line := sc.Text()
		if first {
			first = false
			continue
		}
		idx := strings.IndexByte(line, ':')
		if idx < 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		fields := strings.Fields(line[idx+1:])
		if name == "" || len(fields) < 16 {
			continue
		}
		vals := make([]uint64, 16)
		ok := true
		for i := 0; i < 16; i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				ok = false
				break
			}
			vals[i] = v
		}
		if !ok {
			continue
		}
		out[name] = Iface{
			RXBytes: vals[0], RXPackets: vals[1], RXErrors: vals[2],
			TXBytes: vals[8], TXPackets: vals[9], TXErrors: vals[10],
		}
	}
	return out, sc.Err()
}

// IfaceRate is a delta-derived rate for one interface.
type IfaceRate struct {
	Name      string  `json:"name"`
	RXBps     float64 `json:"rx_bps"`
	TXBps     float64 `json:"tx_bps"`
	RXPackets float64 `json:"rx_pps"`
	TXPackets float64 `json:"tx_pps"`
}

// Rates computes per-interface rates between two counter snapshots. Interfaces
// that did not exist in prev get zero rates.
func Rates(prev, cur NetCounters, seconds float64) []IfaceRate {
	if seconds <= 0 {
		return nil
	}
	out := make([]IfaceRate, 0, len(cur))
	for name, now := range cur {
		old, ok := prev[name]
		if !ok {
			old = now
		}
		out = append(out, IfaceRate{
			Name:      name,
			RXBps:     delta(now.RXBytes, old.RXBytes) / seconds,
			TXBps:     delta(now.TXBytes, old.TXBytes) / seconds,
			RXPackets: delta(now.RXPackets, old.RXPackets) / seconds,
			TXPackets: delta(now.TXPackets, old.TXPackets) / seconds,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func delta(now, old uint64) float64 {
	if now < old {
		return 0
	}
	return float64(now - old)
}

// DiskIO holds absolute per-device counters.
type DiskIO struct {
	ReadBytes  uint64 `json:"read_bytes"`
	WriteBytes uint64 `json:"write_bytes"`
	Reads      uint64 `json:"reads"`
	Writes     uint64 `json:"writes"`
}

// ReadDiskStats parses /proc/diskstats (sectors are 512 bytes).
func ReadDiskStats() (map[string]DiskIO, error) {
	f, err := os.Open("/proc/diskstats")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := map[string]DiskIO{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 14 {
			continue
		}
		name := fields[2]
		num := func(i int) uint64 {
			v, _ := strconv.ParseUint(fields[i], 10, 64)
			return v
		}
		out[name] = DiskIO{
			Reads:      num(3),
			ReadBytes:  num(5) * 512,
			Writes:     num(7),
			WriteBytes: num(9) * 512,
		}
	}
	return out, sc.Err()
}

// Mount is one mounted filesystem.
type Mount struct {
	Device     string `json:"device"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype"`
	Options    string `json:"options,omitempty"`
}

// Mounts parses /proc/mounts and decodes octal escapes.
func Mounts() ([]Mount, error) {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []Mount
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		out = append(out, Mount{
			Device:     unescape(fields[0]),
			Mountpoint: unescape(fields[1]),
			FSType:     fields[2],
			Options:    fields[3],
		})
	}
	return out, sc.Err()
}

func unescape(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}

// Usage is statfs output in bytes.
type Usage struct {
	Total   uint64  `json:"total_bytes"`
	Free    uint64  `json:"free_bytes"`
	Avail   uint64  `json:"avail_bytes"`
	Used    uint64  `json:"used_bytes"`
	UsedPct float64 `json:"used_pct"`
}

// StatFS returns usage for one path.
func StatFS(path string) (Usage, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(filepath.Clean(path), &st); err != nil {
		return Usage{}, err
	}
	bs := uint64(st.Bsize)
	total := st.Blocks * bs
	free := st.Bfree * bs
	avail := st.Bavail * bs
	used := total - free
	u := Usage{Total: total, Free: free, Avail: avail, Used: used}
	if total > 0 {
		u.UsedPct = float64(used) / float64(total) * 100
	}
	return u, nil
}

// RAIDMember describes one member slot in a MD array.
type RAIDMember struct {
	Name  string `json:"name"`
	Slot  int    `json:"slot"`
	State string `json:"state"`
}

// RAIDArray is derived from /proc/mdstat.
type RAIDArray struct {
	Name          string       `json:"name"`
	Level         string       `json:"level"`
	State         string       `json:"state"`
	Members       []string     `json:"members"`
	MemberDetails []RAIDMember `json:"member_details,omitempty"`
	Expected      int          `json:"expected"`
	Active        int          `json:"active"`
	SizeBytes     uint64       `json:"size_bytes,omitempty"`
	Progress      *Progress    `json:"progress,omitempty"`
}

// Progress is a resync/recovery/check status.
type Progress struct {
	Kind string  `json:"kind"`
	Pct  float64 `json:"pct"`
}

// MDStat parses /proc/mdstat.
func MDStat() ([]RAIDArray, error) {
	raw, err := os.ReadFile("/proc/mdstat")
	if err != nil {
		return nil, err
	}
	return parseMDStat(string(raw)), nil
}

func parseMDStat(data string) []RAIDArray {
	var out []RAIDArray
	cur := -1
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "Personalities") || strings.HasPrefix(trimmed, "unused") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) > 0 && strings.HasPrefix(fields[0], "md") && strings.Contains(trimmed, ":") {
			arr := RAIDArray{Name: fields[0]}
			i := strings.Index(trimmed, ":")
			rest := strings.Fields(trimmed[i+1:])
			if len(rest) > 0 {
				arr.State = rest[0]
			}
			for _, tok := range rest[1:] {
				if strings.HasPrefix(tok, "raid") || tok == "linear" || tok == "multipath" {
					arr.Level = tok
					continue
				}
				if idx := strings.Index(tok, "["); idx > 0 {
					name := tok[:idx]
					arr.Members = append(arr.Members, name)
					member := RAIDMember{Name: name, State: "active"}
					restTok := tok[idx:]
					if end := strings.Index(restTok, "]"); end > 1 {
						if slot, err := strconv.Atoi(restTok[1:end]); err == nil {
							member.Slot = slot
						}
						flags := restTok[end+1:]
						if strings.Contains(flags, "(F)") {
							member.State = "faulty"
						} else if strings.Contains(flags, "(S)") {
							member.State = "spare"
						} else if strings.Contains(flags, "(W)") {
							member.State = "write_mostly"
						} else if strings.Contains(flags, "(R)") {
							member.State = "replacement"
						}
					}
					arr.MemberDetails = append(arr.MemberDetails, member)
				}
			}
			arr.Active = len(arr.Members)
			arr.Expected = arr.Active
			out = append(out, arr)
			cur = len(out) - 1
			continue
		}
		if cur < 0 {
			continue
		}
		if arr := &out[cur]; arr.SizeBytes == 0 {
			for i, tok := range fields {
				if tok == "blocks" && i > 0 {
					if blocks, err := strconv.ParseUint(fields[i-1], 10, 64); err == nil {
						arr.SizeBytes = blocks * 1024
					}
					break
				}
			}
		}
		if i := strings.Index(trimmed, "["); i >= 0 {
			if end := strings.Index(trimmed[i:], "]"); end > 2 {
				spec := trimmed[i+1 : i+end]
				if slash := strings.Index(spec, "/"); slash > 0 {
					if expected, err1 := strconv.Atoi(spec[:slash]); err1 == nil {
						if active, err2 := strconv.Atoi(spec[slash+1:]); err2 == nil {
							out[cur].Expected = expected
							out[cur].Active = active
						}
					}
				}
			}
		}
		for _, kind := range []string{"resync", "recovery", "reshape", "check"} {
			marker := kind + " ="
			i := strings.Index(line, marker)
			if i < 0 {
				continue
			}
			rest := line[i+len(marker):]
			if j := strings.Index(rest, "%"); j > 0 {
				if p, err := strconv.ParseFloat(strings.TrimSpace(rest[:j]), 64); err == nil {
					out[cur].Progress = &Progress{Kind: kind, Pct: p}
				}
			}
			break
		}
	}
	return out
}

// MemInfo is a subset of /proc/meminfo in bytes.
type MemInfo struct {
	Total     uint64 `json:"total"`
	Free      uint64 `json:"free"`
	Available uint64 `json:"available"`
	Buffers   uint64 `json:"buffers"`
	Cached    uint64 `json:"cached"`
	SwapTotal uint64 `json:"swap_total"`
	SwapFree  uint64 `json:"swap_free"`
}

// Mem reads /proc/meminfo.
func Mem() (MemInfo, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return MemInfo{}, err
	}
	defer func() { _ = f.Close() }()
	vals := map[string]uint64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		vals[key] = v * 1024
	}
	return MemInfo{
		Total: vals["MemTotal"], Free: vals["MemFree"], Available: vals["MemAvailable"],
		Buffers: vals["Buffers"], Cached: vals["Cached"],
		SwapTotal: vals["SwapTotal"], SwapFree: vals["SwapFree"],
	}, sc.Err()
}

// CPUPercent returns the busy percentage between two /proc/stat snapshots.
type CPUTimes struct {
	Total uint64
	Idle  uint64
}

// ReadCPUTimes reads the aggregate cpu line from /proc/stat.
func ReadCPUTimes() (CPUTimes, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return CPUTimes{}, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return CPUTimes{}, errors.New("sysinfo: empty /proc/stat")
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return CPUTimes{}, errors.New("sysinfo: malformed /proc/stat")
	}
	var total uint64
	var idle uint64
	for i, fld := range fields[1:] {
		v, err := strconv.ParseUint(fld, 10, 64)
		if err != nil {
			continue
		}
		total += v
		if i == 3 || i == 4 { // idle + iowait
			idle += v
		}
	}
	return CPUTimes{Total: total, Idle: idle}, nil
}

// CPUPercent derives busy percent from two snapshots.
func CPUPercent(prev, cur CPUTimes) float64 {
	dt := float64(cur.Total - prev.Total)
	if dt <= 0 {
		return 0
	}
	di := float64(cur.Idle - prev.Idle)
	pct := (dt - di) / dt * 100
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// Uname returns nodename, release and machine.
func Uname() (string, string, string) {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return "", "", ""
	}
	return chars(u.Nodename[:]), chars(u.Release[:]), chars(u.Machine[:])
}

func chars[T int8 | byte](buf []T) string {
	b := make([]byte, 0, len(buf))
	for _, c := range buf {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}

// Uptime returns seconds since boot.
func Uptime() (float64, error) {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0, fmt.Errorf("sysinfo: malformed uptime")
	}
	return strconv.ParseFloat(fields[0], 64)
}
