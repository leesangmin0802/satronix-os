package securityadmin

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type LinuxBackend struct{}

func (LinuxBackend) ToolInstalled(ctx context.Context, pkg string) bool {
	if err := exec.CommandContext(ctx, "dpkg-query", "-W", "-f=${Status}", pkg).Run(); err == nil {
		return true
	}
	_, err := exec.LookPath(pkg)
	return err == nil
}

func (LinuxBackend) ReadFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("unsafe path: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, true, err
	}
	return data, true, nil
}

func (LinuxBackend) FileExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular()
}

func (LinuxBackend) WriteUpdatesConf(content string) error {
	dir := filepath.Dir(ManagedUpdatesConfPath)
	info, err := os.Lstat(dir)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("unsafe apt conf directory: %s", dir)
	}
	tmp, err := os.CreateTemp(dir, ".60-satronix-*.tmp")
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
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, ManagedUpdatesConfPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func runSystemdTransient(ctx context.Context, tag, program string, args ...string) error {
	resolved := resolveBinary(program)
	// PID 1 runs apt/unattended-upgrade/lynis outside satronix-agent's ProtectSystem=strict namespace.
	unit := "satronix-sec-" + tag + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	cmdArgs := []string{
		"--wait",
		"--pipe",
		"--collect",
		"--quiet",
		"--unit=" + unit,
		"--setenv=DEBIAN_FRONTEND=noninteractive",
		"--setenv=LC_ALL=C",
		"--setenv=LANG=C",
		resolved,
	}
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", cmdArgs...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func resolveBinary(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, candidate := range []string{"/usr/sbin/" + name, "/usr/bin/" + name} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return name
}

func (b LinuxBackend) RunLynis(ctx context.Context) (string, error) {
	err := runSystemdTransient(ctx, "lynis", "lynis", "audit", "system", "--quick", "--quiet", "--no-colors")
	data, exists, readErr := b.ReadFile(LynisReportPath)
	if readErr == nil && exists && len(strings.TrimSpace(string(data))) > 0 {
		return string(data), nil
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("lynis report missing")
}

func (LinuxBackend) RunDebsecan(ctx context.Context, suite string) (detail string, onlyFixed string, err error) {
	if suite == "" {
		suite = "trixie"
	}
	detailCmd := exec.CommandContext(ctx, "debsecan", "--suite", suite, "--format", "detail")
	detailCmd.Env = nonInteractiveEnv()
	detailBytes, err := detailCmd.Output()
	if err != nil {
		return "", "", err
	}
	fixedCmd := exec.CommandContext(ctx, "debsecan", "--suite", suite, "--only-fixed", "--format", "simple")
	fixedCmd.Env = nonInteractiveEnv()
	fixedBytes, err := fixedCmd.Output()
	if err != nil {
		return "", "", err
	}
	return string(detailBytes), string(fixedBytes), nil
}

func (LinuxBackend) RunAPTUpdate(ctx context.Context) error {
	return runSystemdTransient(ctx, "apt-update", "apt-get", "update")
}

func (LinuxBackend) SimulateUpgrade(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "apt-get", "-s", "-o", "APT::Get::Show-Versions=true", "dist-upgrade")
	cmd.Env = nonInteractiveEnv()
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (LinuxBackend) ApplySecurityUpdates(ctx context.Context) error {
	return runSystemdTransient(ctx, "unattended", "unattended-upgrade", "-v")
}

func (LinuxBackend) ScheduleReboot(delay time.Duration) {
	go func() {
		time.Sleep(delay)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "systemctl", "reboot").Run()
	}()
}

func nonInteractiveEnv() []string {
	return append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "LC_ALL=C", "LANG=C")
}
