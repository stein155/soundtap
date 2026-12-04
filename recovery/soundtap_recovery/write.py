# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""restore and install: the only commands here that write a speaker's NAND.

Both boot the bundle's generic RAM U-Boot over ROM USB and hand it a blob. The blob carries its
own length and crc32 in a header, and the U-Boot sources the blob's script only when the whole
header holds; the script erases, writes and reads back block by block and ends in RU-complete
(scripts/rom-usb-restore.py, which plans the sessions and builds the blobs).

Only the Wireless Link is written, whatever else this tool can read. Before anything is
erased the board is read once more, so a speaker that is not a Wireless Link, or not the one a
backup came from, is refused with nothing written. The person types `write` to go on.
"""

import dataclasses
import json
import shutil
import tempfile
from collections.abc import Callable
from pathlib import Path

from . import commands, plan, session
from ._restore import R
from .bundle import RecoveryError

WRITABLE = ("wla",)
WATCH = 900  # a 16 MiB session erases and programs block by block; the read sessions' 150 s is far too short
CONFIRM = "write"


def refused(call: Callable[[], object]) -> object:
    """Return what call returns; its refusals become RecoveryError."""
    try:
        return call()
    except R.RefusedError as exc:
        raise RecoveryError(str(exc)) from exc


def writable_board(rig: session.Rig) -> tuple[dict, bytes | None]:
    """Read what the board is, and return it with its manufacturing pages only when it is one this tool writes; nothing is erased here."""
    found, identity = commands.detect_with_identity(rig)
    if found["model"] not in WRITABLE:
        msg = f"this is a {found['title']}: restore and install write only the Wireless Link so far. Nothing was written"
        raise RecoveryError(msg)
    return found, identity


def same_unit(backup: Path, identity: bytes | None) -> bool:
    """Return whether the backup's manufacturing data is, byte for byte, what the speaker in ROM USB mode reports.

    Every Wireless Link has the same board code, so only the per-unit data (MAC, serial) tells one from another.
    """
    piece = plan.detect_pieces()[0]
    start = (piece.offset - R.PARTITIONS[piece.index][1]) // plan.PAGE * plan.RAW_PAGE
    with (backup / commands.file_name(piece.index)).open("rb") as handle:
        handle.seek(start)
        return identity is not None and handle.read(piece.raw_length) == identity


def describe(sessions: list) -> str:
    """Return what the sessions will erase and write, one line per unit, for the person to read before they confirm."""
    lines = []
    for item in sessions:
        lines.append(f"session {item.index}, {item.title}:")
        lines += [f"  {unit.label}: erase and write {unit.start:#x}..{unit.end:#x}" for unit in item.units]
    return "\n".join(lines)


def confirmed(rig: session.Rig, sessions: list, title: str) -> None:
    """Show the plan and ask for the typed word; anything else raises, and nothing has been written."""
    rig.say(f"This erases and writes the speaker's NAND, the {title}:\n{describe(sessions)}")
    if rig.ask(f"Type '{CONFIRM}' to bring the speaker up over ROM USB and write, anything else stops: ").strip() != CONFIRM:
        msg = "not confirmed: nothing was written"
        raise RecoveryError(msg)


def outcome(log: str, number: int, folder: Path) -> None:
    """Raise unless the board said RU-complete in this session's log; say what it did say."""
    text = plan.console(log)
    if R.MARK_DONE in text:
        return
    tail = f"The loader log is in {folder}."
    if "RU-blob-refused" in text:
        msg = f"session {number}: the RAM U-Boot refused the blob, so nothing was written. {tail}"
    elif "RU-failed-" in text:
        after = text.split("RU-failed-", 1)[1].split()
        step = after[0] if after else "?"
        msg = (f"session {number}: the board stopped at step {step}. A block may be erased or half written: "
               f"run the same command again, which writes the whole session once more. {tail}")
    else:
        msg = (f"session {number}: the board never said {R.MARK_DONE}, so this session is unconfirmed, not done. The board may hold "
               f"a partial write: run the same command again, or back it up to see what it holds. {tail}")
    raise RecoveryError(msg)


def blobs_of(sessions: list) -> list[bytes]:
    """Return every session's generic blob, or raise RecoveryError for one the tool refuses; nothing is asked or written here."""
    return [refused(lambda item=item: R.script_and_blob(item, generic=True))[1] for item in sessions]


def write_sessions(rig: session.Rig, sessions: list, blobs: list[bytes]) -> None:
    """Run every session over ROM USB with its blob; raise at the first one the board does not confirm."""
    folder = Path(tempfile.mkdtemp(prefix="soundtap-write-"))
    slow = dataclasses.replace(rig, watch=WATCH)
    for item, blob in zip(sessions, blobs, strict=True):
        work = folder / f"session{item.index}"
        work.mkdir()
        (work / R.TFTP_NAME).write_bytes(blob)
        rig.say(f"session {item.index}/{len(sessions)}: {len(blob)} bytes to the board")
        log = session.run(slow, "restore", work, session.entry_text("wla"), blob=work / R.TFTP_NAME)
        outcome(log, item.index, folder)
    shutil.rmtree(folder, ignore_errors=True)


def restore(rig: session.Rig, backup: Path, names: list[str], *, other_board: bool = False) -> dict:
    """Write partitions of a soundtap-recovery backup back to the Wireless Link it came from.

    A backup of another unit is refused unless other_board says otherwise, and even then its
    manufacturing data is never written: that would give this speaker the other one's identity.
    """
    problems = commands.verify(backup)
    if problems:
        msg = "the backup does not check out, so nothing was written: " + "; ".join(problems)
        raise RecoveryError(msg)
    manifest = json.loads((backup / commands.MANIFEST).read_text())
    if manifest["model"] not in WRITABLE:
        msg = f"this backup is of a {manifest['title']}: restore writes only the Wireless Link so far"
        raise RecoveryError(msg)
    labels = list(dict.fromkeys(refused(lambda n=n: R.partition_by_name(n)) for n in names))
    sessions = refused(lambda: R.plan(R.Request(backup=backup, labels=labels, backup_only=True)))
    found, identity = writable_board(rig)
    if (found["board"], found["model"]) != (manifest["board"], manifest["model"]):
        msg = f"the speaker is a {found['board']} and the backup is of a {manifest['board']}: not writing one over the other"
        raise RecoveryError(msg)
    if not same_unit(backup, identity):
        if plan.MFG in labels:
            msg = "this backup is not of this speaker (its manufacturing data differs), and a speaker never gets another one's manufacturing data. Nothing was written"
            raise RecoveryError(msg)
        if not other_board:
            msg = ("this backup is not of this speaker: its manufacturing data differs from what the speaker reports, or could not be read. "
                   "Nothing was written. To write partitions of another unit's backup on purpose, add --other-board")
            raise RecoveryError(msg)
    blobs = blobs_of(sessions)
    confirmed(rig, sessions, found["title"])
    write_sessions(rig, sessions, blobs)
    return {"model": found["model"], "sessions": len(sessions), "partitions": labels}


def install(rig: session.Rig, images: Path | None, stu: Path | None, *, erase_env: bool = False) -> dict:
    """Write the release's boot chain (SPL copies and U-Boot) to the Wireless Link."""
    model = R.MODELS["wla"]
    if bool(images) == bool(stu):
        msg = "give the release's images: --images DIR or --stu FILE"
        raise RecoveryError(msg)
    mlo, uboot, source = refused(lambda: R.images_from_dir(images, model) if images else R.images_from_stu(stu, model))
    refused(lambda: (R.check_mlo(mlo, source["spl"]), R.check_uboot(uboot, source["uboot"])))
    sessions = refused(lambda: R.plan(R.Request(mlo=mlo, uboot=uboot, erase_env=erase_env)))
    found, _identity = writable_board(rig)
    blobs = blobs_of(sessions)
    confirmed(rig, sessions, found["title"])
    write_sessions(rig, sessions, blobs)
    return {"model": found["model"], "sessions": len(sessions), "erase_env": erase_env}
