package networkadmin

import (
	"crypto/sha256"
	"fmt"
	"os"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	ManagedNetplanPath  = "/etc/netplan/60-satronix.yaml"
	ManagedAvahiPath    = "/etc/satronix/avahi/avahi-daemon.conf"
	ManagedAvahiDropIn  = "/etc/systemd/system/avahi-daemon.service.d/satronix.conf"
	avahiDaemonBinary   = "/usr/sbin/avahi-daemon"
	netplanBinary       = "/usr/sbin/netplan"
	systemctlBinary     = "/usr/bin/systemctl"
	tcBinary            = "/usr/sbin/tc"
)

type netplanDocument struct {
	Network netplanNetwork `yaml:"network"`
}

type netplanNetwork struct {
	Version   int                        `yaml:"version"`
	Ethernets map[string]netplanEthernet `yaml:"ethernets"`
}

type netplanEthernet struct {
	DHCP4       bool                `yaml:"dhcp4"`
	Addresses   []string            `yaml:"addresses,omitempty"`
	Routes      []netplanRoute      `yaml:"routes,omitempty"`
	Nameservers *netplanNameservers `yaml:"nameservers,omitempty"`
}

type netplanRoute struct {
	To  string `yaml:"to"`
	Via string `yaml:"via"`
}

type netplanNameservers struct {
	Addresses []string `yaml:"addresses,omitempty"`
}

// RenderNetplan generates deterministic netplan YAML for SatronixOS-managed interfaces.
func RenderNetplan(interfaces map[string]InterfaceConfig) string {
	names := make([]string, 0, len(interfaces))
	for name := range interfaces {
		names = append(names, name)
	}
	sort.Strings(names)

	ethernets := make(map[string]netplanEthernet, len(names))
	for _, name := range names {
		cfg := interfaces[name]
		if cfg.Mode == ModeStatic {
			entry := netplanEthernet{
				DHCP4:     false,
				Addresses: []string{fmt.Sprintf("%s/%d", cfg.Address, cfg.Prefix)},
			}
			if cfg.Gateway != "" {
				entry.Routes = []netplanRoute{{To: "default", Via: cfg.Gateway}}
			}
			if len(cfg.DNS) > 0 {
				entry.Nameservers = &netplanNameservers{Addresses: cfg.DNS}
			}
			ethernets[name] = entry
		} else {
			ethernets[name] = netplanEthernet{DHCP4: true}
		}
	}

	doc := netplanDocument{
		Network: netplanNetwork{
			Version:   2,
			Ethernets: ethernets,
		},
	}
	encoded, err := yaml.Marshal(doc)
	if err != nil {
		return ""
	}
	return "# Managed by SatronixOS. Do not edit manually.\n" + string(encoded)
}

func RenderAvahiConfig(hostname string) string {
	if hostname == "" {
		hostname = DefaultMDNSHostname
	}
	return fmt.Sprintf(`# Managed by SatronixOS. Do not edit manually.
[server]
host-name=%s
use-ipv4=yes
use-ipv6=yes
allow-point-to-point=no
deny-interfaces=docker0
ratelimit-interval-usec=1000000
ratelimit-burst=1000

[wide-area]
enable-wide-area=no

[publish]
publish-addresses=yes
publish-hinfo=no
publish-workstation=no
publish-domain=yes

[reflector]
enable-reflector=no
`, hostname)
}

func RenderAvahiDropIn() string {
	return fmt.Sprintf(`# Managed by SatronixOS. Do not edit manually.
[Service]
ExecStart=
ExecStart=%s -s -f %s
`, avahiDaemonBinary, ManagedAvahiPath)
}

// ConfigurationDifference compares a managed file against expected content and reports a line/SHA-256 summary.
func ConfigurationDifference(path string, expectedPresent bool, expected string, actualPresent bool, actual []byte) string {
	if !expectedPresent && !actualPresent {
		return ""
	}
	if expectedPresent != actualPresent {
		if actualPresent {
			sum := sha256.Sum256(actual)
			return fmt.Sprintf("%s · externally created · SHA256 %x", path, sum[:6])
		}
		return fmt.Sprintf("%s · missing on disk", path)
	}
	if string(actual) == expected {
		return ""
	}
	oldLines := strings.Split(expected, "\n")
	newLines := strings.Split(string(actual), "\n")
	line := 0
	for line < min(len(oldLines), len(newLines)) && oldLines[line] == newLines[line] {
		line++
	}
	oldHash := sha256.Sum256([]byte(expected))
	newHash := sha256.Sum256(actual)
	return fmt.Sprintf("%s · line %d · SHA256 %x → %x", path, line+1, oldHash[:6], newHash[:6])
}

func ReadRegularFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("unsafe managed file: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, true, err
	}
	return data, true, nil
}
