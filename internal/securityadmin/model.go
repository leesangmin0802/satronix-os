// Package securityadmin manages Lynis/debsecan security audits, unattended security updates, and reboot notices.
package securityadmin

import (
	"regexp"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	ManagedUpdatesConfPath = "/etc/apt/apt.conf.d/60-satronix-security-updates.conf"
	LynisReportPath        = "/var/log/lynis-report.dat"
	RebootRequiredPath     = "/var/run/reboot-required"
	RebootRequiredPkgsPath = "/var/run/reboot-required.pkgs"
	UnattendedLogPath      = "/var/log/unattended-upgrades/unattended-upgrades.log"
	OSReleasePath          = "/etc/os-release"
	DefaultRebootTime      = "03:00"
)

var rebootTimePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

type AuditTarget string

const (
	TargetAll      AuditTarget = "all"
	TargetLynis    AuditTarget = "lynis"
	TargetDebsecan AuditTarget = "debsecan"
)

type AuditRunRequest struct {
	Target AuditTarget `json:"target"`
}

func (r AuditRunRequest) NormalizedTarget() (AuditTarget, error) {
	switch strings.TrimSpace(string(r.Target)) {
	case "", string(TargetAll):
		return TargetAll, nil
	case string(TargetLynis):
		return TargetLynis, nil
	case string(TargetDebsecan):
		return TargetDebsecan, nil
	default:
		return "", storage.Failed("invalid_audit_target")
	}
}

type LynisFinding struct {
	TestID   string `json:"testId"`
	Severity string `json:"severity"`
	Summary  string `json:"summary"`
	Details  string `json:"details,omitempty"`
	Solution string `json:"solution,omitempty"`
}

type LynisReport struct {
	Available       bool           `json:"available"`
	Version         string         `json:"version,omitempty"`
	HardeningIndex  int            `json:"hardeningIndex"`
	AuditedAt       *time.Time     `json:"auditedAt,omitempty"`
	WarningCount    int            `json:"warningCount"`
	SuggestionCount int            `json:"suggestionCount"`
	Warnings        []LynisFinding `json:"warnings"`
	Suggestions     []LynisFinding `json:"suggestions"`
}

type DebsecanFinding struct {
	CVE              string `json:"cve"`
	Package          string `json:"package"`
	InstalledVersion string `json:"installedVersion,omitempty"`
	Summary          string `json:"summary,omitempty"`
	FixedInSuite     bool   `json:"fixedInSuite"`
	FixedNote        string `json:"fixedNote,omitempty"`
}

type DebsecanReport struct {
	Available        bool              `json:"available"`
	Suite            string            `json:"suite,omitempty"`
	AuditedAt        *time.Time        `json:"auditedAt,omitempty"`
	TotalCVEs        int               `json:"totalCves"`
	FixableCVEs      int               `json:"fixableCves"`
	AffectedPackages int               `json:"affectedPackages"`
	Findings         []DebsecanFinding `json:"findings"`
}

type AuditSnapshot struct {
	Available         bool           `json:"available"`
	LynisInstalled    bool           `json:"lynisInstalled"`
	DebsecanInstalled bool           `json:"debsecanInstalled"`
	Running           bool           `json:"running"`
	RunningTarget     string         `json:"runningTarget,omitempty"`
	LastRunAt         *time.Time     `json:"lastRunAt,omitempty"`
	LastError         string         `json:"lastError,omitempty"`
	Lynis             LynisReport    `json:"lynis"`
	Debsecan          DebsecanReport `json:"debsecan"`
	Revision          int            `json:"revision"`
}

type UpdatePackage struct {
	Name             string `json:"name"`
	CurrentVersion   string `json:"currentVersion,omitempty"`
	CandidateVersion string `json:"candidateVersion"`
	Security         bool   `json:"security"`
	Origin           string `json:"origin,omitempty"`
}

type UpdatesPolicy struct {
	AutoEnabled   bool   `json:"autoEnabled"`
	CleanupUnused bool   `json:"cleanupUnused"`
	AutoReboot    bool   `json:"autoReboot"`
	RebootTime    string `json:"rebootTime"`
}

func (p UpdatesPolicy) Normalized() (UpdatesPolicy, error) {
	t := strings.TrimSpace(p.RebootTime)
	if t == "" {
		t = DefaultRebootTime
	}
	if !rebootTimePattern.MatchString(t) {
		return UpdatesPolicy{}, storage.Failed("invalid_reboot_time")
	}
	p.RebootTime = t
	return p, nil
}

type UpdatesSnapshot struct {
	Available           bool            `json:"available"`
	OSName              string          `json:"osName"`
	OSVersion           string          `json:"osVersion"`
	Codename            string          `json:"codename"`
	Architecture        string          `json:"architecture"`
	UnattendedInstalled bool            `json:"unattendedInstalled"`
	Policy              UpdatesPolicy   `json:"policy"`
	PendingCount        int             `json:"pendingCount"`
	SecurityPendingCount int            `json:"securityPendingCount"`
	Packages            []UpdatePackage `json:"packages"`
	RebootRequired      bool            `json:"rebootRequired"`
	RebootPackages      []string        `json:"rebootPackages"`
	LastCheckAt         *time.Time      `json:"lastCheckAt,omitempty"`
	LastAppliedAt       *time.Time      `json:"lastAppliedAt,omitempty"`
	LastUnattendedLog   string          `json:"lastUnattendedLog,omitempty"`
	Busy                 bool            `json:"busy"`
	BusyAction           string          `json:"busyAction,omitempty"`
	ProgressPercent      int             `json:"progressPercent,omitempty"`
	ProgressStage        string          `json:"progressStage,omitempty"`
	LastError            string          `json:"lastError,omitempty"`
	ConfigConflict      bool            `json:"configConflict"`
	ConfigIssue         string          `json:"configIssue,omitempty"`
	ConfigDiff          string          `json:"configDiff,omitempty"`
	Revision            int             `json:"revision"`
}

type Summary struct {
	RebootRequired       bool     `json:"rebootRequired"`
	RebootPackages       []string `json:"rebootPackages"`
	SecurityPendingCount int      `json:"securityPendingCount"`
	FixableCVECount      int      `json:"fixableCveCount"`
	LynisWarnings        int      `json:"lynisWarnings"`
	LynisScore           *int     `json:"lynisScore,omitempty"`
}
