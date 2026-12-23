# SatronixOS tty1 autologin boot verification, Web UI guide, and 10-second security console lock.
if [ -n "${PS1:-}" ] && [ "$(id -u 2>/dev/null || echo 1)" -eq 0 ]; then
    cur_tty=$(tty 2>/dev/null || true)
    if [ "$cur_tty" = "/dev/tty1" ] && [ -f /etc/systemd/system/getty@tty1.service.d/autologin.conf ]; then
        if [ -f /run/satronix-boot-checked ]; then
            if [ -x /usr/bin/satronix-boot-check ]; then
                (
                    info=$(/usr/bin/satronix-boot-check --url 2>/dev/null || true)
                    IFS='|' read -r proto port ip_now host_now <<EOF
${info:-http|8080||satronix}
EOF
                    printf '\n  SatronixOS Developer (%s)\n' "${host_now:-satronix}"
                    if [ -n "$ip_now" ]; then
                        printf '  Web UI : %s://%s:%s  (%s://%s.local:%s)\n\n' "$proto" "$ip_now" "$port" "$proto" "${host_now:-satronix}" "$port"
                    else
                        printf '  Web UI : DHCP pending  (%s://%s.local:%s)\n\n' "$proto" "${host_now:-satronix}" "$port"
                    fi
                ) >/dev/tty1 2>/dev/null || true
            fi
            exec /bin/login </dev/tty1 >/dev/tty1 2>&1
        fi
        if [ -z "${SATRONIX_CONSOLE_ACTIVE:-}" ] && [ -x /usr/bin/satronix-boot-check ]; then
            export SATRONIX_CONSOLE_ACTIVE=1
            touch /run/satronix-boot-checked
            rc=0
            if [ -e /dev/fb0 ] && command -v fbterm >/dev/null 2>&1; then
                fbterm -n "DejaVu Sans Mono,Unifont" -s 16 --font-width=8 --font-height=16 -- /bin/sh -c '
                    [ -x /etc/update-motd.d/10-satronix ] && /etc/update-motd.d/10-satronix --art
                    TERM=linux LANG=C.UTF-8 LC_ALL=C.UTF-8 /usr/bin/satronix-boot-check --ko
                    info=$(/usr/bin/satronix-boot-check --url 2>/dev/null || true)
                    IFS="|" read -r proto port ip_now host_now <<EOF
${info:-http|8080||satronix}
EOF
                    if [ -n "$ip_now" ]; then
                        printf "  현재 접속 IP : \033[1;36m%s://%s:%s\033[0m  (또는 %s://%s.local:%s)\n" "$proto" "$ip_now" "$port" "$proto" "${host_now:-satronix}" "$port"
                    else
                        printf "  현재 접속 IP : IPv4 할당 대기 중 (%s://%s.local:%s)\n" "$proto" "${host_now:-satronix}" "$port"
                    fi
                    echo ""
                    keep=0
                    sec=10
                    while [ "$sec" -gt 0 ]; do
                        printf "\r\033[K  보안을 위해 %2d초 후 터미널을 닫고 화면을 끕니다. (유지하려면 아무 키나 누르세요)" "$sec"
                        if bash -c "read -rsn1 -t 1" </dev/tty; then
                            keep=1
                            break
                        fi
                        sec=$((sec - 1))
                    done
                    printf "\r\033[K"
                    if [ "$keep" -eq 1 ]; then
                        echo "  터미널 세션을 유지합니다."
                        echo ""
                        exec /bin/bash -i
                    fi
                    exit 42
                ' || rc=$?
            else
                [ -x /etc/update-motd.d/10-satronix ] && /etc/update-motd.d/10-satronix --art
                /usr/bin/satronix-boot-check --ascii
                info=$(/usr/bin/satronix-boot-check --url 2>/dev/null || true)
                IFS='|' read -r proto port ip_now host_now <<EOF
${info:-http|8080||satronix}
EOF
                if [ -n "$ip_now" ]; then
                    echo "  Open Web UI: ${proto}://${ip_now}:${port}  (${proto}://${host_now:-satronix}.local:${port})"
                else
                    echo "  Open Web UI: ${proto}://${host_now:-satronix}.local:${port} (DHCP pending)"
                fi
                keep=0
                sec=10
                while [ "$sec" -gt 0 ]; do
                    printf "\r  Locking console & blanking screen in %2ds (press any key to keep shell)..." "$sec"
                    if bash -c "read -rsn1 -t 1" </dev/tty1; then
                        keep=1
                        break
                    fi
                    sec=$((sec - 1))
                done
                printf "\r\n"
                if [ "$keep" -eq 1 ]; then
                    return 0 2>/dev/null || true
                fi
                rc=42
            fi

            if [ "$rc" -eq 42 ]; then
                printf '\033[H\033[2J\033[3J\033[?25l' >/dev/tty1 2>/dev/null || true
                setterm --blank force </dev/tty1 >/dev/tty1 2>/dev/null || true
                [ -w /sys/class/graphics/fb0/blank ] && printf '1' > /sys/class/graphics/fb0/blank 2>/dev/null || true
                bash -c 'read -rsn1' </dev/tty1 >/dev/null 2>&1 || true
                [ -w /sys/class/graphics/fb0/blank ] && printf '0' > /sys/class/graphics/fb0/blank 2>/dev/null || true
                setterm --blank poke </dev/tty1 >/dev/tty1 2>/dev/null || true
                printf '\033[?25h\033[H\033[2J' >/dev/tty1 2>/dev/null || true
            fi
            (
                info=$(/usr/bin/satronix-boot-check --url 2>/dev/null || true)
                IFS='|' read -r proto port ip_now host_now <<EOF
${info:-http|8080||satronix}
EOF
                printf '\n  SatronixOS Developer (%s)\n' "${host_now:-satronix}"
                if [ -n "$ip_now" ]; then
                    printf '  Web UI : %s://%s:%s  (%s://%s.local:%s)\n\n' "$proto" "$ip_now" "$port" "$proto" "${host_now:-satronix}" "$port"
                else
                    printf '  Web UI : DHCP pending  (%s://%s.local:%s)\n\n' "$proto" "${host_now:-satronix}" "$port"
                fi
            ) >/dev/tty1 2>/dev/null || true
            exec /bin/login </dev/tty1 >/dev/tty1 2>&1
        fi
    fi
fi
