//go:build linux

package networkadmin

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type LinuxBackend struct{}

func (LinuxBackend) Observe(ctx context.Context) (ObservedHost, error) {
	hostname, _ := os.Hostname()
	if raw, err := os.ReadFile("/etc/hostname"); err == nil && strings.TrimSpace(string(raw)) != "" {
		hostname = strings.TrimSpace(string(raw))
	}
	dnsServers := readDNSServers()
	gateway := readDefaultGateway()
	ifaces, err := readManagedInterfaces()
	if err != nil {
		return ObservedHost{}, err
	}
	return ObservedHost{
		Hostname:       hostname,
		DefaultGateway: gateway,
		DNSServers:     dnsServers,
		Interfaces:     ifaces,
	}, nil
}

func (LinuxBackend) ReadFile(path string) ([]byte, bool, error) {
	return ReadRegularFile(path)
}

func (LinuxBackend) ValidateNetplan(ctx context.Context, content string, present bool) error {
	if err := writeManagedFile(ManagedNetplanPath, content, present, 0600); err != nil {
		return storage.Failed("network_apply_failed")
	}
	if err := runCommand(ctx, 10*time.Second, netplanBinary, "generate"); err != nil {
		return storage.Failed("network_config_invalid")
	}
	return nil
}

func (LinuxBackend) ApplyNetplan(ctx context.Context, content string, present bool) error {
	if err := writeManagedFile(ManagedNetplanPath, content, present, 0600); err != nil {
		return storage.Failed("network_apply_failed")
	}
	if err := runCommand(ctx, 15*time.Second, netplanBinary, "generate"); err != nil {
		return storage.Failed("network_config_invalid")
	}
	if err := runCommand(ctx, 20*time.Second, netplanBinary, "apply"); err != nil {
		return storage.Failed("network_apply_failed")
	}
	// Wait briefly for DHCP/RA addresses to settle before refreshing mDNS so
	// transient link/address flapping does not trigger a self-conflict (-2.local).
	if _, active := (LinuxBackend{}).MDNSStatus(ctx); active {
		timer := time.NewTimer(3 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		_ = runCommand(ctx, 10*time.Second, systemctlBinary, "try-restart", "avahi-daemon.service")
	}
	return nil
}

func (LinuxBackend) MDNSStatus(ctx context.Context) (bool, bool) {
	info, err := os.Stat(avahiDaemonBinary)
	if err != nil || !info.Mode().IsRegular() {
		return false, false
	}
	err = runCommand(ctx, 5*time.Second, systemctlBinary, "is-active", "--quiet", "avahi-daemon.service")
	return true, err == nil
}

func (LinuxBackend) ApplyMDNS(ctx context.Context, enabled bool, configContent, dropInContent string) error {
	if err := os.MkdirAll(filepath.Dir(ManagedAvahiPath), 0755); err != nil {
		return storage.Failed("mdns_apply_failed")
	}
	if err := writeManagedFile(ManagedAvahiPath, configContent, true, 0644); err != nil {
		return storage.Failed("mdns_apply_failed")
	}
	if err := os.MkdirAll(filepath.Dir(ManagedAvahiDropIn), 0755); err != nil {
		return storage.Failed("mdns_apply_failed")
	}
	if err := writeManagedFile(ManagedAvahiDropIn, dropInContent, true, 0644); err != nil {
		return storage.Failed("mdns_apply_failed")
	}
	if err := runCommand(ctx, 10*time.Second, systemctlBinary, "daemon-reload"); err != nil {
		return storage.Failed("mdns_apply_failed")
	}
	if enabled {
		if err := runCommand(ctx, 10*time.Second, systemctlBinary, "enable", "avahi-daemon.service"); err != nil {
			return storage.Failed("mdns_apply_failed")
		}
		if err := runCommand(ctx, 15*time.Second, systemctlBinary, "restart", "avahi-daemon.service"); err != nil {
			return storage.Failed("mdns_apply_failed")
		}
		return nil
	}
	if err := runCommand(ctx, 10*time.Second, systemctlBinary, "disable", "--now", "avahi-daemon.service"); err != nil {
		return storage.Failed("mdns_apply_failed")
	}
	return nil
}

func (LinuxBackend) ApplyTraffic(ctx context.Context, commands [][]string) error {
	for _, args := range commands {
		if len(args) == 0 {
			continue
		}
		if len(args) >= 2 && args[0] == "qdisc" && args[1] == "del" {
			_ = runCommand(ctx, 5*time.Second, tcBinary, args...)
			continue
		}
		if err := runCommand(ctx, 10*time.Second, tcBinary, args...); err != nil {
			return storage.Failed("traffic_apply_failed")
		}
	}
	return nil
}

func writeManagedFile(path, content string, present bool, mode os.FileMode) error {
	if !present {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return fmt.Errorf("unsafe target: %s", path)
	}
	tmp, err := os.CreateTemp(dir, ".satronix-net-")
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

func readManagedInterfaces() ([]InterfaceInfo, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, storage.Failed("network_unavailable")
	}
	result := []InterfaceInfo{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || !IsManagedInterfaceName(iface.Name) {
			continue
		}
		if !isPhysicalEthernet(iface.Name) {
			continue
		}
		stateRaw, _ := os.ReadFile(filepath.Join("/sys/class/net", iface.Name, "operstate"))
		info := InterfaceInfo{
			Name:       iface.Name,
			Up:         iface.Flags&net.FlagUp != 0,
			State:      strings.TrimSpace(string(stateRaw)),
			MACAddress: iface.HardwareAddr.String(),
			Addresses:  []IPAddressInfo{},
		}
		if speedRaw, err := os.ReadFile(filepath.Join("/sys/class/net", iface.Name, "speed")); err == nil {
			if speed, err := strconv.ParseUint(strings.TrimSpace(string(speedRaw)), 10, 64); err == nil && speed > 0 {
				info.SpeedMbps = &speed
			}
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			ip, subnet, err := net.ParseCIDR(addr.String())
			if err != nil || !ip.IsGlobalUnicast() || ip.To4() == nil {
				continue
			}
			ones, _ := subnet.Mask.Size()
			info.Addresses = append(info.Addresses, IPAddressInfo{
				Address:    ip.String(),
				SubnetMask: net.IP(subnet.Mask).String(),
				Prefix:     ones,
			})
		}
		result = append(result, info)
	}
	return result, nil
}

func isPhysicalEthernet(name string) bool {
	typeRaw, err := os.ReadFile(filepath.Join("/sys/class/net", name, "type"))
	if err != nil || strings.TrimSpace(string(typeRaw)) != "1" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join("/sys/class/net", name))
	if err != nil {
		return false
	}
	if strings.Contains(resolved, "/devices/virtual/net/") {
		return false
	}
	return true
}

func readDNSServers() []string {
	data, err := os.ReadFile("/run/systemd/resolve/resolv.conf")
	if err != nil {
		data, err = os.ReadFile("/etc/resolv.conf")
		if err != nil {
			return []string{}
		}
	}
	servers := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" && net.ParseIP(fields[1]) != nil {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

func readDefaultGateway() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[1] != "00000000" {
			continue
		}
		gateway, err := strconv.ParseUint(fields[2], 16, 32)
		flags, flagErr := strconv.ParseUint(fields[3], 16, 32)
		if err == nil && flagErr == nil && flags&2 != 0 {
			return net.IPv4(byte(gateway), byte(gateway>>8), byte(gateway>>16), byte(gateway>>24)).String()
		}
	}
	return ""
}
