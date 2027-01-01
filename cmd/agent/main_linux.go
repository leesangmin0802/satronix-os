//go:build linux

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/backupadmin"
	"github.com/leesangmin0802/satronix-os/internal/configadmin"
	"github.com/leesangmin0802/satronix-os/internal/dockeradmin"
	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/firewalladmin"
	"github.com/leesangmin0802/satronix-os/internal/networkadmin"
	"github.com/leesangmin0802/satronix-os/internal/packageadmin"
	"github.com/leesangmin0802/satronix-os/internal/securityadmin"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/smartadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
	"github.com/leesangmin0802/satronix-os/internal/volumeagent"
	"github.com/leesangmin0802/satronix-os/internal/webserveradmin"
	"golang.org/x/sys/unix"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

type peerListener struct {
	*net.UnixListener
	uid uint32
}

func (listener peerListener) Accept() (net.Conn, error) {
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return nil, err
		}
		raw, err := conn.SyscallConn()
		if err == nil {
			var allowed bool
			err = raw.Control(func(fd uintptr) {
				peer, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
				allowed = err == nil && peer.Uid == listener.uid
			})
			if err == nil && allowed {
				return conn, nil
			}
		}
		conn.Close()
	}
}

func main() {
	socket := flag.String("socket", volumeagent.SocketPath, "Private Unix socket")
	defaultState := os.Getenv("STATE_DIRECTORY")
	if defaultState == "" {
		defaultState = "/var/lib/satronix-agent"
	}
	state := flag.String("state-dir", defaultState, "Private job state directory")
	flag.Parse()
	if os.Geteuid() != 0 {
		log.Fatal("satronix-agent requires root on Linux")
	}
	account, err := user.Lookup("satronix-api")
	if err != nil {
		log.Fatal(err)
	}
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil || uid == 0 {
		log.Fatal("invalid API account")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	manager, err := volumeagent.NewManager(ctx, *state, volumeagent.LinuxBackend{})
	if err != nil {
		log.Fatal(err)
	}
	sharingManager, err := sharing.Open(ctx, *state, sharing.LinuxBackend{Jobs: manager.ManagedJobs})
	if err != nil {
		log.Printf("SMB sharing unavailable: %v", err)
	} else {
		defer sharingManager.Close()
	}
	dockerBackend := dockeradmin.LinuxBackend{StateDir: filepath.Join(*state, "docker")}
	if sharingManager != nil {
		dockerBackend.Sharing = sharingManager.Snapshot
	}
	dockerManager, err := dockeradmin.Open(ctx, *state, dockerBackend)
	if err != nil {
		log.Printf("Docker management unavailable: %v", err)
	}
	var files *filemanager.Manager
	if sharingManager != nil {
		files, err = filemanager.Open(*state, sharingManager.FileShares)
		if err != nil {
			log.Printf("Web file manager unavailable: %v", err)
		} else {
			files.Permissions = sharingManager.SharesFor
			files.CheckAccess = sharingManager.CheckAccess
			files.UserLimits = sharingManager.LimitsFor
			defer files.Close()
		}
	}
	var sftpManager *filemanager.SFTPManager
	if sharingManager != nil {
		sftpManager, err = filemanager.OpenSFTP(*state, sharingManager)
		if err != nil {
			log.Printf("SFTP unavailable: %v", err)
		} else {
			defer sftpManager.Close()
		}
	}
	packages, err := packageadmin.Open(ctx, *state)
	if err != nil {
		log.Printf("Package management unavailable: %v", err)
	} else {
		defer packages.Close()
	}
	var backups *backupadmin.Manager
	if sharingManager != nil {
		backend := backupadmin.LinuxBackend{StateDir: filepath.Join(*state, "backup"), ManagedJobs: manager.ManagedJobs, OpenDisk: volumeagent.OpenVerifiedDisk, Format: (volumeagent.LinuxBackend{}).Format, SourceShares: func(ctx context.Context) []backupadmin.Share {
			shares, volumes := sharingManager.FileShares(ctx)
			result := []backupadmin.Share{}
			for _, share := range shares {
				for _, volume := range volumes {
					if share.VolumeID == volume.ID {
						result = append(result, backupadmin.Share{ID: share.ID, Name: share.Name, VolumeID: volume.ID, VolumeName: volume.Name})
						break
					}
				}
			}
			return result
		}}
		backups, err = backupadmin.Open(ctx, *state, backend)
		if err != nil {
			log.Printf("Backup management unavailable: %v", err)
		} else {
			defer backups.Close()
		}
	}
	smart := smartadmin.New(ctx, smartadmin.LinuxBackend{OpenDisk: volumeagent.OpenVerifiedDisk})
	networkManager, err := networkadmin.Open(ctx, *state, networkadmin.LinuxBackend{})
	if err != nil {
		log.Printf("Network management unavailable: %v", err)
	} else {
		defer networkManager.Close()
	}
	var systemManager *systemadmin.Manager
	var firewallManager *firewalladmin.Manager
	var tlsManager *tlsadmin.Manager
	var webServerManager *webserveradmin.Manager
	tlsManager, err = tlsadmin.Open(ctx, *state, tlsadmin.LinuxBackend{
		HostIPs: func(ctx context.Context) []string {
			if networkManager == nil {
				return nil
			}
			snap, err := networkManager.Snapshot(ctx)
			if err != nil {
				return nil
			}
			ips := []string{}
			for _, iface := range snap.Interfaces {
				for _, addr := range iface.Addresses {
					ips = append(ips, addr.Address)
				}
			}
			return ips
		},
	},
		tlsadmin.WithSSHPortLookup(func(ctx context.Context) int {
			if systemManager == nil {
				return systemadmin.DefaultSSHPort
			}
			return systemManager.ActiveSSHPort(ctx)
		}),
		tlsadmin.WithOnChange(func(ctx context.Context) {
			if firewallManager != nil {
				firewallManager.SyncIfEnabled(ctx)
			}
		}),
	)
	if err != nil {
		log.Printf("TLS management unavailable: %v", err)
	} else {
		defer tlsManager.Close()
	}
	securityManager, err := securityadmin.Open(ctx, *state, securityadmin.LinuxBackend{})
	if err != nil {
		log.Printf("Security audit/update management unavailable: %v", err)
	} else {
		defer securityManager.Close()
	}
	systemManager, err = systemadmin.Open(*state, systemadmin.LinuxBackend{
		Services: func(ctx context.Context) systemadmin.ServiceStates {
			var s systemadmin.ServiceStates
			if sharingManager != nil {
				s.SMB = sharingManager.Snapshot(ctx).Active
			}
			if sftpManager != nil {
				s.SFTP = sftpManager.Status().Active
			}
			if files != nil {
				s.WebFiles = files.Snapshot(ctx).Enabled
			}
			if dockerManager != nil {
				s.Docker = dockerManager.Snapshot(ctx).Available
			}
			if backups != nil {
				if st, err := backups.Status(ctx); err == nil {
					s.Backup = st.Enabled
				}
			}
			if firewallManager != nil {
				s.Firewall = firewallManager.Snapshot(ctx).Active
			}
			if networkManager != nil {
				if snap, err := networkManager.Snapshot(ctx); err == nil {
					s.MDNS = snap.MDNS.Active
				}
			}
			if systemManager != nil {
				_, _, s.SSH, _ = (systemadmin.LinuxBackend{}).SSHRuntime(ctx)
			}
			if tlsManager != nil {
				s.HTTPS, _, _ = tlsManager.RuntimeState(ctx)
			}
			return s
		},
		BackupDeviceIDs: func() map[string]bool {
			uuids := map[string]bool{}
			if backups == nil {
				return uuids
			}
			if st, err := backups.Status(ctx); err == nil {
				for _, repo := range st.Repositories {
					if repo.FSUUID != "" {
						uuids[repo.FSUUID] = true
					}
				}
			}
			return uuids
		},
		SecuritySummary: func() *systemadmin.SecurityAlertSummary {
			if securityManager == nil {
				return nil
			}
			s := securityManager.DashboardSummary()
			return &systemadmin.SecurityAlertSummary{
				RebootRequired:       s.RebootRequired,
				RebootPackages:       s.RebootPackages,
				SecurityPendingCount: s.SecurityPendingCount,
				FixableCVECount:      s.FixableCVECount,
				LynisWarnings:        s.LynisWarnings,
				LynisScore:           s.LynisScore,
			}
		},
		CollectAlerts: func(ctx context.Context) []systemadmin.SystemAlert {
			alerts := []systemadmin.SystemAlert{}
			if sharingManager != nil {
				s := sharingManager.Snapshot(ctx)
				if s.ConfigurationChanged {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "conflict-sharing",
						Severity: "warning",
						Category: "service",
						Title:    "SMB 공유 설정 외부 변경 감지",
						Detail:   s.ConfigurationIssue,
						Href:     "#/files/services",
					})
				} else if s.Enabled && !s.Active {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "service-smb-down",
						Severity: "error",
						Category: "service",
						Title:    "SMB 파일 공유 서비스가 중지됨",
						Detail:   "활성화 상태이지만 서비스가 실행 중이지 않습니다.",
						Href:     "#/files/services",
					})
				}
			}
			if firewallManager != nil {
				f := firewallManager.Snapshot(ctx)
				if f.ConfigConflict {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "conflict-firewall",
						Severity: "warning",
						Category: "security",
						Title:    "방화벽 설정 외부 변경 감지",
						Detail:   f.ConfigIssue,
						Href:     "#/connectivity/security",
					})
				} else if f.PackageInstalled && !f.Active {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "firewall-disabled",
						Severity: "info",
						Category: "security",
						Title:    "방화벽이 비활성화되어 있습니다",
						Detail:   "보안 강화를 위해 허용된 서비스 포트만 열도록 방화벽을 켜는 것이 좋습니다.",
						Href:     "#/connectivity/security",
					})
				}
			}
			if networkManager != nil {
				if n, err := networkManager.Snapshot(ctx); err == nil {
					if n.NetplanConflict {
						alerts = append(alerts, systemadmin.SystemAlert{
							ID:       "conflict-network",
							Severity: "warning",
							Category: "service",
							Title:    "네트워크 설정(Netplan) 외부 변경 감지",
							Detail:   n.NetplanIssue,
							Href:     "#/connectivity/network",
						})
					}
					if n.MDNS.Conflict {
						alerts = append(alerts, systemadmin.SystemAlert{
							ID:       "conflict-mdns",
							Severity: "warning",
							Category: "service",
							Title:    "mDNS 설정 외부 변경 감지",
							Detail:   n.MDNS.ConflictIssue,
							Href:     "#/connectivity/network",
						})
					}
				}
			}
			if tlsManager != nil {
				t := tlsManager.Snapshot(ctx)
				if t.ConfigConflict {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "conflict-tls",
						Severity: "warning",
						Category: "security",
						Title:    "HTTPS/TLS 설정 외부 변경 감지",
						Detail:   t.ConfigIssue,
						Href:     "#/connectivity/security",
					})
				}
				if t.Enabled && t.Certificate.Present && t.Certificate.NotAfter != nil {
					remaining := time.Until(*t.Certificate.NotAfter)
					if remaining <= 0 {
						alerts = append(alerts, systemadmin.SystemAlert{
							ID:       "tls-expired",
							Severity: "error",
							Category: "security",
							Title:    "HTTPS 인증서가 만료되었습니다",
							Detail:   t.Certificate.Subject,
							Href:     "#/connectivity/security",
						})
					} else if remaining <= 30*24*time.Hour {
						alerts = append(alerts, systemadmin.SystemAlert{
							ID:       "tls-expiring",
							Severity: "warning",
							Category: "security",
							Title:    fmt.Sprintf("HTTPS 인증서 만료 임박 (%d일 남음)", int(remaining.Hours()/24)+1),
							Detail:   t.Certificate.Subject,
							Href:     "#/connectivity/security",
						})
					}
				}
			}
			if securityManager != nil {
				sec := securityManager.DashboardSummary()
				if sec.LynisWarnings > 0 {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "security-lynis-warnings",
						Severity: "warning",
						Category: "security",
						Title:    fmt.Sprintf("보안 감사(Lynis) 경고 %d건", sec.LynisWarnings),
						Detail:   "보안 점검 항목을 확인하고 권장 조치를 적용하세요.",
						Href:     "#/connectivity/security",
					})
				}
			}
			if inv, err := storage.Read(ctx); err == nil {
				if !inv.SystemIdentified {
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:       "storage-system-unidentified",
						Severity: "warning",
						Category: "storage",
						Title:    "시스템 디스크 식별 확인 필요",
						Detail:   "일부 디스크 역할이 미확인 상태입니다. 디스크 관리에서 확인하세요.",
						Href:     "#/storage/disks",
					})
				}
				for _, arr := range inv.Arrays {
					if arr.Degraded != nil && *arr.Degraded > 0 {
						alerts = append(alerts, systemadmin.SystemAlert{
							ID:       "raid-degraded-" + arr.Device,
							Severity: "error",
							Category: "storage",
							Title:    fmt.Sprintf("RAID 배열 성능 저하 (%s)", arr.Device),
							Detail:   fmt.Sprintf("저하된 구성원 %d개 · %s", *arr.Degraded, arr.State),
							Href:     "#/storage/raid",
						})
					} else if arr.SyncAction != "" && arr.SyncAction != "idle" {
						alerts = append(alerts, systemadmin.SystemAlert{
							ID:       "raid-sync-" + arr.Device,
							Severity: "info",
							Category: "storage",
							Title:    fmt.Sprintf("RAID 배열 동기화 진행 중 (%s)", arr.Device),
							Detail:   arr.SyncAction,
							Href:     "#/storage/raid",
						})
					}
				}
				for _, vol := range inv.Volumes {
					if vol.SizeBytes != nil && *vol.SizeBytes > 0 && vol.UsedBytes != nil {
						pct := int((*vol.UsedBytes * 100) / *vol.SizeBytes)
						if pct >= 95 {
							alerts = append(alerts, systemadmin.SystemAlert{
								ID:       "volume-full-" + vol.Device,
								Severity: "error",
								Category: "storage",
								Title:    fmt.Sprintf("볼륨 용량 부족 (%s · %d%% 사용)", vol.Label, pct),
								Detail:   vol.Device,
								Href:     "#/storage/volumes",
							})
						} else if pct >= 85 {
							alerts = append(alerts, systemadmin.SystemAlert{
								ID:       "volume-warn-" + vol.Device,
								Severity: "warning",
								Category: "storage",
								Title:    fmt.Sprintf("볼륨 용량 주의 (%s · %d%% 사용)", vol.Label, pct),
								Detail:   vol.Device,
								Href:     "#/storage/volumes",
							})
						}
					}
				}
			}
			if entries, _, err := (systemadmin.LinuxBackend{}).ObserveLogs(ctx, systemadmin.LogQuery{Source: "all", Level: "err", Limit: 4}); err == nil {
				for idx, entry := range entries {
					msg := entry.Message
					if len(msg) > 140 {
						msg = msg[:137] + "..."
					}
					alerts = append(alerts, systemadmin.SystemAlert{
						ID:        fmt.Sprintf("journal-%d-%s", idx, entry.Timestamp),
						Severity:  "error",
						Category:  "system",
						Title:     fmt.Sprintf("시스템 오류 로그 (%s)", entry.Unit),
						Detail:    msg,
						Href:      "#/system/logs",
						Timestamp: entry.Timestamp,
					})
				}
			}
			return alerts
		},
	})
	if err != nil {
		log.Printf("System management unavailable: %v", err)
	} else {
		defer systemManager.Close()
	}
	webServerManager, err = webserveradmin.Open(ctx, *state, webserveradmin.LinuxBackend{
		Shares: func(ctx context.Context) []webserveradmin.ShareRoot {
			if sharingManager == nil {
				return nil
			}
			shares, volumes := sharingManager.FileShares(ctx)
			volNames := map[string]string{}
			for _, v := range volumes {
				volNames[v.ID] = v.Name
			}
			out := make([]webserveradmin.ShareRoot, 0, len(shares))
			for _, sh := range shares {
				out = append(out, webserveradmin.ShareRoot{
					ID:         sh.ID,
					Name:       sh.Name,
					VolumeName: volNames[sh.VolumeID],
					Path:       sh.Path(),
				})
			}
			return out
		},
		IPs: func(ctx context.Context) []string {
			if networkManager == nil {
				return nil
			}
			snap, err := networkManager.Snapshot(ctx)
			if err != nil {
				return nil
			}
			var ips []string
			for _, iface := range snap.Interfaces {
				for _, addr := range iface.Addresses {
					ips = append(ips, addr.Address)
				}
			}
			return ips
		},
		Reserved: func(ctx context.Context) map[int]bool {
			res := map[int]bool{}
			if systemManager != nil {
				res[systemManager.ActiveSSHPort(ctx)] = true
			} else {
				res[systemadmin.DefaultSSHPort] = true
			}
			if tlsManager != nil {
				httpsOn, httpsPort, httpOpen := tlsManager.RuntimeState(ctx)
				if httpsOn {
					if httpsPort <= 0 {
						httpsPort = 443
					}
					res[httpsPort] = true
				}
				if httpOpen {
					res[80] = true
				}
			}
			if sftpManager != nil {
				st := sftpManager.Status()
				if st.Active && st.Port > 0 {
					res[st.Port] = true
				}
			}
			return res
		},
	})
	if err != nil {
		log.Printf("Web server management unavailable: %v", err)
	} else {
		defer webServerManager.Close()
	}
	firewallManager, err = firewalladmin.Open(ctx, *state, firewalladmin.LinuxBackend{
		Services: func(ctx context.Context) firewalladmin.ObservedServices {
			obs := firewalladmin.ObservedServices{
				WebUI:        true,
				SSHListening: firewalladmin.SSHServiceActive(ctx),
				SSHPort:      firewalladmin.SSHPort,
			}
			if systemManager != nil {
				obs.SSHPort = systemManager.ActiveSSHPort(ctx)
			}
			if tlsManager != nil {
				obs.HTTPSEnabled, obs.HTTPSPort, obs.HTTPOpen = tlsManager.RuntimeState(ctx)
			}
			if sharingManager != nil {
				obs.SMB = sharingManager.Snapshot(ctx).Active
			}
			if sftpManager != nil {
				st := sftpManager.Status()
				obs.SFTP = st.Active
				obs.SFTPPort = st.Port
			}
			if networkManager != nil {
				if snap, err := networkManager.Snapshot(ctx); err == nil {
					obs.MDNS = snap.MDNS.Active
				}
			}
			if webServerManager != nil {
				obs.WebServerPorts = webServerManager.ActivePorts(ctx)
			}
			return obs
		},
	})
	if err != nil {
		log.Printf("Firewall management unavailable: %v", err)
	} else {
		defer firewallManager.Close()
		if sftpManager != nil {
			sftpManager.OnChange = firewallManager.SyncIfEnabled
		}
		if webServerManager != nil {
			webServerManager.OnChange = firewallManager.SyncIfEnabled
		}
	}
	syncFirewallAfter := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			if r.Method != http.MethodGet && rec.status < 400 && firewallManager != nil {
				firewallManager.SyncIfEnabled(r.Context())
			}
		})
	}
	mux := http.NewServeMux()
	systemHandler := syncFirewallAfter(systemadmin.Handler(systemManager))
	mux.Handle("/system/", systemHandler)
	firewallHandler := firewalladmin.Handler(firewallManager)
	mux.Handle("/security/firewall", firewallHandler)
	mux.Handle("/security/firewall/", firewallHandler)
	tlsHandler := tlsadmin.Handler(tlsManager)
	mux.Handle("/security/tls", tlsHandler)
	mux.Handle("/security/tls/", tlsHandler)
	securityHandler := securityadmin.Handler(securityManager)
	mux.Handle("/security/audit", securityHandler)
	mux.Handle("/security/audit/", securityHandler)
	mux.Handle("/system/updates", securityHandler)
	mux.Handle("/system/updates/", securityHandler)
	configManager := configadmin.New(buildConfigHooks(
		networkManager, firewallManager, tlsManager, systemManager, securityManager,
		sharingManager, files, sftpManager, dockerManager, backups,
	))
	configHandler := syncFirewallAfter(configadmin.Handler(configManager))
	mux.Handle("/system/config/", configHandler)
	mux.Handle("/system/reset", configHandler)
	networkHandler := syncFirewallAfter(networkadmin.Handler(networkManager))
	mux.Handle("/network", networkHandler)
	mux.Handle("/network/", networkHandler)
	smartHandler := smartadmin.Handler(smart)
	mux.Handle("/smart", smartHandler)
	mux.Handle("/smart/", smartHandler)
	backupHandler := backupadmin.Handler(backups)
	mux.Handle("/backup", backupHandler)
	mux.Handle("/backup/", backupHandler)
	packageHandler := packageadmin.Handler(packages)
	mux.Handle("/package-admin", packageHandler)
	mux.Handle("/package-admin/", packageHandler)
	sftpHandler := syncFirewallAfter(filemanager.SFTPHandler(sftpManager))
	mux.Handle("/sftp", sftpHandler)
	mux.Handle("/sftp/", sftpHandler)
	fileHandler := filemanager.Handler(files)
	mux.Handle("/files", fileHandler)
	mux.Handle("/files/", fileHandler)
	dockerHandler := dockeradmin.Handler(dockerManager)
	mux.Handle("/docker", dockerHandler)
	mux.Handle("/docker/", dockerHandler)
	webServerHandler := syncFirewallAfter(webserveradmin.Handler(webServerManager))
	mux.Handle("/webserver", webServerHandler)
	mux.Handle("/webserver/", webServerHandler)
	sharingHandler := syncFirewallAfter(sharing.Handler(sharingManager))
	mux.Handle("/sharing", sharingHandler)
	mux.Handle("/sharing/", sharingHandler)
	mux.Handle("/", volumeagent.Handler(manager))
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: *socket, Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(*socket, 0660); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = server.Shutdown(shutdown)
	}()
	log.Print("satronix-agent listening on private Unix socket")
	if err := server.Serve(peerListener{UnixListener: listener, uid: uint32(uid)}); err != nil && err != http.ErrServerClosed {
		log.Print(err)
		cancel()
	}
	manager.Wait()
	smart.Wait()
	if dockerManager != nil {
		dockerManager.Wait()
	}
}
