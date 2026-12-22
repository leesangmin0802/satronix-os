package configadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type Hooks struct {
	Hostname            func(context.Context) string
	Architecture        func() string
	ExportSettings      func(context.Context) (BundleSettings, error)
	RestoreNetwork      func(context.Context, NetworkBackup) (string, string, []string, error)
	RestoreFirewall     func(context.Context, FirewallBackup) (string, string, []string, error)
	RestoreTLS          func(context.Context, TLSBackup) (string, string, []string, error)
	RestoreSystem       func(context.Context, SystemBackup) (string, string, []string, error)
	RestoreUpdates      func(context.Context, UpdatesBackup) (string, string, []string, error)
	RestoreSharing      func(context.Context, SharingBackup) (string, string, []string, error)
	RestoreFileServices func(context.Context, FileServicesBackup) (string, string, []string, error)
	RestoreDocker       func(context.Context, DockerBackup) (string, string, []string, error)
	RestoreBackup       func(context.Context, BackupSection) (string, string, []string, error)
	SyncFirewall        func(context.Context)
	ResetSubsystems     func(context.Context) ([]string, []string, error)
}

type Manager struct {
	mu    sync.Mutex
	hooks Hooks
}

func New(hooks Hooks) *Manager {
	if hooks.Architecture == nil {
		hooks.Architecture = func() string { return runtime.GOARCH }
	}
	return &Manager{hooks: hooks}
}

func (m *Manager) hostname(ctx context.Context) string {
	if m.hooks.Hostname != nil {
		if h := strings.TrimSpace(m.hooks.Hostname(ctx)); h != "" {
			return h
		}
	}
	return "satronix"
}

func (m *Manager) Summary(ctx context.Context) (ConfigSummary, error) {
	if m.hooks.ExportSettings == nil {
		return ConfigSummary{}, storage.Failed("config_unavailable")
	}
	s, err := m.hooks.ExportSettings(ctx)
	if err != nil {
		return ConfigSummary{}, err
	}
	s.Normalize()
	return ConfigSummary{
		Available:         true,
		Hostname:          m.hostname(ctx),
		Architecture:      m.hooks.Architecture(),
		SensitiveExcluded: true,
		Sections:          slices.Clone(AllSections),
		Counts: map[string]int{
			SectionNetwork:      len(s.Network.Interfaces),
			SectionFirewall:     len(s.Firewall.Rules),
			SectionTLS:          1,
			SectionSystem:       len(s.System.NTPServers),
			SectionUpdates:      1,
			SectionSharing:      len(s.Sharing.Shares),
			SectionFileServices: 2,
			SectionDocker:       len(s.Docker.Projects),
			SectionBackup:       len(s.Backup.Plans),
		},
	}, nil
}

func (m *Manager) Export(ctx context.Context) (ConfigBundle, error) {
	if m.hooks.ExportSettings == nil {
		return ConfigBundle{}, storage.Failed("config_unavailable")
	}
	s, err := m.hooks.ExportSettings(ctx)
	if err != nil {
		return ConfigBundle{}, err
	}
	s.Normalize()
	checksum, err := ComputeChecksum(s)
	if err != nil {
		return ConfigBundle{}, err
	}
	return ConfigBundle{
		Format:         BundleFormat,
		Version:        BundleVersion,
		Product:        "SatronixOS",
		Architecture:   m.hooks.Architecture(),
		Hostname:       m.hostname(ctx),
		ExportedAt:     time.Now().UTC(),
		ChecksumSHA256: checksum,
		Settings:       s,
	}, nil
}

func (m *Manager) Validate(req ValidateRequest) ValidateResult {
	return ParseAndValidateBundle(req.RawJSON, m.hooks.Architecture())
}

func (m *Manager) Restore(ctx context.Context, req RestoreRequest) (RestoreResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	bundle := req.Bundle
	bundle.Settings.Normalize()
	rawBundle, err := json.Marshal(bundle)
	if err != nil {
		return RestoreResult{}, storage.Failed("invalid_config_bundle")
	}
	validation := ParseAndValidateBundle(string(rawBundle), m.hooks.Architecture())
	if !validation.Valid {
		return RestoreResult{}, storage.Failed("invalid_config_bundle")
	}

	selected := map[string]bool{}
	if len(req.Sections) == 0 {
		for _, sec := range AllSections {
			selected[sec] = true
		}
	} else {
		for _, sec := range req.Sections {
			if slices.Contains(AllSections, sec) {
				selected[sec] = true
			}
		}
	}

	results := make([]RestoreSectionResult, 0, len(AllSections))
	runSection := func(section string, fn func() (string, string, []string, error)) {
		if !selected[section] {
			results = append(results, RestoreSectionResult{
				Section: section,
				Status:  "skipped",
				Message: "복원 대상에서 제외되었습니다.",
			})
			return
		}
		if fn == nil {
			results = append(results, RestoreSectionResult{
				Section: section,
				Status:  "skipped",
				Message: "사용 가능한 복원 핸들러가 없습니다.",
			})
			return
		}
		status, msg, details, err := fn()
		if err != nil {
			results = append(results, RestoreSectionResult{
				Section: section,
				Status:  "failed",
				Message: fmt.Sprintf("적용 실패 (%s)", storage.ErrorCode(err)),
				Details: details,
			})
			return
		}
		results = append(results, RestoreSectionResult{
			Section: section,
			Status:  nonEmpty(status, "applied"),
			Message: msg,
			Details: details,
		})
	}

	runSection(SectionSystem, func() (string, string, []string, error) {
		if m.hooks.RestoreSystem == nil {
			return "skipped", "시스템 복원 비활성", nil, nil
		}
		return m.hooks.RestoreSystem(ctx, bundle.Settings.System)
	})
	runSection(SectionUpdates, func() (string, string, []string, error) {
		if m.hooks.RestoreUpdates == nil {
			return "skipped", "업데이트 정책 복원 비활성", nil, nil
		}
		return m.hooks.RestoreUpdates(ctx, bundle.Settings.Updates)
	})
	runSection(SectionSharing, func() (string, string, []string, error) {
		if m.hooks.RestoreSharing == nil {
			return "skipped", "공유 복원 비활성", nil, nil
		}
		return m.hooks.RestoreSharing(ctx, bundle.Settings.Sharing)
	})
	runSection(SectionFileServices, func() (string, string, []string, error) {
		if m.hooks.RestoreFileServices == nil {
			return "skipped", "파일 서비스 복원 비활성", nil, nil
		}
		return m.hooks.RestoreFileServices(ctx, bundle.Settings.FileServices)
	})
	runSection(SectionDocker, func() (string, string, []string, error) {
		if m.hooks.RestoreDocker == nil {
			return "skipped", "Docker 복원 비활성", nil, nil
		}
		return m.hooks.RestoreDocker(ctx, bundle.Settings.Docker)
	})
	runSection(SectionBackup, func() (string, string, []string, error) {
		if m.hooks.RestoreBackup == nil {
			return "skipped", "백업 정책 복원 비활성", nil, nil
		}
		return m.hooks.RestoreBackup(ctx, bundle.Settings.Backup)
	})
	runSection(SectionTLS, func() (string, string, []string, error) {
		if m.hooks.RestoreTLS == nil {
			return "skipped", "TLS 복원 비활성", nil, nil
		}
		return m.hooks.RestoreTLS(ctx, bundle.Settings.TLS)
	})
	runSection(SectionNetwork, func() (string, string, []string, error) {
		if m.hooks.RestoreNetwork == nil {
			return "skipped", "네트워크 복원 비활성", nil, nil
		}
		return m.hooks.RestoreNetwork(ctx, bundle.Settings.Network)
	})
	runSection(SectionFirewall, func() (string, string, []string, error) {
		if m.hooks.RestoreFirewall == nil {
			return "skipped", "방화벽 복원 비활성", nil, nil
		}
		return m.hooks.RestoreFirewall(ctx, bundle.Settings.Firewall)
	})

	if m.hooks.SyncFirewall != nil {
		m.hooks.SyncFirewall(ctx)
	}

	return RestoreResult{
		RestoredAt: time.Now().UTC(),
		Results:    results,
	}, nil
}

func (m *Manager) Reset(ctx context.Context, req ResetRequest) (ResetResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	confirm := strings.TrimSpace(req.Confirmation)
	host := m.hostname(ctx)
	if confirm == "" || (confirm != "INITIALIZE" && confirm != host) {
		return ResetResult{}, storage.Failed("reset_confirmation_mismatch")
	}

	var resetItems, preserved []string
	if m.hooks.ResetSubsystems != nil {
		var err error
		resetItems, preserved, err = m.hooks.ResetSubsystems(ctx)
		if err != nil {
			return ResetResult{}, err
		}
	}
	return ResetResult{
		ResetAt:        time.Now().UTC(),
		ResetItems:     resetItems,
		PreservedItems: preserved,
	}, nil
}
