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
		"deploy/satronix-boot-check.sh",
		"deploy/satronix-profile-boot-check.sh",
		"deploy/iso/satronix-installer.sh",
		"deploy/iso/build-iso.sh",
	} {
		full := filepath.Join(root, rel)
		out, err := exec.Command("sh", "-n", full).CombinedOutput()
		if err != nil {
			t.Fatalf("shell syntax error in %s: %v\n%s", rel, err, string(out))
		}
	}

	bootChk, err := os.ReadFile(filepath.Join(root, "deploy", "satronix-boot-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/proc/meminfo", "/api/health", "satronix-agent.service", "satronix-api.service", "smartctl", "/proc/mdstat", "satronix_firewall", "부팅 성공", "웹 브라우저"} {
		if !strings.Contains(string(bootChk), want) {
			t.Fatalf("boot check script missing %q", want)
		}
	}

	motd, err := os.ReadFile(filepath.Join(root, "deploy", "satronix-motd.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(motd), "--art") || !strings.Contains(string(motd), "print_satronix_art") {
		t.Fatalf("motd script missing --art support")
	}

	profileChk, err := os.ReadFile(filepath.Join(root, "deploy", "satronix-profile-boot-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profileChk), "10-satronix --art") {
		t.Fatalf("profile boot check missing 10-satronix --art banner")
	}

	control, err := os.ReadFile(filepath.Join(root, "deploy", "deb", "control.in"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"systemd-timesyncd", "tzdata"} {
		if !strings.Contains(string(control), want) {
			t.Fatalf("control.in missing dependency %q", want)
		}
	}

	buildISO, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "build-iso.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(buildISO), "systemd-timesyncd") {
		t.Fatalf("build-iso.sh missing systemd-timesyncd package")
	}

	tuiPath := filepath.Join(root, "deploy", "iso", "satronix-installer-tui.py")
	if out, err := exec.Command("python3", "-m", "py_compile", tuiPath).CombinedOutput(); err != nil {
		t.Fatalf("python syntax error in %s: %v\n%s", tuiPath, err, string(out))
	}
}

func TestGRUBAssetsAndInstallerSafety(t *testing.T) {
	root := repoRoot(t)
	for _, img := range []string{"grub-background.png", "boot-splash.png"} {
		pngPath := filepath.Join(root, "deploy", "iso", "assets", img)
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
			t.Fatalf("%s PNG must be >=640x480 8-bit non-interlaced, got %dx%d depth=%d interlace=%d", img, width, height, bitDepth, interlace)
		}
	}

	plymouthCfg, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "plymouth", "satronix.plymouth"))
	if err != nil || !strings.Contains(string(plymouthCfg), "ModuleName=script") {
		t.Fatalf("invalid plymouth theme config: %v", err)
	}
	plymouthScript, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "plymouth", "satronix.script"))
	if err != nil || !strings.Contains(string(plymouthScript), "boot-splash.png") {
		t.Fatalf("invalid plymouth script: %v", err)
	}

	grubCfg, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "grub", "grub.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"background_image /boot/grub/grub-background.png", "satronix.autoinstall=1", "SatronixOS Developer @VERSION@ 설치", "quiet splash"} {
		if !strings.Contains(string(grubCfg), want) {
			t.Fatalf("grub.cfg missing %q", want)
		}
	}

	bootChk, err := os.ReadFile(filepath.Join(root, "deploy", "satronix-boot-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/proc/meminfo", "/api/health", "satronix-agent.service", "satronix-api.service", "smartctl", "/proc/mdstat", "satronix_firewall", "부팅 성공", "웹 브라우저"} {
		if !strings.Contains(string(bootChk), want) {
			t.Fatalf("boot check script missing %q", want)
		}
	}

	motd, err := os.ReadFile(filepath.Join(root, "deploy", "satronix-motd.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(motd), "--art") || !strings.Contains(string(motd), "print_satronix_art") {
		t.Fatalf("motd script missing --art support")
	}

	profileChk, err := os.ReadFile(filepath.Join(root, "deploy", "satronix-profile-boot-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profileChk), "10-satronix --art") {
		t.Fatalf("profile boot check missing 10-satronix --art banner")
	}

	control, err := os.ReadFile(filepath.Join(root, "deploy", "deb", "control.in"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"systemd-timesyncd", "tzdata"} {
		if !strings.Contains(string(control), want) {
			t.Fatalf("control.in missing dependency %q", want)
		}
	}

	buildISO, err := os.ReadFile(filepath.Join(root, "deploy", "iso", "build-iso.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(buildISO), "systemd-timesyncd") {
		t.Fatalf("build-iso.sh missing systemd-timesyncd package")
	}

	tuiPath := filepath.Join(root, "deploy", "iso", "satronix-installer-tui.py")
	tuiBytes, err := os.ReadFile(tuiPath)
	if err != nil {
		t.Fatal(err)
	}
	tui := string(tuiBytes)
	for _, want := range []string{`x86_64`, `arm64-efi`, `live_disk`, `confirm_erase_modal`, `10-satronix-dhcp.yaml`, `name: "en*"`, `name: "eth*"`, `autologin.conf`, `grub-background.png`, `--removable`, `plymouth-set-default-theme`, `satronix-agent.service`, `satronix-api.service`} {
		if !strings.Contains(tui, want) {
			t.Fatalf("TUI installer missing guard/feature %q", want)
		}
	}

	pyTest := `
import importlib.util, sys
spec = importlib.util.spec_from_file_location("tui", r"` + tuiPath + `")
mod = importlib.util.module_from_spec(spec)
sys.modules["tui"] = mod
spec.loader.exec_module(mod)
assert mod.partition_path("/dev/vda", 1) == "/dev/vda1"
assert mod.partition_path("/dev/nvme0n1", 2) == "/dev/nvme0n1p2"
assert mod.grub_efi_target("x86_64") == "x86_64-efi"
assert mod.grub_efi_target("aarch64") == "arm64-efi"
assert mod.valid_hostname("satronix") and not mod.valid_hostname("../bad")
assert mod.disp_width("한글ab") == 6
assert mod.disp_width(mod.pad_disp("테스트", 10)) == 10
disks = mod.parse_lsblk_disks('{"blockdevices":[{"name":"sda","type":"disk","size":480000000,"ro":false},{"name":"vda","type":"disk","size":34359738368,"ro":false,"tran":"virtio","model":"DiskA","children":[{"name":"vda1"}]},{"name":"loop0","type":"loop","size":100000}]}', live_disk="/dev/sda")
assert len(disks) == 1 and disks[0].device == "/dev/vda" and disks[0].partitions == 1
`
	if out, err := exec.Command("python3", "-c", pyTest).CombinedOutput(); err != nil {
		t.Fatalf("TUI helper logic test failed: %v\n%s", err, string(out))
	}
}
