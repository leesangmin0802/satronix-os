#!/usr/bin/env python3
"""Ubuntu Server (Subiquity)-style fullscreen TUI installer for SatronixOS."""
from __future__ import annotations

import curses
import json
import os
import re
import shutil
import subprocess
import sys
import time
from dataclasses import dataclass
from typing import Callable, Dict, List, Optional, Tuple

SQUASHFS_PATH = "/run/live/medium/live/filesystem.squashfs"
TARGET_ROOT = "/mnt/satronix-target"
GRUB_BG_SRC = "/usr/share/satronix-os/grub-background.png"
HOSTNAME_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,62}$")


@dataclass
class DiskInfo:
    device: str
    size_bytes: int
    transport: str
    model: str
    serial: str
    partitions: int

    @property
    def size_label(self) -> str:
        gb = self.size_bytes / 1e9
        return f"{gb:.1f} GB" if gb >= 1.0 else f"{self.size_bytes / 1e6:.0f} MB"

    @property
    def note(self) -> str:
        return f"{self.partitions} part(s)" if self.partitions > 0 else "Unpartitioned"


def find_live_disk() -> str:
    try:
        src = subprocess.check_output(
            ["findmnt", "-n", "-o", "SOURCE", "/run/live/medium"],
            stderr=subprocess.DEVNULL,
            text=True,
        ).strip()
        if src and os.path.exists(src):
            pk = subprocess.check_output(
                ["lsblk", "-no", "PKNAME", src],
                stderr=subprocess.DEVNULL,
                text=True,
            ).strip()
            return f"/dev/{pk}" if pk else src
    except Exception:
        pass
    return ""


def parse_lsblk_disks(raw_json: str, live_disk: str = "") -> List[DiskInfo]:
    data = json.loads(raw_json)
    disks: List[DiskInfo] = []
    for dev in data.get("blockdevices", []):
        if dev.get("type") != "disk":
            continue
        name = dev.get("name") or ""
        if name.startswith(("loop", "ram", "zram", "sr")):
            continue
        path = f"/dev/{name}"
        if live_disk and path == live_disk:
            continue
        if str(dev.get("ro", "0")) in ("1", "True", "true"):
            continue
        size_bytes = int(dev.get("size") or 0)
        if size_bytes <= 0:
            continue
        children = dev.get("children") or []
        disks.append(
            DiskInfo(
                device=path,
                size_bytes=size_bytes,
                transport=(dev.get("tran") or "-").upper(),
                model=(dev.get("model") or "Generic Disk").strip(),
                serial=(dev.get("serial") or "-").strip(),
                partitions=len(children),
            )
        )
    return disks


def discover_disks() -> List[DiskInfo]:
    live_disk = find_live_disk()
    raw = subprocess.check_output(
        ["lsblk", "-J", "-b", "-o", "NAME,SIZE,MODEL,SERIAL,TRAN,TYPE,RO"],
        text=True,
    )
    return parse_lsblk_disks(raw, live_disk)


def partition_path(disk: str, part_num: int) -> str:
    if any(tag in disk for tag in ("nvme", "mmcblk", "loop")):
        return f"{disk}p{part_num}"
    return f"{disk}{part_num}"


def grub_efi_target(machine: Optional[str] = None) -> str:
    arch = machine or os.uname().machine
    if arch == "x86_64":
        return "x86_64-efi"
    if arch == "aarch64":
        return "arm64-efi"
    raise RuntimeError(f"Unsupported architecture: {arch}")


def valid_hostname(name: str) -> bool:
    return bool(HOSTNAME_RE.match(name.strip()))


def run_cmd(cmd: List[str], check: bool = True) -> subprocess.CompletedProcess:
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, check=check)


def install_os(
    disk: DiskInfo,
    rootfs: str,
    hostname: str,
    on_progress: Callable[[int, int, str], None],
) -> None:
    if rootfs not in ("ext4", "btrfs"):
        raise ValueError(f"Unsupported filesystem: {rootfs}")
    if not valid_hostname(hostname):
        raise ValueError(f"Invalid hostname: {hostname}")

    grub_target = grub_efi_target()
    steps_total = 6

    # Step 1: Unmount any active partitions on target disk
    on_progress(0, 8, f"Unmounting active partitions on {disk.device}...")
    mps = subprocess.check_output(
        ["lsblk", "-nr", "-o", "MOUNTPOINT", disk.device], text=True
    ).splitlines()
    for mp in sorted([m.strip() for m in mps if m.strip()], key=len, reverse=True):
        run_cmd(["umount", "-lf", mp], check=False)

    # Step 2: Partition GPT UEFI
    on_progress(1, 18, f"Creating GPT UEFI partitions on {disk.device}...")
    run_cmd(["wipefs", "--all", "--force", disk.device], check=False)
    run_cmd(["sgdisk", "--zap-all", disk.device])
    run_cmd(["parted", "-s", disk.device, "mklabel", "gpt"])
    run_cmd(["parted", "-s", disk.device, "mkpart", "EFI", "fat32", "1MiB", "513MiB"])
    run_cmd(["parted", "-s", disk.device, "set", "1", "esp", "on"])
    run_cmd(["parted", "-s", disk.device, "mkpart", "ROOT", rootfs, "513MiB", "100%"])
    run_cmd(["udevadm", "settle", "--timeout=10"])

    efi_part = partition_path(disk.device, 1)
    root_part = partition_path(disk.device, 2)
    if not (os.path.exists(efi_part) and os.path.exists(root_part)):
        raise RuntimeError(f"Expected partitions {efi_part} and {root_part} not found")

    # Step 3: Format EFI & root filesystems
    on_progress(2, 30, f"Formatting EFI ({efi_part}) and root ({root_part} as {rootfs})...")
    run_cmd(["mkfs.vfat", "-F32", "-n", "SATRONIXEFI", efi_part])
    if rootfs == "btrfs":
        run_cmd(["mkfs.btrfs", "-f", "-L", "satronix-root", root_part])
    else:
        run_cmd(["mkfs.ext4", "-F", "-L", "satronix-root", root_part])

    # Step 4: Mount and unpack squashfs
    on_progress(3, 42, "Extracting SatronixOS root filesystem (this takes ~20-40s)...")
    os.makedirs(TARGET_ROOT, exist_ok=True)
    run_cmd(["mount", root_part, TARGET_ROOT])
    try:
        efi_mount = os.path.join(TARGET_ROOT, "boot", "efi")
        os.makedirs(efi_mount, exist_ok=True)
        run_cmd(["mount", efi_part, efi_mount])

        proc = subprocess.Popen(
            ["unsquashfs", "-f", "-no-progress", "-d", TARGET_ROOT, SQUASHFS_PATH],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
        pct = 42
        assert proc.stdout is not None
        while proc.poll() is None:
            on_progress(3, min(74, pct), "Extracting Debian 13 + SatronixOS packages to target disk...")
            pct += 2
            time.sleep(1.0)
        out = proc.stdout.read()
        if proc.returncode != 0:
            raise RuntimeError(f"unsquashfs failed: {out[-300:]}")

        # Step 5: Configure system identity, fstab, DHCP netplan, GRUB theme
        on_progress(4, 80, "Configuring fstab, hostname, netplan DHCP, and clean state...")
        efi_uuid = run_cmd(["blkid", "-s", "UUID", "-o", "value", efi_part]).stdout.strip()
        root_uuid = run_cmd(["blkid", "-s", "UUID", "-o", "value", root_part]).stdout.strip()

        with open(os.path.join(TARGET_ROOT, "etc", "fstab"), "w", encoding="utf-8") as fp:
            fp.write(f"UUID={root_uuid} / {rootfs} defaults 0 1\n")
            fp.write(f"UUID={efi_uuid} /boot/efi vfat umask=0077 0 2\n")

        with open(os.path.join(TARGET_ROOT, "etc", "hostname"), "w", encoding="utf-8") as fp:
            fp.write(f"{hostname}\n")
        with open(os.path.join(TARGET_ROOT, "etc", "hosts"), "w", encoding="utf-8") as fp:
            fp.write(f"127.0.0.1 localhost\n127.0.1.1 {hostname}\n\n::1 localhost ip6-localhost ip6-loopback\n")

        for rel in (
            "etc/systemd/system/multi-user.target.wants/satronix-installer.service",
            "etc/systemd/system/satronix-installer.service",
            "etc/machine-id",
        ):
            p = os.path.join(TARGET_ROOT, rel)
            if os.path.lexists(p):
                os.unlink(p)

        ssh_dir = os.path.join(TARGET_ROOT, "etc", "ssh")
        if os.path.isdir(ssh_dir):
            for fn in os.listdir(ssh_dir):
                if fn.startswith("ssh_host_"):
                    os.unlink(os.path.join(ssh_dir, fn))

        for var_rel in ("var/lib/satronix-os", "var/lib/satronix-agent"):
            vdir = os.path.join(TARGET_ROOT, var_rel)
            if os.path.isdir(vdir):
                for entry in os.listdir(vdir):
                    ep = os.path.join(vdir, entry)
                    if os.path.isdir(ep) and not os.path.islink(ep):
                        shutil.rmtree(ep)
                    else:
                        os.unlink(ep)

        netplan_dir = os.path.join(TARGET_ROOT, "etc", "netplan")
        os.makedirs(netplan_dir, exist_ok=True)
        netplan_file = os.path.join(netplan_dir, "10-satronix-dhcp.yaml")
        with open(netplan_file, "w", encoding="utf-8") as fp:
            fp.write(
                "network:\n"
                "  version: 2\n"
                "  renderer: networkd\n"
                "  ethernets:\n"
                "    all-en:\n"
                "      match:\n"
                '        name: "en* eth*"\n'
                "      dhcp4: true\n"
                "      optional: true\n"
            )
        os.chmod(netplan_file, 0o600)

        if os.path.isfile(GRUB_BG_SRC):
            grub_boot = os.path.join(TARGET_ROOT, "boot", "grub")
            os.makedirs(grub_boot, exist_ok=True)
            shutil.copy2(GRUB_BG_SRC, os.path.join(grub_boot, "grub-background.png"))
            os.chmod(os.path.join(grub_boot, "grub-background.png"), 0o644)
            grub_d = os.path.join(TARGET_ROOT, "etc", "default", "grub.d")
            os.makedirs(grub_d, exist_ok=True)
            with open(os.path.join(grub_d, "60-satronix.cfg"), "w", encoding="utf-8") as fp:
                fp.write(
                    'GRUB_DISTRIBUTOR="SatronixOS Developer"\n'
                    "GRUB_TIMEOUT=5\n"
                    'GRUB_BACKGROUND="/boot/grub/grub-background.png"\n'
                )

        # Step 6: Bind mounts & install GRUB UEFI + enable services
        on_progress(5, 90, f"Installing GNU GRUB ({grub_target}) and enabling services...")
        binds = ["/dev", "/dev/pts", "/proc", "/sys", "/sys/firmware/efi/efivars"]
        mounted_binds: List[str] = []
        try:
            for fs_path in binds:
                if os.path.exists(fs_path):
                    dst = os.path.join(TARGET_ROOT, fs_path.lstrip("/"))
                    os.makedirs(dst, exist_ok=True)
                    run_cmd(["mount", "--bind", fs_path, dst])
                    mounted_binds.append(dst)

            chroot_script = (
                "systemd-machine-id-setup\n"
                "if [ -x /usr/sbin/dpkg-reconfigure ]; then "
                "DEBIAN_FRONTEND=noninteractive dpkg-reconfigure -f noninteractive openssh-server || true; fi\n"
                f"grub-install --target={grub_target} --efi-directory=/boot/efi --bootloader-id=satronix --recheck\n"
                "update-grub\n"
                "systemctl enable systemd-networkd.service satronix-agent.service satronix-api.service || true\n"
            )
            run_cmd(["chroot", TARGET_ROOT, "/bin/sh", "-eu", "-c", chroot_script])
            run_cmd(["sync"], check=False)
        finally:
            for dst in reversed(mounted_binds):
                run_cmd(["umount", "-lf", dst], check=False)
    finally:
        run_cmd(["umount", "-lf", os.path.join(TARGET_ROOT, "boot", "efi")], check=False)
        run_cmd(["umount", "-lf", TARGET_ROOT], check=False)

    on_progress(steps_total, 100, "SatronixOS installation complete.")


# ---------------- Subiquity-style Curses UI ---------------- #

STEP_LABELS = ["1. Select Disk", "2. Options & Confirm", "3. Install"]
INSTALL_PHASES = [
    "Unmount active partitions",
    "Partition disk (GPT UEFI)",
    "Format EFI & root filesystems",
    "Copy SatronixOS root image",
    "Configure network & hostname",
    "Install GNU GRUB bootloader",
]


def safe_addstr(win: "curses.window", y: int, x: int, text: str, attr: int = 0) -> None:
    h, w = win.getmaxyx()
    if y < 0 or y >= h or x >= w:
        return
    clipped = text[: max(0, w - x - 1)]
    if clipped:
        try:
            win.addstr(y, x, clipped, attr)
        except curses.error:
            pass


def draw_chrome(stdscr: "curses.window", active_step: int, footer_hint: str) -> Tuple[int, int, int, int]:
    stdscr.erase()
    h, w = stdscr.getmaxyx()
    stdscr.bkgd(" ", curses.color_pair(1))

    # Header bar
    safe_addstr(stdscr, 0, 0, " " * (w - 1), curses.color_pair(2) | curses.A_BOLD)
    safe_addstr(stdscr, 0, 2, "SatronixOS Developer 0.1.0-dev Installer", curses.color_pair(2) | curses.A_BOLD)

    # Step breadcrumb on right/row 1
    crumbs = []
    for idx, label in enumerate(STEP_LABELS):
        prefix = "[*]" if idx == active_step else "[+]" if idx < active_step else "[ ]"
        crumbs.append(f"{prefix} {label}")
    crumb_line = "   ".join(crumbs)
    safe_addstr(stdscr, 2, 3, crumb_line, curses.color_pair(3) | curses.A_BOLD)
    safe_addstr(stdscr, 3, 2, "-" * max(10, w - 4), curses.color_pair(4))

    # Footer bar
    safe_addstr(stdscr, h - 1, 0, " " * (w - 1), curses.color_pair(2))
    safe_addstr(stdscr, h - 1, 2, footer_hint, curses.color_pair(2))

    return 4, 3, max(8, h - 6), max(20, w - 6)


def draw_box(stdscr: "curses.window", y: int, x: int, height: int, width: int, title: str = "") -> None:
    if height < 4 or width < 10:
        return
    horiz = "-" * (width - 2)
    safe_addstr(stdscr, y, x, "+" + horiz + "+", curses.color_pair(4))
    for row in range(1, height - 1):
        safe_addstr(stdscr, y + row, x, "|" + " " * (width - 2) + "|", curses.color_pair(4))
    safe_addstr(stdscr, y + height - 1, x, "+" + horiz + "+", curses.color_pair(4))
    if title:
        safe_addstr(stdscr, y, x + 2, f" {title} ", curses.color_pair(3) | curses.A_BOLD)


def screen_select_disk(stdscr: "curses.window", disks: List[DiskInfo], selected: int) -> Tuple[str, int]:
    while True:
        top, left, bh, bw = draw_chrome(
            stdscr, 0, "Up/Down: Choose Disk   Enter: Continue   R: Rescan   Q: Shell"
        )
        safe_addstr(
            stdscr,
            top,
            left,
            "Choose a storage disk where SatronixOS (Debian 13 UEFI) will be installed.",
            curses.color_pair(1),
        )
        box_y = top + 2
        box_h = min(max(7, len(disks) + 4), bh - 3)
        draw_box(stdscr, box_y, left, box_h, bw, "Available Target Disks")

        if not disks:
            safe_addstr(stdscr, box_y + 2, left + 2, "No writable target disks found. Press R to rescan or Q for shell.", curses.color_pair(5) | curses.A_BOLD)
        else:
            safe_addstr(
                stdscr,
                box_y + 1,
                left + 3,
                f"{'DEVICE':<15} {'SIZE':<10} {'BUS':<8} {'MODEL':<24} {'STATE'}",
                curses.color_pair(4) | curses.A_BOLD,
            )
            for idx, d in enumerate(disks[: box_h - 3]):
                row_y = box_y + 2 + idx
                line = f"{d.device:<15} {d.size_label:<10} {d.transport:<8} {d.model[:22]:<24} {d.note}"
                if idx == selected:
                    safe_addstr(stdscr, row_y, left + 2, f"> {line:<{max(10, bw - 6)}}", curses.color_pair(2) | curses.A_BOLD)
                else:
                    safe_addstr(stdscr, row_y, left + 2, f"  {line}", curses.color_pair(1))

        safe_addstr(
            stdscr,
            box_y + box_h + 1,
            left,
            "Note: Live installer USB media is automatically hidden for safety.",
            curses.color_pair(4),
        )
        stdscr.refresh()
        ch = stdscr.getch()
        if ch in (curses.KEY_UP, ord("k")) and disks:
            selected = (selected - 1) % len(disks)
        elif ch in (curses.KEY_DOWN, ord("j")) and disks:
            selected = (selected + 1) % len(disks)
        elif ch in (ord("r"), ord("R")):
            return "rescan", selected
        elif ch in (ord("q"), ord("Q")):
            return "quit", selected
        elif ch in (10, 13, curses.KEY_ENTER) and disks:
            return "next", selected


def edit_hostname_modal(stdscr: "curses.window", current: str) -> str:
    value = current
    err = ""
    while True:
        h, w = stdscr.getmaxyx()
        bw = min(60, w - 6)
        bh = 9
        by = max(2, (h - bh) // 2)
        bx = max(2, (w - bw) // 2)
        draw_box(stdscr, by, bx, bh, bw, "Edit System Hostname")
        safe_addstr(stdscr, by + 2, bx + 3, "Lowercase letters, digits, hyphens (for .local):", curses.color_pair(1))
        safe_addstr(stdscr, by + 4, bx + 3, f"> {value}_".ljust(bw - 6), curses.color_pair(2) | curses.A_BOLD)
        if err:
            safe_addstr(stdscr, by + 6, bx + 3, err, curses.color_pair(5) | curses.A_BOLD)
        else:
            safe_addstr(stdscr, by + 6, bx + 3, "Enter: Save   Esc: Cancel", curses.color_pair(4))
        stdscr.refresh()
        ch = stdscr.getch()
        if ch == 27:
            return current
        if ch in (10, 13, curses.KEY_ENTER):
            cand = value.strip()
            if valid_hostname(cand):
                return cand
            err = "Invalid hostname (e.g. satronix, nas-01)."
        elif ch in (curses.KEY_BACKSPACE, 127, 8):
            value = value[:-1]
            err = ""
        elif 32 <= ch <= 126 and len(value) < 40:
            value += chr(ch).lower()
            err = ""


def confirm_erase_modal(stdscr: "curses.window", disk: DiskInfo) -> bool:
    choice = 0  # 0 = Cancel, 1 = Continue
    while True:
        h, w = stdscr.getmaxyx()
        bw = min(64, w - 4)
        bh = 10
        by = max(2, (h - bh) // 2)
        bx = max(2, (w - bw) // 2)
        draw_box(stdscr, by, bx, bh, bw, "Confirm Destructive Action")
        safe_addstr(stdscr, by + 2, bx + 3, f"Target: {disk.device} ({disk.size_label}, {disk.model[:24]})", curses.color_pair(3) | curses.A_BOLD)
        safe_addstr(stdscr, by + 4, bx + 3, "All existing data and partitions on this disk will be erased.", curses.color_pair(5) | curses.A_BOLD)
        c_attr = (curses.color_pair(2) | curses.A_BOLD) if choice == 0 else curses.color_pair(1)
        y_attr = (curses.color_pair(5) | curses.A_REVERSE | curses.A_BOLD) if choice == 1 else curses.color_pair(1)
        safe_addstr(stdscr, by + 7, bx + 6, "[ Cancel ]", c_attr)
        safe_addstr(stdscr, by + 7, bx + 24, "[ Continue & Format ]", y_attr)
        stdscr.refresh()
        ch = stdscr.getch()
        if ch in (27, ord("n"), ord("N")):
            return False
        if ch in (curses.KEY_LEFT, curses.KEY_RIGHT, 9, curses.KEY_UP, curses.KEY_DOWN):
            choice = 1 - choice
        elif ch in (10, 13, curses.KEY_ENTER):
            return choice == 1


def screen_options(stdscr: "curses.window", disk: DiskInfo, rootfs: str, hostname: str) -> Tuple[str, str, str]:
    focus = 3  # Start focused on [ Install SatronixOS ] so pressing Enter proceeds smoothly!
    # 0=Filesystem, 1=Hostname, 2=Back, 3=Install
    while True:
        top, left, bh, bw = draw_chrome(
            stdscr, 1, "Up/Down: Navigate   Enter/Space: Change or Select   Esc: Back"
        )
        safe_addstr(stdscr, top, left, "Review installation configuration before writing to disk:", curses.color_pair(1))
        box_y = top + 2
        draw_box(stdscr, box_y, left, 11, bw, "Installation Summary")

        safe_addstr(stdscr, box_y + 2, left + 3, f"Target Disk   : {disk.device} ({disk.size_label} · {disk.model[:28]})", curses.color_pair(1))
        safe_addstr(stdscr, box_y + 3, left + 3, "Partitioning  : GPT UEFI (512 MB EFI + Root)", curses.color_pair(4))
        safe_addstr(stdscr, box_y + 4, left + 3, "Network       : Automatic DHCP + mDNS (.local)", curses.color_pair(4))

        fs_label = f"Root Filesys  : < {rootfs} >   (press Enter/Space to toggle ext4/btrfs)"
        host_label = f"Hostname      : {hostname}   (press Enter to edit)"
        safe_addstr(stdscr, box_y + 6, left + 3, fs_label, (curses.color_pair(2) | curses.A_BOLD) if focus == 0 else curses.color_pair(1))
        safe_addstr(stdscr, box_y + 7, left + 3, host_label, (curses.color_pair(2) | curses.A_BOLD) if focus == 1 else curses.color_pair(1))

        back_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 2 else curses.color_pair(1)
        inst_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 3 else curses.color_pair(3) | curses.A_BOLD
        btn_y = box_y + 9
        safe_addstr(stdscr, btn_y, left + 3, "[ Back ]", back_attr)
        safe_addstr(stdscr, btn_y, left + 16, "[ Install SatronixOS ]", inst_attr)

        stdscr.refresh()
        ch = stdscr.getch()
        if ch in (curses.KEY_UP, ord("k")):
            focus = (focus - 1) % 4
        elif ch in (curses.KEY_DOWN, ord("j"), 9):
            focus = (focus + 1) % 4
        elif ch in (curses.KEY_LEFT,) and focus == 3:
            focus = 2
        elif ch in (curses.KEY_RIGHT,) and focus == 2:
            focus = 3
        elif ch in (27, ord("b"), ord("B")):
            return "back", rootfs, hostname
        elif ch == ord(" ") and focus == 0:
            rootfs = "btrfs" if rootfs == "ext4" else "ext4"
        elif ch in (10, 13, curses.KEY_ENTER):
            if focus == 0:
                rootfs = "btrfs" if rootfs == "ext4" else "ext4"
            elif focus == 1:
                hostname = edit_hostname_modal(stdscr, hostname)
            elif focus == 2:
                return "back", rootfs, hostname
            elif focus == 3:
                if confirm_erase_modal(stdscr, disk):
                    return "install", rootfs, hostname


def screen_install(stdscr: "curses.window", disk: DiskInfo, rootfs: str, hostname: str) -> str:
    def render_progress(step_idx: int, pct: int, message: str) -> None:
        top, left, bh, bw = draw_chrome(stdscr, 2, "Installing SatronixOS — please do not power off...")
        box_y = top + 1
        draw_box(stdscr, box_y, left, max(12, bh - 2), bw, f"Installing to {disk.device} ({rootfs})")

        bar_w = max(20, bw - 14)
        filled = int(bar_w * max(0, min(100, pct)) / 100)
        bar = "#" * filled + "-" * (bar_w - filled)
        safe_addstr(stdscr, box_y + 2, left + 3, f"[{bar}] {pct:3d}%", curses.color_pair(3) | curses.A_BOLD)
        safe_addstr(stdscr, box_y + 4, left + 3, message, curses.color_pair(1))

        for idx, phase in enumerate(INSTALL_PHASES):
            mark = "[+]" if idx < step_idx else "[>]" if idx == step_idx else "[ ]"
            attr = curses.color_pair(3) if idx <= step_idx else curses.color_pair(4)
            safe_addstr(stdscr, box_y + 6 + idx, left + 3, f"{mark} {phase}", attr)
        stdscr.refresh()

    try:
        install_os(disk, rootfs, hostname, render_progress)
    except Exception as exc:
        while True:
            top, left, bh, bw = draw_chrome(stdscr, 2, "Installation Failed — Enter: Retry   Q: Exit to Shell")
            draw_box(stdscr, top + 1, left, 10, bw, "Installation Error")
            safe_addstr(stdscr, top + 3, left + 3, str(exc)[: bw - 6], curses.color_pair(5) | curses.A_BOLD)
            safe_addstr(stdscr, top + 6, left + 3, "Press Enter to return to options or Q to open a recovery shell.", curses.color_pair(1))
            stdscr.refresh()
            ch = stdscr.getch()
            if ch in (ord("q"), ord("Q")):
                return "shell"
            if ch in (10, 13, curses.KEY_ENTER):
                return "retry"

    focus = 0  # 0 = Reboot Now, 1 = Exit to Shell
    while True:
        top, left, bh, bw = draw_chrome(stdscr, 2, "Complete!   Left/Right: Choose   Enter: Confirm")
        draw_box(stdscr, top + 1, left, 12, bw, "SatronixOS Installation Complete")
        safe_addstr(stdscr, top + 3, left + 3, "SatronixOS Developer 0.1.0-dev has been installed successfully.", curses.color_pair(3) | curses.A_BOLD)
        safe_addstr(stdscr, top + 5, left + 3, "1. Remove/eject the ISO medium when rebooting (if booted from CD/USB).", curses.color_pair(1))
        safe_addstr(stdscr, top + 6, left + 3, f"2. Open http://{hostname}.local:8080 (login: admin / admin).", curses.color_pair(1))
        r_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 0 else curses.color_pair(1)
        s_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 1 else curses.color_pair(1)
        safe_addstr(stdscr, top + 9, left + 3, "[ Reboot Now ]", r_attr)
        safe_addstr(stdscr, top + 9, left + 22, "[ Exit to Shell ]", s_attr)
        stdscr.refresh()
        ch = stdscr.getch()
        if ch in (curses.KEY_LEFT, curses.KEY_RIGHT, 9):
            focus = 1 - focus
        elif ch in (10, 13, curses.KEY_ENTER):
            return "reboot" if focus == 0 else "shell"


def run_tui(stdscr: "curses.window") -> str:
    curses.curs_set(0)
    stdscr.keypad(True)
    if curses.has_colors():
        curses.start_color()
        curses.init_pair(1, curses.COLOR_WHITE, curses.COLOR_BLACK)
        curses.init_pair(2, curses.COLOR_BLACK, curses.COLOR_WHITE)
        curses.init_pair(3, curses.COLOR_CYAN, curses.COLOR_BLACK)
        curses.init_pair(4, curses.COLOR_WHITE, curses.COLOR_BLACK)
        curses.init_pair(5, curses.COLOR_RED, curses.COLOR_BLACK)

    disks = discover_disks()
    selected = 0
    rootfs = "ext4"
    hostname = "satronix"

    while True:
        action, selected = screen_select_disk(stdscr, disks, selected)
        if action == "rescan":
            disks = discover_disks()
            selected = 0
            continue
        if action == "quit":
            return "shell"

        disk = disks[selected]
        opt_action, rootfs, hostname = screen_options(stdscr, disk, rootfs, hostname)
        if opt_action == "back":
            continue

        result = screen_install(stdscr, disk, rootfs, hostname)
        if result == "retry":
            continue
        return result


def main() -> int:
    if os.geteuid() != 0:
        sys.stderr.write("satronix-installer must be run as root.\n")
        return 1
    if not os.path.exists(SQUASHFS_PATH):
        sys.stderr.write(f"Live root filesystem image not found: {SQUASHFS_PATH}\n")
        return 1
    if not os.path.isdir("/sys/firmware/efi"):
        sys.stderr.write("UEFI firmware mode is required (legacy BIOS is unsupported).\n")
        return 1

    action = curses.wrapper(run_tui)
    if action == "reboot":
        subprocess.run(["systemctl", "reboot"], check=False)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
