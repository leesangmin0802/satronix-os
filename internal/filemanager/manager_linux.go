//go:build linux

package filemanager

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

type catalog func(context.Context) ([]sharing.Share, []sharing.Volume)

type Manager struct {
	mu         sync.Mutex
	db         *sql.DB
	catalog    catalog
	enabled    bool
	generation context.Context
	cancel     context.CancelFunc
	transfers  chan struct{}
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
func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	enabled := m.enabled
	m.mu.Unlock()
	result := Snapshot{Enabled: enabled, Shares: []Share{}}
	if !enabled || m.catalog == nil {
		return result
	}
	shares, volumes := m.catalog(ctx)
	for _, share := range shares {
		for _, volume := range volumes {
			if volume.ID == share.VolumeID && !share.Archived {
				result.Shares = append(result.Shares, Share{ID: share.ID, Name: share.Name, Volume: volume.Name, Recycle: share.Recycle})
				break
			}
		}
	}
	return result
}
func (m *Manager) share(ctx context.Context, id string) (sharing.Share, sharing.Volume, error) {
	if !storage.ValidJobID(id) {
		return sharing.Share{}, sharing.Volume{}, storage.Failed("file_invalid_path")
	}
	if m.catalog != nil {
		shares, volumes := m.catalog(ctx)
		for _, share := range shares {
			if share.ID != id || share.Archived {
				continue
			}
			for _, volume := range volumes {
				if share.VolumeID == volume.ID {
					return share, volume, nil
				}
			}
		}
	}
	return sharing.Share{}, sharing.Volume{}, storage.Failed("file_share_unavailable")
}

type access struct {
	context.Context
	root       int
	generation context.Context
	gid        int
	share      sharing.Share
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
	share, volume, err := m.share(ctx, id)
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
	return &access{Context: ctx, generation: generation, root: root, gid: gid, share: share, close: func() { unix.Close(root); cleanup() }}, nil
}

// Commit authorizes the final atomic operation again after a potentially long
// upload. Disabling the file manager serializes with the publication itself.
func (m *Manager) commit(a *access, operation func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled || a.Err() != nil || a.generation.Err() != nil {
		return storage.Failed("file_disabled")
	}
	current, _, err := m.share(a.Context, a.share.ID)
	if err != nil {
		return err
	}
	if current.VolumeID != a.share.VolumeID || current.Recycle != a.share.Recycle {
		return storage.Failed("file_changed")
	}
	return operation()
}
