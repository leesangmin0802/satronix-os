// Package status reads system information without running privileged commands.
package status

import (
	"io/fs"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Snapshot struct {
	Hostname        string        `json:"hostname"`
	OperatingSystem string        `json:"operatingSystem"`
	Architecture    string        `json:"architecture"`
	UptimeSeconds   *uint64       `json:"uptimeSeconds"`
	IPAddresses     []string      `json:"ipAddresses"`
	CPU             CPU           `json:"cpu"`
	LoadAverage     *LoadAverage  `json:"loadAverage,omitempty"`
	Memory          *Memory       `json:"memory"`
	Network         *Network      `json:"network"`
	DiskIO          *DiskIO       `json:"diskIO,omitempty"`
	Details         SystemDetails `json:"details"`
}

type LoadAverage struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

type DiskIO struct {
	ReadBytesPerSecond  *float64 `json:"readBytesPerSecond"`
	WriteBytesPerSecond *float64 `json:"writeBytesPerSecond"`
}

type CPU struct {
	Cores        int      `json:"cores"`
	UsagePercent *float64 `json:"usagePercent"`
}

type Memory struct {
	TotalBytes     uint64  `json:"totalBytes"`
	UsedBytes      uint64  `json:"usedBytes"`
	AvailableBytes *uint64 `json:"availableBytes,omitempty"`
	CachedBytes    *uint64 `json:"cachedBytes,omitempty"`
	FreeBytes      *uint64 `json:"freeBytes,omitempty"`
	SwapTotalBytes *uint64 `json:"swapTotalBytes,omitempty"`
	SwapUsedBytes  *uint64 `json:"swapUsedBytes,omitempty"`
}

type Network struct {
	ReceiveBytesPerSecond  *float64 `json:"receiveBytesPerSecond"`
	TransmitBytesPerSecond *float64 `json:"transmitBytesPerSecond"`
}

type cpuCounters struct {
	total uint64
	idle  uint64
}

type networkCounters struct {
	received    uint64
	transmitted uint64
}

type diskIOCounters struct {
	readBytes  uint64
	writeBytes uint64
}

// Sampler retains the previous counters to calculate usage and rates. All
// samples are collected under one lock so simultaneous requests stay consistent.
type Sampler struct {
	root       fs.FS
	now        func() time.Time
	mu         sync.Mutex
	lastCPU    *cpuCounters
	lastNet    *networkCounters
	lastNetAt  time.Time
	lastDisk   *diskIOCounters
	lastDiskAt time.Time
}

func NewSampler(root fs.FS) *Sampler {
	return &Sampler{root: root, now: time.Now}
}

func (s *Sampler) read(name string) string {
	data, err := fs.ReadFile(s.root, name)
	if err != nil {
		return ""
	}
	return string(data)
}

func (s *Sampler) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	hostname, _ := os.Hostname()
	details := s.details()
	return Snapshot{
		Hostname:        hostname,
		OperatingSystem: osName(s.read("etc/os-release")),
		Architecture:    runtime.GOARCH,
		UptimeSeconds:   parseUptime(s.read("proc/uptime")),
		IPAddresses:     ipAddresses(details.Network.Interfaces),
		CPU:             s.cpu(),
		LoadAverage:     parseLoadAverage(s.read("proc/loadavg")),
		Memory:          parseMemory(s.read("proc/meminfo")),
		Network:         s.network(),
		DiskIO:          s.diskIO(),
		Details:         details,
	}
}

func osName(data string) string {
	for _, line := range strings.Split(data, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key != "PRETTY_NAME" {
			continue
		}
		if decoded, err := strconv.Unquote(value); err == nil {
			return decoded
		}
		return strings.Trim(value, `"'`)
	}
	return ""
}

func parseUptime(data string) *uint64 {
	fields := strings.Fields(data)
	if len(fields) == 0 {
		return nil
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 || seconds >= 1<<64 {
		return nil
	}
	uptime := uint64(seconds)
	return &uptime
}

func parseMemory(data string) *Memory {
	values := make(map[string]uint64, 8)
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[2] != "kB" {
			continue
		}
		switch fields[0] {
		case "MemTotal:", "MemAvailable:", "MemFree:", "Buffers:", "Cached:", "SReclaimable:", "SwapTotal:", "SwapFree:":
			value, err := strconv.ParseUint(fields[1], 10, 64)
			if err == nil && value <= (1<<64-1)/1024 {
				values[fields[0]] = value * 1024
			}
		}
	}
	total, hasTotal := values["MemTotal:"]
	available, hasAvailable := values["MemAvailable:"]
	if !hasTotal || !hasAvailable || total == 0 || available > total {
		return nil
	}
	mem := &Memory{
		TotalBytes:     total,
		UsedBytes:      total - available,
		AvailableBytes: uint64Ptr(available),
	}
	if free, ok := values["MemFree:"]; ok {
		mem.FreeBytes = uint64Ptr(free)
	}
	if buf, hasBuf := values["Buffers:"]; hasBuf {
		cached := buf + values["Cached:"] + values["SReclaimable:"]
		mem.CachedBytes = uint64Ptr(cached)
	} else if c, hasC := values["Cached:"]; hasC {
		cached := c + values["SReclaimable:"]
		mem.CachedBytes = uint64Ptr(cached)
	}
	if swapTotal, hasSwap := values["SwapTotal:"]; hasSwap {
		mem.SwapTotalBytes = uint64Ptr(swapTotal)
		if swapFree, hasFree := values["SwapFree:"]; hasFree && swapFree <= swapTotal {
			mem.SwapUsedBytes = uint64Ptr(swapTotal - swapFree)
		}
	}
	return mem
}

func uint64Ptr(v uint64) *uint64 { return &v }

func parseCPU(data string) *cpuCounters {
	line, _, _ := strings.Cut(data, "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return nil
	}
	var counters cpuCounters
	// The eight host counters exclude guest and guest_nice, already counted in user and nice.
	for i, field := range fields[1:min(len(fields), 9)] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return nil
		}
		counters.total += value
		if i == 3 || i == 4 {
			counters.idle += value
		}
	}
	return &counters
}

func (s *Sampler) cpu() CPU {
	result := CPU{Cores: runtime.NumCPU()}
	current := parseCPU(s.read("proc/stat"))
	previous := s.lastCPU
	s.lastCPU = current
	if current != nil && previous != nil && current.total > previous.total && current.idle >= previous.idle {
		total := current.total - previous.total
		idle := current.idle - previous.idle
		if idle <= total {
			usage := 100 * float64(total-idle) / float64(total)
			result.UsagePercent = &usage
		}
	}
	return result
}

func parseNetwork(data string) *networkCounters {
	var counters networkCounters
	found := false
	for _, line := range strings.Split(data, "\n") {
		name, row, ok := strings.Cut(line, ":")
		fields := strings.Fields(row)
		if !ok || strings.TrimSpace(name) == "lo" || len(fields) < 16 {
			continue
		}
		received, rxErr := strconv.ParseUint(fields[0], 10, 64)
		transmitted, txErr := strconv.ParseUint(fields[8], 10, 64)
		if rxErr != nil || txErr != nil {
			continue
		}
		counters.received += received
		counters.transmitted += transmitted
		found = true
	}
	if !found {
		return nil
	}
	return &counters
}

func (s *Sampler) network() *Network {
	current := parseNetwork(s.read("proc/net/dev"))
	previous := s.lastNet
	now := s.now()
	elapsed := now.Sub(s.lastNetAt).Seconds()
	s.lastNet = current
	s.lastNetAt = now
	if current == nil {
		return nil
	}
	result := &Network{}
	if previous != nil && elapsed > 0 && current.received >= previous.received && current.transmitted >= previous.transmitted {
		received := float64(current.received-previous.received) / elapsed
		transmitted := float64(current.transmitted-previous.transmitted) / elapsed
		result.ReceiveBytesPerSecond = &received
		result.TransmitBytesPerSecond = &transmitted
	}
	return result
}

func parseLoadAverage(data string) *LoadAverage {
	fields := strings.Fields(data)
	if len(fields) < 3 {
		return nil
	}
	one, err1 := strconv.ParseFloat(fields[0], 64)
	five, err2 := strconv.ParseFloat(fields[1], 64)
	fifteen, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil ||
		math.IsNaN(one) || math.IsInf(one, 0) || one < 0 ||
		math.IsNaN(five) || math.IsInf(five, 0) || five < 0 ||
		math.IsNaN(fifteen) || math.IsInf(fifteen, 0) || fifteen < 0 {
		return nil
	}
	return &LoadAverage{One: one, Five: five, Fifteen: fifteen}
}

func isWholeDiskName(name string) bool {
	if name == "" {
		return false
	}
	for _, skip := range []string{"loop", "ram", "sr", "fd", "dm-", "md", "zram"} {
		if strings.HasPrefix(name, skip) {
			return false
		}
	}
	if strings.HasPrefix(name, "nvme") || strings.HasPrefix(name, "mmcblk") {
		return !strings.Contains(name, "p") || (strings.HasPrefix(name, "nvme") && strings.Count(name, "p") == 0)
	}
	// Classic sd*/vd*/xvd*/hd*: whole disk ends with a letter, partitions end with digits.
	last := name[len(name)-1]
	return last < '0' || last > '9'
}

func parseDiskStats(data string) *diskIOCounters {
	var counters diskIOCounters
	found := false
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		if !isWholeDiskName(fields[2]) {
			continue
		}
		readSectors, err1 := strconv.ParseUint(fields[5], 10, 64)
		writeSectors, err2 := strconv.ParseUint(fields[9], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		counters.readBytes += readSectors * 512
		counters.writeBytes += writeSectors * 512
		found = true
	}
	if !found {
		return nil
	}
	return &counters
}

func (s *Sampler) diskIO() *DiskIO {
	current := parseDiskStats(s.read("proc/diskstats"))
	previous := s.lastDisk
	now := s.now()
	elapsed := now.Sub(s.lastDiskAt).Seconds()
	s.lastDisk = current
	s.lastDiskAt = now
	if current == nil {
		return nil
	}
	result := &DiskIO{}
	if previous != nil && elapsed > 0 && current.readBytes >= previous.readBytes && current.writeBytes >= previous.writeBytes {
		readRate := float64(current.readBytes-previous.readBytes) / elapsed
		writeRate := float64(current.writeBytes-previous.writeBytes) / elapsed
		result.ReadBytesPerSecond = &readRate
		result.WriteBytesPerSecond = &writeRate
	}
	return result
}

func ipAddresses(interfaces []LANInterface) []string {
	addresses := make([]string, 0)
	seen := make(map[string]bool)
	for _, iface := range interfaces {
		if !iface.Up {
			continue
		}
		for _, addr := range iface.Addresses {
			if !seen[addr.Address] {
				seen[addr.Address] = true
				addresses = append(addresses, addr.Address)
			}
		}
	}
	sort.Strings(addresses)
	return addresses
}
