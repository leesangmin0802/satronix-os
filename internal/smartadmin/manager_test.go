package smartadmin

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	mu       sync.Mutex
	drive    storage.Drive
	running  bool
	commands []string
}

func (b *fakeBackend) Inventory(context.Context) (storage.Inventory, error) {
	return storage.Inventory{SystemIdentified: true, Drives: []storage.Drive{b.drive}}, nil
}
func (b *fakeBackend) Probe(_ context.Context, d storage.Drive, _ bool) Report {
	b.mu.Lock()
	defer b.mu.Unlock()
	result := NewReport(d.Identity(), Healthy)
	result.Test.Supported = true
	result.Test.Running = b.running
	return result
}
func (b *fakeBackend) Command(_ context.Context, _ storage.Drive, a string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.commands = append(b.commands, a)
	b.running = a != "abort"
	return nil
}
func await(t *testing.T, m *Manager, condition func(Snapshot) bool) Snapshot {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
		snapshot := m.Snapshot()
		if condition(snapshot) {
			return snapshot
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("unexpected state: %+v", m.Snapshot())
	return Snapshot{}
}
func TestWorkerAndProtectedIdentity(t *testing.T) {
	size := uint64(1000000000)
	b := &fakeBackend{drive: storage.Drive{Device: "/dev/vda", MajorMinor: "254:0", DiskSequence: "1", SizeBytes: &size, Role: storage.System}}
	ctx, cancel := context.WithCancel(context.Background())
	manager := New(ctx, b)
	defer func() { cancel(); manager.Wait() }()
	await(t, manager, func(s Snapshot) bool { return len(s.Reports) == 1 && s.Reports[0].State == Healthy })
	request := Request{Disk: b.drive.Identity(), Action: "short", Confirmation: "wrong"}
	if _, err := manager.Submit(ctx, request); storage.ErrorCode(err) != "confirmation_required" {
		t.Fatal(err)
	}
	request.Confirmation = request.Disk.Device
	stale := request
	stale.Disk.DiskSequence = "2"
	if _, err := manager.Submit(ctx, stale); storage.ErrorCode(err) != "disk_changed" {
		t.Fatal(err)
	}
	queued, err := manager.Submit(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	await(t, manager, func(s Snapshot) bool {
		return len(s.Jobs) == 1 && s.Jobs[0].ID == queued.ID && s.Jobs[0].State == "complete" && s.Reports[0].Test.Running
	})
	if _, err := manager.Submit(ctx, request); storage.ErrorCode(err) != "smart_test_running" {
		t.Fatal(err)
	}
	request.Action = "abort"
	queued, err = manager.Submit(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	await(t, manager, func(s Snapshot) bool {
		return len(s.Jobs) == 1 && s.Jobs[0].ID == queued.ID && s.Jobs[0].State == "complete" && !s.Reports[0].Test.Running
	})
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.commands) != 2 || b.commands[0] != "short" || b.commands[1] != "abort" {
		t.Fatal(b.commands)
	}
}
