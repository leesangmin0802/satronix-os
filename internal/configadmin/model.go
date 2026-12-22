// Package configadmin handles system configuration export, bundle validation, selective restore, and explicit system reset.
package configadmin

import "time"

const (
	BundleFormat   = "satronix-config-v1"
	BundleVersion  = 1
	MaxBundleBytes = 2 << 20
)

const (
	SectionNetwork      = "network"
	SectionFirewall     = "firewall"
	SectionTLS          = "tls"
	SectionSystem       = "system"
	SectionUpdates      = "updates"
	SectionSharing      = "sharing"
	SectionFileServices = "fileServices"
	SectionDocker       = "docker"
	SectionBackup       = "backup"
)

var AllSections = []string{
	SectionNetwork,
	SectionFirewall,
	SectionTLS,
	SectionSystem,
	SectionUpdates,
	SectionSharing,
	SectionFileServices,
	SectionDocker,
	SectionBackup,
}

type InterfaceBackup struct {
	Name    string   `json:"name"`
	Mode    string   `json:"mode"`
	Address string   `json:"address,omitempty"`
	Prefix  int      `json:"prefix,omitempty"`
	Gateway string   `json:"gateway,omitempty"`
	DNS     []string `json:"dns"`
}

type NetworkBackup struct {
	Hostname     string            `json:"hostname"`
	MDNSEnabled  bool              `json:"mdnsEnabled"`
	MDNSHostname string            `json:"mdnsHostname"`
	Interfaces   []InterfaceBackup `json:"interfaces"`
}

type FirewallRuleBackup struct {
	Protocol   string `json:"protocol"`
	PortStart  int    `json:"portStart"`
	PortEnd    int    `json:"portEnd"`
	SourceCIDR string `json:"sourceCidr,omitempty"`
	Comment    string `json:"comment,omitempty"`
	Enabled    bool   `json:"enabled"`
}

type FirewallBackup struct {
	Enabled         bool                 `json:"enabled"`
	AllowSSH        bool                 `json:"allowSsh"`
	WebUISourceCIDR string               `json:"webUiSourceCidr,omitempty"`
	Rules           []FirewallRuleBackup `json:"rules"`
}

type TLSBackup struct {
	Enabled       bool   `json:"enabled"`
	HTTPSPort     int    `json:"httpsPort"`
	RedirectHTTP  bool   `json:"redirectHttp"`
	ACMEAutoRenew bool   `json:"acmeAutoRenew"`
	ACMEDomain    string `json:"acmeDomain,omitempty"`
	ACMEEmail     string `json:"acmeEmail,omitempty"`
	ACMEStaging   bool   `json:"acmeStaging"`
}

type SystemBackup struct {
	SSHEnabled bool     `json:"sshEnabled"`
	SSHPort    int      `json:"sshPort"`
	Timezone   string   `json:"timezone"`
	NTPEnabled bool     `json:"ntpEnabled"`
	NTPServers []string `json:"ntpServers"`
}

type UpdatesBackup struct {
	AutoEnabled   bool   `json:"autoEnabled"`
	CleanupUnused bool   `json:"cleanupUnused"`
	AutoReboot    bool   `json:"autoReboot"`
	RebootTime    string `json:"rebootTime"`
}

type UserBackup struct {
	Name    string   `json:"name"`
	Groups  []string `json:"groups"`
	Enabled bool     `json:"enabled"`
}

type GrantBackup struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Access string `json:"access"`
}

type ShareBackup struct {
	Name     string        `json:"name"`
	VolumeID string        `json:"volumeId"`
	Grants   []GrantBackup `json:"grants"`
	Recycle  bool          `json:"recycle"`
}

type SharingBackup struct {
	Enabled bool          `json:"enabled"`
	Groups  []string      `json:"groups"`
	Users   []UserBackup  `json:"users"`
	Shares  []ShareBackup `json:"shares"`
}

type FileServicesBackup struct {
	WebFilesEnabled bool `json:"webFilesEnabled"`
	SFTPEnabled     bool `json:"sftpEnabled"`
}

type DockerProjectBackup struct {
	Name string `json:"name"`
	YAML string `json:"yaml"`
}

type DockerBackup struct {
	Projects []DockerProjectBackup `json:"projects"`
}

type BackupPlanBackup struct {
	Name         string `json:"name"`
	RepositoryID string `json:"repositoryId"`
	ShareID      string `json:"shareId"`
	Schedule     string `json:"schedule"`
	Hour         int    `json:"hour"`
	Minute       int    `json:"minute"`
	Weekday      int    `json:"weekday"`
}

type BackupSection struct {
	Enabled bool               `json:"enabled"`
	Plans   []BackupPlanBackup `json:"plans"`
}

type BundleSettings struct {
	Network      NetworkBackup      `json:"network"`
	Firewall     FirewallBackup     `json:"firewall"`
	TLS          TLSBackup          `json:"tls"`
	System       SystemBackup       `json:"system"`
	Updates      UpdatesBackup      `json:"updates"`
	Sharing      SharingBackup      `json:"sharing"`
	FileServices FileServicesBackup `json:"fileServices"`
	Docker       DockerBackup       `json:"docker"`
	Backup       BackupSection      `json:"backup"`
}

type ConfigBundle struct {
	Format         string         `json:"format"`
	Version        int            `json:"version"`
	Product        string         `json:"product"`
	Architecture   string         `json:"architecture"`
	Hostname       string         `json:"hostname"`
	ExportedAt     time.Time      `json:"exportedAt"`
	ChecksumSHA256 string         `json:"checksumSha256"`
	Settings       BundleSettings `json:"settings"`
}

type ConfigSummary struct {
	Available         bool           `json:"available"`
	Hostname          string         `json:"hostname"`
	Architecture      string         `json:"architecture"`
	SensitiveExcluded bool           `json:"sensitiveExcluded"`
	Counts            map[string]int `json:"counts"`
	Sections          []string       `json:"sections"`
}

type ValidateRequest struct {
	RawJSON string `json:"rawJson"`
}

type SectionPreview struct {
	Section string `json:"section"`
	Summary string `json:"summary"`
}

type ValidateResult struct {
	Valid           bool             `json:"valid"`
	Format          string           `json:"format,omitempty"`
	Version         int              `json:"version,omitempty"`
	ChecksumValid   bool             `json:"checksumValid"`
	Architecture    string           `json:"architecture,omitempty"`
	SourceHostname  string           `json:"sourceHostname,omitempty"`
	ExportedAt      *time.Time       `json:"exportedAt,omitempty"`
	PresentSections []string         `json:"presentSections"`
	Previews        []SectionPreview `json:"previews"`
	Warnings        []string         `json:"warnings"`
	Errors          []string         `json:"errors"`
	Bundle          *ConfigBundle    `json:"bundle,omitempty"`
}

type RestoreRequest struct {
	Bundle   ConfigBundle `json:"bundle"`
	Sections []string     `json:"sections"`
}

type RestoreSectionResult struct {
	Section string   `json:"section"`
	Status  string   `json:"status"`
	Message string   `json:"message"`
	Details []string `json:"details,omitempty"`
}

type RestoreResult struct {
	RestoredAt time.Time              `json:"restoredAt"`
	Results    []RestoreSectionResult `json:"results"`
}

type ResetRequest struct {
	Confirmation string `json:"confirmation"`
}

type ResetResult struct {
	ResetAt        time.Time `json:"resetAt"`
	ResetItems     []string  `json:"resetItems"`
	PreservedItems []string  `json:"preservedItems"`
}
