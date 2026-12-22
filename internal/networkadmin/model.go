// Package networkadmin manages host network interfaces, safe rollback, and mDNS discovery.
package networkadmin

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	ModeDHCP   = "dhcp"
	ModeStatic = "static"

	DefaultMDNSHostname = "satronix"
	RollbackTimeout     = 90 * time.Second
	ApplyDelay          = 250 * time.Millisecond
)

var (
	interfaceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,32}$`)
	mdnsLabelPattern     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	virtualPrefixes      = []string{"lo", "docker", "veth", "br-", "virbr", "tun", "tap", "wg", "tailscale", "sit", "gre"}
)

type IPAddressInfo struct {
	Address    string `json:"address"`
	SubnetMask string `json:"subnetMask"`
	Prefix     int    `json:"prefix"`
}

type InterfaceConfig struct {
	Name    string   `json:"name"`
	Mode    string   `json:"mode"`
	Address string   `json:"address,omitempty"`
	Prefix  int      `json:"prefix,omitempty"`
	Gateway string   `json:"gateway,omitempty"`
	DNS     []string `json:"dns,omitempty"`
}

type InterfaceInfo struct {
	Name       string          `json:"name"`
	Up         bool            `json:"up"`
	State      string          `json:"state"`
	MACAddress string          `json:"macAddress"`
	SpeedMbps  *uint64         `json:"speedMbps"`
	Addresses  []IPAddressInfo `json:"addresses"`
	Mode       string          `json:"mode"`
	Configured InterfaceConfig `json:"configured"`
}

type MDNSConfig struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname"`
}

type MDNSStatus struct {
	Enabled          bool   `json:"enabled"`
	Active           bool   `json:"active"`
	Hostname         string `json:"hostname"`
	FQDN             string `json:"fqdn"`
	PackageInstalled bool   `json:"packageInstalled"`
	Conflict         bool   `json:"conflict"`
	ConflictIssue    string `json:"conflictIssue,omitempty"`
}

type PendingState struct {
	Interface        string    `json:"interface"`
	Mode             string    `json:"mode"`
	PreviousMode     string    `json:"previousMode"`
	TargetAddress    string    `json:"targetAddress,omitempty"`
	AppliedAt        time.Time `json:"appliedAt"`
	Deadline         time.Time `json:"deadline"`
	SecondsRemaining int       `json:"secondsRemaining"`
	Applying         bool      `json:"applying"`
	LastError        string    `json:"lastError,omitempty"`
}

type Snapshot struct {
	Available          bool            `json:"available"`
	Hostname           string          `json:"hostname"`
	DefaultGateway     string          `json:"defaultGateway"`
	DNSServers         []string        `json:"dnsServers"`
	Interfaces         []InterfaceInfo `json:"interfaces"`
	MDNS               MDNSStatus      `json:"mdns"`
	Pending            *PendingState   `json:"pending,omitempty"`
	NetplanConflict    bool            `json:"netplanConflict"`
	NetplanIssue       string          `json:"netplanIssue,omitempty"`
	LastRollbackReason string          `json:"lastRollbackReason,omitempty"`
	Revision           uint64          `json:"revision"`
}

type ApplyInterfaceRequest struct {
	Interface string   `json:"interface"`
	Mode      string   `json:"mode"`
	Address   string   `json:"address,omitempty"`
	Prefix    int      `json:"prefix,omitempty"`
	Gateway   string   `json:"gateway,omitempty"`
	DNS       []string `json:"dns,omitempty"`
}

type MDNSRequest struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname"`
}

type State struct {
	Interfaces         map[string]InterfaceConfig `json:"interfaces"`
	MDNS               MDNSConfig                 `json:"mdns"`
	ExpectedNetplan    string                     `json:"expectedNetplan"`
	ExpectedNetplanSet bool                       `json:"expectedNetplanSet"`
	ExpectedAvahi      string                     `json:"expectedAvahi"`
	ExpectedAvahiSet   bool                       `json:"expectedAvahiSet"`
	ExpectedDropIn     string                     `json:"expectedDropIn"`
	ExpectedDropInSet  bool                       `json:"expectedDropInSet"`
}

func EmptyState() State {
	return State{
		Interfaces: map[string]InterfaceConfig{},
		MDNS:       MDNSConfig{Enabled: true, Hostname: DefaultMDNSHostname},
	}
}

func (s State) Clone() State {
	next := s
	next.Interfaces = make(map[string]InterfaceConfig, len(s.Interfaces))
	for k, v := range s.Interfaces {
		copied := v
		if len(v.DNS) > 0 {
			copied.DNS = slices.Clone(v.DNS)
		}
		next.Interfaces[k] = copied
	}
	return next
}

func IsManagedInterfaceName(name string) bool {
	if !interfaceNamePattern.MatchString(name) {
		return false
	}
	lower := strings.ToLower(name)
	for _, prefix := range virtualPrefixes {
		if lower == prefix || strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}

func validUnicastIPv4(raw string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsLoopback() || addr.IsMulticast() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return netip.Addr{}, storage.Failed("invalid_ip_address")
	}
	return addr, nil
}

func (r ApplyInterfaceRequest) Normalized() (InterfaceConfig, error) {
	name := strings.TrimSpace(r.Interface)
	if !IsManagedInterfaceName(name) {
		return InterfaceConfig{}, storage.Failed("invalid_interface")
	}
	mode := strings.TrimSpace(r.Mode)
	switch mode {
	case ModeDHCP:
		if strings.TrimSpace(r.Address) != "" || r.Prefix != 0 || strings.TrimSpace(r.Gateway) != "" || len(r.DNS) > 0 {
			return InterfaceConfig{}, storage.Failed("invalid_request")
		}
		return InterfaceConfig{Name: name, Mode: ModeDHCP}, nil
	case ModeStatic:
		addr, err := validUnicastIPv4(r.Address)
		if err != nil {
			return InterfaceConfig{}, err
		}
		if r.Prefix < 1 || r.Prefix > 30 {
			return InterfaceConfig{}, storage.Failed("invalid_prefix")
		}
		prefix := netip.PrefixFrom(addr, r.Prefix)
		networkAddr := prefix.Masked().Addr()
		if addr == networkAddr {
			return InterfaceConfig{}, storage.Failed("invalid_ip_address")
		}
		if isIPv4Broadcast(addr, r.Prefix) {
			return InterfaceConfig{}, storage.Failed("invalid_ip_address")
		}

		gateway := strings.TrimSpace(r.Gateway)
		if gateway != "" {
			gw, err := validUnicastIPv4(gateway)
			if err != nil || !prefix.Contains(gw) || gw == addr || gw == networkAddr || isIPv4Broadcast(gw, r.Prefix) {
				return InterfaceConfig{}, storage.Failed("invalid_gateway")
			}
			gateway = gw.String()
		}

		if len(r.DNS) > 4 {
			return InterfaceConfig{}, storage.Failed("invalid_dns")
		}
		var dns []string
		seen := map[string]bool{}
		for _, item := range r.DNS {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			parsed, err := netip.ParseAddr(trimmed)
			if err != nil || parsed.IsUnspecified() || parsed.IsLoopback() || parsed.IsMulticast() || parsed.IsLinkLocalMulticast() {
				return InterfaceConfig{}, storage.Failed("invalid_dns")
			}
			norm := parsed.String()
			if !seen[norm] {
				seen[norm] = true
				dns = append(dns, norm)
			}
		}

		return InterfaceConfig{
			Name:    name,
			Mode:    ModeStatic,
			Address: addr.String(),
			Prefix:  r.Prefix,
			Gateway: gateway,
			DNS:     dns,
		}, nil
	default:
		return InterfaceConfig{}, storage.Failed("invalid_request")
	}
}

func isIPv4Broadcast(addr netip.Addr, prefix int) bool {
	b := addr.As4()
	val := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	hostMask := uint32((1 << (32 - prefix)) - 1)
	return (val & hostMask) == hostMask
}

func (r MDNSRequest) Normalized() (MDNSConfig, error) {
	host := strings.ToLower(strings.TrimSpace(r.Hostname))
	if host == "" {
		host = DefaultMDNSHostname
	}
	if !mdnsLabelPattern.MatchString(host) {
		return MDNSConfig{}, storage.Failed("invalid_mdns_hostname")
	}
	return MDNSConfig{Enabled: r.Enabled, Hostname: host}, nil
}

func validateState(s State) error {
	for name, cfg := range s.Interfaces {
		if cfg.Name == "" {
			cfg.Name = name
		}
		if name != cfg.Name || !IsManagedInterfaceName(name) {
			return storage.Failed("invalid_request")
		}
		req := ApplyInterfaceRequest{
			Interface: cfg.Name,
			Mode:      cfg.Mode,
			Address:   cfg.Address,
			Prefix:    cfg.Prefix,
			Gateway:   cfg.Gateway,
			DNS:       cfg.DNS,
		}
		if _, err := req.Normalized(); err != nil {
			return err
		}
	}
	if _, err := (MDNSRequest{Enabled: s.MDNS.Enabled, Hostname: s.MDNS.Hostname}).Normalized(); err != nil {
		return err
	}
	return nil
}
