package backupadmin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type Backend interface {
	Inventory(context.Context) (storage.Inventory, error)
	Shares(context.Context) []Share
	Prepare(context.Context, Repository, Job, string, func(string)) (Repository, error)
	Import(context.Context, Job, string, func(string)) (Repository, error)
	Backup(context.Context, Repository, Job, string, func(string, float64, uint64, uint64)) (Result, error)
	Restore(context.Context, Repository, Job, Snapshot, string, func(string, float64, uint64, uint64)) (Result, error)
	Refresh(context.Context, Repository, string, bool, func(string, float64, uint64, uint64)) (Result, error)
	Cleanup(context.Context, Job)
}
type persisted struct {
	Enabled      bool         `json:"enabled"`
	Repositories []Repository `json:"repositories"`
	Plans        []Plan       `json:"plans"`
	Jobs         []Job        `json:"jobs"`
}
type Manager struct {
	mu      sync.Mutex
	db      *sql.DB
	state   persisted
	dir     string
	backend Backend
	wake    chan struct{}
	cancel  context.CancelFunc
	done    chan struct{}
}

func Open(ctx context.Context, dir string, backend Backend) (*Manager, error) {
	dir = filepath.Join(dir, "backup")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, "backup.sqlite"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	file.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "backup.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &Manager{db: db, dir: dir, backend: backend, wake: make(chan struct{}, 1), done: make(chan struct{}), state: persisted{Repositories: []Repository{}, Plans: []Plan{}, Jobs: []Job{}}}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS backup_state(id INTEGER PRIMARY KEY CHECK(id=1),value BLOB NOT NULL)`); err != nil {
		db.Close()
		return nil, err
	}
	var value []byte
	err = db.QueryRow(`SELECT value FROM backup_state WHERE id=1`).Scan(&value)
	if err == sql.ErrNoRows {
		err = m.save(m.state)
	} else if err == nil {
		err = json.Unmarshal(value, &m.state)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	next := m.clone()
	for i := range next.Jobs {
		job := &next.Jobs[i]
		if !job.Terminal() {
			job.State = "failed"
			job.Error = "backup_interrupted"
			job.UpdatedAt = time.Now().UTC()
		}
		if job.Error == "backup_interrupted" {
			backend.Cleanup(ctx, *job)
			if job.Action == "prepare" || job.Action == "retry-prepare" {
				if ri := repoIndex(next.Repositories, job.RepositoryID); ri >= 0 && !next.Repositories[ri].Ready {
					next.Repositories[ri].Error = "backup_interrupted"
				}
			}
			if job.Action == "import" {
				_ = os.Remove(m.keyPath(job.ID))
			}
		}
	}
	if err = m.save(next); err != nil {
		db.Close()
		return nil, err
	}
	worker, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	go m.worker(worker)
	return m, nil
}
func (m *Manager) Close() { m.cancel(); <-m.done; m.db.Close() }
func (m *Manager) clone() persisted {
	value, _ := json.Marshal(m.state)
	var next persisted
	_ = json.Unmarshal(value, &next)
	return next
}
func (m *Manager) save(next persisted) error {
	value, err := json.Marshal(next)
	if err == nil {
		_, err = m.db.Exec(`INSERT INTO backup_state(id,value) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET value=excluded.value`, value)
	}
	if err == nil {
		m.state = next
	}
	return err
}
func repoIndex(items []Repository, id string) int {
	return slices.IndexFunc(items, func(item Repository) bool { return item.ID == id })
}
func planIndex(items []Plan, id string) int {
	return slices.IndexFunc(items, func(item Plan) bool { return item.ID == id })
}
func jobIndex(items []Job, id string) int {
	return slices.IndexFunc(items, func(item Job) bool { return item.ID == id })
}
func shareIndex(items []Share, id string) int {
	return slices.IndexFunc(items, func(item Share) bool { return item.ID == id })
}
func (m *Manager) keyPath(id string) string { return filepath.Join(m.dir, id+".key") }
func (m *Manager) writeKey(id, key string) error {
	if !storage.ValidJobID(id) || !recoveryKey.MatchString(key) {
		return storage.Failed("invalid_request")
	}
	f, err := os.OpenFile(m.keyPath(id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(key + "\n"); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(m.keyPath(id))
	}
	return err
}
func (m *Manager) Key(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := repoIndex(m.state.Repositories, id)
	if i < 0 || !m.state.Repositories[i].Ready {
		return "", storage.Failed("backup_not_found")
	}
	data, err := os.ReadFile(m.keyPath(id))
	if err != nil || len(data) != 44 || !recoveryKey.MatchString(string(data[:len(data)-1])) {
		return "", storage.Failed("backup_invalid_key")
	}
	return string(data[:len(data)-1]), nil
}
func (m *Manager) Status(ctx context.Context) (Status, error) {
	m.mu.Lock()
	state := m.clone()
	m.mu.Unlock()
	inventory, err := m.backend.Inventory(ctx)
	if err != nil {
		return Status{}, err
	}
	targets := Targets(inventory)
	shares := m.backend.Shares(ctx)
	zone := time.Now().Format("MST -07:00")
	// Connection status is based on a live UUID rather than the old device name.
	for i := range state.Repositories {
		repo := &state.Repositories[i]
		repo.Connected = false
		repo.Device = ""
		for _, disk := range inventory.Drives {
			if disk.Role != storage.Data {
				continue
			}
			if disk.FilesystemUUID == repo.FSUUID {
				repo.Connected = true
				repo.Device = disk.Device
			}
			for _, part := range disk.Partitions {
				if part.FilesystemUUID == repo.FSUUID {
					repo.Connected = true
					repo.Device = part.Device
				}
			}
		}
	}
	return Status{Enabled: state.Enabled, Timezone: zone, Repositories: state.Repositories, Plans: state.Plans, Jobs: state.Jobs, Targets: targets, Shares: shares}, nil
}
func (m *Manager) SetEnabled(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	next.Enabled = enabled
	if enabled {
		for i := range next.Plans {
			if next.Plans[i].Schedule != "manual" && next.Plans[i].NextRun.IsZero() {
				next.Plans[i].NextRun = next.Plans[i].Next(time.Now())
			}
		}
	}
	return m.save(next)
}
func (m *Manager) SetPlan(ctx context.Context, p Plan) (Plan, error) {
	if err := p.Validate(); err != nil {
		return Plan{}, err
	}
	shares := m.backend.Shares(ctx)
	if shareIndex(shares, p.ShareID) < 0 {
		return Plan{}, storage.Failed("backup_not_found")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	ri := repoIndex(next.Repositories, p.RepositoryID)
	if ri < 0 || !next.Repositories[ri].Ready {
		return Plan{}, storage.Failed("backup_not_ready")
	}
	if p.ID == "" {
		if len(next.Plans) >= 100 {
			return Plan{}, storage.Failed("backup_limit")
		}
		p.ID = uuid.NewString()
		p.LastRun = time.Time{}
		p.NextRun = p.Next(time.Now())
		next.Plans = append(next.Plans, p)
	} else {
		index := planIndex(next.Plans, p.ID)
		if index < 0 {
			return Plan{}, storage.Failed("backup_not_found")
		}
		p.LastRun = next.Plans[index].LastRun
		p.NextRun = p.Next(time.Now())
		next.Plans[index] = p
	}
	return p, m.save(next)
}

// Disconnect only removes the local registration. The disk and all encrypted
// snapshots stay intact and can be imported again using the recovery key.
func (m *Manager) Disconnect(id, confirmation string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	index := repoIndex(next.Repositories, id)
	if index < 0 {
		return storage.Failed("backup_not_found")
	}
	if next.Repositories[index].Name != confirmation {
		return storage.Failed("confirmation_required")
	}
	if active(next.Jobs) {
		return storage.Failed("backup_busy")
	}
	for _, plan := range next.Plans {
		if plan.RepositoryID == id {
			return storage.Failed("backup_repository_in_use")
		}
	}
	next.Repositories = slices.Delete(next.Repositories, index, index+1)
	if err := m.save(next); err != nil {
		return err
	}
	if err := os.Remove(m.keyPath(id)); err != nil && !os.IsNotExist(err) {
		return storage.Failed("backup_key_remove_failed")
	}
	return nil
}
func (m *Manager) DeletePlan(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	i := planIndex(next.Plans, id)
	if i < 0 {
		return storage.Failed("backup_not_found")
	}
	for _, j := range next.Jobs {
		if !j.Terminal() && j.PlanID == id {
			return storage.Failed("backup_busy")
		}
	}
	next.Plans = slices.Delete(next.Plans, i, i+1)
	return m.save(next)
}
func (m *Manager) Job(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := jobIndex(m.state.Jobs, id)
	if index < 0 {
		return Job{}, storage.Failed("backup_not_found")
	}
	return m.state.Jobs[index], nil
}
func active(jobs []Job) bool {
	for _, job := range jobs {
		if !job.Terminal() {
			return true
		}
	}
	return false
}

// Reset disables scheduled/manual backups and clears repository registrations without deleting external disk data.
func (m *Manager) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if active(m.state.Jobs) {
		return storage.Failed("backup_busy")
	}
	for _, repo := range m.state.Repositories {
		_ = os.Remove(m.keyPath(repo.ID))
	}
	return m.save(persisted{Enabled: false})
}
func (m *Manager) enqueue(next persisted, job Job) (Job, error) {
	job.State = "queued"
	job.UpdatedAt = time.Now().UTC()
	next.Jobs = append([]Job{job}, next.Jobs...)
	if len(next.Jobs) > 100 {
		next.Jobs = next.Jobs[:100]
	}
	if err := m.save(next); err != nil {
		return Job{}, err
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return job, nil
}
func (m *Manager) Submit(ctx context.Context, a Action) (Job, error) {
	if err := a.Validate(); err != nil {
		return Job{}, err
	}
	shares := m.backend.Shares(ctx)
	var inventory storage.Inventory
	var err error
	if a.Action == "prepare" || a.Action == "import" {
		inventory, err = m.backend.Inventory(ctx)
		if err != nil {
			return Job{}, err
		}
		if err = VerifyTarget(inventory, a.Target); err != nil {
			return Job{}, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	if active(next.Jobs) {
		return Job{}, storage.Failed("backup_busy")
	}
	if !next.Enabled {
		return Job{}, storage.Failed("backup_disabled")
	}
	j := Job{ID: uuid.NewString(), Action: a.Action, RepositoryID: a.RepositoryID, PlanID: a.PlanID, ShareID: a.ShareID, SnapshotID: a.SnapshotID, Destination: a.Destination, Name: a.Name, Target: a.Target}
	createdKey := ""
	switch a.Action {
	case "prepare", "import":
		for _, repo := range next.Repositories {
			if repo.FSUUID == a.Target.UUID && a.Target.UUID != "" || !repo.Ready && repo.InitialTarget.Disk == a.Target.Disk {
				return Job{}, storage.Failed("backup_repository_exists")
			}
		}
		if a.Action == "prepare" {
			if len(next.Repositories) >= 30 {
				return Job{}, storage.Failed("backup_limit")
			}
			id := uuid.NewString()
			fsid, filesystem := a.Target.UUID, a.Target.Filesystem
			if a.Target.Blank() {
				fsid = id
				filesystem = "btrfs"
			}
			keyBytes := make([]byte, 32)
			if _, err = rand.Read(keyBytes); err != nil {
				return Job{}, err
			}
			if err = m.writeKey(id, base64.RawURLEncoding.EncodeToString(keyBytes)); err != nil {
				return Job{}, err
			}
			createdKey = id
			j.RepositoryID = id
			next.Repositories = append(next.Repositories, Repository{ID: id, Name: a.Name, FSUUID: fsid, Filesystem: filesystem, InitialTarget: a.Target, Snapshots: []Snapshot{}})
		} else {
			if len(next.Repositories) >= 30 {
				return Job{}, storage.Failed("backup_limit")
			}
			if err = m.writeKey(j.ID, a.Key); err != nil {
				return Job{}, err
			}
			createdKey = j.ID
		}
	case "retry-prepare":
		i := repoIndex(next.Repositories, a.RepositoryID)
		if i < 0 || next.Repositories[i].Ready {
			return Job{}, storage.Failed("backup_not_found")
		}
		repo := next.Repositories[i]
		j.Target = repo.InitialTarget
		j.Name = repo.Name
		next.Repositories[i].Error = ""
	case "backup":
		i := planIndex(next.Plans, a.PlanID)
		if i < 0 {
			return Job{}, storage.Failed("backup_not_found")
		}
		plan := next.Plans[i]
		si := shareIndex(shares, plan.ShareID)
		if si < 0 {
			return Job{}, storage.Failed("backup_not_found")
		}
		ri := repoIndex(next.Repositories, plan.RepositoryID)
		if ri < 0 || !next.Repositories[ri].Ready {
			return Job{}, storage.Failed("backup_not_ready")
		}
		j.RepositoryID = plan.RepositoryID
		j.ShareID = plan.ShareID
		j.ShareName = shares[si].Name
		j.VolumeID = shares[si].VolumeID
		j.Name = plan.Name
	case "refresh", "verify", "restore":
		i := repoIndex(next.Repositories, a.RepositoryID)
		if i < 0 || !next.Repositories[i].Ready {
			return Job{}, storage.Failed("backup_not_ready")
		}
		if a.Action == "restore" {
			si := shareIndex(shares, a.ShareID)
			if si < 0 {
				return Job{}, storage.Failed("backup_not_found")
			}
			if !slices.ContainsFunc(next.Repositories[i].Snapshots, func(s Snapshot) bool { return s.ID == a.SnapshotID }) {
				return Job{}, storage.Failed("backup_not_found")
			}
			j.ShareName = shares[si].Name
			j.VolumeID = shares[si].VolumeID
		}
	}
	result, err := m.enqueue(next, j)
	if err != nil && createdKey != "" {
		_ = os.Remove(m.keyPath(createdKey))
	}
	return result, err
}
func (m *Manager) schedule(ctx context.Context) {
	shares := m.backend.Shares(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.state.Enabled || active(m.state.Jobs) {
		return
	}
	next := m.clone()
	now := time.Now().UTC()
	for i, plan := range next.Plans {
		if plan.Schedule == "manual" || plan.NextRun.IsZero() || plan.NextRun.After(now) {
			continue
		}
		next.Plans[i].NextRun = plan.Next(now)
		ri := repoIndex(next.Repositories, plan.RepositoryID)
		si := shareIndex(shares, plan.ShareID)
		j := Job{ID: uuid.NewString(), Action: "backup", PlanID: plan.ID, RepositoryID: plan.RepositoryID, ShareID: plan.ShareID, Name: plan.Name, Scheduled: true}
		if si >= 0 {
			j.ShareName = shares[si].Name
			j.VolumeID = shares[si].VolumeID
		}
		if ri < 0 || !next.Repositories[ri].Ready || si < 0 {
			j.State = "failed"
			j.Error = "backup_not_ready"
			j.UpdatedAt = now
			next.Jobs = append([]Job{j}, next.Jobs...)
			if len(next.Jobs) > 100 {
				next.Jobs = next.Jobs[:100]
			}
			_ = m.save(next)
			return
		}
		_, _ = m.enqueue(next, j)
		return
	}
}
func (m *Manager) update(id, state string, progress float64, done, total uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.clone()
	if i := jobIndex(next.Jobs, id); i >= 0 && !next.Jobs[i].Terminal() {
		j := &next.Jobs[i]
		j.State = state
		j.Progress = progress
		j.BytesDone = done
		j.TotalBytes = total
		j.UpdatedAt = time.Now().UTC()
		_ = m.save(next)
	}
}
func (m *Manager) worker(ctx context.Context) {
	defer close(m.done)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.schedule(ctx)
		case <-m.wake:
		}
		m.mu.Lock()
		index := slices.IndexFunc(m.state.Jobs, func(j Job) bool { return j.State == "queued" })
		if index < 0 {
			m.mu.Unlock()
			continue
		}
		job := m.state.Jobs[index]
		repo := Repository{}
		if ri := repoIndex(m.state.Repositories, job.RepositoryID); ri >= 0 {
			repo = m.state.Repositories[ri]
		}
		enabled := m.state.Enabled
		m.mu.Unlock()
		m.update(job.ID, "checking", 0, 0, 0)
		var result Result
		var err error
		setState := func(state string) { m.update(job.ID, state, 0, 0, 0) }
		progress := func(state string, p float64, done, total uint64) { m.update(job.ID, state, p, done, total) }
		key := m.keyPath(job.RepositoryID)
		if !enabled {
			err = storage.Failed("backup_disabled")
		} else {
			switch job.Action {
			case "prepare", "retry-prepare":
				result.Repository, err = m.backend.Prepare(ctx, repo, job, key, setState)
			case "import":
				result.Repository, err = m.backend.Import(ctx, job, m.keyPath(job.ID), setState)
				if err == nil {
					if renameErr := os.Link(m.keyPath(job.ID), m.keyPath(result.Repository.ID)); renameErr != nil {
						err = storage.Failed("backup_repository_exists")
					}
				}
				_ = os.Remove(m.keyPath(job.ID))
			case "backup":
				result, err = m.backend.Backup(ctx, repo, job, key, progress)
			case "restore":
				var snap Snapshot
				for _, candidate := range repo.Snapshots {
					if candidate.ID == job.SnapshotID {
						snap = candidate
						break
					}
				}
				result, err = m.backend.Restore(ctx, repo, job, snap, key, progress)
			case "refresh", "verify":
				result, err = m.backend.Refresh(ctx, repo, key, job.Action == "verify", progress)
			}
		}
		m.mu.Lock()
		next := m.clone()
		i := jobIndex(next.Jobs, job.ID)
		if i >= 0 {
			current := &next.Jobs[i]
			current.UpdatedAt = time.Now().UTC()
			if err != nil {
				current.State = "failed"
				current.Error = storage.ErrorCode(err)
				if ctx.Err() != nil {
					current.Error = "backup_interrupted"
				}
				if job.Action == "prepare" || job.Action == "retry-prepare" {
					if ri := repoIndex(next.Repositories, job.RepositoryID); ri >= 0 {
						next.Repositories[ri].Error = current.Error
					}
				}
			} else {
				current.State = "complete"
				current.Progress = 1
				if result.Repository.ID != "" {
					if ri := repoIndex(next.Repositories, result.Repository.ID); ri >= 0 {
						next.Repositories[ri] = result.Repository
					} else {
						next.Repositories = append(next.Repositories, result.Repository)
					}
					current.RepositoryID = result.Repository.ID
				} else if ri := repoIndex(next.Repositories, job.RepositoryID); ri >= 0 && result.Snapshots != nil {
					next.Repositories[ri].Snapshots = result.Snapshots
					next.Repositories[ri].UpdatedAt = time.Now().UTC()
				}
				if job.PlanID != "" {
					if pi := planIndex(next.Plans, job.PlanID); pi >= 0 {
						next.Plans[pi].LastRun = current.UpdatedAt
					}
				}
			}
			_ = m.save(next)
		}
		m.mu.Unlock()
	}
}
