package networkadmin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	mu          sync.Mutex
	host        ObservedHost
	files       map[string]string
	validateErr error
	applyErr    error
	installed    bool
	active       bool
	applyCalls   int
	mdnsCalls    int
	trafficCmds  [][]string
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		host: ObservedHost{
			Hostname:       "satronix-test",
			DefaultGateway: "192.168.64.1",
			DNSServers:     []string{"192.168.64.1"},
			Interfaces: []InterfaceInfo{
				{
					Name:       "enp0s1",
					Up:         true,
					State:      "up",
					MACAddress: "c6:59:ad:30:0f:6a",
					Addresses:  []IPAddressInfo{{Address: "192.168.64.2", SubnetMask: "255.255.255.0", Prefix: 24}},
				},
			},
		},
		files:     map[string]string{},
		installed: true,
		active:    true,
	}
}

func (f *fakeBackend) Observe(context.Context) (ObservedHost, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.host, nil
}

func (f *fakeBackend) ReadFile(path string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.files[path]
	if !ok {
		return nil, false, nil
	}
	return []byte(data), true, nil
}

func (f *fakeBackend) ValidateNetplan(_ context.Context, content string, present bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.validateErr != nil {
		return f.validateErr
	}
	if present {
		f.files[ManagedNetplanPath] = content
	} else {
		delete(f.files, ManagedNetplanPath)
	}
	return nil
}

func (f *fakeBackend) ApplyNetplan(_ context.Context, content string, present bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applyCalls++
	if f.applyErr != nil {
		return f.applyErr
	}
	if present {
		f.files[ManagedNetplanPath] = content
	} else {
		delete(f.files, ManagedNetplanPath)
	}
	return nil
}

func (f *fakeBackend) MDNSStatus(context.Context) (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.installed, f.active
}

func (f *fakeBackend) ApplyMDNS(_ context.Context, enabled bool, configContent, dropInContent string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mdnsCalls++
	f.files[ManagedAvahiPath] = configContent
	f.files[ManagedAvahiDropIn] = dropInContent
	f.active = enabled
	return nil
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestValidation(t *testing.T) {
	badRequests := []ApplyInterfaceRequest{
		{Interface: "lo", Mode: ModeDHCP},
		{Interface: "docker0", Mode: ModeDHCP},
		{Interface: "veth123", Mode: ModeDHCP},
		{Interface: "enp0s1", Mode: ModeDHCP, Address: "192.168.64.5"},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "127.0.0.1", Prefix: 24},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "192.168.64.0", Prefix: 24},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "192.168.64.255", Prefix: 24},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "192.168.64.50", Prefix: 32},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "192.168.64.50", Prefix: 24, Gateway: "10.0.0.1"},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "192.168.64.50", Prefix: 24, Gateway: "192.168.64.50"},
		{Interface: "enp0s1", Mode: ModeStatic, Address: "192.168.64.50", Prefix: 24, DNS: []string{"not-an-ip"}},
		{Interface: "enp0s1", Mode: "unknown"},
	}
	for _, req := range badRequests {
		if _, err := req.Normalized(); err == nil {
			t.Fatalf("expected validation error for %+v", req)
		}
	}

	cfg, err := (ApplyInterfaceRequest{
		Interface: "enp0s1",
		Mode:      ModeStatic,
		Address:   "192.168.64.50",
		Prefix:    24,
		Gateway:   "192.168.64.1",
		DNS:       []string{"192.168.64.1", "1.1.1.1", "192.168.64.1"},
	}).Normalized()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.DNS) != 2 {
		t.Fatalf("expected deduplicated DNS, got %v", cfg.DNS)
	}

	for _, badHost := range []string{"-bad", "bad-", "bad.local", "bad_host", "a b"} {
		if _, err := (MDNSRequest{Enabled: true, Hostname: badHost}).Normalized(); err == nil {
			t.Fatalf("expected mDNS hostname rejection for %q", badHost)
		}
	}
}

func TestApplyAndConfirmStaticIP(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.applyDelay = 10 * time.Millisecond
	manager.rollbackTimeout = 2 * time.Second

	snap, err := manager.ApplyInterface(t.Context(), ApplyInterfaceRequest{
		Interface: "enp0s1",
		Mode:      ModeStatic,
		Address:   "192.168.64.50",
		Prefix:    24,
		Gateway:   "192.168.64.1",
		DNS:       []string{"192.168.64.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Pending == nil || snap.Pending.TargetAddress != "192.168.64.50" {
		t.Fatalf("expected pending state, got %+v", snap.Pending)
	}

	waitUntil(t, time.Second, func() bool {
		s, err := manager.Snapshot(t.Context())
		return err == nil && s.Pending != nil && !s.Pending.Applying
	})

	confirmed, err := manager.Confirm(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Pending != nil {
		t.Fatalf("expected pending cleared after confirm")
	}
	if confirmed.Interfaces[0].Mode != ModeStatic || confirmed.Interfaces[0].Configured.Address != "192.168.64.50" {
		t.Fatalf("unexpected interface state: %+v", confirmed.Interfaces[0])
	}
	yamlData, ok, _ := backend.ReadFile(ManagedNetplanPath)
	if !ok || !strings.Contains(string(yamlData), "192.168.64.50/24") {
		t.Fatalf("unexpected netplan YAML: %s", string(yamlData))
	}
}

func TestAutoRollbackOnTimeoutAndManualRollback(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.applyDelay = 10 * time.Millisecond
	manager.rollbackTimeout = 80 * time.Millisecond

	if _, err := manager.ApplyInterface(t.Context(), ApplyInterfaceRequest{
		Interface: "enp0s1",
		Mode:      ModeStatic,
		Address:   "10.99.99.50",
		Prefix:    24,
	}); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, time.Second, func() bool {
		s, err := manager.Snapshot(t.Context())
		return err == nil && s.Pending == nil && s.LastRollbackReason == "timeout"
	})
	if _, exists, _ := backend.ReadFile(ManagedNetplanPath); exists {
		t.Fatal("expected non-existent netplan file to be removed on rollback")
	}

	// Manual rollback test with a longer timeout.
	manager.rollbackTimeout = 5 * time.Second
	if _, err := manager.ApplyInterface(t.Context(), ApplyInterfaceRequest{
		Interface: "enp0s1",
		Mode:      ModeStatic,
		Address:   "192.168.64.60",
		Prefix:    24,
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s, err := manager.Snapshot(t.Context())
		return err == nil && s.Pending != nil && !s.Pending.Applying
	})
	rolled, err := manager.Rollback(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if rolled.Pending != nil || rolled.LastRollbackReason != "user" {
		t.Fatalf("unexpected rollback snapshot: %+v", rolled)
	}
	waitUntil(t, time.Second, func() bool {
		_, exists, _ := backend.ReadFile(ManagedNetplanPath)
		return !exists
	})
}

func TestExternalConflictStopsApplyAndStartupExpiredRollback(t *testing.T) {
	dir := t.TempDir()
	backend := newFakeBackend()
	manager, err := Open(t.Context(), dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	manager.applyDelay = 5 * time.Millisecond
	manager.rollbackTimeout = 5 * time.Second

	if _, err := manager.ApplyInterface(t.Context(), ApplyInterfaceRequest{
		Interface: "enp0s1",
		Mode:      ModeStatic,
		Address:   "192.168.64.55",
		Prefix:    24,
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s, err := manager.Snapshot(t.Context())
		return err == nil && s.Pending != nil && !s.Pending.Applying
	})
	if _, err := manager.Confirm(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Simulate external edit via SSH.
	backend.mu.Lock()
	backend.files[ManagedNetplanPath] = "# edited externally\n"
	backend.mu.Unlock()

	snap, err := manager.Snapshot(t.Context())
	if err != nil || !snap.NetplanConflict || snap.NetplanIssue == "" {
		t.Fatalf("expected external netplan conflict, got %+v err=%v", snap, err)
	}
	if _, err := manager.ApplyInterface(t.Context(), ApplyInterfaceRequest{Interface: "enp0s1", Mode: ModeDHCP}); storage.ErrorCode(err) != "network_config_changed" {
		t.Fatalf("expected network_config_changed, got %v", err)
	}
	_ = manager.Close()

	// Test startup recovery of an expired pending record.
	dir2 := t.TempDir()
	backend2 := newFakeBackend()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m1, err := Open(t.Context(), dir2, backend2)
	if err != nil {
		t.Fatal(err)
	}
	m1.now = func() time.Time { return now }
	m1.applyDelay = 5 * time.Millisecond
	m1.rollbackTimeout = 30 * time.Second
	if _, err := m1.ApplyInterface(t.Context(), ApplyInterfaceRequest{
		Interface: "enp0s1",
		Mode:      ModeStatic,
		Address:   "192.168.64.77",
		Prefix:    24,
	}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s, err := m1.Snapshot(t.Context())
		return err == nil && s.Pending != nil && !s.Pending.Applying
	})
	_ = m1.Close()

	// Re-open after deadline passed; Open must roll back automatically.
	m2, err := Open(t.Context(), dir2, backend2)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	snap2, err := m2.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if snap2.Pending != nil || snap2.LastRollbackReason != "timeout" {
		t.Fatalf("expected expired pending change rolled back on startup, got %+v", snap2)
	}
}

func TestMDNSConfigurationAndAgentHTTP(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	snap, err := manager.SetMDNS(t.Context(), MDNSRequest{Enabled: true, Hostname: "my-nas"})
	if err != nil {
		t.Fatal(err)
	}
	if !snap.MDNS.Enabled || !snap.MDNS.Active || snap.MDNS.FQDN != "my-nas.local" {
		t.Fatalf("unexpected mDNS snapshot: %+v", snap.MDNS)
	}

	handler := Handler(manager)
	req := httptest.NewRequest(http.MethodPut, "/network/mdns", strings.NewReader(`{"enabled":false,"hostname":"satronix"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func (f *fakeBackend) ApplyTraffic(_ context.Context, cmds [][]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trafficCmds = append(f.trafficCmds, cmds...)
	return nil
}

func TestTrafficControlQoSAndTCCommands(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	snap, err := manager.AddTrafficRule(t.Context(), TrafficRuleRequest{
		Interface:      "enp0s1",
		Protocol:       "tcp",
		Port:           "8000-8010",
		GuaranteedKBps: 5000,
		MaxKBps:        20000,
		Priority:       "high",
		Comment:        "SMB/SFTP cap",
		Enabled:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.TrafficRules) != 1 || snap.TrafficRules[0].PortStart != 8000 || snap.TrafficRules[0].PortEnd != 8010 {
		t.Fatalf("unexpected traffic rules: %+v", snap.TrafficRules)
	}
	if len(backend.trafficCmds) < 5 {
		t.Fatalf("expected tc commands emitted, got %v", backend.trafficCmds)
	}
	joined := ""
	for _, cmd := range backend.trafficCmds {
		joined += strings.Join(cmd, " ") + "\n"
	}
	if !strings.Contains(joined, "htb default 99") || !strings.Contains(joined, "ceil 20000kbps") || !strings.Contains(joined, "0x1f40 0xfff8") {
		t.Fatalf("missing expected tc htb/u32 command parts:\n%s", joined)
	}

	id := snap.TrafficRules[0].ID
	snap, err = manager.ToggleTrafficRule(t.Context(), ToggleTrafficRuleRequest{ID: id, Enabled: false})
	if err != nil || snap.TrafficRules[0].Enabled {
		t.Fatalf("expected toggled rule disabled: %+v err=%v", snap.TrafficRules, err)
	}
	snap, err = manager.DeleteTrafficRule(t.Context(), id)
	if err != nil || len(snap.TrafficRules) != 0 {
		t.Fatalf("expected rule deleted: %+v err=%v", snap.TrafficRules, err)
	}
}
