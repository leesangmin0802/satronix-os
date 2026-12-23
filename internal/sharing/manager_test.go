package sharing

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	state       State
	changed     bool
	accounts    map[string]bool
	volume      string
	fail        bool
	directories int
}

func (b *fakeBackend) Initialize(_ context.Context, state State) error { b.state = state; return nil }
func (b *fakeBackend) CheckConfig(state State) string {
	if b.changed || Render(state) != Render(b.state) {
		return "shares.conf"
	}
	return ""
}
func (b *fakeBackend) Apply(_ context.Context, old, next State) error {
	if b.changed {
		return storage.Failed("sharing_config_changed")
	}
	if b.fail && next.Enabled {
		return storage.Failed("smb_service_failed")
	}
	b.state = next
	return nil
}
func (b *fakeBackend) Active(context.Context) bool { return b.state.Enabled }
func (b *fakeBackend) Volumes(context.Context) []Volume {
	return []Volume{{ID: b.volume, Name: "Data"}}
}
func (b *fakeBackend) CreateUser(_ context.Context, name, password string) error {
	if b.accounts[name] {
		return storage.Failed("name_exists")
	}
	b.accounts[name] = true
	return nil
}
func (b *fakeBackend) Password(context.Context, string, string, bool) error { return nil }
func (b *fakeBackend) CreateDirectory(_ context.Context, share Share) error {
	if share.VolumeID != b.volume {
		return storage.Failed("share_volume_unavailable")
	}
	b.directories++
	return nil
}

func (b *fakeBackend) DeleteDirectory(context.Context, Share) error { return nil }

func TestSharingLifecycleAndPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	backend := &fakeBackend{accounts: map[string]bool{}, volume: "b26757fe-4190-4fab-9167-ba79a66ebc6a"}
	manager, err := Open(ctx, dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	perform := func(action Action) Snapshot {
		t.Helper()
		result, err := manager.Perform(ctx, action)
		if err != nil {
			t.Fatalf("%s: %v", action.Action, err)
		}
		return result
	}
	password := "test-fixture-password-only!"
	perform(Action{Action: "group-create", Name: "staff"})
	perform(Action{Action: "user-create", Name: "reader", Password: password, Groups: []string{"staff"}})
	perform(Action{Action: "user-create", Name: "writer", Password: password, Groups: []string{"staff"}})
	perform(Action{Action: "user-create", Name: "blocked", Password: password})
	if _, err := manager.Perform(ctx, Action{Action: "user-create", Name: "admin", Password: password}); storage.ErrorCode(err) != "invalid_user" {
		t.Fatal(err)
	}
	result := perform(Action{Action: "share-create", Name: "Documents", VolumeID: backend.volume, Recycle: true, Grants: []Grant{{Kind: "group", Name: "staff", Access: "read"}, {Kind: "user", Name: "writer", Access: "write"}}})
	id := result.Shares[0].ID
	config := Render(result.State)
	for _, expected := range []string{"[Documents]", "valid users = reader writer", "write list = writer", "read only = yes", "follow symlinks = no", "recycle:repository = .recycle/%U"} {
		if !strings.Contains(config, expected) {
			t.Fatalf("missing %q", expected)
		}
	}
	if strings.Contains(config, "blocked") || backend.directories != 1 {
		t.Fatal("ungranted user or directory issue")
	}
	perform(Action{Action: "service", Enabled: true})
	perform(Action{Action: "user-update", Name: "writer", Groups: []string{"staff"}, Enabled: false})
	if strings.Contains(Render(backend.state), "writer") {
		t.Fatal("disabled account remains granted")
	}
	perform(Action{Action: "share-archive", ID: id, Confirmation: "Documents"})
	if strings.Contains(Render(backend.state), "[Documents]") {
		t.Fatal("archived share remains published")
	}
	perform(Action{Action: "share-restore", ID: id})
	perform(Action{Action: "group-delete", Name: "staff", Confirmation: "staff"})
	perform(Action{Action: "user-delete", Name: "writer", Confirmation: "writer"})
	if strings.Contains(Render(backend.state), "valid users") || !strings.Contains(Render(backend.state), "available = no") {
		t.Fatal("empty grant must deny all")
	}
	backend.changed = true
	if _, err := manager.Perform(ctx, Action{Action: "service", Enabled: false}); storage.ErrorCode(err) != "sharing_config_changed" {
		t.Fatal(err)
	}
	backend.changed = false
	perform(Action{Action: "service", Enabled: false})
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "sharing.sqlite"))
	if err != nil || strings.Contains(string(data), password) {
		t.Fatal("plaintext credential retained")
	}
	manager, err = Open(ctx, dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	persisted := manager.Snapshot(ctx)
	if persisted.Enabled || len(persisted.Users) != 2 || len(persisted.Groups) != 3 || len(persisted.Shares) != 1 {
		t.Fatalf("unexpected persisted state: %+v", persisted)
	}
	if _, err := manager.Perform(ctx, Action{Action: "group-delete", Name: "administrators", Confirmation: "administrators"}); storage.ErrorCode(err) != "group_protected" {
		t.Fatalf("expected group_protected deleting administrators, got %v", err)
	}
}
func TestSharingFailedApplyAndPendingRecovery(t *testing.T) {
	ctx := context.Background()
	backend := &fakeBackend{accounts: map[string]bool{}}
	dir := t.TempDir()
	manager, err := Open(ctx, dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	backend.fail = true
	if _, err := manager.Perform(ctx, Action{Action: "service", Enabled: true}); storage.ErrorCode(err) != "smb_service_failed" {
		t.Fatal(err)
	}
	if manager.Snapshot(ctx).Enabled || manager.pending != nil {
		t.Fatal("failed service activation committed")
	}
	backend.fail = false
	pending := EmptyState()
	pending.Enabled = true
	value, _ := json.Marshal(pending)
	if _, err := manager.db.Exec(`UPDATE sharing_state SET pending=? WHERE id=1`, value); err != nil {
		t.Fatal(err)
	}
	manager.Close()
	manager, err = Open(ctx, dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if !manager.Snapshot(ctx).Active || manager.pending != nil {
		t.Fatal("pending configuration failed to reconcile")
	}
}
func TestNamesAndGrantsRejectConfigInjection(t *testing.T) {
	for _, name := range []string{"admin", "root", "satronix-api", "--force", "UPPER", "user\n[global]"} {
		if ValidAccount(name) {
			t.Fatalf("invalid account allowed: %q", name)
		}
	}
	for _, name := range []string{"global", "Homes", "printers", "Documents\n[global]", "../etc", "x%U", "x; y"} {
		if ValidShare(name) {
			t.Fatalf("invalid share allowed: %q", name)
		}
	}
	if ValidPassword("fixture-password\nnewline") {
		t.Fatal("password newline allowed")
	}
}

func TestFileCredentialsAndRights(t *testing.T) {
	ctx := context.Background()
	backend := &fakeBackend{accounts: map[string]bool{}, volume: "b26757fe-4190-4fab-9167-ba79a66ebc6a"}
	m, err := Open(ctx, t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	password := "temporary-password-123!"
	apply := func(a Action) Snapshot {
		t.Helper()
		s, err := m.Perform(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	apply(Action{Action: "group-create", Name: "staff"})
	apply(Action{Action: "user-create", Name: "reader", Password: password, Groups: []string{"staff"}})
	apply(Action{Action: "user-create", Name: "writer", Password: password, Groups: []string{"staff"}})
	s := apply(Action{Action: "share-create", Name: "Read", VolumeID: backend.volume, Grants: []Grant{{Kind: "group", Name: "staff", Access: "read"}, {Kind: "user", Name: "writer", Access: "write"}}})
	shareID := s.Shares[0].ID
	apply(Action{Action: "share-create", Name: "Private", VolumeID: backend.volume})
	reader, err := m.Authenticate("reader", password)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := m.Authenticate("writer", password)
	if err != nil {
		t.Fatal(err)
	}
	if result := m.SharesFor(ctx, reader); len(result) != 1 || result[0].Writable {
		t.Fatal(result)
	}
	if !m.CheckAccess(writer, shareID, true) || m.CheckAccess(reader, shareID, true) {
		t.Fatal("incorrect effective grant")
	}
	apply(Action{Action: "user-password", Name: "writer", Password: "new-temporary-password!"})
	if m.CheckAccess(writer, shareID, false) {
		t.Fatal("previous credential remains valid")
	}
	apply(Action{Action: "user-update", Name: "reader", Enabled: false, Groups: []string{"staff"}})
	if m.CheckAccess(reader, shareID, false) {
		t.Fatal("disabled account remains valid")
	}

	// Verify extended DSM-style metadata, group permissions, quotas, speed limits, and session revocation.
	apply(Action{
		Action:                 "user-update",
		Name:                   "reader",
		Email:                  "reader@satronix.local",
		Description:            "Read-only collaborator",
		Groups:                 []string{"users"},
		Enabled:                true,
		DisallowPasswordChange: true,
		QuotaMB:                2048,
		SpeedLimitKBps:         4096,
		Services:               ServicePermissions{WebFiles: AccessAllow, SMB: AccessDeny, SFTP: AccessAllow},
		SharePermissions:       []ShareGrantInput{{ShareID: shareID, Access: "write"}},
	})
	if quota, speed := m.LimitsFor("reader"); quota != 2048 || speed != 4096 {
		t.Fatalf("unexpected LimitsFor(reader): quota=%d speed=%d", quota, speed)
	}
	if strings.Contains(Render(backend.state), "reader") {
		t.Fatal("SMB-denied user should not appear in SMB shares.conf")
	}
	snap := m.Snapshot(ctx)
	if len(snap.Users) == 0 || snap.Users[0].Email != "reader@satronix.local" || !snap.Users[0].DisallowPasswordChange {
		t.Fatalf("expected persisted metadata in Snapshot: %+v", snap.Users)
	}
	reader, err = m.Authenticate("reader", password)
	if err != nil {
		t.Fatal(err)
	}
	if !m.CheckAccess(reader, shareID, true) {
		t.Fatal("expected updated write grant for reader")
	}
	if m.CheckAccessService(reader, shareID, false, "smb") || !m.CheckAccessService(reader, shareID, false, "sftp") {
		t.Fatal("expected service-specific CheckAccessService enforcement")
	}
	if len(m.SharesForService(ctx, reader, "smb")) != 0 || len(m.SharesForService(ctx, reader, "sftp")) != 1 {
		t.Fatal("expected service-specific SharesForService filtering")
	}
	apply(Action{Action: "user-revoke-sessions", Name: "reader"})
	if m.CheckAccess(reader, shareID, false) {
		t.Fatal("expected user-revoke-sessions to invalidate previous revision")
	}
	apply(Action{
		Action:           "group-update",
		Name:             "users",
		Description:      "Standard NAS users",
		Members:          []string{"reader"},
		QuotaMB:          5120,
		SpeedLimitKBps:   10240,
		Services:         ServicePermissions{WebFiles: AccessAllow, SMB: AccessAllow, SFTP: AccessAllow},
		SharePermissions: []ShareGrantInput{{ShareID: shareID, Access: "read"}},
	})
}
