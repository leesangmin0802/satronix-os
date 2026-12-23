#!/bin/sh
# SatronixOS interactive UEFI disk selector, formatter, and offline OS installer.
set -eu

SQUASHFS="/run/live/medium/live/filesystem.squashfs"
TARGET="/mnt/satronix-target"
GRUB_BG="/usr/share/satronix-os/grub-background.png"

if [ "$(id -u)" -ne 0 ]; then
    echo "satronix-installer must be run as root." >&2
    exit 1
fi

if [ ! -r "$SQUASHFS" ]; then
    echo "Live root filesystem image not found: $SQUASHFS" >&2
    exit 1
fi

if [ ! -d /sys/firmware/efi ]; then
    echo "UEFI firmware mode is required (legacy BIOS is unsupported)." >&2
    exit 1
fi

case "$(uname -m)" in
    x86_64) GRUB_TARGET="x86_64-efi" ;;
    aarch64) GRUB_TARGET="arm64-efi" ;;
    *) echo "Unsupported CPU architecture: $(uname -m)" >&2; exit 1 ;;
esac

find_live_disk() {
    src=$(findmnt -n -o SOURCE /run/live/medium 2>/dev/null || true)
    if [ -n "$src" ] && [ -b "$src" ]; then
        pk=$(lsblk -no PKNAME "$src" 2>/dev/null || true)
        if [ -n "$pk" ]; then
            echo "/dev/$pk"
            return
        fi
        echo "$src"
    fi
}

LIVE_DISK=$(find_live_disk)

list_disks() {
    LIVE_DISK="$LIVE_DISK" python3 - <<'PY'
import json, os, subprocess

live = os.environ.get("LIVE_DISK", "")
out = subprocess.check_output(["lsblk", "-J", "-b", "-d", "-o", "NAME,SIZE,MODEL,SERIAL,TRAN,TYPE,RO"])
data = json.loads(out)
disks = []
for d in data.get("blockdevices", []):
    if d.get("type") != "disk":
        continue
    name = d.get("name", "")
    if name.startswith(("loop", "ram", "zram", "sr")):
        continue
    dev = "/dev/" + name
    if dev == live:
        continue
    if str(d.get("ro", "0")) in ("1", "True", "true"):
        continue
    size_gb = int(d.get("size") or 0) / 1e9
    model = (d.get("model") or "Generic Disk").strip()
    tran = (d.get("tran") or "-").upper()
    serial = (d.get("serial") or "-").strip()
    disks.append((dev, f"{size_gb:.1f} GB", tran, model, serial))

if not disks:
    raise SystemExit(1)
for idx, (dev, sz, tran, model, serial) in enumerate(disks, 1):
    print(f"{idx}) {dev}  [{sz}]  {tran}  {model}  (S/N: {serial})")
PY
}

part_path() {
    disk="$1"
    num="$2"
    case "$disk" in
        *nvme*|*mmcblk*|*loop*) echo "${disk}p${num}" ;;
        *) echo "${disk}${num}" ;;
    esac
}

clear 2>/dev/null || true
cat <<'BANNER'
============================================================
 SatronixOS Developer Installer (Debian 13 · UEFI)
============================================================
BANNER
echo "Available target disks:"
if ! DISK_LINES=$(list_disks); then
    echo "No writable target disks found." >&2
    exit 1
fi
printf '%s\n\n' "$DISK_LINES"

printf 'Enter target disk path (e.g. /dev/sda or /dev/nvme0n1): '
read -r TARGET_DISK
if [ -z "$TARGET_DISK" ] || [ ! -b "$TARGET_DISK" ] || [ "$TARGET_DISK" = "$LIVE_DISK" ]; then
    echo "Invalid or protected target disk: $TARGET_DISK" >&2
    exit 1
fi

printf 'Root filesystem [ext4/btrfs] (default: ext4): '
read -r ROOT_FS
ROOT_FS="${ROOT_FS:-ext4}"
case "$ROOT_FS" in
    ext4|btrfs) ;;
    *) echo "Unsupported root filesystem: $ROOT_FS" >&2; exit 1 ;;
esac

printf 'System hostname (default: satronix): '
read -r HOSTNAME_IN
HOSTNAME_IN="${HOSTNAME_IN:-satronix}"
if ! printf '%s' "$HOSTNAME_IN" | grep -Eq '^[a-z0-9][a-z0-9-]{0,62}$'; then
    echo "Invalid hostname: $HOSTNAME_IN" >&2
    exit 1
fi

echo ""
echo "WARNING: ALL DATA ON $TARGET_DISK WILL BE PERMANENTLY ERASED!"
printf 'Type %s to confirm: ' "$TARGET_DISK"
read -r CONFIRM_DISK
if [ "$CONFIRM_DISK" != "$TARGET_DISK" ]; then
    echo "Confirmation mismatch; aborted." >&2
    exit 1
fi
printf 'Type YES to format and install SatronixOS: '
read -r CONFIRM_YES
if [ "$CONFIRM_YES" != "YES" ]; then
    echo "Installation cancelled." >&2
    exit 1
fi

echo "[1/6] Unmounting any existing partitions on $TARGET_DISK..."
for mp in $(lsblk -nr -o MOUNTPOINT "$TARGET_DISK" 2>/dev/null | awk 'NF' | sort -r); do
    umount -lf "$mp" || true
done

echo "[2/6] Partitioning $TARGET_DISK (GPT UEFI)..."
wipefs --all --force "$TARGET_DISK" >/dev/null 2>&1 || true
sgdisk --zap-all "$TARGET_DISK"
parted -s "$TARGET_DISK" mklabel gpt
parted -s "$TARGET_DISK" mkpart EFI fat32 1MiB 513MiB
parted -s "$TARGET_DISK" set 1 esp on
parted -s "$TARGET_DISK" mkpart ROOT "$ROOT_FS" 513MiB 100%
udevadm settle --timeout=10

EFI_PART=$(part_path "$TARGET_DISK" 1)
ROOT_PART=$(part_path "$TARGET_DISK" 2)
if [ ! -b "$EFI_PART" ] || [ ! -b "$ROOT_PART" ]; then
    echo "Expected partitions $EFI_PART and $ROOT_PART not found." >&2
    exit 1
fi

echo "[3/6] Formatting EFI ($EFI_PART) and root ($ROOT_PART as $ROOT_FS)..."
mkfs.vfat -F32 -n SATRONIXEFI "$EFI_PART"
if [ "$ROOT_FS" = "btrfs" ]; then
    mkfs.btrfs -f -L satronix-root "$ROOT_PART"
else
    mkfs.ext4 -F -L satronix-root "$ROOT_PART"
fi

echo "[4/6] Installing SatronixOS root filesystem..."
mkdir -p "$TARGET"
mount "$ROOT_PART" "$TARGET"
mkdir -p "$TARGET/boot/efi"
mount "$EFI_PART" "$TARGET/boot/efi"
unsquashfs -f -d "$TARGET" "$SQUASHFS"

echo "[5/6] Configuring system identity, fstab, and clean initial state..."
EFI_UUID=$(blkid -s UUID -o value "$EFI_PART")
ROOT_UUID=$(blkid -s UUID -o value "$ROOT_PART")
cat > "$TARGET/etc/fstab" <<FSTAB
UUID=$ROOT_UUID / $ROOT_FS defaults 0 1
UUID=$EFI_UUID /boot/efi vfat umask=0077 0 2
FSTAB

printf '%s\n' "$HOSTNAME_IN" > "$TARGET/etc/hostname"
cat > "$TARGET/etc/hosts" <<HOSTS
127.0.0.1 localhost
127.0.1.1 $HOSTNAME_IN

::1 localhost ip6-localhost ip6-loopback
HOSTS

rm -f "$TARGET/etc/systemd/system/multi-user.target.wants/satronix-installer.service" "$TARGET/etc/systemd/system/satronix-installer.service"
rm -f "$TARGET/etc/ssh/ssh_host_"*
rm -rf "$TARGET/var/lib/satronix-os/"* "$TARGET/var/lib/satronix-agent/"*
rm -f "$TARGET/etc/machine-id"

mkdir -p "$TARGET/etc/netplan"
cat > "$TARGET/etc/netplan/10-satronix-dhcp.yaml" <<'NETPLAN'
network:
  version: 2
  renderer: networkd
  ethernets:
    all-en:
      match:
        name: "en* eth*"
      dhcp4: true
      optional: true
NETPLAN
chmod 0600 "$TARGET/etc/netplan/10-satronix-dhcp.yaml"

if [ -f "$GRUB_BG" ]; then
    mkdir -p "$TARGET/boot/grub"
    install -m 0644 "$GRUB_BG" "$TARGET/boot/grub/grub-background.png"
    mkdir -p "$TARGET/etc/default/grub.d"
    cat > "$TARGET/etc/default/grub.d/60-satronix.cfg" <<'GRUBCFG'
GRUB_DISTRIBUTOR="SatronixOS Developer"
GRUB_TIMEOUT=5
GRUB_BACKGROUND="/boot/grub/grub-background.png"
GRUBCFG
fi

echo "[6/6] Installing GNU GRUB ($GRUB_TARGET) and enabling services..."
for fs in /dev /dev/pts /proc /sys /sys/firmware/efi/efivars; do
    if [ -e "$fs" ]; then
        mkdir -p "${TARGET}${fs}"
        mount --bind "$fs" "${TARGET}${fs}"
    fi
done

chroot "$TARGET" /bin/sh -eu <<CHROOT
systemd-machine-id-setup
if [ -x /usr/sbin/dpkg-reconfigure ]; then
    DEBIAN_FRONTEND=noninteractive dpkg-reconfigure -f noninteractive openssh-server || true
fi
grub-install --target="$GRUB_TARGET" --efi-directory=/boot/efi --bootloader-id=satronix --recheck
update-grub
systemctl enable systemd-networkd.service satronix-agent.service satronix-api.service || true
CHROOT

sync
for fs in /sys/firmware/efi/efivars /sys /proc /dev/pts /dev /boot/efi; do
    umount -lf "${TARGET}${fs}" 2>/dev/null || true
done
umount -lf "$TARGET" 2>/dev/null || true

echo ""
echo "SatronixOS installation complete!"
echo "Remove the installation medium and reboot."
echo "After boot, connect to http://${HOSTNAME_IN}.local:8080 (admin / admin) to complete setup."
printf 'Press Enter to reboot now... '
read -r _ || true
systemctl reboot || true
