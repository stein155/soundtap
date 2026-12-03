# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The rescue bundle: the RAM SPLs and RAM U-Boots this tool boots the board with, and their checksums.

    bundle.json    the tool version and the sessions the U-Boots were built for
    SHA256SUMS     every other file
    <session>/u-boot.img, one RAM U-Boot per session of plan.bundle_sessions()
    <session>/MLO  the raw SPL the ROM takes on the ST10, WLA and ST300; it carries the session's
                   boot command, so every session has its own
    st20/MLO       the ST20's raw SPL, the same for every session (optional)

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
SPLS = ("sm2", "st20")
HERE = Path(__file__).resolve().parents[1]


class RecoveryError(Exception):
    """A refusal or a failure with a sentence an owner can act on; nothing was written to the board."""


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
    spls: tuple[str, ...]

    def file(self, rel: str) -> Path:
        """Return the checked path of a bundle file."""
        return self.directory / rel

    def digest(self, rel: str) -> str:
        """Return the SHA-256 of a bundle file."""
        return hashlib.sha256(self.file(rel).read_bytes()).hexdigest()


def load(directory: Path) -> Bundle:
    """Check a bundle directory completely and return it, or raise RecoveryError."""
    try:
        meta = json.loads((directory / "bundle.json").read_text())
    except (OSError, ValueError) as exc:
        msg = (f"no rescue bundle in {directory}: it comes with the release, or build one with "
               "recovery/scripts/build-bundle.sh (--bundle DIR points the tool at it)")
        raise RecoveryError(msg) from exc
    if meta.get("format") != FORMAT or meta.get("version") != __version__:
        msg = f"{directory} was built for soundtap-recovery {meta.get('version')} (format {meta.get('format')}); this is {__version__}"
        raise RecoveryError(msg)
    if meta.get("sessions") != plan.bundle_sessions():
        msg = f"{directory} holds U-Boots for another dump plan than this tool's: build the bundle again"
        raise RecoveryError(msg)
    table = sums(directory)
    wanted = [f"{name}/{part}" for name in plan.bundle_sessions() for part in ("u-boot.img", "MLO")]
    spls = ("sm2", *(["st20"] if "st20/MLO" in table else []))
    for rel in [*wanted, *(["st20/MLO"] if "st20" in spls else [])]:
        path = directory / rel
        if path.is_symlink() or not path.is_file():
            msg = f"{path} is missing or a symlink"
            raise RecoveryError(msg)
        if table.get(rel) != hashlib.sha256(path.read_bytes()).hexdigest():
            msg = f"{rel} does not match {directory / 'SHA256SUMS'}"
            raise RecoveryError(msg)
    return Bundle(directory, spls)


def seal(directory: Path, st20_release_mlo: Path | None = None) -> None:
    """Write bundle.json and SHA256SUMS for a directory of built images (maintainers; see build-bundle.sh)."""
    if st20_release_mlo is not None:
        try:
            raw = R.rom_stage_spl(st20_release_mlo.read_bytes())
        except R.RefusedError as exc:
            raise RecoveryError(str(exc)) from exc
        (directory / "st20").mkdir(exist_ok=True)
        (directory / "st20/MLO").write_bytes(raw)
    names = [f"{name}/{part}" for name in plan.bundle_sessions() for part in ("u-boot.img", "MLO")]
    names += ["st20/MLO"] if (directory / "st20/MLO").is_file() else []
    for rel in names:
        if not (directory / rel).is_file():
            msg = f"{directory / rel} is missing"
            raise RecoveryError(msg)
    (directory / "SHA256SUMS").write_text("".join(f"{hashlib.sha256((directory / rel).read_bytes()).hexdigest()}  {rel}\n" for rel in names))
    meta = {"format": FORMAT, "version": __version__, "sessions": plan.bundle_sessions()}
    (directory / "bundle.json").write_text(json.dumps(meta, indent=2) + "\n")
