//go:build linux

package firewalladmin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	nftBinary       = "/usr/sbin/nft"
	systemctlBinary = "/usr/bin/systemctl"
	firewallUnit    = "satronix-firewall.service"
)

type LinuxBackend struct {
	Services func(context.Context) ObservedServices
}

func (LinuxBackend) PackageInstalled() bool {
	info, err := os.Stat(nftBinary)
	return err == nil && info.Mode().IsRegular()
}

func (LinuxBackend) TableActive(ctx context.Context) bool {
	return runCommand(ctx, 5*time.Second, nftBinary, "list", "table", "inet", TableName) == nil
}

func (b LinuxBackend) ObserveServices(ctx context.Context) ObservedServices {
	if b.Services != nil {
		return b.Services(ctx)
	}
	return ObservedServices{WebUI: true, SSHListening: SSHServiceActive(ctx)}
}

func SSHServiceActive(ctx context.Context) bool {
	if runCommand(ctx, 4*time.Second, systemctlBinary, "is-active", "--quiet", "ssh.service") == nil {
		return true
	}
	return runCommand(ctx, 4*time.Second, systemctlBinary, "is-active", "--quiet", "sshd.service") == nil
}

func (LinuxBackend) ReadFile(path string) ([]byte, bool, error) {
	return ReadRegularFile(path)
}

func (LinuxBackend) ValidateNFT(ctx context.Context, content string) error {
	dir := filepath.Dir(ManagedNFTPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return storage.Failed("firewall_apply_failed")
	}
	tmp, err := os.CreateTemp(dir, ".candidate-*.nft")
	if err != nil {
		return storage.Failed("firewall_apply_failed")
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return storage.Failed("firewall_apply_failed")
	}
	if err := tmp.Close(); err != nil {
		return storage.Failed("firewall_apply_failed")
	}
	if err := runCommand(ctx, 10*time.Second, nftBinary, "-c", "-f", tmpName); err != nil {
		return storage.Failed("firewall_config_invalid")
	}
	return nil
}

func (LinuxBackend) ApplyNFT(ctx context.Context, content string, enabled bool) error {
	if err := writeManagedFile(ManagedNFTPath, content, 0600); err != nil {
		return storage.Failed("firewall_apply_failed")
	}
	if err := runCommand(ctx, 10*time.Second, nftBinary, "-f", ManagedNFTPath); err != nil {
		return storage.Failed("firewall_apply_failed")
	}
	if runCommand(ctx, 4*time.Second, systemctlBinary, "cat", firewallUnit) == nil {
		if enabled {
			_ = runCommand(ctx, 8*time.Second, systemctlBinary, "enable", firewallUnit)
		} else {
			_ = runCommand(ctx, 8*time.Second, systemctlBinary, "disable", firewallUnit)
		}
	}
	return nil
}

func writeManagedFile(path, content string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return fmt.Errorf("unsafe target: %s", path)
	}
	tmp, err := os.CreateTemp(dir, ".satronix-nft-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func runCommand(ctx context.Context, timeout time.Duration, bin string, args ...string) error {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, bin, args...)
	cmd.Env = []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
	}
	return cmd.Run()
}
