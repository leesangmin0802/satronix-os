// Package networkadmin manages host network interfaces, safe rollback, and mDNS discovery.
package networkadmin

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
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

type TrafficRule struct {
	ID             string `json:"id"`
	Interface      string `json:"interface"`
	Protocol       string `json:"protocol"`
	PortStart      int    `json:"portStart,omitempty"`
	PortEnd        int    `json:"portEnd,omitempty"`
	GuaranteedKBps int    `json:"guaranteedKbps,omitempty"`
	MaxKBps        int    `json:"maxKbps"`
	Priority       string `json:"priority"`
	Comment        string `json:"comment,omitempty"`
	Enabled        bool   `json:"enabled"`
}

type TrafficRuleRequest struct {
	Interface      string `json:"interface"`
	Protocol       string `json:"protocol"`
	Port           string `json:"port,omitempty"`
	GuaranteedKBps int    `json:"guaranteedKbps,omitempty"`
	MaxKBps        int    `json:"maxKbps"`
	Priority       string `json:"priority,omitempty"`
	Comment        string `json:"comment,omitempty"`
	Enabled        bool   `json:"enabled"`
}

type ToggleTrafficRuleRequest struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

type Snapshot struct {
	Available          bool            `json:"available"`
	Hostname           string          `json:"hostname"`
	DefaultGateway     string          `json:"defaultGateway"`
	DNSServers         []string        `json:"dnsServers"`
	Interfaces         []InterfaceInfo `json:"interfaces"`
	TrafficRules       []TrafficRule   `json:"trafficRules"`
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
	TrafficRules       []TrafficRule              `json:"trafficRules,omitempty"`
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
		Interfaces:   map[string]InterfaceConfig{},
		TrafficRules: []TrafficRule{},
		MDNS:         MDNSConfig{Enabled: true, Hostname: DefaultMDNSHostname},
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
	if s.TrafficRules != nil {
		next.TrafficRules = slices.Clone(s.TrafficRules)
	} else {
		next.TrafficRules = []TrafficRule{}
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
	for _, rule := range s.TrafficRules {
		port := ""
		if rule.PortStart > 0 {
			if rule.PortEnd > rule.PortStart {
				port = fmt.Sprintf("%d-%d", rule.PortStart, rule.PortEnd)
			} else {
				port = strconv.Itoa(rule.PortStart)
			}
		}
		if _, err := ParseTrafficRuleRequest(TrafficRuleRequest{
			Interface:      rule.Interface,
			Protocol:       rule.Protocol,
			Port:           port,
			GuaranteedKBps: rule.GuaranteedKBps,
			MaxKBps:        rule.MaxKBps,
			Priority:       rule.Priority,
			Comment:        rule.Comment,
			Enabled:        rule.Enabled,
		}); err != nil {
			return err
		}
	}
	return nil
}

func ParseTrafficRuleRequest(req TrafficRuleRequest) (TrafficRule, error) {
	iface := strings.TrimSpace(req.Interface)
	if !IsManagedInterfaceName(iface) {
		return TrafficRule{}, storage.Failed("invalid_interface")
	}
	proto := strings.ToLower(strings.TrimSpace(req.Protocol))
	if proto == "" {
		proto = "all"
	}
	switch proto {
	case "all", "tcp", "udp":
	default:
		return TrafficRule{}, storage.Failed("invalid_protocol")
	}
	portText := strings.TrimSpace(req.Port)
	var start, end int
	if portText != "" && portText != "*" {
		if proto == "all" {
			return TrafficRule{}, storage.Failed("invalid_port")
		}
		left, right, hasRange := strings.Cut(portText, "-")
		var err error
		start, err = strconv.Atoi(strings.TrimSpace(left))
		if err != nil || start < 1 || start > 65535 {
			return TrafficRule{}, storage.Failed("invalid_port")
		}
		if hasRange {
			end, err = strconv.Atoi(strings.TrimSpace(right))
			if err != nil || end < start || end > 65535 {
				return TrafficRule{}, storage.Failed("invalid_port")
			}
		} else {
			end = start
		}
	}
	if req.MaxKBps < 1 || req.MaxKBps > 10_000_000 || req.GuaranteedKBps < 0 || req.GuaranteedKBps > req.MaxKBps {
		return TrafficRule{}, storage.Failed("invalid_traffic_limit")
	}
	prio := strings.ToLower(strings.TrimSpace(req.Priority))
	if prio == "" {
		prio = "normal"
	}
	switch prio {
	case "high", "normal", "low":
	default:
		return TrafficRule{}, storage.Failed("invalid_request")
	}
	comment := strings.TrimSpace(req.Comment)
	if len([]rune(comment)) > 64 {
		return TrafficRule{}, storage.Failed("invalid_request")
	}
	return TrafficRule{
		Interface:      iface,
		Protocol:       proto,
		PortStart:      start,
		PortEnd:        end,
		GuaranteedKBps: req.GuaranteedKBps,
		MaxKBps:        req.MaxKBps,
		Priority:       prio,
		Comment:        comment,
		Enabled:        req.Enabled,
	}, nil
}

// PortPrefixMasks decomposes [start, end] into binary prefix/mask pairs suitable for `tc u32`.
func PortPrefixMasks(start, end int) [][2]int {
	if start < 1 || end < start || end > 65535 {
		return nil
	}
	var out [][2]int
	cur := start
	for cur <= end {
		size := 1
		for cur%(size*2) == 0 && cur+size*2-1 <= end {
			size *= 2
		}
		mask := 0xffff & ^(size - 1)
		out = append(out, [2]int{cur, mask})
		cur += size
	}
	return out
}

func BuildTCCommands(iface string, rules []TrafficRule) [][]string {
	cmds := [][]string{{"qdisc", "del", "dev", iface, "root"}}
	var active []TrafficRule
	for _, r := range rules {
		if r.Enabled && r.Interface == iface {
			active = append(active, r)
		}
	}
	if len(active) == 0 {
		return cmds
	}
	cmds = append(cmds,
		[]string{"qdisc", "add", "dev", iface, "root", "handle", "1:", "htb", "default", "99"},
		[]string{"class", "add", "dev", iface, "parent", "1:", "classid", "1:1", "htb", "rate", "10000mbit", "ceil", "10000mbit"},
		[]string{"class", "add", "dev", iface, "parent", "1:1", "classid", "1:99", "htb", "rate", "10000mbit", "ceil", "10000mbit"},
	)
	for i, rule := range active {
		if i >= 64 {
			break
		}
		minor := strconv.Itoa(10 + i)
		flowID := "1:" + minor
		rate := rule.GuaranteedKBps
		if rate <= 0 {
			rate = rule.MaxKBps
		}
		prio := "3"
		switch rule.Priority {
		case "high":
			prio = "1"
		case "low":
			prio = "5"
		}
		cmds = append(cmds, []string{
			"class", "add", "dev", iface, "parent", "1:1", "classid", flowID,
			"htb", "rate", fmt.Sprintf("%dkbps", rate), "ceil", fmt.Sprintf("%dkbps", rule.MaxKBps), "prio", prio,
		})
		if rule.Protocol == "all" {
			cmds = append(cmds, []string{
				"filter", "add", "dev", iface, "protocol", "ip", "parent", "1:", "prio", prio,
				"u32", "match", "u32", "0", "0", "flowid", flowID,
			})
			continue
		}
		protoNum := "6"
		if rule.Protocol == "udp" {
			protoNum = "17"
		}
		if rule.PortStart == 0 {
			cmds = append(cmds, []string{
				"filter", "add", "dev", iface, "protocol", "ip", "parent", "1:", "prio", prio,
				"u32", "match", "ip", "protocol", protoNum, "0xff", "flowid", flowID,
			})
			continue
		}
		for _, pair := range PortPrefixMasks(rule.PortStart, rule.PortEnd) {
			portHex := fmt.Sprintf("0x%04x", pair[0])
			maskHex := fmt.Sprintf("0x%04x", pair[1])
			cmds = append(cmds,
				[]string{
					"filter", "add", "dev", iface, "protocol", "ip", "parent", "1:", "prio", prio,
					"u32", "match", "ip", "protocol", protoNum, "0xff", "match", "ip", "sport", portHex, maskHex, "flowid", flowID,
				},
				[]string{
					"filter", "add", "dev", iface, "protocol", "ip", "parent", "1:", "prio", prio,
					"u32", "match", "ip", "protocol", protoNum, "0xff", "match", "ip", "dport", portHex, maskHex, "flowid", flowID,
				},
			)
		}
	}
	return cmds
}
