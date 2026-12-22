package configadmin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

func (s *BundleSettings) Normalize() {
	if s.Network.Interfaces == nil {
		s.Network.Interfaces = []InterfaceBackup{}
	}
	for i := range s.Network.Interfaces {
		if s.Network.Interfaces[i].DNS == nil {
			s.Network.Interfaces[i].DNS = []string{}
		}
	}
	if s.Firewall.Rules == nil {
		s.Firewall.Rules = []FirewallRuleBackup{}
	}
	if s.System.NTPServers == nil {
		s.System.NTPServers = []string{}
	}
	if s.Sharing.Groups == nil {
		s.Sharing.Groups = []string{}
	}
	if s.Sharing.Users == nil {
		s.Sharing.Users = []UserBackup{}
	}
	for i := range s.Sharing.Users {
		if s.Sharing.Users[i].Groups == nil {
			s.Sharing.Users[i].Groups = []string{}
		}
	}
	if s.Sharing.Shares == nil {
		s.Sharing.Shares = []ShareBackup{}
	}
	for i := range s.Sharing.Shares {
		if s.Sharing.Shares[i].Grants == nil {
			s.Sharing.Shares[i].Grants = []GrantBackup{}
		}
	}
	if s.Docker.Projects == nil {
		s.Docker.Projects = []DockerProjectBackup{}
	}
	if s.Backup.Plans == nil {
		s.Backup.Plans = []BackupPlanBackup{}
	}
}

func ComputeChecksum(settings BundleSettings) (string, error) {
	settings.Normalize()
	raw, err := json.Marshal(settings)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func ParseAndValidateBundle(rawJSON, currentArch string) ValidateResult {
	res := ValidateResult{
		PresentSections: []string{},
		Previews:        []SectionPreview{},
		Warnings:        []string{},
		Errors:          []string{},
	}
	if len(rawJSON) == 0 || len(rawJSON) > MaxBundleBytes {
		res.Errors = append(res.Errors, "설정 파일 크기가 올바르지 않습니다 (최대 2 MiB).")
		return res
	}
	var bundle ConfigBundle
	if err := json.Unmarshal([]byte(rawJSON), &bundle); err != nil {
		res.Errors = append(res.Errors, "올바른 JSON 설정 파일이 아닙니다.")
		return res
	}
	bundle.Settings.Normalize()
	res.Format = bundle.Format
	res.Version = bundle.Version
	res.Architecture = bundle.Architecture
	res.SourceHostname = bundle.Hostname
	if !bundle.ExportedAt.IsZero() {
		ts := bundle.ExportedAt.UTC()
		res.ExportedAt = &ts
	}

	if bundle.Format != BundleFormat || bundle.Version != BundleVersion {
		res.Errors = append(res.Errors, "지원하지 않는 SatronixOS 설정 번들 형식 또는 버전입니다.")
	}
	expectedSum, err := ComputeChecksum(bundle.Settings)
	if err != nil || !strings.EqualFold(strings.TrimSpace(bundle.ChecksumSHA256), expectedSum) {
		res.Errors = append(res.Errors, "설정 번들 SHA-256 무결성 체크섬이 일치하지 않습니다.")
	} else {
		res.ChecksumValid = true
	}

	if currentArch != "" && bundle.Architecture != "" && bundle.Architecture != currentArch {
		res.Warnings = append(res.Warnings, fmt.Sprintf("다른 아키텍처(%s)에서 내보낸 설정입니다. 네트워크 장치명이 다를 수 있습니다.", bundle.Architecture))
	}
	if bundle.Settings.TLS.Enabled {
		res.Warnings = append(res.Warnings, "보안상 TLS 인증서와 개인 키는 번들에 포함되지 않습니다. 인증서가 없으면 복원 시 포트·ACME 정책만 반영됩니다.")
	}
	if len(bundle.Settings.Sharing.Users) > 0 {
		res.Warnings = append(res.Warnings, "공유 계정 비밀번호는 내보내기에서 제외됩니다. 새 서버에서는 사용자를 먼저 다시 생성한 뒤 접근 권한을 확인하세요.")
	}

	validateBundleSections(&bundle.Settings, &res)

	res.Valid = len(res.Errors) == 0 && res.ChecksumValid
	if res.Valid {
		res.Bundle = &bundle
		res.PresentSections = slices.Clone(AllSections)
	}
	return res
}

func validateBundleSections(s *BundleSettings, res *ValidateResult) {
	// Network
	for _, iface := range s.Network.Interfaces {
		if iface.Mode != "dhcp" && iface.Mode != "static" {
			res.Errors = append(res.Errors, fmt.Sprintf("네트워크 인터페이스 %s 모드가 올바르지 않습니다.", iface.Name))
			continue
		}
		if iface.Mode == "static" {
			if _, err := netip.ParseAddr(iface.Address); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("네트워크 %s 고정 IP 주소가 올바르지 않습니다.", iface.Name))
			}
			if iface.Prefix < 1 || iface.Prefix > 32 {
				res.Errors = append(res.Errors, fmt.Sprintf("네트워크 %s 서브넷 프리픽스가 올바르지 않습니다.", iface.Name))
			}
		}
	}
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionNetwork,
		Summary: fmt.Sprintf("인터페이스 %d개 · mDNS %s (%s)", len(s.Network.Interfaces), boolLabel(s.Network.MDNSEnabled), nonEmpty(s.Network.MDNSHostname, "satronix")),
	})

	// Firewall
	if s.Firewall.WebUISourceCIDR != "" {
		if _, err := netip.ParsePrefix(s.Firewall.WebUISourceCIDR); err != nil {
			res.Errors = append(res.Errors, "방화벽 웹 UI 허용 CIDR 형식이 올바르지 않습니다.")
		}
	}
	for _, rule := range s.Firewall.Rules {
		if (rule.Protocol != "tcp" && rule.Protocol != "udp") || rule.PortStart < 1 || rule.PortEnd > 65535 || rule.PortStart > rule.PortEnd {
			res.Errors = append(res.Errors, "방화벽 사용자 정의 규칙 포트/프로토콜이 올바르지 않습니다.")
		}
	}
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionFirewall,
		Summary: fmt.Sprintf("%s · SSH %s · 사용자 규칙 %d개", boolLabel(s.Firewall.Enabled), boolLabel(s.Firewall.AllowSSH), len(s.Firewall.Rules)),
	})

	// TLS
	port := s.TLS.HTTPSPort
	if port != 0 && port != 443 && (port < 1024 || port > 65535) {
		res.Errors = append(res.Errors, "TLS HTTPS 포트 번호가 허용 범위를 벗어났습니다.")
	}
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionTLS,
		Summary: fmt.Sprintf("HTTPS %s · 포트 %d · 리디렉션 %s", boolLabel(s.TLS.Enabled), nonZero(s.TLS.HTTPSPort, 443), boolLabel(s.TLS.RedirectHTTP)),
	})

	// System
	if s.System.SSHPort != 0 && (s.System.SSHPort < 1 || s.System.SSHPort > 65535) {
		res.Errors = append(res.Errors, "SSH 포트 번호가 올바르지 않습니다.")
	}
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionSystem,
		Summary: fmt.Sprintf("SSH %s (포트 %d) · 시간대 %s · NTP %s", boolLabel(s.System.SSHEnabled), nonZero(s.System.SSHPort, 22), nonEmpty(s.System.Timezone, "UTC"), boolLabel(s.System.NTPEnabled)),
	})

	// Updates
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionUpdates,
		Summary: fmt.Sprintf("자동 보안 업데이트 %s · 자동 재부팅 %s", boolLabel(s.Updates.AutoEnabled), boolLabel(s.Updates.AutoReboot)),
	})

	// Sharing
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionSharing,
		Summary: fmt.Sprintf("SMB %s · 그룹 %d · 사용자 %d · 공유 폴더 %d", boolLabel(s.Sharing.Enabled), len(s.Sharing.Groups), len(s.Sharing.Users), len(s.Sharing.Shares)),
	})

	// FileServices
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionFileServices,
		Summary: fmt.Sprintf("웹 파일 관리자 %s · SFTP %s", boolLabel(s.FileServices.WebFilesEnabled), boolLabel(s.FileServices.SFTPEnabled)),
	})

	// Docker
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionDocker,
		Summary: fmt.Sprintf("Compose 프로젝트 %d개", len(s.Docker.Projects)),
	})

	// Backup
	res.Previews = append(res.Previews, SectionPreview{
		Section: SectionBackup,
		Summary: fmt.Sprintf("데이터 백업 %s · 예약 작업 %d개", boolLabel(s.Backup.Enabled), len(s.Backup.Plans)),
	})
}

func boolLabel(v bool) string {
	if v {
		return "켜짐"
	}
	return "꺼짐"
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func nonZero(v, fallback int) int {
	if v == 0 {
		return fallback
	}
	return v
}
