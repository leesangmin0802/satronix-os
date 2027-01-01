package webserveradmin

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type LinuxBackend struct {
	Shares   func(context.Context) []ShareRoot
	IPs      func(context.Context) []string
	Reserved func(context.Context) map[int]bool
}

func dpkgInstalledVersion(ctx context.Context, pkg string) (bool, string) {
	out, err := exec.CommandContext(ctx, "dpkg-query", "-W", "-f=${Status}\t${Version}", pkg).Output()
	if err != nil {
		return false, ""
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "\t", 2)
	if len(parts) == 0 || !strings.Contains(parts[0], "install ok installed") {
		return false, ""
	}
	ver := ""
	if len(parts) == 2 {
		ver = strings.TrimSpace(parts[1])
	}
	return true, ver
}

func unitActive(ctx context.Context, unit string) bool {
	if unit == "" {
		return false
	}
	return exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", unit).Run() == nil
}

func (b LinuxBackend) InspectEngines(ctx context.Context) []EngineStatus {
	out := make([]EngineStatus, 0, len(AllEngines))
	for _, id := range AllEngines {
		label, pkg, unit, ok := EngineMeta(id)
		if !ok {
			continue
		}
		installed, ver := dpkgInstalledVersion(ctx, pkg)
		active := false
		if installed {
			active = unitActive(ctx, unit)
		}
		out = append(out, EngineStatus{
			ID:          id,
			Label:       label,
			PackageName: pkg,
			Unit:        unit,
			Installed:   installed,
			Active:      active,
			Version:     ver,
		})
	}
	return out
}

func (b LinuxBackend) InspectPHP(ctx context.Context) PHPStatus {
	// Discover phpX.Y-fpm unit files on Debian.
	var candidates []string
	for _, pattern := range []string{
		"/lib/systemd/system/php*-fpm.service",
		"/usr/lib/systemd/system/php*-fpm.service",
	} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			base := filepath.Base(m)
			if !strings.Contains(strings.Join(candidates, ","), base) {
				candidates = append(candidates, base)
			}
		}
	}
	sort.Strings(candidates)

	if len(candidates) == 0 {
		installed, ver := dpkgInstalledVersion(ctx, "php-fpm")
		if !installed {
			return PHPStatus{}
		}
		return PHPStatus{Installed: true, Version: ver}
	}

	unit := candidates[len(candidates)-1] // Highest version, e.g. php8.4-fpm.service
	pkgName := strings.TrimSuffix(unit, ".service")
	installed, ver := dpkgInstalledVersion(ctx, pkgName)
	if !installed {
		// Unit residue after package removal without purge.
		return PHPStatus{}
	}
	shortVer := strings.TrimSuffix(strings.TrimPrefix(pkgName, "php"), "-fpm")
	sock := "/run/php/php" + shortVer + "-fpm.sock"
	if _, err := os.Stat(sock); err != nil {
		if socks, _ := filepath.Glob("/run/php/php*-fpm.sock"); len(socks) > 0 {
			sort.Strings(socks)
			sock = socks[len(socks)-1]
		}
	}
	if ver == "" {
		ver = shortVer
	}
	return PHPStatus{
		Installed:  true,
		Active:     unitActive(ctx, unit),
		Version:    ver,
		Unit:       unit,
		SocketPath: sock,
	}
}

func (b LinuxBackend) ShareRoots(ctx context.Context) []ShareRoot {
	if b.Shares == nil {
		return nil
	}
	return b.Shares(ctx)
}

func (b LinuxBackend) HostIPs(ctx context.Context) []string {
	if b.IPs == nil {
		return nil
	}
	return b.IPs(ctx)
}

func (b LinuxBackend) ReservedPorts(ctx context.Context) map[int]bool {
	if b.Reserved == nil {
		return nil
	}
	return b.Reserved(ctx)
}

func atomicWriteFile(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".satronix-web-*.tmp")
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
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func removeSymlinkIfPresent(path string) {
	info, err := os.Lstat(path)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(path)
	}
}

func ensureWebUsersInShareGroup(ctx context.Context) {
	if _, err := user.LookupGroup("satronix-files"); err != nil {
		return
	}
	for _, acct := range []string{"www-data", "caddy"} {
		if _, err := user.Lookup(acct); err == nil {
			_ = exec.CommandContext(ctx, "usermod", "-aG", "satronix-files", acct).Run()
		}
	}
}

func (b LinuxBackend) PrepareDocumentRoot(ctx context.Context, docRoot string) error {
	if err := os.MkdirAll(docRoot, 0755); err != nil {
		// Fallback via systemd-run in case /var/www is outside agent mount namespace prior to daemon-reload.
		unit := "satronix-webdir-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", "--wait", "--collect", "--quiet", "--unit="+unit, "/bin/mkdir", "-p", "-m", "0755", docRoot)
		if runErr := cmd.Run(); runErr != nil {
			return storage.Failed("invalid_document_root")
		}
	}
	if strings.HasPrefix(docRoot, "/srv/satronix/volumes/") {
		ensureWebUsersInShareGroup(ctx)
	}
	return nil
}

func (b LinuxBackend) WriteSampleIndex(ctx context.Context, docRoot, filename, content string, overwrite bool) (string, error) {
	target := filepath.Join(docRoot, filename)
	if !overwrite {
		if _, err := os.Lstat(target); err == nil {
			return "", storage.Failed("sample_index_exists")
		}
	}
	if err := atomicWriteFile(target, content); err != nil {
		// Fallback via systemd-run if inside /var/www before unit reload.
		unit := "satronix-webidx-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", "--wait", "--pipe", "--collect", "--quiet", "--unit="+unit, "/usr/bin/tee", target)
		cmd.Stdin = strings.NewReader(content)
		if runErr := cmd.Run(); runErr != nil {
			return "", storage.Failed("invalid_document_root")
		}
		_ = exec.CommandContext(ctx, "/usr/bin/systemd-run", "--wait", "--collect", "--quiet", "/bin/chmod", "0644", target).Run()
	}
	return target, nil
}

func (b LinuxBackend) ApplyEngineConfig(ctx context.Context, cfg Config, engines []EngineStatus, php PHPStatus) error {
	// 1. Stop any other installed web engines so ports never collide.
	for _, e := range engines {
		if e.Installed && e.ID != cfg.Engine && e.Active {
			_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", e.Unit).Run()
		}
	}

	// 2. Ensure PHP-FPM is running first if any enabled site uses PHP.
	needPHP := false
	for _, s := range cfg.Sites {
		if s.Enabled && s.Mode == ModeStatic && s.PHPEnabled {
			needPHP = true
			break
		}
	}
	if needPHP && php.Installed && php.Unit != "" {
		_ = exec.CommandContext(ctx, "systemctl", "enable", "--now", php.Unit).Run()
		// Refresh socket path after start.
		php = b.InspectPHP(ctx)
	}

	_, _, unit, _ := EngineMeta(cfg.Engine)

	// 3. Write native config & validate syntax.
	switch cfg.Engine {
	case EngineNginx:
		removeSymlinkIfPresent("/etc/nginx/sites-enabled/default")
		if err := atomicWriteFile("/etc/nginx/conf.d/satronix-webserver.conf", RenderNginx(cfg, php.SocketPath)); err != nil {
			return storage.Failed("webserver_config_invalid")
		}
		if out, err := exec.CommandContext(ctx, "nginx", "-t").CombinedOutput(); err != nil && len(out) >= 0 {
			return storage.Failed("webserver_config_invalid")
		}

	case EngineApache:
		removeSymlinkIfPresent("/etc/apache2/sites-enabled/000-default.conf")
		removeSymlinkIfPresent("/etc/apache2/sites-enabled/default-ssl.conf")
		_ = exec.CommandContext(ctx, "a2enmod", "headers", "rewrite", "proxy", "proxy_http", "proxy_wstunnel", "proxy_fcgi", "setenvif", "deflate").Run()
		if err := atomicWriteFile("/etc/apache2/ports.conf", RenderApachePorts(cfg)); err != nil {
			return storage.Failed("webserver_config_invalid")
		}
		availPath := "/etc/apache2/sites-available/satronix-webserver.conf"
		enabledPath := "/etc/apache2/sites-enabled/satronix-webserver.conf"
		if err := atomicWriteFile(availPath, RenderApacheSites(cfg, php.SocketPath)); err != nil {
			return storage.Failed("webserver_config_invalid")
		}
		_ = os.Remove(enabledPath)
		if cfg.Enabled && len(cfg.ActivePorts()) > 0 {
			if err := os.Symlink(availPath, enabledPath); err != nil {
				return storage.Failed("webserver_config_invalid")
			}
		}
		if err := exec.CommandContext(ctx, "apache2ctl", "-t").Run(); err != nil {
			return storage.Failed("webserver_config_invalid")
		}

	case EngineCaddy:
		if err := atomicWriteFile("/etc/caddy/Caddyfile", RenderCaddy(cfg, php.SocketPath)); err != nil {
			return storage.Failed("webserver_config_invalid")
		}
		if caddyBin, lookErr := exec.LookPath("caddy"); lookErr == nil {
			if err := exec.CommandContext(ctx, caddyBin, "validate", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile").Run(); err != nil {
				return storage.Failed("webserver_config_invalid")
			}
		}

	case EngineLighttpd:
		if err := atomicWriteFile("/etc/lighttpd/lighttpd.conf", RenderLighttpd(cfg, php.SocketPath)); err != nil {
			return storage.Failed("webserver_config_invalid")
		}
		if err := exec.CommandContext(ctx, "lighttpd", "-tt", "-f", "/etc/lighttpd/lighttpd.conf").Run(); err != nil {
			return storage.Failed("webserver_config_invalid")
		}
	}

	// 4. Enable/reload or disable the target systemd service.
	shouldRun := cfg.Enabled && len(cfg.ActivePorts()) > 0
	if !shouldRun {
		_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", unit).Run()
		return nil
	}

	_ = exec.CommandContext(ctx, "systemctl", "reset-failed", unit).Run()
	_ = exec.CommandContext(ctx, "systemctl", "enable", unit).Run()
	if err := exec.CommandContext(ctx, "systemctl", "restart", unit).Run(); err != nil {
		return storage.Failed("webserver_service_failed")
	}
	if !unitActive(ctx, unit) {
		return storage.Failed("webserver_service_failed")
	}
	return nil
}

func (b LinuxBackend) ControlEngineService(ctx context.Context, engine string, php PHPStatus, needPHP bool, action string) error {
	_, _, unit, ok := EngineMeta(engine)
	if !ok {
		return storage.Failed("invalid_web_engine")
	}
	if (action == "start" || action == "restart") && needPHP && php.Installed && php.Unit != "" {
		_ = exec.CommandContext(ctx, "systemctl", "enable", "--now", php.Unit).Run()
	}
	switch action {
	case "start":
		_ = exec.CommandContext(ctx, "systemctl", "reset-failed", unit).Run()
		if err := exec.CommandContext(ctx, "systemctl", "enable", "--now", unit).Run(); err != nil {
			return storage.Failed("webserver_service_failed")
		}
	case "stop":
		if err := exec.CommandContext(ctx, "systemctl", "disable", "--now", unit).Run(); err != nil {
			return storage.Failed("webserver_service_failed")
		}
	case "restart":
		_ = exec.CommandContext(ctx, "systemctl", "reset-failed", unit).Run()
		if err := exec.CommandContext(ctx, "systemctl", "restart", unit).Run(); err != nil {
			return storage.Failed("webserver_service_failed")
		}
	case "reload":
		if err := exec.CommandContext(ctx, "systemctl", "reload-or-restart", unit).Run(); err != nil {
			return storage.Failed("webserver_service_failed")
		}
	}
	return nil
}

func (b LinuxBackend) ReadEngineLogs(ctx context.Context, engine string, phpUnit string) string {
	_, _, unit, ok := EngineMeta(engine)
	if !ok {
		return ""
	}
	args := []string{"--no-pager", "-n", "120", "-u", unit}
	if phpUnit != "" {
		args = append(args, "-u", phpUnit)
	}
	out, err := exec.CommandContext(ctx, "journalctl", args...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out))
	}
	return strings.TrimSpace(string(out))
}
