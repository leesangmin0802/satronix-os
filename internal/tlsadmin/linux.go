//go:build linux

package tlsadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type LinuxBackend struct {
	HostIPs func(context.Context) []string
}

func (LinuxBackend) ReadFile(path string) ([]byte, bool, error) {
	return ReadRegularFile(path)
}

func (b LinuxBackend) LocalSANs(ctx context.Context) ([]string, []string) {
	dns := []string{"satronix.local"}
	if host, err := os.Hostname(); err == nil && host != "" && host != "satronix.local" {
		dns = append(dns, host, host+".local")
	}
	ips := []string{}
	if b.HostIPs != nil {
		ips = b.HostIPs(ctx)
	}
	return dns, ips
}

func (LinuxBackend) WriteCertificate(certPEM, keyPEM string) error {
	if err := ensureTLSDir(); err != nil {
		return storage.Failed("tls_write_failed")
	}
	if err := writeAtomic(ManagedCertPath, []byte(certPEM), 0644, false); err != nil {
		return storage.Failed("tls_write_failed")
	}
	if err := writeAtomic(ManagedKeyPath, []byte(keyPEM), 0640, true); err != nil {
		return storage.Failed("tls_write_failed")
	}
	return nil
}

func (LinuxBackend) WriteAPIConfig(cfg APIConfig) error {
	if err := ensureTLSDir(); err != nil {
		return storage.Failed("tls_write_failed")
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return storage.Failed("tls_write_failed")
	}
	data = append(data, '\n')
	if err := writeAtomic(ManagedConfigPath, data, 0644, false); err != nil {
		return storage.Failed("tls_write_failed")
	}
	return nil
}

func (LinuxBackend) IssueACME(
	ctx context.Context,
	stateDir string,
	domains []string,
	email string,
	directoryURL string,
	setChallenge func(token, response string),
	clearChallenges func(),
) (string, string, error) {
	return issueACMECertificate(ctx, stateDir, domains, email, directoryURL, http.DefaultClient, setChallenge, clearChallenges)
}

func ensureTLSDir() error {
	parentInfo, err := os.Lstat("/etc/satronix")
	if os.IsNotExist(err) {
		if err := os.MkdirAll("/etc/satronix", 0750); err != nil {
			return err
		}
	} else if err != nil || parentInfo.Mode()&os.ModeSymlink != 0 || !parentInfo.IsDir() {
		return fmt.Errorf("unsafe TLS parent directory: /etc/satronix")
	}
	info, err := os.Lstat(ManagedTLSDir)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(ManagedTLSDir, 0750); err != nil {
			return err
		}
	} else if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("unsafe TLS directory: %s", ManagedTLSDir)
	}
	if gid, ok := apiGroupID(); ok {
		_ = os.Chown("/etc/satronix", 0, gid)
		_ = os.Chmod("/etc/satronix", 0750)
		_ = os.Chown(ManagedTLSDir, 0, gid)
		_ = os.Chmod(ManagedTLSDir, 0750)
	}
	return nil
}

func apiGroupID() (int, bool) {
	grp, err := user.LookupGroup("satronix-api")
	if err != nil {
		return 0, false
	}
	gid, err := strconv.Atoi(grp.Gid)
	if err != nil {
		return 0, false
	}
	return gid, true
}

func writeAtomic(path string, data []byte, mode os.FileMode, groupReadable bool) error {
	dir := filepath.Dir(path)
	info, err := os.Lstat(path)
	if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return fmt.Errorf("unsafe target: %s", path)
	}
	tmp, err := os.CreateTemp(dir, ".satronix-tls-")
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
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if groupReadable {
		if gid, ok := apiGroupID(); ok {
			if err := tmp.Chown(0, gid); err != nil {
				_ = tmp.Close()
				return err
			}
		}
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
