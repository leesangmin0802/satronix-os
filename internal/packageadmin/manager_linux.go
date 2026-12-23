//go:build linux

package packageadmin

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/status"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type Manager struct {
	mu     sync.Mutex
	db     *sql.DB
	dir    string
	wake   chan struct{}
	cancel context.CancelFunc
	done   chan struct{}
}

func Open(ctx context.Context, dir string) (*Manager, error) {
	dir = filepath.Join(dir, "packages")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, "packages.sqlite"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	file.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "packages.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &Manager{db: db, dir: dir, wake: make(chan struct{}, 1), done: make(chan struct{})}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY,value BLOB NOT NULL);CREATE TABLE IF NOT EXISTS managed(name TEXT PRIMARY KEY)`); err != nil {
		db.Close()
		return nil, err
	}
	rows, err := m.jobs()
	if err != nil {
		db.Close()
		return nil, err
	}
	for _, j := range rows {
		if !j.Terminal() {
			j.State = "failed"
			j.Error = "package_interrupted"
			_ = m.save(j)
		}
	}
	worker, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	go m.run(worker)
	return m, nil
}
func (m *Manager) Close() { m.cancel(); <-m.done; m.db.Close() }
func (m *Manager) save(j Job) error {
	j.UpdatedAt = time.Now().UTC()
	body, err := json.Marshal(j)
	if err != nil {
		return err
	}
	_, err = m.db.Exec(`INSERT INTO jobs(id,value) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET value=excluded.value`, j.ID, body)
	return err
}
func (m *Manager) jobs() ([]Job, error) {
	rows, err := m.db.Query(`SELECT value FROM jobs ORDER BY rowid DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []Job{}
	for rows.Next() {
		var bytes []byte
		var j Job
		if err = rows.Scan(&bytes); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(bytes, &j); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
func (m *Manager) Job(id string) (Job, error) {
	if !storage.ValidJobID(id) {
		return Job{}, storage.Failed("package_not_found")
	}
	var data []byte
	var job Job
	if err := m.db.QueryRow(`SELECT value FROM jobs WHERE id=?`, id).Scan(&data); err != nil {
		return job, storage.Failed("package_not_found")
	}
	err := json.Unmarshal(data, &job)
	return job, err
}
func (m *Manager) DeleteJob(id string) ([]Job, error) {
	if !storage.ValidJobID(id) {
		return nil, storage.Failed("package_not_found")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	job, err := m.Job(id)
	if err != nil {
		return nil, err
	}
	if !job.Terminal() {
		return nil, storage.Failed("package_busy")
	}
	if _, err := m.db.Exec(`DELETE FROM jobs WHERE id=?`, id); err != nil {
		return nil, err
	}
	return m.jobs()
}
func (m *Manager) ClearJobs() ([]Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobs, err := m.jobs()
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		if job.Terminal() {
			if _, err := m.db.Exec(`DELETE FROM jobs WHERE id=?`, job.ID); err != nil {
				return nil, err
			}
		}
	}
	return m.jobs()
}
func output(ctx context.Context, program string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	data, err := cmd.Output()
	return string(data), err
}
func installed(ctx context.Context, name string) (Package, bool) {
	data, err := output(ctx, "/usr/bin/dpkg-query", "-W", "-f=${db:Status-Status}\\t${Version}\\t${Essential}\\t${Priority}\\n", name)
	parts := strings.Split(strings.TrimSpace(data), "\t")
	if err != nil || len(parts) < 2 || parts[0] != "installed" {
		return Package{}, false
	}
	return Package{Name: name, Version: parts[1]}, true
}
func protected(ctx context.Context, name string) bool {
	switch name {
	case "apt", "dpkg", "systemd", "systemd-sysv", "sudo", "openssh-server", "openssh-client", "samba", "samba-vfs-modules", "smbclient", "btrfs-progs", "util-linux", "udev", "libc6", "linux-image-arm64", "linux-image-amd64", "debian-archive-keyring", "ca-certificates", "restic", "mdadm", "smartmontools", "bash", "coreutils", "passwd":
		return true
	}
	value, _ := output(ctx, "/usr/bin/dpkg-query", "-W", "-f=${Essential} ${Priority}", name)
	return strings.HasPrefix(value, "yes ") || strings.HasSuffix(value, " required") || strings.HasSuffix(value, " important") || strings.HasPrefix(name, "linux-image-")
}
func Versions(ctx context.Context, name string) (Package, error) {
	if !ValidName(name) {
		return Package{}, storage.Failed("invalid_request")
	}
	p, _ := installed(ctx, name)
	p.Name = name
	data, err := output(ctx, "/usr/bin/apt-cache", "policy", name)
	if err != nil {
		return p, storage.Failed("package_unavailable")
	}
	for _, line := range strings.Split(data, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate:"); ok {
			p.Candidate = strings.TrimSpace(value)
			if p.Candidate == "(none)" {
				p.Candidate = ""
			}
		}
	}
	versions, _ := output(ctx, "/usr/bin/apt-cache", "madison", name)
	for _, line := range strings.Split(versions, "\n") {
		parts := strings.Split(line, "|")
		if len(parts) >= 2 {
			v := strings.TrimSpace(parts[1])
			if versionName.MatchString(v) && !slices.Contains(p.Versions, v) {
				p.Versions = append(p.Versions, v)
			}
		}
	}
	if p.Version != "" && !slices.Contains(p.Versions, p.Version) {
		p.Versions = append(p.Versions, p.Version)
	}
	return p, nil
}
func Search(ctx context.Context, q string) ([]Package, error) {
	q = strings.TrimSpace(q)
	if len(q) < 2 || len(q) > 80 {
		return []Package{}, nil
	}
	data, err := output(ctx, "/usr/bin/apt-cache", "search", "--names-only", ".*"+regexp.QuoteMeta(q))
	if err != nil {
		return nil, storage.Failed("package_unavailable")
	}
	result := []Package{}
	scanner := bufio.NewScanner(strings.NewReader(data))
	for scanner.Scan() {
		name, desc, ok := strings.Cut(scanner.Text(), " - ")
		if ok && ValidName(name) {
			p, _ := installed(ctx, name)
			p.Name = name
			p.Description = desc
			result = append(result, p)
			if len(result) >= 50 {
				break
			}
		}
	}
	return result, nil
}
func (m *Manager) known(ctx context.Context, name string) bool {
	if protected(ctx, name) {
		return false
	}
	if status.ApplicationForPackage(name) != "" {
		return true
	}
	var one int
	return m.db.QueryRow(`SELECT 1 FROM managed WHERE name=?`, name).Scan(&one) == nil
}
func (m *Manager) Snapshot(ctx context.Context) (Snapshot, error) {
	result := Snapshot{Installed: []Package{}}
	list, err := status.ReadInstalledPackages(os.DirFS("/"))
	if err != nil {
		return result, err
	}
	names := map[string]bool{}
	for _, item := range list {
		p, err := Versions(ctx, item.Name)
		if err != nil {
			p = Package{Name: item.Name, Version: item.Version}
		}
		p.Application = item.Application
		result.Installed = append(result.Installed, p)
		names[item.Name] = true
	}
	rows, err := m.db.Query(`SELECT name FROM managed ORDER BY name`)
	if err != nil {
		return result, err
	}
	tracked := []string{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			tracked = append(tracked, name)
		}
	}
	rows.Close()
	for _, name := range tracked {
		if names[name] {
			continue
		}
		if p, ok := installed(ctx, name); ok {
			v, _ := Versions(ctx, name)
			p.Candidate = v.Candidate
			p.Versions = v.Versions
			p.Application = "other"
			result.Installed = append(result.Installed, p)
		}
	}
	result.Jobs, err = m.jobs()
	return result, err
}
func (m *Manager) Submit(ctx context.Context, a Action) (Job, error) {
	if err := a.Validate(); err != nil {
		return Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.submit(ctx, a, "")
}
func (m *Manager) submit(ctx context.Context, a Action, deb string) (Job, error) {
	jobs, err := m.jobs()
	if err != nil {
		return Job{}, err
	}
	units, err := output(ctx, "/usr/bin/systemctl", "list-units", "--type=service", "--state=running", "--no-legend", "satronix-package-*.service")
	if err != nil {
		return Job{}, storage.Failed("package_unavailable")
	}
	if strings.TrimSpace(units) != "" {
		return Job{}, storage.Failed("package_busy")
	}
	for _, job := range jobs {
		if !job.Terminal() {
			return Job{}, storage.Failed("package_busy")
		}
	}
	if a.Action != "refresh" {
		_, present := installed(ctx, a.Name)
		if protected(ctx, a.Name) {
			return Job{}, storage.Failed("package_protected")
		}
		if a.Action == "install" || a.Action == "external" {
			if present && !m.known(ctx, a.Name) {
				return Job{}, storage.Failed("package_protected")
			}
			if a.Action == "install" && present {
				return Job{}, storage.Failed("package_exists")
			}
		} else if !present {
			return Job{}, storage.Failed("package_not_found")
		} else if !m.known(ctx, a.Name) {
			return Job{}, storage.Failed("package_protected")
		}
		if a.Action == "update" {
			p, err := Versions(ctx, a.Name)
			if err == nil && (p.Candidate == "" || p.Candidate == p.Version) {
				return Job{}, storage.Failed("package_up_to_date")
			}
		}
		if a.Action == "install" && a.Version != "" {
			p, err := Versions(ctx, a.Name)
			if err != nil || !slices.Contains(p.Versions, a.Version) {
				return Job{}, storage.Failed("package_version_unavailable")
			}
		}
		if a.Action == "change" {
			p, err := Versions(ctx, a.Name)
			if err != nil || !slices.Contains(p.Versions, a.Version) {
				return Job{}, storage.Failed("package_version_unavailable")
			}
		}
	}
	j := Job{ID: uuid.NewString(), Action: a.Action, Name: a.Name, Version: a.Version, State: "queued"}
	if deb != "" {
		if err := os.Rename(deb, filepath.Join(m.dir, j.ID+".deb")); err != nil {
			return Job{}, err
		}
	}
	if err = m.save(j); err != nil {
		return Job{}, err
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return j, nil
}
func (m *Manager) External(ctx context.Context, r io.Reader) (Job, error) {
	file, err := os.CreateTemp(m.dir, "upload-*.deb")
	if err != nil {
		return Job{}, err
	}
	name := file.Name()
	defer os.Remove(name)
	n, err := io.Copy(file, io.LimitReader(r, 1<<30+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || n == 0 || n > 1<<30 {
		return Job{}, storage.Failed("package_invalid_deb")
	}
	pkg, err := output(ctx, "/usr/bin/dpkg-deb", "-f", name, "Package")
	if err != nil || !ValidName(strings.TrimSpace(pkg)) {
		return Job{}, storage.Failed("package_invalid_deb")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.submit(ctx, Action{Action: "external", Name: strings.TrimSpace(pkg)}, name)
}
func (m *Manager) run(ctx context.Context) {
	defer close(m.done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		}
		jobs, err := m.jobs()
		if err != nil {
			continue
		}
		for _, j := range jobs {
			if j.State != "queued" {
				continue
			}
			j.State = "applying"
			_ = m.save(j)
			err = m.execute(ctx, j)
			if err != nil {
				j.State = "failed"
				j.Error = storage.ErrorCode(err)
			} else {
				j.State = "complete"
			}
			if ctx.Err() != nil {
				j.State = "failed"
				j.Error = "package_interrupted"
			}
			_ = m.save(j)
		}
	}
}
func (m *Manager) execute(ctx context.Context, j Job) error {
	program := "/usr/bin/apt-get"
	args := []string{"-y", "-o", "Dpkg::Options::=--force-confold", "--no-remove"}
	switch j.Action {
	case "refresh":
		args = []string{"update"}
	case "install":
		if j.Version != "" {
			args = append(args, "--allow-downgrades", "install", j.Name+"="+j.Version)
		} else {
			args = append(args, "install", j.Name)
		}
	case "external":
		file := filepath.Join(m.dir, j.ID+".deb")
		defer os.Remove(file)
		args = append(args, "install", file)
	case "update":
		args = append(args, "install", "--only-upgrade", j.Name)
	case "reinstall":
		args = append(args, "install", "--reinstall", j.Name)
	case "change":
		args = append(args, "--allow-downgrades", "install", j.Name+"="+j.Version)
	case "remove":
		program = "/usr/bin/dpkg"
		args = []string{"--remove", j.Name}
	default:
		return storage.Failed("invalid_request")
	}
	if j.Action != "refresh" && protected(ctx, j.Name) {
		return storage.Failed("package_protected")
	}
	// PID 1 runs apt outside the restricted agent's read-only system mount namespace.
	command := []string{"--wait", "--pipe", "--collect", "--quiet", "--unit=satronix-package-" + j.ID, "--setenv=DEBIAN_FRONTEND=noninteractive", "--setenv=LC_ALL=C", program}
	command = append(command, args...)
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", command...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return storage.Failed("package_operation_failed")
	}
	if j.Action == "install" || j.Action == "external" {
		_, err := m.db.Exec(`INSERT OR IGNORE INTO managed VALUES(?)`, j.Name)
		if err != nil {
			return storage.Failed("package_operation_failed")
		}
	}
	return nil
}
