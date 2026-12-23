package networkadmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type ObservedHost struct {
	Hostname       string
	DefaultGateway string
	DNSServers     []string
	Interfaces     []InterfaceInfo
}

type TrafficBackend interface {
	ApplyTraffic(ctx context.Context, commands [][]string) error
}

type Backend interface {
	Observe(ctx context.Context) (ObservedHost, error)
	ReadFile(path string) ([]byte, bool, error)
	ValidateNetplan(ctx context.Context, content string, present bool) error
	ApplyNetplan(ctx context.Context, content string, present bool) error
	MDNSStatus(ctx context.Context) (installed bool, active bool)
	ApplyMDNS(ctx context.Context, enabled bool, configContent, dropInContent string) error
}

type pendingRecord struct {
	Interface       string          `json:"interface"`
	Mode            string          `json:"mode"`
	PreviousMode    string          `json:"previousMode"`
	TargetAddress   string          `json:"targetAddress,omitempty"`
	AppliedAt       time.Time       `json:"appliedAt"`
	Deadline        time.Time       `json:"deadline"`
	PreviousState   State           `json:"previousState"`
	PreviousContent string          `json:"previousContent"`
	PreviousPresent bool            `json:"previousPresent"`
	NextState       State           `json:"nextState"`
	NextContent     string          `json:"nextContent"`
	NextPresent     bool            `json:"nextPresent"`
}

type Manager struct {
	mu                 sync.Mutex
	db                 *sql.DB
	backend            Backend
	state              State
	pending            *pendingRecord
	applying           bool
	lastError          string
	lastRollbackReason string
	revision           uint64
	rollbackTimer      *time.Timer
	rollbackTimeout    time.Duration
	applyDelay         time.Duration
	now                func() time.Time
	ctx                context.Context
	cancel             context.CancelFunc
	wg                 sync.WaitGroup
}

func Open(ctx context.Context, stateDir string, backend Backend) (*Manager, error) {
	dir := filepath.Join(stateDir, "network")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "network.sqlite")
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

	runCtx, cancel := context.WithCancel(ctx)
	m := &Manager{
		db:              db,
		backend:         backend,
		state:           EmptyState(),
		rollbackTimeout: RollbackTimeout,
		applyDelay:      ApplyDelay,
		now:             func() time.Time { return time.Now().UTC() },
		ctx:             runCtx,
		cancel:          cancel,
		revision:        1,
	}
	if err := m.load(runCtx); err != nil {
		cancel()
		_ = db.Close()
		return nil, err
	}
	return m, nil
}

func (m *Manager) Close() error {
	m.mu.Lock()
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	m.mu.Unlock()
	m.cancel()
	m.wg.Wait()
	return m.db.Close()
}

func (m *Manager) load(ctx context.Context) error {
	_, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS network_state (id INTEGER PRIMARY KEY CHECK(id=1), current BLOB NOT NULL, pending BLOB)`)
	if err != nil {
		return err
	}
	var currentRaw, pendingRaw []byte
	err = m.db.QueryRow(`SELECT current, pending FROM network_state WHERE id=1`).Scan(&currentRaw, &pendingRaw)
	if errors.Is(err, sql.ErrNoRows) {
		m.state = EmptyState()
		// Sync initial MDNS config on Linux if avahi-daemon is already installed and not externally configured.
		if m.backend != nil {
			if installed, _ := m.backend.MDNSStatus(ctx); installed {
				cfg := RenderAvahiConfig(m.state.MDNS.Hostname)
				dropIn := RenderAvahiDropIn()
				if err := m.backend.ApplyMDNS(ctx, m.state.MDNS.Enabled, cfg, dropIn); err != nil {
					log.Printf("network mDNS initial sync skipped: %v", err)
				} else {
					m.state.ExpectedAvahi = cfg
					m.state.ExpectedAvahiSet = true
					m.state.ExpectedDropIn = dropIn
					m.state.ExpectedDropInSet = true
				}
			}
		}
		encoded, _ := json.Marshal(m.state)
		_, err = m.db.Exec(`INSERT INTO network_state(id, current) VALUES(1, ?)`, encoded)
		return err
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(currentRaw, &m.state); err != nil {
		return err
	}
	if m.state.Interfaces == nil {
		m.state.Interfaces = map[string]InterfaceConfig{}
	}
	if m.state.TrafficRules == nil {
		m.state.TrafficRules = []TrafficRule{}
	}
	if err := validateState(m.state); err != nil {
		return err
	}
	if len(m.state.TrafficRules) > 0 {
		_ = m.applyTrafficForInterfacesLocked(ctx, m.state.TrafficRules, nil)
	}
	if len(pendingRaw) > 0 {
		var pending pendingRecord
		if err := json.Unmarshal(pendingRaw, &pending); err != nil {
			return err
		}
		m.pending = &pending
		remaining := pending.Deadline.Sub(m.now())
		if remaining <= 0 {
			m.executeRollbackLocked(ctx, "timeout")
		} else {
			m.armTimerLocked(remaining)
		}
	}
	return nil
}

func (m *Manager) persistLocked() error {
	currentRaw, err := json.Marshal(m.state)
	if err != nil {
		return err
	}
	var pendingRaw []byte
	if m.pending != nil {
		pendingRaw, err = json.Marshal(m.pending)
		if err != nil {
			return err
		}
	}
	_, err = m.db.Exec(`UPDATE network_state SET current=?, pending=? WHERE id=1`, currentRaw, pendingRaw)
	return err
}

func (m *Manager) netplanIssueLocked() string {
	actual, actualPresent, err := m.backend.ReadFile(ManagedNetplanPath)
	if err != nil {
		return err.Error()
	}
	return ConfigurationDifference(ManagedNetplanPath, m.state.ExpectedNetplanSet, m.state.ExpectedNetplan, actualPresent, actual)
}

func (m *Manager) avahiIssueLocked() string {
	actualCfg, cfgPresent, err := m.backend.ReadFile(ManagedAvahiPath)
	if err != nil {
		return err.Error()
	}
	if diff := ConfigurationDifference(ManagedAvahiPath, m.state.ExpectedAvahiSet, m.state.ExpectedAvahi, cfgPresent, actualCfg); diff != "" {
		return diff
	}
	actualDrop, dropPresent, err := m.backend.ReadFile(ManagedAvahiDropIn)
	if err != nil {
		return err.Error()
	}
	return ConfigurationDifference(ManagedAvahiDropIn, m.state.ExpectedDropInSet, m.state.ExpectedDropIn, dropPresent, actualDrop)
}

func (m *Manager) Snapshot(ctx context.Context) (Snapshot, error) {
	observed, err := m.backend.Observe(ctx)
	if err != nil {
		return Snapshot{Available: false}, err
	}
	installed, active := m.backend.MDNSStatus(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()

	netplanIssue := ""
	if !m.applying {
		netplanIssue = m.netplanIssueLocked()
	}
	avahiIssue := m.avahiIssueLocked()

	interfaces := make([]InterfaceInfo, 0, len(observed.Interfaces))
	for _, iface := range observed.Interfaces {
		cfg, ok := m.state.Interfaces[iface.Name]
		if !ok {
			cfg = InterfaceConfig{Name: iface.Name, Mode: ModeDHCP}
		} else {
			cfg.DNS = slices.Clone(cfg.DNS)
		}
		iface.Mode = cfg.Mode
		iface.Configured = cfg
		interfaces = append(interfaces, iface)
	}

	var pendingView *PendingState
	if m.pending != nil {
		rem := int(m.pending.Deadline.Sub(m.now()).Seconds())
		if rem < 0 {
			rem = 0
		}
		pendingView = &PendingState{
			Interface:        m.pending.Interface,
			Mode:             m.pending.Mode,
			PreviousMode:     m.pending.PreviousMode,
			TargetAddress:    m.pending.TargetAddress,
			AppliedAt:        m.pending.AppliedAt,
			Deadline:         m.pending.Deadline,
			SecondsRemaining: rem,
			Applying:         m.applying,
			LastError:        m.lastError,
		}
	}

	rulesCopy := slices.Clone(m.state.TrafficRules)
	if rulesCopy == nil {
		rulesCopy = []TrafficRule{}
	}
	return Snapshot{
		Available:      true,
		Hostname:       observed.Hostname,
		DefaultGateway: observed.DefaultGateway,
		DNSServers:     observed.DNSServers,
		Interfaces:     interfaces,
		TrafficRules:   rulesCopy,
		MDNS: MDNSStatus{
			Enabled:          m.state.MDNS.Enabled,
			Active:           active,
			Hostname:         m.state.MDNS.Hostname,
			FQDN:             m.state.MDNS.Hostname + ".local",
			PackageInstalled: installed,
			Conflict:         avahiIssue != "",
			ConflictIssue:    avahiIssue,
		},
		Pending:            pendingView,
		NetplanConflict:    netplanIssue != "",
		NetplanIssue:       netplanIssue,
		LastRollbackReason: m.lastRollbackReason,
		Revision:           m.revision,
	}, nil
}

func (m *Manager) ApplyInterface(ctx context.Context, req ApplyInterfaceRequest) (Snapshot, error) {
	cfg, err := req.Normalized()
	if err != nil {
		return Snapshot{}, err
	}
	observed, err := m.backend.Observe(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	found := false
	for _, iface := range observed.Interfaces {
		if iface.Name == cfg.Name {
			found = true
			break
		}
	}
	if !found {
		return Snapshot{}, storage.Failed("network_interface_not_found")
	}

	m.mu.Lock()
	if m.pending != nil || m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_pending_confirmation")
	}
	if issue := m.netplanIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_config_changed")
	}

	prevActual, prevPresent, err := m.backend.ReadFile(ManagedNetplanPath)
	if err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_apply_failed")
	}
	prevState := m.state.Clone()
	prevMode := ModeDHCP
	if existing, ok := prevState.Interfaces[cfg.Name]; ok {
		prevMode = existing.Mode
	}

	nextState := prevState.Clone()
	nextState.Interfaces[cfg.Name] = cfg
	nextContent := RenderNetplan(nextState.Interfaces)
	nextState.ExpectedNetplan = nextContent
	nextState.ExpectedNetplanSet = true

	// Validate candidate netplan before committing pending state or switching live IP.
	if err := m.backend.ValidateNetplan(ctx, nextContent, true); err != nil {
		_ = m.backend.ValidateNetplan(ctx, string(prevActual), prevPresent)
		m.mu.Unlock()
		return Snapshot{}, err
	}

	now := m.now()
	m.pending = &pendingRecord{
		Interface:       cfg.Name,
		Mode:            cfg.Mode,
		PreviousMode:    prevMode,
		TargetAddress:   cfg.Address,
		AppliedAt:       now,
		Deadline:        now.Add(m.rollbackTimeout),
		PreviousState:   prevState,
		PreviousContent: string(prevActual),
		PreviousPresent: prevPresent,
		NextState:       nextState,
		NextContent:     nextContent,
		NextPresent:     true,
	}
	m.state = nextState
	m.applying = true
	m.lastError = ""
	m.lastRollbackReason = ""
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.pending = nil
		m.state = prevState
		m.applying = false
		_ = m.backend.ValidateNetplan(ctx, string(prevActual), prevPresent)
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_apply_failed")
	}
	m.armTimerLocked(m.rollbackTimeout)
	m.wg.Add(1)
	go m.applyPendingAsync(nextContent, true)
	m.mu.Unlock()

	return m.Snapshot(ctx)
}

func (m *Manager) applyPendingAsync(content string, present bool) {
	defer m.wg.Done()
	timer := time.NewTimer(m.applyDelay)
	select {
	case <-m.ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}

	err := m.backend.ApplyNetplan(m.ctx, content, present)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applying = false
	m.revision++
	if err != nil && m.pending != nil {
		m.lastError = storage.ErrorCode(err)
		m.executeRollbackLocked(m.ctx, "apply_failed")
	}
}

func (m *Manager) armTimerLocked(delay time.Duration) {
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
	}
	m.rollbackTimer = time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.pending == nil {
			return
		}
		m.executeRollbackLocked(m.ctx, "timeout")
	})
}

func (m *Manager) Confirm(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_not_pending")
	}
	if m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_applying")
	}
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	m.pending = nil
	m.lastError = ""
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

func (m *Manager) Rollback(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_not_pending")
	}
	if m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_applying")
	}
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	pending := m.pending
	if err := m.backend.ValidateNetplan(ctx, pending.PreviousContent, pending.PreviousPresent); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.state = pending.PreviousState
	m.pending = nil
	m.applying = true
	m.lastRollbackReason = "user"
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.pending = pending
		m.applying = false
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("network_apply_failed")
	}
	m.wg.Add(1)
	go m.rollbackAsync(pending.PreviousContent, pending.PreviousPresent)
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

func (m *Manager) rollbackAsync(content string, present bool) {
	defer m.wg.Done()
	timer := time.NewTimer(m.applyDelay)
	select {
	case <-m.ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}
	if err := m.backend.ApplyNetplan(m.ctx, content, present); err != nil {
		m.mu.Lock()
		m.lastError = storage.ErrorCode(err)
		m.applying = false
		m.revision++
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	m.applying = false
	m.revision++
	m.mu.Unlock()
}

func (m *Manager) executeRollbackLocked(ctx context.Context, reason string) {
	if m.pending == nil {
		return
	}
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	pending := m.pending
	if err := m.backend.ApplyNetplan(ctx, pending.PreviousContent, pending.PreviousPresent); err != nil {
		log.Printf("network rollback failed: %v", err)
		m.lastError = storage.ErrorCode(err)
	}
	m.state = pending.PreviousState
	m.pending = nil
	m.applying = false
	m.lastRollbackReason = reason
	m.revision++
	if err := m.persistLocked(); err != nil {
		log.Printf("network rollback persist failed: %v", err)
	}
}

func (m *Manager) SetMDNS(ctx context.Context, req MDNSRequest) (Snapshot, error) {
	cfg, err := req.Normalized()
	if err != nil {
		return Snapshot{}, err
	}
	installed, _ := m.backend.MDNSStatus(ctx)
	if !installed {
		return Snapshot{}, storage.Failed("mdns_unavailable")
	}

	m.mu.Lock()
	if issue := m.avahiIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("mdns_config_changed")
	}

	avahiContent := RenderAvahiConfig(cfg.Hostname)
	dropInContent := RenderAvahiDropIn()
	if err := m.backend.ApplyMDNS(ctx, cfg.Enabled, avahiContent, dropInContent); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.state.MDNS = cfg
	m.state.ExpectedAvahi = avahiContent
	m.state.ExpectedAvahiSet = true
	m.state.ExpectedDropIn = dropInContent
	m.state.ExpectedDropInSet = true
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("mdns_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

func (m *Manager) applyTrafficForInterfacesLocked(ctx context.Context, rules []TrafficRule, extraInterfaces []string) error {
	tb, ok := m.backend.(TrafficBackend)
	if !ok {
		return nil
	}
	ifaces := map[string]bool{}
	for _, r := range rules {
		ifaces[r.Interface] = true
	}
	for _, iface := range extraInterfaces {
		if iface != "" {
			ifaces[iface] = true
		}
	}
	for iface := range ifaces {
		if err := tb.ApplyTraffic(ctx, BuildTCCommands(iface, rules)); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) AddTrafficRule(ctx context.Context, req TrafficRuleRequest) (Snapshot, error) {
	rule, err := ParseTrafficRuleRequest(req)
	if err != nil {
		return Snapshot{}, err
	}
	observed, err := m.backend.Observe(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	foundIface := false
	for _, iface := range observed.Interfaces {
		if iface.Name == rule.Interface {
			foundIface = true
			break
		}
	}
	if !foundIface {
		return Snapshot{}, storage.Failed("network_interface_not_found")
	}

	m.mu.Lock()
	if len(m.state.TrafficRules) >= 64 {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("traffic_rule_limit")
	}
	rule.ID = uuid.NewString()
	nextRules := append(slices.Clone(m.state.TrafficRules), rule)
	if err := m.applyTrafficForInterfacesLocked(ctx, nextRules, []string{rule.Interface}); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.state.TrafficRules = nextRules
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("traffic_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

func (m *Manager) ToggleTrafficRule(ctx context.Context, req ToggleTrafficRuleRequest) (Snapshot, error) {
	if !storage.ValidJobID(req.ID) {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	m.mu.Lock()
	idx := slices.IndexFunc(m.state.TrafficRules, func(r TrafficRule) bool { return r.ID == req.ID })
	if idx < 0 {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("traffic_rule_not_found")
	}
	nextRules := slices.Clone(m.state.TrafficRules)
	nextRules[idx].Enabled = req.Enabled
	if err := m.applyTrafficForInterfacesLocked(ctx, nextRules, []string{nextRules[idx].Interface}); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.state.TrafficRules = nextRules
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("traffic_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

func (m *Manager) DeleteTrafficRule(ctx context.Context, id string) (Snapshot, error) {
	if !storage.ValidJobID(id) {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	m.mu.Lock()
	idx := slices.IndexFunc(m.state.TrafficRules, func(r TrafficRule) bool { return r.ID == id })
	if idx < 0 {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("traffic_rule_not_found")
	}
	removedIface := m.state.TrafficRules[idx].Interface
	nextRules := append(slices.Clone(m.state.TrafficRules[:idx]), m.state.TrafficRules[idx+1:]...)
	if err := m.applyTrafficForInterfacesLocked(ctx, nextRules, []string{removedIface}); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.state.TrafficRules = nextRules
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("traffic_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

// Reset clears managed netplan and mDNS overrides while preserving base cloud-init networking.
func (m *Manager) Reset(ctx context.Context) error {
	m.mu.Lock()
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	m.pending = nil
	m.applying = false
	m.lastError = ""
	m.lastRollbackReason = ""
	if m.backend != nil {
		_ = m.applyTrafficForInterfacesLocked(ctx, nil, nil)
		if installed, _ := m.backend.MDNSStatus(ctx); installed {
			cfg := RenderAvahiConfig(DefaultMDNSHostname)
			dropIn := RenderAvahiDropIn()
			_ = m.backend.ApplyMDNS(ctx, false, cfg, dropIn)
		}
	}
	_ = os.Remove(ManagedNetplanPath)
	_ = os.Remove(ManagedAvahiPath)
	_ = os.Remove(ManagedAvahiDropIn)
	m.state = EmptyState()
	m.revision++
	err := m.persistLocked()
	m.mu.Unlock()
	return err
}
