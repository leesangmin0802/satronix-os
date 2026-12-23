#!/bin/sh
# SatronixOS boot-time hardware and core service verification banner.
set -u

LANG_MODE="ko"
for arg in "$@"; do
    case "$arg" in
        --ascii|--en) LANG_MODE="en" ;;
        --ko) LANG_MODE="ko" ;;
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
        printf '\r  %b[ 확인 ]%b %s\n' "$C_GREEN" "$C_RESET" "$1"
    else
        printf '\r  %b[  OK  ]%b %s\n' "$C_GREEN" "$C_RESET" "$1"
    fi
}
t_warn() {
    if [ "$LANG_MODE" = "ko" ]; then
        printf '\r  %b[ 주의 ]%b %s\n' "$C_YELLOW" "$C_RESET" "$1"
    else
        printf '\r  %b[ WARN ]%b %s\n' "$C_YELLOW" "$C_RESET" "$1"
    fi
}
t_fail() {
    if [ "$LANG_MODE" = "ko" ]; then
        printf '\r  %b[ 실패 ]%b %s\n' "$C_RED" "$C_RESET" "$1"
    else
        printf '\r  %b[ FAIL ]%b %s\n' "$C_RED" "$C_RESET" "$1"
    fi
}

failures=0
host=$(hostname 2>/dev/null || echo "satronix")

printf '\n%b' "$C_CYAN"
if [ "$LANG_MODE" = "ko" ]; then
    printf '  SatronixOS Developer 0.1.0-dev 하드웨어 · 시스템 점검\n'
else
    printf '  SatronixOS Developer 0.1.0-dev Hardware & System Check\n'
fi
printf '%b  ----------------------------------------------------------------------%b\n' "$C_DIM" "$C_RESET"

# 1. CPU & Architecture
if [ "$LANG_MODE" = "ko" ]; then
    t_check "CPU 및 아키텍처 확인 중..."
else
    t_check "Checking CPU and architecture..."
fi
arch=$(uname -m 2>/dev/null || echo "unknown")
cores=$(nproc 2>/dev/null || echo "1")
if [ "$cores" -ge 1 ] 2>/dev/null; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "CPU 및 아키텍처: ${cores}코어 (${arch})"
    else
        t_ok "CPU & Architecture: ${cores} core(s) (${arch})"
    fi
else
    failures=$((failures + 1))
    if [ "$LANG_MODE" = "ko" ]; then
        t_fail "CPU 코어 정보를 읽지 못했습니다 (${arch})"
    else
        t_fail "Unable to read CPU count (${arch})"
    fi
fi

# 2. Memory (RAM)
if [ "$LANG_MODE" = "ko" ]; then
    t_check "시스템 메모리(RAM) 확인 중..."
else
    t_check "Checking system memory (RAM)..."
fi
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
    if [ "$LANG_MODE" = "ko" ]; then
        t_fail "시스템 메모리 정보를 읽을 수 없습니다"
    else
        t_fail "Unable to read system memory"
    fi
fi

# 3. Storage disks & mounts
if [ "$LANG_MODE" = "ko" ]; then
    t_check "저장 장치 및 파일 시스템 마운트 확인 중..."
else
    t_check "Checking storage disks and mounts..."
fi
disk_count=$(lsblk -dn -o NAME,TYPE 2>/dev/null | awk '$2=="disk" && $1 !~ /^(loop|ram|zram|sr)/{c++} END{print c+0}')
root_fs=$(findmnt -n -o FSTYPE / 2>/dev/null || echo "")
efi_fs=$(findmnt -n -o FSTYPE /boot/efi 2>/dev/null || echo "")
if [ -n "$root_fs" ]; then
    if [ -n "$efi_fs" ]; then
        if [ "$LANG_MODE" = "ko" ]; then
            t_ok "저장 장치: 디스크 ${disk_count}개 감지, 루트(${root_fs}) · EFI(${efi_fs}) 정상"
        else
            t_ok "Storage: ${disk_count} disk(s), root(${root_fs}) & EFI(${efi_fs}) mounted"
        fi
    else
        if [ "$LANG_MODE" = "ko" ]; then
            t_warn "저장 장치: 디스크 ${disk_count}개, 루트(${root_fs}) 정상 (/boot/efi 미마운트)"
        else
            t_warn "Storage: ${disk_count} disk(s), root(${root_fs}) OK (/boot/efi not mounted)"
        fi
    fi
else
    failures=$((failures + 1))
    if [ "$LANG_MODE" = "ko" ]; then
        t_fail "루트 파일 시스템 마운트를 확인할 수 없습니다"
    else
        t_fail "Root filesystem mount check failed"
    fi
fi

# 4. Network & IP assignment (wait briefly for DHCP on fresh boot)
if [ "$LANG_MODE" = "ko" ]; then
    t_check "네트워크 연결 및 IP 주소 확인 중..."
else
    t_check "Checking network link and IP address..."
fi
ip_addr=""
attempt=0
while [ "$attempt" -lt 8 ]; do
    ip_addr=$(hostname -I 2>/dev/null | awk '{print $1}' || true)
    if [ -n "$ip_addr" ]; then
        break
    fi
    attempt=$((attempt + 1))
    sleep 1
done
nic_up=$(ls /sys/class/net 2>/dev/null | grep -v '^lo$' | while read -r n; do
    if [ -r "/sys/class/net/$n/operstate" ] && [ "$(cat "/sys/class/net/$n/operstate" 2>/dev/null)" = "up" ]; then
        printf '%s' "$n"
        break
    fi
done)
if [ -n "$ip_addr" ]; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "네트워크: ${nic_up:-link} 연결됨 (${ip_addr} / ${host}.local)"
    else
        t_ok "Network: ${nic_up:-link} UP (${ip_addr} / ${host}.local)"
    fi
else
    if [ "$LANG_MODE" = "ko" ]; then
        t_warn "네트워크: IPv4 주소 미할당 (DHCP 대기 또는 케이블 확인 필요)"
    else
        t_warn "Network: no IPv4 address assigned yet"
    fi
fi

# 5. SatronixOS agent & API health
if [ "$LANG_MODE" = "ko" ]; then
    t_check "SatronixOS 핵심 서비스 및 API 상태 점검 중..."
else
    t_check "Checking SatronixOS agent and web API..."
fi
api_ok=false
attempt=0
while [ "$attempt" -lt 10 ]; do
    if systemctl is-active --quiet satronix-agent.service 2>/dev/null && \
       systemctl is-active --quiet satronix-api.service 2>/dev/null && \
       curl -fsS --max-time 2 http://127.0.0.1:8080/api/health >/dev/null 2>&1; then
        api_ok=true
        break
    fi
    attempt=$((attempt + 1))
    sleep 1
done
if [ "$api_ok" = true ]; then
    if [ "$LANG_MODE" = "ko" ]; then
        t_ok "핵심 서비스: satronix-agent · satronix-api 응답 정상 (포트 8080)"
    else
        t_ok "Core Services: satronix-agent & satronix-api healthy (port 8080)"
    fi
else
    failures=$((failures + 1))
    if [ "$LANG_MODE" = "ko" ]; then
        t_fail "핵심 서비스 응답 확인 실패 (systemctl status satronix-api 확인)"
    else
        t_fail "Core service health check failed (check systemctl status satronix-api)"
    fi
fi

printf '%b  ----------------------------------------------------------------------%b\n' "$C_DIM" "$C_RESET"
if [ "$failures" -eq 0 ]; then
    printf '  %b' "$C_GREEN"
    if [ "$LANG_MODE" = "ko" ]; then
        printf '[ 부팅 성공 ] SatronixOS 하드웨어 및 시스템 점검 통과! 서버가 준비되었습니다.'
    else
        printf '[ BOOT OK ] SatronixOS hardware & service check passed. System ready.'
    fi
    printf '%b\n' "$C_RESET"
    if [ -n "$ip_addr" ]; then
        if [ "$LANG_MODE" = "ko" ]; then
            printf '  웹 관리 콘솔: %bhttp://%s:8080%b  (또는 %bhttp://%s.local:8080%b)\n\n' "$C_BOLD" "$ip_addr" "$C_RESET" "$C_BOLD" "$host" "$C_RESET"
        else
            printf '  Web Console: %bhttp://%s:8080%b  (or %bhttp://%s.local:8080%b)\n\n' "$C_BOLD" "$ip_addr" "$C_RESET" "$C_BOLD" "$host" "$C_RESET"
        fi
    fi
else
    printf '  %b' "$C_YELLOW"
    if [ "$LANG_MODE" = "ko" ]; then
        printf '[ 경고 ] 부팅 점검 중 %d건의 오류가 감지되었습니다. 로그를 확인하세요.' "$failures"
    else
        printf '[ WARN ] %d boot check failure(s) detected. Inspect system logs.' "$failures"
    fi
    printf '%b\n\n' "$C_RESET"
fi
