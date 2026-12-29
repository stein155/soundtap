#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Make and check the rescue bundle's release assets (docs/owners/usb-backup.md).

They are made from the Recovery bundle workflow's artifacts, and checked before the draft, the
signature and the publish.

A release carries, beside its packages:

    SoundTap-X.Y.Z-recovery-linux-x64.tar     the folder soundtap-recovery, the whole tool, for a
    SoundTap-X.Y.Z-recovery-linux-arm64.tar   Linux PC or a Raspberry Pi (its rom-usb-loader)
    SoundTap-X.Y.Z-recovery-sources.tar       the source of both: the repository's recovery/ and
                                              os/bootloader/ (and the U-Boot checks of os/support/)
                                              at the release commit, the licences,
                                              and the U-Boot release archive its U-Boots are built from
    SoundTap-X.Y.Z-recovery.cdx.json          their CycloneDX SBOM
    SoundTap-X.Y.Z-recovery.SHA256SUMS        the SHA-256 of the four files above

    recovery_bundle.py assemble --version X.Y.Z --commit SHA --built DIR --sources SOURCES.tar --out OUT
        DIR holds the workflow's soundtap-recovery-SHA-{x64,arm64}.tar and .SHA256SUMS; SOURCES.tar is
        the release's SoundTap-X.Y.Z-sources.tar, whose legal-info holds the U-Boot archive. Run in the
        repository, which has SHA. Writes the five assets into OUT, then checks them.
    recovery_bundle.py check --version X.Y.Z --commit SHA DIR
        Refuses unless DIR holds the five assets of that release, built from SHA, complete and sound.
"""

import argparse
import hashlib
import io
import json
import re
import subprocess
import sys
import tarfile
import tempfile
import uuid
from pathlib import Path

ARCHES = {"x64": 62, "arm64": 183}  # ELF e_machine: EM_X86_64, EM_AARCH64
# The oldest glibc a rescue host may have: Debian 12, which Raspberry Pi OS bookworm is built on.
MAX_GLIBC = (2, 36)
FOLDER = "soundtap-recovery"
LICENCES = ("GPL-3.0-only", "GPL-2.0-or-later", "LicenseRef-PublicDomain")
# What build-uboot.sh reads of the repository: os/bootloader and the three U-Boot checks it runs.
UBOOT_CHECKS = tuple(f"os/support/check_uboot_{name}.py" for name in ("dts", "ram", "nand"))
SOURCE_PATHS = ("recovery", "os/bootloader", *UBOOT_CHECKS, "LICENSE", "LICENSES", "NOTICE.md")
UBOOT = re.compile(r"^(VERSION|SHA256)=([0-9a-f.]+)$", re.MULTILINE)


class AssetError(Exception):
    """A release asset that is missing, altered or not what this release needs."""


def names(version: str) -> dict[str, str]:
    """Return the asset names of a release, by role."""
    base = f"SoundTap-{version}-recovery"
    found = {arch: f"{base}-linux-{arch}.tar" for arch in ARCHES}
    found |= {"sources": f"{base}-sources.tar", "sbom": f"{base}.cdx.json", "sums": f"{base}.SHA256SUMS"}
    return found


def sha256(data: bytes) -> str:
    """Return the SHA-256 of data in hex."""
    return hashlib.sha256(data).hexdigest()


def read_sums(text: str) -> dict[str, str]:
    """Return a sha256sum file as name -> hex, or raise on a line that is no sha256sum line."""
    table = {}
    for line in text.splitlines():
        found = re.fullmatch(r"([0-9a-f]{64})  (\S+)", line)
        if not found or found.group(2) in table:
            msg = f"not a sha256sum line, or a name twice: {line!r}"
            raise AssetError(msg)
        table[found.group(2)] = found.group(1)
    return table


def uboot_pin(build_uboot: str) -> tuple[str, str]:
    """Return the U-Boot version and archive SHA-256 build-uboot.sh pins."""
    pins = dict(UBOOT.findall(build_uboot))
    if set(pins) != {"VERSION", "SHA256"}:
        msg = "os/bootloader/build-uboot.sh names no U-Boot VERSION and SHA256"
        raise AssetError(msg)
    return pins["VERSION"], pins["SHA256"]


def tar_files(data: bytes, what: str) -> dict[str, tuple[bytes, bool]]:
    """Return the regular files of a tar as path -> (bytes, executable); refuse links, devices and paths that leave it."""
    files = {}
    try:
        with tarfile.open(fileobj=io.BytesIO(data)) as tar:
            for member in tar.getmembers():
                path = Path(member.name)
                if path.is_absolute() or ".." in path.parts or not (member.isfile() or member.isdir()):
                    msg = f"{what}: {member.name} is no plain file or folder inside it"
                    raise AssetError(msg)
                if member.isfile():
                    files[member.name] = (tar.extractfile(member).read(), bool(member.mode & 0o111))
    except tarfile.TarError as exc:
        msg = f"{what} is no tar: {exc}"
        raise AssetError(msg) from exc
    return files


def source_lines(text: str) -> dict[str, str]:
    """Return the SOURCE file the workflow writes as key -> value."""
    return dict(line.split(" ", 1) for line in text.split("\n") if " " in line)


def check_images(files: dict[str, tuple[bytes, bool]], what: str) -> None:
    """Check the bundle's images against its bundle.json and SHA256SUMS, without running any of its code."""
    try:
        meta = json.loads(files[f"{FOLDER}/bundle.json"][0])
        sessions = [*meta["sessions"], "restore"]
        table = read_sums(files[f"{FOLDER}/SHA256SUMS"][0].decode())
    except (ValueError, KeyError, TypeError) as exc:
        msg = f"{what}: no sound bundle.json and SHA256SUMS: {exc}"
        raise AssetError(msg) from exc
    images = [f"{name}/{part}" for name in sessions if isinstance(name, str) for part in ("u-boot.img", "MLO")]
    if len(images) != 2 * len(sessions) or sorted(table) != sorted(images):
        msg = f"{what}: its SHA256SUMS does not list exactly the images of the sessions in bundle.json"
        raise AssetError(msg)
    for rel in images:
        image = files.get(f"{FOLDER}/{rel}")
        if image is None or sha256(image[0]) != table[rel]:
            msg = f"{what}: {rel} does not match the bundle's SHA256SUMS"
            raise AssetError(msg)


def run_tool_check(files: dict[str, tuple[bytes, bool]], what: str) -> None:
    """Let the folder's own tool check its bundle: version, dump plan, images (assemble only).

    It runs code from the tar, so only on the release job's own fresh build, with an empty
    environment; check, which sign.yml runs next to the release key, never does. files are
    tar_files' plain files, already refused anything that leaves the folder.
    """
    with tempfile.TemporaryDirectory() as tmp:
        for name, (body, executable) in files.items():
            path = Path(tmp) / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
            path.chmod(0o755 if executable else 0o644)
        folder = Path(tmp) / FOLDER
        load = ("import sys; from pathlib import Path; sys.path.insert(0, sys.argv[1]); "
                "from soundtap_recovery import bundle; bundle.load(Path(sys.argv[1]))")
        done = subprocess.run([sys.executable, "-I", "-c", load, str(folder)],
                              capture_output=True, text=True, check=False, env={}, cwd=tmp)
        if done.returncode != 0:
            msg = f"{what}: the tool refuses its own bundle: {done.stderr.strip().splitlines()[-1:]}"
            raise AssetError(msg)


def check_folder(data: bytes, arch: str, commit: str, what: str) -> dict[str, str]:
    """Check one architecture's tar and return its SOURCE; runs nothing from it."""
    files = tar_files(data, what)
    if any(not name.startswith(FOLDER + "/") for name in files):
        msg = f"{what} holds files outside {FOLDER}/"
        raise AssetError(msg)
    for rel in ("soundtap-recovery", "rom-usb-loader", "70-soundtap-rom-usb.rules", "scripts/rom-usb-restore.py",
                "SOURCE", "NOTICE", "SHA256SUMS", "bundle.json",
                *(f"LICENSES/{name}.txt" for name in LICENCES)):
        if f"{FOLDER}/{rel}" not in files:
            msg = f"{what} lacks {FOLDER}/{rel}"
            raise AssetError(msg)
    for rel in ("soundtap-recovery", "rom-usb-loader"):
        if not files[f"{FOLDER}/{rel}"][1]:
            msg = f"{what}: {FOLDER}/{rel} is not executable"
            raise AssetError(msg)
    try:
        source = source_lines(files[f"{FOLDER}/SOURCE"][0].decode())
    except (UnicodeDecodeError, ValueError) as exc:
        msg = f"{what}: SOURCE is not the workflow's: {exc}"
        raise AssetError(msg) from exc
    if source.get("commit") != commit or source.get("arch") != arch:
        msg = f"{what} was built from {source.get('commit')} for {source.get('arch')}, not from {commit} for {arch}"
        raise AssetError(msg)
    loader = files[f"{FOLDER}/rom-usb-loader"][0]
    if loader[:6] != b"\x7fELF\x02\x01" or int.from_bytes(loader[18:20], "little") != ARCHES[arch]:
        msg = f"{what}: rom-usb-loader is no 64-bit Linux program for {arch}"
        raise AssetError(msg)
    glibc = tuple(int(n) for n in re.findall(r"\d+", source.get("glibc", "")))
    if not glibc or glibc > MAX_GLIBC:
        msg = f"{what}: rom-usb-loader needs glibc {source.get('glibc')}; a rescue host may have {MAX_GLIBC[0]}.{MAX_GLIBC[1]}"
        raise AssetError(msg)
    check_images(files, what)
    return source


def check_sources(data: bytes, version: str, what: str) -> str:
    """Check the sources tar and return the U-Boot version it holds."""
    files = tar_files(data, what)
    prefix = f"SoundTap-{version}-recovery-sources/"
    if any(not name.startswith(prefix) for name in files):
        msg = f"{what} holds files outside {prefix}"
        raise AssetError(msg)
    for rel in ("recovery/soundtap-recovery", "recovery/loader/rom-usb-loader.c", "recovery/scripts/build-bundle.sh",
                "os/bootloader/build-uboot.sh", *UBOOT_CHECKS, "LICENSES/GPL-2.0-or-later.txt", "LICENSES/GPL-3.0-only.txt"):
        if prefix + rel not in files:
            msg = f"{what} lacks {rel}"
            raise AssetError(msg)
    uboot, digest = uboot_pin(files[prefix + "os/bootloader/build-uboot.sh"][0].decode())
    archive = files.get(f"{prefix}u-boot-{uboot}.tar.bz2")
    if archive is None or sha256(archive[0]) != digest:
        msg = f"{what} lacks the U-Boot {uboot} archive build-uboot.sh pins"
        raise AssetError(msg)
    return uboot


def check(version: str, commit: str, directory: Path) -> None:
    """Raise AssetError unless directory holds this release's five rescue assets, sound."""
    want = names(version)
    sums_path = directory / want["sums"]
    if not sums_path.is_file():
        msg = f"no {want['sums']}: the release lacks its rescue bundle"
        raise AssetError(msg)
    table = read_sums(sums_path.read_text())
    listed = sorted(name for role, name in want.items() if role != "sums")
    if sorted(table) != listed:
        msg = f"{want['sums']} lists {sorted(table)}, not {listed}"
        raise AssetError(msg)
    data = {}
    for name in listed:
        path = directory / name
        if not path.is_file():
            msg = f"{name} is missing"
            raise AssetError(msg)
        data[name] = path.read_bytes()
        if sha256(data[name]) != table[name]:
            msg = f"{name} does not match {want['sums']}"
            raise AssetError(msg)
    uboot = check_sources(data[want["sources"]], version, want["sources"])
    for arch in ARCHES:
        check_folder(data[want[arch]], arch, commit, want[arch])
    try:
        sbom = json.loads(data[want["sbom"]])
        parts = {c["name"]: c.get("version") for c in sbom["components"]}
        ok = sbom["bomFormat"] == "CycloneDX" and sbom["metadata"]["component"]["version"] == version
    except (ValueError, KeyError, TypeError) as exc:
        msg = f"{want['sbom']} is no CycloneDX SBOM of this bundle: {exc}"
        raise AssetError(msg) from exc
    if not ok or parts.get("u-boot") != uboot:
        msg = f"{want['sbom']} is not the SBOM of SoundTap {version}'s rescue bundle with U-Boot {uboot}"
        raise AssetError(msg)


def git(*args: str) -> bytes:
    """Return the output of a git command in the current repository."""
    return subprocess.run(["git", *args], capture_output=True, check=True).stdout


def sources_tar(version: str, commit: str, release_sources: Path) -> bytes:
    """Return the sources tar: git archive of SOURCE_PATHS at commit and the U-Boot archive from legal-info."""
    prefix = f"SoundTap-{version}-recovery-sources/"
    uboot, digest = uboot_pin(git("show", f"{commit}:os/bootloader/build-uboot.sh").decode())
    archive = None
    with tarfile.open(release_sources) as legal:
        for member in legal.getmembers():
            # legal-info hard-links a file two packages share: tar keeps the second as a link.
            if (member.isfile() or member.islnk()) and re.fullmatch(rf"(.*/)?host-sources/soundtap-bootloaders-[^/]+/u-boot-{re.escape(uboot)}\.tar\.bz2",
                                                member.name):
                archive = legal.extractfile(member).read()
                break
    if archive is None or sha256(archive) != digest:
        msg = f"{release_sources.name} holds no U-Boot {uboot} archive with the SHA-256 build-uboot.sh pins"
        raise AssetError(msg)
    out = io.BytesIO(git("archive", "--format=tar", f"--prefix={prefix}", commit, *SOURCE_PATHS))
    with tarfile.open(fileobj=out, mode="a") as tar:
        info = tarfile.TarInfo(f"{prefix}u-boot-{uboot}.tar.bz2")
        info.size, info.mode = len(archive), 0o644
        info.mtime = int(git("show", "-s", "--format=%ct", commit))
        tar.addfile(info, io.BytesIO(archive))
    return out.getvalue()


def sbom(version: str, commit: str, uboot: str, sources: dict[str, dict[str, str]]) -> bytes:
    """Return the CycloneDX SBOM of the rescue bundle."""
    def lib(name: str, key: str, licence: str) -> dict:
        versions = sorted({source.get(key, "") for source in sources.values()})
        return {"type": "library", "name": name, "version": ", ".join(versions), "scope": "excluded",
                "licenses": [{"license": {"id": licence}}],
                "description": "linked by rom-usb-loader at run time from the host; not in the bundle "
                               "(versions: the build hosts', Ubuntu 24.04)"}
    doc = {
        "bomFormat": "CycloneDX", "specVersion": "1.6",
        "serialNumber": f"urn:uuid:{uuid.uuid5(uuid.NAMESPACE_URL, f'soundtap-recovery/{version}/{commit}')}",
        "version": 1,
        "metadata": {"component": {"type": "application", "name": "soundtap-recovery", "version": version,
                                   "licenses": [{"license": {"id": "GPL-3.0-only"}}],
                                   "description": f"SoundTap's rescue tool and bundle, built from {commit}"}},
        "components": [
            {"type": "application", "name": "soundtap-recovery", "version": version,
             "licenses": [{"license": {"id": "GPL-3.0-only"}}],
             "description": "the tool, rom-usb-loader and scripts (recovery/)"},
            {"type": "firmware", "name": "u-boot", "version": uboot,
             "cpe": f"cpe:2.3:a:denx:u-boot:{uboot}:*:*:*:*:*:*:*",
             "licenses": [{"license": {"id": "GPL-2.0-or-later"}}],
             "description": "the RAM SPLs and U-Boots, with SoundTap's patches (os/bootloader/uboot/)"},
            {"type": "library", "name": "tweetnacl", "version": "20140427",
             "licenses": [{"license": {"name": "Public domain"}}],
             "description": "the ed25519 check built into U-Boot (os/bootloader/uboot/tweetnacl.c)"},
            lib("libusb-1.0", "libusb", "LGPL-2.1-or-later"),
            lib("openssl", "openssl", "Apache-2.0"),
        ],
    }
    return (json.dumps(doc, indent=2) + "\n").encode()


def assemble(version: str, commit: str, built: Path, release_sources: Path, out: Path) -> None:
    """Write the five rescue assets of a release into out from the workflow's artifacts, then check them."""
    want = names(version)
    sources = {}
    written = {}
    for arch in ARCHES:
        tar = built / f"{FOLDER}-{commit}-{arch}.tar"
        sums = built / f"{FOLDER}-{commit}-{arch}.SHA256SUMS"
        if not tar.is_file() or not sums.is_file():
            msg = f"no rescue bundle of {commit} for {arch} in {built}: the Recovery bundle job makes it"
            raise AssetError(msg)
        data = tar.read_bytes()
        table = read_sums(sums.read_text())
        if table != {name: sha256(body) for name, (body, _) in tar_files(data, tar.name).items()}:
            msg = f"{tar.name} does not match {sums.name}"
            raise AssetError(msg)
        sources[arch] = check_folder(data, arch, commit, tar.name)
        run_tool_check(tar_files(data, tar.name), tar.name)
        written[want[arch]] = data
    tar = sources_tar(version, commit, release_sources)
    uboot = check_sources(tar, version, want["sources"])
    written[want["sources"]] = tar
    written[want["sbom"]] = sbom(version, commit, uboot, sources)
    for name, data in written.items():
        (out / name).write_bytes(data)
    (out / want["sums"]).write_text("".join(f"{sha256(written[n])}  {n}\n" for n in sorted(written)))
    check(version, commit, out)


def main() -> None:
    """Parse the command line and run it."""
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    for command in ("assemble", "check"):
        p = sub.add_parser(command)
        p.add_argument("--version", required=True)
        p.add_argument("--commit", required=True)
        if command == "assemble":
            p.add_argument("--built", required=True, type=Path)
            p.add_argument("--sources", required=True, type=Path)
            p.add_argument("--out", required=True, type=Path)
        else:
            p.add_argument("dir", type=Path)
    args = parser.parse_args()
    try:
        if args.command == "assemble":
            assemble(args.version, args.commit, args.built, args.sources, args.out)
        else:
            check(args.version, args.commit, args.dir)
    except AssetError as exc:
        sys.exit(f"recovery_bundle.py: {exc}")
    print(f"rescue bundle of SoundTap {args.version} ({args.commit}): {', '.join(names(args.version).values())}")


if __name__ == "__main__":
    main()
