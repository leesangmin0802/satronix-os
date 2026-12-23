package status

import (
	"testing"
	"testing/fstest"
	"time"
)

func TestSampler(t *testing.T) {
	root := fstest.MapFS{
		"etc/os-release": {Data: []byte("NAME=Debian\nPRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\n")},
		"proc/uptime":    {Data: []byte("123.75 10.0\n")},
		"proc/stat":      {Data: []byte("cpu 100 0 50 850 0 0 0 0 0 0\n")},
		"proc/meminfo":   {Data: []byte("MemTotal: 4096000 kB\nMemFree: 2048000 kB\nMemAvailable: 3072000 kB\nBuffers: 128000 kB\nCached: 800000 kB\nSReclaimable: 96000 kB\nSwapTotal: 512000 kB\nSwapFree: 500000 kB\n")},
		"proc/net/dev":   {Data: []byte("eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\nlo: 999 0 0 0 0 0 0 0 999 0 0 0 0 0 0 0\n")},
	}
	sampler := NewSampler(root)
	now := time.Unix(100, 0)
	sampler.now = func() time.Time { return now }
	first := sampler.Snapshot()
	if first.OperatingSystem != "Debian GNU/Linux 13 (trixie)" || first.UptimeSeconds == nil || *first.UptimeSeconds != 123 {
		t.Fatalf("unexpected system information: %+v", first)
	}
	if first.Memory == nil || first.Memory.TotalBytes != 4096000*1024 || first.Memory.UsedBytes != 1024000*1024 {
		t.Fatalf("unexpected memory: %+v", first.Memory)
	}
	if first.CPU.UsagePercent != nil || first.Network == nil || first.Network.ReceiveBytesPerSecond != nil {
		t.Fatal("the first sample must not report a rate")
	}

	now = now.Add(2 * time.Second)
	root["proc/stat"] = &fstest.MapFile{Data: []byte("cpu 120 0 60 920 0 0 0 0 0 0\n")}
	root["proc/net/dev"] = &fstest.MapFile{Data: []byte("eth0: 3000 0 0 0 0 0 0 0 2600 0 0 0 0 0 0 0\n")}
	second := sampler.Snapshot()
	if second.CPU.UsagePercent == nil || *second.CPU.UsagePercent != 30 {
		t.Fatalf("unexpected CPU delta: %+v", second.CPU)
	}
	if second.Network == nil || second.Network.ReceiveBytesPerSecond == nil || second.Network.TransmitBytesPerSecond == nil || *second.Network.ReceiveBytesPerSecond != 1000 || *second.Network.TransmitBytesPerSecond != 300 {
		t.Fatalf("unexpected network delta: %+v", second.Network)
	}

	// Counter resets must not produce negative rates or a huge unsigned delta.
	now = now.Add(time.Second)
	root["proc/stat"] = &fstest.MapFile{Data: []byte("cpu 1 0 1 1\n")}
	root["proc/net/dev"] = &fstest.MapFile{Data: []byte("eth0: 1 0 0 0 0 0 0 0 1 0 0 0 0 0 0 0\n")}
	reset := sampler.Snapshot()
	if reset.CPU.UsagePercent != nil || reset.Network.ReceiveBytesPerSecond != nil {
		t.Fatal("counter resets must not produce a rate")
	}
}

func TestMissingSystemFiles(t *testing.T) {
	result := NewSampler(fstest.MapFS{}).Snapshot()
	if result.OperatingSystem != "" || result.UptimeSeconds != nil || result.Memory != nil || result.Network != nil || result.CPU.UsagePercent != nil {
		t.Fatalf("missing data must remain unknown: %+v", result)
	}
}

func TestSystemDetails(t *testing.T) {
	root := fstest.MapFS{
		"proc/cpuinfo": {Data: []byte("model name : Test CPU\ncpu MHz : 2400.0\n")},
		"sys/devices/system/cpu/cpu0/topology/core_id": {Data: []byte("0\n")},
		"sys/devices/system/cpu/cpu1/topology/core_id": {Data: []byte("1\n")},
		"etc/timezone":               {Data: []byte("Etc/UTC\n")},
		"etc/systemd/timesyncd.conf": {Data: []byte("[Time]\nNTP=ntp.example.test\n")},
		"etc/resolv.conf":            {Data: []byte("nameserver 192.168.64.1\n")},
		"proc/net/route":             {Data: []byte("eth0 00000000 0140A8C0 0003\n")},
	}
	details := NewSampler(root).Snapshot().Details
	if details.Hardware.CPUModel != "Test CPU" || details.Hardware.CPUClockMHz == nil || *details.Hardware.CPUClockMHz != 2400 || details.Hardware.PhysicalCores == nil || *details.Hardware.PhysicalCores != 2 {
		t.Fatalf("unexpected hardware: %+v", details.Hardware)
	}
	if details.Time.Timezone != "Etc/UTC" || len(details.Time.NTPServers) != 1 || details.Time.NTPServers[0] != "ntp.example.test" {
		t.Fatalf("unexpected time settings: %+v", details.Time)
	}
	if details.Network.DefaultGateway != "192.168.64.1" || len(details.Network.DNSServers) != 1 || details.Network.DNSServers[0] != "192.168.64.1" {
		t.Fatalf("unexpected network settings: %+v", details.Network)
	}
}
