# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The rescue bundle: the RAM SPLs and RAM U-Boots this tool boots the board with, and their checksums.

    bundle.json    the tool version and the sessions the U-Boots were built for
    SHA256SUMS     every other file
    <session>/u-boot.img, one RAM U-Boot per session of plan.bundle_sessions()
    restore/u-boot.img, restore/MLO
                   the one generic RAM U-Boot (SOUNDTAP_UBOOT_NAND_BLOB) that restore and install boot; it
                   writes only what the blob it is handed says, and checks the blob against its own header
    <session>/MLO  the raw SPL the ROM takes, on every model (the ST20 too: SoundTap has one SPL);
                   it carries the session's boot command, so every session has its own

Everything is checked against SHA256SUMS before the loader sees it, and the sessions the
bundle was built for must be the ones this version of the tool plans.
"""

import hashlib
import json
from dataclasses import dataclass
from pathlib import Path

from . import __version__, plan
from ._restore import R

FORMAT = 1
GENERIC = "restore"
CHUNK = 1 << 20
HERE = Path(__file__).resolve().parents[1]


class RecoveryError(Exception):
    """A refusal or a failure with a sentence an owner can act on; nothing was written to the board."""


def sha256(path: Path) -> str:
    """Return the SHA-256 of a file as lowercase hex, read in chunks."""
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        while chunk := handle.read(CHUNK):
            digest.update(chunk)
    return digest.hexdigest()


def default_dir() -> Path:
    """Return where the bundle is when no one says: next to this tool (a release folder) or in recovery/bundle."""
    return HERE if (HERE / "bundle.json").is_file() else HERE / "bundle"


def sums(directory: Path) -> dict[str, str]:
    """Return SHA256SUMS of directory as relative path -> hex, or raise."""
    try:
        return R.read_sums(directory)
    except R.RefusedError as exc:
        raise RecoveryError(str(exc)) from exc


@dataclass(frozen=True)
class Bundle:
    """A checked bundle directory."""

    directory: Path

    def file(self, rel: str) -> Path:
        """Return the checked path of a bundle file."""
        return self.directory / rel

    def digest(self, rel: str) -> str:
        """Return the SHA-256 of a bundle file."""
        return sha256(self.file(rel))


def image_names() -> list[str]:
    """Return the image paths required in every bundle."""
    return [f"{name}/{part}" for name in (*plan.bundle_sessions(), GENERIC) for part in ("u-boot.img", "MLO")]


def load(directory: Path) -> Bundle:
    """Check a bundle directory completely and return it, or raise RecoveryError."""
    try:
        meta = json.loads((directory / "bundle.json").read_text())
    except (OSError, ValueError) as exc:
        msg = (f"no rescue bundle in {directory}: run the tool from the soundtap-recovery folder of the "
               "release's SoundTap-X.Y.Z-recovery-linux-x64.tar or -linux-arm64.tar (docs/owners/usb-backup.md), "
               "or build one with recovery/scripts/build-bundle.sh (--bundle DIR points the tool at it)")
        raise RecoveryError(msg) from exc
    if not isinstance(meta, dict):
        msg = f"{directory}/bundle.json must contain an object"
        raise RecoveryError(msg)
    if type(meta.get("format")) is not int or meta.get("format") != FORMAT or meta.get("version") != __version__:
        msg = f"{directory} was built for soundtap-recovery {meta.get('version')} (format {meta.get('format')}); this is {__version__}"
        raise RecoveryError(msg)
    if meta.get("sessions") != plan.bundle_sessions():
        msg = f"{directory} holds U-Boots for another dump plan than this tool's: build the bundle again"
        raise RecoveryError(msg)
    table = sums(directory)
    for rel in image_names():
        path = image_path(directory, rel)
        if table.get(rel) != sha256(path):
            msg = f"{rel} does not match {directory / 'SHA256SUMS'}"
            raise RecoveryError(msg)
    return Bundle(directory)


def image_path(directory: Path, rel: str) -> Path:
    """Return an image path only if it is a regular file inside the bundle."""
    path = directory / rel
    if not path.resolve().is_relative_to(directory.resolve()):
        msg = f"{path} points outside the rescue bundle"
        raise RecoveryError(msg)
    if path.is_symlink() or not path.is_file():
        msg = f"{path} is missing or a symlink"
        raise RecoveryError(msg)
    return path


def seal(directory: Path) -> None:
    """Write bundle.json and SHA256SUMS for a directory of built images (maintainers; see build-bundle.sh)."""
    for name in ("SHA256SUMS", "bundle.json"):
        if (directory / name).is_symlink():
            msg = f"{directory / name} is a symlink"
            raise RecoveryError(msg)
    names = image_names()
    for rel in names:
        image_path(directory, rel)
    (directory / "SHA256SUMS").write_text("".join(f"{sha256(directory / rel)}  {rel}\n" for rel in names))
    meta = {"format": FORMAT, "version": __version__, "sessions": plan.bundle_sessions()}
    (directory / "bundle.json").write_text(json.dumps(meta, indent=2) + "\n")
