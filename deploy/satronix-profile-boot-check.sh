# Run SatronixOS hardware & system boot check on tty1 autologin consoles.
if [ -n "${PS1:-}" ] && [ "$(id -u 2>/dev/null || echo 1)" -eq 0 ]; then
    cur_tty=$(tty 2>/dev/null || true)
    if [ "$cur_tty" = "/dev/tty1" ] && [ -f /etc/systemd/system/getty@tty1.service.d/autologin.conf ]; then
        if [ -z "${SATRONIX_CONSOLE_ACTIVE:-}" ] && [ -x /usr/bin/satronix-boot-check ]; then
            export SATRONIX_CONSOLE_ACTIVE=1
            if [ -e /dev/fb0 ] && command -v fbterm >/dev/null 2>&1; then
                exec fbterm -n "Unifont,DejaVu Sans Mono" -s 16 -- /bin/sh -c 'TERM=linux LANG=C.UTF-8 LC_ALL=C.UTF-8 /usr/bin/satronix-boot-check --ko && [ -x /etc/update-motd.d/10-satronix ] && /etc/update-motd.d/10-satronix; exec /bin/bash -i'
            else
                /usr/bin/satronix-boot-check --ascii
            fi
        fi
    fi
fi
