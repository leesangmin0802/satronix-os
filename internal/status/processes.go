package status

import (
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ProcessInfo struct {
	PID         int     `json:"pid"`
	Name        string  `json:"name"`
	User        string  `json:"user"`
	State       string  `json:"state"`
	Threads     int     `json:"threads"`
	MemoryBytes uint64  `json:"memoryBytes"`
	CPUPercent  float64 `json:"cpuPercent"`
	Command     string  `json:"command,omitempty"`
}

type ProcessSnapshot struct {
	Total      int           `json:"total"`
	Running    int           `json:"running"`
	Sleeping   int           `json:"sleeping"`
	Zombie     int           `json:"zombie"`
	Processes  []ProcessInfo `json:"processes"`
	ObservedAt time.Time     `json:"observedAt"`
}

type ProcessQuery struct {
	SortBy string
	Query  string
	Limit  int
}

type procSample struct {
	ticks uint64
}

type ProcessSampler struct {
	root        fs.FS
	now         func() time.Time
	mu          sync.Mutex
	lastTotal   uint64
	lastProcess map[int]procSample
}

func NewProcessSampler(root fs.FS) *ProcessSampler {
	return &ProcessSampler{
		root:        root,
		now:         time.Now,
		lastProcess: map[int]procSample{},
	}
}

func (s *ProcessSampler) read(name string) string {
	data, err := fs.ReadFile(s.root, name)
	if err != nil {
		return ""
	}
	return string(data)
}

func (s *ProcessSampler) Snapshot(q ProcessQuery) ProcessSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	if q.Limit <= 0 || q.Limit > 250 {
		q.Limit = 100
	}
	switch q.SortBy {
	case "cpu", "memory", "pid", "name":
	default:
		q.SortBy = "memory"
	}
	search := strings.ToLower(strings.TrimSpace(q.Query))

	users := parsePasswdUsers(s.read("etc/passwd"))
	totalCPUNow := uint64(0)
	if cpu := parseCPU(s.read("proc/stat")); cpu != nil {
		totalCPUNow = cpu.total
	}
	deltaTotal := uint64(0)
	if s.lastTotal > 0 && totalCPUNow > s.lastTotal {
		deltaTotal = totalCPUNow - s.lastTotal
	}

	entries, err := fs.ReadDir(s.root, "proc")
	if err != nil {
		return ProcessSnapshot{Processes: []ProcessInfo{}, ObservedAt: s.now().UTC()}
	}

	nextSamples := make(map[int]procSample, len(entries))
	all := make([]ProcessInfo, 0, len(entries))
	snap := ProcessSnapshot{ObservedAt: s.now().UTC()}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		statText := s.read("proc/" + entry.Name() + "/stat")
		if statText == "" {
			continue
		}
		parsed, ok := parseProcStat(statText)
		if !ok {
			continue
		}
		nextSamples[pid] = procSample{ticks: parsed.ticks}

		snap.Total++
		switch parsed.state {
		case "R":
			snap.Running++
		case "Z":
			snap.Zombie++
		default:
			snap.Sleeping++
		}

		var cpuPct float64
		if deltaTotal > 0 {
			if prev, exists := s.lastProcess[pid]; exists && parsed.ticks >= prev.ticks {
				// Scale across total host jiffies * 100 so percentages sum coherently with CPU usage.
				cpuPct = 100 * float64(parsed.ticks-prev.ticks) / float64(deltaTotal)
			}
		}

		statusText := s.read("proc/" + entry.Name() + "/status")
		uid, rssBytes, threads := parseProcStatus(statusText)
		if threads == 0 && parsed.threads > 0 {
			threads = parsed.threads
		}
		user := uid
		if name, ok := users[uid]; ok {
			user = name
		}
		cmd := cleanCmdline(s.read("proc/" + entry.Name() + "/cmdline"))
		procName := parsed.name
		if procName == "" {
			procName = entry.Name()
		}
		if search != "" {
			haystack := strings.ToLower(procName + " " + user + " " + strconv.Itoa(pid) + " " + cmd)
			if !strings.Contains(haystack, search) {
				continue
			}
		}
		all = append(all, ProcessInfo{
			PID:         pid,
			Name:        procName,
			User:        user,
			State:       parsed.state,
			Threads:     threads,
			MemoryBytes: rssBytes,
			CPUPercent:  cpuPct,
			Command:     cmd,
		})
	}

	s.lastTotal = totalCPUNow
	s.lastProcess = nextSamples

	sort.Slice(all, func(i, j int) bool {
		switch q.SortBy {
		case "cpu":
			if all[i].CPUPercent != all[j].CPUPercent {
				return all[i].CPUPercent > all[j].CPUPercent
			}
			return all[i].MemoryBytes > all[j].MemoryBytes
		case "pid":
			return all[i].PID < all[j].PID
		case "name":
			if all[i].Name != all[j].Name {
				return strings.ToLower(all[i].Name) < strings.ToLower(all[j].Name)
			}
			return all[i].PID < all[j].PID
		default:
			if all[i].MemoryBytes != all[j].MemoryBytes {
				return all[i].MemoryBytes > all[j].MemoryBytes
			}
			return all[i].CPUPercent > all[j].CPUPercent
		}
	})
	if len(all) > q.Limit {
		all = all[:q.Limit]
	}
	snap.Processes = all
	return snap
}

type parsedProcStat struct {
	name    string
	state   string
	ticks   uint64
	threads int
}

func parseProcStat(data string) (parsedProcStat, bool) {
	openIdx := strings.IndexByte(data, '(')
	closeIdx := strings.LastIndexByte(data, ')')
	if openIdx < 0 || closeIdx <= openIdx+1 || closeIdx+2 >= len(data) {
		return parsedProcStat{}, false
	}
	name := data[openIdx+1 : closeIdx]
	rest := strings.Fields(data[closeIdx+1:])
	// rest[0]=state, rest[11]=utime, rest[12]=stime, rest[17]=num_threads
	if len(rest) < 18 {
		return parsedProcStat{}, false
	}
	utime, err1 := strconv.ParseUint(rest[11], 10, 64)
	stime, err2 := strconv.ParseUint(rest[12], 10, 64)
	if err1 != nil || err2 != nil {
		return parsedProcStat{}, false
	}
	threads, _ := strconv.Atoi(rest[17])
	return parsedProcStat{
		name:    name,
		state:   rest[0],
		ticks:   utime + stime,
		threads: threads,
	}, true
}

func parseProcStatus(data string) (uid string, rssBytes uint64, threads int) {
	for _, line := range strings.Split(data, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(val)
		if len(fields) == 0 {
			continue
		}
		switch key {
		case "Uid":
			uid = fields[0]
		case "VmRSS":
			if kb, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				rssBytes = kb * 1024
			}
		case "Threads":
			threads, _ = strconv.Atoi(fields[0])
		}
	}
	if uid == "" {
		uid = "0"
	}
	return uid, rssBytes, threads
}

func parsePasswdUsers(data string) map[string]string {
	users := map[string]string{}
	for _, line := range strings.Split(data, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) >= 3 && parts[0] != "" && parts[2] != "" {
			users[parts[2]] = parts[0]
		}
	}
	return users
}

func cleanCmdline(data string) string {
	if data == "" {
		return ""
	}
	text := strings.TrimSpace(strings.ReplaceAll(data, "\x00", " "))
	if len(text) > 220 {
		return text[:217] + "..."
	}
	return text
}
