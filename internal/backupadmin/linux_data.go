//go:build linux

package backupadmin

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

const volumeRoot = "/srv/satronix/volumes"
const workDirectory = ".satronix-backup-work"

var backupPath = regexp.MustCompile(`^/srv/satronix/volumes/[0-9a-f]{32}/\.satronix-backup-work/snap-[0-9a-f]{32}/shares/[0-9a-f]{32}$`)

func compact(id string) string { return strings.ReplaceAll(id, "-", "") }
func validSnapshotPath(path, id string) bool {
	if !storage.ValidJobID(id) || !backupPath.MatchString(path) {
		return false
	}
	return strings.HasSuffix(path, "/snap-"+compact(id)+"/shares/"+compact(id))
}
func volumePath(id string) string { return filepath.Join(volumeRoot, compact(id)) }
func sharePath(volume, share string) string {
	return filepath.Join(volumePath(volume), "shares", compact(share))
}
func (b LinuxBackend) source(ctx context.Context, job Job) (Share, error) {
	if !storage.ValidJobID(job.ShareID) || !storage.ValidJobID(job.VolumeID) {
		return Share{}, storage.Failed("backup_not_found")
	}
	for _, share := range b.Shares(ctx) {
		if share.ID == job.ShareID && share.VolumeID == job.VolumeID {
			return share, nil
		}
	}
	return Share{}, storage.Failed("backup_not_found")
}
func openRelative(root int, relative string, flags int) (int, error) {
	fd, err := unix.Openat2(root, relative, &unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return -1, storage.Failed("backup_unsafe_path")
	}
	return fd, nil
}
func openVolume(ctx context.Context, id string) (int, error) {
	if !storage.ValidJobID(id) || !exactMount(ctx, volumePath(id), id, "btrfs") {
		return -1, storage.Failed("backup_source_unavailable")
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, volumePath(id), &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS})
	if err != nil {
		return -1, storage.Failed("backup_unsafe_path")
	}
	var fs unix.Statfs_t
	if unix.Fstatfs(fd, &fs) != nil || fs.Type != unix.BTRFS_SUPER_MAGIC {
		unix.Close(fd)
		return -1, storage.Failed("backup_source_unavailable")
	}
	return fd, nil
}
func openShare(ctx context.Context, volume, share string) (int, error) {
	mount, err := openVolume(ctx, volume)
	if err != nil {
		return -1, err
	}
	defer unix.Close(mount)
	if !storage.ValidJobID(share) {
		return -1, storage.Failed("invalid_request")
	}
	fd, err := openRelative(mount, "shares/"+compact(share), unix.O_PATH|unix.O_DIRECTORY)
	if err != nil {
		return -1, err
	}
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Uid != 0 {
		unix.Close(fd)
		return -1, storage.Failed("backup_unsafe_path")
	}
	return fd, nil
}
func workPath(ctx context.Context, volume string) (string, error) {
	fd, err := openVolume(ctx, volume)
	if err != nil {
		return "", err
	}
	defer unix.Close(fd)
	if err = privateDirectory(volumePath(volume)); err != nil {
		return "", err
	}
	work := filepath.Join(volumePath(volume), workDirectory)
	if err = secureDir(work); err != nil {
		return "", err
	}
	return work, nil
}
func snapshotDir(volume, share string) string {
	return filepath.Join(volumePath(volume), workDirectory, "snap-"+compact(share))
}
func restoreDir(volume, id string) string {
	return filepath.Join(volumePath(volume), workDirectory, "restore-"+compact(id))
}
func nestedMounts(source string) bool {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && strings.HasPrefix(fields[4], source+"/") {
			return true
		}
	}
	return false
}
func (b LinuxBackend) Backup(ctx context.Context, repo Repository, job Job, key string, update func(string, float64, uint64, uint64)) (Result, error) {
	if _, err := b.source(ctx, job); err != nil {
		return Result{}, err
	}
	sourceFD, err := openShare(ctx, job.VolumeID, job.ShareID)
	if err != nil {
		return Result{}, err
	}
	defer unix.Close(sourceFD)
	result, err := b.withRepository(ctx, repo, key, func(root string) error {
		update("snapshotting", 0, 0, 0)
		if _, err := b.source(ctx, job); err != nil {
			return err
		}
		source := sharePath(job.VolumeID, job.ShareID)
		if nestedMounts(source) {
			return storage.Failed("backup_nested_mount")
		}
		nested, err := command(ctx, nil, "/usr/bin/btrfs", "subvolume", "list", "-o", source)
		if err != nil || len(strings.TrimSpace(string(nested))) > 0 {
			return storage.Failed("backup_nested_subvolume")
		}
		if _, err = workPath(ctx, job.VolumeID); err != nil {
			return err
		}
		snap := snapshotDir(job.VolumeID, job.ShareID)
		if _, err = os.Lstat(snap); !isMissing(err) {
			if err != nil {
				return storage.Failed("backup_scratch_exists")
			}
			b.cleanupSnapshot(job)
			if _, err = os.Lstat(snap); !isMissing(err) {
				return storage.Failed("backup_scratch_exists")
			}
		}
		if _, err = command(ctx, nil, "/usr/bin/btrfs", "subvolume", "snapshot", "-r", volumePath(job.VolumeID), snap); err != nil {
			return storage.Failed("backup_snapshot_failed")
		}
		defer b.cleanupSnapshot(job)
		path := filepath.Join(snap, "shares", compact(job.ShareID))
		if !validSnapshotPath(path, job.ShareID) {
			return storage.Failed("backup_unsafe_path")
		}
		snapFD, err := unix.Openat2(unix.AT_FDCWD, snap, &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
		if err != nil {
			return storage.Failed("backup_unsafe_path")
		}
		defer unix.Close(snapFD)
		shareFD, err := openRelative(snapFD, "shares/"+compact(job.ShareID), unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			return err
		}
		unix.Close(shareFD)
		update("backing-up", 0, 0, 0)
		id, err := resticRun(ctx, root, key, "backing-up", update, "backup", "--one-file-system", "--host", "satronix", "--tag", "satronix-share:"+job.ShareID, "--tag", nameTag(job.ShareName), "--", path)
		if err != nil {
			return err
		}
		if !ValidSnapshotID(id) {
			return storage.Failed("backup_engine_failed")
		}
		// Only a successfully completed backup is eligible for restoration.
		_, err = resticOutput(ctx, root, key, "tag", "--add", "satronix-complete", id)
		return err
	})
	return Result{Repository: result}, err
}
func (b LinuxBackend) Restore(ctx context.Context, repo Repository, job Job, snapshot Snapshot, key string, update func(string, float64, uint64, uint64)) (Result, error) {
	if !ValidSnapshotID(snapshot.ID) || !validSnapshotPath(snapshot.Path, snapshot.ShareID) || !storage.ValidVolumeName(job.Destination) {
		return Result{}, storage.Failed("backup_invalid_repository")
	}
	if _, err := b.source(ctx, job); err != nil {
		return Result{}, err
	}
	destination, err := openShare(ctx, job.VolumeID, job.ShareID)
	if err != nil {
		return Result{}, err
	}
	defer unix.Close(destination)
	var stat unix.Stat_t
	if err = unix.Fstatat(destination, job.Destination, &stat, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		return Result{}, storage.Failed("backup_destination_exists")
	} else if err != unix.ENOENT {
		return Result{}, storage.Failed("backup_unsafe_path")
	}
	if _, err = workPath(ctx, job.VolumeID); err != nil {
		return Result{}, err
	}
	stage := restoreDir(job.VolumeID, job.ID)
	if err = os.Mkdir(stage, 0700); err != nil {
		return Result{}, storage.Failed("backup_scratch_exists")
	}
	defer b.cleanupRestore(job)
	result, err := b.withRepository(ctx, repo, key, func(root string) error {
		update("restoring", 0, 0, 0)
		if _, err := resticRun(ctx, root, key, "restoring", update, "restore", snapshot.ID, "--target", stage, "--verify"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	err = func() error {
		update("publishing", 1, 0, 0)
		if _, err := b.source(ctx, job); err != nil {
			return err
		}
		current, err := openShare(ctx, job.VolumeID, job.ShareID)
		if err != nil {
			return err
		}
		defer unix.Close(current)
		var old, currentStat unix.Stat_t
		if unix.Fstat(destination, &old) != nil || unix.Fstat(current, &currentStat) != nil || old.Ino != currentStat.Ino || old.Dev != currentStat.Dev {
			return storage.Failed("backup_destination_changed")
		}
		stageFD, err := unix.Openat2(unix.AT_FDCWD, stage, &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
		if err != nil {
			return storage.Failed("backup_unsafe_path")
		}
		defer unix.Close(stageFD)
		relative := strings.TrimPrefix(snapshot.Path, "/")
		parent, err := openRelative(stageFD, filepath.Dir(relative), unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			return err
		}
		defer unix.Close(parent)
		name := filepath.Base(relative)
		fd, err := openRelative(parent, name, unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			return err
		}
		unix.Close(fd)
		if err = unix.Renameat2(parent, name, current, job.Destination, unix.RENAME_NOREPLACE); err == unix.EEXIST {
			return storage.Failed("backup_destination_exists")
		} else if err != nil {
			return storage.Failed("backup_restore_failed")
		}
		return nil
	}()
	return Result{Repository: result}, err
}
func (b LinuxBackend) cleanupSnapshot(job Job) {
	if !storage.ValidJobID(job.ShareID) || !storage.ValidJobID(job.VolumeID) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := workPath(ctx, job.VolumeID); err != nil {
		return
	}
	snapshot := snapshotDir(job.VolumeID, job.ShareID)
	if err := privateDirectory(snapshot); err == nil {
		_, _ = command(ctx, nil, "/usr/bin/btrfs", "subvolume", "delete", snapshot)
	}
}
func (b LinuxBackend) cleanupRestore(job Job) {
	if !storage.ValidJobID(job.ID) || !storage.ValidJobID(job.VolumeID) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := workPath(ctx, job.VolumeID); err != nil {
		return
	}
	stage := restoreDir(job.VolumeID, job.ID)
	if err := privateDirectory(stage); err == nil {
		_ = os.RemoveAll(stage)
	}
}
func (b LinuxBackend) Cleanup(_ context.Context, job Job) {
	switch job.Action {
	case "backup":
		b.cleanupSnapshot(job)
	case "restore":
		b.cleanupRestore(job)
	}
}
