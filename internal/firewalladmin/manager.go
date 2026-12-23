package firewalladmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/netip"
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
	PackageInstalled() bool
	TableActive(ctx context.Context) bool
	ObserveServices(ctx context.Context) ObservedServices
	ReadFile(path string) ([]byte, bool, error)
	ValidateNFT(ctx context.Context, content string) error
	ApplyNFT(ctx context.Context, content string, enabled bool) error
}

type pendingRecord struct {
	Action          string    `json:"action"`
	PreviousEnabled bool      `json:"previousEnabled"`
	TargetEnabled   bool      `json:"targetEnabled"`
	AppliedAt       time.Time `json:"appliedAt"`
	Deadline        time.Time `json:"deadline"`
	PreviousState   State     `json:"previousState"`
	PreviousContent string    `json:"previousContent"`
	PreviousPresent bool      `json:"previousPresent"`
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
	authFailures       map[string][]time.Time
}

func Open(ctx context.Context, stateDir string, backend Backend) (*Manager, error) {
	dir := filepath.Join(stateDir, "firewall")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "firewall.sqlite")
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
		authFailures:    map[string][]time.Time{},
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
	_, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS firewall_state (id INTEGER PRIMARY KEY CHECK(id=1), current BLOB NOT NULL, pending BLOB)`)
	if err != nil {
		return err
	}
	var currentRaw, pendingRaw []byte
	err = m.db.QueryRow(`SELECT current, pending FROM firewall_state WHERE id=1`).Scan(&currentRaw, &pendingRaw)
	if errors.Is(err, sql.ErrNoRows) {
		m.state = EmptyState()
		encoded, _ := json.Marshal(m.state)
		_, err = m.db.Exec(`INSERT INTO firewall_state(id, current) VALUES(1, ?)`, encoded)
		return err
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(currentRaw, &m.state); err != nil {
		return err
	}
	if m.state.Rules == nil {
		m.state.Rules = []CustomRule{}
	}
	if m.state.AutoBlock.MaxAttempts == 0 {
		m.state.AutoBlock = DefaultAutoBlockPolicy()
	}
	if m.state.AutoBlock.AllowCIDRs == nil {
		m.state.AutoBlock.AllowCIDRs = []string{}
	}
	if m.state.BlockedIPs == nil {
		m.state.BlockedIPs = []BlockedIP{}
	}
	if err := validateState(m.state); err != nil {
		return err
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
	_, err = m.db.Exec(`UPDATE firewall_state SET current=?, pending=? WHERE id=1`, currentRaw, pendingRaw)
	return err
}

func (m *Manager) configIssueLocked() string {
	actual, actualPresent, err := m.backend.ReadFile(ManagedNFTPath)
	if err != nil {
		return err.Error()
	}
	return ConfigurationDifference(ManagedNFTPath, m.state.ExpectedNFTSet, m.state.ExpectedNFT, actualPresent, actual)
}

func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	installed := m.backend.PackageInstalled()
	active := false
	if installed {
		active = m.backend.TableActive(ctx)
	}
	services := m.backend.ObserveServices(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()

	issue := ""
	if !m.applying {
		issue = m.configIssueLocked()
	}

	var pendingView *PendingState
	if m.pending != nil {
		rem := int(m.pending.Deadline.Sub(m.now()).Seconds())
		if rem < 0 {
			rem = 0
		}
		pendingView = &PendingState{
			Action:           m.pending.Action,
			PreviousEnabled:  m.pending.PreviousEnabled,
			TargetEnabled:    m.pending.TargetEnabled,
			AppliedAt:        m.pending.AppliedAt,
			Deadline:         m.pending.Deadline,
			SecondsRemaining: rem,
			Applying:         m.applying,
			LastError:        m.lastError,
		}
	}

	sshPort := services.SSHPort
	if sshPort <= 0 || sshPort > 65535 {
		sshPort = SSHPort
	}
	httpsPort := services.HTTPSPort
	if httpsPort <= 0 || httpsPort > 65535 {
		httpsPort = 443
	}
	sftpPort := services.SFTPPort
	if sftpPort <= 0 || sftpPort > 65535 {
		sftpPort = SFTPPort
	}
	serviceViews := []ServicePortView{
		{
			ID:            "web-ui",
			Protocol:      "tcp",
			Port:          WebUIPort,
			ServiceActive: services.WebUI,
			Allowed:       true,
			SourceCIDR:    m.state.WebUISourceCIDR,
		},
		{
			ID:            "https",
			Protocol:      "tcp",
			Port:          httpsPort,
			ServiceActive: services.HTTPSEnabled,
			Allowed:       !m.state.Enabled || services.HTTPSEnabled,
			SourceCIDR:    m.state.WebUISourceCIDR,
		},
		{
			ID:            "acme-http",
			Protocol:      "tcp",
			Port:          80,
			ServiceActive: services.HTTPOpen,
			Allowed:       !m.state.Enabled || services.HTTPOpen,
		},
		{
			ID:            "ssh",
			Protocol:      "tcp",
			Port:          sshPort,
			ServiceActive: services.SSHListening,
			Allowed:       !m.state.Enabled || m.state.AllowSSH,
		},
		{
			ID:            "smb",
			Protocol:      "tcp",
			Port:          SMBPort,
			ServiceActive: services.SMB,
			Allowed:       !m.state.Enabled || services.SMB,
		},
		{
			ID:            "sftp",
			Protocol:      "tcp",
			Port:          sftpPort,
			ServiceActive: services.SFTP,
			Allowed:       !m.state.Enabled || services.SFTP,
		},
		{
			ID:            "mdns",
			Protocol:      "udp",
			Port:          MDNSPort,
			ServiceActive: services.MDNS,
			Allowed:       !m.state.Enabled || services.MDNS,
		},
	}

	now := m.now()
	autoBlock := m.state.AutoBlock
	autoBlock.AllowCIDRs = slices.Clone(autoBlock.AllowCIDRs)
	if autoBlock.AllowCIDRs == nil {
		autoBlock.AllowCIDRs = []string{}
	}
	blockedIPs := make([]BlockedIP, 0, len(m.state.BlockedIPs))
	for _, b := range m.state.BlockedIPs {
		if b.ExpiresAt != nil && !b.ExpiresAt.After(now) {
			continue
		}
		blockedIPs = append(blockedIPs, b)
	}
	return Snapshot{
		Available:          true,
		PackageInstalled:   installed,
		Active:             active,
		Enabled:            m.state.Enabled,
		AllowSSH:           m.state.AllowSSH,
		WebUISourceCIDR:    m.state.WebUISourceCIDR,
		Services:           serviceViews,
		Rules:              slices.Clone(m.state.Rules),
		AutoBlock:          autoBlock,
		BlockedIPs:         blockedIPs,
		Pending:            pendingView,
		ConfigConflict:     issue != "",
		ConfigIssue:        issue,
		LastRollbackReason: m.lastRollbackReason,
		Revision:           m.revision,
	}
}

func (m *Manager) ApplyPolicy(ctx context.Context, req PolicyRequest) (Snapshot, error) {
	norm, err := req.Normalized()
	if err != nil {
		return Snapshot{}, err
	}
	if !m.backend.PackageInstalled() {
		return Snapshot{}, storage.Failed("firewall_unavailable")
	}
	services := m.backend.ObserveServices(ctx)

	m.mu.Lock()
	if m.pending != nil || m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_pending_confirmation")
	}
	if issue := m.configIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_config_changed")
	}

	prevActual, prevPresent, err := m.backend.ReadFile(ManagedNFTPath)
	if err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_apply_failed")
	}
	prevState := m.state.Clone()

	nextState := prevState.Clone()
	nextState.Enabled = norm.Enabled
	nextState.AllowSSH = norm.AllowSSH
	nextState.WebUISourceCIDR = norm.WebUISourceCIDR
	nextContent := RenderNFT(nextState, services)
	nextState.ExpectedNFT = nextContent
	nextState.ExpectedNFTSet = true

	if err := m.backend.ValidateNFT(ctx, nextContent); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}

	now := m.now()
	m.pending = &pendingRecord{
		Action:          "policy",
		PreviousEnabled: prevState.Enabled,
		TargetEnabled:   nextState.Enabled,
		AppliedAt:       now,
		Deadline:        now.Add(m.rollbackTimeout),
		PreviousState:   prevState,
		PreviousContent: string(prevActual),
		PreviousPresent: prevPresent,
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
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_apply_failed")
	}
	m.armTimerLocked(m.rollbackTimeout)
	m.wg.Add(1)
	go m.applyPendingAsync(nextContent, nextState.Enabled)
	m.mu.Unlock()

	return m.Snapshot(ctx), nil
}

func (m *Manager) applyPendingAsync(content string, enabled bool) {
	defer m.wg.Done()
	timer := time.NewTimer(m.applyDelay)
	select {
	case <-m.ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}

	err := m.backend.ApplyNFT(m.ctx, content, enabled)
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
		return Snapshot{}, storage.Failed("firewall_not_pending")
	}
	if m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_applying")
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
		return Snapshot{}, storage.Failed("firewall_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) Rollback(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_not_pending")
	}
	if m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_applying")
	}
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	pending := m.pending
	content := pending.PreviousContent
	if !pending.PreviousPresent {
		content = RenderNFT(pending.PreviousState, m.backend.ObserveServices(ctx))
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
		return Snapshot{}, storage.Failed("firewall_apply_failed")
	}
	m.wg.Add(1)
	go m.rollbackAsync(content, pending.PreviousState.Enabled)
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) rollbackAsync(content string, enabled bool) {
	defer m.wg.Done()
	timer := time.NewTimer(m.applyDelay)
	select {
	case <-m.ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}
	if err := m.backend.ApplyNFT(m.ctx, content, enabled); err != nil {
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
	content := pending.PreviousContent
	if !pending.PreviousPresent {
		content = RenderNFT(pending.PreviousState, m.backend.ObserveServices(ctx))
	}
	if err := m.backend.ApplyNFT(ctx, content, pending.PreviousState.Enabled); err != nil {
		log.Printf("firewall rollback failed: %v", err)
		m.lastError = storage.ErrorCode(err)
	}
	m.state = pending.PreviousState
	m.pending = nil
	m.applying = false
	m.lastRollbackReason = reason
	m.revision++
	if err := m.persistLocked(); err != nil {
		log.Printf("firewall rollback persist failed: %v", err)
	}
}

func (m *Manager) AddRule(ctx context.Context, req RuleRequest) (Snapshot, error) {
	rule, err := req.Normalized(uuid.NewString())
	if err != nil {
		return Snapshot{}, err
	}
	return m.mutateRules(ctx, func(next *State) error {
		if len(next.Rules) >= 64 {
			return storage.Failed("firewall_rule_limit")
		}
		for _, existing := range next.Rules {
			existingAct := existing.Action
			if existingAct == "" {
				existingAct = "accept"
			}
			if existingAct == rule.Action && existing.Protocol == rule.Protocol && existing.PortStart == rule.PortStart && existing.PortEnd == rule.PortEnd && existing.SourceCIDR == rule.SourceCIDR {
				return storage.Failed("firewall_rule_exists")
			}
		}
		next.Rules = append(next.Rules, rule)
		return nil
	})
}

func (m *Manager) MoveRule(ctx context.Context, req MoveRuleRequest) (Snapshot, error) {
	if _, err := uuid.Parse(req.ID); err != nil || (req.Direction != "up" && req.Direction != "down") {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	return m.mutateRules(ctx, func(next *State) error {
		idx := slices.IndexFunc(next.Rules, func(r CustomRule) bool { return r.ID == req.ID })
		if idx < 0 {
			return storage.Failed("firewall_rule_not_found")
		}
		target := idx - 1
		if req.Direction == "down" {
			target = idx + 1
		}
		if target >= 0 && target < len(next.Rules) {
			next.Rules[idx], next.Rules[target] = next.Rules[target], next.Rules[idx]
		}
		return nil
	})
}

func (m *Manager) SetAutoBlock(ctx context.Context, policy AutoBlockPolicy) (Snapshot, error) {
	norm, err := policy.Normalized()
	if err != nil {
		return Snapshot{}, err
	}
	return m.mutateRules(ctx, func(next *State) error {
		next.AutoBlock = norm
		return nil
	})
}

func (m *Manager) AddBlockIP(ctx context.Context, req BlockIPRequest) (Snapshot, error) {
	entry, err := req.Normalized(m.now())
	if err != nil {
		return Snapshot{}, err
	}
	return m.mutateRules(ctx, func(next *State) error {
		if ipMatchesAllowlist(entry.CIDR, next.AutoBlock.AllowCIDRs) {
			return storage.Failed("invalid_source_cidr")
		}
		next.BlockedIPs = slices.DeleteFunc(next.BlockedIPs, func(b BlockedIP) bool { return b.CIDR == entry.CIDR })
		if len(next.BlockedIPs) >= 256 {
			return storage.Failed("firewall_rule_limit")
		}
		next.BlockedIPs = append(next.BlockedIPs, entry)
		return nil
	})
}

func (m *Manager) RemoveBlockIP(ctx context.Context, cidrRaw string) (Snapshot, error) {
	cidr, err := NormalizeSourceCIDR(cidrRaw)
	if err != nil || cidr == "" {
		return Snapshot{}, storage.Failed("invalid_source_cidr")
	}
	return m.mutateRules(ctx, func(next *State) error {
		prevLen := len(next.BlockedIPs)
		next.BlockedIPs = slices.DeleteFunc(next.BlockedIPs, func(b BlockedIP) bool { return b.CIDR == cidr })
		if len(next.BlockedIPs) == prevLen {
			return storage.Failed("firewall_rule_not_found")
		}
		return nil
	})
}

func (m *Manager) RecordAuthFailure(ctx context.Context, rawIP string) bool {
	if m == nil {
		return false
	}
	host := strings.TrimSpace(rawIP)
	if ap, err := netip.ParseAddrPort(host); err == nil {
		host = ap.Addr().String()
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.IsValid() || addr.IsLoopback() || addr.IsUnspecified() {
		return false
	}
	bits := 32
	if addr.Is6() {
		bits = 128
	}
	cidr := netip.PrefixFrom(addr, bits).String()

	m.mu.Lock()
	if !m.state.AutoBlock.Enabled || m.pending != nil || m.applying || ipMatchesAllowlist(cidr, m.state.AutoBlock.AllowCIDRs) {
		m.mu.Unlock()
		return false
	}
	now := m.now()
	cutoff := now.Add(-time.Duration(m.state.AutoBlock.WindowMinutes) * time.Minute)
	history := m.authFailures[cidr]
	kept := make([]time.Time, 0, len(history)+1)
	for _, ts := range history {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	if len(kept) < m.state.AutoBlock.MaxAttempts {
		m.authFailures[cidr] = kept
		m.mu.Unlock()
		return false
	}
	delete(m.authFailures, cidr)
	blockMins := m.state.AutoBlock.BlockMinutes
	m.mu.Unlock()

	_, blockErr := m.AddBlockIP(ctx, BlockIPRequest{
		CIDR:         cidr,
		Reason:       "auto",
		BlockMinutes: blockMins,
	})
	return blockErr == nil
}

func (m *Manager) ToggleRule(ctx context.Context, req ToggleRuleRequest) (Snapshot, error) {
	if _, err := uuid.Parse(req.ID); err != nil {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	return m.mutateRules(ctx, func(next *State) error {
		for i := range next.Rules {
			if next.Rules[i].ID == req.ID {
				next.Rules[i].Enabled = req.Enabled
				return nil
			}
		}
		return storage.Failed("firewall_rule_not_found")
	})
}

func (m *Manager) DeleteRule(ctx context.Context, id string) (Snapshot, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	return m.mutateRules(ctx, func(next *State) error {
		idx := -1
		for i, rule := range next.Rules {
			if rule.ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			return storage.Failed("firewall_rule_not_found")
		}
		next.Rules = append(next.Rules[:idx], next.Rules[idx+1:]...)
		return nil
	})
}

func (m *Manager) mutateRules(ctx context.Context, mutate func(*State) error) (Snapshot, error) {
	if !m.backend.PackageInstalled() {
		return Snapshot{}, storage.Failed("firewall_unavailable")
	}
	services := m.backend.ObserveServices(ctx)

	m.mu.Lock()
	if m.pending != nil || m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_pending_confirmation")
	}
	if issue := m.configIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_config_changed")
	}
	next := m.state.Clone()
	now := m.now()
	next.BlockedIPs = slices.DeleteFunc(next.BlockedIPs, func(b BlockedIP) bool {
		return b.ExpiresAt != nil && !b.ExpiresAt.After(now)
	})
	if err := mutate(&next); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	if next.Enabled || next.ExpectedNFTSet {
		content := RenderNFT(next, services)
		if err := m.backend.ValidateNFT(ctx, content); err != nil {
			m.mu.Unlock()
			return Snapshot{}, err
		}
		if err := m.backend.ApplyNFT(ctx, content, next.Enabled); err != nil {
			m.mu.Unlock()
			return Snapshot{}, err
		}
		next.ExpectedNFT = content
		next.ExpectedNFTSet = true
	}
	m.state = next
	m.lastRollbackReason = ""
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) Sync(ctx context.Context) (Snapshot, error) {
	if !m.backend.PackageInstalled() {
		return Snapshot{}, storage.Failed("firewall_unavailable")
	}
	services := m.backend.ObserveServices(ctx)

	m.mu.Lock()
	if m.pending != nil || m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_pending_confirmation")
	}
	if issue := m.configIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("firewall_config_changed")
	}
	if m.state.Enabled || m.state.ExpectedNFTSet {
		content := RenderNFT(m.state, services)
		if err := m.backend.ValidateNFT(ctx, content); err != nil {
			m.mu.Unlock()
			return Snapshot{}, err
		}
		if err := m.backend.ApplyNFT(ctx, content, m.state.Enabled); err != nil {
			m.mu.Unlock()
			return Snapshot{}, err
		}
		m.state.ExpectedNFT = content
		m.state.ExpectedNFTSet = true
		m.revision++
		if err := m.persistLocked(); err != nil {
			m.mu.Unlock()
			return Snapshot{}, storage.Failed("firewall_apply_failed")
		}
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) SyncIfEnabled(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	enabled := m.state.Enabled && m.pending == nil && !m.applying
	m.mu.Unlock()
	if !enabled {
		return
	}
	if _, err := m.Sync(ctx); err != nil {
		log.Printf("firewall service sync skipped: %v", err)
	}
}

// Reset removes the dedicated SatronixOS firewall table and clears managed firewall state.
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
	if m.backend != nil && m.backend.PackageInstalled() {
		_ = m.backend.ApplyNFT(ctx, RenderNFT(EmptyState(), ObservedServices{}), false)
	}
	_ = os.Remove(ManagedNFTPath)
	m.state = EmptyState()
	m.revision++
	err := m.persistLocked()
	m.mu.Unlock()
	return err
}
