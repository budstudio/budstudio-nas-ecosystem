package nasmods

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

// removableVolume is one filesystem (a partition or the whole disk) found on
// a removable device.
type removableVolume struct {
	Name       string         `json:"name"`
	Device     string         `json:"device"`
	SizeBytes  uint64         `json:"size_bytes"`
	FSType     string         `json:"fstype,omitempty"`
	Label      string         `json:"label,omitempty"`
	UUID       string         `json:"uuid,omitempty"`
	Mountpoint string         `json:"mountpoint,omitempty"`
	Mounted    bool           `json:"mounted"`
	Usage      *sysinfo.Usage `json:"usage,omitempty"`
}

// removableDevice is one removable disk (USB stick, SD card, external drive).
type removableDevice struct {
	Name       string            `json:"name"`
	Device     string            `json:"device"`
	Model      string            `json:"model,omitempty"`
	Vendor     string            `json:"vendor,omitempty"`
	Serial     string            `json:"serial,omitempty"`
	SizeBytes  uint64            `json:"size_bytes"`
	Mounted    bool              `json:"mounted"`
	Mountpoint string            `json:"mountpoint,omitempty"`
	FSType     string            `json:"fstype,omitempty"`
	Label      string            `json:"label,omitempty"`
	Usage      *sysinfo.Usage    `json:"usage,omitempty"`
	Volumes    []removableVolume `json:"volumes"`
}

type lsblkNode struct {
	Name       string      `json:"name"`
	Size       uint64      `json:"size"`
	Type       string      `json:"type"`
	FSType     string      `json:"fstype"`
	Label      string      `json:"label"`
	UUID       string      `json:"uuid"`
	Mountpoint string      `json:"mountpoint"`
	RM         bool        `json:"rm"`
	Hotplug    bool        `json:"hotplug"`
	Model      string      `json:"model"`
	Vendor     string      `json:"vendor"`
	Serial     string      `json:"serial"`
	Children   []lsblkNode `json:"children"`
}

type lsblkOutput struct {
	BlockDevices []lsblkNode `json:"blockdevices"`
}

var lsblkArgs = []string{
	"-J", "-b",
	"-o", "NAME,SIZE,TYPE,FSTYPE,LABEL,UUID,MOUNTPOINT,RM,HOTPLUG,MODEL,VENDOR,SERIAL",
}

// runLsblk returns the raw JSON output of lsblk.
func runLsblk() ([]byte, error) {
	out, err := exec.Command("lsblk", lsblkArgs...).Output()
	if err != nil {
		return nil, fmt.Errorf("lsblk: %w", err)
	}
	return out, nil
}

// buildRemovableDevices turns lsblk JSON into removable disks with filesystem
// usage. statFS is injected so tests do not need real mount points.
func buildRemovableDevices(
	raw []byte,
	statFS func(string) (sysinfo.Usage, error),
) ([]removableDevice, error) {
	var parsed lsblkOutput
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse lsblk: %w", err)
	}
	devices := make([]removableDevice, 0)
	for _, node := range parsed.BlockDevices {
		if !isRemovableDisk(node) {
			continue
		}
		dev := removableDevice{
			Name: node.Name, Device: "/dev/" + node.Name,
			Model: strings.TrimSpace(node.Model), Vendor: strings.TrimSpace(node.Vendor),
			Serial: strings.TrimSpace(node.Serial), SizeBytes: node.Size,
			Volumes: make([]removableVolume, 0),
		}
		children := node.Children
		if len(children) == 0 {
			children = []lsblkNode{node}
		}
		for _, child := range children {
			if child.Type == "rom" || child.Type == "raid" {
				continue
			}
			vol := removableVolume{
				Name: child.Name, Device: "/dev/" + child.Name,
				SizeBytes: child.Size, FSType: child.FSType,
				Label: child.Label, UUID: child.UUID,
				Mountpoint: child.Mountpoint,
				Mounted:    child.Mountpoint != "",
			}
			if vol.SizeBytes == 0 {
				vol.SizeBytes = node.Size
			}
			if vol.Mounted && statFS != nil {
				if usage, err := statFS(vol.Mountpoint); err == nil && usage.Total > 0 {
					vol.Usage = &usage
				}
			}
			dev.Volumes = append(dev.Volumes, vol)
			if vol.Mounted && !dev.Mounted {
				dev.Mounted = true
				dev.Mountpoint = vol.Mountpoint
				dev.FSType = vol.FSType
				dev.Label = vol.Label
				dev.Usage = vol.Usage
			}
		}
		if dev.FSType == "" && len(dev.Volumes) > 0 {
			dev.FSType = dev.Volumes[0].FSType
			dev.Label = dev.Volumes[0].Label
		}
		sort.SliceStable(dev.Volumes, func(i, j int) bool {
			return dev.Volumes[i].Name < dev.Volumes[j].Name
		})
		devices = append(devices, dev)
	}
	sort.SliceStable(devices, func(i, j int) bool {
		return devices[i].Name < devices[j].Name
	})
	return devices, nil
}

func isRemovableDisk(node lsblkNode) bool {
	if node.Type != "disk" {
		return false
	}
	if node.Name == "" || strings.ContainsAny(node.Name, "/\\") {
		return false
	}
	return node.RM || node.Hotplug
}

func listRemovableDevices() ([]removableDevice, error) {
	raw, err := runLsblk()
	if err != nil {
		return nil, err
	}
	return buildRemovableDevices(raw, sysinfo.StatFS)
}

// normalizeDeviceName accepts "/dev/sdb" or "sdb" and returns the kernel name.
func normalizeDeviceName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.TrimPrefix(name, "/dev/")
	if name == "" || len(name) > 32 {
		return ""
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return name
}

var errDeviceBusy = errors.New("device is busy")

// ejectRemovableDevice unmounts every mount point of the device, flushes its
// buffers and removes it from the kernel so it can be unplugged safely.
func ejectRemovableDevice(dev removableDevice) error {
	for _, vol := range dev.Volumes {
		if !vol.Mounted || vol.Mountpoint == "" || vol.Mountpoint == "/" {
			continue
		}
		if err := syscall.Unmount(vol.Mountpoint, 0); err != nil {
			if errors.Is(err, syscall.EBUSY) {
				return fmt.Errorf("unmount %s: %w", vol.Mountpoint, errDeviceBusy)
			}
			if !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOENT) {
				return fmt.Errorf("unmount %s: %w", vol.Mountpoint, err)
			}
		}
	}
	syscall.Sync()
	if out, err := exec.Command("blockdev", "--flushbufs", dev.Device).CombinedOutput(); err != nil {
		return fmt.Errorf("flush %s: %w (%s)", dev.Device, err, strings.TrimSpace(string(out)))
	}
	deletePath := filepath.Join("/sys/block", dev.Name, "device", "delete")
	if err := os.WriteFile(deletePath, []byte("1"), 0o200); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if out, cmdErr := exec.Command("eject", dev.Device).CombinedOutput(); cmdErr != nil {
				return fmt.Errorf("eject %s: %w (%s)", dev.Device, cmdErr, strings.TrimSpace(string(out)))
			}
			return nil
		}
		return fmt.Errorf("eject %s: %w", dev.Device, err)
	}
	return nil
}

func (f *filesModule) handleRemovable(w http.ResponseWriter, r *http.Request) {
	devices, err := f.listRemovable()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not list removable devices")
		return
	}
	if devices == nil {
		devices = []removableDevice{}
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"devices": devices})
}

func (f *filesModule) handleEject(w http.ResponseWriter, r *http.Request) {
	id := modulekit.IdentityFrom(r)
	var req struct {
		Device string `json:"device"`
	}
	if err := modulekit.DecodeBody(w, r, 4<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body")
		return
	}
	name := normalizeDeviceName(req.Device)
	if name == "" {
		modulekit.Fail(w, http.StatusBadRequest, "invalid device")
		return
	}
	devices, err := f.listRemovable()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not list removable devices")
		return
	}
	var target *removableDevice
	for i := range devices {
		if devices[i].Name == name {
			target = &devices[i]
			break
		}
	}
	if target == nil {
		modulekit.Fail(w, http.StatusNotFound, "removable device not found")
		return
	}
	if err := f.eject(*target); err != nil {
		if errors.Is(err, errDeviceBusy) {
			modulekit.Fail(w, http.StatusConflict, "device is in use")
			return
		}
		f.log.Warn("files: eject failed", "device", target.Device, "err", err)
		modulekit.Fail(w, http.StatusInternalServerError, "could not eject device")
		return
	}
	f.log.Info("files: device ejected", "user", id.User, "device", target.Device)
	modulekit.PublishActivity(f.bus, id.User, "files", "eject", target.Device, "web", modulekit.ClientIP(r), target.Model)
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "device": target.Device})
}
