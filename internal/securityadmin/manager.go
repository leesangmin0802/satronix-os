package securityadmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type Backend interface {
	ToolInstalled(ctx context.Context, pkg string) bool
	ReadFile(path string) ([]byte, bool, error)
	FileExists(path string) bool
	WriteUpdatesConf(content string) error
	RunLynis(ctx context.Context) (string, error)
	RunDebsecan(ctx context.Context, suite string) (detail string, onlyFixed string, err error)
	RunAPTUpdate(ctx context.Context) error
	SimulateUpgrade(ctx context.Context) (string, error)
	ApplySecurityUpdates(ctx context.Context) error
	ScheduleReboot(delay time.Duration)
}

type persistedAuditState struct {
	LastRunAt *time.Time     `json:"lastRunAt,omitempty"`
	LastError string         `json:"lastError,omitempty"`
	Lynis     LynisReport    `json:"lynis"`
	Debsecan  DebsecanReport `json:"debsecan"`
}

type persistedUpdatesState struct {
	Policy        UpdatesPolicy `json:"policy"`
	ManagedHash   string        `json:"managedHash,omitempty"`
	ManagedBody   string        `json:"managedBody,omitempty"`
	LastCheckAt   *time.Time    `json:"lastCheckAt,omitempty"`
	LastAppliedAt *time.Time    `json:"lastAppliedAt,omitempty"`
	LastError     string        `json:"lastError,omitempty"`
	Packages      []UpdatePackage `json:"packages,omitempty"`
}

type Manager struct {
	mu           sync.Mutex
	db           *sql.DB
	backend      Backend
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	auditState   persistedAuditState
	updatesState persistedUpdatesState
	auditRunning bool
	auditTarget  string
	auditRev     int
	updatesBusy  bool
	updatesAct   string
	updatesPct   int
	updatesStage string
	updatesRev   int
}

func Open(ctx context.Context, stateDir string, backend Backend) (*Manager, error) {
	if backend == nil {
		backend = LinuxBackend{}
	}
	dir := filepath.Join(stateDir, "security")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "security.sqlite"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, err
	}
	mctx, cancel := context.WithCancel(ctx)
	m := &Manager{
		db:         db,
		backend:    backend,
		ctx:        mctx,
		cancel:     cancel,
		auditRev:   1,
		updatesRev: 1,
		auditState: persistedAuditState{
			Lynis:    LynisReport{Warnings: []LynisFinding{}, Suggestions: []LynisFinding{}},
			Debsecan: DebsecanReport{Findings: []DebsecanFinding{}},
		},
		updatesState: persistedUpdatesState{
			Policy:   UpdatesPolicy{RebootTime: DefaultRebootTime},
			Packages: []UpdatePackage{},
		},
	}
	if err := m.loadPersisted(); err != nil {
		_ = db.Close()
		cancel()
		return nil, err
	}
	// Populate initial pending package cache if available without blocking startup on network.
	if len(m.updatesState.Packages) == 0 {
		if raw, err := backend.SimulateUpgrade(mctx); err == nil {
			m.updatesState.Packages = ParseAPTUpgradeSimulation(raw)
		}
	}
	return m, nil
}

func (m *Manager) Close() error {
	m.cancel()
	m.wg.Wait()
	return m.db.Close()
}

func (m *Manager) loadPersisted() error {
	var raw string
	err := m.db.QueryRow(`SELECT value FROM kv WHERE key = 'audit'`).Scan(&raw)
	if err == nil && raw != "" {
		if err := json.Unmarshal([]byte(raw), &m.auditState); err != nil {
			return err
		}
	}
	raw = ""
	err = m.db.QueryRow(`SELECT value FROM kv WHERE key = 'updates'`).Scan(&raw)
	if err == nil && raw != "" {
		if err := json.Unmarshal([]byte(raw), &m.updatesState); err != nil {
			return err
		}
	}
	if m.auditState.Lynis.Warnings == nil {
		m.auditState.Lynis.Warnings = []LynisFinding{}
	}
	if m.auditState.Lynis.Suggestions == nil {
		m.auditState.Lynis.Suggestions = []LynisFinding{}
	}
	if m.auditState.Debsecan.Findings == nil {
		m.auditState.Debsecan.Findings = []DebsecanFinding{}
	}
	if m.updatesState.Policy.RebootTime == "" {
		m.updatesState.Policy.RebootTime = DefaultRebootTime
	}
	if m.updatesState.Packages == nil {
		m.updatesState.Packages = []UpdatePackage{}
	}
	return nil
}

func (m *Manager) persistLocked() error {
	auditRaw, err := json.Marshal(m.auditState)
	if err != nil {
		return err
	}
	updatesRaw, err := json.Marshal(m.updatesState)
	if err != nil {
		return err
	}
	if _, err := m.db.Exec(`INSERT INTO kv(key,value) VALUES('audit',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(auditRaw)); err != nil {
		return err
	}
	_, err = m.db.Exec(`INSERT INTO kv(key,value) VALUES('updates',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(updatesRaw))
	return err
}

func (m *Manager) AuditSnapshot(ctx context.Context) AuditSnapshot {
	lynisOK := m.backend.ToolInstalled(ctx, "lynis")
	debsecanOK := m.backend.ToolInstalled(ctx, "debsecan")

	m.mu.Lock()
	defer m.mu.Unlock()
	return AuditSnapshot{
		Available:         true,
		LynisInstalled:    lynisOK,
		DebsecanInstalled: debsecanOK,
		Running:           m.auditRunning,
		RunningTarget:     m.auditTarget,
		LastRunAt:         m.auditState.LastRunAt,
		LastError:         m.auditState.LastError,
		Lynis:             m.auditState.Lynis,
		Debsecan:          m.auditState.Debsecan,
		Revision:          m.auditRev,
	}
}

func (m *Manager) RunAudit(ctx context.Context, target AuditTarget) (AuditSnapshot, error) {
	if target == "" {
		target = TargetAll
	}
	needLynis := target == TargetAll || target == TargetLynis
	needDebsecan := target == TargetAll || target == TargetDebsecan

	lynisOK := m.backend.ToolInstalled(ctx, "lynis")
	debsecanOK := m.backend.ToolInstalled(ctx, "debsecan")
	if needLynis && !lynisOK {
		return AuditSnapshot{}, storage.Failed("lynis_not_installed")
	}
	if needDebsecan && !debsecanOK {
		return AuditSnapshot{}, storage.Failed("debsecan_not_installed")
	}

	m.mu.Lock()
	if m.auditRunning {
		m.mu.Unlock()
		return AuditSnapshot{}, storage.Failed("security_audit_busy")
	}
	m.auditRunning = true
	m.auditTarget = string(target)
	m.auditState.LastError = ""
	m.auditRev++
	m.mu.Unlock()

	m.wg.Add(1)
	go m.executeAudit(needLynis, needDebsecan)
	return m.AuditSnapshot(ctx), nil
}

func (m *Manager) executeAudit(runLynis, runDebsecan bool) {
	defer m.wg.Done()
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Minute)
	defer cancel()

	var firstErr string
	now := time.Now().UTC()

	var newLynis *LynisReport
	if runLynis {
		raw, err := m.backend.RunLynis(ctx)
		if err != nil {
			log.Printf("lynis audit failed: %v", err)
			firstErr = "lynis_failed"
		} else {
			parsed := ParseLynisReport(raw, now)
			newLynis = &parsed
		}
	}

	var newDebsecan *DebsecanReport
	if runDebsecan {
		_, _, suite := m.osInfo()
		detail, fixed, err := m.backend.RunDebsecan(ctx, suite)
		if err != nil {
			log.Printf("debsecan audit failed: %v", err)
			if firstErr == "" {
				firstErr = "debsecan_failed"
			}
		} else {
			parsed := ParseDebsecan(detail, fixed, suite, now)
			newDebsecan = &parsed
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.auditRunning = false
	m.auditTarget = ""
	m.auditState.LastRunAt = &now
	m.auditState.LastError = firstErr
	if newLynis != nil {
		m.auditState.Lynis = *newLynis
	}
	if newDebsecan != nil {
		m.auditState.Debsecan = *newDebsecan
	}
	m.auditRev++
	if err := m.persistLocked(); err != nil {
		log.Printf("security audit persist failed: %v", err)
	}
}

func (m *Manager) osInfo() (string, string, string) {
	raw, ok, err := m.backend.ReadFile(OSReleasePath)
	if err != nil || !ok {
		return "Debian GNU/Linux", "13", "trixie"
	}
	return ParseOSRelease(string(raw))
}

func (m *Manager) detectConfigConflictLocked() (conflict bool, issue, diff string) {
	if m.updatesState.ManagedHash == "" {
		return false, "", ""
	}
	raw, exists, err := m.backend.ReadFile(ManagedUpdatesConfPath)
	if err != nil {
		return true, ManagedUpdatesConfPath + " · 읽기 오류", ""
	}
	if !exists {
		return true, ManagedUpdatesConfPath + " · 파일 삭제됨", SimpleDiff(m.updatesState.ManagedBody, "")
	}
	if sha256Hex(raw) != m.updatesState.ManagedHash {
		return true, ManagedUpdatesConfPath + " · 외부 수정됨", SimpleDiff(m.updatesState.ManagedBody, string(raw))
	}
	return false, "", ""
}

func (m *Manager) UpdatesSnapshot(ctx context.Context) UpdatesSnapshot {
	osName, osVersion, codename := m.osInfo()
	unattendedOK := m.backend.ToolInstalled(ctx, "unattended-upgrades")
	rebootRequired := m.backend.FileExists(RebootRequiredPath)
	var rebootPkgs []string
	if rebootRequired {
		if raw, ok, err := m.backend.ReadFile(RebootRequiredPkgsPath); err == nil && ok {
			rebootPkgs = ParseRebootPackages(string(raw))
		}
	}
	if rebootPkgs == nil {
		rebootPkgs = []string{}
	}
	var unattendedLog string
	if raw, ok, err := m.backend.ReadFile(UnattendedLogPath); err == nil && ok {
		unattendedLog = TailLogLines(string(raw), 12)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	conflict, issue, diff := m.detectConfigConflictLocked()
	pkgs := make([]UpdatePackage, len(m.updatesState.Packages))
	copy(pkgs, m.updatesState.Packages)
	secCount := 0
	for _, p := range pkgs {
		if p.Security {
			secCount++
		}
	}

	return UpdatesSnapshot{
		Available:            true,
		OSName:               osName,
		OSVersion:            osVersion,
		Codename:             codename,
		Architecture:         runtime.GOARCH,
		UnattendedInstalled:  unattendedOK,
		Policy:               m.updatesState.Policy,
		PendingCount:         len(pkgs),
		SecurityPendingCount: secCount,
		Packages:             pkgs,
		RebootRequired:       rebootRequired,
		RebootPackages:       rebootPkgs,
		LastCheckAt:          m.updatesState.LastCheckAt,
		LastAppliedAt:        m.updatesState.LastAppliedAt,
		LastUnattendedLog:    unattendedLog,
		Busy:                 m.updatesBusy,
		BusyAction:           m.updatesAct,
		ProgressPercent:      m.updatesPct,
		ProgressStage:        m.updatesStage,
		LastError:            m.updatesState.LastError,
		ConfigConflict:       conflict,
		ConfigIssue:          issue,
		ConfigDiff:           diff,
		Revision:             m.updatesRev,
	}
}

func (m *Manager) SetUpdatesPolicy(ctx context.Context, req UpdatesPolicy) (UpdatesSnapshot, error) {
	norm, err := req.Normalized()
	if err != nil {
		return UpdatesSnapshot{}, err
	}
	if !m.backend.ToolInstalled(ctx, "unattended-upgrades") {
		return UpdatesSnapshot{}, storage.Failed("unattended_upgrades_not_installed")
	}

	m.mu.Lock()
	if m.updatesBusy {
		m.mu.Unlock()
		return UpdatesSnapshot{}, storage.Failed("security_updates_busy")
	}
	if conflict, _, _ := m.detectConfigConflictLocked(); conflict {
		m.mu.Unlock()
		return UpdatesSnapshot{}, storage.Failed("security_updates_config_changed")
	}
	body := RenderUpdatesConf(norm)
	if err := m.backend.WriteUpdatesConf(body); err != nil {
		m.mu.Unlock()
		return UpdatesSnapshot{}, storage.Failed("security_updates_write_failed")
	}
	m.updatesState.Policy = norm
	m.updatesState.ManagedBody = body
	m.updatesState.ManagedHash = sha256Hex([]byte(body))
	m.updatesState.LastError = ""
	m.updatesRev++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return UpdatesSnapshot{}, err
	}
	m.mu.Unlock()
	return m.UpdatesSnapshot(ctx), nil
}

func (m *Manager) setUpdatesProgress(pct int, stage string) {
	m.mu.Lock()
	if m.updatesBusy {
		m.updatesPct = pct
		m.updatesStage = stage
		m.updatesRev++
	}
	m.mu.Unlock()
}

func (m *Manager) CheckUpdates(ctx context.Context) (UpdatesSnapshot, error) {
	m.mu.Lock()
	if m.updatesBusy {
		m.mu.Unlock()
		return UpdatesSnapshot{}, storage.Failed("security_updates_busy")
	}
	m.updatesBusy = true
	m.updatesAct = "check"
	m.updatesPct = 18
	m.updatesStage = "apt_update"
	m.updatesState.LastError = ""
	m.updatesRev++
	m.mu.Unlock()

	m.wg.Add(1)
	go m.executeCheckUpdates()
	return m.UpdatesSnapshot(ctx), nil
}

func (m *Manager) executeCheckUpdates() {
	defer m.wg.Done()
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Minute)
	defer cancel()

	var errCode string
	var pkgs []UpdatePackage
	if err := m.backend.RunAPTUpdate(ctx); err != nil {
		log.Printf("apt-get update failed: %v", err)
		errCode = "apt_update_failed"
	} else {
		m.setUpdatesProgress(72, "simulate")
		raw, simErr := m.backend.SimulateUpgrade(ctx)
		if simErr != nil {
			log.Printf("apt-get -s dist-upgrade failed: %v", simErr)
			errCode = "apt_simulate_failed"
		} else {
			pkgs = ParseAPTUpgradeSimulation(raw)
		}
	}

	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updatesBusy = false
	m.updatesAct = ""
	m.updatesPct = 0
	m.updatesStage = ""
	m.updatesState.LastCheckAt = &now
	m.updatesState.LastError = errCode
	if pkgs != nil {
		m.updatesState.Packages = pkgs
	}
	m.updatesRev++
	if err := m.persistLocked(); err != nil {
		log.Printf("security updates check persist failed: %v", err)
	}
}

func (m *Manager) ApplySecurityUpdates(ctx context.Context) (UpdatesSnapshot, error) {
	if !m.backend.ToolInstalled(ctx, "unattended-upgrades") {
		return UpdatesSnapshot{}, storage.Failed("unattended_upgrades_not_installed")
	}
	m.mu.Lock()
	if m.updatesBusy {
		m.mu.Unlock()
		return UpdatesSnapshot{}, storage.Failed("security_updates_busy")
	}
	if conflict, _, _ := m.detectConfigConflictLocked(); conflict {
		m.mu.Unlock()
		return UpdatesSnapshot{}, storage.Failed("security_updates_config_changed")
	}
	m.updatesBusy = true
	m.updatesAct = "apply"
	m.updatesPct = 14
	m.updatesStage = "apt_update"
	m.updatesState.LastError = ""
	m.updatesRev++
	m.mu.Unlock()

	m.wg.Add(1)
	go m.executeApplySecurityUpdates()
	return m.UpdatesSnapshot(ctx), nil
}

func (m *Manager) executeApplySecurityUpdates() {
	defer m.wg.Done()
	ctx, cancel := context.WithTimeout(m.ctx, 12*time.Minute)
	defer cancel()

	var errCode string
	var pkgs []UpdatePackage
	_ = m.backend.RunAPTUpdate(ctx)
	m.setUpdatesProgress(48, "installing")
	if err := m.backend.ApplySecurityUpdates(ctx); err != nil {
		log.Printf("unattended-upgrade failed: %v", err)
		errCode = "security_updates_apply_failed"
	} else {
		m.setUpdatesProgress(86, "verifying")
		if raw, simErr := m.backend.SimulateUpgrade(ctx); simErr == nil {
			pkgs = ParseAPTUpgradeSimulation(raw)
		}
	}

	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updatesBusy = false
	m.updatesAct = ""
	m.updatesPct = 0
	m.updatesStage = ""
	m.updatesState.LastError = errCode
	if errCode == "" {
		m.updatesState.LastAppliedAt = &now
	}
	if pkgs != nil {
		m.updatesState.Packages = pkgs
	}
	m.updatesRev++
	if err := m.persistLocked(); err != nil {
		log.Printf("security updates apply persist failed: %v", err)
	}
}

func (m *Manager) RebootSystem(ctx context.Context) error {
	m.mu.Lock()
	if m.updatesBusy {
		m.mu.Unlock()
		return storage.Failed("security_updates_busy")
	}
	m.mu.Unlock()
	m.backend.ScheduleReboot(1500 * time.Millisecond)
	return nil
}

// DashboardSummary returns lightweight security & reboot indicators for the dashboard overview.
func (m *Manager) DashboardSummary() Summary {
	rebootRequired := m.backend.FileExists(RebootRequiredPath)
	var rebootPkgs []string
	if rebootRequired {
		if raw, ok, err := m.backend.ReadFile(RebootRequiredPkgsPath); err == nil && ok {
			rebootPkgs = ParseRebootPackages(string(raw))
		}
	}
	if rebootPkgs == nil {
		rebootPkgs = []string{}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	secCount := 0
	for _, p := range m.updatesState.Packages {
		if p.Security {
			secCount++
		}
	}
	var score *int
	if m.auditState.Lynis.Available {
		v := m.auditState.Lynis.HardeningIndex
		score = &v
	}
	return Summary{
		RebootRequired:       rebootRequired,
		RebootPackages:       rebootPkgs,
		SecurityPendingCount: secCount,
		FixableCVECount:      m.auditState.Debsecan.FixableCVEs,
		LynisWarnings:        m.auditState.Lynis.WarningCount,
		LynisScore:           score,
	}
}

// Reset removes SatronixOS-managed security update configuration and cached audit state.
func (m *Manager) Reset(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.auditRunning || m.updatesBusy {
		return storage.Failed("security_updates_busy")
	}
	_ = os.Remove(ManagedUpdatesConfPath)
	m.auditState = persistedAuditState{
		Lynis:    LynisReport{Warnings: []LynisFinding{}, Suggestions: []LynisFinding{}},
		Debsecan: DebsecanReport{Findings: []DebsecanFinding{}},
	}
	m.updatesState = persistedUpdatesState{
		Policy:   UpdatesPolicy{RebootTime: DefaultRebootTime},
		Packages: []UpdatePackage{},
	}
	m.auditRev++
	m.updatesRev++
	return m.persistLocked()
}
