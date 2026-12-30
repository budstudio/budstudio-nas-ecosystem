package sysinfo

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// BlockDevice describes one physical or virtual disk exposed by Linux.
type BlockDevice struct {
	Name       string `json:"name"`
	Model      string `json:"model,omitempty"`
	Serial     string `json:"serial,omitempty"`
	Vendor     string `json:"vendor,omitempty"`
	SizeBytes  uint64 `json:"size_bytes"`
	Rotational bool   `json:"rotational"`
	Type       string `json:"type"`
}

var virtualPrefixes = []string{
	"loop", "ram", "zram", "dm-", "md", "sr", "fd", "nbd", "rbd", "zd", "vd",
}

// BlockDevices lists disks from /sys/block with model, size and type.
func BlockDevices() ([]BlockDevice, error) {
	return readBlockDevices("/sys/block")
}

func readBlockDevices(base string) ([]BlockDevice, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	out := make([]BlockDevice, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !isDiskName(name) {
			continue
		}
		devPath := filepath.Join(base, name)
		dev := BlockDevice{
			Name:       name,
			SizeBytes:  readUint(filepath.Join(devPath, "size")) * 512,
			Rotational: readString(filepath.Join(devPath, "queue", "rotational")) == "1",
		}
		dev.Model = firstNonEmpty(
			readString(filepath.Join(devPath, "device", "model")),
			readString(filepath.Join(devPath, "device", "name")),
		)
		dev.Serial = firstNonEmpty(
			readString(filepath.Join(devPath, "device", "serial")),
			readString(filepath.Join(devPath, "serial")),
		)
		dev.Vendor = readString(filepath.Join(devPath, "device", "vendor"))
		if dev.Rotational {
			dev.Type = "HDD"
		} else {
			dev.Type = "SSD"
		}
		out = append(out, dev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func isDiskName(name string) bool {
	for _, prefix := range virtualPrefixes {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return strings.HasPrefix(name, "sd") ||
		strings.HasPrefix(name, "hd") ||
		strings.HasPrefix(name, "xvd") ||
		strings.HasPrefix(name, "nvme") ||
		strings.HasPrefix(name, "mmcblk")
}

// BlockSizeBytes reads /sys/class/block/<name>/size for a disk or partition.
func BlockSizeBytes(name string) uint64 {
	if name == "" || strings.ContainsAny(name, "/\\") {
		return 0
	}
	return readUint(filepath.Join("/sys/class/block", name, "size")) * 512
}

func readString(path string) string {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func readUint(path string) uint64 {
	n, err := strconv.ParseUint(readString(path), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
