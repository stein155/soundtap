# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""detect, backup and verify. Nothing here writes the board's NAND."""

import hashlib
import json
import os
import shutil
import tempfile
import zlib
from datetime import UTC, datetime
from pathlib import Path

from . import __version__, plan, session
from ._restore import R
from .bundle import RecoveryError

MANIFEST = "manifest.json"
SUMS = "SHA256SUMS"
PARTIAL = ".partial"
FORMAT = 1
CHUNK = 1 << 20


def crc32(path: Path) -> int:
    """Return the unsigned crc32 of a file, as U-Boot's crc32 prints it."""
    crc = 0
    with path.open("rb") as handle:
        while chunk := handle.read(CHUNK):
            crc = zlib.crc32(chunk, crc)
    return crc & 0xFFFFFFFF


def sha256(path: Path) -> str:
    """Return the SHA-256 of a file as lowercase hex."""
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        while chunk := handle.read(CHUNK):
            digest.update(chunk)
    return digest.hexdigest()


def file_name(index: int) -> str:
    """Return the backup file name of partition index, the one rom-usb-restore.py reads: mtdN-<Label>.oob."""
    return f"mtd{index}-{R.PARTITIONS[index][0].removeprefix('NAND.')}.oob"


def identify(board: plan.Board, mfg_raw: bytes | None = None) -> str:
    """Return the model of the board the console described, or raise RecoveryError for a board this tool does not know."""
    if board.rt_b is None or board.rt_m is None or board.sysboot is None:
        msg = "the board did not say what it is (rt_b, rt_m or SYSBOOT missing from its console): not touching it"
        raise RecoveryError(msg)
    known = plan.row(board.rt_b)
    if known is None or known[1] != board.rt_m:
        msg = (f"unknown board '{board.rt_b}' on module '{board.rt_m}': this tool knows "
               f"{', '.join(f'{b} ({m[0]})' for b, m in plan.BOARDS.items())} and, to read only, {', '.join(plan.PREVIEW)}")
        raise RecoveryError(msg)
    model, module = known
    strap = board.sysboot & plan.SYSBOOT_MASK
    if board.rt_b not in plan.PREVIEW and strap != (plan.SYSBOOT_SCM if module == "scm" else plan.SYSBOOT_SM2):
        msg = f"the {model} identity does not fit its SYSBOOT straps ({board.sysboot:#010x}): not touching it"
        raise RecoveryError(msg)
    if not board.geometry_ok:
        msg = "the NAND is not 2048-byte pages with 64 OOB bytes and 128 KiB blocks: not the NAND of any supported speaker"
        raise RecoveryError(msg)
    check_mfg(board.rt_b, module, mfg_raw)
    return model


def check_mfg(rt_b: str, module: str, mfg_raw: bytes | None) -> None:
    """Check that NAND.Manufacturing-Data names the same board as the board code, on the SM2 boards that carry the name."""
    if mfg_raw is None or module != "sm2":
        return
    name = mfg_raw[plan.MFG_NAME_AT:plan.MFG_NAME_AT + 32].split(b"\0", 1)[0].decode("ascii", "replace")
    if name != plan.mfg_name(rt_b):
        msg = f"its manufacturing data names '{name}' but the board code says '{rt_b}': not touching it"
        raise RecoveryError(msg)


def title(rt_b: str, model: str) -> str:
    """Return what a board is called: a preview board by its own name, a tested one by its model's."""
    return plan.PREVIEW[rt_b][3] if rt_b in plan.PREVIEW else session.ENTRY[model].title


def harvest(text: str, group: list[plan.Piece], work: Path, log: str = "") -> tuple[list[plan.Piece], list[str]]:
    """Return the pieces of a session that arrived whole and matched the board's crc32, and what is wrong with the others.

    text is the board's console, log the whole loader log (for the loader's own record of what it received).
    """
    good, bad = [], []
    for piece in group:
        path = work / piece.name
        if not (plan.sent(text, piece.name) or plan.received(log, piece.name)):
            bad.append(f"{piece.name}: the board never said it was sent")
        elif not path.is_file() or path.is_symlink() or path.stat().st_size != piece.raw_length:
            bad.append(f"{piece.name}: expected {piece.raw_length} bytes, got {path.stat().st_size if path.is_file() else 'no file'}")
        elif plan.board_crc(text, piece.name) != crc32(path):
            bad.append(f"{piece.name}: its crc32 differs from the one the board computed")
        else:
            good.append(piece)
    return good, bad


def fail(log: str, what: str, folder: Path) -> RecoveryError:
    """Return the error for a session that did not finish, with the hint that fits its log and where that log is."""
    hint = session.hint_for(log)
    advice = f"{hint}. " if hint else "If this is an ST20, hold its BUSY pad first (soundtap-recovery entry st20). "
    return RecoveryError(f"{what}. {advice}The loader log is {folder / session.LOG}.")


def read_board(text: str) -> plan.Board:
    """Return the board of a console text, or raise when it said nothing at all."""
    if "DP-board-end" not in text:
        msg = "the board's U-Boot never reported who it is"
        raise RecoveryError(msg)
    return plan.parse_board(text)


def detect(rig: session.Rig, work: Path | None = None) -> dict:
    """Boot the RAM U-Boot, read what the board is and return it; raise RecoveryError for an unknown board."""
    return detect_with_identity(rig, work)[0]


def detect_with_identity(rig: session.Rig, work: Path | None = None) -> tuple[dict, bytes | None]:
    """Return what detect returns, and the raw pages of the manufacturing data it read (None when they did not arrive whole).

    Those pages are the speaker's own identity: its MAC, serial and the rest of what Bose wrote per unit.
    """
    own = work is None
    folder = Path(tempfile.mkdtemp(prefix="soundtap-detect-")) if own else work
    keep = False
    try:
        log = session.run(rig, "detect", folder, session.entry_text(None))
        text = plan.console(log)
        if "DP-board-end" not in text:
            keep = True  # the error names the loader log in this folder
            raise fail(log, "the board did not get as far as telling who it is", folder)
        board = read_board(text)
        mfg = plan.detect_pieces()[0]
        good, _ = harvest(text, [mfg], folder, log)
        raw = (folder / mfg.name).read_bytes() if good else None
        model = identify(board, raw)
        found = {"model": model, "title": title(board.rt_b, model), "board": board.rt_b, "module": board.rt_m, "preview": board.rt_b in plan.PREVIEW,
                 "sysboot": f"{board.sysboot:#010x}" if board.sysboot is not None else None,
                 "bad_blocks": [f"{b:#x}" for b in board.bad_blocks], "manufacturing_data_checked": raw is not None}
        return found, raw
    finally:
        if own and not keep:
            shutil.rmtree(folder, ignore_errors=True)


def check_target(out: Path) -> Path:
    """Return the partial folder of a backup directory: new, or the unfinished one of an earlier run; refuse anything else."""
    partial = out / PARTIAL
    if not out.exists():
        out.mkdir(mode=0o700, parents=True)
        partial.mkdir(mode=0o700)
    elif not partial.is_dir() or (out / MANIFEST).exists():
        msg = f"{out} already exists and is not an unfinished backup: give a new folder"
        raise RecoveryError(msg)
    return partial


def read_state(partial: Path) -> dict:
    """Return what an unfinished backup has: its model and board, and the pieces it holds."""
    try:
        return json.loads((partial / "state.json").read_text())
    except (OSError, ValueError):
        return {"pieces": {}}


def save_state(partial: Path, state: dict) -> None:
    """Write the unfinished backup's state."""
    (partial / "state.json").write_text(json.dumps(state, indent=2))


def backup(rig: session.Rig, out: Path) -> dict:
    """Back up the whole NAND, with OOB, into out; return the manifest. Resumes an unfinished run in the same folder."""
    partial = check_target(out)
    state = read_state(partial)
    groups = plan.sessions()
    for number, group in enumerate(groups, 1):
        if all(p.name in state["pieces"] for p in group):
            rig.say(f"session {number}/{len(groups)}: already read")
            continue
        rig.say(f"session {number}/{len(groups)}: {len(group)} pieces")
        work = partial / f"session{number}"
        if (work / session.LOG).exists():  # an earlier try's error named this log: keep it beside the pieces
            tries = [int(p.name.split("-try", 1)[1].split("-", 1)[0]) for p in partial.glob(f"session{number}-try*-{session.LOG}")]
            (work / session.LOG).replace(partial / f"session{number}-try{max(tries, default=0) + 1}-{session.LOG}")
        shutil.rmtree(work, ignore_errors=True)
        log = session.run(rig, f"backup{number}", work, session.entry_text(state.get("model")))
        text = plan.console(log)
        if "DP-board-end" not in text:
            raise fail(log, f"session {number}: the board did not get as far as telling who it is", work)
        board = read_board(text)
        model = identify(board)
        identity = {"board": board.rt_b, "sysboot": board.sysboot, "bad_blocks": list(board.bad_blocks)}
        if state.get("identity", identity) != identity or state.get("model", model) != model:
            msg = (f"session {number}: the speaker that came up is not the one the earlier sessions of this folder read "
                   f"(board code {board.rt_b}, or its bad blocks or straps differ). Connect the same speaker, or start a new backup folder")
            raise RecoveryError(msg)
        state.update(model=model, identity=identity)
        good, bad = harvest(text, group, work, log)
        for piece in good:
            (work / piece.name).replace(partial / piece.name)
            state["pieces"][piece.name] = crc32(partial / piece.name)
        save_state(partial, state)
        if not bad:
            shutil.rmtree(work, ignore_errors=True)
        else:
            raise fail(log, f"session {number}: {'; '.join(bad)} (the pieces that did arrive are kept: run the same command again)", work)
    ident = state["identity"]
    check_mfg(ident["board"], plan.row(ident["board"])[1], (partial / plan.detect_pieces()[0].name).read_bytes())
    return finish(out, partial, state)


def finish(out: Path, partial: Path, state: dict) -> dict:
    """Join the pieces into one .oob file per partition, write SHA256SUMS and the manifest, drop the partial folder."""
    entries = []
    for index, (label, offset, size) in enumerate(R.PARTITIONS):
        name = file_name(index)
        with (out / name).open("wb") as joined:
            for piece in (p for p in plan.pieces() if p.index == index):
                joined.write((partial / piece.name).read_bytes())
        (out / name).chmod(0o600)
        if (out / name).stat().st_size != size // plan.PAGE * plan.RAW_PAGE:
            msg = f"{name} came out with the wrong size"
            raise RecoveryError(msg)
        entries.append({"index": index, "label": label, "offset": offset, "size": size, "file": name,
                        "bytes": (out / name).stat().st_size, "sha256": sha256(out / name)})
    (out / SUMS).write_text("".join(f"{e['sha256']}  {e['file']}\n" for e in entries))
    model = state["model"]
    ident = state["identity"]
    manifest = {"format": FORMAT, "tool": "soundtap-recovery", "version": __version__,
                "created": datetime.now(tz=UTC).strftime("%Y-%m-%dT%H:%M:%SZ"), "model": model, "title": title(ident["board"], model),
                "board": ident["board"], "module": plan.row(ident["board"])[1], "sysboot": f"{ident['sysboot']:#010x}",
                "nand": dict(plan.GEOMETRY), "bad_blocks": [f"{b:#x}" for b in ident["bad_blocks"]],
                "format_note": "mtdN-<Label>.oob: every 2048-byte page followed by its 64 OOB bytes, as rom-usb-restore.py reads them",
                "partitions": entries}
    (out / MANIFEST).write_text(json.dumps(manifest, indent=2) + "\n")
    shutil.rmtree(partial)
    return manifest


def read_sums(out: Path) -> dict[str, str]:
    """Return a backup folder's SHA256SUMS as file -> hex, or an empty dict."""
    table = {}
    try:
        for line in (out / SUMS).read_text().splitlines():
            digest, _, name = line.partition("  ")
            table[name.removeprefix("./")] = digest
    except OSError:
        return {}
    return table


def verify(out: Path) -> list[str]:
    """Check a backup folder against its manifest; return the problems, none when it holds."""
    try:
        manifest = json.loads((out / MANIFEST).read_text())
    except (OSError, ValueError):
        return [f"{out / MANIFEST} is missing or not JSON: this is not a finished soundtap-recovery backup"]
    problems = []
    if manifest.get("format") != FORMAT or manifest.get("tool") != "soundtap-recovery":
        problems.append("the manifest is not a soundtap-recovery manifest this version reads")
    known = plan.row(manifest.get("board"))
    if known is None or known[0] != manifest.get("model"):
        problems.append(f"the manifest's board {manifest.get('board')!r} and model {manifest.get('model')!r} do not go together")
    listed = manifest.get("partitions", [])
    expected = [{"index": i, "label": label, "offset": offset, "size": size, "file": file_name(i)} for i, (label, offset, size) in enumerate(R.PARTITIONS)]
    if [{k: p.get(k) for k in expected[0]} for p in listed] != expected:
        problems.append("the manifest's partition table is not this tool's")
    sums = read_sums(out)
    for entry in listed:
        problems += check_file(out, entry, sums)
    extra = sorted(set(sums) - {e.get("file") for e in listed})
    if extra:
        problems.append(f"{SUMS} lists files the manifest does not: {', '.join(extra)}")
    return problems


def check_file(out: Path, entry: dict, sums: dict[str, str]) -> list[str]:
    """Check one partition file of a backup against its manifest entry and SHA256SUMS; return the problems."""
    name = entry.get("file", "")
    path = out / name
    if "/" in name or not path.is_file() or path.is_symlink():
        return [f"{name}: missing or not a plain file"]
    want = entry.get("size", 0) // plan.PAGE * plan.RAW_PAGE
    if path.stat().st_size != want or entry.get("bytes") != want:
        return [f"{name}: {path.stat().st_size} bytes, expected {want}"]
    digest = sha256(path)
    found = []
    if digest != entry.get("sha256"):
        found.append(f"{name}: sha256 differs from the manifest")
    if sums.get(name) != digest:
        found.append(f"{name}: sha256 differs from {SUMS}")
    return found


def private_umask() -> None:
    """Make every file this process creates readable by its owner only: a backup holds the speaker's own Bose bytes."""
    os.umask(0o077)
