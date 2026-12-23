#!/bin/sh
# Install a built release on a Debian 13 test VM. Run this file inside the VM.
set -eu

if [ "$(id -u)" -ne 0 ]; then
    echo "Run the test server installer with sudo." >&2
    exit 1
fi

if [ ! -r /etc/os-release ]; then
    echo "Debian 13 is required." >&2
    exit 1
fi
. /etc/os-release
if [ "${ID:-}" != debian ] || [ "${VERSION_ID:-}" != 13 ]; then
    echo "Debian 13 is required." >&2
    exit 1
fi

source_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ ! -f "$source_dir/satronix-smb.service" ] || [ ! -f "$source_dir/satronix-firewall.service" ] || [ ! -x "$source_dir/satronix-agent" ] || [ ! -f "$source_dir/satronix-agent.service" ] || [ ! -x "$source_dir/satronix-api" ] || [ ! -f "$source_dir/web/index.html" ] || [ ! -f "$source_dir/satronix-api.service" ] || [ ! -f "$source_dir/architecture" ] || [ ! -f "$source_dir/LICENSE" ] || [ ! -f "$source_dir/licenses/backend-dependencies.txt" ]; then
    echo "Incomplete SatronixOS test-server package." >&2
    exit 1
fi
case "$(uname -m)" in
    aarch64) host_arch=arm64 ;;
    x86_64) host_arch=amd64 ;;
    *) echo "Unsupported system architecture." >&2; exit 1 ;;
esac
if [ "$(cat "$source_dir/architecture")" != "$host_arch" ]; then
    echo "The package architecture does not match this VM." >&2
    exit 1
fi

for tool in systemctl flock curl lsblk mkfs.btrfs blkid wipefs findmnt udevadm smbd smbpasswd testparm pdbedit useradd userdel runuser docker docker-compose restic mdadm smartctl netplan avahi-daemon nft lynis debsecan unattended-upgrade; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "Missing dependency: $tool" >&2
        exit 1
    fi
done

# Serialize installs and keep the account and installed files under root ownership.
exec 9>/run/lock/satronix-test-deploy.lock
flock 9
if ! getent group satronix-api >/dev/null; then
    /usr/sbin/groupadd --system satronix-api
fi
if ! getent passwd satronix-api >/dev/null; then
    /usr/sbin/useradd --system --gid satronix-api --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin satronix-api
fi
if [ "$(id -u satronix-api)" -eq 0 ]; then
    echo "The API account must be unprivileged." >&2
    exit 1
fi

base=/opt/satronix-os
current="$base/current"
install -d -m 0755 "$base"
previous=""
if [ -L "$current" ]; then
    previous=$(readlink "$current")
elif [ -e "$current" ]; then
    echo "Expected $current to be a managed symbolic link." >&2
    exit 1
fi

# Separate locked Linux accounts and Samba configuration/state from the web administrator.
if ! getent group satronix-files >/dev/null; then
    /usr/sbin/groupadd --system satronix-files
fi
if [ -L /etc/satronix ]; then
    echo "Unsafe TLS parent directory: /etc/satronix" >&2
    exit 1
fi
if [ ! -e /etc/satronix ]; then
    install -d -m 0750 -o root -g satronix-api /etc/satronix
else
    chown root:satronix-api /etc/satronix
    chmod 0750 /etc/satronix
fi
for dir in /etc/satronix/samba /etc/satronix/nftables /var/lib/satronix-smb /var/lib/satronix-smb/private /var/lib/satronix-smb/state /var/lib/satronix-smb/cache /var/lib/satronix-smb/lock /var/lib/satronix-smb/logs; do
    if [ -L "$dir" ]; then
        echo "Unsafe SMB directory: $dir" >&2
        exit 1
    fi
    if [ ! -e "$dir" ]; then
        install -d -m 0700 "$dir"
    fi
    if [ ! -d "$dir" ] || [ "$(stat -c %u "$dir")" != 0 ] || [ -n "$(find "$dir" -maxdepth 0 -perm /022 -print)" ]; then
        echo "Unsafe SMB directory: $dir" >&2
        exit 1
    fi
done

if [ -L /etc/satronix/tls ]; then
    echo "Unsafe TLS directory: /etc/satronix/tls" >&2
    exit 1
fi
if [ ! -e /etc/satronix/tls ]; then
    install -d -m 0750 -o root -g satronix-api /etc/satronix/tls
else
    chown root:satronix-api /etc/satronix/tls
    chmod 0750 /etc/satronix/tls
fi

# Managed mount paths must be real root-owned directories.
for mount_dir in /srv /srv/satronix /srv/satronix/volumes; do
    if [ -L "$mount_dir" ]; then
        echo "Unsafe mount directory: $mount_dir" >&2
        exit 1
    fi
    if [ ! -e "$mount_dir" ]; then
        install -d -m 0755 "$mount_dir"
    fi
    if [ ! -d "$mount_dir" ] || [ "$(stat -c %u "$mount_dir")" != 0 ] || [ -n "$(find "$mount_dir" -maxdepth 0 -perm /022 -print)" ]; then
        echo "Unsafe mount directory: $mount_dir" >&2
        exit 1
    fi
done
vendor=/usr/local/lib/systemd/system
install -d -m 0755 "$vendor"
release=$(mktemp -d "$base/release.XXXXXX")
tmp_link="$base/.current.$$"
unit_backup=$(mktemp -d "$base/.units.XXXXXX")
units_changed=false
for unit in satronix-api.service satronix-agent.service satronix-smb.service satronix-firewall.service; do
    if [ -f "$vendor/$unit" ]; then
        cp -p "$vendor/$unit" "$unit_backup/$unit"
    fi
done
cleanup() {
    rm -f -- "$tmp_link"
    if [ -z "$release" ]; then
        rm -rf -- "$unit_backup"
        return
    fi
    if [ "$units_changed" = true ]; then
        systemctl stop satronix-agent.service || true
        systemctl disable satronix-agent.service || true
        for unit in satronix-api.service satronix-agent.service satronix-smb.service satronix-firewall.service; do
            if [ -f "$unit_backup/$unit" ]; then
                cp -p "$unit_backup/$unit" "$vendor/$unit"
            else
                rm -f -- "$vendor/$unit"
            fi
        done
        systemctl daemon-reload || true
    fi
    # Roll back even if the installer is interrupted after switching the link.
    if [ "$(readlink "$current" 2>/dev/null || true)" = "$release" ]; then
        if [ -n "$previous" ]; then
            if ! ln -s "$previous" "$tmp_link" || ! mv -Tf "$tmp_link" "$current"; then
                echo "Rollback failed; the active release has been retained." >&2
                return
            fi
            if [ -x "$previous/satronix-agent" ] && [ -f "$vendor/satronix-agent.service" ]; then
                systemctl enable --now satronix-agent.service || true
            fi
            systemctl reset-failed satronix-api.service || true
            systemctl restart satronix-api.service || true
        else
            if ! rm -f -- "$current"; then
                echo "Rollback failed; the active release has been retained." >&2
                return
            fi
            systemctl disable --now satronix-api.service || true
        fi
    fi
    rm -f -- "$tmp_link"
    if [ "$units_changed" = true ] && [ -n "$previous" ] && [ -x "$previous/satronix-agent" ] && [ -f "$vendor/satronix-agent.service" ]; then
        systemctl enable --now satronix-agent.service || true
    fi
    rm -rf -- "$release" "$unit_backup"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
chmod 0755 "$release"
install -m 0755 "$source_dir/satronix-api" "$release/satronix-api"
install -m 0755 "$source_dir/satronix-agent" "$release/satronix-agent"
install -d -m 0755 "$release/web"
cp -R "$source_dir/web/." "$release/web/"
chmod -R a+rX,go-w "$release/web"
install -m 0644 "$source_dir/LICENSE" "$release/LICENSE"
install -d -m 0755 "$release/licenses"
install -m 0644 "$source_dir/licenses/backend-dependencies.txt" "$release/licenses/backend-dependencies.txt"

# Use a vendor unit so administrator overrides in /etc/systemd/system remain available.
units_changed=true
if [ -f "$vendor/satronix-agent.service" ]; then
    systemctl stop satronix-agent.service
fi
install -m 0644 "$source_dir/satronix-api.service" "$vendor/satronix-api.service"
install -m 0644 "$source_dir/satronix-agent.service" "$vendor/satronix-agent.service"
install -m 0644 "$source_dir/satronix-smb.service" "$vendor/satronix-smb.service"
install -m 0644 "$source_dir/satronix-firewall.service" "$vendor/satronix-firewall.service"
if [ -f "$source_dir/satronix-boot-check.sh" ]; then
    install -m 0755 "$source_dir/satronix-boot-check.sh" /usr/bin/satronix-boot-check
fi
if [ -f "$source_dir/satronix-profile-boot-check.sh" ] && [ -d /etc/profile.d ]; then
    install -m 0644 "$source_dir/satronix-profile-boot-check.sh" /etc/profile.d/60-satronix-boot-check.sh
fi
if [ -f "$source_dir/satronix-motd.sh" ] && [ -d /etc/update-motd.d ]; then
    install -m 0755 "$source_dir/satronix-motd.sh" /etc/update-motd.d/10-satronix
    chmod 0644 /etc/update-motd.d/10-uname 2>/dev/null || true
    printf '' > /etc/motd 2>/dev/null || true
fi
systemctl daemon-reload
ln -s "$release" "$tmp_link"
mv -Tf "$tmp_link" "$current"

healthy=false
if systemctl enable satronix-agent.service satronix-api.service && systemctl restart satronix-agent.service && systemctl restart satronix-api.service; then
    attempt=0
    while [ "$attempt" -lt 10 ]; do
        if systemctl is-active --quiet satronix-agent.service && [ -S /run/satronix-agent/agent.sock ] && systemctl is-active --quiet satronix-api.service && curl -fsS --max-time 2 http://127.0.0.1:8080/api/health >/dev/null && runuser -u satronix-api -- curl -fsS --max-time 4 --unix-socket /run/satronix-agent/agent.sock http://localhost/sharing >/dev/null && runuser -u satronix-api -- curl -fsS --max-time 5 --unix-socket /run/satronix-agent/agent.sock http://localhost/docker >/dev/null; then
            healthy=true
            break
        fi
        attempt=$((attempt + 1))
        sleep 1
    done
fi

if [ "$healthy" != true ]; then
    echo "Deployment failed; reverting the active release." >&2
    exit 1
fi

# The active release is retained by the installer cleanup trap.
release=""
echo "SatronixOS is running on port 8080. Check: systemctl status satronix-api.service"
