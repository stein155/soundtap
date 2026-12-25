# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""install, rescue and restore: the only commands here that write a speaker's NAND.

All of them boot the bundle's generic RAM U-Boot over ROM USB and hand it a blob. The blob
carries its own length and crc32 in a header, and the U-Boot sources the blob's script only when
the whole header holds; the script checks the bad-block marker of every block it will program,
erases, writes and reads back block by block, reads everything once more and ends in RU-complete
(scripts/rom-usb-restore.py builds the scripts and blobs).

Before anything is erased the board is read once more (detect), so the model, the bad blocks and,
for a backup, the unit are this speaker's; a refusal comes before the person is asked to type
`write`, with nothing written.
"""

import dataclasses
import hashlib
import json
import os
import shutil
import struct
import subprocess
import tempfile
from collections.abc import Callable
from pathlib import Path

from . import commands, plan, session, sig, stu, usb
from ._restore import R
from .bundle import RecoveryError

TRIES = 4  # attempts at one write session; a session erases and writes whole block ranges, so a second go over them is safe
WATCH = 900  # a 16 MiB session erases and programs block by block; the read sessions' 150 s is far too short
SPL_WAIT = 240  # our RAM SPL has no way out but the watchdog, which reset the WLA about 3 min after a failed try
CONFIRM = "write"


def refused(call: Callable[[], object]) -> object:
    """Return what call returns; its refusals become RecoveryError."""
    try:
        return call()
    except R.RefusedError as exc:
        raise RecoveryError(str(exc)) from exc


# The partitions no install writes, and rescue writes only from the unit's own backup: what
# Bose wrote per unit (MAC, serial), the speaker's settings, and the update staging area.
MFG = plan.MFG
UNIT_OWN = ("NAND.Persistent-Storage",)
# Bose's environment as install writes it for Bose's U-Boot: the single 8 KiB copy with Bose's
# slot recipes and the entries they read (stockRecipes and stockDefaults in
# app/internal/flash/recipes.go, rt_stock_recipes and rt_stock_defaults in the USB stick's U-Boot;
# recovery/tests/test_install.py holds this copy to that patch). Bose's U-Boot sets variant,
# ethaddr and the rest itself at every boot, from NAND.Manufacturing-Data.
LEGACY_ENV_SIZE = 0x2000
STOCK_ARGS = ("run bootargs_defaults;setenv bootargs ${{bootargs}} root=ubi0:rootfs ${{rootfs_perms}} ubi.mtd={},2048 noinitrd "
              "rootfstype=${{nand_root_fs_type}} ip=${{ip_method}} variant=${{variant}} variant_raw=${{variant_raw}} "
              "variant_mode=${{variant_mode}} oled_type=${{oled_type}} country=${{country_code}} region=${{region_code}}")
STOCK_RECIPE = ("echo Booting from nand {0}...; mtdparts default; ubi part NAND.File-System-{1} 2048; ubifsmount ubi0; "
                "ubifsload ${{loadaddr}} /boot/${{variant}}_${{module_type}}.dtb; fdt addr ${{loadaddr}}; run {2}; "
                "nboot.e ${{kloadaddr}} 0 ${{{3}}}; fixsig; bootm ${{kloadaddr}} - ${{loadaddr}}")
# Bose's NAND places its U-Boot reads itself (rt_stock_layout in the stick's U-Boot patch, stockLayout in
# app/internal/flash/recipes.go), the same in the stock environment of all four models. Without
# fs_manufacturing_address its board setup never reads the manufacturing data, the magic check fails and, where
# the environment names no variant (WLA, ST300), it forces variant=mfg and loads a device tree stock does not ship.
LAYOUT = (
    "fs_manufacturing_address=0xfe00000", "fs_manufacturing_size=0x40000",
    "fs_persistent_address=0xcc80000", "fs_persistent_size=0x2600000",
    "fs_swupdate_address=0xf280000", "fs_swupdate_size=0xb80000",
    "ubi_fs0_nand_address=0xc80000", "ubi_fs0_nand_size=0x6000000",
    "ubi_fs1_nand_address=0x6c80000", "ubi_fs1_nand_size=0x6000000",
    "mlo_nand_address=0", "uboot_nand_address=0x80000",
    "env_nand_address=0x260000", "env_nand_size=0x20000",
    "baudrate=115200",
)
BOSE_ENV = (
    "loadaddr=0x82000000", "kloadaddr=0x80007fc0", "kernel0_nand_address=0x280000", "kernel1_nand_address=0x780000",
    "console=ttyO3,115200n8", "bootargs_defaults=setenv bootargs console=${console} quiet ${optargs}", "rootfs_perms=ro",
    "nand_root_fs_type=ubifs rootwait=1", "nand_args=" + STOCK_ARGS.format(8), "nand_args2=" + STOCK_ARGS.format(9),
    *LAYOUT,
    "nand_boot=" + STOCK_RECIPE.format("ping", "Ping", "nand_args", "kernel0_nand_address"),
    "nand_boot2=" + STOCK_RECIPE.format("pong", "Pong", "nand_args2", "kernel1_nand_address"),
    "bootcmd=run nand_boot", "bootdelay=1",
)
# The slot install writes: the one each bootloader boots first with the environment install
# leaves. SoundTap's U-Boot with no environment runs its built-in bootcmd, which tries Pong, then
# Ping (soundtapd then rebuilds the environment for the slot that booted, RepairEnv); Bose's
# environment above boots Ping.
SLOT = {"soundtap": "Pong", "bose": "Ping"}


def writable_board(rig: session.Rig, *, preview_board: bool = False, other_board: bool = False) -> tuple[dict, bytes | None]:
    """Read what the board is, and return it with its manufacturing pages; nothing is erased here.

    Every model this tool reads is written. This follows the owner's ruling: a ROM-USB recovery
    step proven on the Wireless Link counts for the ST10, ST20 and ST300 too, with no separate
    proof per model, so the tool works on all four. The ST20 differs only in how it enters ROM
    USB (its R/B# pad, held for every session), which the person is told before the plan, with
    the scm boards that can read as an ST20.

    A preview board (plan.PREVIEW) is not one of those: nobody has written one, and whether its
    straps let it come back into ROM USB after a failed write is not known. It is refused unless
    preview_board says the person asked for it, which only rescue and restore pass on: its own
    backup is the one thing this tool can say belongs on it, so another unit's (other_board) is
    refused, and so is a board whose straps are the other module's known value.
    """
    found, identity = commands.detect_with_identity(rig)
    if found["preview"] and not preview_board:
        msg = (f"the speaker is a {found['title']} (board code {found['board']}), a preview board: this tool has never written one, and its "
               f"SYSBOOT straps ({found['sysboot']}) are not confirmed to bring it back into ROM USB after a failed write. Nothing was written. "
               "detect and backup read it; rescue and restore write its own backup back with --preview-board; install does not write a preview board")
        raise RecoveryError(msg)
    if found["preview"]:
        if other_board:
            msg = (f"the speaker is a {found['title']}, a preview board: it takes only its own backup, so --other-board is refused on it. "
                   "Nothing was written")
            raise RecoveryError(msg)
        other = plan.SYSBOOT_SM2 if found["module"] == "scm" else plan.SYSBOOT_SCM
        if int(found["sysboot"], 16) & plan.SYSBOOT_MASK == other:
            msg = (f"the speaker says it is a {found['title']} on the {found['module']} module, but its SYSBOOT straps ({found['sysboot']}) "
                   "are the other module's: what it is cannot be told. Nothing was written")
            raise RecoveryError(msg)
        rig.say(PREVIEW_WARNING.format(title=found["title"], sysboot=found["sysboot"]))
    if found["model"] == "st20":
        rig.say(ST20_WARNING)
    return found, identity


ST20_WARNING = ("Warning: on the SoundTouch 20 hold its R/B# pad for every session, and have this speaker's own "
                "backup in hand. An scm board whose variant resistor was "
                "not read also reports as this one: a SoundTouch 30, a Portable or an scm adapter that still runs "
                "Bose's software can read as a SoundTouch 20. Go on only if this speaker is a SoundTouch 20.")


PREVIEW_WARNING = ("Warning: the {title} is a preview board. This tool has never written one, and its SYSBOOT straps ({sysboot}) "
                   "are not confirmed to bring it back into ROM USB if a write fails half way.")


BOSE_WARNING = ("Note: Bose's own firmware written this way boots Bose's software (proven on the Wireless Link, "
                "2026-12-15, which counts for every model). Have this speaker's own backup in hand (`rescue` writes it back).")


def bad_set(found: dict) -> set[int]:
    """Return the flash offsets of the blocks the board reports bad."""
    return {int(b, 16) for b in found["bad_blocks"]}


def refuse_bad(sessions: list, bad: set[int]) -> None:
    """Raise when a session would program a block the board reports bad; the board's own check would stop there anyway."""
    hit = sorted({flash for item in sessions for flash, _ in item.data_blocks()} & bad)
    if hit:
        msg = (f"the block at {hit[0]:#x} is bad on this speaker and the plan would program it "
               f"({len(hit)} such block(s)); a boot image or a backup cannot move around it. Nothing was written")
        raise RecoveryError(msg)


def place_good(image: bytes, start: int, end: int, bad: set[int]) -> list[tuple[int, bytes]]:
    """Return the 128 KiB blocks of image laid into the good blocks from start on, past the bad ones.

    This is how `nand write` and ubiformat lay a kernel or a UBI image down, and how `nand read`
    reads a kernel back: bad blocks are skipped. A block of only 0xff is only erased.
    """
    blocks, flash = [], start
    for off in range(0, len(image), R.BLOCK):
        while flash in bad:
            flash += R.BLOCK
        if flash >= end:
            msg = f"{len(image):#x} bytes do not fit the good blocks of {start:#x}..{end:#x}"
            raise RecoveryError(msg)
        chunk = image[off:off + R.BLOCK].ljust(R.BLOCK, b"\xff")
        if chunk.count(0xFF) != R.BLOCK:
            blocks.append((flash, chunk))
        flash += R.BLOCK
    return blocks


def legacy_env(entries: tuple[str, ...]) -> bytes:
    """Return the single 8 KiB environment copy Bose's U-Boot reads: crc32, the sorted entries, zero padding (ubootenv.EncodeLegacy)."""
    body = b"".join(e.encode() + b"\0" for e in sorted(entries)) + b"\0"
    body = body.ljust(LEGACY_ENV_SIZE - 4, b"\0")
    return struct.pack("<I", R.crc32(body)) + body


def numbered(groups: list[list], title: str) -> list:
    """Return the sessions of the split units, numbered from 1."""
    return [R.Session(n, title, group) for n, group in enumerate(groups, 1)]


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


class RefusedError(RecoveryError):
    """The board said no, or is not the one: another attempt would be no safer, so the run stops."""


def outcome(log: str, number: int, folder: Path) -> None:
    """Raise unless the board said RU-complete in this session's log; say what it did say."""
    text = plan.console(log)
    if R.MARK_DONE in text:
        return
    tail = f"The loader log is in {folder}."
    if "RU-blob-refused" in text:
        msg = (f"session {number}: the RAM U-Boot refused the blob (it can also be a short or corrupt transfer). This session wrote "
               f"nothing, but earlier attempts or sessions may have, so the speaker may be partly written: run the same command again and keep the backup. {tail}")
        raise RefusedError(msg)
    if "RU-failed-board" in text:
        msg = (f"session {number}: the board that came up is not the one this run read at its start, so nothing was "
               f"written in this session, but earlier sessions may have written, so the speaker may be partly written. Connect the same speaker, run the same "
               f"command again and keep the backup. {tail}")
        raise RefusedError(msg)
    if "RU-failed-" in text:
        after = text.split("RU-failed-", 1)[1].split()
        step = after[0] if after else "?"
        msg = (f"session {number}: the board stopped at step {step}. A block may be erased or half written: "
               f"run the same command again, which writes the whole session once more. {tail}")
    elif "RU-fetch-failed" in text:
        # After RU-failed-: the console joins every boot of the run, and a later boot may have started writing.
        msg = (f"session {number}: the RAM U-Boot's transfer of the blob failed, so this session wrote nothing, but earlier "
               f"attempts or sessions may have, so the speaker may be partly written: run the same command again and keep the backup. {tail}")
    else:
        msg = (f"session {number}: the board never said {R.MARK_DONE}, so this session is unconfirmed, not done. The board may hold "
               f"a partial write: run the same command again, or back it up to see what it holds. {tail}")
    raise RecoveryError(msg)


def blobs_of(sessions: list, board: str) -> list[bytes]:
    """Return every session's generic blob, or raise RecoveryError for one the tool refuses; nothing is asked or written here.

    Each blob's script first checks that the board it runs on reads as board, so a later session
    stops before it erases anything when another speaker has come up on the cable.
    """
    return [refused(lambda item=item: R.script_and_blob(item, generic=True, board=board))[1] for item in sessions]


# Where the sessions a board confirmed are kept, per write (the blobs' digest), so --from-session skips only those.
STATE = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "soundtap-recovery"


def write_sessions(rig: session.Rig, sessions: list, blobs: list[bytes], model: str, identity: bytes | None) -> None:
    """Run every session over ROM USB with its blob; raise at the first one the board does not confirm.

    --from-session N skips sessions 1 to N-1 only if each said RU-complete for these same blobs, on this same unit
    (identity: its manufacturing pages), in a run on this host since the last one that started at session 1.
    """
    folder = Path(tempfile.mkdtemp(prefix="soundtap-write-"))
    slow = dataclasses.replace(rig, watch=WATCH)
    if not 1 <= rig.first_session <= len(sessions):
        msg = f"--from-session {rig.first_session}: this write has sessions 1 to {len(sessions)}"
        raise RecoveryError(msg)
    key = hashlib.sha256((identity or b"") + b"".join(hashlib.sha256(b).digest() for b in blobs)).hexdigest()[:24]
    done_file = STATE / f"{key}.done"
    if rig.first_session == 1 or identity is None:
        done_file.unlink(missing_ok=True)  # a run from the start, or a unit we cannot tell apart, keeps no old record
    done = set(done_file.read_text().split()) if done_file.exists() else set()
    missing = [str(i) for i in range(1, rig.first_session) if str(i) not in done]
    if missing:
        msg = (f"--from-session {rig.first_session}: session(s) {', '.join(missing)} of this write never said RU-complete "
               "in a run on this host, so they are not skipped. Nothing was written; start at the first of them")
        raise RecoveryError(msg)
    for item, blob in zip(sessions, blobs, strict=True):
        if item.index < rig.first_session:
            rig.say(f"session {item.index}/{len(sessions)}: skipped (--from-session {rig.first_session})")
            continue
        work = folder / f"session{item.index}"
        work.mkdir()
        (work / R.TFTP_NAME).write_bytes(blob)
        rig.say(f"session {item.index}/{len(sessions)}: {len(blob)} bytes to the board")
        for attempt in range(1, TRIES + 1):
            try:
                log = session.run(slow, "restore", work, session.entry_text(model), blob=work / R.TFTP_NAME)
                outcome(log, item.index, folder)
                if identity is not None:
                    done_file.parent.mkdir(parents=True, exist_ok=True)
                    with done_file.open("a") as kept:
                        kept.write(f"{item.index}\n")
                break
            except RefusedError:
                raise
            except (RecoveryError, subprocess.TimeoutExpired) as err:
                # The earlier sessions stay as written and checked; this one is written again whole, from its first block.
                if attempt == TRIES:
                    msg = f"{err} (session {item.index} was tried {TRIES} times)"
                    raise RecoveryError(msg) from err
                # Keep this try's log, and let a board the try left in our RAM SPL (whose gadget is 0451:6141 too)
                # reset itself first: a retry started at once takes that gadget for the ROM and stops at the descriptor.
                if (work / session.LOG).exists():
                    (work / session.LOG).replace(work / f"try{attempt}-{session.LOG}")
                if usb.rom_busy():
                    rig.say(f"session {item.index}: the board is still in the last try's SPL: waiting up to {SPL_WAIT} s for its watchdog to reset it into the ROM")
                    usb.wait_rom_free(SPL_WAIT, rig.sleep)
                rig.say(f"session {item.index}: try {attempt} failed ({str(err)[:200]}); trying this session again")
    shutil.rmtree(folder, ignore_errors=True)


def with_layout(env: bytes) -> tuple[bytes, list[str]]:
    """Return a Bose legacy environment with the LAYOUT entries it lacks added, and their names.

    A backup of a speaker that SoundTap's way back rebuilt (before the way back wrote the layout entries) holds 14 entries and
    none of them: put back as it is, Bose's U-Boot forces variant=mfg and stock never boots. Only
    a crc-checked 8 KiB copy with Bose's own slot recipe is touched, and only for missing keys;
    anything else, or an addition that does not fit, comes back unchanged.
    """
    head, body = env[:LEGACY_ENV_SIZE], env[4:LEGACY_ENV_SIZE]
    if len(head) != LEGACY_ENV_SIZE or struct.unpack("<I", head[:4])[0] != R.crc32(body):
        return env, []
    entries = body.split(b"\0\0", 1)[0].split(b"\0")
    have = {e.split(b"=", 1)[0] for e in entries}
    if b"nand_boot" not in have:
        return env, []
    added = [e for e in LAYOUT if e.split("=", 1)[0].encode() not in have]
    text = b"\0".join(entries + [e.encode() for e in added]) + b"\0\0"
    if not added or len(text) > len(body):
        return env, []
    body = text.ljust(len(body), b"\0")
    return struct.pack("<I", R.crc32(body)) + body + env[LEGACY_ENV_SIZE:], [e.split("=", 1)[0] for e in added]


def takes_layout(manifest: dict) -> bool:
    """Return whether a backup is of one of the four tested models, whose NAND layout LAYOUT holds."""
    return manifest.get("board") not in plan.PREVIEW


def backup_sessions(backup: Path, labels: list[str], manifest: dict) -> list:
    """Return the sessions that write labels back from a backup; a block the board had marked bad when it was read is not written.

    A Bose environment in it that lacks the NAND places Bose's U-Boot reads goes back with them (with_layout), on the
    four tested models only: a preview board's NAND layout is not known, so its backup goes back as it is.
    """
    units = refused(lambda: R.backup_units(backup, labels, with_boot_chain=False))
    was_bad = {int(b, 16) for b in manifest.get("bad_blocks", [])}
    env_start = R.PART.get("NAND.U-Boot-Env", (None,))[0] if takes_layout(manifest) else None
    for unit in units:
        unit.blocks = [(flash, with_layout(data)[0] if flash == env_start else data) for flash, data in unit.blocks if flash not in was_bad]
    return numbered(R.split(units), "the board's own backup")


def restore(rig: session.Rig, backup: Path, names: list[str], *, other_board: bool = False, preview_board: bool = False) -> dict:
    """Write partitions of a soundtap-recovery backup back to the speaker it came from.

    A backup of another unit is refused unless other_board says otherwise, and even then its
    manufacturing data is never written: that would give this speaker the other one's identity.
    """
    problems = commands.verify(backup)
    if problems:
        msg = "the backup does not check out, so nothing was written: " + "; ".join(problems)
        raise RecoveryError(msg)
    manifest = json.loads((backup / commands.MANIFEST).read_text())
    labels = list(dict.fromkeys(refused(lambda n=n: R.partition_by_name(n)) for n in names))
    sessions = backup_sessions(backup, labels, manifest)
    found, identity = writable_board(rig, preview_board=preview_board, other_board=other_board)
    if "NAND.U-Boot-Env" in labels and takes_layout(manifest):
        added = with_layout(R.backup_data(backup, "NAND.U-Boot-Env"))[1]
        if added:
            rig.say("The backup's environment lacks " + ", ".join(added) + ", which Bose's U-Boot needs to read the manufacturing data and boot; they are added.")
    if (found["board"], found["model"]) != (manifest["board"], manifest["model"]):
        msg = f"the speaker is a {found['board']} and the backup is of a {manifest['board']}: not writing one over the other"
        raise RecoveryError(msg)
    if not same_unit(backup, identity):
        if MFG in labels:
            msg = "this backup is not of this speaker (its manufacturing data differs), and a speaker never gets another one's manufacturing data. Nothing was written"
            raise RecoveryError(msg)
        if not other_board:
            msg = ("this backup is not of this speaker: its manufacturing data differs from what the speaker reports, or could not be read. "
                   "Nothing was written. To write partitions of another unit's backup on purpose, add --other-board")
            raise RecoveryError(msg)
    refuse_bad(sessions, bad_set(found))
    blobs = blobs_of(sessions, found["board"])
    confirmed(rig, sessions, found["title"])
    write_sessions(rig, sessions, blobs, found["model"], identity)
    return {"model": found["model"], "sessions": len(sessions), "partitions": labels}


def rescue(rig: session.Rig, backup: Path, *, other_board: bool = False, preview_board: bool = False) -> dict:
    """Write a backup back whole, the boot chain included: the way back to the speaker's own NAND.

    NAND.Manufacturing-Data is never written. With other_board (another unit's backup) the
    speaker's own settings in NAND.Persistent-Storage are kept too.
    """
    skip = {MFG, *(UNIT_OWN if other_board else ())}
    return restore(rig, backup, [label for label, _, _ in R.PARTITIONS if label not in skip], other_board=other_board, preview_board=preview_board)


def signature(path: Path, data: bytes) -> str:
    """Return what the .sig next to path says about data, or that there is none; a .sig that does not verify refuses."""
    sig_path = path.with_name(path.name + ".sig")
    digest = hashlib.sha256(data).hexdigest()
    if not sig_path.is_file():
        return f"no {sig_path.name} next to it: unsigned, the container's CRCs are all that was checked (sha256 {digest})"
    try:
        stated = sig.check(sig_path.read_text(errors="replace"), digest)
    except ValueError as exc:
        msg = f"{sig_path.name}: {exc}. Nothing was written"
        raise RecoveryError(msg) from exc
    return f"signed by SoundTap's release key: {stated['profile']} {stated['version']} (sha256 {digest})"


def install_units(images: stu.Images, bad: set[int]) -> list:
    """Return the units of a whole install: kernel and root filesystem into the slot, the environment, then the boot chain."""
    slot = SLOT[images.kind]
    units = []
    for what, label, data in (("kernel", f"NAND.Kernel-{slot}", images.kernel), ("rootfs", f"NAND.File-System-{slot}", images.rootfs)):
        start, size = R.PART[label]
        units.append(R.Unit(f"{what}-{slot.lower()}", f"{images.names[what]}", label, start, start + size,
                            place_good(data, start, start + size, bad)))
    units.append(R.env_redundant_unit("env-redundant"))
    start, size = R.PART["NAND.U-Boot-Env"]
    if images.kind == "bose":
        units.append(R.Unit("env", "Bose's environment", "NAND.U-Boot-Env", start, start + size,
                            R.place(legacy_env(BOSE_ENV), start, start + size, dense=True)))
    else:
        units.append(R.Unit("env", "environment (erase)", "NAND.U-Boot-Env", start, start + size))
    return units + R.boot_chain_units(images.mlo, images.uboot)


def install(rig: session.Rig, stu_path: Path | None = None, images: Path | None = None, *,
            boot_chain_only: bool = False, erase_env: bool = False) -> dict:
    """Write a .stu to the speaker so it boots it with no working OS on it: SoundTap's or Bose's, by what the file is.

    boot_chain_only (or images, a built output/os/images folder) writes only SoundTap's SPL and
    U-Boot, as before; erase_env goes with it.
    """
    if bool(stu_path) == bool(images):
        msg = "give the .stu to install (or, for the boot chain alone, --images DIR)"
        raise RecoveryError(msg)
    if images or boot_chain_only:
        return install_boot_chain(rig, stu_path, images, erase_env=erase_env)
    if erase_env:
        msg = "--erase-env goes with --boot-chain-only: a whole install sets the environment itself"
        raise RecoveryError(msg)
    data = stu.read(stu_path)  # read once: the checks and the images below all come from these bytes
    chain = stu.modules(data)  # every CRC, before the board is touched; the one walk of the file
    signed = signature(stu_path, data)
    found, identity = writable_board(rig)
    taken = stu.images_of(data, chain, stu_path.name, (found["model"], found["board"], found["module"]))
    del data
    bad = bad_set(found)
    sessions = numbered(R.split(install_units(taken, bad)), f"{'SoundTap' if taken.kind == 'soundtap' else 'Bose firmware'} from {stu_path.name}")
    refuse_bad(sessions, bad)
    blobs = blobs_of(sessions, found["board"])
    rig.say(f"{stu_path.name}: {'SoundTap' if taken.kind == 'soundtap' else 'Bose firmware'}, {signed}")
    if taken.kind == "bose":
        rig.say(BOSE_WARNING)
    confirmed(rig, sessions, found["title"])
    write_sessions(rig, sessions, blobs, found["model"], identity)
    return {"model": found["model"], "kind": taken.kind, "slot": SLOT[taken.kind], "sessions": len(sessions)}


def install_boot_chain(rig: session.Rig, stu_path: Path | None, images: Path | None, *, erase_env: bool = False) -> dict:
    """Write only SoundTap's boot chain (SPL copies and U-Boot) of a release, to the model the board is.

    A .stu is checked as a whole install checks it, before the board is touched: every CRC, and
    the .sig next to it when there is one.
    """
    data, signed, chain = b"", "", None
    if stu_path:
        data = stu.read(stu_path)
        chain = stu.modules(data)  # the one walk of the file
        signed = signature(stu_path, data)
    found, identity = writable_board(rig)
    model = R.MODELS[found["model"]]
    mlo, uboot, source = refused(lambda: R.images_from_dir(images, model) if images else R.images_from_stu_bytes(data, model, str(stu_path), chain))
    refused(lambda: (R.check_mlo(mlo, source["spl"]), R.check_uboot(uboot, source["uboot"])))
    sessions = refused(lambda: R.plan(R.Request(mlo=mlo, uboot=uboot, erase_env=erase_env)))
    refuse_bad(sessions, bad_set(found))
    blobs = blobs_of(sessions, found["board"])
    if stu_path:
        rig.say(f"{stu_path.name}: SoundTap's boot chain, {signed}")
    confirmed(rig, sessions, found["title"])
    write_sessions(rig, sessions, blobs, found["model"], identity)
    return {"model": found["model"], "sessions": len(sessions), "erase_env": erase_env}
