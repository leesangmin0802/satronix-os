package volumeagent

import (
	"context"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeRaidBackend struct{ fakeBackend }

func (b *fakeRaidBackend) CheckRaid(_ context.Context, req storage.RaidRequest) error {
	for _, disk := range req.Disks {
		if err := b.Check(context.Background(), req.Target(disk)); err != nil {
			return err
		}
	}
	return nil
}
func (b *fakeRaidBackend) CheckRepair(_ context.Context, _ storage.Job, req storage.RaidRepairRequest) error {
	return b.Check(context.Background(), req.Target())
}
func (b *fakeRaidBackend) Repair(ctx context.Context, _ storage.Job, _ storage.RaidRepairRequest, progress func(float64) error) error {
	if err := progress(30); err != nil {
		return err
	}
	select {
	case <-b.gate:
		return progress(100)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestRaidCreateAndRepairQueue(t *testing.T) {
	backend := &fakeRaidBackend{}
	ctx, cancel := context.WithCancel(context.Background())
	m, err := NewManager(ctx, t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); m.Wait() }()
	disk := fixture().Disk
	second := disk
	second.Device = "/dev/vdc"
	second.MajorMinor = "254:32"
	second.DiskSequence = "3"
	req := storage.RaidRequest{Name: "Raid", Level: "raid1", Disks: []storage.DiskIdentity{disk, second}, Confirmation: "Raid"}
	job, err := m.SubmitRaid(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	complete := awaitJob(t, m, job.ID, storage.Complete)
	if complete.Raid == nil || len(m.RaidVolumes()) != 1 || len(m.ManagedJobs()) != 1 {
		t.Fatalf("registration missing: %+v", complete)
	}
	third := disk
	third.Device = "/dev/vdd"
	third.MajorMinor = "254:48"
	third.DiskSequence = "4"
	backend.gate = make(chan struct{})
	repair := storage.RaidRepairRequest{ArrayID: job.ID, Disk: third, Confirmation: third.Device}
	work, err := m.SubmitRepair(ctx, repair)
	if err != nil {
		t.Fatal(err)
	}
	inflight := awaitJob(t, m, work.ID, storage.Rebuilding)
	if inflight.Progress == nil || *inflight.Progress != 30 || len(m.ManagedJobs()) != 2 {
		t.Fatalf("repair progress: %+v", inflight)
	}
	if _, err = m.Submit(ctx, fixture()); storage.ErrorCode(err) != "storage_busy" {
		t.Fatal(err)
	}
	close(backend.gate)
	result := awaitJob(t, m, work.ID, storage.Complete)
	if result.Progress == nil || *result.Progress != 100 || len(m.ManagedJobs()) != 1 {
		t.Fatalf("repair result: %+v", result)
	}
}
