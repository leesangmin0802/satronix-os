package systemadmin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	mu       sync.Mutex
	services ServiceStates
	peers    []ConnectedClient
	sshPort  int
	sshOn    bool
	timeObs  ObservedTime
	devices  []ExternalDevice
	files    map[string]string
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		services: ServiceStates{WebFiles: true, Docker: true, Firewall: true, MDNS: true, SSH: true},
		peers:    []ConnectedClient{{IP: "192.168.64.1", Protocol: "ssh"}},
		sshPort:  22,
		sshOn:    true,
		timeObs: ObservedTime{
			Timezone:        "Asia/Seoul",
			Timezones:       []string{"Asia/Seoul", "UTC"},
			NTPEnabled:      true,
			NTPSynchronized: true,
			NTPServers:      []string{"time.cloudflare.com"},
			SystemTime:      "2026-12-22T15:00:00Z",
		},
		devices: []ExternalDevice{{Device: "/dev/sdc", Transport: "usb", Model: "Backup Drive"}},
		files:   map[string]string{},
	}
}

func (f *fakeBackend) ObserveServices(context.Context) ServiceStates {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.services
}
func (f *fakeBackend) ObservePeers(context.Context, map[int]string) []ConnectedClient {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peers
}
func (f *fakeBackend) SSHRuntime(context.Context) (bool, bool, bool, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return true, f.sshOn, f.sshOn, f.sshPort
}
func (f *fakeBackend) ApplySSH(_ context.Context, enabled bool, configContent, _ string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshOn = enabled
	f.files[ManagedSSHPath] = configContent
	if enabled {
		f.sshPort = 2220
	}
	return nil
}
func (f *fakeBackend) ObserveTime(context.Context) (ObservedTime, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.timeObs, nil
}
func (f *fakeBackend) ApplyTime(_ context.Context, req TimeRequest, configContent string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.timeObs.Timezone = req.Timezone
	f.timeObs.NTPEnabled = req.NTPEnabled
	f.timeObs.NTPServers = req.NTPServers
	f.files[ManagedTimesyncdPath] = configContent
	return nil
}
func (f *fakeBackend) ObserveExternalDevices(context.Context) ([]ExternalDevice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.devices, nil
}
func (f *fakeBackend) UnmountExternalDevice(_ context.Context, req UnmountDeviceRequest) error {
	if req.Device == "/dev/sda" {
		return storage.Failed("device_protected")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.devices {
		if f.devices[i].Device == req.Device {
			f.devices[i].InUse = false
			f.devices[i].MountPoints = nil
			return nil
		}
	}
	return storage.Failed("device_not_mounted")
}
func (f *fakeBackend) ReadFile(path string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	val, ok := f.files[path]
	if !ok {
		return nil, false, nil
	}
	return []byte(val), true, nil
}

func TestValidationAndManagers(t *testing.T) {
	for _, bad := range []SSHRequest{{Enabled: true, Port: 0}, {Enabled: true, Port: 8080}, {Enabled: true, Port: 2222}} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected SSH port validation error for %+v", bad)
		}
	}
	if _, err := (TimeRequest{Timezone: "../etc/passwd"}).Normalized(); err == nil {
		t.Fatal("expected invalid timezone rejection")
	}
	if _, err := (TimeRequest{Timezone: "Asia/Seoul", NTPServers: []string{"bad host"}}).Normalized(); err == nil {
		t.Fatal("expected invalid NTP server rejection")
	}

	backend := newFakeBackend()
	manager, err := Open(t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	ov := manager.Overview(t.Context())
	if !ov.Services.WebFiles || len(ov.Clients) != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}

	sshSnap, err := manager.ApplySSH(t.Context(), SSHRequest{Enabled: true, Port: 2220})
	if err != nil || sshSnap.Port != 2220 {
		t.Fatalf("unexpected SSH apply: %+v err=%v", sshSnap, err)
	}
	// Simulate external SSH drop-in edit.
	backend.mu.Lock()
	backend.files[ManagedSSHPath] = "Port 2299\n"
	backend.mu.Unlock()
	if _, err := manager.ApplySSH(t.Context(), SSHRequest{Enabled: true, Port: 22}); storage.ErrorCode(err) != "ssh_config_changed" {
		t.Fatalf("expected ssh_config_changed, got %v", err)
	}

	timeSnap, err := manager.ApplyTime(t.Context(), TimeRequest{Timezone: "UTC", NTPEnabled: true, NTPServers: []string{"pool.ntp.org"}})
	if err != nil || timeSnap.Timezone != "UTC" {
		t.Fatalf("unexpected time apply: %+v err=%v", timeSnap, err)
	}

	ext, err := manager.ExternalDevices(t.Context())
	if err != nil || len(ext.Devices) != 1 {
		t.Fatalf("unexpected external devices: %+v err=%v", ext, err)
	}
	if _, err := manager.UnmountExternalDevice(t.Context(), UnmountDeviceRequest{Device: "bad"}); storage.ErrorCode(err) != "invalid_device" {
		t.Fatalf("expected invalid_device, got %v", err)
	}
	if _, err := manager.UnmountExternalDevice(t.Context(), UnmountDeviceRequest{Device: "/dev/sda"}); storage.ErrorCode(err) != "device_protected" {
		t.Fatalf("expected device_protected, got %v", err)
	}
	unmounted, err := manager.UnmountExternalDevice(t.Context(), UnmountDeviceRequest{Device: ext.Devices[0].Device})
	if err != nil || len(unmounted.Devices) != 1 || unmounted.Devices[0].InUse {
		t.Fatalf("unexpected unmount result: %+v err=%v", unmounted, err)
	}

	handler := Handler(manager)
	req := httptest.NewRequest(http.MethodGet, "/system/overview", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
