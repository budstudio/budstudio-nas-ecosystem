package nasmods

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

// fileRoot is one browsable root shown on the files page.
type fileRoot struct {
	Path     string         `json:"path"`
	Label    string         `json:"label,omitempty"`
	Sublabel string         `json:"sublabel,omitempty"`
	Raid     string         `json:"raid,omitempty"`
	Proto    string         `json:"proto,omitempty"`
	Dev      string         `json:"dev,omitempty"`
	Network  bool           `json:"network,omitempty"`
	External bool           `json:"external,omitempty"`
	ReadOnly bool           `json:"read_only,omitempty"`
	Usage    *sysinfo.Usage `json:"usage,omitempty"`
}

var networkFSTypes = map[string]string{
	"cifs": "smb", "smb3": "smb", "smbfs": "smb",
	"nfs": "nfs", "nfs4": "nfs",
	"fuse.sshfs": "sshfs", "fuse.rclone": "rclone", "davfs2": "webdav",
}

var externalPrefixes = []string{"/media/transfer/", "/media/", "/mnt/", "/run/media/"}

// resolveFileRoots expands configured roots into explorer-like roots:
// RAID bucket folders, mounted network shares and external media.
func resolveFileRoots(configured []string) ([]string, []fileRoot) {
	mounts, _ := sysinfo.Mounts()
	arrays, _ := sysinfo.MDStat()
	raidByDev := map[string]string{}
	for _, a := range arrays {
		level := strings.ToUpper(a.Level)
		if level == "" {
			level = "RAID"
		}
		raidByDev["/dev/"+a.Name] = level
	}
	mountByPath := map[string]sysinfo.Mount{}
	for _, m := range mounts {
		mountByPath[filepath.Clean(m.Mountpoint)] = m
	}
	var roots []fileRoot
	seen := map[string]bool{}
	add := func(r fileRoot) {
		r.Path = filepath.Clean(r.Path)
		if r.Path == "" || seen[r.Path] {
			return
		}
		if info, err := os.Stat(r.Path); err != nil || !info.IsDir() {
			return
		}
		if r.Label == "" {
			r.Label = filepath.Base(r.Path)
		}
		seen[r.Path] = true
		if u, err := sysinfo.StatFS(r.Path); err == nil {
			r.Usage = &u
		}
		roots = append(roots, r)
	}

	addRaid := func(dir, mountPoint string) {
		cleanDir := filepath.Clean(dir)
		cleanMount := filepath.Clean(mountPoint)
		raid := ""
		if m, ok := mountByPath[cleanMount]; ok {
			if level, ok := raidByDev[filepath.Clean(m.Device)]; ok {
				raid = level
			}
		}
		if raid == "" {
			// Mountpoint can be nested below the real mount (bucket dir).
			for mp, m := range mountByPath {
				if cleanMount == mp || strings.HasPrefix(cleanMount, mp+string(filepath.Separator)) {
					if level, ok := raidByDev[filepath.Clean(m.Device)]; ok {
						raid = level
						break
					}
				}
			}
		}
		sub := raid
		if u, err := sysinfo.StatFS(cleanDir); err == nil {
			if sub != "" {
				sub += " · "
			}
			sub += humanBytes(u.Total)
		}
		add(fileRoot{
			Path: cleanDir, Label: filepath.Base(cleanDir), Sublabel: sub,
			Raid: raid, ReadOnly: false,
		})
	}

	for _, raw := range configured {
		root := filepath.Clean(raw)
		if root == "/srv" {
			found := 0
			matches, _ := filepath.Glob("/srv/dev-disk-by-uuid-*/amz-bucket-vol*")
			sort.Strings(matches)
			for _, bucket := range matches {
				if info, err := os.Stat(bucket); err == nil && info.IsDir() {
					addRaid(bucket, mountForPath(bucket, mounts))
					found++
				}
			}
			if found == 0 {
				for _, m := range mounts {
					mp := filepath.Clean(m.Mountpoint)
					if !strings.HasPrefix(mp, "/srv/") || !strings.HasPrefix(m.Device, "/dev/md") {
						continue
					}
					// No bucket layout: expose each top-level directory of the
					// RAID filesystem as a root (normally one folder per share).
					entries, _ := os.ReadDir(mp)
					count := 0
					for _, entry := range entries {
						if !entry.IsDir() || isJunkEntry(entry.Name()) {
							continue
						}
						addRaid(filepath.Join(mp, entry.Name()), mp)
						count++
					}
					if count == 0 {
						addRaid(mp, mp)
						count++
					}
					found += count
				}
			}
			if found == 0 {
				addRaid(root, "/")
			}
			continue
		}
		add(fileRoot{Path: root, Label: filepath.Base(root)})
	}

	// Network shares already mounted by the system.
	for _, m := range mounts {
		proto, ok := networkFSTypes[strings.ToLower(m.FSType)]
		if !ok {
			continue
		}
		mp := filepath.Clean(m.Mountpoint)
		if mp == "/" || strings.HasPrefix(mp, "/srv/dev-disk") {
			continue
		}
		if _, err := os.Stat(mp); err != nil {
			continue
		}
		label := filepath.Base(mp)
		sublabel := m.Device
		if proto == "smb" {
			sublabel = "smb://" + strings.TrimPrefix(m.Device, "//")
			if parts := strings.Split(strings.TrimPrefix(m.Device, "//"), "/"); len(parts) > 1 {
				label = parts[len(parts)-1]
			}
		} else if proto == "nfs" || proto == "nfs4" {
			sublabel = proto + "://" + m.Device
			if i := strings.Index(m.Device, ":"); i >= 0 {
				rest := strings.Trim(m.Device[i+1:], "/")
				if rest != "" {
					label = filepath.Base(rest)
				}
			}
		}
		add(fileRoot{
			Path: mp, Label: label, Sublabel: sublabel, Proto: proto,
			Dev: m.Device, Network: true,
		})
	}

	// Mounted external media (USB/SD), read-only like the explorer.
	for _, m := range mounts {
		mp := filepath.Clean(m.Mountpoint)
		if mp == "/" || strings.HasPrefix(mp, "/srv/") {
			continue
		}
		if _, ok := networkFSTypes[strings.ToLower(m.FSType)]; ok {
			continue
		}
		external := false
		for _, prefix := range externalPrefixes {
			if strings.HasPrefix(mp+"/", prefix) {
				external = true
				break
			}
		}
		if !external {
			continue
		}
		if info, err := os.Stat(mp); err != nil || !info.IsDir() {
			continue
		}
		label := "USB · " + filepath.Base(mp)
		sub := m.FSType
		if u, err := sysinfo.StatFS(mp); err == nil && u.Total > 0 {
			sub = fmt.Sprintf("%s · %s", m.FSType, humanBytes(u.Total))
		}
		add(fileRoot{
			Path: mp, Label: label, Sublabel: sub,
			Dev: m.Device, External: true, ReadOnly: true,
		})
	}

	sort.SliceStable(roots, func(i, j int) bool {
		// Keep configured/RAID roots first, then network, then external.
		if roots[i].External != roots[j].External {
			return !roots[i].External
		}
		if roots[i].Network != roots[j].Network {
			return !roots[i].Network
		}
		return false
	})
	paths := make([]string, 0, len(roots))
	for _, r := range roots {
		paths = append(paths, r.Path)
	}
	return paths, roots
}

func mountForPath(path string, mounts []sysinfo.Mount) string {
	best := ""
	for _, m := range mounts {
		mp := filepath.Clean(m.Mountpoint)
		if mp == "/" || mp == "/proc" || mp == "/sys" || mp == "/dev" {
			continue
		}
		if path == mp || strings.HasPrefix(path, mp+string(filepath.Separator)) {
			if len(mp) > len(best) {
				best = mp
			}
		}
	}
	if best == "" {
		return "/"
	}
	return best
}

func humanBytes(total uint64) string {
	if total == 0 {
		return ""
	}
	const unit = 1024
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	value := float64(total)
	idx := 0
	for value >= unit && idx < len(units)-1 {
		value /= unit
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d B", total)
	}
	return fmt.Sprintf("%.1f %s", value, units[idx])
}
