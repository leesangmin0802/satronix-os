//go:build linux

package filemanager

import (
	"errors"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

func fileError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, unix.ENOENT):
		return storage.Failed("file_not_found")
	case errors.Is(err, unix.EEXIST):
		return storage.Failed("file_exists")
	case errors.Is(err, unix.ENOTEMPTY):
		return storage.Failed("file_not_empty")
	case errors.Is(err, unix.ENOSPC), errors.Is(err, unix.EDQUOT):
		return storage.Failed("file_storage_full")
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV), errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.EPERM), errors.Is(err, unix.EACCES), errors.Is(err, unix.EINVAL):
		return storage.Failed("file_unsafe")
	default:
		return storage.Failed("file_operation_failed")
	}
}

func openUnder(root int, relative string, flags int) (int, error) {
	if !ValidPath(relative) {
		return -1, storage.Failed("file_invalid_path")
	}
	if relative == "" {
		relative = "."
	}
	fd, err := unix.Openat2(root, relative, &unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS | unix.RESOLVE_NO_XDEV})
	return fd, fileError(err)
}

func openShare(share sharing.Share, volume sharing.Volume) (int, int, error) {
	if !storage.ValidJobID(share.ID) || !storage.ValidJobID(volume.ID) || share.VolumeID != volume.ID || share.Archived || volume.Path != "/srv/satronix/volumes/"+strings.ReplaceAll(volume.ID, "-", "") {
		return -1, 0, storage.Failed("file_share_unavailable")
	}
	mount, err := unix.Openat2(unix.AT_FDCWD, volume.Path, &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS})
	if err != nil {
		return -1, 0, storage.Failed("file_share_unavailable")
	}
	defer unix.Close(mount)
	var fs unix.Statfs_t
	if unix.Fstatfs(mount, &fs) != nil || fs.Type != unix.BTRFS_SUPER_MAGIC {
		return -1, 0, storage.Failed("file_share_unavailable")
	}
	root, err := openUnder(mount, "shares/"+strings.ReplaceAll(share.ID, "-", ""), unix.O_PATH|unix.O_DIRECTORY)
	if err != nil {
		return -1, 0, err
	}
	var stat unix.Stat_t
	if unix.Fstat(root, &stat) != nil || stat.Uid != 0 {
		unix.Close(root)
		return -1, 0, storage.Failed("file_unsafe")
	}
	return root, int(stat.Gid), nil
}

func entryKind(stat unix.Stat_t) string {
	switch stat.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		return "directory"
	case unix.S_IFREG:
		if stat.Nlink == 1 {
			return "file"
		}
	}
	return "blocked"
}
func (a *access) list(relative string, offset int) (Listing, error) {
	result := Listing{Entries: []Entry{}, Offset: offset}
	if !allowedPath(a.Context, relative) {
		return result, storage.Failed("file_unsafe")
	}
	if offset < 0 || offset > 10_000_000 {
		return result, storage.Failed("invalid_request")
	}
	fd, err := openUnder(a.root, relative, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return result, err
	}
	directory := os.NewFile(uintptr(fd), "directory")
	defer directory.Close()
	for remaining := offset; remaining > 0; {
		if a.Err() != nil {
			return result, storage.Failed("file_disabled")
		}
		entries, err := directory.ReadDir(min(remaining, PageSize))
		remaining -= len(entries)
		if err == io.EOF {
			return result, nil
		}
		if err != nil {
			return result, fileError(err)
		}
	}
	entries, err := directory.ReadDir(PageSize + 1)
	if err != nil && err != io.EOF {
		return result, fileError(err)
	}
	result.More = len(entries) > PageSize
	for _, entry := range entries[:min(len(entries), PageSize)] {
		if relative == "" && entry.Name() == ".recycle" && !allowedPath(a.Context, ".recycle") {
			continue
		}
		var stat unix.Stat_t
		if err := unix.Fstatat(fd, entry.Name(), &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			continue
		}
		kind := entryKind(stat)
		if !ValidName(entry.Name()) {
			kind = "blocked"
		}
		result.Entries = append(result.Entries, Entry{Name: entry.Name(), Kind: kind, Size: stat.Size, Modified: time.Unix(stat.Mtim.Sec, stat.Mtim.Nsec).UTC()})
	}
	return result, nil
}

func (a *access) parent(relative string) (int, string, error) {
	if relative == "" || !ValidPath(relative) {
		return -1, "", storage.Failed("file_invalid_path")
	}
	dir, name := path.Split(relative)
	fd, err := openUnder(a.root, strings.TrimSuffix(dir, "/"), unix.O_PATH|unix.O_DIRECTORY)
	return fd, name, err
}

// Open O_PATH first to avoid opening devices or blocking on FIFOs. Reopening
// the verified descriptor through procfs also prevents a name replacement race.
func (a *access) readFile(relative string) (*os.File, error) {
	if relative == "" || !allowedPath(a.Context, relative) {
		return nil, storage.Failed("file_invalid_path")
	}
	fd, err := openUnder(a.root, relative, unix.O_PATH)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || entryKind(stat) != "file" {
		return nil, storage.Failed("file_unsafe")
	}
	read, err := unix.Open("/proc/self/fd/"+strconv.Itoa(fd), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fileError(err)
	}
	return os.NewFile(uintptr(read), path.Base(relative)), nil
}

func (a *access) mkdir(parent int, name string) error {
	if err := unix.Mkdirat(parent, name, 0770); err != nil {
		return fileError(err)
	}
	// Open relative to the parent without following a substituted symlink.
	fd, err := openUnder(parent, name, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := unix.Fchown(fd, 0, a.gid); err != nil {
		return fileError(err)
	}
	return fileError(unix.Fchmod(fd, unix.S_ISGID|0770))
}
func (a *access) perform(action Action) error {
	parent, name, err := a.parent(action.Path)
	if err != nil {
		return err
	}
	defer unix.Close(parent)
	if action.Action == "mkdir" {
		return a.mkdir(parent, name)
	}
	// Reject symlinks, hard-linked files, devices and nested mounts at source.
	source, err := openUnder(parent, name, unix.O_PATH)
	if err != nil {
		return err
	}
	defer unix.Close(source)
	var stat unix.Stat_t
	if unix.Fstat(source, &stat) != nil || entryKind(stat) == "blocked" {
		return storage.Failed("file_unsafe")
	}
	if action.Action == "move" {
		to, newName, err := a.parent(action.Destination)
		if err != nil {
			return err
		}
		defer unix.Close(to)
		return fileError(unix.Renameat2(parent, name, to, newName, unix.RENAME_NOREPLACE))
	}
	if a.share.Recycle && !strings.HasPrefix(action.Path, ".recycle/") {
		trash, err := openUnder(a.root, ".recycle", unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			return err
		}
		defer unix.Close(trash)
		id := "web-" + time.Now().UTC().Format("20060102T150405") + "-" + uuid.NewString()
		if err := unix.Mkdirat(trash, id, 0700); err != nil {
			return fileError(err)
		}
		folder, err := openUnder(trash, id, unix.O_PATH|unix.O_DIRECTORY)
		if err != nil {
			return err
		}
		defer unix.Close(folder)
		if err := unix.Renameat2(parent, name, folder, name, unix.RENAME_NOREPLACE); err != nil {
			_ = unix.Unlinkat(trash, id, unix.AT_REMOVEDIR)
			return fileError(err)
		}
		return nil
	}
	flags := 0
	if entryKind(stat) == "directory" {
		flags = unix.AT_REMOVEDIR
	}
	return fileError(unix.Unlinkat(parent, name, flags))
}

// Anonymous temporary files prevent partial uploads from appearing in the
// share, even if the connection or agent terminates before publication.
func (m *Manager) upload(a *access, relative string, source io.Reader, size int64) error {
	if !a.write && a.generation != nil {
		return storage.Failed("file_read_only")
	}
	if !allowedPath(a.Context, relative) || relative == ".recycle" || size < 0 {
		return storage.Failed("invalid_request")
	}
	if a.quotaMB > 0 {
		if QuotaExceeded(0, size, a.quotaMB) {
			return storage.Failed("file_quota_exceeded")
		}
		used := walkUsage(a.root, "", new(200_000))
		if QuotaExceeded(used, size, a.quotaMB) {
			return storage.Failed("file_quota_exceeded")
		}
	}
	parent, name, err := a.parent(relative)
	if err != nil {
		return err
	}
	defer unix.Close(parent)
	var existing unix.Stat_t
	if err := unix.Fstatat(parent, name, &existing, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		return storage.Failed("file_exists")
	} else if err != unix.ENOENT {
		return fileError(err)
	}
	fd, err := unix.Openat(parent, ".", unix.O_TMPFILE|unix.O_RDWR|unix.O_CLOEXEC, 0600)
	if err != nil {
		return fileError(err)
	}
	file := os.NewFile(uintptr(fd), "upload")
	defer file.Close()
	reader := &contextReader{ctx: a.Context, reader: newThrottledReader(a.Context, source, a.speedKBps)}
	if a.check != nil {
		reader.authorize = func() bool { return a.check(true) }
	}
	written, err := io.Copy(file, reader)
	if err != nil {
		return fileError(err)
	}
	if written != size {
		return storage.Failed("file_changed")
	}
	if err := unix.Fchown(fd, 0, a.gid); err != nil {
		return fileError(err)
	}
	if err := unix.Fchmod(fd, 0660); err != nil {
		return fileError(err)
	}
	if err := file.Sync(); err != nil {
		return fileError(err)
	}
	return m.commit(a, func() error {
		// Re-resolve the parent before publication; a concurrent rename or
		// removal of the upload's destination must not redirect the file.
		current, _, err := a.parent(relative)
		if err != nil {
			return err
		}
		defer unix.Close(current)
		var originalStat, currentStat unix.Stat_t
		if unix.Fstat(parent, &originalStat) != nil || unix.Fstat(current, &currentStat) != nil || originalStat.Ino != currentStat.Ino || originalStat.Dev != currentStat.Dev {
			return storage.Failed("file_changed")
		}
		return fileError(unix.Linkat(fd, "", current, name, unix.AT_EMPTY_PATH))
	})
}

func (a *access) moveTo(action Action, target *access) error {
	parent, name, err := a.parent(action.Path)
	if err != nil {
		return err
	}
	defer unix.Close(parent)
	source, err := openUnder(parent, name, unix.O_PATH)
	if err != nil {
		return err
	}
	defer unix.Close(source)
	var st unix.Stat_t
	if unix.Fstat(source, &st) != nil || entryKind(st) == "blocked" {
		return storage.Failed("file_unsafe")
	}
	dest, newName, err := target.parent(action.Destination)
	if err != nil {
		return err
	}
	defer unix.Close(dest)
	return fileError(unix.Renameat2(parent, name, dest, newName, unix.RENAME_NOREPLACE))
}

func walkUsage(root int, rel string, budget *int) int64 {
	if *budget <= 0 {
		return 0
	}
	fd, err := openUnder(root, rel, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return 0
	}
	dir := os.NewFile(uintptr(fd), "quota-walk")
	defer dir.Close()
	var total int64
	for *budget > 0 {
		entries, err := dir.ReadDir(256)
		for _, entry := range entries {
			if *budget <= 0 {
				break
			}
			*budget--
			name := entry.Name()
			if name == "." || name == ".." || name == ".recycle" {
				continue
			}
			var st unix.Stat_t
			if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
				continue
			}
			switch entryKind(st) {
			case "file":
				total += st.Size
			case "directory":
				next := name
				if rel != "" {
					next = path.Join(rel, name)
				}
				total += walkUsage(root, next, budget)
			}
		}
		if err != nil {
			break
		}
	}
	return total
}
