package nasmods

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/budstudio/nas-ecosystem/internal/sysinfo"
)

func TestBuildRemovableDevices(t *testing.T) {
	raw := []byte(`{
		"blockdevices": [
			{"name":"sda","size":12000000000,"type":"disk","rm":false,"hotplug":false,"model":"VBOX HARDDISK",
			 "children":[{"name":"sda1","size":9000000000,"type":"part","mountpoint":"/","fstype":"ext4"}]},
			{"name":"sr0","size":1000000000,"type":"rom","rm":true,"hotplug":false,"model":"CD-ROM"},
			{"name":"sdb","size":16000000,"type":"disk","rm":true,"hotplug":false,"model":"USB_PenDrive","vendor":"FakeUSB",
			 "children":[{"name":"sdb1","size":15000000,"type":"part","fstype":"vfat","label":"PENDRIVE","mountpoint":"/media/pendrive"}]},
			{"name":"sdc","size":270000000,"type":"disk","rm":true,"hotplug":true,"model":"CardReader"}
		]
	}`)
	var statPaths []string
	statFS := func(path string) (sysinfo.Usage, error) {
		statPaths = append(statPaths, path)
		return sysinfo.Usage{Total: 15000000, Free: 5000000, Avail: 5000000, Used: 10000000, UsedPct: 66.6}, nil
	}
	devices, err := buildRemovableDevices(raw, statFS)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 2 {
		t.Fatalf("expected 2 removable disks, got %+v", devices)
	}
	usb := devices[0]
	if usb.Name != "sdb" || usb.Model != "USB_PenDrive" || usb.Vendor != "FakeUSB" || !usb.Mounted {
		t.Fatalf("bad usb device: %+v", usb)
	}
	if usb.Mountpoint != "/media/pendrive" || usb.Label != "PENDRIVE" || usb.FSType != "vfat" {
		t.Fatalf("bad usb volume info: %+v", usb)
	}
	if usb.Usage == nil || usb.Usage.Used != 10000000 || len(usb.Volumes) != 1 || !usb.Volumes[0].Mounted {
		t.Fatalf("missing usage: %+v", usb)
	}
	card := devices[1]
	if card.Name != "sdc" || card.Mounted || len(card.Volumes) != 1 || card.Volumes[0].Mounted || card.Volumes[0].Usage != nil {
		t.Fatalf("bad unmounted device: %+v", card)
	}
	if len(statPaths) != 1 || statPaths[0] != "/media/pendrive" {
		t.Fatalf("unexpected stat calls: %v", statPaths)
	}
}

func TestNormalizeDeviceName(t *testing.T) {
	for input, want := range map[string]string{
		"/dev/sdb":   "sdb",
		"sdb1":       "sdb1",
		" /dev/sdc ": "sdc",
		"":           "",
		"../sdb":     "",
		"sd/b":       "",
		"/dev/":      "",
	} {
		if got := normalizeDeviceName(input); got != want {
			t.Fatalf("normalizeDeviceName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFilesRemovableListAndEject(t *testing.T) {
	o, root := testOptions(t)
	share := root + "/share"
	writeConfig(t, o, "files.json", `{"roots":["`+share+`"]}`)
	mod, err := newFiles(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close() })
	fake := []removableDevice{{
		Name: "sdb", Device: "/dev/sdb", Model: "USB_PenDrive", SizeBytes: 16 << 20,
		Volumes: []removableVolume{{Name: "sdb", Device: "/dev/sdb", Mounted: false}},
	}}
	mod.listRemovable = func() ([]removableDevice, error) { return fake, nil }
	var ejected string
	mod.eject = func(d removableDevice) error {
		ejected = d.Device
		return nil
	}
	ts := httptest.NewServer(mod.Handler())
	t.Cleanup(ts.Close)

	user := caller{"bob", "files:read,files:write"}
	resp, out := request(t, ts.URL+"/removable", http.MethodGet, user, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list removable: %d %v", resp.StatusCode, out)
	}
	list, _ := out["devices"].([]any)
	if len(list) != 1 {
		t.Fatalf("expected one device: %v", out)
	}

	// Arbitrary devices and traversal names are rejected before eject runs.
	for _, body := range []map[string]any{
		{"device": "/dev/sda"},
		{"device": "../sdb"},
		{"device": "/etc/passwd"},
		{"device": ""},
	} {
		if resp, _ := request(t, ts.URL+"/removable/eject", http.MethodPost, user, body); resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
			t.Fatalf("bad eject input %v accepted: %d", body, resp.StatusCode)
		}
	}
	if ejected != "" {
		t.Fatalf("eject ran for invalid input: %q", ejected)
	}

	if resp, out := request(t, ts.URL+"/removable/eject", http.MethodPost, user, map[string]any{"device": "/dev/sdb"}); resp.StatusCode != http.StatusOK || out["ok"] != true {
		t.Fatalf("eject failed: %d %v", resp.StatusCode, out)
	}
	if ejected != "/dev/sdb" {
		t.Fatalf("eject called with %q", ejected)
	}

	mod.eject = func(removableDevice) error { return errDeviceBusy }
	if resp, _ := request(t, ts.URL+"/removable/eject", http.MethodPost, user, map[string]any{"device": "sdb"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("busy eject should be 409, got %d", resp.StatusCode)
	}
	mod.eject = func(removableDevice) error { return errors.New("boom") }
	if resp, _ := request(t, ts.URL+"/removable/eject", http.MethodPost, user, map[string]any{"device": "sdb"}); resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("failed eject should be 500, got %d", resp.StatusCode)
	}
}
