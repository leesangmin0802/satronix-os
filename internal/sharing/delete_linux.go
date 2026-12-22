//go:build linux

package sharing

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

func (backend LinuxBackend) DeleteDirectory(ctx context.Context, share Share) error {
	if !share.Archived || !share.Deleting || !storage.ValidJobID(share.ID) || !storage.ValidJobID(share.VolumeID) {
		return storage.Failed("invalid_share")
	}
	var volume string
	for _, item := range backend.Volumes(ctx) {
		if item.ID == share.VolumeID {
			volume = item.Path
			break
		}
	}
	if volume == "" {
		return storage.Failed("share_volume_unavailable")
	}
	mount, err := unix.Openat2(unix.AT_FDCWD, volume, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return storage.Failed("share_path_unsafe")
	}
	defer unix.Close(mount)
	parent, err := unix.Openat2(mount, "shares", &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return storage.Failed("share_path_unsafe")
	}
	defer unix.Close(parent)
	name := strings.ReplaceAll(share.ID, "-", "")
	if err = removeDirectory(ctx, parent, name); err != nil {
		return storage.Failed("share_delete_failed")
	}
	return nil
}
func removeDirectory(ctx context.Context, parent int, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd, err := unix.Openat2(parent, name, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	directory := os.NewFile(uintptr(fd), name)
	defer directory.Close()
	for {
		entries, err := directory.ReadDir(128)
		for _, entry := range entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if entry.IsDir() {
				if err := removeDirectory(ctx, fd, entry.Name()); err != nil {
					return err
				}
			} else if err := unix.Unlinkat(fd, entry.Name(), 0); err != nil && !errors.Is(err, unix.ENOENT) {
				return err
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	return unix.Unlinkat(parent, name, unix.AT_REMOVEDIR)
}
