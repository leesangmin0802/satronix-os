package configadmin

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func TestExportValidateSelectiveRestoreAndReset(t *testing.T) {
	exported := BundleSettings{
		Network: NetworkBackup{
			Hostname:     "satronix-test",
			MDNSEnabled:  true,
			MDNSHostname: "satronix",
			Interfaces:   []InterfaceBackup{{Name: "eth0", Mode: "dhcp"}},
		},
		Firewall: FirewallBackup{
			Enabled:         true,
			AllowSSH:        true,
			WebUISourceCIDR: "192.168.64.0/24",
			Rules:           []FirewallRuleBackup{{Protocol: "tcp", PortStart: 8096, PortEnd: 8096, Enabled: true}},
		},
		TLS: TLSBackup{
			Enabled:      true,
			HTTPSPort:    443,
			RedirectHTTP: true,
			ACMEDomain:   "nas.example.com",
		},
		System: SystemBackup{
			SSHEnabled: true,
			SSHPort:    2222,
			Timezone:   "Asia/Seoul",
			NTPEnabled: true,
			NTPServers: []string{"pool.ntp.org"},
		},
		Updates: UpdatesBackup{AutoEnabled: true, CleanupUnused: true, RebootTime: "03:00"},
		Sharing: SharingBackup{Enabled: true, Groups: []string{"family"}, Users: []UserBackup{{Name: "alice", Enabled: true}}},
		Docker:  DockerBackup{Projects: []DockerProjectBackup{{Name: "app", YAML: "services:\n  web:\n    image: nginx:alpine\n"}}},
	}

	var firewallSynced bool
	var firewallCalled bool
	var networkCalled bool
	var resetCalled bool

	mgr := New(Hooks{
		Hostname:     func(context.Context) string { return "satronix-test" },
		Architecture: func() string { return "arm64" },
		ExportSettings: func(context.Context) (BundleSettings, error) {
			return exported, nil
		},
		RestoreFirewall: func(_ context.Context, cfg FirewallBackup) (string, string, []string, error) {
			firewallCalled = true
			return "applied", "방화벽 설정을 복원했습니다.", nil, nil
		},
		RestoreTLS: func(_ context.Context, cfg TLSBackup) (string, string, []string, error) {
			return "warning", "인증서 없이 TLS 정책만 복원했습니다.", []string{"인증서 재등록 필요"}, nil
		},
		RestoreNetwork: func(_ context.Context, cfg NetworkBackup) (string, string, []string, error) {
			networkCalled = true
			return "applied", "네트워크 설정을 복원했습니다.", nil, nil
		},
		SyncFirewall: func(context.Context) { firewallSynced = true },
		ResetSubsystems: func(context.Context) ([]string, []string, error) {
			resetCalled = true
			return []string{"관리자 비밀번호", "방화벽"}, []string{"Btrfs 데이터 볼륨"}, nil
		},
	})

	sum, err := mgr.Summary(t.Context())
	if err != nil || !sum.SensitiveExcluded || sum.Counts[SectionFirewall] != 1 {
		t.Fatalf("unexpected summary: %+v err=%v", sum, err)
	}

	bundle, err := mgr.Export(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.MarshalIndent(bundle, "", "  ")

	val := mgr.Validate(ValidateRequest{RawJSON: string(raw)})
	if !val.Valid || !val.ChecksumValid || len(val.Warnings) < 2 {
		t.Fatalf("expected valid bundle with TLS/user warnings, got %+v", val)
	}

	// Tampered bundle fails checksum verification.
	tampered := bundle
	tampered.Settings.System.SSHPort = 9999
	tamperedRaw, _ := json.Marshal(tampered)
	if bad := mgr.Validate(ValidateRequest{RawJSON: string(tamperedRaw)}); bad.Valid || bad.ChecksumValid {
		t.Fatalf("tampered bundle unexpectedly validated: %+v", bad)
	}

	// Selective restore: only firewall & tls selected (network skipped).
	res, err := mgr.Restore(t.Context(), RestoreRequest{
		Bundle:   bundle,
		Sections: []string{SectionFirewall, SectionTLS},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !firewallCalled || !firewallSynced || networkCalled {
		t.Fatalf("unexpected selective restore flags: fw=%v sync=%v net=%v", firewallCalled, firewallSynced, networkCalled)
	}
	if len(res.Results) != len(AllSections) {
		t.Fatalf("expected result entry per section, got %d", len(res.Results))
	}

	// Reset requires exact confirmation ("INITIALIZE" or hostname).
	if _, err := mgr.Reset(t.Context(), ResetRequest{Confirmation: "wrong"}); storage.ErrorCode(err) != "reset_confirmation_mismatch" {
		t.Fatalf("expected reset_confirmation_mismatch, got %v", err)
	}
	resetRes, err := mgr.Reset(t.Context(), ResetRequest{Confirmation: "satronix-test"})
	if err != nil || !resetCalled || len(resetRes.ResetItems) != 2 || len(resetRes.PreservedItems) != 1 {
		t.Fatalf("unexpected reset result: %+v err=%v", resetRes, err)
	}
}
