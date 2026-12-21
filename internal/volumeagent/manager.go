// Package volumeagent implements the restricted single-disk volume worker.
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
		if err := json.Unmarshal(data, &job); err != nil || job.ID != id || job.Request.Validate() != nil || job.MountPoint != job.ExpectedMountPoint() {
			return errors.New("invalid job state")
		}
		if !job.Terminal() {
			// Never automatically repeat mkfs after an interrupted operation. A verified
			// filesystem with this job's UUID can be mounted through the retry action.
			if job.State == storage.Formatting || job.State == storage.Mounting {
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
		if job.Request == req {
			return job, nil
		}
		return storage.Job{}, storage.Failed("storage_busy")
	}
	if err := m.backend.Check(ctx, req); err != nil {
		return storage.Job{}, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return storage.Job{}, err
	}
	now := time.Now().UTC()
	job := storage.Job{ID: id.String(), Request: req, State: storage.Queued, CreatedAt: now, UpdatedAt: now}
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
	if !job.CanResume() || !m.backend.Formatted(ctx, job) {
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
	if job.State == storage.Formatting && !job.Formatted {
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
