package dockeradmin

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type Backend interface {
	Containers(context.Context) ([]Container, error)
	Logs(context.Context, string) (Logs, error)
	ContainerAction(context.Context, string, string) error
	Compose(context.Context, Project, []byte, string) error
	BindPaths(context.Context) []string
}

type ImageBackend interface {
	Images(context.Context) ([]Image, error)
	ImageAction(context.Context, string, string) error
}
type persisted struct {
	Projects []Project `json:"projects"`
	Jobs     []Job     `json:"jobs"`
}
type Manager struct {
	mu      sync.Mutex
	db      *sql.DB
	dir     string
	state   persisted
	backend Backend
	queue   chan Job
	done    chan struct{}
}

func Open(ctx context.Context, dir string, backend Backend) (*Manager, error) {
	root := filepath.Join(dir, "docker")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(root, "docker.sqlite"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	file.Close()
	db, err := sql.Open("sqlite", filepath.Join(root, "docker.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &Manager{db: db, dir: root, backend: backend, state: persisted{Projects: []Project{}, Jobs: []Job{}}, queue: make(chan Job, 1), done: make(chan struct{})}
	if err = m.load(); err != nil {
		db.Close()
		return nil, err
	}
	go m.worker(ctx)
	return m, nil
}
func (m *Manager) load() error {
	if _, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS docker_state (id INTEGER PRIMARY KEY CHECK(id=1), value BLOB NOT NULL)`); err != nil {
		return err
	}
	var data []byte
	err := m.db.QueryRow(`SELECT value FROM docker_state WHERE id=1`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		data, _ = json.Marshal(m.state)
		_, err = m.db.Exec(`INSERT INTO docker_state(id,value) VALUES(1,?)`, data)
		return err
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &m.state); err != nil {
		return err
	}
	for _, project := range m.state.Projects {
		if !storage.ValidJobID(project.ID) || !ValidProjectName(project.Name) || project.ComposeName != composeName(project.Name, project.ID) || len(project.Digest) != 64 {
			return errors.New("invalid Docker project record")
		}
	}
	for i := range m.state.Jobs {
		job := &m.state.Jobs[i]
		if !storage.ValidJobID(job.ID) {
			return errors.New("invalid Docker job record")
		}
		if !job.Terminal() {
			job.State = "failed"
			job.Error = "operation_interrupted"
			job.UpdatedAt = time.Now().UTC()
		}
	}
	return m.save(m.state)
}
func (m *Manager) save(state persisted) error {
	value, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if _, err = m.db.Exec(`UPDATE docker_state SET value=? WHERE id=1`, value); err != nil {
		return err
	}
	m.state = state
	return nil
}
func (m *Manager) clone() persisted {
	return persisted{Projects: slices.Clone(m.state.Projects), Jobs: slices.Clone(m.state.Jobs)}
}
func (m *Manager) project(id string) (Project, bool) {
	for _, p := range m.state.Projects {
		if p.ID == id {
			return p, true
		}
	}
	return Project{}, false
}
func composeName(name, id string) string { return "satronix-" + name + "-" + id[:8] }
func (m *Manager) projectPath(project Project) string {
	return filepath.Join(m.dir, "projects", project.ID, "compose.yaml")
}
func (m *Manager) storeProject(name, input string, paths []string) (Project, error) {
	if !ValidProjectName(name) {
		return Project{}, storage.Failed("compose_invalid_name")
	}
	for _, p := range m.state.Projects {
		if p.Name == name {
			return Project{}, storage.Failed("compose_exists")
		}
	}
	if len(m.state.Projects) >= 100 {
		return Project{}, storage.Failed("entry_limit")
	}
	data, err := NormalizeCompose(input, paths)
	if err != nil {
		return Project{}, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return Project{}, err
	}
	project := Project{ID: id.String(), Name: name, ComposeName: composeName(name, id.String()), Digest: fmt.Sprintf("%x", sha256.Sum256(data)), CreatedAt: time.Now().UTC()}
	file := m.projectPath(project)
	if err = os.Mkdir(filepath.Dir(file), 0700); err != nil {
		return Project{}, err
	}
	fd, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.Remove(filepath.Dir(file))
		return Project{}, err
	}
	_, err = fd.Write(data)
	if err == nil {
		err = fd.Sync()
	}
	closeErr := fd.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file)
		_ = os.Remove(filepath.Dir(file))
		return Project{}, err
	}
	for _, directory := range []string{filepath.Dir(file), filepath.Dir(filepath.Dir(file))} {
		handle, err := os.Open(directory)
		if err != nil {
			return Project{}, err
		}
		err = handle.Sync()
		handle.Close()
		if err != nil {
			return Project{}, err
		}
	}
	return project, nil
}
func (m *Manager) readProject(project Project) ([]byte, error) {
	file := m.projectPath(project)
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4*MaxComposeBytes {
		return nil, storage.Failed("compose_config_changed")
	}
	handle, err := os.Open(file)
	if err != nil {
		return nil, storage.Failed("compose_config_changed")
	}
	defer handle.Close()
	opened, err := handle.Stat()
	if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return nil, storage.Failed("compose_config_changed")
	}
	data, err := io.ReadAll(io.LimitReader(handle, 4*MaxComposeBytes+1))
	if err != nil || len(data) > 4*MaxComposeBytes {
		return nil, storage.Failed("compose_config_changed")
	}
	return data, nil
}
func (m *Manager) verifyProject(project Project) ([]byte, error) {
	data, err := m.readProject(project)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != project.Digest {
		return nil, storage.Failed("compose_config_changed")
	}
	return data, nil
}

func (m *Manager) Job(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.state.Jobs {
		if job.ID == id {
			return job, nil
		}
	}
	return Job{}, storage.Failed("job_not_found")
}
func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	projects := slices.Clone(m.state.Projects)
	for i := range projects {
		if _, err := m.verifyProject(projects[i]); err != nil {
			projects[i].ConfigurationChanged = true
			if data, e := m.readProject(projects[i]); e == nil {
				projects[i].ObservedDigest = fmt.Sprintf("%x", sha256.Sum256(data))
			}
		}
	}
	jobs := slices.Clone(m.state.Jobs)
	m.mu.Unlock()
	containers, err := m.backend.Containers(ctx)
	if containers == nil {
		containers = []Container{}
	}
	images := []Image{}
	if ib, ok := m.backend.(ImageBackend); ok && err == nil {
		if imgList, imgErr := ib.Images(ctx); imgErr == nil && imgList != nil {
			usedImages := map[string]bool{}
			for _, c := range containers {
				if c.Image != "" {
					usedImages[c.Image] = true
				}
			}
			for i := range imgList {
				imgList[i].InUse = usedImages[imgList[i].Reference] || usedImages[imgList[i].ID]
			}
			images = imgList
		}
	}
	paths := m.backend.BindPaths(ctx)
	if paths == nil {
		paths = []string{}
	}
	return Snapshot{Available: err == nil, Containers: containers, Images: images, Projects: projects, Jobs: jobs, BindPaths: paths}
}
func (m *Manager) Logs(ctx context.Context, id string) (Logs, error) {
	if !ValidContainerID(id) {
		return Logs{}, storage.Failed("invalid_request")
	}
	return m.backend.Logs(ctx, id)
}
func (m *Manager) Submit(ctx context.Context, action Action) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.state.Jobs {
		if !job.Terminal() {
			return Job{}, storage.Failed("docker_busy")
		}
	}
	containers, err := m.backend.Containers(ctx)
	if err != nil {
		return Job{}, err
	}
	jobID, err := uuid.NewRandom()
	if err != nil {
		return Job{}, err
	}
	now := time.Now().UTC()
	job := Job{ID: jobID.String(), Action: action.Action, TargetID: action.ID, State: "queued", CreatedAt: now, UpdatedAt: now}
	next := m.clone()
	var created *Project
	switch action.Action {
	case "start", "stop", "restart", "remove":
		if !ValidContainerID(action.ID) {
			return Job{}, storage.Failed("invalid_request")
		}
		index := slices.IndexFunc(containers, func(c Container) bool { return c.ID == action.ID })
		if index < 0 {
			return Job{}, storage.Failed("container_not_found")
		}
		container := containers[index]
		job.TargetName = container.Name
		if action.Action == "remove" {
			if action.Confirmation != container.Name {
				return Job{}, storage.Failed("confirmation_required")
			}
			if container.State != "exited" && container.State != "created" && container.State != "dead" {
				return Job{}, storage.Failed("container_running")
			}
		}
	case "deploy":
		project, err := m.storeProject(action.Name, action.YAML, m.backend.BindPaths(ctx))
		if err != nil {
			return Job{}, err
		}
		created = &project
		next.Projects = append(next.Projects, project)
		job.TargetID = project.ID
		job.TargetName = project.Name
		job.Action = "project-up"
	case "project-up", "project-down":
		project, ok := m.project(action.ID)
		if !ok {
			return Job{}, storage.Failed("project_not_found")
		}
		if action.Action == "project-down" && action.Confirmation != project.Name {
			return Job{}, storage.Failed("confirmation_required")
		}
		if _, err := m.verifyProject(project); err != nil {
			return Job{}, err
		}
		job.TargetName = project.Name
	case "image-pull":
		ref := strings.TrimSpace(action.Name)
		if !ValidImageRef(ref) {
			return Job{}, storage.Failed("invalid_request")
		}
		if _, ok := m.backend.(ImageBackend); !ok {
			return Job{}, storage.Failed("docker_unavailable")
		}
		job.TargetID = ref
		job.TargetName = ref
	case "image-remove":
		ib, ok := m.backend.(ImageBackend)
		if !ok {
			return Job{}, storage.Failed("docker_unavailable")
		}
		if !ValidImageID(action.ID) && !ValidImageRef(action.ID) {
			return Job{}, storage.Failed("invalid_request")
		}
		images, imgErr := ib.Images(ctx)
		if imgErr != nil {
			return Job{}, imgErr
		}
		index := slices.IndexFunc(images, func(img Image) bool { return img.ID == action.ID || img.Reference == action.ID })
		if index < 0 {
			return Job{}, storage.Failed("image_not_found")
		}
		img := images[index]
		if slices.ContainsFunc(containers, func(c Container) bool { return c.Image == img.Reference || c.Image == img.ID }) {
			return Job{}, storage.Failed("image_in_use")
		}
		targetName := img.Reference
		if targetName == "" {
			targetName = img.ID
		}
		if action.Confirmation != targetName && action.Confirmation != img.ID {
			return Job{}, storage.Failed("confirmation_required")
		}
		job.TargetID = img.ID
		job.TargetName = targetName
	default:
		return Job{}, storage.Failed("invalid_request")
	}
	next.Jobs = append([]Job{job}, next.Jobs...)
	if len(next.Jobs) > 100 {
		next.Jobs = next.Jobs[:100]
	}
	if err := m.save(next); err != nil {
		if created != nil {
			_ = os.Remove(m.projectPath(*created))
			_ = os.Remove(filepath.Dir(m.projectPath(*created)))
		}
		return Job{}, err
	}
	m.queue <- job
	return job, nil
}
func (m *Manager) update(job *Job, state, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job.State = state
	job.Error = code
	job.UpdatedAt = time.Now().UTC()
	next := m.clone()
	for i := range next.Jobs {
		if next.Jobs[i].ID == job.ID {
			next.Jobs[i] = *job
			return m.save(next)
		}
	}
	return storage.Failed("job_not_found")
}
func (m *Manager) run(ctx context.Context, job Job) error {
	if err := m.update(&job, "checking", ""); err != nil {
		return err
	}
	if job.Action == "project-up" || job.Action == "project-down" {
		m.mu.Lock()
		project, ok := m.project(job.TargetID)
		m.mu.Unlock()
		if !ok {
			return storage.Failed("project_not_found")
		}
		data, err := m.verifyProject(project)
		if err != nil {
			return err
		}
		if job.Action == "project-up" {
			if err := CheckStoredCompose(data, m.backend.BindPaths(ctx)); err != nil {
				return err
			}
			if err := m.update(&job, "pulling", ""); err != nil {
				return err
			}
			if err := m.backend.Compose(ctx, project, data, "pull"); err != nil {
				return err
			}
			if err := m.update(&job, "running", ""); err != nil {
				return err
			}
			data, err = m.verifyProject(project)
			if err != nil {
				return err
			}
			if err = CheckStoredCompose(data, m.backend.BindPaths(ctx)); err != nil {
				return err
			}
			return m.backend.Compose(ctx, project, data, "up")
		}
		if err := m.update(&job, "running", ""); err != nil {
			return err
		}
		return m.backend.Compose(ctx, project, data, "down")
	}
	if job.Action == "image-pull" || job.Action == "image-remove" {
		ib, ok := m.backend.(ImageBackend)
		if !ok {
			return storage.Failed("docker_unavailable")
		}
		state := "running"
		if job.Action == "image-pull" {
			state = "pulling"
		}
		if err := m.update(&job, state, ""); err != nil {
			return err
		}
		return ib.ImageAction(ctx, job.Action, job.TargetID)
	}
	if err := m.update(&job, "running", ""); err != nil {
		return err
	}
	return m.backend.ContainerAction(ctx, job.Action, job.TargetID)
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
			jobCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
			err := m.run(jobCtx, job)
			cancel()
			state, code := "complete", ""
			if err != nil {
				state = "failed"
				code = storage.ErrorCode(err)
				if ctx.Err() != nil {
					code = "operation_interrupted"
				}
			}
			if err := m.update(&job, state, code); err != nil {
				log.Printf("Docker job %s status persistence failed: %v", job.ID, err)
				m.mu.Lock()
				for i := range m.state.Jobs {
					if m.state.Jobs[i].ID == job.ID {
						m.state.Jobs[i] = job
						break
					}
				}
				m.mu.Unlock()
			}
		}
	}
}
func (m *Manager) Wait() { <-m.done; _ = m.db.Close() }

// ProjectYAML returns the normalized compose.yaml content for a saved project.
func (m *Manager) ProjectYAML(id string) (string, error) {
	m.mu.Lock()
	project, ok := m.project(id)
	m.mu.Unlock()
	if !ok {
		return "", storage.Failed("compose_not_found")
	}
	data, err := os.ReadFile(m.projectPath(project))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Reset removes SatronixOS-managed Compose project definitions and job history.
func (m *Manager) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, project := range m.state.Projects {
		_ = os.RemoveAll(filepath.Dir(m.projectPath(project)))
	}
	return m.save(persisted{Projects: []Project{}, Jobs: []Job{}})
}
