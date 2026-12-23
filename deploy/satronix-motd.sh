#!/bin/sh
# Dynamic Debian SSH login banner (MOTD) for SatronixOS.
set -u

ART_ONLY=0
for arg in "$@"; do
    case "$arg" in
        --art) ART_ONLY=1 ;;
    esac
done

c_reset='\033[0m'
c_bold='\033[1m'
c_cyan='\033[1;36m'
c_green='\033[1;32m'
c_dim='\033[2m'

print_satronix_art() {
    printf '\n%b' "$c_bold"
    cat <<'EOF'
   _   _ _____ _     _     ___  _
  | | | | ____| |   | |   / _ \| |
  | |_| |  _| | |   | |  | | | | |
  |  _  | |___| |___| |__| |_| |_|
  |_| |_|_____|_____|_____\___/(_)
EOF
    printf '%b' "$c_cyan"
    cat <<'EOF'
   ____     _     _____  ____    ___   _   _  ___ __  __    ___   ____
  / ___|   / \   |_   _||  _ \  / _ \ | \ | ||_ _|\ \/ /   / _ \ / ___|
  \___ \  / _ \    | |  | |_) || | | ||  \| | | |  \  /   | | | |\___ \
   ___) |/ ___ \   | |  |  _ < | |_| || |\  | | |  /  \   | |_| | ___) |
  |____//_/   \_\  |_|  |_| \_\ \___/ |_| \_||___|/_/\_\   \___/ |____/
EOF
    printf '%b' "$c_reset"
}

if [ "$ART_ONLY" -eq 1 ]; then
    print_satronix_art
    exit 0
fi

host=$(hostname 2>/dev/null || echo "satronix")
os_name="Debian"
if [ -r /etc/os-release ]; then
    pretty=$(awk -F= '/^PRETTY_NAME=/{gsub(/"/,"",$2); print $2}' /etc/os-release 2>/dev/null)
    [ -n "$pretty" ] && os_name="$pretty"
fi
kernel=$(uname -r 2>/dev/null || echo "-")
arch=$(uname -m 2>/dev/null || echo "-")

uptime_str="-"
if [ -r /proc/uptime ]; then
    up_sec=$(awk '{print int($1)}' /proc/uptime 2>/dev/null)
    if [ -n "$up_sec" ]; then
        days=$((up_sec / 86400))
        hours=$(((up_sec % 86400) / 3600))
        mins=$(((up_sec % 3600) / 60))
        if [ "$days" -gt 0 ]; then
            uptime_str="${days}d ${hours}h ${mins}m"
        else
            uptime_str="${hours}h ${mins}m"
        fi
    fi
fi

load_avg="-"
if [ -r /proc/loadavg ]; then
    load_avg=$(awk '{printf "%s, %s, %s", $1, $2, $3}' /proc/loadavg 2>/dev/null)
fi

mem_line="-"
if [ -r /proc/meminfo ]; then
    mem_line=$(awk '
        /^MemTotal:/ { total = $2 }
        /^MemAvailable:/ { avail = $2 }
        END {
            if (total > 0) {
                used_mb = int((total - avail) / 1024);
                total_mb = int(total / 1024);
                avail_mb = int(avail / 1024);
                pct = int(((total - avail) * 100) / total);
                printf "%d MB / %d MB (%d%% used, %d MB free)", used_mb, total_mb, pct, avail_mb;
            }
        }' /proc/meminfo 2>/dev/null)
fi

first_ip=$(ip -4 -o addr show scope global 2>/dev/null | awk '$2 !~ /^(lo|docker|veth|br-|virbr)/ {split($4, a, "/"); print a[1]; exit}' || true)
if [ -z "$first_ip" ]; then
    first_ip=$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && $i !~ /^127\./) {print $i; exit}}' || true)
fi
[ -z "$first_ip" ] && first_ip="-"

mdns_note=""
if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet avahi-daemon.service 2>/dev/null; then
    mdns_note=" (${host}.local)"
fi

web_proto="http"
web_port="8080"
if [ -r /etc/satronix/tls/config.json ] && grep -q '"enabled":true' /etc/satronix/tls/config.json 2>/dev/null; then
    web_proto="https"
    parsed_port=$(sed -n 's/.*"httpsPort":\([0-9]*\).*/\1/p' /etc/satronix/tls/config.json 2>/dev/null | head -n 1)
    [ -n "$parsed_port" ] && web_port="$parsed_port"
fi
web_url="${web_proto}://${first_ip}:${web_port}"

svc_summary=""
if command -v systemctl >/dev/null 2>&1; then
    for pair in "satronix-api:API" "satronix-agent:Agent" "smbd:SMB" "docker:Docker" "satronix-firewall:FW" "ssh:SSH"; do
        unit=${pair%%:*}
        label=${pair#*:}
        if systemctl is-active --quiet "${unit}.service" 2>/dev/null; then
            svc_summary="${svc_summary} ${label}:${c_green}ON${c_reset}"
        else
            svc_summary="${svc_summary} ${label}:${c_dim}OFF${c_reset}"
        fi
    done
fi

root_df=$(df -BM --output=used,size,pcent / 2>/dev/null | tail -n 1 | awk '{printf "%s / %s (%s)", $1, $2, $3}')
[ -z "$root_df" ] && root_df="-"

raid_summary="none"
if [ -r /proc/mdstat ]; then
    md_devs=$(awk '/^md[0-9]+/{printf "%s(%s) ", $1, $4}' /proc/mdstat 2>/dev/null)
    [ -n "$md_devs" ] && raid_summary=$(printf '%s' "$md_devs" | sed 's/ *$//')
fi

print_satronix_art
printf '\n'
printf '  +----------------------------------------------------------------------+\n'
printf '  | %-13s : %-52s |\n' "Host" "$host"
printf '  | %-13s : %-52s |\n' "OS / Kernel" "${os_name} (${arch})"
printf '  | %-13s : %-52s |\n' "Uptime / Load" "${uptime_str}  |  ${load_avg}"
printf '  | %-13s : %-52s |\n' "Address" "${first_ip}${mdns_note}"
printf '  | %-13s : %-52s |\n' "Web Console" "$web_url"
printf '  | %-13s : %-52s |\n' "Memory" "$mem_line"
printf '  | %-13s : %-52s |\n' "Root / RAID" "${root_df}  |  RAID: ${raid_summary}"
printf '  +----------------------------------------------------------------------+\n'
printf '  Services :%b\n\n' "$svc_summary"
