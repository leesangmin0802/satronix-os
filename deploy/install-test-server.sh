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
if [ ! -x "$source_dir/satronix-api" ] || [ ! -f "$source_dir/web/index.html" ] || [ ! -f "$source_dir/satronix-api.service" ] || [ ! -f "$source_dir/architecture" ] || [ ! -f "$source_dir/LICENSE" ] || [ ! -f "$source_dir/licenses/backend-dependencies.txt" ]; then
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

for tool in systemctl flock curl lsblk; do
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

release=$(mktemp -d "$base/release.XXXXXX")
tmp_link="$base/.current.$$"
cleanup() {
    rm -f -- "$tmp_link"
    if [ -z "$release" ]; then
        return
    fi
    # Roll back even if the installer is interrupted after switching the link.
    if [ "$(readlink "$current" 2>/dev/null || true)" = "$release" ]; then
        if [ -n "$previous" ]; then
            if ! ln -s "$previous" "$tmp_link" || ! mv -Tf "$tmp_link" "$current"; then
                echo "Rollback failed; the active release has been retained." >&2
                return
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
    rm -rf -- "$release"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
chmod 0755 "$release"
install -m 0755 "$source_dir/satronix-api" "$release/satronix-api"
install -d -m 0755 "$release/web"
cp -R "$source_dir/web/." "$release/web/"
chmod -R a+rX,go-w "$release/web"
install -m 0644 "$source_dir/LICENSE" "$release/LICENSE"
install -d -m 0755 "$release/licenses"
install -m 0644 "$source_dir/licenses/backend-dependencies.txt" "$release/licenses/backend-dependencies.txt"

# Use a vendor unit so administrator overrides in /etc/systemd/system remain available.
install -d -m 0755 /usr/local/lib/systemd/system
install -m 0644 "$source_dir/satronix-api.service" /usr/local/lib/systemd/system/satronix-api.service
systemctl daemon-reload
ln -s "$release" "$tmp_link"
mv -Tf "$tmp_link" "$current"

healthy=false
if systemctl enable satronix-api.service && systemctl restart satronix-api.service; then
    attempt=0
    while [ "$attempt" -lt 10 ]; do
        if systemctl is-active --quiet satronix-api.service && curl -fsS --max-time 2 http://127.0.0.1:8080/api/health >/dev/null; then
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
