package storage

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// DiskIdentity is the observed block-device identity that the operator confirms.
// The Linux disk sequence changes when a block device is replaced or re-registered.
type DiskIdentity struct {
	Device       string `json:"device"`
	MajorMinor   string `json:"majorMinor"`
	DiskSequence string `json:"diskSequence"`
	SizeBytes    uint64 `json:"sizeBytes"`
	Serial       string `json:"serial"`
	WWN          string `json:"wwn"`
}

func (d Drive) Identity() DiskIdentity {
	var size uint64
	if d.SizeBytes != nil {
		size = *d.SizeBytes
	}
	return DiskIdentity{Device: d.Device, MajorMinor: d.MajorMinor, DiskSequence: d.DiskSequence, SizeBytes: size, Serial: d.Serial, WWN: d.WWN}
}

type CreateVolumeRequest struct {
	Disk         DiskIdentity `json:"disk"`
	Name         string       `json:"name"`
	Confirmation string       `json:"confirmation"`
}

type WipeDiskRequest struct {
	Disk         DiskIdentity `json:"disk"`
	Confirmation string       `json:"confirmation"`
}

type VolumeScrubRequest struct {
	MountPoint string `json:"mountPoint"`
}

type VolumeScrubResult struct {
	MountPoint string    `json:"mountPoint"`
	Status     string    `json:"status"`
	Summary    string    `json:"summary"`
	Output     string    `json:"output"`
	CheckedAt  time.Time `json:"checkedAt"`
}

type OperationError struct {
	Code string `json:"code"`
}

func (e OperationError) Error() string { return e.Code }
func ErrorCode(err error) string {
	var operation OperationError
	if errors.As(err, &operation) {
		return operation.Code
	}
	return "storage_unavailable"
}
func Failed(code string) error { return OperationError{Code: code} }

var deviceName = regexp.MustCompile(`^/dev/[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
var blockNumber = regexp.MustCompile(`^[0-9]+:[0-9]+$`)
var jobID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidJobID(id string) bool { return jobID.MatchString(id) }
func ValidVolumeName(name string) bool {
	if name == "" || len(name) > 128 || !utf8.ValidString(name) || name != strings.TrimSpace(name) {
		return false
	}
	for i, r := range name {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			continue
		}
		if i == 0 || (r != ' ' && r != '_' && r != '-') {
			return false
		}
	}
	return true
}

func (r CreateVolumeRequest) Validate() error {
	sequence, err := strconv.ParseUint(r.Disk.DiskSequence, 10, 64)
	if !deviceName.MatchString(r.Disk.Device) || !blockNumber.MatchString(r.Disk.MajorMinor) || err != nil || sequence == 0 || r.Disk.SizeBytes == 0 || !ValidVolumeName(r.Name) {
		return Failed("invalid_request")
	}
	if r.Confirmation != r.Disk.Device {
		return Failed("confirmation_required")
	}
	return nil
}

// VerifyIdentity also fails closed if system disk discovery became ambiguous.
// The caller must read a new inventory before each destructive operation.
func VerifyIdentity(inventory Inventory, identity DiskIdentity) (Drive, error) {
	if !inventory.SystemIdentified {
		return Drive{}, Failed("system_disks_unknown")
	}
	for _, drive := range inventory.Drives {
		if drive.Device != identity.Device {
			continue
		}
		if drive.Role != Data {
			return Drive{}, Failed("protected_disk")
		}
		if drive.Identity() != identity {
			return Drive{}, Failed("disk_changed")
		}
		if drive.ReadOnly {
			return Drive{}, Failed("disk_read_only")
		}
		return drive, nil
	}
	return Drive{}, Failed("disk_changed")
}

// ValidateTarget restricts initial single-disk creation to unconfigured whole disks.
// The agent additionally probes signatures and revalidates the opened block device.
func ValidateTarget(inventory Inventory, request CreateVolumeRequest) (Drive, error) {
	if err := request.Validate(); err != nil {
		return Drive{}, err
	}
	drive, err := VerifyIdentity(inventory, request.Disk)
	if err != nil {
		return Drive{}, err
	}
	if drive.InUse || len(drive.MountPoints) > 0 {
		return Drive{}, Failed("disk_in_use")
	}
	if len(drive.Partitions) > 0 || drive.PartitionTable != "" || drive.Filesystem != "" {
		return Drive{}, Failed("disk_not_empty")
	}
	return drive, nil
}

func (r WipeDiskRequest) Validate() error {
	sequence, err := strconv.ParseUint(r.Disk.DiskSequence, 10, 64)
	if !deviceName.MatchString(r.Disk.Device) || !blockNumber.MatchString(r.Disk.MajorMinor) || err != nil || sequence == 0 || r.Disk.SizeBytes == 0 {
		return Failed("invalid_request")
	}
	if r.Confirmation != r.Disk.Device {
		return Failed("confirmation_required")
	}
	return nil
}

func ValidateWipeTarget(inventory Inventory, request WipeDiskRequest) (Drive, error) {
	if err := request.Validate(); err != nil {
		return Drive{}, err
	}
	drive, err := VerifyIdentity(inventory, request.Disk)
	if err != nil {
		return Drive{}, err
	}
	if drive.InUse || len(drive.MountPoints) > 0 {
		return Drive{}, Failed("disk_in_use")
	}
	for _, part := range drive.Partitions {
		if len(part.MountPoints) > 0 {
			return Drive{}, Failed("disk_in_use")
		}
	}
	for _, arr := range inventory.Arrays {
		for _, member := range arr.Members {
			if member == drive.Device {
				return Drive{}, Failed("disk_in_use")
			}
		}
	}
	return drive, nil
}

var managedMountPattern = regexp.MustCompile(`^/srv/satronix/volumes/[0-9a-f]{32}$`)

func ValidManagedVolumeMount(mount string) bool {
	return managedMountPattern.MatchString(mount)
}

type JobState string

const (
	Queued     JobState = "queued"
	Checking   JobState = "checking"
	Formatting JobState = "formatting"
	Mounting   JobState = "mounting"
	Rebuilding JobState = "rebuilding"
	Complete   JobState = "complete"
	FailedJob  JobState = "failed"
)

type Job struct {
	ID         string              `json:"id"`
	Raid       *RaidRequest        `json:"raid,omitempty"`
	Repair     *RaidRepairRequest  `json:"repair,omitempty"`
	Progress   *float64            `json:"progress,omitempty"`
	Request    CreateVolumeRequest `json:"request"`
	State      JobState            `json:"state"`
	Error      string              `json:"error,omitempty"`
	Formatted  bool                `json:"formatted"`
	MountPoint string              `json:"mountPoint"`
	CreatedAt  time.Time           `json:"createdAt"`
	UpdatedAt  time.Time           `json:"updatedAt"`
}

func (job Job) Terminal() bool  { return job.State == Complete || job.State == FailedJob }
func (job Job) CanResume() bool { return job.State == FailedJob && job.Formatted }
func (job Job) ExpectedMountPoint() string {
	return "/srv/satronix/volumes/" + strings.ReplaceAll(job.ID, "-", "")
}
