package main

import (
	"context"
	"github.com/leesangmin0802/satronix-os/internal/backupadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"net/http"
	"testing"
)

type fakeBackup struct {
	fakeVolumes
	calls   int
	enabled bool
}

func (f *fakeBackup) BackupStatus(context.Context) (backupadmin.Status, error) {
	f.calls++
	return backupadmin.Status{Enabled: f.enabled}, nil
}
func (f *fakeBackup) BackupEnabled(_ context.Context, enabled bool) error {
	f.enabled = enabled
	f.calls++
	return nil
}
func (f *fakeBackup) BackupPlan(context.Context, backupadmin.Plan) (backupadmin.Plan, error) {
	return backupadmin.Plan{}, nil
}
func (f *fakeBackup) BackupDeletePlan(context.Context, string) error { return nil }
func (f *fakeBackup) BackupAction(context.Context, backupadmin.Action) (backupadmin.Job, error) {
	f.calls++
	return backupadmin.Job{}, nil
}
func (f *fakeBackup) BackupJob(context.Context, string) (backupadmin.Job, error) {
	return backupadmin.Job{}, nil
}
func (f *fakeBackup) BackupKey(context.Context, string) (string, error) {
	f.calls++
	return "fixture-key", nil
}
func (f *fakeBackup) BackupDisconnect(context.Context, string, string) error { return nil }
func TestBackupAPIRequiresCompletedAdminLogin(t *testing.T) {
	service := &fakeBackup{}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return storage.Inventory{}, nil }, "", authenticationForTest(t), service)
	assertCode(t, request(handler, http.MethodGet, "/api/backup", "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/backup", "", initial), 403)
	assertCode(t, request(handler, http.MethodGet, "/api/backup/repositories/fixture/key", "", initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodGet, "/api/backup", "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/backup/actions", `{"action":"prepare","name":"example"}`, ready), 400)
	if service.calls != 1 {
		t.Fatal("unauthenticated or invalid action reached backup agent", service.calls)
	}
}
