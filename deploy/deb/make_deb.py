#!/usr/bin/env python3
"""Build a Debian .deb package or local APT repository metadata portably."""
import argparse
import gzip
import hashlib
import io
import os
import tarfile
import time
from email.utils import formatdate


def ar_member(name: str, data: bytes, mode: str = "100644") -> bytes:
    header = (
        f"{name:<16}"
        f"{int(time.time()):<12}"
        f"{'0':<6}"
        f"{'0':<6}"
        f"{mode:<8}"
        f"{len(data):<10}"
        "`\n"
    ).encode("ascii")
    assert len(header) == 60
    pad = b"\n" if len(data) % 2 == 1 else b""
    return header + data + pad


def tar_directory_gz(root: str, exclude_top: str = "") -> bytes:
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0) as gz:
        with tarfile.open(fileobj=gz, mode="w", format=tarfile.USTAR_FORMAT) as tf:
            root = os.path.abspath(root)
            for cur, dirs, files in os.walk(root):
                dirs.sort()
                files.sort()
                rel_cur = os.path.relpath(cur, root)
                if exclude_top and (rel_cur == exclude_top or rel_cur.startswith(exclude_top + os.sep)):
                    dirs[:] = []
                    continue
                if rel_cur != ".":
                    arc = "./" + rel_cur.replace(os.sep, "/")
                    info = tf.gettarinfo(cur, arcname=arc)
                    info.uid = 0
                    info.gid = 0
                    info.uname = "root"
                    info.gname = "root"
                    info.mtime = 0
                    tf.addfile(info)
                for fn in files:
                    full = os.path.join(cur, fn)
                    rel = os.path.relpath(full, root).replace(os.sep, "/")
                    arc = "./" + rel
                    info = tf.gettarinfo(full, arcname=arc)
                    info.uid = 0
                    info.gid = 0
                    info.uname = "root"
                    info.gname = "root"
                    info.mtime = 0
                    if info.isreg():
                        with open(full, "rb") as fp:
                            tf.addfile(info, fp)
                    else:
                        tf.addfile(info)
    return buf.getvalue()


def cmd_deb(stage_dir: str, output_deb: str) -> None:
    debian_dir = os.path.join(stage_dir, "DEBIAN")
    control_tar = tar_directory_gz(debian_dir)
    data_tar = tar_directory_gz(stage_dir, exclude_top="DEBIAN")
    os.makedirs(os.path.dirname(os.path.abspath(output_deb)), exist_ok=True)
    with open(output_deb, "wb") as out:
        out.write(b"!<arch>\n")
        out.write(ar_member("debian-binary", b"2.0\n"))
        out.write(ar_member("control.tar.gz", control_tar))
        out.write(ar_member("data.tar.gz", data_tar))


def read_deb_control(deb_path: str) -> bytes:
    with open(deb_path, "rb") as fp:
        magic = fp.read(8)
        if magic != b"!<arch>\n":
            raise ValueError(f"Not an ar archive: {deb_path}")
        while True:
            hdr = fp.read(60)
            if not hdr:
                break
            if len(hdr) < 60:
                raise ValueError(f"Truncated ar header in {deb_path}")
            name = hdr[:16].decode("ascii").rstrip(" /")
            size = int(hdr[48:58].decode("ascii").strip())
            payload = fp.read(size)
            if size % 2 == 1:
                fp.read(1)
            if name.startswith("control.tar"):
                mode = "r:gz" if name.endswith(".gz") else "r:xz" if name.endswith(".xz") else "r:*"
                with tarfile.open(fileobj=io.BytesIO(payload), mode=mode) as tf:
                    for member in tf.getmembers():
                        if member.name in ("./control", "control"):
                            extracted = tf.extractfile(member)
                            if extracted is None:
                                break
                            return extracted.read()
    raise ValueError(f"Missing control metadata in {deb_path}")


def cmd_apt_repo(repo_dir: str, suite: str = "trixie") -> None:
    pool_main = os.path.join(repo_dir, "pool", "main", "s", "satronix-os")
    if not os.path.isdir(pool_main):
        raise SystemExit(f"Missing pool directory: {pool_main}")
    by_arch = {"amd64": [], "arm64": []}
    for fn in sorted(os.listdir(pool_main)):
        if not fn.endswith(".deb"):
            continue
        full = os.path.join(pool_main, fn)
        raw_ctrl = read_deb_control(full).decode("utf-8").strip()
        raw_data = open(full, "rb").read()
        arch = ""
        for line in raw_ctrl.splitlines():
            if line.startswith("Architecture:"):
                arch = line.split(":", 1)[1].strip()
                break
        if arch not in by_arch:
            continue
        rel_path = f"pool/main/s/satronix-os/{fn}"
        stanza = "\n".join([
            raw_ctrl,
            f"Filename: {rel_path}",
            f"Size: {len(raw_data)}",
            f"MD5sum: {hashlib.md5(raw_data).hexdigest()}",
            f"SHA1: {hashlib.sha1(raw_data).hexdigest()}",
            f"SHA256: {hashlib.sha256(raw_data).hexdigest()}",
            "",
        ])
        by_arch[arch].append(stanza)

    release_entries = []
    dist_dir = os.path.join(repo_dir, "dists", suite)
    for arch, stanzas in by_arch.items():
        bdir = os.path.join(dist_dir, "main", f"binary-{arch}")
        os.makedirs(bdir, exist_ok=True)
        pkg_text = "\n".join(stanzas).encode("utf-8")
        pkg_gz = gzip.compress(pkg_text, mtime=0)
        for name, content in (("Packages", pkg_text), ("Packages.gz", pkg_gz)):
            p = os.path.join(bdir, name)
            with open(p, "wb") as fp:
                fp.write(content)
            rel = f"main/binary-{arch}/{name}"
            release_entries.append((rel, len(content), content))

    lines = [
        f"Origin: SatronixOS",
        f"Label: SatronixOS",
        f"Suite: {suite}",
        f"Codename: {suite}",
        f"Date: {formatdate(usegmt=True)}",
        "Architectures: amd64 arm64",
        "Components: main",
        "Description: SatronixOS Debian 13 APT repository",
        "MD5Sum:",
    ]
    for rel, size, content in release_entries:
        lines.append(f" {hashlib.md5(content).hexdigest()} {size:>16} {rel}")
    lines.append("SHA256:")
    for rel, size, content in release_entries:
        lines.append(f" {hashlib.sha256(content).hexdigest()} {size:>16} {rel}")
    lines.append("")
    with open(os.path.join(dist_dir, "Release"), "wb") as fp:
        fp.write("\n".join(lines).encode("utf-8"))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="cmd", required=True)
    p_deb = sub.add_parser("deb")
    p_deb.add_argument("stage_dir")
    p_deb.add_argument("output_deb")
    p_apt = sub.add_parser("apt-repo")
    p_apt.add_argument("repo_dir")
    p_apt.add_argument("--suite", default="trixie")
    ns = parser.parse_args()
    if ns.cmd == "deb":
        cmd_deb(ns.stage_dir, ns.output_deb)
    elif ns.cmd == "apt-repo":
        cmd_apt_repo(ns.repo_dir, ns.suite)
