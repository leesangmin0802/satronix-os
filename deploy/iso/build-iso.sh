#!/bin/sh
# Build a Debian 13 (trixie) UEFI live/installer ISO with SatronixOS and custom GRUB theme.
set -eu

ARCH="${1:-}"
VERSION="${2:-0.2.0-dev}"
if [ -z "$ARCH" ]; then
    ARCH=$(go env GOARCH 2>/dev/null || dpkg --print-architecture)
fi
case "$ARCH" in
    amd64) KERNEL_PKG="linux-image-amd64"; GRUB_PKG="grub-efi-amd64"; GRUB_BIN_PKG="grub-efi-amd64-bin" ;;
    arm64) KERNEL_PKG="linux-image-arm64"; GRUB_PKG="grub-efi-arm64"; GRUB_BIN_PKG="grub-efi-arm64-bin" ;;
    *) echo "Unsupported ARCH: $ARCH" >&2; exit 1 ;;
esac

for req in lb xorriso mksquashfs; do
    if ! command -v "$req" >/dev/null 2>&1; then
        echo "Missing ISO build tool '$req'. Run on Debian 13 with: sudo apt-get install live-build xorriso squashfs-tools dosfstools mtools" >&2
        exit 1
    fi
done
if [ "$(id -u)" -ne 0 ]; then
    echo "live-build requires root privileges (run via sudo)." >&2
    exit 1
fi

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
DEB_FILE="$ROOT_DIR/build/satronix-os_${VERSION}_${ARCH}.deb"
if [ ! -f "$DEB_FILE" ]; then
    echo "Missing Debian package: $DEB_FILE. Run 'make deb ARCH=$ARCH' first." >&2
    exit 1
fi

WORK_DIR="${SATRONIX_ISO_WORK:-$ROOT_DIR/build/iso-work-${ARCH}}"
OUT_ISO="$ROOT_DIR/build/satronix-os-${VERSION}-${ARCH}.iso"
rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR"
cd "$WORK_DIR"

MIRROR="${SATRONIX_DEBIAN_MIRROR:-http://deb.debian.org/debian}"
SEC_MIRROR="${SATRONIX_DEBIAN_SECURITY_MIRROR:-http://security.debian.org/debian-security}"

lb config noauto \
    --distribution trixie \
    --architectures "$ARCH" \
    --archive-areas "main contrib non-free-firmware" \
    --mirror-bootstrap "$MIRROR" \
    --mirror-binary "$MIRROR" \
    --mirror-chroot-security "$SEC_MIRROR" \
    --mirror-binary-security "$SEC_MIRROR" \
    --binary-images iso-hybrid \
    --bootloaders grub-efi \
    --debian-installer none \
    --memtest none \
    --firmware-chroot false \
    --firmware-binary false \
    --apt-recommends false \
    --iso-application "SatronixOS Developer ${VERSION} (${ARCH})" \
    --iso-volume "SATRONIX_${ARCH}"

mkdir -p \
    config/packages.chroot \
    config/package-lists \
    config/includes.chroot/usr/local/sbin \
    config/includes.chroot/etc/systemd/system/multi-user.target.wants \
    config/includes.chroot/usr/share/satronix-os \
    config/includes.chroot/usr/share/plymouth/themes/satronix \
    config/includes.binary/boot/grub \
    config/includes.binary/opt/satronix-apt \
    config/hooks/live

cp "$DEB_FILE" config/packages.chroot/
cat > config/package-lists/satronix.list.chroot <<PKGS
$KERNEL_PKG
live-boot
live-config
live-config-systemd
systemd-sysv
systemd-timesyncd
tzdata
$GRUB_PKG
$GRUB_BIN_PKG
efibootmgr
squashfs-tools
gdisk
parted
dosfstools
e2fsprogs
btrfs-progs
python3
fbterm
fonts-dejavu-mono
fonts-unifont
plymouth
plymouth-themes
whiptail
PKGS

install -m 0755 "$ROOT_DIR/deploy/iso/satronix-installer.sh" config/includes.chroot/usr/local/sbin/satronix-installer
install -m 0755 "$ROOT_DIR/deploy/iso/satronix-installer-tui.py" config/includes.chroot/usr/local/sbin/satronix-installer-tui.py
install -m 0644 "$ROOT_DIR/deploy/iso/satronix-installer.service" config/includes.chroot/etc/systemd/system/satronix-installer.service
ln -sfn /etc/systemd/system/satronix-installer.service config/includes.chroot/etc/systemd/system/multi-user.target.wants/satronix-installer.service

if [ ! -f "$ROOT_DIR/deploy/iso/assets/grub-background.png" ]; then
    echo "Missing GRUB background image: $ROOT_DIR/deploy/iso/assets/grub-background.png" >&2
    exit 1
fi
if [ ! -f "$ROOT_DIR/deploy/iso/assets/boot-splash.png" ]; then
    echo "Missing boot splash image: $ROOT_DIR/deploy/iso/assets/boot-splash.png" >&2
    exit 1
fi
install -m 0644 "$ROOT_DIR/deploy/iso/assets/grub-background.png" config/includes.chroot/usr/share/satronix-os/grub-background.png
install -m 0644 "$ROOT_DIR/deploy/iso/assets/grub-background.png" config/includes.binary/boot/grub/grub-background.png
install -m 0644 "$ROOT_DIR/deploy/iso/assets/boot-splash.png" config/includes.chroot/usr/share/plymouth/themes/satronix/boot-splash.png
install -m 0644 "$ROOT_DIR/deploy/iso/plymouth/satronix.plymouth" config/includes.chroot/usr/share/plymouth/themes/satronix/satronix.plymouth
install -m 0644 "$ROOT_DIR/deploy/iso/plymouth/satronix.script" config/includes.chroot/usr/share/plymouth/themes/satronix/satronix.script
sed -e "s|@VERSION@|${VERSION}|g" "$ROOT_DIR/deploy/iso/grub/grub.cfg" > config/includes.binary/boot/grub/grub.cfg.in

cat > config/hooks/live/010-plymouth.hook.chroot <<'HOOK'
#!/bin/sh
set -eu
if command -v plymouth-set-default-theme >/dev/null 2>&1; then
    plymouth-set-default-theme -R satronix || true
fi
HOOK
chmod 0755 config/hooks/live/010-plymouth.hook.chroot

cat > config/hooks/live/010-satronix-grub.hook.binary <<'HOOK'
#!/bin/sh
set -eu
k=$(ls -1 live/vmlinuz* 2>/dev/null | head -n 1 || true)
i=$(ls -1 live/initrd.img* 2>/dev/null | head -n 1 || true)
if [ -n "$k" ] && [ -n "$i" ] && [ -f boot/grub/grub.cfg.in ]; then
    sed -e "s|@KERNEL@|/${k}|g" -e "s|@INITRD@|/${i}|g" boot/grub/grub.cfg.in > boot/grub/grub.cfg
    rm -f boot/grub/grub.cfg.in boot/grub/splash.png
fi
HOOK
chmod 0755 config/hooks/live/010-satronix-grub.hook.binary

"$ROOT_DIR/deploy/apt/build-repo.sh" "$ROOT_DIR/build" config/includes.binary/opt/satronix-apt

lb build

BUILT_ISO=$(ls -1 live-image-*.hybrid.iso live-image-*.iso 2>/dev/null | head -n 1 || true)
if [ -z "$BUILT_ISO" ] || [ ! -f "$BUILT_ISO" ]; then
    echo "live-build did not produce an ISO image." >&2
    exit 1
fi
mv "$BUILT_ISO" "$OUT_ISO"
echo "Built SatronixOS ISO: $OUT_ISO"
