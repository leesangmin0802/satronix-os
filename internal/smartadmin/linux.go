//go:build linux

package smartadmin

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type LinuxBackend struct {
	OpenDisk func(storage.DiskIdentity) (*os.File, error)
}

func (LinuxBackend) Inventory(ctx context.Context) (storage.Inventory, error) {
	return storage.Read(ctx)
}

func smartctl(ctx context.Context, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/smartctl", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if len(data) > 1<<20 {
		return nil, 0, storage.Failed("smart_read_failed")
	}
	if err == nil {
		return data, 0, nil
	}
	var status *exec.ExitError
	if errors.As(err, &status) && status.ExitCode() >= 0 {
		return data, status.ExitCode(), nil
	}
	return nil, 0, err
}

func verifiedDrive(ctx context.Context, identity storage.DiskIdentity) (storage.Drive, error) {
	inventory, err := storage.Read(ctx)
	if err != nil {
		return storage.Drive{}, storage.Failed("storage_unavailable")
	}
	return FindDisk(inventory, identity)
}

func (b LinuxBackend) Probe(ctx context.Context, drive storage.Drive, wake bool) Report {
	identity := drive.Identity()
	// Revalidate the device immediately before and after a query, since Linux
	// device names may be reused after a hot removal.
	if _, err := verifiedDrive(ctx, identity); err != nil {
		report := NewReport(identity, Unavailable)
		report.Reasons = append(report.Reasons, storage.ErrorCode(err))
		return report
	}
	args := []string{"-j", "-a"}
	if !wake && drive.Transport != "nvme" && !strings.HasPrefix(drive.Device, "/dev/nvme") {
		args = append(args, "-n", "standby,99")
	}
	args = append(args, drive.Device)
	data, exit, err := smartctl(ctx, args...)
	if err != nil {
		report := NewReport(identity, Unavailable)
		report.Reasons = append(report.Reasons, "smart_read_failed")
		return report
	}
	if _, err = verifiedDrive(ctx, identity); err != nil {
		report := NewReport(identity, Unavailable)
		report.Reasons = append(report.Reasons, "disk_changed")
		return report
	}
	return parseReport(identity, data, exit)
}

func (b LinuxBackend) Command(ctx context.Context, drive storage.Drive, action string) error {
	identity := drive.Identity()
	fresh, err := verifiedDrive(ctx, identity)
	if err != nil {
		return err
	}
	if fresh.ReadOnly {
		return storage.Failed("disk_read_only")
	}
	if b.OpenDisk == nil {
		return storage.Failed("smart_test_unavailable")
	}
	file, err := b.OpenDisk(identity)
	if err != nil {
		return err
	}
	defer file.Close()
	var args []string
	switch action {
	case "short", "long":
		args = []string{"-j", "-t", action}
	case "abort":
		args = []string{"-j", "-X"}
	default:
		return storage.Failed("invalid_request")
	}
	// smartctl discovers ATA, NVMe and SAT devices from the canonical path.
	// The verified block descriptor stays open while the command executes.
	if _, err = verifiedDrive(ctx, identity); err != nil {
		return err
	}
	_, exit, err := smartctl(ctx, append(args, drive.Device)...)
	if err != nil || exit&7 != 0 {
		return storage.Failed("smart_command_failed")
	}
	if _, err = verifiedDrive(ctx, identity); err != nil {
		return err
	}
	return nil
}
