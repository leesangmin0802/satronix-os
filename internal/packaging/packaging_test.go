package packaging

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestDebControlAndMaintainerScripts(t *testing.T) {
	root := repoRoot(t)
	ctrlBytes, err := os.ReadFile(filepath.Join(root, "deploy", "deb", "control.in"))
	if err != nil {
		t.Fatal(err)
	}
	ctrl := string(ctrlBytes)
	for _, required := range []string{
		"Package: satronix-os",
		"Architecture: @ARCH@",
		"Depends:",
		"btrfs-progs",
		"mdadm",
		"smartmontools",
		"nftables",
		"avahi-daemon",
		"Recommends: docker.io, docker-cli, docker-compose",
	} {
		if !strings.Contains(ctrl, required) {
			t.Fatalf("missing control directive %q", required)
		}
	}
	// Docker must remain recommended/optional so it is installed via the web catalog.
	for _, line := range strings.Split(ctrl, "\n") {
		if strings.HasPrefix(line, "Depends:") && strings.Contains(line, "docker") {
			t.Fatalf("docker must not be in mandatory Depends: %s", line)
		}
	}

	for _, rel := range []string{
		"deploy/deb/postinst",
		"deploy/deb/prerm",
		"deploy/deb/postrm",
		"deploy/deb/build-deb.sh",
		"deploy/apt/build-repo.sh",
		"deploy/iso/satronix-installer.sh",
		"deploy/iso/build-iso.sh",
	} {
		full := filepath.Join(root, rel)
		out, err := exec.Command("sh", "-n", full).CombinedOutput()
		if err != nil {
			t.Fatalf("shell syntax error in %s: %v\n%s", rel, err, string(out))
		}
	}
}

func TestGRUBAssetsAndInstallerSafety(t *testing.T) {
	root := repoRoot(t)
	pngPath := filepath.Join(root, "deploy", "iso", "assets", "grub-background.png")
	data, err := os.ReadFile(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 29 || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) || string(data[12:16]) != "IHDR" {
		t.Fatalf("invalid PNG header in %s", pngPath)
	}
	width := binary.BigEndian.Uint32(data[16:20])
	height := binary.BigEndian.Uint32(data[20:24])
	bitDepth := data[24]
	interlace := data[28]
	if width < 640 || height < 480 || bitDepth != 8 || interlace != 0 {
		t.Fatalf("GRUB PNG must be >=640x480 8-bit non-interlaced, got %dx%d depth=%d interlace=%d", width, height, bitDepth, interlace)
	}

	grubCfg, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "grub", "grub.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"background_image /boot/grub/grub-background.png", "satronix.autoinstall=1", "SatronixOS Developer @VERSION@ Installer"} {
		if !strings.Contains(string(grubCfg), want) {
			t.Fatalf("grub.cfg missing %q", want)
		}
	}

	installerBytes, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "satronix-installer.sh"))
	if err != nil {
		t.Fatal(err)
	}
	installer := string(installerBytes)
	for _, want := range []string{`x86_64) GRUB_TARGET="x86_64-efi"`, `aarch64) GRUB_TARGET="arm64-efi"`, `LIVE_DISK`, `CONFIRM_DISK`, `CONFIRM_YES`, `grub-background.png`, `satronix-agent.service satronix-api.service`} {
		if !strings.Contains(installer, want) {
			t.Fatalf("installer missing guard/feature %q", want)
		}
	}
}
