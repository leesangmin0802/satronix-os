package systemadmin

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
)

func RenderSSHConfig(port int) string {
	if port <= 0 {
		port = DefaultSSHPort
	}
	return fmt.Sprintf("# Managed by SatronixOS. Do not edit manually.\nPort %d\n", port)
}

func RenderTimesyncdConfig(servers []string) string {
	var b strings.Builder
	b.WriteString("# Managed by SatronixOS. Do not edit manually.\n[Time]\n")
	if len(servers) > 0 {
		b.WriteString("NTP=" + strings.Join(servers, " ") + "\n")
	}
	return b.String()
}

func ConfigurationDifference(path string, expectedPresent bool, expected string, actualPresent bool, actual []byte) string {
	if !expectedPresent && !actualPresent {
		return ""
	}
	if expectedPresent != actualPresent {
		if actualPresent {
			sum := sha256.Sum256(actual)
			return fmt.Sprintf("%s · externally created · SHA256 %x", path, sum[:6])
		}
		return fmt.Sprintf("%s · missing on disk", path)
	}
	if string(actual) == expected {
		return ""
	}
	oldLines := strings.Split(expected, "\n")
	newLines := strings.Split(string(actual), "\n")
	line := 0
	for line < min(len(oldLines), len(newLines)) && oldLines[line] == newLines[line] {
		line++
	}
	oldHash := sha256.Sum256([]byte(expected))
	newHash := sha256.Sum256(actual)
	return fmt.Sprintf("%s · line %d · SHA256 %x → %x", path, line+1, oldHash[:6], newHash[:6])
}

func ReadRegularFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("unsafe managed file: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, true, err
	}
	return data, true, nil
}
