package smartadmin

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type Backend interface {
	Inventory(context.Context) (storage.Inventory, error)
	Probe(context.Context, storage.Drive, bool) Report
	Command(context.Context, storage.Drive, string) error
}

type Manager struct {
	mu        sync.Mutex
	backend   Backend
	reports   map[string]Report
	jobs      map[string]Job
	available bool
	revision  uint64
	queue     chan Job
	done      chan struct{}
}

func New(ctx context.Context, backend Backend) *Manager {
	m := &Manager{backend: backend, reports: map[string]Report{}, jobs: map[string]Job{}, queue: make(chan Job, 32), done: make(chan struct{})}
	go m.run(ctx)
	return m
}
func (m *Manager) Wait() { <-m.done }

func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := Snapshot{Available: m.available, Revision: m.revision, Reports: []Report{}, Jobs: []Job{}}
	for _, r := range m.reports {
		result.Reports = append(result.Reports, r)
	}
	for _, j := range m.jobs {
		result.Jobs = append(result.Jobs, j)
	}
	sort.Slice(result.Reports, func(i, j int) bool { return result.Reports[i].Disk.Device < result.Reports[j].Disk.Device })
	sort.Slice(result.Jobs, func(i, j int) bool { return result.Jobs[i].UpdatedAt.After(result.Jobs[j].UpdatedAt) })
	return result
}

func (m *Manager) Submit(ctx context.Context, request Request) (Job, error) {
	if err := request.Validate(); err != nil {
		return Job{}, err
	}
	inventory, err := m.backend.Inventory(ctx)
	if err != nil {
		return Job{}, storage.Failed("storage_unavailable")
	}
	drive, err := FindDisk(inventory, request.Disk)
	if err != nil {
		return Job{}, err
	}
	if request.Action != "refresh" && drive.ReadOnly {
		return Job{}, storage.Failed("disk_read_only")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current, ok := m.jobs[request.Disk.Device]; ok && !current.Terminal() {
		return Job{}, storage.Failed("smart_busy")
	}
	if request.Action != "refresh" {
		report, ok := m.reports[request.Disk.Device]
		if !ok || report.Disk != request.Disk {
			return Job{}, storage.Failed("smart_test_unavailable")
		}
		if err := TestAllowed(report, request.Action); err != nil {
			return Job{}, err
		}
	}
	job := Job{ID: uuid.NewString(), Request: request, State: "queued", UpdatedAt: time.Now().UTC()}
	select {
	case m.queue <- job:
		m.jobs[request.Disk.Device] = job
		m.revision++
		return job, nil
	default:
		return Job{}, storage.Failed("smart_busy")
	}
}

func (m *Manager) inventory(ctx context.Context) []storage.Drive {
	inventory, err := m.backend.Inventory(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.available = err == nil
	m.revision++
	if err != nil {
		return nil
	}
	current := map[string]Report{}
	for _, drive := range inventory.Drives {
		identity := drive.Identity()
		if existing, ok := m.reports[drive.Device]; ok && existing.Disk == identity {
			current[drive.Device] = existing
		} else {
			placeholder := NewReport(identity, Unknown)
			placeholder.CheckedAt = time.Time{}
			current[drive.Device] = placeholder
		}
	}
	m.reports = current
	for device, job := range m.jobs {
		report, ok := current[device]
		if job.Terminal() && (!ok || report.Disk != job.Request.Disk) {
			delete(m.jobs, device)
		}
	}
	return inventory.Drives
}

func (m *Manager) publish(report Report) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reports[report.Disk.Device] = report
	m.revision++
}

func (m *Manager) update(job *Job, state, code string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job.State = state
	job.Error = code
	job.UpdatedAt = time.Now().UTC()
	m.jobs[job.Request.Disk.Device] = *job
	m.revision++
}

func (m *Manager) runJob(ctx context.Context, job Job) {
	m.update(&job, "running", "")
	inventory, err := m.backend.Inventory(ctx)
	if err != nil {
		m.update(&job, "failed", "storage_unavailable")
		return
	}
	drive, err := FindDisk(inventory, job.Request.Disk)
	if err != nil {
		m.update(&job, "failed", storage.ErrorCode(err))
		return
	}
	// A manual refresh or self-test may wake this disk. Background scans use
	// standby-aware probes and never submit firmware tests.
	report := m.backend.Probe(ctx, drive, true)
	m.publish(report)
	if job.Request.Action == "refresh" {
		if report.State == Unavailable {
			m.update(&job, "failed", "smart_read_failed")
			return
		}
		m.update(&job, "complete", "")
		return
	}
	if err = TestAllowed(report, job.Request.Action); err == nil {
		err = m.backend.Command(ctx, drive, job.Request.Action)
	}
	if err != nil {
		m.update(&job, "failed", storage.ErrorCode(err))
		return
	}
	m.publish(m.backend.Probe(ctx, drive, true))
	m.update(&job, "complete", "")
}

// Process one disk at a time; queued administrative actions take priority
// between probes. Firmware self-tests proceed independently of this worker.
func (m *Manager) run(ctx context.Context) {
	defer close(m.done)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	pending := m.inventory(ctx)
	for ctx.Err() == nil {
		select {
		case job := <-m.queue:
			m.runJob(ctx, job)
			continue
		default:
		}
		if len(pending) > 0 {
			drive := pending[0]
			pending = pending[1:]
			m.publish(m.backend.Probe(ctx, drive, false))
			continue
		}
		select {
		case <-ctx.Done():
			return
		case job := <-m.queue:
			m.runJob(ctx, job)
		case <-ticker.C:
			pending = m.inventory(ctx)
		}
	}
}
