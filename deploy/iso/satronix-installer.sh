#!/bin/sh
# SatronixOS UEFI interactive Korean TUI installer launcher.
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "satronix-installer는 root 권한으로 실행해야 합니다." >&2
    exit 1
fi

if command -v plymouth >/dev/null 2>&1; then
    plymouth quit --wait 2>/dev/null || true
fi

# Silence kernel console logs so they do not overwrite the fullscreen TUI on tty1.
dmesg -n 1 2>/dev/null || true

export LANG="${LANG:-C.UTF-8}"
export LC_ALL="${LC_ALL:-C.UTF-8}"

if [ -e /dev/fb0 ] && command -v fbterm >/dev/null 2>&1; then
    if fbterm -n "DejaVu Sans Mono,Unifont" -s 16 --font-width=8 --font-height=16 -- /usr/bin/env TERM=linux LANG=C.UTF-8 LC_ALL=C.UTF-8 /usr/bin/python3 /usr/local/sbin/satronix-installer-tui.py "$@"; then
        exit 0
    fi
fi

export TERM="${TERM:-linux}"
exec /usr/bin/python3 /usr/local/sbin/satronix-installer-tui.py "$@"
