package volumeagent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	formats   atomic.Int32
	mounts    atomic.Int32
	formatted atomic.Bool
	failMount atomic.Bool
	gate      chan struct{}
}

func (b *fakeBackend) Check(_ context.Context, req storage.CreateVolumeRequest) error {
	if req.Disk.Device == "/dev/vda" {
		return storage.Failed("protected_disk")
	}
	return nil
}
func (b *fakeBackend) Format(ctx context.Context, job storage.Job, beforeWrite func() error) error {
	if err := b.Check(ctx, job.Request); err != nil {
		return err
	}
	if err := beforeWrite(); err != nil {
		return err
	}
	b.formats.Add(1)
	if b.gate != nil {
		select {
		case <-b.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	b.formatted.Store(true)
	return nil
}
func (b *fakeBackend) Mount(context.Context, storage.Job) error {
	b.mounts.Add(1)
	if b.failMount.Load() {
		return storage.Failed("mount_failed")
	}
	return nil
}
func (b *fakeBackend) Formatted(context.Context, storage.Job) bool { return b.formatted.Load() }
func fixture() storage.CreateVolumeRequest {
	return storage.CreateVolumeRequest{Disk: storage.DiskIdentity{Device: "/dev/vdb", MajorMinor: "254:16", DiskSequence: "2", SizeBytes: 20_000_000_000}, Name: "Data", Confirmation: "/dev/vdb"}
}
func awaitJob(t *testing.T, manager *Manager, id string, state storage.JobState) storage.Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, err := manager.Job(id)
		if err == nil && job.State == state {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s did not reach %s", id, state)
	return storage.Job{}
}
func TestQueueAndMountRetry(t *testing.T) {
	backend := &fakeBackend{gate: make(chan struct{})}
	backend.failMount.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	manager, err := NewManager(ctx, dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); manager.Wait() }()
	protected := fixture()
	protected.Disk.Device = "/dev/vda"
	protected.Confirmation = "/dev/vda"
	if _, err := manager.Submit(ctx, protected); storage.ErrorCode(err) != "protected_disk" {
		t.Fatal(err)
	}
	job, err := manager.Submit(ctx, fixture())
	if err != nil {
		t.Fatal(err)
	}
	awaitJob(t, manager, job.ID, storage.Formatting)
	duplicate, err := manager.Submit(ctx, fixture())
	if err != nil || duplicate.ID != job.ID {
		t.Fatalf("duplicate: %v %v", duplicate, err)
	}
	other := fixture()
	other.Name = "Other"
	if _, err := manager.Submit(ctx, other); storage.ErrorCode(err) != "storage_busy" {
		t.Fatal(err)
	}
	close(backend.gate)
	failed := awaitJob(t, manager, job.ID, storage.FailedJob)
	if !failed.CanResume() || failed.Error != "mount_failed" {
		t.Fatalf("unexpected failure: %+v", failed)
	}
	backend.failMount.Store(false)
	if _, err := manager.Retry(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	complete := awaitJob(t, manager, job.ID, storage.Complete)
	if !complete.Formatted || backend.formats.Load() != 1 || backend.mounts.Load() != 2 {
		t.Fatalf("unexpected calls: %d %d", backend.formats.Load(), backend.mounts.Load())
	}
	cancel()
	manager.Wait()
	secondCtx, secondCancel := context.WithCancel(context.Background())
	defer secondCancel()
	second, err := NewManager(secondCtx, dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { secondCancel(); second.Wait() }()
	persisted := awaitJob(t, second, job.ID, storage.Complete)
	if persisted.MountPoint != complete.MountPoint {
		t.Fatal("mount path changed")
	}
}
