#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
SRC_DIR="${1:-$ROOT_DIR/build}"
OUT_REPO="${2:-$ROOT_DIR/build/apt-repo}"
SUITE="${SATRONIX_APT_SUITE:-trixie}"

rm -rf "$OUT_REPO"
mkdir -p "$OUT_REPO/pool/main/s/satronix-os"

found=0
for deb in "$SRC_DIR"/satronix-os_*.deb; do
    if [ -f "$deb" ]; then
        cp -p "$deb" "$OUT_REPO/pool/main/s/satronix-os/"
        found=$((found + 1))
    fi
done

if [ "$found" -eq 0 ]; then
    echo "No satronix-os_*.deb packages found in $SRC_DIR" >&2
    exit 1
fi

if command -v apt-ftparchive >/dev/null 2>&1 && command -v dpkg-deb >/dev/null 2>&1; then
    (
        cd "$OUT_REPO"
        for arch in amd64 arm64; do
            mkdir -p "dists/${SUITE}/main/binary-${arch}"
            apt-ftparchive --arch "$arch" packages pool/main > "dists/${SUITE}/main/binary-${arch}/Packages"
            gzip -n -9 -c "dists/${SUITE}/main/binary-${arch}/Packages" > "dists/${SUITE}/main/binary-${arch}/Packages.gz"
        done
        apt-ftparchive \
            -o APT::FTPArchive::Release::Origin="SatronixOS" \
            -o APT::FTPArchive::Release::Label="SatronixOS" \
            -o APT::FTPArchive::Release::Suite="${SUITE}" \
            -o APT::FTPArchive::Release::Codename="${SUITE}" \
            -o APT::FTPArchive::Release::Architectures="amd64 arm64" \
            -o APT::FTPArchive::Release::Components="main" \
            release "dists/${SUITE}" > "dists/${SUITE}/Release"
    )
else
    python3 "$ROOT_DIR/deploy/deb/make_deb.py" apt-repo "$OUT_REPO" --suite "$SUITE"
fi

echo "Built APT repository: $OUT_REPO"
