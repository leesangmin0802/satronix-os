package firewalladmin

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
	installed   bool
	active      bool
	services    ObservedServices
	files       map[string]string
	validateErr error
	applyErr    error
	applyCalls  int
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		installed: true,
		services: ObservedServices{
			WebUI:        true,
			SSHListening: true,
			SMB:          true,
			SFTP:         false,
			MDNS:         true,
		},
		files: map[string]string{},
	}
}

func (f *fakeBackend) PackageInstalled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.installed
}

func (f *fakeBackend) TableActive(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active
}

func (f *fakeBackend) ObserveServices(context.Context) ObservedServices {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.services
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

func (f *fakeBackend) ValidateNFT(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validateErr
}

func (f *fakeBackend) ApplyNFT(_ context.Context, content string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applyCalls++
	if f.applyErr != nil {
		return f.applyErr
	}
	f.files[ManagedNFTPath] = content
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

func TestValidationAndRenderNFT(t *testing.T) {
	for _, bad := range []string{"0", "65536", "8000-7999", "1000-2500", "abc"} {
		if _, _, err := ParsePortSpec(bad); err == nil {
			t.Fatalf("expected invalid port for %q", bad)
		}
	}
	start, end, err := ParsePortSpec("8000-8010")
	if err != nil || start != 8000 || end != 8010 {
		t.Fatalf("unexpected port parse: %d-%d err=%v", start, end, err)
	}

	if _, err := NormalizeSourceCIDR("0.0.0.0/0"); err == nil {
		t.Fatal("expected unspecified CIDR rejection")
	}
	cidr, err := NormalizeSourceCIDR("192.168.64.25")
	if err != nil || cidr != "192.168.64.25/32" {
		t.Fatalf("expected normalized /32 CIDR, got %q err=%v", cidr, err)
	}

	state := State{
		Enabled:         true,
		AllowSSH:        true,
		WebUISourceCIDR: "192.168.64.0/24",
		Rules: []CustomRule{
			{ID: "r1", Protocol: "tcp", PortStart: 8096, PortEnd: 8096, SourceCIDR: "192.168.64.0/24", Enabled: true},
			{ID: "r2", Protocol: "udp", PortStart: 9000, PortEnd: 9005, Enabled: false},
		},
	}
	nft := RenderNFT(state, ObservedServices{WebUI: true, SMB: true, SFTP: false, MDNS: true})
	if strings.Contains(nft, "flush ruleset") {
		t.Fatal("firewall rules must never flush Docker/system rulesets")
	}
	for _, expected := range []string{
		"table inet satronix_firewall",
		"policy drop;",
		"ip saddr 192.168.64.0/24 tcp dport 8080 accept",
		"tcp dport 22 accept",
		"tcp dport 445 accept",
		"udp dport 5353 accept",
		"ip saddr 192.168.64.0/24 tcp dport 8096 accept",
		"icmp type echo-request limit rate 10/second burst 20 packets accept",
		"icmpv6 type echo-request limit rate 10/second burst 20 packets accept",
	} {
		if !strings.Contains(nft, expected) {
			t.Fatalf("missing %q in nft:\n%s", expected, nft)
		}
	}
	for _, unexpected := range []string{"2222", "9000-9005"} {
		if strings.Contains(nft, unexpected) {
			t.Fatalf("unexpected %q in nft:\n%s", unexpected, nft)
		}
	}
}

func TestPolicyApplyConfirmAndAutoRollback(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.applyDelay = 10 * time.Millisecond
	manager.rollbackTimeout = 2 * time.Second

	snap, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, AllowSSH: true})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Pending == nil || !snap.Pending.TargetEnabled {
		t.Fatalf("expected pending policy change, got %+v", snap.Pending)
	}
	waitUntil(t, time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return s.Pending != nil && !s.Pending.Applying && s.Active
	})

	confirmed, err := manager.Confirm(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Pending != nil || !confirmed.Enabled || !confirmed.Active {
		t.Fatalf("unexpected confirmed state: %+v", confirmed)
	}

	// Now test timeout auto-rollback when restricting SSH/WebUI.
	manager.rollbackTimeout = 80 * time.Millisecond
	if _, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, AllowSSH: false, WebUISourceCIDR: "10.99.0.0/24"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return s.Pending == nil && s.LastRollbackReason == "timeout"
	})
	after := manager.Snapshot(t.Context())
	if !after.AllowSSH || after.WebUISourceCIDR != "" {
		t.Fatalf("expected prior policy restored on timeout, got %+v", after)
	}
}

func TestRulesSyncAndExternalConflict(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.applyDelay = 5 * time.Millisecond
	manager.rollbackTimeout = 2 * time.Second

	if _, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, AllowSSH: true}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return s.Pending != nil && !s.Pending.Applying
	})
	if _, err := manager.Confirm(t.Context()); err != nil {
		t.Fatal(err)
	}

	snap, err := manager.AddRule(t.Context(), RuleRequest{Protocol: "tcp", Port: "8096", SourceCIDR: "192.168.64.0/24", Comment: "Media", Enabled: true})
	if err != nil || len(snap.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %+v err=%v", snap.Rules, err)
	}
	if _, err := manager.AddRule(t.Context(), RuleRequest{Protocol: "tcp", Port: "8096", SourceCIDR: "192.168.64.0/24", Enabled: true}); storage.ErrorCode(err) != "firewall_rule_exists" {
		t.Fatalf("expected duplicate rule rejection, got %v", err)
	}

	// Simulate enabling SFTP and calling SyncIfEnabled.
	backend.mu.Lock()
	backend.services.SFTP = true
	backend.mu.Unlock()
	manager.SyncIfEnabled(t.Context())
	nftData, ok, _ := backend.ReadFile(ManagedNFTPath)
	if !ok || !strings.Contains(string(nftData), "tcp dport 2222 accept") {
		t.Fatalf("expected SFTP port synced into nftables:\n%s", string(nftData))
	}

	// Simulate external modification of satronix.nft.
	backend.mu.Lock()
	backend.files[ManagedNFTPath] = "# externally modified\n"
	backend.mu.Unlock()

	conflictSnap := manager.Snapshot(t.Context())
	if !conflictSnap.ConfigConflict || conflictSnap.ConfigIssue == "" {
		t.Fatalf("expected external config conflict, got %+v", conflictSnap)
	}
	if _, err := manager.DeleteRule(t.Context(), snap.Rules[0].ID); storage.ErrorCode(err) != "firewall_config_changed" {
		t.Fatalf("expected firewall_config_changed, got %v", err)
	}

	handler := Handler(manager)
	req := httptest.NewRequest(http.MethodGet, "/security/firewall", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestFirewallDropPriorityAndAutoBlock(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.applyDelay = 5 * time.Millisecond
	manager.rollbackTimeout = 2 * time.Second

	if _, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, AllowSSH: true}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return s.Pending != nil && !s.Pending.Applying
	})
	if _, err := manager.Confirm(t.Context()); err != nil {
		t.Fatal(err)
	}

	s1, err := manager.AddRule(t.Context(), RuleRequest{Action: "drop", Protocol: "all", SourceCIDR: "203.0.113.5", Comment: "Block scanner", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := manager.AddRule(t.Context(), RuleRequest{Action: "accept", Protocol: "tcp", Port: "8096", Comment: "Media", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Rules) != 2 || s2.Rules[0].ID != s1.Rules[0].ID {
		t.Fatalf("expected preserved rule order: %+v", s2.Rules)
	}
	moved, err := manager.MoveRule(t.Context(), MoveRuleRequest{ID: s2.Rules[1].ID, Direction: "up"})
	if err != nil || moved.Rules[0].ID != s2.Rules[1].ID {
		t.Fatalf("expected rule moved up: %+v err=%v", moved.Rules, err)
	}

	ab, err := manager.SetAutoBlock(t.Context(), AutoBlockPolicy{
		Enabled:       true,
		MaxAttempts:   3,
		WindowMinutes: 5,
		BlockMinutes:  30,
		AllowCIDRs:    []string{"192.168.64.0/24"},
	})
	if err != nil || !ab.AutoBlock.Enabled {
		t.Fatalf("expected AutoBlock enabled: %+v err=%v", ab.AutoBlock, err)
	}
	for i := 0; i < 4; i++ {
		if manager.RecordAuthFailure(t.Context(), "192.168.64.10:12345") {
			t.Fatal("allowlisted IP should not be blocked")
		}
	}
	if manager.RecordAuthFailure(t.Context(), "198.51.100.42:5555") || manager.RecordAuthFailure(t.Context(), "198.51.100.42:5555") {
		t.Fatal("expected block only on 3rd failure")
	}
	if !manager.RecordAuthFailure(t.Context(), "198.51.100.42:5555") {
		t.Fatal("expected block triggered on 3rd failure")
	}
	nftData, _, _ := backend.ReadFile(ManagedNFTPath)
	nft := string(nftData)
	for _, want := range []string{"ip saddr 198.51.100.42/32 drop", "ip saddr 203.0.113.5/32 drop", "tcp dport 8096 accept"} {
		if !strings.Contains(nft, want) {
			t.Fatalf("missing %q in rendered nftables:\n%s", want, nft)
		}
	}
	unblocked, err := manager.RemoveBlockIP(t.Context(), "198.51.100.42")
	if err != nil || len(unblocked.BlockedIPs) != 0 {
		t.Fatalf("expected unblocked IP removed: %+v err=%v", unblocked.BlockedIPs, err)
	}
}
