//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/leesangmin0802/satronix-os/internal/backupadmin"
	"github.com/leesangmin0802/satronix-os/internal/configadmin"
	"github.com/leesangmin0802/satronix-os/internal/dockeradmin"
	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/firewalladmin"
	"github.com/leesangmin0802/satronix-os/internal/networkadmin"
	"github.com/leesangmin0802/satronix-os/internal/securityadmin"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
)

func buildConfigHooks(
	networkManager *networkadmin.Manager,
	firewallManager *firewalladmin.Manager,
	tlsManager *tlsadmin.Manager,
	systemManager *systemadmin.Manager,
	securityManager *securityadmin.Manager,
	sharingManager *sharing.Manager,
	files *filemanager.Manager,
	sftpManager *filemanager.SFTPManager,
	dockerManager *dockeradmin.Manager,
	backups *backupadmin.Manager,
) configadmin.Hooks {
	return configadmin.Hooks{
		Hostname: func(ctx context.Context) string {
			if networkManager != nil {
				if snap, err := networkManager.Snapshot(ctx); err == nil && snap.Hostname != "" {
					return snap.Hostname
				}
			}
			if h, err := os.Hostname(); err == nil && h != "" {
				return h
			}
			return "satronix"
		},
		ExportSettings: func(ctx context.Context) (configadmin.BundleSettings, error) {
			var out configadmin.BundleSettings
			if networkManager != nil {
				if snap, err := networkManager.Snapshot(ctx); err == nil {
					out.Network.Hostname = snap.Hostname
					out.Network.MDNSEnabled = snap.MDNS.Enabled
					out.Network.MDNSHostname = snap.MDNS.Hostname
					for _, iface := range snap.Interfaces {
						out.Network.Interfaces = append(out.Network.Interfaces, configadmin.InterfaceBackup{
							Name:    iface.Configured.Name,
							Mode:    iface.Configured.Mode,
							Address: iface.Configured.Address,
							Prefix:  iface.Configured.Prefix,
							Gateway: iface.Configured.Gateway,
							DNS:     slices.Clone(iface.Configured.DNS),
						})
					}
				}
			}
			if firewallManager != nil {
				snap := firewallManager.Snapshot(ctx)
				out.Firewall.Enabled = snap.Enabled
				out.Firewall.AllowSSH = snap.AllowSSH
				out.Firewall.WebUISourceCIDR = snap.WebUISourceCIDR
				for _, rule := range snap.Rules {
					out.Firewall.Rules = append(out.Firewall.Rules, configadmin.FirewallRuleBackup{
						Protocol:   rule.Protocol,
						PortStart:  rule.PortStart,
						PortEnd:    rule.PortEnd,
						SourceCIDR: rule.SourceCIDR,
						Comment:    rule.Comment,
						Enabled:    rule.Enabled,
					})
				}
			}
			if tlsManager != nil {
				snap := tlsManager.Snapshot(ctx)
				out.TLS = configadmin.TLSBackup{
					Enabled:       snap.Enabled,
					HTTPSPort:     snap.HTTPSPort,
					RedirectHTTP:  snap.RedirectHTTP,
					ACMEAutoRenew: snap.ACME.AutoRenew,
					ACMEDomain:    snap.ACME.Domain,
					ACMEEmail:     snap.ACME.Email,
					ACMEStaging:   snap.ACME.Staging,
				}
			}
			if systemManager != nil {
				ssh := systemManager.SSH(ctx)
				t, _ := systemManager.Time(ctx)
				out.System = configadmin.SystemBackup{
					SSHEnabled: ssh.Enabled,
					SSHPort:    ssh.Port,
					Timezone:   t.Timezone,
					NTPEnabled: t.NTPEnabled,
					NTPServers: slices.Clone(t.NTPServers),
				}
			}
			if securityManager != nil {
				u := securityManager.UpdatesSnapshot(ctx)
				out.Updates = configadmin.UpdatesBackup{
					AutoEnabled:   u.Policy.AutoEnabled,
					CleanupUnused: u.Policy.CleanupUnused,
					AutoReboot:    u.Policy.AutoReboot,
					RebootTime:    u.Policy.RebootTime,
				}
			}
			if sharingManager != nil {
				snap := sharingManager.Snapshot(ctx)
				out.Sharing.Enabled = snap.Enabled
				for _, g := range snap.Groups {
					out.Sharing.Groups = append(out.Sharing.Groups, g.Name)
				}
				for _, u := range snap.Users {
					out.Sharing.Users = append(out.Sharing.Users, configadmin.UserBackup{
						Name:    u.Name,
						Groups:  slices.Clone(u.Groups),
						Enabled: u.Enabled,
					})
				}
				for _, s := range snap.Shares {
					if s.Archived || s.Deleting {
						continue
					}
					grants := make([]configadmin.GrantBackup, 0, len(s.Grants))
					for _, g := range s.Grants {
						grants = append(grants, configadmin.GrantBackup{Kind: g.Kind, Name: g.Name, Access: g.Access})
					}
					out.Sharing.Shares = append(out.Sharing.Shares, configadmin.ShareBackup{
						Name:     s.Name,
						VolumeID: s.VolumeID,
						Grants:   grants,
						Recycle:  s.Recycle,
					})
				}
			}
			if files != nil {
				out.FileServices.WebFilesEnabled = files.Snapshot(ctx).Enabled
			}
			if sftpManager != nil {
				out.FileServices.SFTPEnabled = sftpManager.Status().Enabled
			}
			if dockerManager != nil {
				snap := dockerManager.Snapshot(ctx)
				for _, p := range snap.Projects {
					yaml, err := dockerManager.ProjectYAML(p.ID)
					if err == nil {
						out.Docker.Projects = append(out.Docker.Projects, configadmin.DockerProjectBackup{Name: p.Name, YAML: yaml})
					}
				}
			}
			if backups != nil {
				if st, err := backups.Status(ctx); err == nil {
					out.Backup.Enabled = st.Enabled
					for _, p := range st.Plans {
						out.Backup.Plans = append(out.Backup.Plans, configadmin.BackupPlanBackup{
							Name:         p.Name,
							RepositoryID: p.RepositoryID,
							ShareID:      p.ShareID,
							Schedule:     p.Schedule,
							Hour:         p.Hour,
							Minute:       p.Minute,
							Weekday:      p.Weekday,
						})
					}
				}
			}
			out.Normalize()
			return out, nil
		},
		RestoreSystem: func(ctx context.Context, cfg configadmin.SystemBackup) (string, string, []string, error) {
			if systemManager == nil {
				return "skipped", "시스템 관리 미활성", nil, nil
			}
			port := cfg.SSHPort
			if port <= 0 {
				port = systemadmin.DefaultSSHPort
			}
			if _, err := systemManager.ApplySSH(ctx, systemadmin.SSHRequest{Enabled: cfg.SSHEnabled, Port: port}); err != nil {
				return "", "", nil, err
			}
			if cfg.Timezone != "" {
				if _, err := systemManager.ApplyTime(ctx, systemadmin.TimeRequest{
					Timezone:   cfg.Timezone,
					NTPEnabled: cfg.NTPEnabled,
					NTPServers: cfg.NTPServers,
				}); err != nil {
					return "warning", "SSH는 복원되었으나 시간·NTP 복원에 실패했습니다.", []string{err.Error()}, nil
				}
			}
			return "applied", fmt.Sprintf("SSH(포트 %d) 및 시간 설정을 복원했습니다.", port), nil, nil
		},
		RestoreUpdates: func(ctx context.Context, cfg configadmin.UpdatesBackup) (string, string, []string, error) {
			if securityManager == nil {
				return "skipped", "업데이트 관리 미활성", nil, nil
			}
			if _, err := securityManager.SetUpdatesPolicy(ctx, securityadmin.UpdatesPolicy{
				AutoEnabled:   cfg.AutoEnabled,
				CleanupUnused: cfg.CleanupUnused,
				AutoReboot:    cfg.AutoReboot,
				RebootTime:    cfg.RebootTime,
			}); err != nil {
				return "", "", nil, err
			}
			return "applied", "자동 보안 업데이트 정책을 복원했습니다.", nil, nil
		},
		RestoreSharing: func(ctx context.Context, cfg configadmin.SharingBackup) (string, string, []string, error) {
			if sharingManager == nil {
				return "skipped", "공유 관리 미활성", nil, nil
			}
			action := "disable"
			if cfg.Enabled {
				action = "enable"
			}
			if _, err := sharingManager.Perform(ctx, sharing.Action{Action: action}); err != nil {
				return "", "", nil, err
			}
			details := []string{}
			snap := sharingManager.Snapshot(ctx)
			existingGroups := map[string]bool{}
			for _, g := range snap.Groups {
				existingGroups[g.Name] = true
			}
			for _, g := range cfg.Groups {
				if !existingGroups[g] {
					if _, err := sharingManager.Perform(ctx, sharing.Action{Action: "add-group", Name: g}); err == nil {
						existingGroups[g] = true
					}
				}
			}
			snap = sharingManager.Snapshot(ctx)
			existingUsers := map[string]bool{}
			for _, u := range snap.Users {
				if !u.Deleted {
					existingUsers[u.Name] = true
				}
			}
			for _, u := range cfg.Users {
				if !existingUsers[u.Name] {
					details = append(details, fmt.Sprintf("공유 계정 %s는 비밀번호 미포함으로 건너뛰었습니다.", u.Name))
				}
			}
			existingVols := map[string]bool{}
			for _, v := range snap.Volumes {
				existingVols[v.ID] = true
			}
			existingShares := map[string]bool{}
			for _, s := range snap.Shares {
				existingShares[s.Name] = true
			}
			for _, s := range cfg.Shares {
				if existingShares[s.Name] {
					continue
				}
				if !existingVols[s.VolumeID] {
					details = append(details, fmt.Sprintf("공유 %s의 볼륨(%s)이 없어 건너뛰었습니다.", s.Name, s.VolumeID))
					continue
				}
				var grants []sharing.Grant
				for _, g := range s.Grants {
					if g.Kind == "user" && !existingUsers[g.Name] {
						continue
					}
					grants = append(grants, sharing.Grant{Kind: g.Kind, Name: g.Name, Access: g.Access})
				}
				if _, err := sharingManager.Perform(ctx, sharing.Action{
					Action:   "add-share",
					Name:     s.Name,
					VolumeID: s.VolumeID,
					Recycle:  s.Recycle,
					Grants:   grants,
				}); err != nil {
					details = append(details, fmt.Sprintf("공유 %s 생성 건너뜀: %v", s.Name, err))
				}
			}
			if len(details) > 0 {
				return "warning", "SMB 및 일부 공유 설정을 복원했습니다.", details, nil
			}
			return "applied", "SMB 및 공유 폴더 설정을 복원했습니다.", nil, nil
		},
		RestoreFileServices: func(ctx context.Context, cfg configadmin.FileServicesBackup) (string, string, []string, error) {
			if files != nil {
				if err := files.SetEnabled(cfg.WebFilesEnabled); err != nil {
					return "", "", nil, err
				}
			}
			if sftpManager != nil {
				if err := sftpManager.SetEnabled(cfg.SFTPEnabled); err != nil {
					return "", "", nil, err
				}
			}
			return "applied", "웹 파일 관리자 및 SFTP 상태를 복원했습니다.", nil, nil
		},
		RestoreDocker: func(ctx context.Context, cfg configadmin.DockerBackup) (string, string, []string, error) {
			if dockerManager == nil {
				return "skipped", "Docker 관리 미활성", nil, nil
			}
			snap := dockerManager.Snapshot(ctx)
			existing := map[string]bool{}
			for _, p := range snap.Projects {
				existing[p.Name] = true
			}
			details := []string{}
			saved := 0
			for _, p := range cfg.Projects {
				if existing[p.Name] {
					details = append(details, fmt.Sprintf("Compose %s는 이미 존재하여 건너뛰었습니다.", p.Name))
					continue
				}
				if _, err := dockerManager.Submit(ctx, dockeradmin.Action{Action: "save", Name: p.Name, YAML: p.YAML}); err != nil {
					details = append(details, fmt.Sprintf("Compose %s 복원 실패: %v", p.Name, err))
				} else {
					saved++
				}
			}
			if len(details) > 0 {
				return "warning", fmt.Sprintf("Compose 프로젝트 %d개를 복원했습니다.", saved), details, nil
			}
			return "applied", fmt.Sprintf("Compose 프로젝트 %d개를 복원했습니다.", saved), nil, nil
		},
		RestoreBackup: func(ctx context.Context, cfg configadmin.BackupSection) (string, string, []string, error) {
			if backups == nil {
				return "skipped", "백업 관리 미활성", nil, nil
			}
			if err := backups.SetEnabled(cfg.Enabled); err != nil {
				return "", "", nil, err
			}
			if len(cfg.Plans) > 0 {
				return "warning", "백업 활성화 상태를 복원했습니다. 외장 디스크 복구 키 연결 후 일정을 다시 연결하세요.", nil, nil
			}
			return "applied", "데이터 백업 활성 상태를 복원했습니다.", nil, nil
		},
		RestoreTLS: func(ctx context.Context, cfg configadmin.TLSBackup) (string, string, []string, error) {
			if tlsManager == nil {
				return "skipped", "TLS 관리 미활성", nil, nil
			}
			if _, err := tlsManager.SetACMEConfig(ctx, tlsadmin.ACMEConfigRequest{
				AutoRenew: cfg.ACMEAutoRenew,
				Domain:    cfg.ACMEDomain,
				Email:     cfg.ACMEEmail,
				Staging:   cfg.ACMEStaging,
			}); err != nil {
				return "", "", nil, err
			}
			port := cfg.HTTPSPort
			if port == 0 {
				port = tlsadmin.DefaultHTTPSPort
			}
			snap := tlsManager.Snapshot(ctx)
			if cfg.Enabled && !snap.Certificate.Present {
				if _, err := tlsManager.ApplyPolicy(ctx, tlsadmin.PolicyRequest{Enabled: false, HTTPSPort: port, RedirectHTTP: false}); err == nil {
					_, _ = tlsManager.Confirm(ctx)
				}
				return "warning", "ACME·포트 설정만 복원했습니다. 인증서 생성·발급 후 HTTPS를 켜세요.", nil, nil
			}
			if _, err := tlsManager.ApplyPolicy(ctx, tlsadmin.PolicyRequest{Enabled: cfg.Enabled, HTTPSPort: port, RedirectHTTP: cfg.RedirectHTTP}); err != nil {
				return "", "", nil, err
			}
			_, _ = tlsManager.Confirm(ctx)
			return "applied", "HTTPS 및 Let's Encrypt 정책을 복원했습니다.", nil, nil
		},
		RestoreNetwork: func(ctx context.Context, cfg configadmin.NetworkBackup) (string, string, []string, error) {
			if networkManager == nil {
				return "skipped", "네트워크 관리 미활성", nil, nil
			}
			if _, err := networkManager.SetMDNS(ctx, networkadmin.MDNSRequest{
				Enabled:  cfg.MDNSEnabled,
				Hostname: cfg.MDNSHostname,
			}); err != nil {
				return "", "", nil, err
			}
			snap, err := networkManager.Snapshot(ctx)
			if err != nil {
				return "warning", "mDNS 설정만 복원했습니다.", []string{err.Error()}, nil
			}
			avail := map[string]bool{}
			for _, iface := range snap.Interfaces {
				avail[iface.Name] = true
			}
			details := []string{}
			for _, iface := range cfg.Interfaces {
				if !avail[iface.Name] {
					details = append(details, fmt.Sprintf("인터페이스 %s를 찾을 수 없어 건너뛰었습니다.", iface.Name))
					continue
				}
				if _, err := networkManager.ApplyInterface(ctx, networkadmin.ApplyInterfaceRequest{
					Interface: iface.Name,
					Mode:      iface.Mode,
					Address: iface.Address,
					Prefix:  iface.Prefix,
					Gateway: iface.Gateway,
					DNS:     iface.DNS,
				}); err != nil {
					details = append(details, fmt.Sprintf("인터페이스 %s 복원 실패: %v", iface.Name, err))
				} else {
					_, _ = networkManager.Confirm(ctx)
				}
			}
			if len(details) > 0 {
				return "warning", "네트워크 및 mDNS 일부 항목을 복원했습니다.", details, nil
			}
			return "applied", "네트워크 및 mDNS 설정을 복원했습니다.", nil, nil
		},
		RestoreFirewall: func(ctx context.Context, cfg configadmin.FirewallBackup) (string, string, []string, error) {
			if firewallManager == nil {
				return "skipped", "방화벽 관리 미활성", nil, nil
			}
			snap := firewallManager.Snapshot(ctx)
			for _, existing := range snap.Rules {
				_, _ = firewallManager.DeleteRule(ctx, existing.ID)
			}
			details := []string{}
			for _, r := range cfg.Rules {
				portExpr := fmt.Sprintf("%d", r.PortStart)
				if r.PortEnd > r.PortStart {
					portExpr = fmt.Sprintf("%d-%d", r.PortStart, r.PortEnd)
				}
				if _, err := firewallManager.AddRule(ctx, firewalladmin.RuleRequest{
					Protocol:   r.Protocol,
					Port:       portExpr,
					SourceCIDR: r.SourceCIDR,
					Comment:    r.Comment,
					Enabled:    r.Enabled,
				}); err != nil {
					details = append(details, fmt.Sprintf("규칙(%s %s) 복원 실패: %v", r.Protocol, portExpr, err))
				}
			}
			if _, err := firewallManager.ApplyPolicy(ctx, firewalladmin.PolicyRequest{
				Enabled:         cfg.Enabled,
				AllowSSH:        cfg.AllowSSH,
				WebUISourceCIDR: cfg.WebUISourceCIDR,
			}); err != nil {
				return "", "", details, err
			}
			_, _ = firewallManager.Confirm(ctx)
			if len(details) > 0 {
				return "warning", "방화벽 정책을 복원했으나 일부 규칙을 건너뛰었습니다.", details, nil
			}
			return "applied", "방화벽 정책 및 규칙을 복원했습니다.", nil, nil
		},
		SyncFirewall: func(ctx context.Context) {
			if firewallManager != nil {
				firewallManager.SyncIfEnabled(ctx)
			}
		},
		ResetSubsystems: func(ctx context.Context) ([]string, []string, error) {
			resetItems := []string{}
			var errs []string
			if firewallManager != nil {
				if err := firewallManager.Reset(ctx); err != nil {
					errs = append(errs, "firewall: "+err.Error())
				} else {
					resetItems = append(resetItems, "방화벽 규칙 및 정책")
				}
			}
			if tlsManager != nil {
				if err := tlsManager.Reset(ctx); err != nil {
					errs = append(errs, "tls: "+err.Error())
				} else {
					resetItems = append(resetItems, "HTTPS 및 TLS 인증서")
				}
			}
			if networkManager != nil {
				if err := networkManager.Reset(ctx); err != nil {
					errs = append(errs, "network: "+err.Error())
				} else {
					resetItems = append(resetItems, "네트워크 및 mDNS 관리 설정")
				}
			}
			if systemManager != nil {
				if err := systemManager.Reset(ctx); err != nil {
					errs = append(errs, "system: "+err.Error())
				} else {
					resetItems = append(resetItems, "SSH 포트 및 시간·NTP 설정")
				}
			}
			if securityManager != nil {
				if err := securityManager.Reset(ctx); err != nil {
					errs = append(errs, "security: "+err.Error())
				} else {
					resetItems = append(resetItems, "보안 점검 기록 및 자동 업데이트 설정")
				}
			}
			if files != nil {
				_ = files.SetEnabled(false)
			}
			if sftpManager != nil {
				_ = sftpManager.SetEnabled(false)
			}
			resetItems = append(resetItems, "웹 파일 관리자 및 SFTP 비활성화")
			if sharingManager != nil {
				if err := sharingManager.Reset(ctx); err != nil {
					errs = append(errs, "sharing: "+err.Error())
				} else {
					resetItems = append(resetItems, "SMB 사용자·그룹·공유 설정")
				}
			}
			if dockerManager != nil {
				if err := dockerManager.Reset(); err != nil {
					errs = append(errs, "docker: "+err.Error())
				} else {
					resetItems = append(resetItems, "저장된 Docker Compose 정의")
				}
			}
			if backups != nil {
				if err := backups.Reset(); err != nil {
					errs = append(errs, "backup: "+err.Error())
				} else {
					resetItems = append(resetItems, "데이터 백업 일정 및 저장소 연결 정보")
				}
			}
			resetItems = append(resetItems, "웹 관리자 계정(admin 초기 비밀번호 변경 상태로 복원)")
			preserved := []string{
				"Debian 시스템 OS 및 설치된 시스템 패키지",
				"/srv/satronix/volumes 아래의 Btrfs 데이터 볼륨과 저장된 파일",
				"외장 백업 디스크의 암호화된 Restic 백업 데이터",
				"기본 시스템 네트워크(50-cloud-init.yaml) 및 SSH 데몬 접속",
			}
			if len(errs) > 0 {
				return resetItems, preserved, fmt.Errorf("reset errors: %s", strings.Join(errs, "; "))
			}
			return resetItems, preserved, nil
		},
	}
}
