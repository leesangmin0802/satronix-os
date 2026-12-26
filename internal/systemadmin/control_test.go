package systemadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

type fakeControlBackend struct {
	*fakeBackend
	lastPowerAction string
	lastUnit        string
	lastAction      string
	managed         []ManagedServiceStatus
}

func (f *fakeControlBackend) ExecutePower(_ context.Context, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastPowerAction = action
	return nil
}

func (f *fakeControlBackend) ObserveManagedServices(_ context.Context, _ []ManagedServiceSpec) []ManagedServiceStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ManagedServiceStatus, len(f.managed))
	copy(out, f.managed)
	return out
}

func (f *fakeControlBackend) ControlManagedService(_ context.Context, unit string, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUnit = unit
	f.lastAction = action
	for i := range f.managed {
		if f.managed[i].Unit == unit {
			f.managed[i].Active = action != "stop"
			if action == "stop" {
				f.managed[i].SubState = "dead"
			} else {
				f.managed[i].SubState = "running"
			}
		}
	}
	return nil
}

func TestPowerAndServiceControl(t *testing.T) {
	backend := &fakeControlBackend{
		fakeBackend: newFakeBackend(),
		managed: []ManagedServiceStatus{
			{Unit: "ssh.service", Label: "SSH 서비스", Installed: true, Enabled: true, Active: true, SubState: "running"},
			{Unit: "docker.service", Label: "Docker 컨테이너", Installed: true, Enabled: true, Active: false, SubState: "dead"},
		},
	}
	mgr, err := Open(filepath.Join(t.TempDir(), "state"), backend)
	if err != nil {
		t.Fatalf("open manager: %v", err)
	}
	defer mgr.Close()

	h := Handler(mgr)

	// Invalid power action rejected.
	req := httptest.NewRequest(http.MethodPost, "/system/power", bytes.NewBufferString(`{"action":"format"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid power action, got %d", rec.Code)
	}

	// Valid power action accepted.
	req = httptest.NewRequest(http.MethodPost, "/system/power", bytes.NewBufferString(`{"action":"reboot"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || backend.lastPowerAction != "reboot" {
		t.Fatalf("expected reboot accepted, got code=%d action=%q", rec.Code, backend.lastPowerAction)
	}

	// Disallowed unit rejected (e.g. satronix-api.service must never be controllable).
	req = httptest.NewRequest(http.MethodPost, "/system/services/satronix-api.service", bytes.NewBufferString(`{"action":"stop"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed unit, got %d", rec.Code)
	}

	// Allowlisted unit start works and returns updated state.
	req = httptest.NewRequest(http.MethodPost, "/system/services/docker.service", bytes.NewBufferString(`{"action":"start"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || backend.lastUnit != "docker.service" || backend.lastAction != "start" {
		t.Fatalf("expected service start 200, got code=%d unit=%q action=%q", rec.Code, backend.lastUnit, backend.lastAction)
	}
	var snap ManagedServicesSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode services: %v", err)
	}
	if !snap.Available || len(snap.Services) != 2 || !snap.Services[1].Active {
		t.Fatalf("unexpected services snapshot: %+v", snap)
	}
}
