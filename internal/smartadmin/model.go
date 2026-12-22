// Package smartadmin collects disk health and controls non-destructive device self-tests.
package smartadmin

import (
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	Unknown     = "unknown"
	Healthy     = "healthy"
	Warning     = "warning"
	Failing     = "failing"
	Unsupported = "unsupported"
	Unavailable = "unavailable"
	Standby     = "standby"
	Disabled    = "disabled"
)

type TestEntry struct {
	Type         string  `json:"type"`
	Result       string  `json:"result"`
	Passed       *bool   `json:"passed,omitempty"`
	PowerOnHours *uint64 `json:"powerOnHours,omitempty"`
}

type TestStatus struct {
	Supported    bool        `json:"supported"`
	Running      bool        `json:"running"`
	Progress     *int        `json:"progress,omitempty"`
	ShortMinutes *uint64     `json:"shortMinutes,omitempty"`
	LongMinutes  *uint64     `json:"longMinutes,omitempty"`
	History      []TestEntry `json:"history"`
}

type Report struct {
	Disk           storage.DiskIdentity `json:"disk"`
	State          string               `json:"state"`
	Protocol       string               `json:"protocol,omitempty"`
	Temperature    *int                 `json:"temperatureC,omitempty"`
	PowerOnHours   *uint64              `json:"powerOnHours,omitempty"`
	PowerCycles    *uint64              `json:"powerCycles,omitempty"`
	Reallocated    *uint64              `json:"reallocated,omitempty"`
	Pending        *uint64              `json:"pending,omitempty"`
	Uncorrectable  *uint64              `json:"uncorrectable,omitempty"`
	MediaErrors    *uint64              `json:"mediaErrors,omitempty"`
	WearPercent    *uint64              `json:"wearPercent,omitempty"`
	AvailableSpare *uint64              `json:"availableSpare,omitempty"`
	Reasons        []string             `json:"reasons"`
	Test           TestStatus           `json:"test"`
	CheckedAt      time.Time            `json:"checkedAt"`
}

type Request struct {
	Disk         storage.DiskIdentity `json:"disk"`
	Action       string               `json:"action"`
	Confirmation string               `json:"confirmation,omitempty"`
}

func (r Request) Validate() error {
	target := storage.CreateVolumeRequest{Disk: r.Disk, Name: "SMART", Confirmation: r.Disk.Device}
	if err := target.Validate(); err != nil {
		return err
	}
	switch r.Action {
	case "refresh":
		if r.Confirmation != "" {
			return storage.Failed("invalid_request")
		}
	case "short", "long", "abort":
		if r.Confirmation != r.Disk.Device {
			return storage.Failed("confirmation_required")
		}
	default:
		return storage.Failed("invalid_request")
	}
	return nil
}

// SMART tests and reads are allowed on system disks. Only a currently observed
// physical disk, with every identity field matching, may reach smartctl.
func FindDisk(inventory storage.Inventory, identity storage.DiskIdentity) (storage.Drive, error) {
	for _, drive := range inventory.Drives {
		if drive.Device == identity.Device {
			if drive.Identity() != identity {
				return storage.Drive{}, storage.Failed("disk_changed")
			}
			return drive, nil
		}
	}
	return storage.Drive{}, storage.Failed("disk_changed")
}

type Job struct {
	ID        string    `json:"id"`
	Request   Request   `json:"request"`
	State     string    `json:"state"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (j Job) Terminal() bool { return j.State == "complete" || j.State == "failed" }

type Snapshot struct {
	Available bool     `json:"available"`
	Reports   []Report `json:"reports"`
	Jobs      []Job    `json:"jobs"`
	Revision  uint64   `json:"revision"`
}

func NewReport(disk storage.DiskIdentity, state string) Report {
	return Report{Disk: disk, State: state, Reasons: []string{}, Test: TestStatus{History: []TestEntry{}}, CheckedAt: time.Now().UTC()}
}

func TestAllowed(report Report, action string) error {
	if action == "refresh" {
		return nil
	}
	if !report.Test.Supported || report.State == Unsupported || report.State == Unavailable || report.State == Disabled || report.State == Standby {
		return storage.Failed("smart_test_unavailable")
	}
	if action == "abort" {
		if !report.Test.Running {
			return storage.Failed("smart_test_not_running")
		}
	} else if report.Test.Running {
		return storage.Failed("smart_test_running")
	}
	return nil
}

func normalizeProtocol(value string) string { return strings.ToUpper(strings.TrimSpace(value)) }
