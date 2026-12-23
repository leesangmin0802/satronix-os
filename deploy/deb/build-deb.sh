#!/bin/sh
set -eu

ARCH="${1:-}"
VERSION="${2:-0.1.0-dev}"
if [ -z "$ARCH" ]; then
    ARCH=$(go env GOARCH)
fi
case "$ARCH" in
    amd64|arm64) ;;
    *) echo "Unsupported ARCH: $ARCH" >&2; exit 1 ;;
esac

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
PKG_NAME="satronix-os_${VERSION}_${ARCH}"
STAGE_DIR="$ROOT_DIR/build/deb/${PKG_NAME}"
OUT_DEB="$ROOT_DIR/build/${PKG_NAME}.deb"
SRC_BUNDLE="$ROOT_DIR/build/satronix-test-${ARCH}"

if [ ! -x "$SRC_BUNDLE/satronix-api" ] || [ ! -x "$SRC_BUNDLE/satronix-agent" ] || [ ! -f "$SRC_BUNDLE/web/index.html" ]; then
    echo "Missing built release bundle in $SRC_BUNDLE; run 'make package ARCH=$ARCH' first." >&2
    exit 1
fi

rm -rf "$STAGE_DIR"
mkdir -p \
    "$STAGE_DIR/DEBIAN" \
    "$STAGE_DIR/opt/satronix-os/pkg/web" \
    "$STAGE_DIR/opt/satronix-os/pkg/licenses" \
    "$STAGE_DIR/usr/bin" \
    "$STAGE_DIR/usr/lib/systemd/system" \
    "$STAGE_DIR/etc/profile.d" \
    "$STAGE_DIR/etc/update-motd.d" \
    "$STAGE_DIR/usr/share/doc/satronix-os"

install -m 0755 "$SRC_BUNDLE/satronix-api" "$STAGE_DIR/opt/satronix-os/pkg/satronix-api"
install -m 0755 "$SRC_BUNDLE/satronix-agent" "$STAGE_DIR/opt/satronix-os/pkg/satronix-agent"
cp -R "$SRC_BUNDLE/web/." "$STAGE_DIR/opt/satronix-os/pkg/web/"
chmod -R a+rX,go-w "$STAGE_DIR/opt/satronix-os/pkg/web"
install -m 0644 "$ROOT_DIR/LICENSE" "$STAGE_DIR/opt/satronix-os/pkg/LICENSE"
install -m 0644 "$ROOT_DIR/LICENSE" "$STAGE_DIR/usr/share/doc/satronix-os/copyright"
install -m 0644 "$ROOT_DIR/deploy/licenses/backend-dependencies.txt" "$STAGE_DIR/opt/satronix-os/pkg/licenses/backend-dependencies.txt"
install -m 0644 "$ROOT_DIR/deploy/licenses/backend-dependencies.txt" "$STAGE_DIR/usr/share/doc/satronix-os/backend-dependencies.txt"

for unit in satronix-api.service satronix-agent.service satronix-smb.service satronix-firewall.service; do
    install -m 0644 "$ROOT_DIR/deploy/${unit}" "$STAGE_DIR/usr/lib/systemd/system/${unit}"
done
install -m 0755 "$ROOT_DIR/deploy/satronix-boot-check.sh" "$STAGE_DIR/usr/bin/satronix-boot-check"
install -m 0644 "$ROOT_DIR/deploy/satronix-profile-boot-check.sh" "$STAGE_DIR/etc/profile.d/60-satronix-boot-check.sh"
install -m 0755 "$ROOT_DIR/deploy/satronix-motd.sh" "$STAGE_DIR/etc/update-motd.d/10-satronix"

INSTALLED_SIZE=$(du -sk "$STAGE_DIR/opt" "$STAGE_DIR/usr" "$STAGE_DIR/etc" | awk '{s+=$1} END {print s+0}')
sed -e "s/@VERSION@/${VERSION}/g" -e "s/@ARCH@/${ARCH}/g" -e "s/@INSTALLED_SIZE@/${INSTALLED_SIZE}/g" \
    "$ROOT_DIR/deploy/deb/control.in" > "$STAGE_DIR/DEBIAN/control"

for script in postinst prerm postrm; do
    install -m 0755 "$ROOT_DIR/deploy/deb/${script}" "$STAGE_DIR/DEBIAN/${script}"
done

(
    cd "$STAGE_DIR"
    find opt usr etc -type f | LC_ALL=C sort | while IFS= read -r rel; do
        if command -v md5sum >/dev/null 2>&1; then
            md5sum "$rel"
        else
            md5 -r "$rel" | awk '{print $1"  "$2}'
        fi
    done > "$STAGE_DIR/DEBIAN/md5sums"
    chmod 0644 "$STAGE_DIR/DEBIAN/md5sums"
)

if command -v dpkg-deb >/dev/null 2>&1; then
    dpkg-deb --root-owner-group --build "$STAGE_DIR" "$OUT_DEB"
else
    python3 "$ROOT_DIR/deploy/deb/make_deb.py" deb "$STAGE_DIR" "$OUT_DEB"
fi

echo "Built Debian package: $OUT_DEB"
