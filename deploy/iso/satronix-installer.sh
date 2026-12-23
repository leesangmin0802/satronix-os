#!/bin/sh
# SatronixOS UEFI interactive TUI installer launcher.
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "satronix-installer must be run as root." >&2
    exit 1
fi

# Silence kernel console logs so they do not overwrite the fullscreen TUI on tty1.
dmesg -n 1 2>/dev/null || true

export TERM="${TERM:-linux}"
export LANG="${LANG:-C.UTF-8}"

exec python3 /usr/local/sbin/satronix-installer-tui.py "$@"
