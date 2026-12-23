//go:build linux

package volumeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

// LinuxBackend uses a newly verified block-device descriptor for each operation.
// Only fixed utility paths and fixed operation-specific arguments are executed.
type LinuxBackend struct{}

func command(ctx context.Context, file *os.File, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if file != nil {
		cmd.ExtraFiles = []*os.File{file}
	}
	output, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			log.Printf("%s failed: %v: %s", program, err, exit.Stderr)
		} else {
			log.Printf("%s failed: %v", program, err)
		}
	}
	return output, err
}

func ioctlUint64(fd int, request uintptr) (uint64, error) {
	var value uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&value)))
	runtime.KeepAlive(&value)
	if errno != 0 {
		return 0, errno
	}
	return value, nil
}

func checkDescriptor(file *os.File, identity storage.DiskIdentity) error {
	fd := int(file.Fd())
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != identity.MajorMinor {
		return storage.Failed("disk_changed")
	}
	size, err := ioctlUint64(fd, unix.BLKGETSIZE64)
	if err != nil || size != identity.SizeBytes {
		return storage.Failed("disk_changed")
	}
	sequence, err := ioctlUint64(fd, unix.BLKGETDISKSEQ)
	if err != nil || strconv.FormatUint(sequence, 10) != identity.DiskSequence {
		return storage.Failed("disk_changed")
	}
	readOnly, err := unix.IoctlGetInt(fd, unix.BLKROGET)
	if err != nil || readOnly != 0 {
		return storage.Failed("disk_read_only")
	}
	return nil
}

func openDisk(identity storage.DiskIdentity) (*os.File, error) {
	fd, err := unix.Open(identity.Device, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, storage.Failed("disk_unavailable")
	}
	file := os.NewFile(uintptr(fd), identity.Device)
	if err := checkDescriptor(file, identity); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func emptyDisk(ctx context.Context, file *os.File, identity storage.DiskIdentity) error {
	holders, err := os.ReadDir(filepath.Join("/sys/class/block", filepath.Base(identity.Device), "holders"))
	if err != nil || len(holders) != 0 {
		return storage.Failed("disk_in_use")
	}
	output, err := command(ctx, file, "/usr/sbin/wipefs", "--no-act", "--json", "--output", "TYPE,OFFSET,UUID", "/proc/self/fd/3")
	if err != nil {
		return storage.Failed("disk_probe_failed")
	}
	var result struct {
		Signatures []json.RawMessage `json:"signatures"`
	}
	if err := json.Unmarshal(output, &result); err != nil || result.Signatures == nil {
		return storage.Failed("disk_probe_failed")
	}
	if len(result.Signatures) != 0 {
		return storage.Failed("disk_not_empty")
	}
	return nil
}

func validateTarget(ctx context.Context, request storage.CreateVolumeRequest) error {
	inventory, err := storage.Read(ctx)
	if err != nil {
		return storage.Failed("storage_unavailable")
	}
	_, err = storage.ValidateTarget(inventory, request)
	return err
}

func (LinuxBackend) Check(ctx context.Context, request storage.CreateVolumeRequest) error {
	if err := validateTarget(ctx, request); err != nil {
		return err
	}
	file, err := openDisk(request.Disk)
	if err != nil {
		return err
	}
	defer file.Close()
	return emptyDisk(ctx, file, request.Disk)
}

func (LinuxBackend) Format(ctx context.Context, job storage.Job, beforeWrite func() error) error {
	if !storage.ValidJobID(job.ID) {
		return storage.Failed("invalid_request")
	}
	if job.Raid != nil {
		return formatRaid(ctx, job, beforeWrite)
	}
	if err := validateTarget(ctx, job.Request); err != nil {
		return err
	}
	file, err := openDisk(job.Request.Disk)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return storage.Failed("disk_in_use")
	}
	if err := emptyDisk(ctx, file, job.Request.Disk); err != nil {
		return err
	}
	if err := validateTarget(ctx, job.Request); err != nil {
		return err
	}
	if err := checkDescriptor(file, job.Request.Disk); err != nil {
		return err
	}
	if err := beforeWrite(); err != nil {
		return err
	}
	formatCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if _, err := command(formatCtx, file, "/usr/sbin/mkfs.btrfs", "--quiet", "--nodiscard", "--label", job.Request.Name, "--uuid", job.ID, "/proc/self/fd/3"); err != nil {
		return storage.Failed("format_failed")
	}
	if !hasFilesystem(ctx, file, job.ID) {
		return storage.Failed("format_verification_failed")
	}
	return nil
}

func hasFilesystem(ctx context.Context, file *os.File, id string) bool {
	output, err := command(ctx, file, "/usr/sbin/blkid", "-p", "-o", "export", "/proc/self/fd/3")
	if err != nil {
		return false
	}
	properties := make(map[string]string)
	for _, line := range strings.Split(string(output), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			properties[key] = value
		}
	}
	return properties["TYPE"] == "btrfs" && properties["UUID"] == id
}

func verifiedFilesystem(ctx context.Context, job storage.Job) (*os.File, error) {
	if !storage.ValidJobID(job.ID) || job.MountPoint != job.ExpectedMountPoint() {
		return nil, storage.Failed("invalid_request")
	}
	inventory, err := storage.Read(ctx)
	if err != nil {
		return nil, storage.Failed("storage_unavailable")
	}
	if _, err := storage.VerifyIdentity(inventory, job.Request.Disk); err != nil {
		return nil, err
	}
	file, err := openDisk(job.Request.Disk)
	if err != nil {
		return nil, err
	}
	if !hasFilesystem(ctx, file, job.ID) {
		file.Close()
		return nil, storage.Failed("format_verification_failed")
	}
	return file, nil
}

func (LinuxBackend) Formatted(ctx context.Context, job storage.Job) bool {
	var file *os.File
	var err error
	if job.Raid != nil {
		_, file, err = verifiedRaidFilesystem(ctx, job)
	} else {
		file, err = verifiedFilesystem(ctx, job)
	}
	if err != nil {
		return false
	}
	file.Close()
	return true
}

func rootDirectory(path string) error {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != 0 || stat.Mode&0022 != 0 {
		return storage.Failed("mount_directory_unsafe")
	}
	return nil
}

// A systemd service can see both the host mount and a bind mount for
// ReadWritePaths. Every reported layer must resolve to the intended FS.
func mountOutputMatches(output, id string) bool {
	for _, row := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(row)
		if len(fields) != 2 || fields[0] != id || fields[1] != "btrfs" {
			return false
		}
	}
	return true
}

func exactMount(ctx context.Context, job storage.Job) (bool, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/findmnt", "--noheadings", "--raw", "--mountpoint", job.MountPoint, "--output", "UUID,FSTYPE")
	output, err := cmd.Output()
	if err == nil {
		if mountOutputMatches(string(output), job.ID) {
			return true, nil
		}
		return false, storage.Failed("mount_directory_unsafe")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(output) == 0 {
		return false, nil
	}
	return false, storage.Failed("mount_verification_failed")
}

func prepareMountDirectory(ctx context.Context, job storage.Job) error {
	for _, path := range []string{"/srv", "/srv/satronix", "/srv/satronix/volumes"} {
		if err := rootDirectory(path); err != nil {
			return err
		}
	}
	if err := os.Mkdir(job.MountPoint, 0755); err != nil && !os.IsExist(err) {
		return storage.Failed("mount_directory_unsafe")
	}
	if err := rootDirectory(job.MountPoint); err != nil {
		return err
	}
	mounted, err := exactMount(ctx, job)
	if err != nil || mounted {
		return err
	}
	entries, err := os.ReadDir(job.MountPoint)
	if err != nil || len(entries) != 0 {
		return storage.Failed("mount_directory_unsafe")
	}
	return nil
}

func installUnit(name, content string) error {
	dir := "/etc/systemd/system"
	if err := rootDirectory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	file, err := os.CreateTemp(dir, ".satronix-mount-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0644); err == nil {
		_, err = file.WriteString(content)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return storage.Failed("mount_configuration_failed")
	}
	if err = os.Link(file.Name(), path); err != nil {
		if !os.IsExist(err) {
			return storage.Failed("mount_configuration_failed")
		}
		var stat unix.Stat_t
		if err := unix.Lstat(path, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Mode&0022 != 0 {
			return storage.Failed("mount_configuration_changed")
		}
		existing, err := os.ReadFile(path)
		if err != nil || string(existing) != content {
			return storage.Failed("mount_configuration_changed")
		}
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func (LinuxBackend) Mount(ctx context.Context, job storage.Job) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	identity := job.Request.Disk
	var file *os.File
	var err error
	if job.Raid != nil {
		identity, file, err = verifiedRaidFilesystem(ctx, job)
	} else {
		file, err = verifiedFilesystem(ctx, job)
	}
	if err != nil {
		return err
	}
	defer file.Close()
	if err := prepareMountDirectory(ctx, job); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "/usr/bin/udevadm", "trigger", "--action=change", filepath.Join("/sys/class/block", filepath.Base(identity.Device))); err != nil {
		return storage.Failed("mount_device_unavailable")
	}
	if _, err := command(ctx, nil, "/usr/bin/udevadm", "settle", "--timeout=10"); err != nil {
		return storage.Failed("mount_device_unavailable")
	}
	byUUID := "/dev/disk/by-uuid/" + job.ID
	var stat unix.Stat_t
	if err := unix.Stat(byUUID, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != identity.MajorMinor || checkDescriptor(file, identity) != nil {
		return storage.Failed("mount_device_unavailable")
	}
	unit := "srv-satronix-volumes-" + strings.ReplaceAll(job.ID, "-", "") + ".mount"
	content := fmt.Sprintf("[Unit]\nDescription=SatronixOS managed Btrfs volume\n\n[Mount]\nWhat=%s\nWhere=%s\nType=btrfs\nOptions=defaults,nosuid,nodev,nofail\nTimeoutSec=15s\n\n[Install]\nWantedBy=multi-user.target\n", byUUID, job.MountPoint)
	if err := installUnit(unit, content); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "/usr/bin/systemctl", "daemon-reload"); err != nil {
		return storage.Failed("mount_configuration_failed")
	}
	if _, err := command(ctx, nil, "/usr/bin/systemctl", "enable", "--now", unit); err != nil {
		return storage.Failed("mount_failed")
	}
	// systemd may report the unit active before its mount has propagated into
	// this service's mount namespace or findmnt can resolve the new UUID.
	verifyCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		mounted, err := exactMount(verifyCtx, job)
		if err == nil && mounted {
			return nil
		}
		select {
		case <-verifyCtx.Done():
			return storage.Failed("mount_verification_failed")
		case <-ticker.C:
		}
	}
}

// OpenVerifiedDisk pins a freshly observed disk identity for another restricted
// storage operation. The caller is responsible for locking and closing it.
func OpenVerifiedDisk(identity storage.DiskIdentity) (*os.File, error) { return openDisk(identity) }

func (LinuxBackend) WipeDisk(ctx context.Context, req storage.WipeDiskRequest) error {
	inventory, err := storage.Read(ctx)
	if err != nil {
		return storage.Failed("storage_unavailable")
	}
	if _, err := storage.ValidateWipeTarget(inventory, req); err != nil {
		return err
	}
	file, err := openDisk(req.Disk)
	if err != nil {
		return err
	}
	defer file.Close()
	holders, err := os.ReadDir(filepath.Join("/sys/class/block", filepath.Base(req.Disk.Device), "holders"))
	if err != nil || len(holders) != 0 {
		return storage.Failed("disk_in_use")
	}
	if _, err := command(ctx, file, "/usr/sbin/wipefs", "--all", "--force", "/proc/self/fd/3"); err != nil {
		return storage.Failed("format_failed")
	}
	_, _ = command(ctx, file, "/usr/sbin/blockdev", "--rereadpt", "/proc/self/fd/3")
	_, _ = command(ctx, nil, "/usr/bin/udevadm", "settle", "--timeout=10")
	return nil
}

func (LinuxBackend) ScrubVolume(ctx context.Context, mountPoint string, start bool) (storage.VolumeScrubResult, error) {
	if !storage.ValidManagedVolumeMount(mountPoint) {
		return storage.VolumeScrubResult{}, storage.Failed("invalid_request")
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(mountPoint, &fs); err != nil || fs.Type != unix.BTRFS_SUPER_MAGIC {
		return storage.VolumeScrubResult{}, storage.Failed("mount_device_unavailable")
	}
	args := []string{"scrub", "status", mountPoint}
	if start {
		args = []string{"scrub", "start", "-Bd", mountPoint}
	}
	out, err := command(ctx, nil, "/usr/bin/btrfs", args...)
	text := strings.TrimSpace(string(out))
	status := "finished"
	summary := text
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Status:") {
			status = strings.TrimSpace(strings.TrimPrefix(trimmed, "Status:"))
		}
		if strings.HasPrefix(trimmed, "Error summary:") {
			summary = strings.TrimSpace(strings.TrimPrefix(trimmed, "Error summary:"))
		}
	}
	if summary == "" {
		summary = "no errors found"
	}
	if err != nil && !start && text == "" {
		return storage.VolumeScrubResult{
			MountPoint: mountPoint,
			Status:     "none",
			Summary:    "no scrub history",
			CheckedAt:  time.Now().UTC(),
		}, nil
	}
	if err != nil && start {
		return storage.VolumeScrubResult{
			MountPoint: mountPoint,
			Status:     "failed",
			Summary:    summary,
			Output:     text,
			CheckedAt:  time.Now().UTC(),
		}, storage.Failed("storage_unavailable")
	}
	return storage.VolumeScrubResult{
		MountPoint: mountPoint,
		Status:     status,
		Summary:    summary,
		Output:     text,
		CheckedAt:  time.Now().UTC(),
	}, nil
}
