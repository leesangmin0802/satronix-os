package sharing

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/crypto/argon2"
)

type Identity struct {
	Username string `json:"username"`
	Revision string `json:"revision"`
}
type AccessibleShare struct {
	Share    Share
	Volume   Volume
	Writable bool
}

func (m *Manager) initCredentials() error {
	_, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS file_credentials (name TEXT PRIMARY KEY, salt BLOB NOT NULL, hash BLOB NOT NULL, revision TEXT NOT NULL, failures INTEGER NOT NULL DEFAULT 0, locked INTEGER NOT NULL DEFAULT 0)`)
	return err
}
func deriveFilePassword(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 32*1024, 1, 32)
}
func (m *Manager) setCredential(name, password string) error {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	_, err := m.db.Exec(`INSERT INTO file_credentials(name,salt,hash,revision) VALUES(?,?,?,?) ON CONFLICT(name) DO UPDATE SET salt=excluded.salt,hash=excluded.hash,revision=excluded.revision,failures=0,locked=0`, name, salt, deriveFilePassword(password, salt), uuid.NewString())
	return err
}
func (m *Manager) Authenticate(name, password string) (Identity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// A single invalid-account lock limits expensive hashes for guessed usernames.
	if !ValidAccount(name) || len(password) > 512 {
		return Identity{}, storage.Failed("invalid_credentials")
	}
	var salt, hash []byte
	var rev string
	var failures int
	var locked int64
	err := m.db.QueryRow(`SELECT salt,hash,revision,failures,locked FROM file_credentials WHERE name=?`, name).Scan(&salt, &hash, &rev, &failures, &locked)
	if err != nil && err != sql.ErrNoRows {
		return Identity{}, storage.Failed("sharing_unavailable")
	}
	index := userIndex(m.state, name)
	if err == sql.ErrNoRows || index < 0 || !m.state.Users[index].Enabled || m.state.Users[index].Deleted || m.pending != nil {
		if time.Now().Before(m.unknownLocked) {
			return Identity{}, storage.Failed("file_login_locked")
		}
		_ = deriveFilePassword(password, make([]byte, 16))
		m.unknownFailures++
		if m.unknownFailures >= 5 {
			m.unknownLocked = time.Now().Add(time.Minute)
			m.unknownFailures = 0
		}
		return Identity{}, storage.Failed("invalid_credentials")
	}
	now := time.Now()
	if locked > now.Unix() {
		return Identity{}, storage.Failed("file_login_locked")
	}
	if locked != 0 {
		failures = 0
		locked = 0
	}
	if subtle.ConstantTimeCompare(deriveFilePassword(password, salt), hash) != 1 {
		failures++
		if failures >= 5 {
			locked = now.Add(time.Minute).Unix()
		}
		if _, err = m.db.Exec(`UPDATE file_credentials SET failures=?,locked=? WHERE name=?`, failures, locked, name); err != nil {
			return Identity{}, storage.Failed("sharing_unavailable")
		}
		return Identity{}, storage.Failed("invalid_credentials")
	}
	if _, err = m.db.Exec(`UPDATE file_credentials SET failures=0,locked=0 WHERE name=?`, name); err != nil {
		return Identity{}, storage.Failed("sharing_unavailable")
	}
	m.unknownFailures = 0
	return Identity{Username: name, Revision: rev}, nil
}
func (m *Manager) validIdentity(id Identity) bool {
	if id.Username == "admin" && id.Revision == "" {
		return true
	}
	if !ValidAccount(id.Username) || !storage.ValidJobID(id.Revision) {
		return false
	}
	index := userIndex(m.state, id.Username)
	if index < 0 || m.state.Users[index].Deleted || !m.state.Users[index].Enabled {
		return false
	}
	var revision string
	return m.db.QueryRow(`SELECT revision FROM file_credentials WHERE name=?`, id.Username).Scan(&revision) == nil && revision == id.Revision
}
func (m *Manager) bumpRevision(name string) error {
	_, err := m.db.Exec(`UPDATE file_credentials SET revision=? WHERE name=?`, uuid.NewString(), name)
	return err
}

func (m *Manager) LimitsFor(name string) (quotaMB int, speedKBps int) {
	if name == "" || name == "admin" {
		return 0, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index := userIndex(m.state, name)
	if index < 0 || m.state.Users[index].Deleted {
		return 0, 0
	}
	return EffectiveLimits(m.state, m.state.Users[index])
}

func (m *Manager) SharesFor(ctx context.Context, id Identity) []AccessibleShare {
	return m.SharesForService(ctx, id, "webFiles")
}

func (m *Manager) SharesForService(ctx context.Context, id Identity, service string) []AccessibleShare {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := []AccessibleShare{}
	if m.pending != nil || !m.validIdentity(id) {
		return result
	}
	if id.Username != "admin" {
		index := userIndex(m.state, id.Username)
		if index < 0 || !EffectiveService(m.state, m.state.Users[index], service) {
			return result
		}
	}
	volumes := m.backend.Volumes(ctx)
	for _, share := range m.state.Shares {
		if share.Archived {
			continue
		}
		read, write := id.Username == "admin", id.Username == "admin"
		if !read {
			readers, writers := permissions(m.state, share)
			for _, name := range readers {
				if name == id.Username {
					read = true
				}
			}
			for _, name := range writers {
				if name == id.Username {
					write = true
				}
			}
		}
		if !read {
			continue
		}
		for _, volume := range volumes {
			if volume.ID == share.VolumeID {
				result = append(result, AccessibleShare{Share: share, Volume: volume, Writable: write})
				break
			}
		}
	}
	return result
}

// CheckAccess is used for already-open Web File Manager handles, without re-running the disk inventory.
func (m *Manager) CheckAccess(id Identity, shareID string, write bool) bool {
	return m.CheckAccessService(id, shareID, write, "webFiles")
}

// CheckAccessService verifies handle access for a specific service ("webFiles", "sftp", etc.).
func (m *Manager) CheckAccessService(id Identity, shareID string, write bool, service string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil || !m.validIdentity(id) {
		return false
	}
	i := shareIndex(m.state, shareID)
	if i < 0 || m.state.Shares[i].Archived {
		return false
	}
	if id.Username == "admin" {
		return true
	}
	index := userIndex(m.state, id.Username)
	if index < 0 || !EffectiveService(m.state, m.state.Users[index], service) {
		return false
	}
	readers, writers := permissions(m.state, m.state.Shares[i])
	names := readers
	if write {
		names = writers
	}
	for _, name := range names {
		if name == id.Username {
			return true
		}
	}
	return false
}
