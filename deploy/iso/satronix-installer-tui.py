#!/usr/bin/env python3
"""Ubuntu Server (Subiquity)-style fullscreen Korean TUI installer for SatronixOS."""
from __future__ import annotations

import curses
import json
import os
import re
import shutil
import subprocess
import sys
import time
import unicodedata
from dataclasses import dataclass
from typing import Callable, List, Optional, Tuple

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
        return f"파티션 {self.partitions}개" if self.partitions > 0 else "초기 상태(비어 있음)"


def disp_width(text: str) -> int:
    w = 0
    for ch in text:
        w += 2 if unicodedata.east_asian_width(ch) in ("F", "W") else 1
    return w


def clip_disp(text: str, max_cols: int) -> str:
    if max_cols <= 0:
        return ""
    out: List[str] = []
    cur = 0
    for ch in text:
        cw = 2 if unicodedata.east_asian_width(ch) in ("F", "W") else 1
        if cur + cw > max_cols:
            break
        out.append(ch)
        cur += cw
    return "".join(out)


def pad_disp(text: str, cols: int) -> str:
    clipped = clip_disp(text, cols)
    pad = max(0, cols - disp_width(clipped))
    return clipped + (" " * pad)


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
    raise RuntimeError(f"지원하지 않는 CPU 아키텍처: {arch}")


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
        raise ValueError(f"지원하지 않는 파일 시스템: {rootfs}")
    if not valid_hostname(hostname):
        raise ValueError(f"잘못된 호스트명: {hostname}")

    grub_target = grub_efi_target()
    steps_total = 6

    # Step 1: Unmount any active partitions on target disk
    on_progress(0, 8, f"{disk.device}의 기존 마운트를 해제하는 중...")
    mps = subprocess.check_output(
        ["lsblk", "-nr", "-o", "MOUNTPOINT", disk.device], text=True
    ).splitlines()
    for mp in sorted([m.strip() for m in mps if m.strip()], key=len, reverse=True):
        run_cmd(["umount", "-lf", mp], check=False)

    # Step 2: Partition GPT UEFI
    on_progress(1, 18, f"{disk.device}에 GPT UEFI 파티션을 생성하는 중...")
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
        raise RuntimeError(f"파티션 {efi_part} 또는 {root_part}을(를) 찾을 수 없습니다.")

    # Step 3: Format EFI & root filesystems
    on_progress(2, 30, f"EFI({efi_part}) 및 루트({root_part}, {rootfs})를 포맷하는 중...")
    run_cmd(["mkfs.vfat", "-F32", "-n", "SATRONIXEFI", efi_part])
    if rootfs == "btrfs":
        run_cmd(["mkfs.btrfs", "-f", "-L", "satronix-root", root_part])
    else:
        run_cmd(["mkfs.ext4", "-F", "-L", "satronix-root", root_part])

    # Step 4: Mount and unpack squashfs
    on_progress(3, 42, "SatronixOS 시스템 이미지를 복사하는 중 (약 20~40초 소요)...")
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
            on_progress(3, min(74, pct), "Debian 13 및 SatronixOS 패키지를 디스크에 복사하는 중...")
            pct += 2
            time.sleep(1.0)
        out = proc.stdout.read()
        if proc.returncode != 0:
            raise RuntimeError(f"시스템 이미지 복사 실패: {out[-300:]}")

        # Step 5: Configure system identity, fstab, DHCP netplan, GRUB & Plymouth theme
        on_progress(4, 80, "fstab, 호스트명, DHCP 네트워크 및 부팅 화면을 설정하는 중...")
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
                '        name: "en*"\n'
                "      dhcp4: true\n"
                "      optional: true\n"
                "    all-eth:\n"
                "      match:\n"
                '        name: "eth*"\n'
                "      dhcp4: true\n"
                "      optional: true\n"
            )
        os.chmod(netplan_file, 0o600)

        with open(os.path.join(TARGET_ROOT, "etc", "issue"), "w", encoding="utf-8") as fp:
            fp.write(
                "SatronixOS Developer (\\n) - \\l\n"
                "Web UI: http://\\4:8080  (http://\\n.local:8080)\n\n"
            )

        grub_d = os.path.join(TARGET_ROOT, "etc", "default", "grub.d")
        os.makedirs(grub_d, exist_ok=True)
        if os.path.isfile(GRUB_BG_SRC):
            grub_boot = os.path.join(TARGET_ROOT, "boot", "grub")
            os.makedirs(grub_boot, exist_ok=True)
            shutil.copy2(GRUB_BG_SRC, os.path.join(grub_boot, "grub-background.png"))
            os.chmod(os.path.join(grub_boot, "grub-background.png"), 0o644)
        with open(os.path.join(grub_d, "60-satronix.cfg"), "w", encoding="utf-8") as fp:
            fp.write(
                'GRUB_DISTRIBUTOR="SatronixOS Developer"\n'
                "GRUB_TIMEOUT=5\n"
                'GRUB_TERMINAL_OUTPUT="gfxterm"\n'
                'GRUB_GFXMODE="1024x768,auto"\n'
                'GRUB_GFXPAYLOAD_LINUX="keep"\n'
                'GRUB_CMDLINE_LINUX_DEFAULT="quiet splash"\n'
                'GRUB_BACKGROUND="/boot/grub/grub-background.png"\n'
            )

        # Configure local physical console (tty1) autologin so local boot lands directly on status MOTD/shell
        tty_dropin = os.path.join(TARGET_ROOT, "etc", "systemd", "system", "getty@tty1.service.d")
        os.makedirs(tty_dropin, exist_ok=True)
        with open(os.path.join(tty_dropin, "autologin.conf"), "w", encoding="utf-8") as fp:
            fp.write(
                "[Service]\n"
                "ExecStart=\n"
                "ExecStart=-/sbin/agetty --autologin root --noclear %I $TERM\n"
            )

        # Step 6: Bind mounts & install GRUB UEFI (+ removable fallback) + Plymouth + services
        on_progress(5, 90, f"GNU GRUB({grub_target}), 부팅 스플래시 및 서비스를 설정하는 중...")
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
                "if command -v plymouth-set-default-theme >/dev/null 2>&1; then "
                "plymouth-set-default-theme -R satronix || true; fi\n"
                f"grub-install --target={grub_target} --efi-directory=/boot/efi --bootloader-id=satronix --recheck\n"
                f"grub-install --target={grub_target} --efi-directory=/boot/efi --removable --recheck\n"
                "update-grub\n"
                "systemctl enable systemd-networkd.service systemd-timesyncd.service satronix-agent.service satronix-api.service || true\n"
            )
            run_cmd(["chroot", TARGET_ROOT, "/bin/sh", "-eu", "-c", chroot_script])
            run_cmd(["sync"], check=False)
        finally:
            for dst in reversed(mounted_binds):
                run_cmd(["umount", "-lf", dst], check=False)
    finally:
        run_cmd(["umount", "-lf", os.path.join(TARGET_ROOT, "boot", "efi")], check=False)
        run_cmd(["umount", "-lf", TARGET_ROOT], check=False)

    on_progress(steps_total, 100, "SatronixOS 설치가 완료되었습니다.")


# ---------------- Subiquity-style Korean Curses UI ---------------- #

STEP_LABELS = ["1. 디스크 선택", "2. 설정 확인", "3. 설치"]
INSTALL_PHASES = [
    "기존 파티션 마운트 해제",
    "GPT UEFI 파티션 분할",
    "EFI 및 루트 파일 시스템 포맷",
    "SatronixOS 시스템 이미지 복사",
    "네트워크, 호스트명 및 부팅 설정",
    "GNU GRUB, 스플래시 및 서비스 활성화",
]


def safe_addstr(win: "curses.window", y: int, x: int, text: str, attr: int = 0) -> None:
    h, w = win.getmaxyx()
    if y < 0 or y >= h or x >= w:
        return
    clipped = clip_disp(text, max(0, w - x - 1))
    if clipped:
        try:
            win.addstr(y, x, clipped, attr)
        except curses.error:
            pass


def draw_chrome(stdscr: "curses.window", active_step: int, footer_hint: str) -> Tuple[int, int, int, int]:
    stdscr.erase()
    h, w = stdscr.getmaxyx()
    stdscr.bkgd(" ", curses.color_pair(1))

    safe_addstr(stdscr, 0, 0, " " * max(1, w - 1), curses.color_pair(2) | curses.A_BOLD)
    safe_addstr(stdscr, 0, 2, "SatronixOS Developer 0.2.0-dev 설치 프로그램", curses.color_pair(2) | curses.A_BOLD)

    crumbs = []
    for idx, label in enumerate(STEP_LABELS):
        prefix = "[*]" if idx == active_step else "[+]" if idx < active_step else "[ ]"
        crumbs.append(f"{prefix} {label}")
    safe_addstr(stdscr, 2, 3, "   ".join(crumbs), curses.color_pair(3) | curses.A_BOLD)
    safe_addstr(stdscr, 3, 2, "-" * max(10, w - 4), curses.color_pair(4))

    safe_addstr(stdscr, h - 1, 0, " " * max(1, w - 1), curses.color_pair(2))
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
            stdscr, 0, "위/아래: 선택   Enter: 다음   R: 새로고침   Q: 복구 셸"
        )
        safe_addstr(
            stdscr,
            top,
            left,
            "SatronixOS(Debian 13 UEFI)를 설치할 디스크를 선택하세요.",
            curses.color_pair(1),
        )
        box_y = top + 2
        box_h = min(max(7, len(disks) + 4), bh - 3)
        draw_box(stdscr, box_y, left, box_h, bw, "설치 가능한 디스크")

        if not disks:
            safe_addstr(
                stdscr,
                box_y + 2,
                left + 2,
                "설치할 디스크가 없습니다. R 키로 다시 검색하거나 Q 키로 셸을 여세요.",
                curses.color_pair(5) | curses.A_BOLD,
            )
        else:
            hdr = f"{pad_disp('장치', 13)} {pad_disp('용량', 9)} {pad_disp('방식', 7)} {pad_disp('모델', 18)} {'상태'}"
            safe_addstr(stdscr, box_y + 1, left + 3, hdr, curses.color_pair(4) | curses.A_BOLD)
            for idx, d in enumerate(disks[: box_h - 3]):
                row_y = box_y + 2 + idx
                line = f"{pad_disp(d.device, 13)} {pad_disp(d.size_label, 9)} {pad_disp(d.transport, 7)} {pad_disp(d.model, 18)} {d.note}"
                if idx == selected:
                    safe_addstr(stdscr, row_y, left + 2, pad_disp(f"> {line}", max(10, bw - 4)), curses.color_pair(2) | curses.A_BOLD)
                else:
                    safe_addstr(stdscr, row_y, left + 2, f"  {line}", curses.color_pair(1))

        safe_addstr(
            stdscr,
            box_y + box_h + 1,
            left,
            "안내: 설치용 라이브 미디어는 목록에서 자동 제외됩니다.",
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
        draw_box(stdscr, by, bx, bh, bw, "호스트명 변경")
        safe_addstr(stdscr, by + 2, bx + 3, "영문 소문자, 숫자, 하이픈(-) 입력:", curses.color_pair(1))
        safe_addstr(stdscr, by + 4, bx + 3, pad_disp(f"> {value}_", bw - 6), curses.color_pair(2) | curses.A_BOLD)
        if err:
            safe_addstr(stdscr, by + 6, bx + 3, err, curses.color_pair(5) | curses.A_BOLD)
        else:
            safe_addstr(stdscr, by + 6, bx + 3, "Enter: 저장   Esc: 취소", curses.color_pair(4))
        stdscr.refresh()
        ch = stdscr.getch()
        if ch == 27:
            return current
        if ch in (10, 13, curses.KEY_ENTER):
            cand = value.strip()
            if valid_hostname(cand):
                return cand
            err = "올바른 호스트명을 입력하세요 (예: satronix)."
        elif ch in (curses.KEY_BACKSPACE, 127, 8):
            value = value[:-1]
            err = ""
        elif 32 <= ch <= 126 and len(value) < 40:
            value += chr(ch).lower()
            err = ""


def confirm_erase_modal(stdscr: "curses.window", disk: DiskInfo) -> bool:
    choice = 0  # 0 = 취소, 1 = 초기화 후 설치
    while True:
        h, w = stdscr.getmaxyx()
        bw = min(66, w - 4)
        bh = 10
        by = max(2, (h - bh) // 2)
        bx = max(2, (w - bw) // 2)
        draw_box(stdscr, by, bx, bh, bw, "디스크 초기화 확인")
        safe_addstr(stdscr, by + 2, bx + 3, f"대상: {disk.device} ({disk.size_label}, {disk.model[:20]})", curses.color_pair(3) | curses.A_BOLD)
        safe_addstr(stdscr, by + 4, bx + 3, "선택한 디스크의 모든 데이터가 영구 삭제됩니다.", curses.color_pair(5) | curses.A_BOLD)
        c_attr = (curses.color_pair(2) | curses.A_BOLD) if choice == 0 else curses.color_pair(1)
        y_attr = (curses.color_pair(5) | curses.A_REVERSE | curses.A_BOLD) if choice == 1 else curses.color_pair(1)
        safe_addstr(stdscr, by + 7, bx + 6, "[ 취소 ]", c_attr)
        safe_addstr(stdscr, by + 7, bx + 22, "[ 초기화 후 설치 ]", y_attr)
        stdscr.refresh()
        ch = stdscr.getch()
        if ch in (27, ord("n"), ord("N")):
            return False
        if ch in (curses.KEY_LEFT, curses.KEY_RIGHT, 9, curses.KEY_UP, curses.KEY_DOWN):
            choice = 1 - choice
        elif ch in (10, 13, curses.KEY_ENTER):
            return choice == 1


def screen_options(stdscr: "curses.window", disk: DiskInfo, rootfs: str, hostname: str) -> Tuple[str, str, str]:
    focus = 3  # 기본 포커스를 [ SatronixOS 설치 시작 ]에 둠
    while True:
        top, left, bh, bw = draw_chrome(
            stdscr, 1, "위/아래: 이동   Enter/Space: 변경·실행   Esc: 이전"
        )
        safe_addstr(stdscr, top, left, "설치할 디스크와 기본 구성을 확인하세요:", curses.color_pair(1))
        box_y = top + 2
        draw_box(stdscr, box_y, left, 11, bw, "설치 설정 요약")

        safe_addstr(stdscr, box_y + 2, left + 3, f"대상 디스크  : {disk.device} ({disk.size_label}, {disk.model[:22]})", curses.color_pair(1))
        safe_addstr(stdscr, box_y + 3, left + 3, "파티션 구성  : GPT UEFI (512 MB EFI + 루트)", curses.color_pair(4))
        safe_addstr(stdscr, box_y + 4, left + 3, "네트워크     : 자동 DHCP + mDNS (.local) + 자동 콘솔", curses.color_pair(4))

        fs_label = f"파일 시스템  : < {rootfs} >  (Enter로 ext4/btrfs 전환)"
        host_label = f"호스트명     : {hostname}  (Enter로 변경)"
        safe_addstr(stdscr, box_y + 6, left + 3, fs_label, (curses.color_pair(2) | curses.A_BOLD) if focus == 0 else curses.color_pair(1))
        safe_addstr(stdscr, box_y + 7, left + 3, host_label, (curses.color_pair(2) | curses.A_BOLD) if focus == 1 else curses.color_pair(1))

        back_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 2 else curses.color_pair(1)
        inst_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 3 else curses.color_pair(3) | curses.A_BOLD
        btn_y = box_y + 9
        safe_addstr(stdscr, btn_y, left + 3, "[ 이전 ]", back_attr)
        safe_addstr(stdscr, btn_y, left + 16, "[ SatronixOS 설치 시작 ]", inst_attr)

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
        top, left, bh, bw = draw_chrome(stdscr, 2, "SatronixOS 설치 중 — 전원을 끄지 마세요...")
        box_y = top + 1
        draw_box(stdscr, box_y, left, max(12, bh - 2), bw, f"{disk.device} ({rootfs}) 설치 진행")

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
            top, left, bh, bw = draw_chrome(stdscr, 2, "설치 오류 발생 — Enter: 다시 시도   Q: 복구 셸")
            draw_box(stdscr, top + 1, left, 10, bw, "설치 오류")
            safe_addstr(stdscr, top + 3, left + 3, str(exc), curses.color_pair(5) | curses.A_BOLD)
            safe_addstr(stdscr, top + 6, left + 3, "Enter를 누르면 설정 화면으로 돌아가며, Q를 누르면 셸로 나갑니다.", curses.color_pair(1))
            stdscr.refresh()
            ch = stdscr.getch()
            if ch in (ord("q"), ord("Q")):
                return "shell"
            if ch in (10, 13, curses.KEY_ENTER):
                return "retry"

    focus = 0  # 0 = 지금 재부팅, 1 = 셸로 나가기
    while True:
        top, left, bh, bw = draw_chrome(stdscr, 2, "설치 완료!   왼쪽/오른쪽: 선택   Enter: 실행")
        draw_box(stdscr, top + 1, left, 12, bw, "SatronixOS 설치 완료")
        safe_addstr(stdscr, top + 3, left + 3, "SatronixOS Developer 0.2.0-dev 설치가 완료되었습니다.", curses.color_pair(3) | curses.A_BOLD)
        safe_addstr(stdscr, top + 5, left + 3, "1. 설치 USB/CD를 제거하거나 디스크 우선 부팅 상태에서 재부팅하세요.", curses.color_pair(1))
        safe_addstr(stdscr, top + 6, left + 3, f"2. 재부팅 후 http://{hostname}.local:8080 (admin / admin) 로 접속하세요.", curses.color_pair(1))
        r_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 0 else curses.color_pair(1)
        s_attr = (curses.color_pair(2) | curses.A_BOLD) if focus == 1 else curses.color_pair(1)
        safe_addstr(stdscr, top + 9, left + 3, "[ 지금 재부팅 ]", r_attr)
        safe_addstr(stdscr, top + 9, left + 24, "[ 복구 셸로 나가기 ]", s_attr)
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
        sys.stderr.write("satronix-installer는 root 권한으로 실행해야 합니다.\n")
        return 1
    if not os.path.exists(SQUASHFS_PATH):
        sys.stderr.write(f"라이브 시스템 이미지를 찾을 수 없습니다: {SQUASHFS_PATH}\n")
        return 1
    if not os.path.isdir("/sys/firmware/efi"):
        sys.stderr.write("UEFI 부팅 모드만 지원됩니다.\n")
        return 1

    action = curses.wrapper(run_tui)
    if action == "reboot":
        subprocess.run(["systemctl", "reboot"], check=False)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
