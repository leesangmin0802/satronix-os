package backupadmin

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const shareID = "12345678-1234-1234-1234-123456789abc"
const volumeID = "fedcba98-7654-3210-abcd-0123456789ab"

func fixtureInventory() storage.Inventory {
	size := uint64(20_000_000_000)
	return storage.Inventory{SystemIdentified: true, Drives: []storage.Drive{{Device: "/dev/vda", MajorMinor: "253:0", DiskSequence: "1", SizeBytes: &size, Role: storage.System}, {Device: "/dev/vdb", MajorMinor: "253:16", DiskSequence: "2", SizeBytes: &size, Role: storage.Data, InUse: true, Filesystem: "btrfs", FilesystemUUID: volumeID}, {Device: "/dev/vdc", MajorMinor: "253:32", DiskSequence: "3", SizeBytes: &size, Role: storage.Data}}}
}

type fakeBackend struct{}

func (fakeBackend) Inventory(context.Context) (storage.Inventory, error) {
	return fixtureInventory(), nil
}
func (fakeBackend) Shares(context.Context) []Share {
	return []Share{{ID: shareID, Name: "Data", VolumeID: volumeID, VolumeName: "Data"}}
}
func (fakeBackend) Prepare(_ context.Context, repo Repository, _ Job, key string, stage func(string)) (Repository, error) {
	stage("formatting")
	if data, err := os.ReadFile(key); err != nil || len(data) != 44 {
		return repo, storage.Failed("backup_invalid_key")
	}
	repo.Ready = true
	repo.ResticID = strings.Repeat("a", 64)
	return repo, nil
}
func (fakeBackend) Import(_ context.Context, j Job, key string, _ func(string)) (Repository, error) {
	return Repository{}, storage.Failed("backup_invalid_key")
}
func (fakeBackend) Backup(_ context.Context, repo Repository, j Job, _ string, update func(string, float64, uint64, uint64)) (Result, error) {
	update("backing-up", .5, 50, 100)
	repo.Snapshots = append(repo.Snapshots, Snapshot{ID: strings.Repeat("b", 64), ShareID: j.ShareID, ShareName: j.ShareName, Time: time.Now(), TotalBytes: 100})
	return Result{Repository: repo}, nil
}
func (fakeBackend) Restore(_ context.Context, repo Repository, _ Job, s Snapshot, _ string, update func(string, float64, uint64, uint64)) (Result, error) {
	if !ValidSnapshotID(s.ID) {
		return Result{}, storage.Failed("backup_not_found")
	}
	update("restoring", 1, 100, 100)
	return Result{Repository: repo}, nil
}
func (fakeBackend) Refresh(_ context.Context, repo Repository, _ string, _ bool, _ func(string, float64, uint64, uint64)) (Result, error) {
	return Result{Repository: repo}, nil
}
func (fakeBackend) Cleanup(context.Context, Job) {}
func waitJob(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, err := m.Job(id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Terminal() {
			if job.State != "complete" {
				t.Fatal(job)
			}
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("job timeout")
	return Job{}
}
func TestTargetProtection(t *testing.T) {
	inventory := fixtureInventory()
	targets := Targets(inventory)
	if len(targets) != 1 || targets[0].Device != "/dev/vdc" {
		t.Fatal(targets)
	}
	target := targets[0]
	if err := VerifyTarget(inventory, target); err != nil {
		t.Fatal(err)
	}
	target.Disk.DiskSequence = "9"
	if VerifyTarget(inventory, target) == nil {
		t.Fatal("changed identity accepted")
	}
	target = targets[0]
	inventory.SystemIdentified = false
	if len(Targets(inventory)) != 0 || VerifyTarget(inventory, target) == nil {
		t.Fatal("ambiguous system disk accepted")
	}
}
func TestBackupLifecycleAndSchedule(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	m, err := Open(ctx, dir, fakeBackend{})
	if err != nil {
		t.Fatal(err)
	}
	status, err := m.Status(ctx)
	if err != nil || status.Enabled {
		t.Fatal(status, err)
	}
	target := Targets(fixtureInventory())[0]
	prepare := Action{Action: "prepare", Name: "External", Target: target, Confirmation: target.Device}
	if _, err = m.Submit(ctx, prepare); storage.ErrorCode(err) != "backup_disabled" {
		t.Fatal(err)
	}
	if err = m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	job, err := m.Submit(ctx, prepare)
	if err != nil {
		t.Fatal(err)
	}
	job = waitJob(t, m, job.ID)
	key, err := m.Key(job.RepositoryID)
	if err != nil || len(key) != 43 {
		t.Fatal(err)
	}
	repoID := job.RepositoryID
	plan, err := m.SetPlan(ctx, Plan{Name: "Daily", RepositoryID: repoID, ShareID: shareID, Schedule: "daily", Hour: 2})
	if err != nil || plan.NextRun.IsZero() {
		t.Fatal(plan, err)
	}
	job, err = m.Submit(ctx, Action{Action: "backup", PlanID: plan.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, job.ID)
	status, err = m.Status(ctx)
	if err != nil || len(status.Repositories[0].Snapshots) != 1 {
		t.Fatal(status, err)
	}
	snap := status.Repositories[0].Snapshots[0]
	if _, err = m.Submit(ctx, Action{Action: "restore", RepositoryID: repoID, SnapshotID: snap.ID, ShareID: shareID, Destination: "Restored", Confirmation: "Wrong"}); storage.ErrorCode(err) != "confirmation_required" {
		t.Fatal(err)
	}
	job, err = m.Submit(ctx, Action{Action: "restore", RepositoryID: repoID, SnapshotID: snap.ID, ShareID: shareID, Destination: "Restored", Confirmation: "Restored"})
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, job.ID)
	m.mu.Lock()
	next := m.clone()
	next.Plans[0].NextRun = time.Now().Add(-time.Minute)
	if err = m.save(next); err != nil {
		t.Fatal(err)
	}
	m.mu.Unlock()
	m.schedule(ctx)
	status, _ = m.Status(ctx)
	if !status.Jobs[0].Scheduled {
		t.Fatal(status.Jobs[0])
	}
	waitJob(t, m, status.Jobs[0].ID)
	if err = m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	m.Close()
	m, err = Open(ctx, dir, fakeBackend{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	status, err = m.Status(ctx)
	if err != nil || status.Enabled || len(status.Repositories[0].Snapshots) != 2 {
		t.Fatal(status, err)
	}
	if got, err := m.Key(repoID); err != nil || got != key {
		t.Fatal("key persistence", err)
	}
	if err = m.Disconnect(repoID, "External"); storage.ErrorCode(err) != "backup_repository_in_use" {
		t.Fatal(err)
	}
	if err = m.DeletePlan(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err = m.Disconnect(repoID, "wrong"); storage.ErrorCode(err) != "confirmation_required" {
		t.Fatal(err)
	}
	if err = m.Disconnect(repoID, "External"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(m.keyPath(repoID)); !os.IsNotExist(err) {
		t.Fatal("disconnected key remains", err)
	}
}
