package webserveradmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	_ "modernc.org/sqlite"
)

type Backend interface {
	InspectEngines(ctx context.Context) []EngineStatus
	InspectPHP(ctx context.Context) PHPStatus
	ShareRoots(ctx context.Context) []ShareRoot
	HostIPs(ctx context.Context) []string
	ReservedPorts(ctx context.Context) map[int]bool
	PrepareDocumentRoot(ctx context.Context, docRoot string) error
	WriteSampleIndex(ctx context.Context, docRoot, filename, content string, overwrite bool) (string, error)
	ApplyEngineConfig(ctx context.Context, cfg Config, engines []EngineStatus, php PHPStatus) error
	ControlEngineService(ctx context.Context, engine string, php PHPStatus, needPHP bool, action string) error
	ReadEngineLogs(ctx context.Context, engine string, phpUnit string) string
}

type persistedState struct {
	Initialized bool       `json:"initialized"`
	Config      Config     `json:"config"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
}

type Manager struct {
	mu       sync.Mutex
	db       *sql.DB
	backend  Backend
	state    persistedState
	revision int
	OnChange func(context.Context)
}

func Open(ctx context.Context, stateDir string, backend Backend) (*Manager, error) {
	if backend == nil {
		backend = LinuxBackend{}
	}
	dir := filepath.Join(stateDir, "webserver")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "webserver.sqlite"))
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, err
	}
	m := &Manager{
		db:       db,
		backend:  backend,
		revision: 1,
		state: persistedState{
			Config: DefaultConfig(),
		},
	}
	if err := m.load(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// If never configured yet and an engine other than nginx is already installed, default to that engine.
	if !m.state.Initialized {
		engines := backend.InspectEngines(ctx)
		hasSelected := false
		firstInstalled := ""
		for _, e := range engines {
			if e.Installed && firstInstalled == "" {
				firstInstalled = e.ID
			}
			if e.ID == m.state.Config.Engine && e.Installed {
				hasSelected = true
			}
		}
		if !hasSelected && firstInstalled != "" {
			m.state.Config.Engine = firstInstalled
		}
	}
	return m, nil
}

func (m *Manager) Close() error {
	return m.db.Close()
}

func (m *Manager) load() error {
	var raw string
	err := m.db.QueryRow(`SELECT value FROM kv WHERE key = 'state'`).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var loaded persistedState
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return err
	}
	if len(loaded.Config.Sites) == 0 {
		loaded.Config = DefaultConfig()
	}
	m.state = loaded
	return nil
}

func (m *Manager) persistLocked() error {
	raw, err := json.Marshal(m.state)
	if err != nil {
		return err
	}
	_, err = m.db.Exec(
		`INSERT INTO kv (key, value) VALUES ('state', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	return err
}

func (m *Manager) defaultReservedPorts(ctx context.Context) map[int]bool {
	reserved := map[int]bool{
		8080: true, // SatronixOS Web UI
		445:  true, // SMB
		2222: true, // SFTP
		5353: true, // mDNS
	}
	for k, v := range m.backend.ReservedPorts(ctx) {
		if v {
			reserved[k] = true
		}
	}
	return reserved
}

func (m *Manager) ActivePorts(ctx context.Context) []int {
	engines := m.backend.InspectEngines(ctx)
	m.mu.Lock()
	cfg := m.state.Config
	init := m.state.Initialized
	m.mu.Unlock()
	if !init || !cfg.Enabled {
		return nil
	}
	for _, e := range engines {
		if e.ID == cfg.Engine && e.Installed && e.Active {
			return cfg.ActivePorts()
		}
	}
	return nil
}

func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	engines := m.backend.InspectEngines(ctx)
	php := m.backend.InspectPHP(ctx)
	shares := m.backend.ShareRoots(ctx)
	if shares == nil {
		shares = []ShareRoot{}
	}
	ips := m.backend.HostIPs(ctx)
	if ips == nil {
		ips = []string{}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	cfg := m.state.Config
	anyEngine := false
	selectedInstalled := false
	firstInstalled := ""
	serviceUp := false
	for _, e := range engines {
		if e.Installed {
			anyEngine = true
			if firstInstalled == "" {
				firstInstalled = e.ID
			}
		}
		if e.ID == cfg.Engine {
			selectedInstalled = e.Installed
			serviceUp = e.Active
		}
	}
	// Auto-select the installed engine if user just installed apache2/caddy/lighttpd before saving config.
	if !m.state.Initialized && !selectedInstalled && firstInstalled != "" {
		cfg.Engine = firstInstalled
		for _, e := range engines {
			if e.ID == cfg.Engine {
				serviceUp = e.Active
			}
		}
	}

	sitesCopy := make([]Site, len(cfg.Sites))
	copy(sitesCopy, cfg.Sites)
	cfg.Sites = sitesCopy

	return Snapshot{
		Available:  true,
		AnyEngine:  anyEngine,
		ServiceUp:  serviceUp,
		Config:     cfg,
		Engines:    engines,
		PHP:        php,
		ShareRoots: shares,
		HostIPs:    ips,
		UpdatedAt:  m.state.UpdatedAt,
		LastError:  m.state.LastError,
		Revision:   m.revision,
	}
}

func (m *Manager) ApplyConfig(ctx context.Context, req Config) (Snapshot, error) {
	reserved := m.defaultReservedPorts(ctx)
	norm, err := req.Normalized(reserved)
	if err != nil {
		return Snapshot{}, err
	}

	engines := m.backend.InspectEngines(ctx)
	php := m.backend.InspectPHP(ctx)

	engineInstalled := false
	for _, e := range engines {
		if e.ID == norm.Engine && e.Installed {
			engineInstalled = true
			break
		}
	}
	if !engineInstalled {
		return Snapshot{}, storage.Failed("engine_not_installed")
	}

	needPHP := false
	for _, s := range norm.Sites {
		if s.Enabled && s.Mode == ModeStatic {
			if s.PHPEnabled {
				needPHP = true
			}
			if err := m.backend.PrepareDocumentRoot(ctx, s.DocumentRoot); err != nil {
				return Snapshot{}, err
			}
		}
	}
	if needPHP && (!php.Installed || php.SocketPath == "") {
		return Snapshot{}, storage.Failed("php_not_installed")
	}

	if err := m.backend.ApplyEngineConfig(ctx, norm, engines, php); err != nil {
		m.mu.Lock()
		m.state.LastError = storage.ErrorCode(err)
		m.revision++
		m.mu.Unlock()
		return Snapshot{}, err
	}

	now := time.Now().UTC()
	m.mu.Lock()
	m.state.Initialized = true
	m.state.Config = norm
	m.state.UpdatedAt = &now
	m.state.LastError = ""
	m.revision++
	if err := m.persistLocked(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	m.mu.Unlock()

	if m.OnChange != nil {
		m.OnChange(ctx)
	}
	return m.Snapshot(ctx), nil
}

func (m *Manager) ControlService(ctx context.Context, action string) (Snapshot, error) {
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		return Snapshot{}, storage.Failed("invalid_service_action")
	}

	engines := m.backend.InspectEngines(ctx)
	php := m.backend.InspectPHP(ctx)

	m.mu.Lock()
	cfg := m.state.Config
	init := m.state.Initialized
	m.mu.Unlock()

	installed := false
	for _, e := range engines {
		if e.ID == cfg.Engine && e.Installed {
			installed = true
			break
		}
	}
	if !installed {
		return Snapshot{}, storage.Failed("engine_not_installed")
	}

	needPHP := false
	for _, s := range cfg.Sites {
		if s.Enabled && s.Mode == ModeStatic && s.PHPEnabled {
			needPHP = true
		}
	}

	// If starting for the first time before ApplyConfig was ever saved, apply managed config first.
	if !init && (action == "start" || action == "restart") {
		cfg.Enabled = true
		return m.ApplyConfig(ctx, cfg)
	}

	if err := m.backend.ControlEngineService(ctx, cfg.Engine, php, needPHP, action); err != nil {
		return Snapshot{}, err
	}

	m.mu.Lock()
	if action == "start" || action == "restart" {
		m.state.Config.Enabled = true
	} else if action == "stop" {
		m.state.Config.Enabled = false
	}
	m.state.LastError = ""
	m.revision++
	_ = m.persistLocked()
	m.mu.Unlock()

	if m.OnChange != nil {
		m.OnChange(ctx)
	}
	return m.Snapshot(ctx), nil
}

func (m *Manager) InitDocumentRoot(ctx context.Context, req InitRootRequest) (string, error) {
	docRoot, err := ValidateDocumentRoot(req.DocumentRoot)
	if err != nil {
		return "", err
	}
	if err := m.backend.PrepareDocumentRoot(ctx, docRoot); err != nil {
		return "", err
	}
	m.mu.Lock()
	engine := m.state.Config.Engine
	m.mu.Unlock()

	filename := "index.html"
	if req.WithPHP {
		filename = "index.php"
	}
	content := SampleIndexContent(engine, req.WithPHP, docRoot)
	return m.backend.WriteSampleIndex(ctx, docRoot, filename, content, req.Overwrite)
}

func (m *Manager) Logs(ctx context.Context) LogsResponse {
	php := m.backend.InspectPHP(ctx)
	m.mu.Lock()
	engine := m.state.Config.Engine
	m.mu.Unlock()
	return LogsResponse{
		Engine:  engine,
		Content: m.backend.ReadEngineLogs(ctx, engine, php.Unit),
	}
}
