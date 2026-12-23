package sharing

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
	Initialize(context.Context, State) error
	CheckConfig(State) string
	Apply(context.Context, State, State) error
	Active(context.Context) bool
	Volumes(context.Context) []Volume
	CreateUser(context.Context, string, string) error
	Password(context.Context, string, string, bool) error
	CreateDirectory(context.Context, Share) error
	DeleteDirectory(context.Context, Share) error
}

type Manager struct {
	mu              sync.Mutex
	db              *sql.DB
	backend         Backend
	state           State
	pending         *State
	unknownFailures int
	unknownLocked   time.Time
	deleteContext   context.Context
	deleteCancel    context.CancelFunc
	deleteWG        sync.WaitGroup
	deleting        map[string]bool
}

func Open(ctx context.Context, dir string, backend Backend) (*Manager, error) {
	file, err := os.OpenFile(filepath.Join(dir, "sharing.sqlite"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	file.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "sharing.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &Manager{db: db, backend: backend, state: EmptyState()}
	if err = m.initCredentials(); err == nil {
		err = m.load(ctx)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	m.deleteContext, m.deleteCancel = context.WithCancel(ctx)
	m.deleting = map[string]bool{}
	m.mu.Lock()
	for _, share := range m.state.Shares {
		if share.Deleting {
			m.startDelete(share)
		}
	}
	m.mu.Unlock()
	return m, nil
}
func (m *Manager) Close() error { m.deleteCancel(); m.deleteWG.Wait(); return m.db.Close() }
func (m *Manager) load(ctx context.Context) error {
	if _, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS sharing_state (id INTEGER PRIMARY KEY CHECK(id=1), current BLOB NOT NULL, pending BLOB)`); err != nil {
		return err
	}
	var current, pending []byte
	err := m.db.QueryRow(`SELECT current,pending FROM sharing_state WHERE id=1`).Scan(&current, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		if err := m.backend.Initialize(ctx, m.state); err != nil {
			return err
		}
		current, _ = json.Marshal(m.state)
		_, err = m.db.Exec(`INSERT INTO sharing_state(id,current) VALUES(1,?)`, current)
		return err
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(current, &m.state) != nil || validateState(m.state) != nil {
		return errors.New("invalid sharing state")
	}
	if EnsureBuiltinGroups(&m.state) {
		if encoded, marshalErr := json.Marshal(m.state); marshalErr == nil {
			_, _ = m.db.Exec(`UPDATE sharing_state SET current=? WHERE id=1`, encoded)
		}
	}
	if len(pending) > 0 {
		var desired State
		if json.Unmarshal(pending, &desired) != nil || validateState(desired) != nil {
			return errors.New("invalid pending sharing state")
		}
		m.pending = &desired
		if err := m.recover(ctx); err != nil {
			log.Printf("sharing configuration recovery pending: %v", err)
		}
	}
	return nil
}
func (m *Manager) recover(ctx context.Context) error {
	if m.pending == nil {
		return nil
	}
	if err := m.backend.Apply(ctx, m.state, *m.pending); err != nil {
		return err
	}
	return m.finish(*m.pending)
}
func (m *Manager) finish(next State) error {
	value, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = m.db.Exec(`UPDATE sharing_state SET current=?,pending=NULL WHERE id=1`, value); err != nil {
		return err
	}
	m.state = next
	m.pending = nil
	return nil
}
func (m *Manager) commit(ctx context.Context, next State) error {
	if err := validateState(next); err != nil {
		return err
	}
	value, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = m.db.Exec(`UPDATE sharing_state SET pending=? WHERE id=1`, value); err != nil {
		return err
	}
	m.pending = &next
	if err := m.backend.Apply(ctx, m.state, next); err != nil {
		// Recover the previous publication and service state when possible. An
		// externally edited config is never overwritten during either attempt.
		rollback, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if m.backend.Apply(rollback, next, m.state) == nil {
			if _, dbErr := m.db.Exec(`UPDATE sharing_state SET pending=NULL WHERE id=1`); dbErr == nil {
				m.pending = nil
			}
		}
		return err
	}
	return m.finish(next)
}
func (m *Manager) snapshot(ctx context.Context) Snapshot {
	state := m.state
	state.Users = slices.DeleteFunc(slices.Clone(state.Users), func(u User) bool { return u.Deleted })
	issue := m.backend.CheckConfig(m.state)
	if m.pending != nil {
		issue = "pending_configuration"
	}
	volumes := m.backend.Volumes(ctx)
	if volumes == nil {
		volumes = []Volume{}
	}
	return Snapshot{State: state, Active: m.backend.Active(ctx), Volumes: volumes, ConfigurationChanged: issue != "", ConfigurationIssue: issue}
}
func (m *Manager) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot(ctx)
}
func cloneState(state State) State {
	data, _ := json.Marshal(state)
	var result State
	_ = json.Unmarshal(data, &result)
	return result
}

func (m *Manager) Perform(ctx context.Context, action Action) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// A pending transaction is reconciled safely on the next request or restart.
	if m.pending != nil {
		if err := m.recover(ctx); err != nil {
			return Snapshot{}, err
		}
	}
	if m.backend.CheckConfig(m.state) != "" {
		return Snapshot{}, storage.Failed("sharing_config_changed")
	}
	next := cloneState(m.state)
	switch action.Action {
	case "user-create":
		email := strings.TrimSpace(action.Email)
		desc := strings.TrimSpace(action.Description)
		if !ValidAccount(action.Name) || !ValidPassword(action.Password) || !ValidEmail(email) || !ValidDescription(desc) || !ValidServicePermissions(action.Services) || !ValidLimits(action.QuotaMB, action.SpeedLimitKBps) {
			return Snapshot{}, storage.Failed("invalid_user")
		}
		if userIndex(next, action.Name) >= 0 {
			return Snapshot{}, storage.Failed("name_exists")
		}
		if err := checkGroups(next, action.Groups); err != nil {
			return Snapshot{}, err
		}
		user := User{
			Name:                   action.Name,
			Email:                  email,
			Description:            desc,
			Groups:                 append([]string{}, action.Groups...),
			Enabled:                !action.Disabled,
			DisallowPasswordChange: action.DisallowPasswordChange,
			QuotaMB:                action.QuotaMB,
			SpeedLimitKBps:         action.SpeedLimitKBps,
			Services:               action.Services,
		}
		next.Users = append(next.Users, user)
		if err := applyGrantInputs(&next, "user", action.Name, action.SharePermissions); err != nil {
			return Snapshot{}, err
		}
		if err := validateState(next); err != nil {
			return Snapshot{}, err
		}
		if err := m.backend.CreateUser(ctx, action.Name, action.Password); err != nil {
			return Snapshot{}, err
		}
		if user.Enabled {
			if err := m.backend.Password(ctx, action.Name, action.Password, true); err != nil {
				return Snapshot{}, err
			}
		}
		if err := m.setCredential(action.Name, action.Password); err != nil {
			return Snapshot{}, err
		}
	case "user-password", "user-update", "user-delete", "user-revoke-sessions":
		i := userIndex(next, action.Name)
		if i < 0 || next.Users[i].Deleted {
			return Snapshot{}, storage.Failed("account_not_found")
		}
		switch action.Action {
		case "user-password":
			if !ValidPassword(action.Password) {
				return Snapshot{}, storage.Failed("invalid_password")
			}
			if err := m.backend.Password(ctx, action.Name, action.Password, next.Users[i].Enabled); err != nil {
				return Snapshot{}, err
			}
			if err := m.setCredential(action.Name, action.Password); err != nil {
				return Snapshot{}, err
			}
		case "user-revoke-sessions":
			if err := m.bumpRevision(action.Name); err != nil {
				return Snapshot{}, err
			}
		case "user-update":
			email := strings.TrimSpace(action.Email)
			desc := strings.TrimSpace(action.Description)
			if !ValidEmail(email) || !ValidDescription(desc) || !ValidServicePermissions(action.Services) || !ValidLimits(action.QuotaMB, action.SpeedLimitKBps) {
				return Snapshot{}, storage.Failed("invalid_user")
			}
			if err := checkGroups(next, action.Groups); err != nil {
				return Snapshot{}, err
			}
			next.Users[i].Email = email
			next.Users[i].Description = desc
			next.Users[i].Groups = append([]string{}, action.Groups...)
			next.Users[i].Enabled = action.Enabled
			next.Users[i].DisallowPasswordChange = action.DisallowPasswordChange
			next.Users[i].QuotaMB = action.QuotaMB
			next.Users[i].SpeedLimitKBps = action.SpeedLimitKBps
			next.Users[i].Services = action.Services
			if err := applyGrantInputs(&next, "user", action.Name, action.SharePermissions); err != nil {
				return Snapshot{}, err
			}
			if !action.Enabled {
				if err := m.bumpRevision(action.Name); err != nil {
					return Snapshot{}, err
				}
			}
		case "user-delete":
			if action.Confirmation != action.Name {
				return Snapshot{}, storage.Failed("confirmation_required")
			}
			next.Users[i].Enabled = false
			next.Users[i].Deleted = true
			next.Users[i].Groups = []string{}
			for j := range next.Shares {
				next.Shares[j].Grants = slices.DeleteFunc(next.Shares[j].Grants, func(g Grant) bool { return g.Kind == "user" && g.Name == action.Name })
			}
			_ = m.bumpRevision(action.Name)
		}
	case "group-create":
		desc := strings.TrimSpace(action.Description)
		if !ValidAccount(action.Name) || !ValidDescription(desc) || !ValidServicePermissions(action.Services) || !ValidLimits(action.QuotaMB, action.SpeedLimitKBps) {
			return Snapshot{}, storage.Failed("invalid_group")
		}
		if groupIndex(next, action.Name) >= 0 {
			return Snapshot{}, storage.Failed("name_exists")
		}
		next.Groups = append(next.Groups, Group{
			Name:           action.Name,
			Description:    desc,
			QuotaMB:        action.QuotaMB,
			SpeedLimitKBps: action.SpeedLimitKBps,
			Services:       action.Services,
		})
		if err := applyGroupMembers(&next, action.Name, action.Members); err != nil {
			return Snapshot{}, err
		}
		if err := applyGrantInputs(&next, "group", action.Name, action.SharePermissions); err != nil {
			return Snapshot{}, err
		}
	case "group-update":
		i := groupIndex(next, action.Name)
		if i < 0 {
			return Snapshot{}, storage.Failed("account_not_found")
		}
		desc := strings.TrimSpace(action.Description)
		if !ValidDescription(desc) || !ValidServicePermissions(action.Services) || !ValidLimits(action.QuotaMB, action.SpeedLimitKBps) {
			return Snapshot{}, storage.Failed("invalid_group")
		}
		next.Groups[i].Description = desc
		next.Groups[i].QuotaMB = action.QuotaMB
		next.Groups[i].SpeedLimitKBps = action.SpeedLimitKBps
		next.Groups[i].Services = action.Services
		if action.Members != nil {
			if err := applyGroupMembers(&next, action.Name, action.Members); err != nil {
				return Snapshot{}, err
			}
		}
		if err := applyGrantInputs(&next, "group", action.Name, action.SharePermissions); err != nil {
			return Snapshot{}, err
		}
	case "group-delete":
		i := groupIndex(next, action.Name)
		if i < 0 {
			return Snapshot{}, storage.Failed("account_not_found")
		}
		if next.Groups[i].System || IsBuiltinGroup(action.Name) {
			return Snapshot{}, storage.Failed("group_protected")
		}
		if action.Confirmation != action.Name {
			return Snapshot{}, storage.Failed("confirmation_required")
		}
		next.Groups = slices.Delete(next.Groups, i, i+1)
		for j := range next.Users {
			next.Users[j].Groups = slices.DeleteFunc(next.Users[j].Groups, func(g string) bool { return g == action.Name })
		}
		for j := range next.Shares {
			next.Shares[j].Grants = slices.DeleteFunc(next.Shares[j].Grants, func(g Grant) bool { return g.Kind == "group" && g.Name == action.Name })
		}
	case "share-create":
		if !ValidShare(action.Name) || !storage.ValidJobID(action.VolumeID) {
			return Snapshot{}, storage.Failed("invalid_share")
		}
		if err := checkGrants(next, action.Grants); err != nil {
			return Snapshot{}, err
		}
		id, err := uuid.NewRandom()
		if err != nil {
			return Snapshot{}, err
		}
		share := Share{ID: id.String(), Name: action.Name, VolumeID: action.VolumeID, Grants: append([]Grant{}, action.Grants...), Recycle: action.Recycle}
		next.Shares = append(next.Shares, share)
		if err := validateState(next); err != nil {
			return Snapshot{}, err
		}
		if err := m.backend.CreateDirectory(ctx, share); err != nil {
			return Snapshot{}, err
		}
	case "share-update", "share-archive", "share-restore", "share-delete":
		i := shareIndex(next, action.ID)
		if i < 0 {
			return Snapshot{}, storage.Failed("share_not_found")
		}
		share := &next.Shares[i]
		if share.Deleting && action.Action != "share-delete" {
			return Snapshot{}, storage.Failed("share_deleting")
		}
		switch action.Action {
		case "share-update":
			if !ValidShare(action.Name) {
				return Snapshot{}, storage.Failed("invalid_share")
			}
			if err := checkGrants(next, action.Grants); err != nil {
				return Snapshot{}, err
			}
			share.Name = action.Name
			share.Grants = append([]Grant{}, action.Grants...)
			share.Recycle = action.Recycle
		case "share-archive":
			if action.Confirmation != share.Name {
				return Snapshot{}, storage.Failed("confirmation_required")
			}
			share.Archived = true
		case "share-restore":
			share.Archived = false
		case "share-delete":
			if action.Confirmation != share.Name {
				return Snapshot{}, storage.Failed("confirmation_required")
			}
			share.Archived = true
			share.Deleting = true
			share.DeleteError = ""
		}
	case "service":
		next.Enabled = action.Enabled
	default:
		return Snapshot{}, storage.Failed("invalid_request")
	}
	// No password is serialized by commit; only account metadata and grants.
	if err := m.commit(ctx, next); err != nil {
		return Snapshot{}, err
	}
	if action.Action == "share-delete" {
		for _, share := range m.state.Shares {
			if share.ID == action.ID {
				m.startDelete(share)
			}
		}
	}
	return m.snapshot(ctx), nil
}

// FileShares selects published shares on currently mounted managed volumes.
// The web administrator is separate from the Samba accounts and grants.
func (m *Manager) FileShares(ctx context.Context) ([]Share, []Volume) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil {
		return nil, nil
	}
	volumes := m.backend.Volumes(ctx)
	shares := []Share{}
	for _, share := range m.state.Shares {
		if !share.Archived && slices.ContainsFunc(volumes, func(v Volume) bool { return v.ID == share.VolumeID }) {
			shares = append(shares, share)
		}
	}
	return shares, volumes
}

// An archived deletion remains recoverable as a pending job across an agent restart.
func (m *Manager) startDelete(share Share) {
	if m.deleting[share.ID] {
		return
	}
	m.deleting[share.ID] = true
	m.deleteWG.Add(1)
	go func() {
		defer m.deleteWG.Done()
		err := m.backend.DeleteDirectory(m.deleteContext, share)
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.deleting, share.ID)
		if m.deleteContext.Err() != nil || m.pending != nil {
			return
		}
		next := cloneState(m.state)
		i := shareIndex(next, share.ID)
		if i < 0 || !next.Shares[i].Deleting {
			return
		}
		if err != nil {
			next.Shares[i].DeleteError = storage.ErrorCode(err)
			_ = m.finish(next)
			return
		}
		next.Shares = slices.Delete(next.Shares, i, i+1)
		if err = m.commit(m.deleteContext, next); err != nil {
			log.Printf("share deletion metadata pending: %v", err)
		}
	}()
}

// Reset disables SMB publication and clears users/groups/shares metadata while preserving volume files on disk.
func (m *Manager) Reset(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := EmptyState()
	if err := m.backend.Apply(ctx, m.state, next); err != nil {
		// Fall back to stopping SMB and persisting cleared state if external config was modified.
		if stopErr := m.finish(next); stopErr != nil {
			return err
		}
		return nil
	}
	return m.finish(next)
}

func applyGrantInputs(state *State, kind, name string, inputs []ShareGrantInput) error {
	if inputs == nil {
		return nil
	}
	byShare := map[string]string{}
	for _, in := range inputs {
		if !storage.ValidJobID(in.ShareID) {
			return storage.Failed("invalid_grant")
		}
		switch in.Access {
		case "", "none", "read", "write":
			byShare[in.ShareID] = in.Access
		default:
			return storage.Failed("invalid_grant")
		}
	}
	for idx := range state.Shares {
		acc, ok := byShare[state.Shares[idx].ID]
		if !ok {
			continue
		}
		state.Shares[idx].Grants = slices.DeleteFunc(state.Shares[idx].Grants, func(g Grant) bool {
			return g.Kind == kind && g.Name == name
		})
		if acc == "read" || acc == "write" {
			state.Shares[idx].Grants = append(state.Shares[idx].Grants, Grant{Kind: kind, Name: name, Access: acc})
		}
	}
	return nil
}

func applyGroupMembers(state *State, groupName string, members []string) error {
	if members == nil {
		return nil
	}
	wanted := map[string]bool{}
	for _, name := range members {
		idx := userIndex(*state, name)
		if idx < 0 || state.Users[idx].Deleted {
			return storage.Failed("invalid_user")
		}
		wanted[name] = true
	}
	for idx := range state.Users {
		if state.Users[idx].Deleted {
			continue
		}
		has := slices.Contains(state.Users[idx].Groups, groupName)
		want := wanted[state.Users[idx].Name]
		if want && !has {
			state.Users[idx].Groups = append(state.Users[idx].Groups, groupName)
		} else if !want && has {
			state.Users[idx].Groups = slices.DeleteFunc(state.Users[idx].Groups, func(g string) bool { return g == groupName })
		}
	}
	return nil
}
