// Package backupadmin manages repositories on explicitly selected data disks and
// schedules point-in-time backups of managed shared folders.
package backupadmin

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

var snapshotID = regexp.MustCompile(`^[0-9a-f]{64}$`)
var recoveryKey = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
var devicePath = regexp.MustCompile(`^/dev/[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var blockNumber = regexp.MustCompile(`^[0-9]+:[0-9]+$`)

// Target includes both the physical disk identity and the selected filesystem
// device. An empty filesystem is eligible only on an unused whole disk.
type Target struct {
	Disk       storage.DiskIdentity `json:"disk"`
	Device     string               `json:"device"`
	MajorMinor string               `json:"majorMinor"`
	SizeBytes  uint64               `json:"sizeBytes"`
	Filesystem string               `json:"filesystem"`
	UUID       string               `json:"uuid"`
	External   bool                 `json:"external"`
}

func supported(fs string) bool { return fs == "btrfs" || fs == "ext4" }
func (t Target) Blank() bool   { return t.Filesystem == "" }
func (t Target) Validate() error {
	if !devicePath.MatchString(t.Device) || !blockNumber.MatchString(t.MajorMinor) || t.SizeBytes == 0 {
		return storage.Failed("invalid_request")
	}
	base := storage.CreateVolumeRequest{Disk: t.Disk, Name: "SatronixBackup", Confirmation: t.Disk.Device}
	if err := base.Validate(); err != nil {
		return err
	}
	if t.Blank() {
		if t.Device != t.Disk.Device || t.MajorMinor != t.Disk.MajorMinor || t.SizeBytes != t.Disk.SizeBytes || t.UUID != "" {
			return storage.Failed("invalid_request")
		}
	} else if !supported(t.Filesystem) || !storage.ValidJobID(t.UUID) {
		return storage.Failed("backup_unsupported_filesystem")
	}
	return nil
}
func Targets(inventory storage.Inventory) []Target {
	result := []Target{}
	if !inventory.SystemIdentified {
		return result
	}
	for _, disk := range inventory.Drives {
		if disk.Role != storage.Data || disk.ReadOnly || disk.InUse || len(disk.MountPoints) != 0 {
			continue
		}
		external := disk.Removable || disk.Transport == "usb"
		option := Target{Disk: disk.Identity(), Device: disk.Device, MajorMinor: disk.MajorMinor, SizeBytes: disk.Identity().SizeBytes, Filesystem: disk.Filesystem, UUID: disk.FilesystemUUID, External: external}
		if len(disk.Partitions) == 0 && disk.PartitionTable == "" {
			if option.Validate() == nil {
				result = append(result, option)
			}
		}
		for _, part := range disk.Partitions {
			if part.ReadOnly || len(part.MountPoints) != 0 || part.SizeBytes == nil || !supported(part.Filesystem) {
				continue
			}
			option := Target{Disk: disk.Identity(), Device: part.Device, MajorMinor: part.MajorMinor, SizeBytes: *part.SizeBytes, Filesystem: part.Filesystem, UUID: part.FilesystemUUID, External: external}
			if option.Validate() == nil {
				result = append(result, option)
			}
		}
	}
	return result
}
func VerifyTarget(inventory storage.Inventory, target Target) error {
	if err := target.Validate(); err != nil {
		return err
	}
	if _, err := storage.VerifyIdentity(inventory, target.Disk); err != nil {
		return err
	}
	for _, candidate := range Targets(inventory) {
		if candidate == target {
			return nil
		}
	}
	return storage.Failed("backup_disk_changed")
}

type Share struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	VolumeID   string `json:"volumeId"`
	VolumeName string `json:"volumeName"`
}
type Repository struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	FSUUID         string     `json:"fsUuid"`
	Filesystem     string     `json:"filesystem"`
	ResticID       string     `json:"resticId,omitempty"`
	Ready          bool       `json:"ready"`
	Error          string     `json:"error,omitempty"`
	Connected      bool       `json:"connected"`
	Device         string     `json:"device,omitempty"`
	CapacityBytes  uint64     `json:"capacityBytes,omitempty"`
	AvailableBytes uint64     `json:"availableBytes,omitempty"`
	InitialTarget  Target     `json:"initialTarget"`
	Snapshots      []Snapshot `json:"snapshots"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}
type Snapshot struct {
	ID         string    `json:"id"`
	ShareID    string    `json:"shareId"`
	ShareName  string    `json:"shareName"`
	Time       time.Time `json:"time"`
	Path       string    `json:"path"`
	TotalBytes uint64    `json:"totalBytes,omitempty"`
	Files      uint64    `json:"files,omitempty"`
}
type Plan struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	RepositoryID string    `json:"repositoryId"`
	ShareID      string    `json:"shareId"`
	Schedule     string    `json:"schedule"`
	Hour         int       `json:"hour"`
	Minute       int       `json:"minute"`
	Weekday      int       `json:"weekday"`
	NextRun      time.Time `json:"nextRun"`
	LastRun      time.Time `json:"lastRun"`
}

func (p Plan) Validate() error {
	if !storage.ValidVolumeName(p.Name) || !storage.ValidJobID(p.RepositoryID) || !storage.ValidJobID(p.ShareID) || p.Hour < 0 || p.Hour > 23 || p.Minute < 0 || p.Minute > 59 || p.Weekday < 0 || p.Weekday > 6 {
		return storage.Failed("invalid_request")
	}
	switch p.Schedule {
	case "manual", "daily", "weekly":
		return nil
	}
	return storage.Failed("invalid_request")
}
func (p Plan) Next(after time.Time) time.Time {
	if p.Schedule == "manual" {
		return time.Time{}
	}
	local := after.In(time.Local)
	candidate := time.Date(local.Year(), local.Month(), local.Day(), p.Hour, p.Minute, 0, 0, local.Location())
	if !candidate.After(local) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	if p.Schedule == "weekly" {
		for int(candidate.Weekday()) != p.Weekday {
			candidate = candidate.AddDate(0, 0, 1)
		}
	}
	return candidate.UTC()
}

type Job struct {
	ID           string    `json:"id"`
	Action       string    `json:"action"`
	RepositoryID string    `json:"repositoryId,omitempty"`
	PlanID       string    `json:"planId,omitempty"`
	ShareID      string    `json:"shareId,omitempty"`
	ShareName    string    `json:"shareName,omitempty"`
	VolumeID     string    `json:"volumeId,omitempty"`
	SnapshotID   string    `json:"snapshotId,omitempty"`
	Destination  string    `json:"destination,omitempty"`
	Name         string    `json:"name,omitempty"`
	Target       Target    `json:"target"`
	State        string    `json:"state"`
	Error        string    `json:"error,omitempty"`
	Progress     float64   `json:"progress"`
	BytesDone    uint64    `json:"bytesDone"`
	TotalBytes   uint64    `json:"totalBytes"`
	Scheduled    bool      `json:"scheduled"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (j Job) Terminal() bool { return j.State == "complete" || j.State == "failed" }

type Action struct {
	Action       string `json:"action"`
	RepositoryID string `json:"repositoryId,omitempty"`
	PlanID       string `json:"planId,omitempty"`
	Name         string `json:"name,omitempty"`
	Target       Target `json:"target"`
	Confirmation string `json:"confirmation,omitempty"`
	Key          string `json:"key,omitempty"`
	SnapshotID   string `json:"snapshotId,omitempty"`
	ShareID      string `json:"shareId,omitempty"`
	Destination  string `json:"destination,omitempty"`
}

func (a Action) Validate() error {
	switch a.Action {
	case "prepare", "import":
		if err := a.Target.Validate(); err != nil {
			return err
		}
		if !storage.ValidVolumeName(a.Name) || a.Confirmation != a.Target.Device {
			return storage.Failed("confirmation_required")
		}
		if a.Action == "import" && (a.Target.Blank() || !recoveryKey.MatchString(a.Key)) {
			return storage.Failed("backup_invalid_key")
		}
		if a.Action == "prepare" && a.Key != "" {
			return storage.Failed("invalid_request")
		}
	case "retry-prepare", "refresh", "verify":
		if !storage.ValidJobID(a.RepositoryID) {
			return storage.Failed("invalid_request")
		}
	case "backup":
		if !storage.ValidJobID(a.PlanID) {
			return storage.Failed("invalid_request")
		}
	case "restore":
		if !storage.ValidJobID(a.RepositoryID) || !snapshotID.MatchString(a.SnapshotID) || !storage.ValidJobID(a.ShareID) || !storage.ValidVolumeName(a.Destination) || a.Confirmation != a.Destination {
			return storage.Failed("confirmation_required")
		}
	default:
		return storage.Failed("invalid_request")
	}
	return nil
}

type Status struct {
	Enabled      bool         `json:"enabled"`
	Timezone     string       `json:"timezone"`
	Repositories []Repository `json:"repositories"`
	Plans        []Plan       `json:"plans"`
	Jobs         []Job        `json:"jobs"`
	Targets      []Target     `json:"targets"`
	Shares       []Share      `json:"shares"`
}

func Reply(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		code := storage.ErrorCode(err)
		status := http.StatusServiceUnavailable
		switch code {
		case "invalid_request", "confirmation_required", "backup_invalid_key", "backup_unsupported_filesystem":
			status = http.StatusBadRequest
		case "protected_disk", "backup_disabled", "backup_unsafe_path":
			status = http.StatusForbidden
		case "backup_not_found":
			status = http.StatusNotFound
		case "backup_disk_changed", "backup_busy", "disk_in_use", "disk_not_empty", "backup_repository_exists", "backup_destination_exists", "backup_not_ready", "backup_disconnected", "backup_repository_in_use":
			status = http.StatusConflict
		}
		w.WriteHeader(status)
		value = storage.OperationError{Code: code}
	}
	_ = json.NewEncoder(w).Encode(value)
}
func ValidSnapshotID(id string) bool { return snapshotID.MatchString(id) }
func nameTag(name string) string     { return "satronix-name:" + strings.ReplaceAll(name, ",", "") }

// Result is the state observed after a successful backend operation. Recovery
// keys are kept separately in root-only files and are never serialized here.
type Result struct {
	Repository Repository
	Snapshots  []Snapshot
}
