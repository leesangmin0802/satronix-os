#!/bin/sh
# SatronixOS boot-time hardware & software verification banner.
set -u

LANG_MODE="ko"
URL_ONLY=0
for arg in "$@"; do
    case "$arg" in
        --ascii|--en) LANG_MODE="en" ;;
        --ko) LANG_MODE="ko" ;;
        --url) URL_ONLY=1 ;;
    esac
done

C_RESET='\033[0m'
C_BOLD='\033[1m'
C_GREEN='\033[1;32m'
C_YELLOW='\033[1;33m'
C_RED='\033[1;31m'
C_CYAN='\033[1;36m'
C_DIM='\033[2m'

t_check() {
    if [ "$LANG_MODE" = "ko" ]; then printf '  [ 점검 ] %s' "$1"; else printf '  [CHECK] %s' "$1"; fi
}
t_ok() {
    if [ "$LANG_MODE" = "ko" ]; then
        printf '\r\033[K  %b[ 확인 ]%b %s\n' "$C_GREEN" "$C_RESET" "$1"
    else
        printf '\r\033[K  %b[  OK  ]%b %s\n' "$C_GREEN" "$C_RESET" "$1"
    fi
}
t_warn() {
    if [ "$LANG_MODE" = "ko" ]; then
        printf '\r\033[K  %b[ 주의 ]%b %s\n' "$C_YELLOW" "$C_RESET" "$1"
    else
        printf '\r\033[K  %b[ WARN ]%b %s\n' "$C_YELLOW" "$C_RESET" "$1"
    fi
}
t_fail() {
    if [ "$LANG_MODE" = "ko" ]; then
        printf '\r\033[K  %b[ 실패 ]%b %s\n' "$C_RED" "$C_RESET" "$1"
    else
        printf '\r\033[K  %b[ FAIL ]%b %s\n' "$C_RED" "$C_RESET" "$1"
    fi
}

failures=0
host=$(hostname 2>/dev/null || echo "satronix")

get_lan_ip() {
    v4=$(ip -4 -o addr show scope global 2>/dev/null | awk '$2 !~ /^(lo|docker|veth|br-|virbr)/ {split($4, a, "/"); print a[1]; exit}' || true)
    if [ -z "$v4" ]; then
        v4=$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && $i !~ /^127\./) {print $i; exit}}' || true)
    fi
    printf '%s' "$v4"
}

get_web_proto_port() {
    p_proto="http"
    p_port="8080"
    if [ -r /etc/satronix/tls/config.json ] && grep -q '"enabled":true' /etc/satronix/tls/config.json 2>/dev/null; then
        p_proto="https"
        parsed=$(sed -n 's/.*"httpsPort":\([0-9]*\).*/\1/p' /etc/satronix/tls/config.json 2>/dev/null | head -n 1)
        [ -n "$parsed" ] && p_port="$parsed"
    fi
    printf '%s|%s' "$p_proto" "$p_port"
}

if [ "$URL_ONLY" -eq 1 ]; then
    cur_ip=$(get_lan_ip)
    pp=$(get_web_proto_port)
    printf '%s|%s|%s\n' "$pp" "$cur_ip" "$host"
    exit 0
fi

printf '\n%b' "$C_CYAN"
if [ "$LANG_MODE" = "ko" ]; then
    printf '  SatronixOS Developer 0.2.0-dev 하드웨어 · 소프트웨어 부팅 점검\n'
else
    printf '  SatronixOS Developer 0.2.0-dev Hardware & Software Boot Check\n'
fi
printf '%b  ----------------------------------------------------------------------%b\n' "$C_DIM" "$C_RESET"

# --- Hardware Checks ---
if [ "$LANG_MODE" = "ko" ]; then
    printf '  %b[하드웨어 점검]%b\n' "$C_BOLD" "$C_RESET"
else
    printf '  %b[Hardware Check]%b\n' "$C_BOLD" "$C_RESET"
fi

# 1. CPU, Architecture & Thermal
t_check "$([ "$LANG_MODE" = "ko" ] && echo "CPU · 아키텍처 확인 중..." || echo "Checking CPU & architecture...")"
arch=$(uname -m 2>/dev/null || echo "unknown")
cores=$(nproc 2>/dev/null || echo "1")
temp_note=""
if [ -r /sys/class/thermal/thermal_zone0/temp ]; then
    raw_t=$(cat /sys/class/thermal/thermal_zone0/temp 2>/dev/null || echo "")
    if [ -n "$raw_t" ] && [ "$raw_t" -gt 0 ] 2>/dev/null; then
        temp_c=$((raw_t / 1000))
        temp_note=" / ${temp_c}C"
    fi
fi
if [ "$cores" -ge 1 ] 2>/dev/null; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "CPU 및 아키텍처: ${cores}코어 (${arch}${temp_note})"
    else
        t_ok "CPU & Architecture: ${cores} core(s) (${arch}${temp_note})"
    fi
else
    failures=$((failures + 1))
    t_fail "$([ "$LANG_MODE" = "ko" ] && echo "CPU 정보를 읽지 못했습니다" || echo "Unable to read CPU info")"
fi

# 2. Memory (RAM)
t_check "$([ "$LANG_MODE" = "ko" ] && echo "시스템 메모리(RAM) 확인 중..." || echo "Checking system memory (RAM)...")"
mem_total_mb=0
mem_avail_mb=0
if [ -r /proc/meminfo ]; then
    mem_total_mb=$(awk '/^MemTotal:/ {printf "%d", $2/1024}' /proc/meminfo 2>/dev/null || echo 0)
    mem_avail_mb=$(awk '/^MemAvailable:/ {printf "%d", $2/1024}' /proc/meminfo 2>/dev/null || echo 0)
fi
if [ "$mem_total_mb" -gt 0 ] 2>/dev/null; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "시스템 메모리: ${mem_total_mb} MB (가용 ${mem_avail_mb} MB)"
    else
        t_ok "System Memory: ${mem_total_mb} MB (${mem_avail_mb} MB available)"
    fi
else
    failures=$((failures + 1))
    t_fail "$([ "$LANG_MODE" = "ko" ] && echo "메모리 정보를 읽지 못했습니다" || echo "Unable to read memory info")"
fi

# 3. Storage Disks, Root & EFI Mounts
t_check "$([ "$LANG_MODE" = "ko" ] && echo "저장 장치 및 마운트 확인 중..." || echo "Checking storage disks & mounts...")"
disk_count=$(lsblk -dn -o NAME,TYPE 2>/dev/null | awk '$2=="disk" && $1 !~ /^(loop|ram|zram|sr)/{c++} END{print c+0}')
root_fs=$(findmnt -n -o FSTYPE / 2>/dev/null || echo "")
root_free=$(df -BM --output=avail / 2>/dev/null | tail -n 1 | tr -d ' ')
efi_fs=$(findmnt -n -o FSTYPE /boot/efi 2>/dev/null || echo "")
if [ -n "$root_fs" ]; then
    if [ -n "$efi_fs" ]; then
        if [ "$LANG_MODE" = "ko" ]; then
            t_ok "저장 장치: 디스크 ${disk_count}개, 루트(${root_fs}, 여유 ${root_free:-?}) / EFI(${efi_fs}) 정상"
        else
            t_ok "Storage: ${disk_count} disk(s), root(${root_fs}, ${root_free:-?} free) & EFI(${efi_fs}) OK"
        fi
    else
        t_warn "$([ "$LANG_MODE" = "ko" ] && echo "저장 장치: 디스크 ${disk_count}개, 루트(${root_fs}) 정상 (/boot/efi 미마운트)" || echo "Storage: ${disk_count} disk(s), root(${root_fs}) OK (/boot/efi missing)")"
    fi
else
    failures=$((failures + 1))
    t_fail "$([ "$LANG_MODE" = "ko" ] && echo "루트 파일 시스템 마운트를 확인하지 못했습니다" || echo "Root filesystem check failed")"
fi

# 4. SMART Health, RAID & Managed Volumes
t_check "$([ "$LANG_MODE" = "ko" ] && echo "디스크 SMART · RAID · 볼륨 상태 확인 중..." || echo "Checking SMART, RAID & managed volumes...")"
smart_checked=0
smart_failed=0
if command -v smartctl >/dev/null 2>&1; then
    for d in $(lsblk -dn -o NAME,TYPE 2>/dev/null | awk '$2=="disk" && $1 !~ /^(loop|ram|zram|sr)/{print "/dev/"$1}'); do
        out=$(smartctl -H -n standby "$d" 2>/dev/null || true)
        if printf '%s' "$out" | grep -qiE 'PASSED|OK'; then
            smart_checked=$((smart_checked + 1))
        elif printf '%s' "$out" | grep -qi 'FAILED'; then
            smart_checked=$((smart_checked + 1))
            smart_failed=$((smart_failed + 1))
        fi
    done
fi
vol_count=0
if [ -d /srv/satronix/volumes ]; then
    vol_count=$(find /srv/satronix/volumes -mindepth 1 -maxdepth 1 -type d 2>/dev/null | wc -l | tr -d ' ')
fi
raid_count=$(awk '/^md[0-9]+/{c++} END{print c+0}' /proc/mdstat 2>/dev/null || echo 0)
if [ "$smart_failed" -gt 0 ]; then
    failures=$((failures + 1))
    t_fail "$([ "$LANG_MODE" = "ko" ] && echo "SMART 이상 감지 ${smart_failed}개 (웹 UI 디스크 관리에서 즉시 확인하세요)" || echo "SMART failure detected on ${smart_failed} disk(s)")"
else
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "디스크 건전성: SMART 정상 ${smart_checked}개 · RAID ${raid_count}개 · 관리 볼륨 ${vol_count}개"
    else
        t_ok "Disk Health: ${smart_checked} SMART OK, ${raid_count} RAID array(s), ${vol_count} managed volume(s)"
    fi
fi

# 5. Network Interface, Speed, Gateway & IP
t_check "$([ "$LANG_MODE" = "ko" ] && echo "네트워크 링크 및 IPv4 할당 확인 중..." || echo "Checking network link & IPv4...")"
has_nic=$(ls /sys/class/net 2>/dev/null | grep -vE '^(lo|docker|veth|br-|virbr)' | head -n 1 || true)
ip_addr=$(get_lan_ip)
attempt=0
while [ -z "$ip_addr" ] && [ -n "$has_nic" ] && [ "$attempt" -lt 15 ]; do
    attempt=$((attempt + 1))
    sleep 1
    ip_addr=$(get_lan_ip)
done
nic_up=$(ls /sys/class/net 2>/dev/null | grep -v '^lo$' | while read -r n; do
    if [ -r "/sys/class/net/$n/operstate" ] && [ "$(cat "/sys/class/net/$n/operstate" 2>/dev/null)" = "up" ]; then
        printf '%s' "$n"
        break
    fi
done)
nic_speed=""
if [ -n "$nic_up" ] && [ -r "/sys/class/net/${nic_up}/speed" ]; then
    spd=$(cat "/sys/class/net/${nic_up}/speed" 2>/dev/null || echo "")
    if [ -n "$spd" ] && [ "$spd" -gt 0 ] 2>/dev/null; then
        nic_speed=" ${spd}Mbps"
    fi
fi
gw=$(ip route show default 2>/dev/null | awk '/default/{print $3; exit}' || true)
if [ -n "$ip_addr" ]; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "네트워크: ${nic_up:-link}${nic_speed} (${ip_addr}, GW ${gw:--}, ${host}.local)"
    else
        t_ok "Network: ${nic_up:-link}${nic_speed} (${ip_addr}, GW ${gw:--}, ${host}.local)"
    fi
else
    t_warn "$([ "$LANG_MODE" = "ko" ] && echo "네트워크: IPv4 미할당 (DHCP 또는 케이블 연결 확인 필요)" || echo "Network: no IPv4 assigned yet")"
fi

# --- Software & Service Checks ---
if [ "$LANG_MODE" = "ko" ]; then
    printf '\n  %b[소프트웨어 · 서비스 점검]%b\n' "$C_BOLD" "$C_RESET"
else
    printf '\n  %b[Software & Service Check]%b\n' "$C_BOLD" "$C_RESET"
fi

# 6. OS, Kernel & Core Tools
t_check "$([ "$LANG_MODE" = "ko" ] && echo "OS 커널 및 필수 시스템 도구 확인 중..." || echo "Checking OS kernel & system tools...")"
os_ver=$(awk -F= '/^PRETTY_NAME=/{gsub(/"/,"",$2); print $2}' /etc/os-release 2>/dev/null || echo "Debian 13")
kernel=$(uname -r 2>/dev/null || echo "-")
missing_tools=""
for bin in btrfs mdadm smbd nft smartctl restic netplan avahi-daemon lynis debsecan; do
    if ! command -v "$bin" >/dev/null 2>&1; then
        missing_tools="${missing_tools} ${bin}"
    fi
done
if [ -z "$missing_tools" ]; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "OS 및 필수 도구: ${os_ver} (${kernel}) · 전체 도구 정상"
    else
        t_ok "OS & Tools: ${os_ver} (${kernel}) - all required tools present"
    fi
else
    t_warn "$([ "$LANG_MODE" = "ko" ] && echo "누락된 시스템 도구:${missing_tools}" || echo "Missing tools:${missing_tools}")"
fi

# 7. SatronixOS Core Daemons, Socket & Web API Health
t_check "$([ "$LANG_MODE" = "ko" ] && echo "SatronixOS 데몬 · 소켓 · 웹 API 점검 중..." || echo "Checking SatronixOS daemons, socket & API...")"
api_ok=false
attempt=0
while [ "$attempt" -lt 10 ]; do
    if systemctl is-active --quiet satronix-agent.service 2>/dev/null && \
       [ -S /run/satronix-agent/agent.sock ] && \
       systemctl is-active --quiet satronix-api.service 2>/dev/null && \
       curl -fsS --max-time 2 http://127.0.0.1:8080/api/health >/dev/null 2>&1; then
        api_ok=true
        break
    fi
    attempt=$((attempt + 1))
    sleep 1
done
mdns_state="OFF"
if systemctl is-active --quiet avahi-daemon.service 2>/dev/null; then
    mdns_state="ON"
fi
if [ "$api_ok" = true ]; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "핵심 데몬: agent · api(8080) · Unix소켓 · mDNS(${mdns_state}) 정상"
    else
        t_ok "Core Services: agent, api(8080), Unix socket, mDNS(${mdns_state}) OK"
    fi
else
    failures=$((failures + 1))
    t_fail "$([ "$LANG_MODE" = "ko" ] && echo "SatronixOS API/Agent 응답 실패 (systemctl status satronix-api 확인)" || echo "SatronixOS API/Agent health check failed")"
fi

# 8. Security, Firewall, SSH & Time Sync
t_check "$([ "$LANG_MODE" = "ko" ] && echo "방화벽 · HTTPS · SSH · 시간 동기화 점검 중..." || echo "Checking firewall, HTTPS, SSH & time sync...")"
fw_state="OFF"
if command -v nft >/dev/null 2>&1 && nft list table inet satronix_firewall >/dev/null 2>&1; then
    fw_state="ON"
fi
pp_info=$(get_web_proto_port)
web_proto=${pp_info%%|*}
web_port=${pp_info#*|}
[ "$web_proto" = "https" ] && tls_state="HTTPS" || tls_state="HTTP"
ssh_state=$(systemctl is-active ssh.service 2>/dev/null || echo "inactive")
ntp_sync=$(timedatectl show -p NTPSynchronized --value 2>/dev/null || echo "no")
if [ "$LANG_MODE" = "ko" ]; then
    t_ok "보안 및 시간: 방화벽(${fw_state}) · ${tls_state} · SSH(${ssh_state}) · NTP(${ntp_sync})"
else
    t_ok "Security & Time: Firewall(${fw_state}), ${tls_state}, SSH(${ssh_state}), NTP(${ntp_sync})"
fi

printf '%b  ----------------------------------------------------------------------%b\n' "$C_DIM" "$C_RESET"
if [ "$failures" -eq 0 ]; then
    printf '  %b' "$C_GREEN"
    if [ "$LANG_MODE" = "ko" ]; then
        printf '[ 부팅 성공 ] SatronixOS 하드웨어 및 소프트웨어 점검 통과! 서버가 준비되었습니다.'
    else
        printf '[ BOOT OK ] All SatronixOS hardware & software checks passed. Server ready.'
    fi
    printf '%b\n' "$C_RESET"
    if [ -n "$ip_addr" ]; then
        if [ "$LANG_MODE" = "ko" ]; then
            printf '  웹 브라우저에서 아래 주소로 접속해 서버를 관리하세요:\n'
            printf '    -> %b%s://%s:%s%b  (또는 %b%s://%s.local:%s%b)\n\n' "$C_BOLD" "$web_proto" "$ip_addr" "$web_port" "$C_RESET" "$C_BOLD" "$web_proto" "$host" "$web_port" "$C_RESET"
        else
            printf '  Open the Web UI in your browser to manage this server:\n'
            printf '    -> %b%s://%s:%s%b  (or %b%s://%s.local:%s%b)\n\n' "$C_BOLD" "$web_proto" "$ip_addr" "$web_port" "$C_RESET" "$C_BOLD" "$web_proto" "$host" "$web_port" "$C_RESET"
        fi
    else
        if [ "$LANG_MODE" = "ko" ]; then
            printf '  네트워크 연결 후 %b%s://%s.local:%s%b 주소로 웹 UI에 접속하세요.\n\n' "$C_BOLD" "$web_proto" "$host" "$web_port" "$C_RESET"
        else
            printf '  Once connected, open %b%s://%s.local:%s%b in your browser.\n\n' "$C_BOLD" "$web_proto" "$host" "$web_port" "$C_RESET"
        fi
    fi
else
    printf '  %b' "$C_YELLOW"
    if [ "$LANG_MODE" = "ko" ]; then
        printf '[ 경고 ] 부팅 점검 중 %d건의 오류가 감지되었습니다. 아래 로그를 확인하세요.' "$failures"
    else
        printf '[ WARN ] %d check failure(s) detected during boot.' "$failures"
    fi
    printf '%b\n\n' "$C_RESET"
fi
