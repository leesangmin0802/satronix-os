// Package systemadmin manages SSH service settings, system time/NTP, external devices, and active client connections.
package systemadmin

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	ManagedSSHPath       = "/etc/ssh/sshd_config.d/60-satronix.conf"
	ManagedTimesyncdPath = "/etc/systemd/timesyncd.conf.d/60-satronix.conf"
	DefaultSSHPort       = 22
)

var (
	timezonePattern = regexp.MustCompile(`^[A-Za-z0-9_+.-]+(?:/[A-Za-z0-9_+.-]+){0,3}$`)
	ntpHostPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}$`)
)

type ConnectedClient struct {
	IP       string     `json:"ip"`
	Protocol string     `json:"protocol"`
	User     string     `json:"user,omitempty"`
	LastSeen *time.Time `json:"lastSeen,omitempty"`
}

type ServiceStates struct {
	SMB      bool `json:"smb"`
	SFTP     bool `json:"sftp"`
	WebFiles bool `json:"webFiles"`
	Docker   bool `json:"docker"`
	Backup   bool `json:"backup"`
	Firewall bool `json:"firewall"`
	MDNS     bool `json:"mdns"`
	SSH      bool `json:"ssh"`
	HTTPS    bool `json:"https"`
}

type SecurityAlertSummary struct {
	RebootRequired       bool     `json:"rebootRequired"`
	RebootPackages       []string `json:"rebootPackages"`
	SecurityPendingCount int      `json:"securityPendingCount"`
	FixableCVECount      int      `json:"fixableCveCount"`
	LynisWarnings        int      `json:"lynisWarnings"`
	LynisScore           *int     `json:"lynisScore,omitempty"`
}

type SystemAlert struct {
	ID        string `json:"id"`
	Severity  string `json:"severity"`
	Category  string `json:"category"`
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
	Href      string `json:"href,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

type Overview struct {
	Services ServiceStates         `json:"services"`
	Clients  []ConnectedClient     `json:"clients"`
	Security *SecurityAlertSummary `json:"security,omitempty"`
	Alerts   []SystemAlert         `json:"alerts,omitempty"`
}

type SSHStatus struct {
	Available     bool              `json:"available"`
	Installed     bool              `json:"installed"`
	Enabled       bool              `json:"enabled"`
	Active        bool              `json:"active"`
	Port          int               `json:"port"`
	Sessions      []ConnectedClient `json:"sessions"`
	Conflict      bool              `json:"conflict"`
	ConflictIssue string            `json:"conflictIssue,omitempty"`
}

type SSHRequest struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

type TimeStatus struct {
	Available       bool     `json:"available"`
	Timezone        string   `json:"timezone"`
	Timezones       []string `json:"timezones"`
	NTPEnabled      bool     `json:"ntpEnabled"`
	NTPSynchronized bool     `json:"ntpSynchronized"`
	NTPServers      []string `json:"ntpServers"`
	SystemTime      string   `json:"systemTime"`
	Conflict        bool     `json:"conflict"`
	ConflictIssue   string   `json:"conflictIssue,omitempty"`
}

type TimeRequest struct {
	Timezone   string   `json:"timezone"`
	NTPEnabled bool     `json:"ntpEnabled"`
	NTPServers []string `json:"ntpServers"`
}

type ExternalPartition struct {
	Device      string   `json:"device"`
	SizeBytes   *uint64  `json:"sizeBytes"`
	Filesystem  string   `json:"filesystem"`
	MountPoints []string `json:"mountPoints"`
}

type ExternalDevice struct {
	Device           string              `json:"device"`
	Model            string              `json:"model"`
	Serial           string              `json:"serial"`
	Transport        string              `json:"transport"`
	SizeBytes        *uint64             `json:"sizeBytes"`
	Filesystem       string              `json:"filesystem"`
	MountPoints      []string            `json:"mountPoints"`
	InUse            bool                `json:"inUse"`
	BackupRegistered bool                `json:"backupRegistered"`
	Partitions       []ExternalPartition `json:"partitions"`
}

type ExternalDevicesSnapshot struct {
	Available bool             `json:"available"`
	Devices   []ExternalDevice `json:"devices"`
}

type UnmountDeviceRequest struct {
	Device string `json:"device"`
}

func (r UnmountDeviceRequest) Validate() error {
	dev := strings.TrimSpace(r.Device)
	if dev == "" || !strings.HasPrefix(dev, "/dev/") || len(dev) <= 5 || strings.Contains(dev, "..") || strings.ContainsAny(dev, " \t\r\n") {
		return storage.Failed("invalid_device")
	}
	return nil
}

type State struct {
	SSHPort            int      `json:"sshPort"`
	ExpectedSSH        string   `json:"expectedSsh"`
	ExpectedSSHSet     bool     `json:"expectedSshSet"`
	NTPServers         []string `json:"ntpServers"`
	ExpectedTime       string   `json:"expectedTime"`
	ExpectedTimeSet    bool     `json:"expectedTimeSet"`
}

func EmptyState() State {
	return State{
		SSHPort:    DefaultSSHPort,
		NTPServers: []string{},
	}
}

func (s State) Clone() State {
	next := s
	next.NTPServers = slices.Clone(s.NTPServers)
	return next
}

func (r SSHRequest) Validate() error {
	if r.Port < 1 || r.Port > 65535 {
		return storage.Failed("invalid_ssh_port")
	}
	switch r.Port {
	case 445, 2222, 5353, 8080:
		return storage.Failed("ssh_port_reserved")
	}
	return nil
}

func (r TimeRequest) Normalized() (TimeRequest, error) {
	tz := strings.TrimSpace(r.Timezone)
	if tz == "" || strings.Contains(tz, "..") || !timezonePattern.MatchString(tz) {
		return TimeRequest{}, storage.Failed("invalid_timezone")
	}
	if len(r.NTPServers) > 6 {
		return TimeRequest{}, storage.Failed("invalid_ntp_server")
	}
	servers := make([]string, 0, len(r.NTPServers))
	seen := map[string]bool{}
	for _, raw := range r.NTPServers {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			if addr.IsUnspecified() || addr.IsMulticast() || addr.IsLoopback() {
				return TimeRequest{}, storage.Failed("invalid_ntp_server")
			}
			s = addr.String()
		} else if !ntpHostPattern.MatchString(s) {
			return TimeRequest{}, storage.Failed("invalid_ntp_server")
		}
		if !seen[s] {
			seen[s] = true
			servers = append(servers, s)
		}
	}
	return TimeRequest{
		Timezone:   tz,
		NTPEnabled: r.NTPEnabled,
		NTPServers: servers,
	}, nil
}
