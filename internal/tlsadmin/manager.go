package tlsadmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	ReadFile(path string) ([]byte, bool, error)
	LocalSANs(ctx context.Context) (dnsNames []string, ipAddresses []string)
	WriteCertificate(certPEM, keyPEM string) error
	WriteAPIConfig(cfg APIConfig) error
	IssueACME(
		ctx context.Context,
		stateDir string,
		domains []string,
		email string,
		directoryURL string,
		setChallenge func(token, response string),
		clearChallenges func(),
	) (string, string, error)
}

type pendingRecord struct {
	PreviousEnabled bool      `json:"previousEnabled"`
	TargetEnabled   bool      `json:"targetEnabled"`
	TargetPort      int       `json:"targetPort"`
	AppliedAt       time.Time `json:"appliedAt"`
	Deadline        time.Time `json:"deadline"`
	PreviousState   State     `json:"previousState"`
	PreviousCfg     APIConfig `json:"previousCfg"`
}

type Manager struct {
	mu                 sync.Mutex
	db                 *sql.DB
	dir                string
	backend            Backend
	state              State
	pending            *pendingRecord
	applying           bool
	issuing            bool
	lastError          string
	lastRollbackReason string
	revision           uint64
	challenges         map[string]string
	rollbackTimer      *time.Timer
	rollbackTimeout    time.Duration
	applyDelay         time.Duration
	now                func() time.Time
	sshPort            func(context.Context) int
	onChange           func(context.Context)
	ctx                context.Context
	cancel             context.CancelFunc
	wg                 sync.WaitGroup
}

func Open(ctx context.Context, stateDir string, backend Backend, opts ...func(*Manager)) (*Manager, error) {
	dir := filepath.Join(stateDir, "tls")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "tls.sqlite")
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
		dir:             dir,
		backend:         backend,
		state:           EmptyState(),
		challenges:      map[string]string{},
		rollbackTimeout: RollbackTimeout,
		applyDelay:      ApplyDelay,
		now:             func() time.Time { return time.Now().UTC() },
		ctx:             runCtx,
		cancel:          cancel,
		revision:        1,
	}
	for _, opt := range opts {
		opt(m)
	}
	if err := m.load(runCtx); err != nil {
		cancel()
		_ = db.Close()
		return nil, err
	}
	m.wg.Add(1)
	go m.renewalLoop()
	return m, nil
}

func WithSSHPortLookup(fn func(context.Context) int) func(*Manager) {
	return func(m *Manager) { m.sshPort = fn }
}

func WithOnChange(fn func(context.Context)) func(*Manager) {
	return func(m *Manager) { m.onChange = fn }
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
	_, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS tls_state (id INTEGER PRIMARY KEY CHECK(id=1), current BLOB NOT NULL, pending BLOB)`)
	if err != nil {
		return err
	}
	var currentRaw, pendingRaw []byte
	err = m.db.QueryRow(`SELECT current, pending FROM tls_state WHERE id=1`).Scan(&currentRaw, &pendingRaw)
	if errors.Is(err, sql.ErrNoRows) {
		m.state = EmptyState()
		cfg := m.apiConfigLocked(false)
		if m.backend != nil {
			if err := m.backend.WriteAPIConfig(cfg); err != nil {
				log.Printf("tls initial config sync skipped: %v", err)
			} else if raw, ok, _ := m.backend.ReadFile(ManagedConfigPath); ok {
				m.state.ExpectedCfgSHA256 = SHA256Hex(raw)
			}
		}
		encoded, _ := json.Marshal(m.state)
		_, err = m.db.Exec(`INSERT INTO tls_state(id, current) VALUES(1, ?)`, encoded)
		return err
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(currentRaw, &m.state); err != nil {
		return err
	}
	if m.state.HTTPSPort <= 0 || m.state.HTTPSPort > 65535 {
		m.state.HTTPSPort = DefaultHTTPSPort
	}
	if m.state.Certificates == nil {
		m.state.Certificates = []ManagedCertificate{}
	}
	if m.state.CSRs == nil {
		m.state.CSRs = []PendingCSR{}
	}
	if len(m.state.Certificates) == 0 && m.backend != nil {
		certRaw, certOK, _ := m.backend.ReadFile(ManagedCertPath)
		keyRaw, keyOK, _ := m.backend.ReadFile(ManagedKeyPath)
		if certOK && keyOK {
			if info, certErr := ValidateCertificatePair(string(certRaw), string(keyRaw), m.state.CertSource, m.now()); certErr == nil {
				id := uuid.NewString()
				name := strings.TrimSpace(info.Subject)
				if name == "" {
					name = "기본 인증서"
				}
				if writeErr := m.writeStoreFiles(id, string(certRaw), string(keyRaw)); writeErr == nil {
					m.state.Certificates = []ManagedCertificate{{
						ID:        id,
						Name:      name,
						IsDefault: true,
						Services:  []string{"web-https"},
						Info:      info,
						CreatedAt: m.now(),
					}}
					_ = m.persistLocked()
				}
			}
		}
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
	_, err = m.db.Exec(`UPDATE tls_state SET current=?, pending=? WHERE id=1`, currentRaw, pendingRaw)
	return err
}

func (m *Manager) apiConfigLocked(challengeActive bool) APIConfig {
	port := m.state.HTTPSPort
	if port <= 0 {
		port = DefaultHTTPSPort
	}
	return APIConfig{
		Enabled:         m.state.Enabled,
		HTTPSPort:       port,
		RedirectHTTP:    m.state.Enabled && m.state.RedirectHTTP,
		ChallengeActive: challengeActive,
		CertPath:        ManagedCertPath,
		KeyPath:         ManagedKeyPath,
		Revision:        m.revision,
	}
}

func (m *Manager) conflictIssueLocked() string {
	cfgActual, cfgPresent, err := m.backend.ReadFile(ManagedConfigPath)
	if err != nil {
		return err.Error()
	}
	if m.state.ExpectedCfgSHA256 != "" {
		if diff := FileDigestDifference(ManagedConfigPath, true, m.state.ExpectedCfgSHA256, cfgPresent, cfgActual); diff != "" {
			return diff
		}
	}
	if !m.state.ExpectedFilesSet {
		return ""
	}
	certActual, certPresent, err := m.backend.ReadFile(ManagedCertPath)
	if err != nil {
		return err.Error()
	}
	if diff := FileDigestDifference(ManagedCertPath, true, m.state.ExpectedCertSHA256, certPresent, certActual); diff != "" {
		return diff
	}
	keyActual, keyPresent, err := m.backend.ReadFile(ManagedKeyPath)
	if err != nil {
		return err.Error()
	}
	return FileDigestDifference(ManagedKeyPath, true, m.state.ExpectedKeySHA256, keyPresent, keyActual)
}

func (m *Manager) observeCertLocked() CertificateInfo {
	data, present, err := m.backend.ReadFile(ManagedCertPath)
	if err != nil || !present {
		return CertificateInfo{Present: false}
	}
	info, err := ParseCertificateInfo(string(data), m.state.CertSource)
	if err != nil {
		return CertificateInfo{Present: false}
	}
	return info
}

func (m *Manager) ChallengeResponse(token string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.challenges[token]
}

func (m *Manager) RuntimeState(ctx context.Context) (httpsEnabled bool, httpsPort int, httpOpen bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	port := m.state.HTTPSPort
	if port <= 0 {
		port = DefaultHTTPSPort
	}
	return m.state.Enabled, port, (m.state.Enabled && m.state.RedirectHTTP) || m.issuing
}

func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	issue := ""
	if !m.applying && !m.issuing {
		issue = m.conflictIssueLocked()
	}

	var pendingView *PendingState
	if m.pending != nil {
		rem := int(m.pending.Deadline.Sub(m.now()).Seconds())
		if rem < 0 {
			rem = 0
		}
		pendingView = &PendingState{
			PreviousEnabled:  m.pending.PreviousEnabled,
			TargetEnabled:    m.pending.TargetEnabled,
			TargetPort:       m.pending.TargetPort,
			AppliedAt:        m.pending.AppliedAt,
			Deadline:         m.pending.Deadline,
			SecondsRemaining: rem,
			Applying:         m.applying,
			LastError:        m.lastError,
		}
	}

	certs := slices.Clone(m.state.Certificates)
	if certs == nil {
		certs = []ManagedCertificate{}
	}
	csrs := slices.Clone(m.state.CSRs)
	if csrs == nil {
		csrs = []PendingCSR{}
	}

	return Snapshot{
		Available:          true,
		Enabled:            m.state.Enabled,
		HTTPSPort:          m.state.HTTPSPort,
		RedirectHTTP:       m.state.RedirectHTTP,
		Certificate:        m.observeCertLocked(),
		Certificates:       certs,
		CSRs:               csrs,
		ACME:               m.state.ACME,
		Pending:            pendingView,
		Issuing:            m.issuing,
		ConfigConflict:     issue != "",
		ConfigIssue:        issue,
		LastRollbackReason: m.lastRollbackReason,
		Revision:           m.revision,
	}
}

func (m *Manager) writeStoreFiles(id, certPEM, keyPEM string) error {
	storeDir := filepath.Join(m.dir, "store")
	if err := os.MkdirAll(storeDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(storeDir, id+".crt"), []byte(certPEM), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(storeDir, id+".key"), []byte(keyPEM), 0600)
}

func (m *Manager) readStoreFiles(id string) (certPEM, keyPEM string, err error) {
	storeDir := filepath.Join(m.dir, "store")
	certRaw, err := os.ReadFile(filepath.Join(storeDir, id+".crt"))
	if err != nil {
		return "", "", err
	}
	keyRaw, err := os.ReadFile(filepath.Join(storeDir, id+".key"))
	if err != nil {
		return "", "", err
	}
	return string(certRaw), string(keyRaw), nil
}

func (m *Manager) saveCertAndSyncLocked(certPEM, keyPEM, source string) error {
	return m.saveNamedCertLocked("", "", "", certPEM, keyPEM, source, true)
}

func (m *Manager) saveNamedCertLocked(id, name, desc, certPEM, keyPEM, source string, setDefault bool) error {
	info, err := ValidateCertificatePair(certPEM, keyPEM, source, m.now())
	if err != nil {
		return err
	}
	if id == "" {
		if setDefault {
			for i := range m.state.Certificates {
				if m.state.Certificates[i].IsDefault && m.state.Certificates[i].Info.Source == source {
					id = m.state.Certificates[i].ID
					break
				}
			}
		}
		if id == "" {
			id = uuid.NewString()
		}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSpace(info.Subject)
	}
	if name == "" {
		name = "SatronixOS 인증서"
	}
	if len(m.state.Certificates) >= 32 && slices.IndexFunc(m.state.Certificates, func(c ManagedCertificate) bool { return c.ID == id }) < 0 {
		return storage.Failed("tls_apply_failed")
	}
	if err := m.writeStoreFiles(id, certPEM, keyPEM); err != nil {
		return err
	}
	if len(m.state.Certificates) == 0 {
		setDefault = true
	}
	if setDefault {
		if err := m.backend.WriteCertificate(certPEM, keyPEM); err != nil {
			return err
		}
		m.state.CertSource = source
		m.state.ExpectedCertSHA256 = SHA256Hex([]byte(certPEM))
		m.state.ExpectedKeySHA256 = SHA256Hex([]byte(keyPEM))
		m.state.ExpectedFilesSet = true
		for i := range m.state.Certificates {
			m.state.Certificates[i].IsDefault = false
			m.state.Certificates[i].Services = nil
		}
	}
	entry := ManagedCertificate{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(desc),
		IsDefault:   setDefault,
		Info:        info,
		CreatedAt:   m.now(),
	}
	if setDefault {
		entry.Services = []string{"web-https"}
	}
	if idx := slices.IndexFunc(m.state.Certificates, func(c ManagedCertificate) bool { return c.ID == id }); idx >= 0 {
		entry.CreatedAt = m.state.Certificates[idx].CreatedAt
		m.state.Certificates[idx] = entry
	} else {
		m.state.Certificates = append(m.state.Certificates, entry)
	}
	m.revision++
	if err := m.writeAndRecordAPIConfigLocked(m.issuing); err != nil {
		return err
	}
	return m.persistLocked()
}

func (m *Manager) writeAndRecordAPIConfigLocked(challengeActive bool) error {
	cfg := m.apiConfigLocked(challengeActive)
	if err := m.backend.WriteAPIConfig(cfg); err != nil {
		return err
	}
	if raw, ok, err := m.backend.ReadFile(ManagedConfigPath); err == nil && ok {
		m.state.ExpectedCfgSHA256 = SHA256Hex(raw)
	}
	return nil
}

func (m *Manager) GenerateSelfSigned(ctx context.Context, req SelfSignedRequest) (Snapshot, error) {
	m.mu.Lock()
	if m.pending != nil || m.applying || m.issuing {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_busy")
	}
	if issue := m.conflictIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_config_changed")
	}
	m.mu.Unlock()

	localDNS, localIPs := m.backend.LocalSANs(ctx)
	req.DNSNames = append(localDNS, req.DNSNames...)
	req.IPAddresses = append(localIPs, req.IPAddresses...)

	certPEM, keyPEM, _, err := GenerateSelfSigned(req, m.now())
	if err != nil {
		return Snapshot{}, err
	}

	setDefault := true
	if req.SetDefault != nil {
		setDefault = *req.SetDefault
	}

	m.mu.Lock()
	if err := m.saveNamedCertLocked("", req.Name, req.Description, certPEM, keyPEM, SourceSelfSigned, setDefault); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) UploadCustomCertificate(ctx context.Context, req CustomCertRequest) (Snapshot, error) {
	keyPEM := req.PrivateKeyPEM
	if strings.TrimSpace(keyPEM) == "" && strings.TrimSpace(req.CSRId) != "" {
		if _, err := uuid.Parse(strings.TrimSpace(req.CSRId)); err != nil {
			return Snapshot{}, storage.Failed("invalid_request")
		}
		rawKey, err := os.ReadFile(filepath.Join(m.dir, "csr", strings.TrimSpace(req.CSRId)+".key"))
		if err != nil {
			return Snapshot{}, storage.Failed("tls_csr_not_found")
		}
		keyPEM = string(rawKey)
	}
	if _, err := ValidateCertificatePair(req.CertificatePEM, keyPEM, SourceCustom, m.now()); err != nil {
		return Snapshot{}, err
	}
	setDefault := true
	if req.SetDefault != nil {
		setDefault = *req.SetDefault
	}

	m.mu.Lock()
	if m.pending != nil || m.applying || m.issuing {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_busy")
	}
	if issue := m.conflictIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_config_changed")
	}
	if err := m.saveNamedCertLocked("", req.Name, req.Description, req.CertificatePEM, keyPEM, SourceCustom, setDefault); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	if strings.TrimSpace(req.CSRId) != "" {
		csrID := strings.TrimSpace(req.CSRId)
		m.state.CSRs = slices.DeleteFunc(m.state.CSRs, func(c PendingCSR) bool { return c.ID == csrID })
		_ = os.Remove(filepath.Join(m.dir, "csr", csrID+".key"))
		_ = m.persistLocked()
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) SetDefaultCertificate(ctx context.Context, id string) (Snapshot, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	m.mu.Lock()
	if m.pending != nil || m.applying || m.issuing {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_busy")
	}
	if issue := m.conflictIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_config_changed")
	}
	idx := slices.IndexFunc(m.state.Certificates, func(c ManagedCertificate) bool { return c.ID == id })
	if idx < 0 {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_certificate_not_found")
	}
	certPEM, keyPEM, err := m.readStoreFiles(id)
	if err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_certificate_invalid")
	}
	existing := m.state.Certificates[idx]
	if err := m.saveNamedCertLocked(id, existing.Name, existing.Description, certPEM, keyPEM, existing.Info.Source, true); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb(ctx)
	}
	return m.Snapshot(ctx), nil
}

func (m *Manager) DeleteCertificate(ctx context.Context, id string) (Snapshot, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	m.mu.Lock()
	if m.pending != nil || m.applying || m.issuing {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_busy")
	}
	idx := slices.IndexFunc(m.state.Certificates, func(c ManagedCertificate) bool { return c.ID == id })
	if idx < 0 {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_certificate_not_found")
	}
	if m.state.Certificates[idx].IsDefault {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_certificate_in_use")
	}
	m.state.Certificates = append(m.state.Certificates[:idx], m.state.Certificates[idx+1:]...)
	_ = os.Remove(filepath.Join(m.dir, "store", id+".crt"))
	_ = os.Remove(filepath.Join(m.dir, "store", id+".key"))
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) ExportCertificate(_ context.Context, id string) (ExportCertResult, error) {
	if _, err := uuid.Parse(id); err != nil {
		return ExportCertResult{}, storage.Failed("invalid_request")
	}
	m.mu.Lock()
	idx := slices.IndexFunc(m.state.Certificates, func(c ManagedCertificate) bool { return c.ID == id })
	if idx < 0 {
		m.mu.Unlock()
		return ExportCertResult{}, storage.Failed("tls_certificate_not_found")
	}
	name := m.state.Certificates[idx].Name
	m.mu.Unlock()

	certRaw, err := os.ReadFile(filepath.Join(m.dir, "store", id+".crt"))
	if err != nil {
		return ExportCertResult{}, storage.Failed("tls_certificate_not_found")
	}
	return ExportCertResult{Name: name, CertificatePEM: string(certRaw)}, nil
}

func (m *Manager) CreateCSR(ctx context.Context, req CSRRequest) (CSRResult, error) {
	localDNS, localIPs := m.backend.LocalSANs(ctx)
	csrPEM, keyPEM, cn, err := GenerateCSR(req, localDNS, localIPs)
	if err != nil {
		return CSRResult{}, err
	}
	csrDir := filepath.Join(m.dir, "csr")
	if err := os.MkdirAll(csrDir, 0700); err != nil {
		return CSRResult{}, storage.Failed("tls_cert_generate_failed")
	}
	id := uuid.NewString()
	if err := os.WriteFile(filepath.Join(csrDir, id+".key"), []byte(keyPEM), 0600); err != nil {
		return CSRResult{}, storage.Failed("tls_cert_generate_failed")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = cn
	}
	entry := PendingCSR{
		ID:           id,
		Name:         name,
		CommonName:   cn,
		Organization: strings.TrimSpace(req.Organization),
		DNSNames:     append([]string{}, req.DNSNames...),
		CreatedAt:    m.now(),
	}

	m.mu.Lock()
	if len(m.state.CSRs) >= 16 {
		m.mu.Unlock()
		_ = os.Remove(filepath.Join(csrDir, id+".key"))
		return CSRResult{}, storage.Failed("tls_apply_failed")
	}
	m.state.CSRs = append(m.state.CSRs, entry)
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return CSRResult{}, storage.Failed("tls_apply_failed")
	}
	m.mu.Unlock()
	return CSRResult{CSR: entry, CSRPEM: csrPEM}, nil
}

func (m *Manager) DeleteCSR(ctx context.Context, id string) (Snapshot, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Snapshot{}, storage.Failed("invalid_request")
	}
	m.mu.Lock()
	idx := slices.IndexFunc(m.state.CSRs, func(c PendingCSR) bool { return c.ID == id })
	if idx < 0 {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_csr_not_found")
	}
	m.state.CSRs = append(m.state.CSRs[:idx], m.state.CSRs[idx+1:]...)
	_ = os.Remove(filepath.Join(m.dir, "csr", id+".key"))
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) ApplyPolicy(ctx context.Context, req PolicyRequest) (Snapshot, error) {
	sshPort := 22
	if m.sshPort != nil {
		sshPort = m.sshPort(ctx)
	}
	if err := req.Validate(sshPort); err != nil {
		return Snapshot{}, err
	}

	m.mu.Lock()
	if m.pending != nil || m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_pending_confirmation")
	}
	if m.issuing {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_busy")
	}
	if issue := m.conflictIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_config_changed")
	}
	if req.Enabled {
		certData, present, err := m.backend.ReadFile(ManagedCertPath)
		keyData, keyPresent, keyErr := m.backend.ReadFile(ManagedKeyPath)
		if err != nil || keyErr != nil || !present || !keyPresent {
			m.mu.Unlock()
			return Snapshot{}, storage.Failed("tls_certificate_required")
		}
		if _, err := ValidateCertificatePair(string(certData), string(keyData), m.state.CertSource, m.now()); err != nil {
			m.mu.Unlock()
			return Snapshot{}, err
		}
	}

	prevState := m.state.Clone()
	prevCfg := m.apiConfigLocked(false)
	nextState := prevState.Clone()
	nextState.Enabled = req.Enabled
	nextState.HTTPSPort = req.HTTPSPort
	nextState.RedirectHTTP = req.Enabled && req.RedirectHTTP

	now := m.now()
	m.pending = &pendingRecord{
		PreviousEnabled: prevState.Enabled,
		TargetEnabled:   nextState.Enabled,
		TargetPort:      nextState.HTTPSPort,
		AppliedAt:       now,
		Deadline:        now.Add(m.rollbackTimeout),
		PreviousState:   prevState,
		PreviousCfg:     prevCfg,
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
		return Snapshot{}, storage.Failed("tls_apply_failed")
	}
	m.armTimerLocked(m.rollbackTimeout)
	m.wg.Add(1)
	go m.applyPolicyAsync()
	m.mu.Unlock()

	return m.Snapshot(ctx), nil
}

func (m *Manager) applyPolicyAsync() {
	defer m.wg.Done()
	timer := time.NewTimer(m.applyDelay)
	select {
	case <-m.ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}

	m.mu.Lock()
	err := m.writeAndRecordAPIConfigLocked(m.issuing)
	if err == nil {
		err = m.persistLocked()
	}
	m.applying = false
	m.revision++
	if err != nil && m.pending != nil {
		m.lastError = storage.ErrorCode(err)
		m.executeRollbackLocked(m.ctx, "apply_failed")
		m.mu.Unlock()
		return
	}
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb(m.ctx)
	}
}

func (m *Manager) armTimerLocked(delay time.Duration) {
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
	}
	m.rollbackTimer = time.AfterFunc(delay, func() {
		m.mu.Lock()
		if m.pending == nil {
			m.mu.Unlock()
			return
		}
		m.executeRollbackLocked(m.ctx, "timeout")
		cb := m.onChange
		m.mu.Unlock()
		if cb != nil {
			cb(m.ctx)
		}
	})
}

func (m *Manager) Confirm(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_not_pending")
	}
	if m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_applying")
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
		return Snapshot{}, storage.Failed("tls_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) Rollback(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	if m.pending == nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_not_pending")
	}
	if m.applying {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_applying")
	}
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	pending := m.pending
	m.state = pending.PreviousState
	m.pending = nil
	m.applying = true
	m.lastRollbackReason = "user"
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.pending = pending
		m.applying = false
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_apply_failed")
	}
	m.wg.Add(1)
	go m.rollbackAsync()
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) rollbackAsync() {
	defer m.wg.Done()
	timer := time.NewTimer(m.applyDelay)
	select {
	case <-m.ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}
	m.mu.Lock()
	if err := m.writeAndRecordAPIConfigLocked(m.issuing); err != nil {
		m.lastError = storage.ErrorCode(err)
	} else {
		_ = m.persistLocked()
	}
	m.applying = false
	m.revision++
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb(m.ctx)
	}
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
	m.state = pending.PreviousState
	m.pending = nil
	m.applying = false
	m.lastRollbackReason = reason
	m.revision++
	if err := m.writeAndRecordAPIConfigLocked(m.issuing); err != nil {
		log.Printf("tls rollback config write failed: %v", err)
		m.lastError = storage.ErrorCode(err)
	}
	if err := m.persistLocked(); err != nil {
		log.Printf("tls rollback persist failed: %v", err)
	}
}

func (m *Manager) SetACMEConfig(ctx context.Context, req ACMEConfigRequest) (Snapshot, error) {
	var domainStr string
	if strings.TrimSpace(req.Domain) != "" {
		domains, err := NormalizePublicDomain(req.Domain)
		if err != nil {
			return Snapshot{}, err
		}
		domainStr = strings.Join(domains, ", ")
	} else if req.AutoRenew {
		return Snapshot{}, storage.Failed("invalid_domain")
	}
	email, err := ValidateEmail(req.Email)
	if err != nil {
		return Snapshot{}, err
	}

	m.mu.Lock()
	m.state.ACME.AutoRenew = req.AutoRenew
	m.state.ACME.Domain = domainStr
	m.state.ACME.Email = email
	m.state.ACME.Staging = req.Staging
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_apply_failed")
	}
	m.mu.Unlock()
	return m.Snapshot(ctx), nil
}

func (m *Manager) IssueACME(ctx context.Context, req ACMEIssueRequest) (Snapshot, error) {
	norm, domains, err := req.Normalized()
	if err != nil {
		return Snapshot{}, err
	}
	dirURL := norm.DirectoryURL
	if dirURL == "" {
		if norm.Staging {
			dirURL = LetsEncryptStagingURL
		} else {
			dirURL = LetsEncryptProductionURL
		}
	}

	m.mu.Lock()
	if m.pending != nil || m.applying || m.issuing {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_busy")
	}
	if issue := m.conflictIssueLocked(); issue != "" {
		m.mu.Unlock()
		return Snapshot{}, storage.Failed("tls_config_changed")
	}
	attempt := m.now()
	m.issuing = true
	m.state.ACME.AutoRenew = norm.AutoRenew
	m.state.ACME.Domain = norm.Domain
	m.state.ACME.Email = norm.Email
	m.state.ACME.Staging = norm.Staging
	m.state.ACME.DirectoryURL = norm.DirectoryURL
	m.state.ACME.LastAttempt = &attempt
	m.state.ACME.LastError = ""
	m.revision++
	if err := m.writeAndRecordAPIConfigLocked(true); err != nil {
		m.issuing = false
		m.mu.Unlock()
		return Snapshot{}, err
	}
	_ = m.persistLocked()
	cb := m.onChange
	m.mu.Unlock()

	if cb != nil {
		cb(ctx)
	}
	m.wg.Add(1)
	go m.runACMEIssue(domains, norm, dirURL)
	return m.Snapshot(ctx), nil
}

func (m *Manager) runACMEIssue(domains []string, norm ACMEIssueRequest, dirURL string) {
	defer m.wg.Done()
	defer func() {
		m.mu.Lock()
		m.issuing = false
		m.challenges = map[string]string{}
		_ = m.writeAndRecordAPIConfigLocked(false)
		_ = m.persistLocked()
		cb := m.onChange
		m.mu.Unlock()
		if cb != nil {
			cb(context.Background())
		}
	}()

	issueCtx, cancel := context.WithTimeout(m.ctx, 3*time.Minute)
	defer cancel()

	certPEM, keyPEM, issueErr := m.backend.IssueACME(
		issueCtx,
		m.dir,
		domains,
		norm.Email,
		dirURL,
		func(token, response string) {
			m.mu.Lock()
			m.challenges[token] = response
			m.mu.Unlock()
		},
		func() {
			m.mu.Lock()
			m.challenges = map[string]string{}
			m.mu.Unlock()
		},
	)
	if issueErr != nil {
		m.mu.Lock()
		m.state.ACME.LastError = storage.ErrorCode(issueErr)
		m.revision++
		_ = m.persistLocked()
		m.mu.Unlock()
		return
	}

	if _, err := ValidateCertificatePair(certPEM, keyPEM, SourceLetsEncrypt, m.now()); err != nil {
		m.mu.Lock()
		m.state.ACME.LastError = storage.ErrorCode(err)
		m.revision++
		_ = m.persistLocked()
		m.mu.Unlock()
		return
	}

	m.mu.Lock()
	doneAt := m.now()
	m.state.ACME.LastSuccess = &doneAt
	m.state.ACME.LastError = ""
	if err := m.saveCertAndSyncLocked(certPEM, keyPEM, SourceLetsEncrypt); err != nil {
		m.state.ACME.LastError = storage.ErrorCode(err)
		_ = m.persistLocked()
	}
	m.mu.Unlock()
}

func (m *Manager) renewalLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(12 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.checkAndRenew(m.ctx)
		}
	}
}

func (m *Manager) checkAndRenew(ctx context.Context) {
	m.mu.Lock()
	if !m.state.ACME.AutoRenew || m.state.ACME.Domain == "" || m.issuing || m.pending != nil || m.applying {
		m.mu.Unlock()
		return
	}
	if m.conflictIssueLocked() != "" {
		m.mu.Unlock()
		return
	}
	cert := m.observeCertLocked()
	needsRenew := !cert.Present || cert.NotAfter == nil || cert.NotAfter.Sub(m.now()) < 30*24*time.Hour
	req := ACMEIssueRequest{
		Domain:       m.state.ACME.Domain,
		Email:        m.state.ACME.Email,
		Staging:      m.state.ACME.Staging,
		AutoRenew:    m.state.ACME.AutoRenew,
		DirectoryURL: m.state.ACME.DirectoryURL,
	}
	m.mu.Unlock()
	if !needsRenew {
		return
	}
	if _, err := m.IssueACME(ctx, req); err != nil {
		log.Printf("tls automatic ACME renewal failed: %v", err)
	}
}

// Reset disables HTTPS/ACME and clears managed certificate/config state.
func (m *Manager) Reset(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rollbackTimer != nil {
		m.rollbackTimer.Stop()
		m.rollbackTimer = nil
	}
	m.pending = nil
	m.applying = false
	m.lastError = ""
	m.lastRollbackReason = ""
	clear(m.challenges)
	m.state = EmptyState()
	if m.backend != nil {
		_ = m.backend.WriteAPIConfig(APIConfig{
			Enabled:   false,
			HTTPSPort: DefaultHTTPSPort,
			CertPath:  ManagedCertPath,
			KeyPath:   ManagedKeyPath,
		})
	}
	_ = os.Remove(ManagedCertPath)
	_ = os.Remove(ManagedKeyPath)
	_ = os.RemoveAll(filepath.Join(m.dir, "store"))
	_ = os.RemoveAll(filepath.Join(m.dir, "csr"))
	m.revision++
	return m.persistLocked()
}
