//go:build linux

package systemadmin

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	ssBinary          = "/usr/bin/ss"
	sshdBinary        = "/usr/sbin/sshd"
	syncBinary        = "/usr/bin/sync"
	systemctlBinary   = "/usr/bin/systemctl"
	timedatectlBinary = "/usr/bin/timedatectl"
	umountBinary      = "/usr/bin/umount"
)

type LinuxBackend struct {
	Services        func(context.Context) ServiceStates
	BackupDeviceIDs func() map[string]bool
	SecuritySummary func() *SecurityAlertSummary
	CollectAlerts   func(context.Context) []SystemAlert
}

func (b LinuxBackend) ObserveAlerts(ctx context.Context) []SystemAlert {
	if b.CollectAlerts != nil {
		return b.CollectAlerts(ctx)
	}
	return nil
}

func (b LinuxBackend) ObserveSecurity() *SecurityAlertSummary {
	if b.SecuritySummary != nil {
		return b.SecuritySummary()
	}
	return nil
}

func (b LinuxBackend) ObserveServices(ctx context.Context) ServiceStates {
	if b.Services != nil {
		return b.Services(ctx)
	}
	_, _, sshActive, _ := b.SSHRuntime(ctx)
	return ServiceStates{SSH: sshActive}
}

func (LinuxBackend) ReadFile(path string) ([]byte, bool, error) {
	return ReadRegularFile(path)
}

func (LinuxBackend) ObservePeers(ctx context.Context, ports map[int]string) []ConnectedClient {
	out, err := commandOutput(ctx, 5*time.Second, ssBinary, "-tnH", "state", "established")
	if err != nil {
		return []ConnectedClient{}
	}
	return ParseSSPeers(out, ports)
}

func ParseSSPeers(output string, ports map[int]string) []ConnectedClient {
	seen := map[string]bool{}
	clients := []ConnectedClient{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		localStr := fields[2]
		peerStr := fields[3]
		// Strip interface scope suffix on link-local addresses if present (e.g. 192.168.64.2%enp0s1:22).
		localHostPort := stripZoneFromAddrPort(localStr)
		peerHostPort := stripZoneFromAddrPort(peerStr)
		localAddr, err1 := netip.ParseAddrPort(localHostPort)
		peerAddr, err2 := netip.ParseAddrPort(peerHostPort)
		if err1 != nil || err2 != nil {
			continue
		}
		proto, ok := ports[int(localAddr.Port())]
		if !ok {
			continue
		}
		ip := peerAddr.Addr().Unmap()
		if !ip.IsValid() || ip.IsLoopback() {
			continue
		}
		key := proto + "|" + ip.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		clients = append(clients, ConnectedClient{IP: ip.String(), Protocol: proto})
	}
	sort.Slice(clients, func(i, j int) bool {
		if clients[i].Protocol != clients[j].Protocol {
			return clients[i].Protocol < clients[j].Protocol
		}
		return clients[i].IP < clients[j].IP
	})
	return clients
}

func stripZoneFromAddrPort(raw string) string {
	idx := strings.LastIndex(raw, ":")
	if idx <= 0 {
		return raw
	}
	host := raw[:idx]
	port := raw[idx+1:]
	if pct := strings.Index(host, "%"); pct >= 0 {
		host = host[:pct]
		if strings.HasPrefix(host, "[") && !strings.HasSuffix(host, "]") {
			host += "]"
		}
	}
	return host + ":" + port
}

func sshUnitName(ctx context.Context) string {
	if runCommand(ctx, 4*time.Second, systemctlBinary, "cat", "ssh.service") == nil {
		return "ssh.service"
	}
	if runCommand(ctx, 4*time.Second, systemctlBinary, "cat", "sshd.service") == nil {
		return "sshd.service"
	}
	return "ssh.service"
}

func (LinuxBackend) SSHRuntime(ctx context.Context) (installed, enabled, active bool, port int) {
	info, err := os.Stat(sshdBinary)
	if err != nil || !info.Mode().IsRegular() {
		return false, false, false, DefaultSSHPort
	}
	unit := sshUnitName(ctx)
	enabled = runCommand(ctx, 4*time.Second, systemctlBinary, "is-enabled", "--quiet", unit) == nil
	active = runCommand(ctx, 4*time.Second, systemctlBinary, "is-active", "--quiet", unit) == nil
	port = DefaultSSHPort

	if data, ok, err := ReadRegularFile(ManagedSSHPath); err == nil && ok {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && strings.EqualFold(fields[0], "Port") {
				if p, err := strconv.Atoi(fields[1]); err == nil && p > 0 && p <= 65535 {
					port = p
				}
			}
		}
	} else if out, err := commandOutput(ctx, 5*time.Second, sshdBinary, "-T"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[0] == "port" {
				if p, err := strconv.Atoi(fields[1]); err == nil && p > 0 && p <= 65535 {
					port = p
					break
				}
			}
		}
	}
	return true, enabled, active, port
}

func (LinuxBackend) ApplySSH(ctx context.Context, enabled bool, configContent string, prevContent string, prevPresent bool) error {
	if err := writeManagedFile(ManagedSSHPath, configContent, 0600); err != nil {
		return storage.Failed("ssh_apply_failed")
	}
	if err := runCommand(ctx, 8*time.Second, sshdBinary, "-t"); err != nil {
		_ = restoreOrRemove(ManagedSSHPath, prevContent, prevPresent, 0600)
		return storage.Failed("ssh_config_invalid")
	}
	unit := sshUnitName(ctx)
	if enabled {
		if err := runCommand(ctx, 10*time.Second, systemctlBinary, "enable", unit); err != nil {
			return storage.Failed("ssh_apply_failed")
		}
		if err := runCommand(ctx, 10*time.Second, systemctlBinary, "restart", unit); err != nil {
			return storage.Failed("ssh_apply_failed")
		}
		return nil
	}
	if err := runCommand(ctx, 10*time.Second, systemctlBinary, "disable", "--now", unit); err != nil {
		return storage.Failed("ssh_apply_failed")
	}
	return nil
}

func (LinuxBackend) ObserveTime(ctx context.Context) (ObservedTime, error) {
	show, err := commandOutput(ctx, 5*time.Second, timedatectlBinary, "show", "-p", "Timezone", "-p", "NTP", "-p", "NTPSynchronized")
	if err != nil {
		return ObservedTime{}, storage.Failed("time_unavailable")
	}
	obs := ObservedTime{
		Timezone:   "UTC",
		SystemTime: time.Now().UTC().Format(time.RFC3339),
	}
	for _, line := range strings.Split(show, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "Timezone":
			if v != "" {
				obs.Timezone = v
			}
		case "NTP":
			obs.NTPEnabled = v == "yes"
		case "NTPSynchronized":
			obs.NTPSynchronized = v == "yes"
		}
	}
	if tzList, err := commandOutput(ctx, 5*time.Second, timedatectlBinary, "list-timezones"); err == nil {
		for _, line := range strings.Split(tzList, "\n") {
			tz := strings.TrimSpace(line)
			if tz != "" {
				obs.Timezones = append(obs.Timezones, tz)
			}
		}
	}
	if len(obs.Timezones) == 0 {
		obs.Timezones = []string{obs.Timezone, "Asia/Seoul", "UTC"}
	}

	files := []string{"/etc/systemd/timesyncd.conf"}
	if dropins, err := filepath.Glob("/etc/systemd/timesyncd.conf.d/*.conf"); err == nil {
		sort.Strings(dropins)
		files = append(files, dropins...)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok && strings.TrimSpace(k) == "NTP" {
				if strings.TrimSpace(v) == "" {
					obs.NTPServers = nil
				} else {
					obs.NTPServers = append(obs.NTPServers, strings.Fields(v)...)
				}
			}
		}
	}
	if obs.NTPServers == nil {
		obs.NTPServers = []string{}
	}
	return obs, nil
}

func (LinuxBackend) ApplyTime(ctx context.Context, req TimeRequest, configContent string) error {
	if err := runCommand(ctx, 8*time.Second, timedatectlBinary, "set-timezone", req.Timezone); err != nil {
		return storage.Failed("invalid_timezone")
	}
	if err := writeManagedFile(ManagedTimesyncdPath, configContent, 0644); err != nil {
		return storage.Failed("time_apply_failed")
	}
	ntpFlag := "false"
	if req.NTPEnabled {
		ntpFlag = "true"
	}
	if err := runCommand(ctx, 8*time.Second, timedatectlBinary, "set-ntp", ntpFlag); err != nil {
		return storage.Failed("time_apply_failed")
	}
	_ = runCommand(ctx, 8*time.Second, systemctlBinary, "try-restart", "systemd-timesyncd.service")
	return nil
}

func (b LinuxBackend) ObserveExternalDevices(ctx context.Context) ([]ExternalDevice, error) {
	inv, err := storage.Read(ctx)
	if err != nil {
		return nil, storage.Failed("storage_unavailable")
	}
	var backupUUIDs map[string]bool
	if b.BackupDeviceIDs != nil {
		backupUUIDs = b.BackupDeviceIDs()
	}
	devices := []ExternalDevice{}
	for _, drive := range inv.Drives {
		if !drive.Removable && strings.ToLower(drive.Transport) != "usb" {
			continue
		}
		parts := make([]ExternalPartition, 0, len(drive.Partitions))
		registered := backupUUIDs[drive.FilesystemUUID]
		for _, part := range drive.Partitions {
			if backupUUIDs[part.FilesystemUUID] {
				registered = true
			}
			parts = append(parts, ExternalPartition{
				Device:      part.Device,
				SizeBytes:   part.SizeBytes,
				Filesystem:  part.Filesystem,
				MountPoints: part.MountPoints,
			})
		}
		devices = append(devices, ExternalDevice{
			Device:           drive.Device,
			Model:            drive.Model,
			Serial:           drive.Serial,
			Transport:        drive.Transport,
			SizeBytes:        drive.SizeBytes,
			Filesystem:       drive.Filesystem,
			MountPoints:      drive.MountPoints,
			InUse:            drive.InUse,
			BackupRegistered: registered,
			Partitions:       parts,
		})
	}
	return devices, nil
}

func protectedExternalMount(mp string) bool {
	clean := filepath.Clean(strings.TrimSpace(mp))
	if clean == "" || !strings.HasPrefix(clean, "/") {
		return true
	}
	for _, prefix := range []string{"/", "/boot", "/boot/efi", "/etc", "/usr", "/var", "/home", "/root", "/srv/satronix"} {
		if clean == prefix {
			return true
		}
	}
	return strings.HasPrefix(clean, "/srv/satronix/volumes/")
}

func (LinuxBackend) UnmountExternalDevice(ctx context.Context, req UnmountDeviceRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	inv, err := storage.Read(ctx)
	if err != nil {
		return storage.Failed("storage_unavailable")
	}
	var target *storage.Drive
	for i := range inv.Drives {
		if inv.Drives[i].Device == req.Device {
			target = &inv.Drives[i]
			break
		}
	}
	if target == nil {
		return storage.Failed("invalid_device")
	}
	if !target.Removable && strings.ToLower(target.Transport) != "usb" {
		return storage.Failed("device_not_external")
	}
	if target.Role == storage.System {
		return storage.Failed("device_protected")
	}
	seen := map[string]bool{}
	var mounts []string
	addMount := func(mp string) {
		mp = strings.TrimSpace(mp)
		if mp == "" || seen[mp] {
			return
		}
		seen[mp] = true
		mounts = append(mounts, mp)
	}
	for _, mp := range target.MountPoints {
		addMount(mp)
	}
	for _, part := range target.Partitions {
		for _, mp := range part.MountPoints {
			addMount(mp)
		}
	}
	if len(mounts) == 0 {
		return storage.Failed("device_not_mounted")
	}
	for _, mp := range mounts {
		if protectedExternalMount(mp) {
			return storage.Failed("device_protected")
		}
	}
	// Unmount deeper paths first so nested mount points release cleanly.
	sort.Slice(mounts, func(i, j int) bool { return len(mounts[i]) > len(mounts[j]) })
	_ = runCommand(ctx, 10*time.Second, syncBinary)
	for _, mp := range mounts {
		if err := runCommand(ctx, 15*time.Second, umountBinary, mp); err != nil {
			return storage.Failed("unmount_failed")
		}
	}
	return nil
}

func restoreOrRemove(path, content string, present bool, mode os.FileMode) error {
	if !present {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeManagedFile(path, content, mode)
}

func writeManagedFile(path, content string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return fmt.Errorf("unsafe target: %s", path)
	}
	tmp, err := os.CreateTemp(dir, ".satronix-sys-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func runCommand(ctx context.Context, timeout time.Duration, bin string, args ...string) error {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, bin, args...)
	cmd.Env = []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
	}
	return cmd.Run()
}

func commandOutput(ctx context.Context, timeout time.Duration, bin string, args ...string) (string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, bin, args...)
	cmd.Env = []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
	}
	out, err := cmd.Output()
	return string(out), err
}
