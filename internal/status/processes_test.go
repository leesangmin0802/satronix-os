package status

import (
	"testing"
	"testing/fstest"
)

func TestProcessSampler(t *testing.T) {
	root := fstest.MapFS{
		"etc/passwd":       {Data: []byte("root:x:0:0:root:/root:/bin/bash\nsatronix-api:x:998:998::/:/usr/sbin/nologin\n")},
		"proc/stat":        {Data: []byte("cpu 1000 0 0 1000 0 0 0 0 0 0\n")},
		"proc/1/stat":      {Data: []byte("1 (systemd) S 0 1 1 0 -1 4194560 0 0 0 0 10 5 0 0 20 0 1 0 1 0 0\n")},
		"proc/1/status":    {Data: []byte("Name:\tsystemd\nState:\tS (sleeping)\nUid:\t0\t0\t0\t0\nVmRSS:\t   15000 kB\nThreads:\t1\n")},
		"proc/1/cmdline":   {Data: []byte("/sbin/init\x00")},
		"proc/100/stat":    {Data: []byte("100 (satronix-api) R 1 100 100 0 -1 4194304 0 0 0 0 100 20 0 0 20 0 4 0 10 0 0\n")},
		"proc/100/status":  {Data: []byte("Name:\tsatronix-api\nState:\tR (running)\nUid:\t998\t998\t998\t998\nVmRSS:\t   48000 kB\nThreads:\t4\n")},
		"proc/100/cmdline": {Data: []byte("/opt/satronix-os/current/satronix-api\x00-listen\x000.0.0.0:8080\x00")},
	}
	sampler := NewProcessSampler(root)
	first := sampler.Snapshot(ProcessQuery{SortBy: "memory"})
	if first.Total != 2 || first.Running != 1 || first.Sleeping != 1 {
		t.Fatalf("unexpected counts: %+v", first)
	}
	if len(first.Processes) != 2 || first.Processes[0].Name != "satronix-api" || first.Processes[0].User != "satronix-api" {
		t.Fatalf("unexpected process order: %+v", first.Processes)
	}
	if first.Processes[0].MemoryBytes != 48000*1024 {
		t.Fatalf("unexpected memory bytes: %d", first.Processes[0].MemoryBytes)
	}

	root["proc/stat"] = &fstest.MapFile{Data: []byte("cpu 1050 0 0 1050 0 0 0 0 0 0\n")}
	root["proc/100/stat"] = &fstest.MapFile{Data: []byte("100 (satronix-api) R 1 100 100 0 -1 4194304 0 0 0 0 120 25 0 0 20 0 4 0 10 0 0\n")}
	second := sampler.Snapshot(ProcessQuery{SortBy: "cpu", Query: "satronix"})
	if len(second.Processes) != 1 || second.Processes[0].CPUPercent != 25 {
		t.Fatalf("unexpected filtered CPU delta: %+v", second.Processes)
	}
}
