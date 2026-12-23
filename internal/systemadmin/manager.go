package systemadmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type ObservedTime struct {
	Timezone        string
	Timezones       []string
	NTPEnabled      bool
	NTPSynchronized bool
	NTPServers      []string
	SystemTime      string
}

type Backend interface {
	ObserveServices(ctx context.Context) ServiceStates
	ObservePeers(ctx context.Context, ports map[int]string) []ConnectedClient
	SSHRuntime(ctx context.Context) (installed, enabled, active bool, port int)
	ApplySSH(ctx context.Context, enabled bool, configContent string, prevContent string, prevPresent bool) error
	ObserveTime(ctx context.Context) (ObservedTime, error)
	ApplyTime(ctx context.Context, req TimeRequest, configContent string) error
	ObserveExternalDevices(ctx context.Context) ([]ExternalDevice, error)
	ReadFile(path string) ([]byte, bool, error)
}

type Manager struct {
	mu      sync.Mutex
	db      *sql.DB
	backend Backend
	state   State
}

func Open(stateDir string, backend Backend) (*Manager, error) {
	dir := filepath.Join(stateDir, "system")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "system.sqlite")
	file, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	_ = file.Close()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	m := &Manager{
		db:      db,
		backend: backend,
		state:   EmptyState(),
	}
	if err := m.load(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return m, nil
}

func (m *Manager) Close() error {
	return m.db.Close()
}

func (m *Manager) load() error {
	_, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS system_state (id INTEGER PRIMARY KEY CHECK(id=1), current BLOB NOT NULL)`)
	if err != nil {
		return err
	}
	var raw []byte
	err = m.db.QueryRow(`SELECT current FROM system_state WHERE id=1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		m.state = EmptyState()
		encoded, _ := json.Marshal(m.state)
		_, err = m.db.Exec(`INSERT INTO system_state(id, current) VALUES(1, ?)`, encoded)
		return err
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &m.state); err != nil {
		return err
	}
	if m.state.SSHPort <= 0 || m.state.SSHPort > 65535 {
		m.state.SSHPort = DefaultSSHPort
	}
	if m.state.NTPServers == nil {
		m.state.NTPServers = []string{}
	}
	return nil
}

func (m *Manager) persistLocked() error {
	raw, err := json.Marshal(m.state)
	if err != nil {
		return err
	}
	_, err = m.db.Exec(`UPDATE system_state SET current=? WHERE id=1`, raw)
	return err
}

func (m *Manager) ActiveSSHPort(ctx context.Context) int {
	_, _, _, port := m.backend.SSHRuntime(ctx)
	if port > 0 && port <= 65535 {
		return port
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.SSHPort > 0 {
		return m.state.SSHPort
	}
	return DefaultSSHPort
}

func (m *Manager) Overview(ctx context.Context) Overview {
	services := m.backend.ObserveServices(ctx)
	sshPort := m.ActiveSSHPort(ctx)
	ports := map[int]string{
		sshPort: "ssh",
		445:     "smb",
		2222:    "sftp",
	}
	clients := m.backend.ObservePeers(ctx, ports)
	var secSummary *SecurityAlertSummary
	if obs, ok := m.backend.(interface{ ObserveSecurity() *SecurityAlertSummary }); ok {
		secSummary = obs.ObserveSecurity()
	}
	alerts := []SystemAlert{}
	if obs, ok := m.backend.(interface{ ObserveAlerts(context.Context) []SystemAlert }); ok {
		alerts = append(alerts, obs.ObserveAlerts(ctx)...)
	}
	m.mu.Lock()
	sshIssue := m.sshIssueLocked()
	timeIssue := m.timeIssueLocked()
	m.mu.Unlock()
	if sshIssue != "" {
		alerts = append(alerts, SystemAlert{
			ID:       "conflict-ssh",
			Severity: "warning",
			Category: "system",
			Title:    "SSH 설정 파일 외부 변경 감지",
			Detail:   sshIssue,
			Href:     "#/connectivity/terminal",
		})
	}
	if timeIssue != "" {
		alerts = append(alerts, SystemAlert{
			ID:       "conflict-time",
			Severity: "warning",
			Category: "system",
			Title:    "시간 동기화 설정 파일 외부 변경 감지",
			Detail:   timeIssue,
			Href:     "#/system/region",
		})
	}
	return Overview{
		Services: services,
		Clients:  clients,
		Security: secSummary,
		Alerts:   alerts,
	}
}

func (m *Manager) SSH(ctx context.Context) SSHStatus {
	installed, enabled, active, observedPort := m.backend.SSHRuntime(ctx)
	m.mu.Lock()
	sshIssue := m.sshIssueLocked()
	port := m.state.SSHPort
	m.mu.Unlock()

	if observedPort > 0 && observedPort <= 65535 {
		port = observedPort
	}
	sessions := m.backend.ObservePeers(ctx, map[int]string{port: "ssh"})
	return SSHStatus{
		Available:     true,
		Installed:     installed,
		Enabled:       enabled,
		Active:        active,
		Port:          port,
		Sessions:      sessions,
		Conflict:      sshIssue != "",
		ConflictIssue: sshIssue,
	}
}

func (m *Manager) sshIssueLocked() string {
	actual, actualPresent, err := m.backend.ReadFile(ManagedSSHPath)
	if err != nil {
		return err.Error()
	}
	return ConfigurationDifference(ManagedSSHPath, m.state.ExpectedSSHSet, m.state.ExpectedSSH, actualPresent, actual)
}

func (m *Manager) ApplySSH(ctx context.Context, req SSHRequest) (SSHStatus, error) {
	if err := req.Validate(); err != nil {
		return SSHStatus{}, err
	}
	installed, _, _, _ := m.backend.SSHRuntime(ctx)
	if !installed {
		return SSHStatus{}, storage.Failed("ssh_unavailable")
	}

	m.mu.Lock()
	if issue := m.sshIssueLocked(); issue != "" {
		m.mu.Unlock()
		return SSHStatus{}, storage.Failed("ssh_config_changed")
	}
	prevActual, prevPresent, err := m.backend.ReadFile(ManagedSSHPath)
	if err != nil {
		m.mu.Unlock()
		return SSHStatus{}, storage.Failed("ssh_apply_failed")
	}

	nextContent := RenderSSHConfig(req.Port)
	if err := m.backend.ApplySSH(ctx, req.Enabled, nextContent, string(prevActual), prevPresent); err != nil {
		m.mu.Unlock()
		return SSHStatus{}, err
	}
	m.state.SSHPort = req.Port
	m.state.ExpectedSSH = nextContent
	m.state.ExpectedSSHSet = true
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return SSHStatus{}, storage.Failed("ssh_apply_failed")
	}
	m.mu.Unlock()

	return m.SSH(ctx), nil
}

func (m *Manager) timeIssueLocked() string {
	actual, actualPresent, err := m.backend.ReadFile(ManagedTimesyncdPath)
	if err != nil {
		return err.Error()
	}
	return ConfigurationDifference(ManagedTimesyncdPath, m.state.ExpectedTimeSet, m.state.ExpectedTime, actualPresent, actual)
}

func (m *Manager) Time(ctx context.Context) (TimeStatus, error) {
	obs, err := m.backend.ObserveTime(ctx)
	if err != nil {
		return TimeStatus{Available: false}, err
	}
	m.mu.Lock()
	issue := m.timeIssueLocked()
	ntpServers := slices.Clone(obs.NTPServers)
	if len(ntpServers) == 0 && len(m.state.NTPServers) > 0 {
		ntpServers = slices.Clone(m.state.NTPServers)
	}
	m.mu.Unlock()

	return TimeStatus{
		Available:       true,
		Timezone:        obs.Timezone,
		Timezones:       obs.Timezones,
		NTPEnabled:      obs.NTPEnabled,
		NTPSynchronized: obs.NTPSynchronized,
		NTPServers:      ntpServers,
		SystemTime:      obs.SystemTime,
		Conflict:        issue != "",
		ConflictIssue:   issue,
	}, nil
}

func (m *Manager) ApplyTime(ctx context.Context, req TimeRequest) (TimeStatus, error) {
	norm, err := req.Normalized()
	if err != nil {
		return TimeStatus{}, err
	}
	obs, err := m.backend.ObserveTime(ctx)
	if err != nil {
		return TimeStatus{}, err
	}
	if len(obs.Timezones) > 0 && !slices.Contains(obs.Timezones, norm.Timezone) {
		return TimeStatus{}, storage.Failed("invalid_timezone")
	}

	m.mu.Lock()
	if issue := m.timeIssueLocked(); issue != "" {
		m.mu.Unlock()
		return TimeStatus{}, storage.Failed("time_config_changed")
	}
	nextContent := RenderTimesyncdConfig(norm.NTPServers)
	if err := m.backend.ApplyTime(ctx, norm, nextContent); err != nil {
		m.mu.Unlock()
		return TimeStatus{}, err
	}
	m.state.NTPServers = slices.Clone(norm.NTPServers)
	m.state.ExpectedTime = nextContent
	m.state.ExpectedTimeSet = true
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return TimeStatus{}, storage.Failed("time_apply_failed")
	}
	m.mu.Unlock()

	return m.Time(ctx)
}

func (m *Manager) ExternalDevices(ctx context.Context) (ExternalDevicesSnapshot, error) {
	devices, err := m.backend.ObserveExternalDevices(ctx)
	if err != nil {
		return ExternalDevicesSnapshot{Available: false, Devices: []ExternalDevice{}}, err
	}
	return ExternalDevicesSnapshot{Available: true, Devices: devices}, nil
}

type externalUnmountBackend interface {
	UnmountExternalDevice(context.Context, UnmountDeviceRequest) error
}

func (m *Manager) UnmountExternalDevice(ctx context.Context, req UnmountDeviceRequest) (ExternalDevicesSnapshot, error) {
	if err := req.Validate(); err != nil {
		return ExternalDevicesSnapshot{}, err
	}
	unmounter, ok := m.backend.(externalUnmountBackend)
	if !ok {
		return ExternalDevicesSnapshot{}, storage.Failed("system_unavailable")
	}
	if err := unmounter.UnmountExternalDevice(ctx, req); err != nil {
		return ExternalDevicesSnapshot{}, err
	}
	return m.ExternalDevices(ctx)
}

type LogBackend interface {
	ObserveLogs(ctx context.Context, q LogQuery) ([]LogEntry, bool, error)
}

func (m *Manager) Logs(ctx context.Context, q LogQuery) (LogsSnapshot, error) {
	norm, err := q.Normalized()
	if err != nil {
		return LogsSnapshot{}, err
	}
	obs, ok := m.backend.(LogBackend)
	if !ok {
		return LogsSnapshot{
			Available:  false,
			Source:     norm.Source,
			Level:      norm.Level,
			Limit:      norm.Limit,
			Sources:    AllowedLogSources(),
			Entries:    []LogEntry{},
			ObservedAt: time.Now().UTC(),
		}, storage.Failed("logs_unavailable")
	}
	entries, truncated, err := obs.ObserveLogs(ctx, norm)
	if err != nil {
		return LogsSnapshot{
			Available:  false,
			Source:     norm.Source,
			Level:      norm.Level,
			Limit:      norm.Limit,
			Sources:    AllowedLogSources(),
			Entries:    []LogEntry{},
			ObservedAt: time.Now().UTC(),
		}, err
	}
	if entries == nil {
		entries = []LogEntry{}
	}
	return LogsSnapshot{
		Available:  true,
		Source:     norm.Source,
		Level:      norm.Level,
		Limit:      norm.Limit,
		Sources:    AllowedLogSources(),
		Entries:    entries,
		Truncated:  truncated,
		ObservedAt: time.Now().UTC(),
	}, nil
}

// Reset restores default SSH/time settings and clears SatronixOS-managed drop-in overrides.
func (m *Manager) Reset(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.backend != nil {
		_ = m.backend.ApplySSH(ctx, true, "", "", false)
		_, _ = m.backend.ObserveTime(ctx)
	}
	_ = os.Remove(ManagedSSHPath)
	_ = os.Remove(ManagedTimesyncdPath)
	m.state = EmptyState()
	return m.persistLocked()
}
