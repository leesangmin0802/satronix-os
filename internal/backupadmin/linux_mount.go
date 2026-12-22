//go:build linux

package backupadmin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

type LinuxBackend struct {
	StateDir     string
	SourceShares func(context.Context) []Share
	ManagedJobs  func() []storage.Job
	OpenDisk     func(storage.DiskIdentity) (*os.File, error)
	Format       func(context.Context, storage.Job, func() error) error
}

func (b LinuxBackend) Inventory(ctx context.Context) (storage.Inventory, error) {
	inventory, err := storage.Read(ctx)
	if err != nil || b.ManagedJobs == nil {
		return inventory, err
	}
	jobs := b.ManagedJobs()
	for i := range inventory.Drives {
		disk := &inventory.Drives[i]
		for _, job := range jobs {
			if job.ID == disk.FilesystemUUID || (!job.Terminal() && job.Request.Disk == disk.Identity()) {
				disk.InUse = true
			}
			for _, part := range disk.Partitions {
				if part.FilesystemUUID == job.ID {
					disk.InUse = true
				}
			}
		}
	}
	return inventory, nil
}
func (b LinuxBackend) Shares(ctx context.Context) []Share {
	if b.SourceShares == nil {
		return []Share{}
	}
	return b.SourceShares(ctx)
}
func command(ctx context.Context, file *os.File, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if file != nil {
		cmd.ExtraFiles = []*os.File{file}
	}
	return cmd.Output()
}
func privateDirectory(path string) error {
	var info unix.Stat_t
	if unix.Lstat(path, &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFDIR || info.Uid != 0 || info.Mode&0022 != 0 {
		return storage.Failed("backup_unsafe_path")
	}
	return nil
}
func secureDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return storage.Failed("backup_unsafe_path")
	}
	return privateDirectory(path)
}
func fsTarget(inventory storage.Inventory, uuid, fs string) (Target, error) {
	if !storage.ValidJobID(uuid) || !supported(fs) {
		return Target{}, storage.Failed("invalid_request")
	}
	var result Target
	uuids := 0
	for _, disk := range inventory.Drives {
		if disk.FilesystemUUID == uuid {
			uuids++
		}
		for _, part := range disk.Partitions {
			if part.FilesystemUUID == uuid {
				uuids++
			}
		}
	}
	if uuids != 1 {
		return Target{}, storage.Failed("backup_disconnected")
	}
	matches := 0
	for _, target := range Targets(inventory) {
		if target.UUID == uuid && target.Filesystem == fs {
			matches++
			result = target
		}
	}
	if matches != 1 {
		return Target{}, storage.Failed("backup_disconnected")
	}
	return result, nil
}
func (b LinuxBackend) locate(ctx context.Context, repo Repository) (Target, error) {
	inventory, err := b.Inventory(ctx)
	if err != nil {
		return Target{}, err
	}
	return fsTarget(inventory, repo.FSUUID, repo.Filesystem)
}
func blockDevice(file *os.File, target Target) error {
	var info unix.Stat_t
	if unix.Fstat(int(file.Fd()), &info) != nil || info.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(info.Rdev)), unix.Minor(uint64(info.Rdev))) != target.MajorMinor {
		return storage.Failed("backup_disk_changed")
	}
	var size uint64
	_, _, err := unix.Syscall(unix.SYS_IOCTL, file.Fd(), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&size)))
	if err != 0 || size != target.SizeBytes {
		return storage.Failed("backup_disk_changed")
	}
	readOnly, e := unix.IoctlGetInt(int(file.Fd()), unix.BLKROGET)
	if e != nil || readOnly != 0 {
		return storage.Failed("disk_read_only")
	}
	return nil
}
func probe(ctx context.Context, file *os.File, target Target) error {
	data, err := command(ctx, file, "/usr/sbin/blkid", "-p", "-o", "export", "/proc/self/fd/3")
	if err != nil {
		return storage.Failed("backup_disk_changed")
	}
	properties := map[string]string{}
	for _, row := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(row, "=")
		if ok {
			properties[key] = value
		}
	}
	if properties["UUID"] != target.UUID || properties["TYPE"] != target.Filesystem {
		return storage.Failed("backup_disk_changed")
	}
	if target.Filesystem == "btrfs" {
		data, err = command(ctx, file, "/usr/bin/btrfs", "inspect-internal", "dump-super", "/proc/self/fd/3")
		if err != nil {
			return storage.Failed("backup_disk_changed")
		}
		single := false
		for _, row := range strings.Split(string(data), "\n") {
			fields := strings.Fields(row)
			if len(fields) == 2 && fields[0] == "num_devices" && fields[1] == "1" {
				single = true
			}
		}
		if !single {
			return storage.Failed("backup_multidevice")
		}
	}
	return nil
}
func exactMount(ctx context.Context, path, uuid, filesystem string) bool {
	data, err := command(ctx, nil, "/usr/bin/findmnt", "--noheadings", "--raw", "--mountpoint", path, "--output", "UUID,FSTYPE")
	if err != nil {
		return false
	}
	for _, row := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(row)
		if len(fields) != 2 || fields[0] != uuid || fields[1] != filesystem {
			return false
		}
	}
	return len(strings.TrimSpace(string(data))) > 0
}

// Mounting a pinned /proc/self/fd path prevents device substitution, but
// findmnt cannot resolve that process-private pathname to a UUID. Verify the
// mounted Btrfs filesystem itself (or ext4's block major/minor) instead.
func mountedTarget(ctx context.Context, path string, target Target, device *os.File) bool {
	if !mountExists(path) || probe(ctx, device, target) != nil {
		return false
	}
	var info unix.Statfs_t
	if unix.Statfs(path, &info) != nil {
		return false
	}
	if target.Filesystem == "btrfs" {
		if info.Type != unix.BTRFS_SUPER_MAGIC {
			return false
		}
		output, err := command(ctx, nil, "/usr/bin/btrfs", "filesystem", "show", "-m", path)
		if err != nil {
			return false
		}
		text := string(output)
		match := false
		for _, line := range strings.Split(text, "\n") {
			if _, id, ok := strings.Cut(line, "uuid: "); ok && strings.TrimSpace(id) == target.UUID {
				match = true
			}
		}
		return match && strings.Contains(text, "Total devices 1 ")
	}
	if target.Filesystem == "ext4" && info.Type == unix.EXT4_SUPER_MAGIC {
		output, err := command(ctx, nil, "/usr/bin/findmnt", "--noheadings", "--raw", "--mountpoint", path, "--output", "MAJ:MIN,FSTYPE")
		return err == nil && strings.TrimSpace(string(output)) == target.MajorMinor+" ext4"
	}
	return false
}
func mountExists(path string) bool {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && fields[4] == path {
			return true
		}
	}
	return false
}

// The filesystem is mounted only inside the agent's private mount namespace.
// A pinned disk descriptor and a freshly checked filesystem identity prevent
// an unplug/replug from silently redirecting the operation.
func (b LinuxBackend) withMount(ctx context.Context, target Target, operation func(string) error) (result error) {
	inventory, err := b.Inventory(ctx)
	if err != nil {
		return err
	}
	if err = VerifyTarget(inventory, target); err != nil {
		return err
	}
	if target.Blank() {
		return storage.Failed("backup_disk_changed")
	}
	parent, err := b.OpenDisk(target.Disk)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err = unix.Flock(int(parent.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return storage.Failed("disk_in_use")
	}
	var device *os.File
	if target.Device == target.Disk.Device {
		device = parent
	} else {
		fd, err := unix.Open(target.Device, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
		if err != nil {
			return storage.Failed("backup_disk_changed")
		}
		device = os.NewFile(uintptr(fd), target.Device)
		defer device.Close()
	}
	if err = blockDevice(device, target); err != nil {
		return err
	}
	if err = probe(ctx, device, target); err != nil {
		return err
	}
	inventory, err = b.Inventory(ctx)
	if err != nil {
		return err
	}
	if err = VerifyTarget(inventory, target); err != nil {
		return err
	}
	if err = privateDirectory(b.StateDir); err != nil {
		return err
	}
	mounts := filepath.Join(b.StateDir, "mounts")
	if err = secureDir(mounts); err != nil {
		return err
	}
	mountpoint := filepath.Join(mounts, target.UUID)
	if err = secureDir(mountpoint); err != nil {
		return err
	}
	entries, err := os.ReadDir(mountpoint)
	if err != nil || len(entries) != 0 || mountExists(mountpoint) {
		return storage.Failed("backup_mount_busy")
	}
	options := ""
	if target.Filesystem == "btrfs" {
		options = "subvolid=5"
	}
	source := "/proc/self/fd/" + strconv.Itoa(int(device.Fd()))
	if err = unix.Mount(source, mountpoint, target.Filesystem, unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, options); err != nil {
		return storage.Failed("backup_mount_failed")
	}
	defer func() {
		if err := unix.Unmount(mountpoint, 0); err != nil && result == nil {
			result = storage.Failed("backup_unmount_failed")
		}
	}()
	if !mountedTarget(ctx, mountpoint, target, device) {
		return storage.Failed("backup_disk_changed")
	}
	return operation(mountpoint)
}
func (b LinuxBackend) prepareTarget(ctx context.Context, repo Repository, job Job, stage func(string)) (Target, error) {
	if !repo.InitialTarget.Blank() {
		inventory, err := b.Inventory(ctx)
		if err != nil {
			return Target{}, err
		}
		if job.Action == "prepare" {
			if err = VerifyTarget(inventory, job.Target); err != nil {
				return Target{}, err
			}
		}
		return fsTarget(inventory, repo.FSUUID, repo.Filesystem)
	}
	if target, err := b.locate(ctx, repo); err == nil {
		return target, nil
	}
	request := storage.CreateVolumeRequest{Disk: repo.InitialTarget.Disk, Name: "SatronixBackup", Confirmation: repo.InitialTarget.Disk.Device}
	if err := request.Validate(); err != nil {
		return Target{}, err
	}
	stage("formatting")
	diskJob := storage.Job{ID: repo.FSUUID, Request: request}
	if err := b.Format(ctx, diskJob, func() error { return nil }); err != nil {
		return Target{}, err
	}
	_, _ = command(ctx, nil, "/usr/bin/udevadm", "trigger", "--action=change", "/sys/class/block/"+filepath.Base(request.Disk.Device))
	_, _ = command(ctx, nil, "/usr/bin/udevadm", "settle", "--timeout=10")
	retry, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if target, err := b.locate(retry, repo); err == nil {
			return target, nil
		}
		select {
		case <-retry.Done():
			return Target{}, storage.Failed("backup_disk_changed")
		case <-ticker.C:
		}
	}
}
func isMissing(err error) bool { return errors.Is(err, os.ErrNotExist) }
