//go:build linux

package volumeagent

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

const mdadm = "/usr/sbin/mdadm"

func mdCommand(ctx context.Context, files []*os.File, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, mdadm, args...)
	cmd.ExtraFiles = files
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("mdadm %s failed: %v: %s", args[0], err, output)
	}
	return output, err
}

func closeDisks(files []*os.File) {
	for _, file := range files {
		file.Close()
	}
}

// Verify and lock every whole disk before opening mdadm's destructive path.
func raidDisks(ctx context.Context, request storage.RaidRequest) ([]*os.File, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	inventory, err := storage.Read(ctx)
	if err != nil {
		return nil, storage.Failed("storage_unavailable")
	}
	files := make([]*os.File, 0, len(request.Disks))
	success := false
	defer func() {
		if !success {
			closeDisks(files)
		}
	}()
	for _, disk := range request.Disks {
		if _, err := storage.ValidateTarget(inventory, request.Target(disk)); err != nil {
			return nil, err
		}
		file, err := openDisk(disk)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
		if unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
			return nil, storage.Failed("disk_in_use")
		}
		if err = emptyDisk(ctx, file, disk); err != nil {
			return nil, err
		}
	}
	inventory, err = storage.Read(ctx)
	if err != nil {
		return nil, storage.Failed("storage_unavailable")
	}
	for i, disk := range request.Disks {
		if _, err := storage.ValidateTarget(inventory, request.Target(disk)); err != nil {
			return nil, err
		}
		if err = checkDescriptor(files[i], disk); err != nil {
			return nil, err
		}
	}
	success = true
	return files, nil
}

func (LinuxBackend) CheckRaid(ctx context.Context, request storage.RaidRequest) error {
	files, err := raidDisks(ctx, request)
	closeDisks(files)
	return err
}

func raidIdentity(array storage.Array) (storage.DiskIdentity, error) {
	if array.SizeBytes == nil || *array.SizeBytes == 0 || array.MajorMinor == "" || !strings.HasPrefix(filepath.Base(array.Device), "md") {
		return storage.DiskIdentity{}, storage.Failed("raid_array_unavailable")
	}
	data, err := os.ReadFile(filepath.Join("/sys/class/block", filepath.Base(array.Device), "diskseq"))
	if err != nil {
		return storage.DiskIdentity{}, storage.Failed("raid_array_unavailable")
	}
	return storage.DiskIdentity{Device: array.Device, MajorMinor: array.MajorMinor, DiskSequence: strings.TrimSpace(string(data)), SizeBytes: *array.SizeBytes}, nil
}

func hasMDUUID(ctx context.Context, array *os.File, identity storage.DiskIdentity, id string) bool {
	if checkDescriptor(array, identity) != nil {
		return false
	}
	data, err := mdCommand(ctx, []*os.File{array}, "--detail", "--export", "/proc/self/fd/3")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "MD_UUID="+storage.RaidUUID(id) {
			return checkDescriptor(array, identity) == nil
		}
	}
	return false
}

// Resolve the current kernel name by md metadata identity, never by md number.
func findRaid(ctx context.Context, job storage.Job) (storage.Array, storage.DiskIdentity, *os.File, error) {
	if job.Raid == nil || !job.ValidRequest() || !storage.ValidJobID(job.ID) {
		return storage.Array{}, storage.DiskIdentity{}, nil, storage.Failed("invalid_request")
	}
	inventory, err := storage.Read(ctx)
	if err != nil || !inventory.SystemIdentified {
		return storage.Array{}, storage.DiskIdentity{}, nil, storage.Failed("system_disks_unknown")
	}
	var matched storage.Array
	var matchedIdentity storage.DiskIdentity
	var matchedFile *os.File
	for _, array := range inventory.Arrays {
		if array.Role != storage.Data || array.Level != job.Raid.Level || array.ExpectedMembers == nil || *array.ExpectedMembers != len(job.Raid.Disks) {
			continue
		}
		identity, err := raidIdentity(array)
		if err != nil {
			continue
		}
		file, err := openDisk(identity)
		if err != nil {
			continue
		}
		if hasMDUUID(ctx, file, identity, job.ID) {
			if matchedFile != nil {
				matchedFile.Close()
				file.Close()
				return storage.Array{}, storage.DiskIdentity{}, nil, storage.Failed("raid_array_changed")
			}
			matched, matchedIdentity, matchedFile = array, identity, file
			continue
		}
		file.Close()
	}
	if matchedFile != nil {
		return matched, matchedIdentity, matchedFile, nil
	}
	return storage.Array{}, storage.DiskIdentity{}, nil, storage.Failed("raid_array_unavailable")
}

func waitForRaid(ctx context.Context, job storage.Job) (storage.Array, storage.DiskIdentity, *os.File, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		array, identity, file, err := findRaid(ctx, job)
		if err == nil {
			return array, identity, file, nil
		}
		select {
		case <-ctx.Done():
			return array, identity, nil, err
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func formatRaid(ctx context.Context, job storage.Job, beforeWrite func() error) error {
	files, err := raidDisks(ctx, *job.Raid)
	if err != nil {
		return err
	}
	defer closeDisks(files)
	if err = beforeWrite(); err != nil {
		return err
	}
	name := "satronix-" + strings.ReplaceAll(job.ID, "-", "")[:12]
	device := "/dev/md/" + name
	if _, err = os.Lstat(device); !os.IsNotExist(err) {
		return storage.Failed("raid_array_exists")
	}
	args := []string{"--create", device, "--metadata=1.2", "--name=" + name, "--uuid=" + storage.RaidUUID(job.ID), "--level=" + job.Raid.Level, "--raid-devices=" + strconv.Itoa(len(files)), "--bitmap=internal", "--run"}
	for i := range files {
		args = append(args, fmt.Sprintf("/proc/self/fd/%d", i+3))
	}
	createCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if _, err = mdCommand(createCtx, files, args...); err != nil {
		return storage.Failed("raid_create_failed")
	}
	array, identity, file, err := waitForRaid(ctx, job)
	if err != nil {
		return err
	}
	defer file.Close()
	// Confirm the array is exclusively backed by the intended members before mkfs.
	for _, member := range array.Members {
		matched := false
		for _, disk := range job.Raid.Disks {
			if member == disk.Device {
				matched = true
				break
			}
		}
		if !matched {
			return storage.Failed("raid_array_changed")
		}
	}
	if len(array.Members) != len(files) || checkDescriptor(file, identity) != nil {
		return storage.Failed("raid_array_changed")
	}
	inventory, err := storage.Read(ctx)
	if err != nil {
		return storage.Failed("storage_unavailable")
	}
	for i, disk := range job.Raid.Disks {
		if _, err := storage.VerifyIdentity(inventory, disk); err != nil {
			return err
		}
		if err = checkDescriptor(files[i], disk); err != nil {
			return err
		}
	}
	if err = emptyDisk(ctx, file, identity); err != nil {
		return err
	}
	formatCtx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop()
	if _, err = command(formatCtx, file, "/usr/sbin/mkfs.btrfs", "--quiet", "--nodiscard", "--label", job.Request.Name, "--uuid", job.ID, "/proc/self/fd/3"); err != nil {
		return storage.Failed("format_failed")
	}
	if !hasFilesystem(ctx, file, job.ID) {
		return storage.Failed("format_verification_failed")
	}
	return nil
}

func verifiedRaidFilesystem(ctx context.Context, job storage.Job) (storage.DiskIdentity, *os.File, error) {
	_, identity, file, err := findRaid(ctx, job)
	if err != nil {
		return storage.DiskIdentity{}, nil, err
	}
	if !hasFilesystem(ctx, file, job.ID) {
		file.Close()
		return storage.DiskIdentity{}, nil, storage.Failed("format_verification_failed")
	}
	return identity, file, nil
}

func memberInSync(array storage.Array, device string) bool {
	for _, member := range array.MemberStates {
		if member.Device != device {
			continue
		}
		for _, state := range strings.Split(member.State, ",") {
			if state == "in_sync" {
				return true
			}
		}
	}
	return false
}

func repairable(array storage.Array) bool {
	if array.Degraded == nil || *array.Degraded < 1 || array.SyncAction != "idle" {
		return false
	}
	tolerance := 1
	if array.Level == "raid6" {
		tolerance = 2
	}
	if *array.Degraded > tolerance {
		return false
	}
	switch array.State {
	case "active", "active-idle", "clean", "read-auto":
	default:
		return false
	}
	for _, member := range array.MemberStates {
		for _, state := range strings.Split(member.State, ",") {
			if state == "spare" || state == "replacement" {
				return false
			}
		}
	}
	return true
}

func verifyRepair(ctx context.Context, job storage.Job, request storage.RaidRepairRequest) (storage.Array, storage.DiskIdentity, *os.File, error) {
	if request.Validate() != nil || request.ArrayID != job.ID {
		return storage.Array{}, storage.DiskIdentity{}, nil, storage.Failed("invalid_request")
	}
	array, identity, file, err := findRaid(ctx, job)
	if err != nil {
		return array, identity, nil, err
	}
	if !repairable(array) || !hasFilesystem(ctx, file, job.ID) {
		file.Close()
		return array, identity, nil, storage.Failed("raid_not_degraded")
	}
	minimum := job.Raid.Disks[0].SizeBytes
	for _, disk := range job.Raid.Disks {
		minimum = min(minimum, disk.SizeBytes)
	}
	if request.Disk.SizeBytes < minimum {
		file.Close()
		return array, identity, nil, storage.Failed("raid_disk_too_small")
	}
	return array, identity, file, nil
}

func (b LinuxBackend) CheckRepair(ctx context.Context, job storage.Job, request storage.RaidRepairRequest) error {
	_, _, file, err := verifyRepair(ctx, job, request)
	if err != nil {
		return err
	}
	defer file.Close()
	return b.Check(ctx, request.Target())
}

func (b LinuxBackend) Repair(ctx context.Context, job storage.Job, request storage.RaidRepairRequest, progress func(float64) error) error {
	array, identity, file, err := verifyRepair(ctx, job, request)
	if err != nil {
		return err
	}
	defer file.Close()
	initial := *array.Degraded
	if err = validateTarget(ctx, request.Target()); err != nil {
		return err
	}
	disk, err := openDisk(request.Disk)
	if err != nil {
		return err
	}
	defer disk.Close()
	if unix.Flock(int(disk.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return storage.Failed("disk_in_use")
	}
	if err = emptyDisk(ctx, disk, request.Disk); err != nil {
		return err
	}
	if err = validateTarget(ctx, request.Target()); err != nil {
		return err
	}
	current, currentIdentity, check, err := verifyRepair(ctx, job, request)
	if err != nil {
		return err
	}
	check.Close()
	if identity != currentIdentity || *current.Degraded != initial || checkDescriptor(disk, request.Disk) != nil {
		return storage.Failed("raid_array_changed")
	}
	if err = progress(0); err != nil {
		return err
	}
	// Remove only members already marked faulty. Healthy disks remain untouched.
	faulty := false
	for _, member := range current.MemberStates {
		for _, state := range strings.Split(member.State, ",") {
			if state == "faulty" {
				faulty = true
			}
		}
	}
	// mdadm requires a canonical /dev path in manage mode. The mounted
	// array remains pinned by file and is identified again before the add.
	if faulty {
		if _, err = mdCommand(ctx, nil, "--manage", identity.Device, "--remove", "failed"); err != nil {
			return storage.Failed("raid_remove_failed")
		}
	}
	if !hasMDUUID(ctx, file, identity, job.ID) || checkDescriptor(disk, request.Disk) != nil {
		return storage.Failed("raid_array_changed")
	}
	if _, err = mdCommand(ctx, []*os.File{disk}, "--manage", identity.Device, "--add", "/proc/self/fd/3"); err != nil {
		return storage.Failed("raid_add_failed")
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	last := float64(-1)
	idleSince := time.Time{}
	for {
		current, found, opened, err := findRaid(ctx, job)
		if err != nil {
			return err
		}
		opened.Close()
		if found != identity || checkDescriptor(disk, request.Disk) != nil {
			return storage.Failed("raid_array_changed")
		}
		if current.Degraded != nil && *current.Degraded < initial && memberInSync(current, request.Disk.Device) {
			return progress(100)
		}
		memberFound := false
		for _, member := range current.MemberStates {
			if member.Device != request.Disk.Device {
				continue
			}
			memberFound = true
			if strings.Contains(member.State, "faulty") {
				return storage.Failed("raid_rebuild_failed")
			}
		}
		if !memberFound {
			return storage.Failed("raid_rebuild_failed")
		}
		// The kernel can briefly report idle while scheduling recovery. If it
		// remains idle or frozen without completing, release the worker and
		// keep the actual array state visible for diagnosis.
		if current.SyncAction == "idle" || current.SyncAction == "frozen" || current.State == "readonly" {
			if idleSince.IsZero() {
				idleSince = time.Now()
			}
			if time.Since(idleSince) > 15*time.Second {
				return storage.Failed("raid_rebuild_failed")
			}
		} else {
			idleSince = time.Time{}
		}
		if current.Progress != nil && *current.Progress != last {
			last = *current.Progress
			if err := progress(last); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
