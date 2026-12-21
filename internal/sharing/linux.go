//go:build linux

package sharing

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

const (
	configDir   = "/etc/satronix/samba"
	basePath    = configDir + "/smb.conf"
	sharesPath  = configDir + "/shares.conf"
	serviceName = "satronix-smb.service"
	fileGroup   = "satronix-files"
)

type LinuxBackend struct{ Jobs func() []storage.Job }

func run(ctx context.Context, program string, args ...string) error {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("sharing: %s failed: %v: %s", program, err, output)
	}
	return err
}
func safeDirectory(path string) error {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != 0 || stat.Mode&0022 != 0 {
		return storage.Failed("share_path_unsafe")
	}
	return nil
}
func safeFile(path string) ([]byte, error) {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Mode&0022 != 0 {
		return nil, storage.Failed("sharing_config_changed")
	}
	return os.ReadFile(path)
}
func atomicFile(path, content string, create bool) error {
	dir := filepath.Dir(path)
	if err := safeDirectory(dir); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".sharing-")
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
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if create {
		err = os.Link(file.Name(), path)
	} else {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
func ensureFile(path, content string) error {
	data, err := safeFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return atomicFile(path, content, true)
	}
	if err != nil || string(data) != content {
		return storage.Failed("sharing_config_changed")
	}
	return nil
}
func (backend LinuxBackend) Initialize(ctx context.Context, state State) error {
	if err := ensureFile(basePath, BaseConfig); err != nil {
		return err
	}
	if err := ensureFile(sharesPath, Render(state)); err != nil {
		return err
	}
	return checkSambaConfig(ctx)
}
func configurationDifference(path, expected string) string {
	actual, err := safeFile(path)
	if err != nil {
		return path
	}
	if string(actual) == expected {
		return ""
	}
	oldLines, newLines := strings.Split(expected, "\n"), strings.Split(string(actual), "\n")
	line := 0
	for line < min(len(oldLines), len(newLines)) && oldLines[line] == newLines[line] {
		line++
	}
	oldHash, newHash := sha256.Sum256([]byte(expected)), sha256.Sum256(actual)
	return fmt.Sprintf("%s · line %d · SHA256 %x → %x", path, line+1, oldHash[:6], newHash[:6])
}
func (LinuxBackend) CheckConfig(state State) string {
	if issue := configurationDifference(basePath, BaseConfig); issue != "" {
		return issue
	}
	return configurationDifference(sharesPath, Render(state))
}
func checkSambaConfig(ctx context.Context) error {
	if err := run(ctx, "/usr/bin/testparm", "-s", basePath); err != nil {
		return storage.Failed("smb_config_invalid")
	}
	return nil
}
func testCandidate(ctx context.Context, next State) error {
	shares, err := os.CreateTemp(configDir, ".candidate-shares-")
	if err != nil {
		return err
	}
	defer os.Remove(shares.Name())
	_, err = shares.WriteString(Render(next))
	closeErr := shares.Close()
	if err != nil || closeErr != nil {
		return storage.Failed("smb_config_invalid")
	}
	base, err := os.CreateTemp(configDir, ".candidate-base-")
	if err != nil {
		return err
	}
	defer os.Remove(base.Name())
	_, err = base.WriteString(strings.Replace(BaseConfig, sharesPath, shares.Name(), 1))
	closeErr = base.Close()
	if err != nil || closeErr != nil {
		return storage.Failed("smb_config_invalid")
	}
	if err := run(ctx, "/usr/bin/testparm", "-s", base.Name()); err != nil {
		return storage.Failed("smb_config_invalid")
	}
	return nil
}
func (LinuxBackend) Active(ctx context.Context) bool {
	return exec.CommandContext(ctx, "/usr/bin/systemctl", "is-active", "--quiet", serviceName).Run() == nil
}
func systemctl(ctx context.Context, args ...string) error {
	if err := run(ctx, "/usr/bin/systemctl", append(args, serviceName)...); err != nil {
		return storage.Failed("smb_service_failed")
	}
	return nil
}

func (backend LinuxBackend) Apply(ctx context.Context, old, next State) error {
	base, err := safeFile(basePath)
	if err != nil || string(base) != BaseConfig {
		return storage.Failed("sharing_config_changed")
	}
	current, err := safeFile(sharesPath)
	if err != nil || string(current) != Render(old) && string(current) != Render(next) {
		return storage.Failed("sharing_config_changed")
	}
	if err := testCandidate(ctx, next); err != nil {
		return err
	}
	// Close existing SMB sessions before changing grants, password state or publication.
	if old.Enabled || next.Enabled || backend.Active(ctx) {
		if err := systemctl(ctx, "stop"); err != nil {
			return err
		}
	}
	for _, account := range next.Users {
		previous := userIndex(old, account.Name)
		if previous >= 0 && old.Users[previous].Enabled == account.Enabled && old.Users[previous].Deleted == account.Deleted {
			continue
		}
		if err := accountStatus(ctx, account.Name, account.Enabled && !account.Deleted); err != nil {
			return err
		}
	}
	for _, account := range old.Users {
		if userIndex(next, account.Name) < 0 {
			if err := accountStatus(ctx, account.Name, false); err != nil {
				return err
			}
		}
	}
	if string(current) != Render(next) {
		checked, err := safeFile(sharesPath)
		if err != nil || string(checked) != string(current) {
			return storage.Failed("sharing_config_changed")
		}
		if err := atomicFile(sharesPath, Render(next), false); err != nil {
			return err
		}
	}
	if err := checkSambaConfig(ctx); err != nil {
		return err
	}
	if next.Enabled {
		for _, policy := range [][2]string{{"bad lockout attempt", "5"}, {"reset count minutes", "1"}, {"lockout duration", "1"}} {
			if err := run(ctx, "/usr/bin/pdbedit", "--configfile="+basePath, "-P", policy[0], "-C", policy[1]); err != nil {
				return storage.Failed("smb_account_failed")
			}
		}
		// An inactive, unloaded unit has no failed state to reset. Starting it
		// remains the authoritative service readiness check.
		_ = exec.CommandContext(ctx, "/usr/bin/systemctl", "reset-failed", serviceName).Run()
		if err := systemctl(ctx, "enable", "--now"); err != nil {
			return err
		}
		if !backend.Active(ctx) {
			return storage.Failed("smb_service_failed")
		}
		return nil
	}
	return systemctl(ctx, "disable", "--now")
}

func managedAccount(name string) bool {
	if !ValidAccount(name) {
		return false
	}
	group, err := user.LookupGroup(fileGroup)
	if err != nil {
		return false
	}
	account, err := user.Lookup(name)
	if err != nil || account.Gid != group.Gid || account.HomeDir != "/nonexistent" || account.Uid == "0" {
		return false
	}
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 7 && fields[0] == name {
			return fields[4] == "SatronixOS SMB account" && fields[6] == "/usr/sbin/nologin"
		}
	}
	return false
}
func setPassword(ctx context.Context, name, password string, create bool) error {
	if !managedAccount(name) || !ValidPassword(password) {
		return storage.Failed("invalid_user")
	}
	args := []string{"-c", basePath, "-s"}
	if create {
		args = append(args, "-a")
	}
	args = append(args, name)
	cmd := exec.CommandContext(ctx, "/usr/bin/smbpasswd", args...)
	cmd.Stdin = strings.NewReader(password + "\n" + password + "\n")
	// Do not log command input or the credential tool's output.
	if err := cmd.Run(); err != nil {
		return storage.Failed("smb_password_failed")
	}
	return nil
}
func accountStatus(ctx context.Context, name string, enabled bool) error {
	if !managedAccount(name) {
		return storage.Failed("account_changed")
	}
	option := "-d"
	if enabled {
		option = "-e"
	}
	if err := run(ctx, "/usr/bin/smbpasswd", "-c", basePath, option, name); err != nil {
		return storage.Failed("smb_account_failed")
	}
	return nil
}
func (LinuxBackend) CreateUser(ctx context.Context, name, password string) error {
	if !ValidAccount(name) || !ValidPassword(password) {
		return storage.Failed("invalid_user")
	}
	if _, err := user.Lookup(name); err == nil {
		return storage.Failed("name_exists")
	} else {
		var missing user.UnknownUserError
		if !errors.As(err, &missing) {
			return storage.Failed("account_unavailable")
		}
	}
	if err := run(ctx, "/usr/sbin/useradd", "--no-create-home", "--no-user-group", "--no-log-init", "--gid", fileGroup, "--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", "--comment", "SatronixOS SMB account", "--password", "!", name); err != nil {
		return storage.Failed("smb_account_failed")
	}
	if err := setPassword(ctx, name, password, true); err != nil {
		if managedAccount(name) {
			_ = run(context.Background(), "/usr/sbin/userdel", name)
		}
		return err
	}
	return accountStatus(ctx, name, false)
}
func (LinuxBackend) Password(ctx context.Context, name, password string, enabled bool) error {
	if err := setPassword(ctx, name, password, false); err != nil {
		return err
	}
	return accountStatus(ctx, name, enabled)
}

func mounted(ctx context.Context, id, path string) bool {
	if !storage.ValidJobID(id) || path != "/srv/satronix/volumes/"+strings.ReplaceAll(id, "-", "") {
		return false
	}
	result, err := exec.CommandContext(ctx, "/usr/bin/findmnt", "--noheadings", "--raw", "--mountpoint", path, "--output", "UUID,FSTYPE").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(strings.TrimSpace(string(result)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != id || fields[1] != "btrfs" {
			return false
		}
	}
	return true
}
func (backend LinuxBackend) Volumes(ctx context.Context) []Volume {
	if backend.Jobs == nil {
		return nil
	}
	result := []Volume{}
	for _, job := range backend.Jobs() {
		if job.State == storage.Complete && mounted(ctx, job.ID, job.ExpectedMountPoint()) {
			result = append(result, Volume{ID: job.ID, Name: job.Request.Name, Path: job.ExpectedMountPoint()})
		}
	}
	return result
}
func (backend LinuxBackend) CreateDirectory(ctx context.Context, share Share) error {
	if !storage.ValidJobID(share.ID) || !storage.ValidJobID(share.VolumeID) {
		return storage.Failed("invalid_share")
	}
	volumePath := "/srv/satronix/volumes/" + strings.ReplaceAll(share.VolumeID, "-", "")
	found := false
	for _, volume := range backend.Volumes(ctx) {
		if volume.ID == share.VolumeID {
			found = true
			break
		}
	}
	if !found {
		return storage.Failed("share_volume_unavailable")
	}
	for _, parent := range []string{"/srv", "/srv/satronix", "/srv/satronix/volumes", volumePath} {
		if err := safeDirectory(parent); err != nil {
			return err
		}
	}
	parent := filepath.Join(volumePath, "shares")
	if err := os.Mkdir(parent, 0755); err == nil {
		if err := os.Chmod(parent, 0755); err != nil {
			return err
		}
	} else if !os.IsExist(err) {
		return err
	}
	if err := safeDirectory(parent); err != nil {
		return err
	}
	if !mounted(ctx, share.VolumeID, volumePath) {
		return storage.Failed("share_volume_unavailable")
	}
	group, err := user.LookupGroup(fileGroup)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(group.Gid)
	if err != nil {
		return err
	}
	path := share.Path()
	if err := os.Mkdir(path, 0700); err != nil {
		return storage.Failed("share_path_unsafe")
	}
	if err := os.Chown(path, 0, gid); err != nil {
		return err
	}
	if err := os.Chmod(path, os.ModeSetgid|0770); err != nil {
		return err
	}
	recycle := filepath.Join(path, ".recycle")
	if err := os.Mkdir(recycle, 0700); err != nil {
		return err
	}
	if err := os.Chown(recycle, 0, gid); err != nil {
		return err
	}
	return os.Chmod(recycle, os.ModeSticky|0770)
}
