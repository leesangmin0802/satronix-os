package storage

import (
	"slices"
	"strings"
)

type RaidRequest struct {
	Name         string         `json:"name"`
	Level        string         `json:"level"`
	Disks        []DiskIdentity `json:"disks"`
	Confirmation string         `json:"confirmation"`
}

func (r RaidRequest) Validate() error {
	count := len(r.Disks)
	if !ValidVolumeName(r.Name) || count > 12 {
		return Failed("invalid_request")
	}
	switch r.Level {
	case "raid1":
		if count != 2 {
			return Failed("raid_disk_count")
		}
	case "raid5":
		if count < 3 {
			return Failed("raid_disk_count")
		}
	case "raid6":
		if count < 4 {
			return Failed("raid_disk_count")
		}
	default:
		return Failed("invalid_request")
	}
	if r.Confirmation != r.Name {
		return Failed("confirmation_required")
	}
	seen := map[string]bool{}
	for _, disk := range r.Disks {
		if err := r.Target(disk).Validate(); err != nil {
			return err
		}
		if seen[disk.Device] || seen[disk.MajorMinor] {
			return Failed("raid_duplicate_disk")
		}
		seen[disk.Device], seen[disk.MajorMinor] = true, true
	}
	return nil
}
func (r RaidRequest) Target(disk DiskIdentity) CreateVolumeRequest {
	return CreateVolumeRequest{Disk: disk, Name: r.Name, Confirmation: disk.Device}
}

type RaidRepairRequest struct {
	ArrayID      string       `json:"arrayId"`
	Disk         DiskIdentity `json:"disk"`
	Confirmation string       `json:"confirmation"`
}

func (r RaidRepairRequest) Validate() error {
	if !ValidJobID(r.ArrayID) {
		return Failed("invalid_request")
	}
	return r.Target().Validate()
}
func (r RaidRepairRequest) Target() CreateVolumeRequest {
	return CreateVolumeRequest{Disk: r.Disk, Name: "RAID", Confirmation: r.Confirmation}
}

// RaidUUID is the mdadm metadata UUID, independent of the kernel device name.
func RaidUUID(id string) string {
	if !ValidJobID(id) {
		return ""
	}
	raw := strings.ReplaceAll(id, "-", "")
	return raw[:8] + ":" + raw[8:16] + ":" + raw[16:24] + ":" + raw[24:]
}
func (job Job) ValidRequest() bool {
	if job.Raid != nil {
		return job.Repair == nil && job.Raid.Validate() == nil && job.Request.Name == job.Raid.Name
	}
	if job.Repair != nil {
		return job.Repair.Validate() == nil
	}
	return job.Request.Validate() == nil
}
func (job Job) UsesDisk(disk DiskIdentity) bool {
	if job.Raid != nil {
		return slices.Contains(job.Raid.Disks, disk)
	}
	if job.Repair != nil {
		return job.Repair.Disk == disk
	}
	return job.Request.Disk == disk
}
