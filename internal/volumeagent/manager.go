// Package volumeagent implements the restricted storage worker.
package volumeagent

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type Backend interface {
	Check(context.Context, storage.CreateVolumeRequest) error
	Format(context.Context, storage.Job, func() error) error
	Mount(context.Context, storage.Job) error
	Formatted(context.Context, storage.Job) bool
}

type raidBackend interface {
	CheckRaid(context.Context, storage.RaidRequest) error
	CheckRepair(context.Context, storage.Job, storage.RaidRepairRequest) error
	Repair(context.Context, storage.Job, storage.RaidRepairRequest, func(float64) error) error
}

type diskActionBackend interface {
	WipeDisk(context.Context, storage.WipeDiskRequest) error
	ScrubVolume(context.Context, string, bool) (storage.VolumeScrubResult, error)
}

type Manager struct {
	mu      sync.Mutex
	jobs    map[string]storage.Job
	dir     string
	backend Backend
	queue   chan storage.Job
	done    chan struct{}
}

func NewManager(ctx context.Context, stateDir string, backend Backend) (*Manager, error) {
	dir := filepath.Join(stateDir, "jobs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("job directory must be private")
	}
	m := &Manager{jobs: make(map[string]storage.Job), dir: dir, backend: backend, queue: make(chan storage.Job, 1), done: make(chan struct{})}
	if err := m.load(ctx); err != nil {
		return nil, err
	}
	go m.worker(ctx)
	return m, nil
}

func (m *Manager) load(ctx context.Context) error {
	files, err := os.ReadDir(m.dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(file.Name(), ".json")
		if !storage.ValidJobID(id) || !file.Type().IsRegular() {
			return errors.New("invalid job record")
		}
		data, err := os.ReadFile(filepath.Join(m.dir, file.Name()))
		if err != nil {
			return err
		}
		var job storage.Job
		if err := json.Unmarshal(data, &job); err != nil || job.ID != id || !job.ValidRequest() || job.MountPoint != job.ExpectedMountPoint() {
			return errors.New("invalid job state")
		}
		if !job.Terminal() {
			// Never automatically repeat mkfs after an interrupted operation. A verified
			// filesystem with this job's UUID can be mounted through the retry action.
			if job.Repair == nil && (job.State == storage.Formatting || job.State == storage.Mounting) {
				job.Formatted = m.backend.Formatted(ctx, job)
			}
			job.State = storage.FailedJob
			job.Error = "operation_interrupted"
			job.UpdatedAt = time.Now().UTC()
			if err := m.save(job); err != nil {
				return err
			}
		}
		m.jobs[id] = job
	}
	return nil
}

func (m *Manager) save(job storage.Job) error {
	if !storage.ValidJobID(job.ID) {
		return storage.Failed("invalid_request")
	}
	file, err := os.CreateTemp(m.dir, ".job-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(job); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(m.dir, job.ID+".json")); err != nil {
		return err
	}
	directory, err := os.Open(m.dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func (m *Manager) active() (storage.Job, bool) {
	for _, job := range m.jobs {
		if !job.Terminal() {
			return job, true
		}
	}
	return storage.Job{}, false
}

func (m *Manager) Submit(ctx context.Context, req storage.CreateVolumeRequest) (storage.Job, error) {
	if err := req.Validate(); err != nil {
		return storage.Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if job, ok := m.active(); ok {
		if job.Raid == nil && job.Repair == nil && job.Request == req {
			return job, nil
		}
		return storage.Job{}, storage.Failed("storage_busy")
	}
	if err := m.backend.Check(ctx, req); err != nil {
		return storage.Job{}, err
	}
	return m.enqueue(storage.Job{Request: req})
}

func (m *Manager) SubmitRaid(ctx context.Context, req storage.RaidRequest) (storage.Job, error) {
	if err := req.Validate(); err != nil {
		return storage.Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.active(); busy {
		return storage.Job{}, storage.Failed("storage_busy")
	}
	backend, ok := m.backend.(raidBackend)
	if !ok {
		return storage.Job{}, storage.Failed("raid_unavailable")
	}
	if err := backend.CheckRaid(ctx, req); err != nil {
		return storage.Job{}, err
	}
	return m.enqueue(storage.Job{Request: storage.CreateVolumeRequest{Name: req.Name}, Raid: &req})
}

func (m *Manager) SubmitRepair(ctx context.Context, req storage.RaidRepairRequest) (storage.Job, error) {
	if err := req.Validate(); err != nil {
		return storage.Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.active(); busy {
		return storage.Job{}, storage.Failed("storage_busy")
	}
	array, ok := m.jobs[req.ArrayID]
	if !ok || array.Raid == nil || array.State != storage.Complete {
		return storage.Job{}, storage.Failed("raid_not_managed")
	}
	backend, ok := m.backend.(raidBackend)
	if !ok {
		return storage.Job{}, storage.Failed("raid_unavailable")
	}
	if err := backend.CheckRepair(ctx, array, req); err != nil {
		return storage.Job{}, err
	}
	return m.enqueue(storage.Job{Request: storage.CreateVolumeRequest{Name: array.Request.Name}, Repair: &req})
}

func (m *Manager) enqueue(job storage.Job) (storage.Job, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return storage.Job{}, err
	}
	now := time.Now().UTC()
	job.ID, job.State, job.CreatedAt, job.UpdatedAt = id.String(), storage.Queued, now, now
	job.MountPoint = job.ExpectedMountPoint()
	if err := m.save(job); err != nil {
		return storage.Job{}, err
	}
	m.jobs[job.ID] = job
	m.queue <- job
	return job, nil
}

func (m *Manager) Retry(ctx context.Context, id string) (storage.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, found := m.jobs[id]
	if !found {
		return storage.Job{}, storage.Failed("job_not_found")
	}
	if _, ok := m.active(); ok {
		return storage.Job{}, storage.Failed("storage_busy")
	}
	if job.Repair != nil || !job.CanResume() || !m.backend.Formatted(ctx, job) {
		return storage.Job{}, storage.Failed("mount_retry_unavailable")
	}
	job.State = storage.Queued
	job.Error = ""
	job.UpdatedAt = time.Now().UTC()
	if err := m.save(job); err != nil {
		return storage.Job{}, err
	}
	m.jobs[id] = job
	m.queue <- job
	return job, nil
}

func (m *Manager) Job(id string) (storage.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, found := m.jobs[id]
	if !found {
		return storage.Job{}, storage.Failed("job_not_found")
	}
	return job, nil
}

func (m *Manager) Jobs() []storage.Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]storage.Job, 0, len(m.jobs))
	for _, job := range m.jobs {
		result = append(result, job)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UpdatedAt.After(result[j].UpdatedAt) })
	return result[:min(len(result), 50)]
}

// ManagedJobs retains volume registrations and in-flight disk reservations even
// when older operations fall outside the bounded UI job history.
func (m *Manager) ManagedJobs() []storage.Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := []storage.Job{}
	for _, job := range m.jobs {
		if job.Repair == nil || !job.Terminal() {
			result = append(result, job)
		}
	}
	return result
}

func (m *Manager) RaidVolumes() []storage.Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := []storage.Job{}
	for _, job := range m.jobs {
		if job.Raid != nil && job.State == storage.Complete {
			result = append(result, job)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.Before(result[j].CreatedAt) })
	return result
}

func (m *Manager) update(job *storage.Job, state storage.JobState, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job.State = state
	job.Error = code
	job.UpdatedAt = time.Now().UTC()
	if err := m.save(*job); err != nil {
		return err
	}
	m.jobs[job.ID] = *job
	return nil
}

func (m *Manager) fail(ctx context.Context, job *storage.Job, err error) {
	if job.Repair == nil && job.State == storage.Formatting && !job.Formatted {
		probeCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		job.Formatted = m.backend.Formatted(probeCtx, *job)
		cancel()
	}
	code := storage.ErrorCode(err)
	if ctx.Err() != nil {
		code = "operation_interrupted"
	}
	if e := m.update(job, storage.FailedJob, code); e != nil {
		log.Printf("volume job %s: unable to persist final status: %v", job.ID, e)
		m.mu.Lock()
		m.jobs[job.ID] = *job
		m.mu.Unlock()
	}
	log.Printf("volume job %s failed: %s", job.ID, code)
}

func (m *Manager) run(ctx context.Context, job storage.Job) {
	if job.Repair != nil {
		m.runRepair(ctx, job)
		return
	}
	if !job.Formatted {
		if err := m.update(&job, storage.Checking, ""); err != nil {
			m.fail(ctx, &job, err)
			return
		}
		if err := m.backend.Format(ctx, job, func() error { return m.update(&job, storage.Formatting, "") }); err != nil {
			m.fail(ctx, &job, err)
			return
		}
		job.Formatted = true
	}
	if err := m.update(&job, storage.Mounting, ""); err != nil {
		m.fail(ctx, &job, err)
		return
	}
	if err := m.backend.Mount(ctx, job); err != nil {
		m.fail(ctx, &job, err)
		return
	}
	if err := m.update(&job, storage.Complete, ""); err != nil {
		m.fail(ctx, &job, err)
		return
	}
	log.Printf("volume job %s completed", job.ID)
}

func (m *Manager) runRepair(ctx context.Context, job storage.Job) {
	array, err := m.Job(job.Repair.ArrayID)
	if err != nil {
		m.fail(ctx, &job, err)
		return
	}
	backend, ok := m.backend.(raidBackend)
	if !ok {
		m.fail(ctx, &job, storage.Failed("raid_unavailable"))
		return
	}
	if err = m.update(&job, storage.Checking, ""); err != nil {
		m.fail(ctx, &job, err)
		return
	}
	err = backend.Repair(ctx, array, *job.Repair, func(progress float64) error {
		job.Progress = &progress
		return m.update(&job, storage.Rebuilding, "")
	})
	if err != nil {
		m.fail(ctx, &job, err)
		return
	}
	if err = m.update(&job, storage.Complete, ""); err != nil {
		m.fail(ctx, &job, err)
	}
}

func (m *Manager) worker(ctx context.Context) {
	defer close(m.done)
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-m.queue:
			if ctx.Err() != nil {
				return
			}
			m.run(ctx, job)
		}
	}
}

func (m *Manager) Wait() { <-m.done }

func (m *Manager) WipeDisk(ctx context.Context, req storage.WipeDiskRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	backend, ok := m.backend.(diskActionBackend)
	if !ok {
		return storage.Failed("storage_unavailable")
	}
	m.mu.Lock()
	if _, busy := m.active(); busy {
		m.mu.Unlock()
		return storage.Failed("storage_busy")
	}
	m.mu.Unlock()
	return backend.WipeDisk(ctx, req)
}

func (m *Manager) ScrubVolume(ctx context.Context, mountPoint string, start bool) (storage.VolumeScrubResult, error) {
	if !storage.ValidManagedVolumeMount(mountPoint) {
		return storage.VolumeScrubResult{}, storage.Failed("invalid_request")
	}
	backend, ok := m.backend.(diskActionBackend)
	if !ok {
		return storage.VolumeScrubResult{}, storage.Failed("storage_unavailable")
	}
	return backend.ScrubVolume(ctx, mountPoint, start)
}
