// Package firewalladmin manages SatronixOS nftables host firewall rules and safe rollback.
package firewalladmin

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	ManagedNFTPath  = "/etc/satronix/nftables/satronix.nft"
	TableName       = "satronix_firewall"
	RollbackTimeout = 90 * time.Second
	ApplyDelay      = 250 * time.Millisecond

	WebUIPort = 8080
	SSHPort   = 22
	SMBPort   = 445
	SFTPPort  = 2222
	MDNSPort  = 5353
)

type ObservedServices struct {
	WebUI        bool `json:"webUI"`
	SSHListening bool `json:"sshListening"`
	SSHPort      int  `json:"sshPort,omitempty"`
	SMB          bool `json:"smb"`
	SFTP         bool `json:"sftp"`
	SFTPPort     int  `json:"sftpPort,omitempty"`
	MDNS         bool `json:"mdns"`
	HTTPSEnabled   bool  `json:"httpsEnabled"`
	HTTPSPort      int   `json:"httpsPort,omitempty"`
	HTTPOpen       bool  `json:"httpOpen"`
	WebServerPorts []int `json:"webServerPorts,omitempty"`
}

type ServicePortView struct {
	ID            string `json:"id"`
	Protocol      string `json:"protocol"`
	Port          int    `json:"port"`
	ServiceActive bool   `json:"serviceActive"`
	Allowed       bool   `json:"allowed"`
	SourceCIDR    string `json:"sourceCidr,omitempty"`
}

type CustomRule struct {
	ID         string `json:"id"`
	Action     string `json:"action,omitempty"`
	Protocol   string `json:"protocol"`
	PortStart  int    `json:"portStart"`
	PortEnd    int    `json:"portEnd"`
	SourceCIDR string `json:"sourceCidr,omitempty"`
	Comment    string `json:"comment,omitempty"`
	Enabled    bool   `json:"enabled"`
}

type AutoBlockPolicy struct {
	Enabled       bool     `json:"enabled"`
	MaxAttempts   int      `json:"maxAttempts"`
	WindowMinutes int      `json:"windowMinutes"`
	BlockMinutes  int      `json:"blockMinutes"`
	AllowCIDRs    []string `json:"allowCidrs"`
}

type BlockedIP struct {
	CIDR      string     `json:"cidr"`
	Reason    string     `json:"reason,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

type PendingState struct {
	Action           string    `json:"action"`
	PreviousEnabled  bool      `json:"previousEnabled"`
	TargetEnabled    bool      `json:"targetEnabled"`
	AppliedAt        time.Time `json:"appliedAt"`
	Deadline         time.Time `json:"deadline"`
	SecondsRemaining int       `json:"secondsRemaining"`
	Applying         bool      `json:"applying"`
	LastError        string    `json:"lastError,omitempty"`
}

type Snapshot struct {
	Available          bool              `json:"available"`
	PackageInstalled   bool              `json:"packageInstalled"`
	Active             bool              `json:"active"`
	Enabled            bool              `json:"enabled"`
	AllowSSH           bool              `json:"allowSsh"`
	WebUISourceCIDR    string            `json:"webUiSourceCidr,omitempty"`
	Services           []ServicePortView `json:"services"`
	Rules              []CustomRule      `json:"rules"`
	AutoBlock          AutoBlockPolicy   `json:"autoBlock"`
	BlockedIPs         []BlockedIP       `json:"blockedIps"`
	Pending            *PendingState     `json:"pending,omitempty"`
	ConfigConflict     bool              `json:"configConflict"`
	ConfigIssue        string            `json:"configIssue,omitempty"`
	LastRollbackReason string            `json:"lastRollbackReason,omitempty"`
	Revision           uint64            `json:"revision"`
}

type PolicyRequest struct {
	Enabled         bool   `json:"enabled"`
	AllowSSH        bool   `json:"allowSsh"`
	WebUISourceCIDR string `json:"webUiSourceCidr,omitempty"`
}

type RuleRequest struct {
	Action     string `json:"action,omitempty"`
	Protocol   string `json:"protocol"`
	Port       string `json:"port,omitempty"`
	SourceCIDR string `json:"sourceCidr,omitempty"`
	Comment    string `json:"comment,omitempty"`
	Enabled    bool   `json:"enabled"`
}

type ToggleRuleRequest struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

type MoveRuleRequest struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
}

type BlockIPRequest struct {
	CIDR         string `json:"cidr"`
	Reason       string `json:"reason,omitempty"`
	BlockMinutes int    `json:"blockMinutes,omitempty"`
}

type UnblockIPRequest struct {
	CIDR string `json:"cidr"`
}

type State struct {
	Enabled         bool            `json:"enabled"`
	AllowSSH        bool            `json:"allowSsh"`
	WebUISourceCIDR string          `json:"webUiSourceCidr,omitempty"`
	Rules           []CustomRule    `json:"rules"`
	AutoBlock       AutoBlockPolicy `json:"autoBlock,omitempty"`
	BlockedIPs      []BlockedIP     `json:"blockedIps,omitempty"`
	ExpectedNFT     string          `json:"expectedNft"`
	ExpectedNFTSet  bool            `json:"expectedNftSet"`
}

func DefaultAutoBlockPolicy() AutoBlockPolicy {
	return AutoBlockPolicy{
		Enabled:       false,
		MaxAttempts:   5,
		WindowMinutes: 5,
		BlockMinutes:  60,
		AllowCIDRs:    []string{},
	}
}

func EmptyState() State {
	return State{
		Enabled:    false,
		AllowSSH:   true,
		Rules:      []CustomRule{},
		AutoBlock:  DefaultAutoBlockPolicy(),
		BlockedIPs: []BlockedIP{},
	}
}

func (s State) Clone() State {
	next := s
	next.Rules = slices.Clone(s.Rules)
	if next.Rules == nil {
		next.Rules = []CustomRule{}
	}
	next.AutoBlock.AllowCIDRs = slices.Clone(s.AutoBlock.AllowCIDRs)
	if next.AutoBlock.AllowCIDRs == nil {
		next.AutoBlock.AllowCIDRs = []string{}
	}
	next.BlockedIPs = slices.Clone(s.BlockedIPs)
	if next.BlockedIPs == nil {
		next.BlockedIPs = []BlockedIP{}
	}
	return next
}

func NormalizeSourceCIDR(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "any") {
		return "", nil
	}
	if strings.Contains(trimmed, "/") {
		prefix, err := netip.ParsePrefix(trimmed)
		if err != nil || !prefix.IsValid() {
			return "", storage.Failed("invalid_source_cidr")
		}
		if prefix.Addr().IsMulticast() || prefix.Addr().IsUnspecified() {
			return "", storage.Failed("invalid_source_cidr")
		}
		return prefix.Masked().String(), nil
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil || !addr.IsValid() || addr.IsMulticast() || addr.IsUnspecified() {
		return "", storage.Failed("invalid_source_cidr")
	}
	bits := 32
	if addr.Is6() {
		bits = 128
	}
	return netip.PrefixFrom(addr, bits).String(), nil
}

func ParsePortSpec(raw string) (int, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, 0, storage.Failed("invalid_port")
	}
	if startStr, endStr, hasDash := strings.Cut(trimmed, "-"); hasDash {
		start, err1 := strconv.Atoi(strings.TrimSpace(startStr))
		end, err2 := strconv.Atoi(strings.TrimSpace(endStr))
		if err1 != nil || err2 != nil || start < 1 || end > 65535 || start > end || (end-start) > 1000 {
			return 0, 0, storage.Failed("invalid_port")
		}
		return start, end, nil
	}
	port, err := strconv.Atoi(trimmed)
	if err != nil || port < 1 || port > 65535 {
		return 0, 0, storage.Failed("invalid_port")
	}
	return port, port, nil
}

func (r PolicyRequest) Normalized() (PolicyRequest, error) {
	cidr, err := NormalizeSourceCIDR(r.WebUISourceCIDR)
	if err != nil {
		return PolicyRequest{}, err
	}
	return PolicyRequest{
		Enabled:         r.Enabled,
		AllowSSH:        r.AllowSSH,
		WebUISourceCIDR: cidr,
	}, nil
}

func (r RuleRequest) Normalized(id string) (CustomRule, error) {
	action := strings.ToLower(strings.TrimSpace(r.Action))
	if action == "" {
		action = "accept"
	}
	if action != "accept" && action != "drop" {
		return CustomRule{}, storage.Failed("invalid_request")
	}
	proto := strings.ToLower(strings.TrimSpace(r.Protocol))
	if proto != "tcp" && proto != "udp" && proto != "all" {
		return CustomRule{}, storage.Failed("invalid_protocol")
	}
	cidr, err := NormalizeSourceCIDR(r.SourceCIDR)
	if err != nil {
		return CustomRule{}, err
	}
	portText := strings.TrimSpace(r.Port)
	var start, end int
	if proto == "all" {
		if (portText != "" && portText != "*") || cidr == "" {
			return CustomRule{}, storage.Failed("invalid_port")
		}
	} else if portText == "" || portText == "*" {
		if cidr == "" {
			return CustomRule{}, storage.Failed("invalid_port")
		}
	} else {
		start, end, err = ParsePortSpec(portText)
		if err != nil {
			return CustomRule{}, err
		}
	}
	comment := strings.TrimSpace(r.Comment)
	if len([]rune(comment)) > 80 {
		return CustomRule{}, storage.Failed("invalid_request")
	}
	for _, ch := range comment {
		if ch < 32 || ch == 127 {
			return CustomRule{}, storage.Failed("invalid_request")
		}
	}
	return CustomRule{
		ID:         id,
		Action:     action,
		Protocol:   proto,
		PortStart:  start,
		PortEnd:    end,
		SourceCIDR: cidr,
		Comment:    comment,
		Enabled:    r.Enabled,
	}, nil
}

func (p AutoBlockPolicy) Normalized() (AutoBlockPolicy, error) {
	maxAttempts := p.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 5
	}
	window := p.WindowMinutes
	if window == 0 {
		window = 5
	}
	if maxAttempts < 1 || maxAttempts > 100 || window < 1 || window > 1440 || p.BlockMinutes < 0 || p.BlockMinutes > 525600 {
		return AutoBlockPolicy{}, storage.Failed("invalid_request")
	}
	seen := map[string]bool{}
	allow := make([]string, 0, len(p.AllowCIDRs))
	for _, raw := range p.AllowCIDRs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		cidr, err := NormalizeSourceCIDR(raw)
		if err != nil || cidr == "" {
			return AutoBlockPolicy{}, storage.Failed("invalid_source_cidr")
		}
		if !seen[cidr] {
			seen[cidr] = true
			allow = append(allow, cidr)
		}
	}
	if len(allow) > 64 {
		return AutoBlockPolicy{}, storage.Failed("firewall_rule_limit")
	}
	return AutoBlockPolicy{
		Enabled:       p.Enabled,
		MaxAttempts:   maxAttempts,
		WindowMinutes: window,
		BlockMinutes:  p.BlockMinutes,
		AllowCIDRs:    allow,
	}, nil
}

func (r BlockIPRequest) Normalized(now time.Time) (BlockedIP, error) {
	cidr, err := NormalizeSourceCIDR(r.CIDR)
	if err != nil || cidr == "" {
		return BlockedIP{}, storage.Failed("invalid_source_cidr")
	}
	if r.BlockMinutes < 0 || r.BlockMinutes > 525600 {
		return BlockedIP{}, storage.Failed("invalid_request")
	}
	reason := strings.TrimSpace(r.Reason)
	if reason == "" {
		reason = "manual"
	}
	var exp *time.Time
	if r.BlockMinutes > 0 {
		t := now.UTC().Add(time.Duration(r.BlockMinutes) * time.Minute)
		exp = &t
	}
	return BlockedIP{
		CIDR:      cidr,
		Reason:    reason,
		ExpiresAt: exp,
		CreatedAt: now.UTC(),
	}, nil
}

func validateState(s State) error {
	if _, err := NormalizeSourceCIDR(s.WebUISourceCIDR); err != nil {
		return err
	}
	for _, rule := range s.Rules {
		if rule.ID == "" || (rule.Protocol != "tcp" && rule.Protocol != "udp" && rule.Protocol != "all") {
			return storage.Failed("invalid_request")
		}
		if rule.Action != "" && rule.Action != "accept" && rule.Action != "drop" {
			return storage.Failed("invalid_request")
		}
		if rule.Protocol == "all" {
			if rule.PortStart != 0 || rule.PortEnd != 0 || rule.SourceCIDR == "" {
				return storage.Failed("invalid_port")
			}
		} else if rule.PortStart != 0 || rule.PortEnd != 0 {
			if rule.PortStart < 1 || rule.PortEnd > 65535 || rule.PortStart > rule.PortEnd {
				return storage.Failed("invalid_port")
			}
		} else if rule.SourceCIDR == "" {
			return storage.Failed("invalid_port")
		}
		if _, err := NormalizeSourceCIDR(rule.SourceCIDR); err != nil {
			return err
		}
	}
	return nil
}
