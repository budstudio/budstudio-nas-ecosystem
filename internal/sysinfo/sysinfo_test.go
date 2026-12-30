package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRates(t *testing.T) {
	prev := NetCounters{"eth0": {RXBytes: 1000, TXBytes: 2000}}
	cur := NetCounters{"eth0": {RXBytes: 3000, TXBytes: 2000}, "eth1": {RXBytes: 500}}
	got := Rates(prev, cur, 2)
	if len(got) != 2 {
		t.Fatalf("got %d rates", len(got))
	}
	if got[0].Name != "eth0" || got[0].RXBps != 1000 || got[0].TXBps != 0 {
		t.Fatalf("bad eth0 rate: %+v", got[0])
	}
	if got[1].Name != "eth1" || got[1].RXBps != 0 {
		t.Fatalf("new iface should start at zero: %+v", got[1])
	}
}

func TestRatesCounterReset(t *testing.T) {
	prev := NetCounters{"eth0": {RXBytes: 9000}}
	cur := NetCounters{"eth0": {RXBytes: 10}}
	got := Rates(prev, cur, 1)
	if got[0].RXBps != 0 {
		t.Fatalf("counter reset must clamp to zero: %+v", got[0])
	}
}

func TestUnescape(t *testing.T) {
	if got := unescape(`/srv/My\040Disk`); got != "/srv/My Disk" {
		t.Fatalf("got %q", got)
	}
}

func TestMDStatParse(t *testing.T) {
	dir := t.TempDir()
	// MDStat reads /proc/mdstat; test the parser through a helper instead.
	_ = dir
	data := `Personalities : [raid1] [raid6] [raid5] [raid4]
md0 : active raid1 sdb1[1] sda1[0]
      1953382464 blocks super 1.2 [2/2] [UU]

md1 : active raid5 sdd1[2] sdc1[1](F) sde1[0](S)
      3906764800 blocks super 1.2 level 5, 512k chunk, algorithm 2 [3/2] [U_U]
      [=>...................]  resync = 8.0% (156268544/1953382464) finish=300.0min speed=70000K/sec

unused devices: <none>
`
	arrs := parseMDStat(data)
	if len(arrs) != 2 {
		t.Fatalf("got %d arrays", len(arrs))
	}
	if arrs[0].Name != "md0" || arrs[0].Level != "raid1" || len(arrs[0].Members) != 2 {
		t.Fatalf("bad md0: %+v", arrs[0])
	}
	if arrs[1].Progress == nil || arrs[1].Progress.Pct != 8.0 || arrs[1].Progress.Kind != "resync" {
		t.Fatalf("bad progress: %+v", arrs[1])
	}
	if arrs[0].Expected != 2 || arrs[0].Active != 2 || arrs[0].SizeBytes != 1953382464*1024 {
		t.Fatalf("bad md0 capacity: %+v", arrs[0])
	}
	if arrs[1].Expected != 3 || arrs[1].Active != 2 || arrs[1].SizeBytes != 3906764800*1024 {
		t.Fatalf("bad md1 capacity: %+v", arrs[1])
	}
	if len(arrs[1].MemberDetails) != 3 {
		t.Fatalf("bad member details: %+v", arrs[1].MemberDetails)
	}
	if arrs[1].MemberDetails[1].State != "faulty" || arrs[1].MemberDetails[1].Slot != 1 {
		t.Fatalf("bad faulty member: %+v", arrs[1].MemberDetails[1])
	}
	if arrs[1].MemberDetails[2].State != "spare" || arrs[1].MemberDetails[0].State != "active" {
		t.Fatalf("bad active/spare state: %+v", arrs[1].MemberDetails)
	}
}

func TestStatFSCurrent(t *testing.T) {
	u, err := StatFS("/")
	if err != nil {
		t.Skip("statfs unavailable:", err)
	}
	if u.Total == 0 || u.UsedPct < 0 || u.UsedPct > 100 {
		t.Fatalf("bad usage: %+v", u)
	}
}

func TestMountsNoEscape(t *testing.T) {
	// Just ensure parsing does not fail on the host.
	if _, err := Mounts(); err != nil {
		t.Skip("no /proc/mounts:", err)
	}
}

func TestReadDiskStatsCurrent(t *testing.T) {
	if _, err := ReadDiskStats(); err != nil {
		t.Skip("no /proc/diskstats:", err)
	}
}

func TestUname(t *testing.T) {
	host, _, _ := Uname()
	if host == "" {
		t.Log("uname unavailable on this platform")
	}
}

func TestMain(m *testing.M) {
	_ = os.Setenv("TZ", "UTC")
	os.Exit(m.Run())
}

var _ = filepath.Join
