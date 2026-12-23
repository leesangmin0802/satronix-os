//go:build linux

package filemanager

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

type catalog func(context.Context) ([]sharing.Share, []sharing.Volume)

type Manager struct {
	mu          sync.Mutex
	db          *sql.DB
	catalog     catalog
	Permissions func(context.Context, sharing.Identity) []sharing.AccessibleShare
	CheckAccess func(sharing.Identity, string, bool) bool
	UserLimits  func(string) (quotaMB int, speedKBps int)
	enabled     bool
	generation  context.Context
	cancel      context.CancelFunc
	transfers   chan struct{}
}

func Open(dir string, shares func(context.Context) ([]sharing.Share, []sharing.Volume)) (*Manager, error) {
	path := filepath.Join(dir, "files.sqlite")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	file.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &Manager{db: db, catalog: shares, transfers: make(chan struct{}, 4)}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS file_settings (id INTEGER PRIMARY KEY CHECK(id=1), enabled INTEGER NOT NULL CHECK(enabled IN (0,1))); INSERT OR IGNORE INTO file_settings VALUES(1,0)`); err == nil {
		err = db.QueryRow(`SELECT enabled FROM file_settings WHERE id=1`).Scan(&m.enabled)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	m.generation, m.cancel = context.WithCancel(context.Background())
	return m, nil
}
func (m *Manager) Close() error { m.mu.Lock(); defer m.mu.Unlock(); m.cancel(); return m.db.Close() }
func (m *Manager) SetEnabled(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if enabled == m.enabled {
		return nil
	}
	if _, err := m.db.Exec(`UPDATE file_settings SET enabled=? WHERE id=1`, enabled); err != nil {
		return err
	}
	m.cancel()
	m.generation, m.cancel = context.WithCancel(context.Background())
	m.enabled = enabled
	return nil
}

type identityKey struct{}

func WithIdentity(ctx context.Context, id sharing.Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}
func identity(ctx context.Context) sharing.Identity {
	if id, ok := ctx.Value(identityKey{}).(sharing.Identity); ok {
		return id
	}
	return sharing.Identity{Username: "admin"}
}
func (m *Manager) accessible(ctx context.Context) []sharing.AccessibleShare {
	if m.Permissions != nil {
		return m.Permissions(ctx, identity(ctx))
	}
	result := []sharing.AccessibleShare{}
	if m.catalog == nil {
		return result
	}
	shares, volumes := m.catalog(ctx)
	for _, share := range shares {
		for _, volume := range volumes {
			if !share.Archived && share.VolumeID == volume.ID {
				result = append(result, sharing.AccessibleShare{Share: share, Volume: volume, Writable: true})
			}
		}
	}
	return result
}
func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	enabled := m.enabled
	m.mu.Unlock()
	result := Snapshot{Enabled: enabled, Shares: []Share{}}
	if !enabled {
		return result
	}
	for _, item := range m.accessible(ctx) {
		result.Shares = append(result.Shares, Share{ID: item.Share.ID, Name: item.Share.Name, Volume: item.Volume.Name, Recycle: item.Share.Recycle, Writable: item.Writable})
	}
	return result
}
func (m *Manager) share(ctx context.Context, id string) (sharing.Share, sharing.Volume, bool, error) {
	if !storage.ValidJobID(id) {
		return sharing.Share{}, sharing.Volume{}, false, storage.Failed("file_invalid_path")
	}
	for _, item := range m.accessible(ctx) {
		if item.Share.ID == id {
			return item.Share, item.Volume, item.Writable, nil
		}
	}
	return sharing.Share{}, sharing.Volume{}, false, storage.Failed("file_share_unavailable")
}

type access struct {
	context.Context
	root       int
	generation context.Context
	gid        int
	share      sharing.Share
	write      bool
	quotaMB    int
	speedKBps  int
	check      func(bool) bool
	close      func()
}

func (m *Manager) acquire(request context.Context, id string) (*access, error) {
	m.mu.Lock()
	if !m.enabled {
		m.mu.Unlock()
		return nil, storage.Failed("file_disabled")
	}
	generation := m.generation
	m.mu.Unlock()
	ctx, cancel := context.WithCancel(request)
	stop := context.AfterFunc(generation, cancel)
	cleanup := func() { stop(); cancel() }
	share, volume, writable, err := m.share(ctx, id)
	if err != nil {
		cleanup()
		return nil, err
	}
	root, gid, err := openShare(share, volume)
	if err != nil {
		cleanup()
		return nil, err
	}
	if ctx.Err() != nil || generation.Err() != nil {
		unix.Close(root)
		cleanup()
		return nil, storage.Failed("file_disabled")
	}
	var check func(bool) bool
	user := identity(ctx)
	if m.CheckAccess != nil {
		check = func(write bool) bool { return m.CheckAccess(user, share.ID, write) }
	}
	var quotaMB, speedKBps int
	if m.UserLimits != nil {
		quotaMB, speedKBps = m.UserLimits(user.Username)
	}
	return &access{Context: ctx, generation: generation, root: root, gid: gid, share: share, write: writable, quotaMB: quotaMB, speedKBps: speedKBps, check: check, close: func() { unix.Close(root); cleanup() }}, nil
}

// Commit authorizes the final atomic operation again after a potentially long
// upload. Disabling the file manager serializes with the publication itself.
func (m *Manager) commit(a *access, operation func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled || a.Err() != nil || a.generation.Err() != nil {
		return storage.Failed("file_disabled")
	}
	current, _, write, err := m.share(a.Context, a.share.ID)
	if err != nil {
		return err
	}
	if !write || !a.write {
		return storage.Failed("file_read_only")
	}
	if current.VolumeID != a.share.VolumeID || current.Recycle != a.share.Recycle {
		return storage.Failed("file_changed")
	}
	return operation()
}

func allowedPath(ctx context.Context, path string) bool {
	return identity(ctx).Username == "admin" || (path != ".recycle" && !strings.HasPrefix(path, ".recycle/"))
}
func (m *Manager) performAction(a *access, action Action) error {
	if !a.write {
		return storage.Failed("file_read_only")
	}
	if !allowedPath(a.Context, action.Path) || !allowedPath(a.Context, action.Destination) {
		return storage.Failed("file_unsafe")
	}
	if action.Action != "move" || action.DestinationShareID == "" || action.DestinationShareID == action.ShareID {
		return m.commit(a, func() error { return a.perform(action) })
	}
	target, err := m.acquire(a.Context, action.DestinationShareID)
	if err != nil {
		return err
	}
	defer target.close()
	if a.share.VolumeID != target.share.VolumeID {
		return storage.Failed("file_cross_volume")
	}
	return m.commit(a, func() error {
		_, _, w, err := m.share(target.Context, target.share.ID)
		if err != nil {
			return err
		}
		if !w || !target.write {
			return storage.Failed("file_read_only")
		}
		return a.moveTo(action, target)
	})
}
