package securityadmin

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	mu           sync.Mutex
	installed    map[string]bool
	files        map[string][]byte
	lynisRaw     string
	debDetail    string
	debFixed     string
	simRaw       string
	simAfterRaw  string
	applied      bool
	rebootCalled bool
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		installed: map[string]bool{
			"lynis":               true,
			"debsecan":            true,
			"unattended-upgrades": true,
		},
		files: map[string][]byte{
			OSReleasePath: []byte("PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nVERSION_ID=\"13\"\nVERSION_CODENAME=trixie\n"),
		},
		lynisRaw: `lynis_version=3.1.4
hardening_index=74
report_datetime_end=2026-12-23 01:00:00
warning[]=PKGS-7388|Can't find security repo|-|-|
suggestion[]=SSH-7408|Consider hardening SSH configuration|AllowTcpForwarding|-|
`,
		debDetail: `CVE-2024-52616
  DNS transaction flaw in Avahi-daemon.
  installed: avahi-daemon 0.8-16
             (built from avahi 0.8-16)
  fixed in unstable: avahi 0.8-18 (source package)

CVE-2026-10001
  TLS buffer overflow in libssl3t64.
  installed: libssl3t64 3.5.0-1
  fixed in trixie-security: openssl 3.5.0-2 (source package)
`,
		debFixed: `CVE-2026-10001 libssl3t64
`,
		simRaw: `Reading package lists...
Inst libssl3t64 [3.5.0-1] (3.5.0-2 Debian-Security:13/trixie-security [arm64])
Inst curl [8.14.1-2] (8.14.1-3 Debian:13/trixie [arm64])
Conf libssl3t64 (3.5.0-2 Debian-Security:13/trixie-security [arm64])
`,
		simAfterRaw: `Reading package lists...
Inst curl [8.14.1-2] (8.14.1-3 Debian:13/trixie [arm64])
`,
	}
}

func (b *fakeBackend) ToolInstalled(_ context.Context, pkg string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.installed[pkg]
}
func (b *fakeBackend) ReadFile(path string) ([]byte, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.files[path]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), data...), true, nil
}
func (b *fakeBackend) FileExists(path string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.files[path]
	return ok
}
func (b *fakeBackend) WriteUpdatesConf(content string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.files[ManagedUpdatesConfPath] = []byte(content)
	return nil
}
func (b *fakeBackend) RunLynis(context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lynisRaw, nil
}
func (b *fakeBackend) RunDebsecan(context.Context, string) (string, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.debDetail, b.debFixed, nil
}
func (b *fakeBackend) RunAPTUpdate(context.Context) error { return nil }
func (b *fakeBackend) SimulateUpgrade(context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.applied {
		return b.simAfterRaw, nil
	}
	return b.simRaw, nil
}
func (b *fakeBackend) ApplySecurityUpdates(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.applied = true
	b.files[RebootRequiredPath] = []byte("*** System restart required ***\n")
	b.files[RebootRequiredPkgsPath] = []byte("linux-image-6.12\nlibssl3t64\n")
	return nil
}
func (b *fakeBackend) ScheduleReboot(time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rebootCalled = true
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestAuditParsingAndAsyncRun(t *testing.T) {
	backend := newFakeBackend()
	mgr, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if _, err := mgr.RunAudit(t.Context(), TargetAll); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return !mgr.AuditSnapshot(t.Context()).Running
	})
	snap := mgr.AuditSnapshot(t.Context())
	if !snap.Lynis.Available || snap.Lynis.HardeningIndex != 74 || snap.Lynis.WarningCount != 1 || snap.Lynis.SuggestionCount != 1 {
		t.Fatalf("unexpected lynis report: %+v", snap.Lynis)
	}
	if !snap.Debsecan.Available || snap.Debsecan.TotalCVEs != 2 || snap.Debsecan.FixableCVEs != 1 || snap.Debsecan.AffectedPackages != 2 {
		t.Fatalf("unexpected debsecan report: %+v", snap.Debsecan)
	}
	if !snap.Debsecan.Findings[0].FixedInSuite || snap.Debsecan.Findings[0].Package != "libssl3t64" {
		t.Fatalf("expected fixable libssl3t64 CVE sorted first: %+v", snap.Debsecan.Findings)
	}
}

func TestUpdatesPolicyConflictCheckApplyAndReboot(t *testing.T) {
	backend := newFakeBackend()
	mgr, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	if _, err := mgr.SetUpdatesPolicy(t.Context(), UpdatesPolicy{AutoEnabled: true, RebootTime: "99:99"}); storage.ErrorCode(err) != "invalid_reboot_time" {
		t.Fatalf("expected invalid_reboot_time, got %v", err)
	}

	snap, err := mgr.SetUpdatesPolicy(t.Context(), UpdatesPolicy{
		AutoEnabled:   true,
		CleanupUnused: true,
		AutoReboot:    false,
		RebootTime:    "04:30",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Policy.AutoEnabled || snap.PendingCount != 2 || snap.SecurityPendingCount != 1 {
		t.Fatalf("unexpected updates snapshot: %+v", snap)
	}
	rawConf := string(backend.files[ManagedUpdatesConfPath])
	if !strings.Contains(rawConf, `APT::Periodic::Unattended-Upgrade "1";`) || !strings.Contains(rawConf, `Automatic-Reboot-Time "04:30";`) {
		t.Fatalf("unexpected conf rendered: %s", rawConf)
	}

	if _, err := mgr.ApplySecurityUpdates(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return !mgr.UpdatesSnapshot(t.Context()).Busy
	})
	afterApply := mgr.UpdatesSnapshot(t.Context())
	if !afterApply.RebootRequired || len(afterApply.RebootPackages) != 2 || afterApply.SecurityPendingCount != 0 {
		t.Fatalf("unexpected post-apply snapshot: %+v", afterApply)
	}

	summary := mgr.DashboardSummary()
	if !summary.RebootRequired || len(summary.RebootPackages) != 2 {
		t.Fatalf("unexpected dashboard summary: %+v", summary)
	}

	if err := mgr.RebootSystem(t.Context()); err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	rebooted := backend.rebootCalled
	backend.mu.Unlock()
	if !rebooted {
		t.Fatal("expected ScheduleReboot call")
	}

	// External modification blocks subsequent policy updates and surfaces diff.
	backend.mu.Lock()
	backend.files[ManagedUpdatesConfPath] = []byte("// edited over SSH\n")
	backend.mu.Unlock()
	conflict := mgr.UpdatesSnapshot(t.Context())
	if !conflict.ConfigConflict || conflict.ConfigDiff == "" {
		t.Fatalf("expected conflict with diff, got %+v", conflict)
	}
	if _, err := mgr.SetUpdatesPolicy(t.Context(), UpdatesPolicy{AutoEnabled: false, RebootTime: "03:00"}); storage.ErrorCode(err) != "security_updates_config_changed" {
		t.Fatalf("expected security_updates_config_changed, got %v", err)
	}
}
