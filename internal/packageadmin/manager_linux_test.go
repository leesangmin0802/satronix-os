//go:build linux

package packageadmin

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestManagerDeleteAndClearJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer m.Close()

	doneID := uuid.NewString()
	failedID := uuid.NewString()
	activeID := uuid.NewString()

	for _, job := range []Job{
		{ID: doneID, Action: "update", Name: "curl", State: "complete"},
		{ID: failedID, Action: "install", Name: "nginx", State: "failed", Error: "package_operation_failed"},
		{ID: activeID, Action: "refresh", Name: "", State: "applying"},
	} {
		if err := m.save(job); err != nil {
			t.Fatalf("save %s: %v", job.ID, err)
		}
	}

	if _, err := m.DeleteJob(activeID); err == nil {
		t.Fatal("expected deleting active job to fail")
	}

	remaining, err := m.DeleteJob(doneID)
	if err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 jobs remaining after deleting doneID, got %d", len(remaining))
	}

	remaining, err = m.ClearJobs()
	if err != nil {
		t.Fatalf("ClearJobs: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != activeID {
		t.Fatalf("expected only active job remaining after ClearJobs, got %+v", remaining)
	}
}
