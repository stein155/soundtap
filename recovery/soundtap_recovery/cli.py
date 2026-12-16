# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The soundtap-recovery command line: detect, backup and verify read; install, rescue and restore write the NAND."""

import argparse
import json
import os
import shutil
import sys
from collections.abc import Callable
from pathlib import Path

from . import __version__, bundle, commands, plan, session, write
from .bundle import RecoveryError

LOADER_NAME = "rom-usb-loader"
EXIT_USAGE = 2
DONE = ("Unplug the USB cable to boot it; if it does not start within a minute, cut its power for a few seconds. "
        "Before installing SoundTap 0.1.0-alpha.33 or older from Bose's software, cut its power first.")


def parser() -> argparse.ArgumentParser:
    """Return the command line parser."""
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--bundle", type=Path, default=os.environ.get("SOUNDTAP_RECOVERY_BUNDLE"),
                        help="the folder with the RAM SPL and U-Boot images (default: the release folder this tool is in, or recovery/bundle)")
    common.add_argument("--loader", type=Path, help=f"the {LOADER_NAME} binary (default: in the bundle, in recovery/loader, or on PATH)")
    common.add_argument("--power-cycle", default="", metavar="CMD", help="a command run as `CMD off` and `CMD on` to power-cycle the speaker; unset: you do it")
    common.add_argument("--from-session", type=int, default=1, metavar="N",
                        help="(expert) after a write that stopped at session N, start there: sessions before it stay as written and confirmed")
    common.add_argument("--wait", type=int, default=session.ROM_WAIT, metavar="SECONDS", help="how long to wait for the ROM to show up (default %(default)s)")
    ap = argparse.ArgumentParser(
        prog="soundtap-recovery",
        description="Find a SoundTouch in ROM USB mode, read which model it is, and back up its NAND. "
                    "detect, backup and verify write nothing to the speaker; install, rescue and restore erase and write its NAND.")
    ap.add_argument("--version", action="version", version=f"soundtap-recovery {__version__}")
    sub = ap.add_subparsers(dest="command", required=True)
    detect = sub.add_parser("detect", parents=[common], help="boot the speaker's RAM U-Boot and read its model")
    detect.add_argument("--json", action="store_true", help="print the answer as JSON")
    back = sub.add_parser("backup", parents=[common], help="back up the whole NAND with OOB into a new folder, with a manifest")
    back.add_argument("folder", type=Path)
    inst = sub.add_parser("install", parents=[common], help="write a .stu (SoundTap's or Bose's update for this model) so the speaker boots it (erases and writes NAND)")
    inst.add_argument("stu", type=Path, nargs="?", help="the .stu to install; a FILE.stu.sig next to it must verify")
    inst.add_argument("--boot-chain-only", action="store_true", help="(expert) write only SoundTap's SPL and U-Boot from the .stu")
    inst.add_argument("--images", type=Path, help="(expert) write only the boot chain of a built output/os/images folder (with SHA256SUMS)")
    inst.add_argument("--erase-env", action="store_true", help="(expert, with the boot chain only) also erase both environment copies")
    resc = sub.add_parser("rescue", parents=[common], help="write a whole backup back, boot chain included, to the speaker it came from (erases and writes NAND)")
    resc.add_argument("folder", type=Path, help="a backup folder made by `soundtap-recovery backup`")
    resc.add_argument("--other-board", action="store_true", help="(expert) write another unit's backup of the same model; this speaker keeps its manufacturing data and settings")
    resc.add_argument("--preview-board", action="store_true", help="(expert) write to a preview board, which this tool has never written and whose SYSBOOT straps are not confirmed")
    rest = sub.add_parser("restore", parents=[common], help="write partitions of a backup back to the speaker it came from (erases and writes NAND)")
    rest.add_argument("folder", type=Path, help="a backup folder made by `soundtap-recovery backup`")
    rest.add_argument("--partition", action="append", required=True, metavar="NAME", help="a partition to write back (mtdN or a label such as NAND.Kernel-Ping); repeatable")
    rest.add_argument("--other-board", action="store_true", help="write partitions of a backup of another unit of this model (never its manufacturing data)")
    rest.add_argument("--preview-board", action="store_true", help="(expert) write to a preview board, which this tool has never written and whose SYSBOOT straps are not confirmed")
    check = sub.add_parser("verify", help="check a backup folder against its manifest")
    check.add_argument("folder", type=Path)
    check.add_argument("--json", action="store_true", help="print the answer as JSON")
    entry = sub.add_parser("entry", help="how to get a speaker into ROM USB mode")
    entry.add_argument("model", nargs="?", choices=list(session.ENTRY))
    sub.add_parser("bundle-spec", help="(maintainers) print each bundle session and its SOUNDTAP_UBOOT_NAND_DUMP value")
    seal = sub.add_parser("bundle-seal", help="(maintainers) write bundle.json and SHA256SUMS for a folder of built images")
    seal.add_argument("folder", type=Path)
    return ap


def find_loader(arg: Path | None, folder: Path) -> Path:
    """Return the rom-usb-loader binary: the argument, the bundle's, the checkout's build or the one on PATH."""
    for path in (arg, folder / LOADER_NAME, bundle.HERE / "loader" / LOADER_NAME):
        if path is not None and path.is_file() and os.access(path, os.X_OK):
            return path
    found = shutil.which(LOADER_NAME)
    if found:
        return Path(found)
    msg = f"{LOADER_NAME} not found: build it with `make -C recovery/loader` (needs libusb), or pass --loader"
    raise RecoveryError(msg)


def rig(args: argparse.Namespace, lister: Callable | None, sleep: Callable | None, ask: Callable | None = None) -> session.Rig:
    """Return the session rig for the command's arguments."""
    folder = args.bundle or bundle.default_dir()
    kit = session.Rig(bundle.load(folder), find_loader(args.loader, folder), args.power_cycle, args.wait)
    kit.first_session = args.from_session
    if lister:
        kit.lister = lister
    if sleep:
        kit.sleep = sleep
    if ask:
        kit.ask = ask
    return kit


def run(args: argparse.Namespace, lister: Callable | None, sleep: Callable | None, ask: Callable | None = None) -> int:
    """Run one parsed command; return its exit status."""
    if args.command == "entry":
        print(session.entry_text(args.model))
    elif args.command == "bundle-spec":
        for name, spec in plan.bundle_sessions().items():
            print(f"{name}\t{spec}")
    elif args.command == "bundle-seal":
        bundle.seal(args.folder)
    elif args.command == "verify":
        problems = commands.verify(args.folder)
        print(json.dumps({"ok": not problems, "problems": problems}, indent=2) if args.json else
              ("backup ok" if not problems else "\n".join(f"problem: {p}" for p in problems)))
        return 1 if problems else 0
    elif args.command == "detect":
        found = commands.detect(rig(args, lister, sleep))
        if args.json:
            print(json.dumps(found, indent=2))
        else:
            print(f"model: {found['model']} ({found['title']})\nboard: {found['board']} on {found['module']}, SYSBOOT {found['sysboot']}\n"
                  f"bad blocks: {', '.join(found['bad_blocks']) or 'none'}"
                  + ("\npreview board: nobody has run SoundTap or this tool's writes on one. It can be backed up; its SYSBOOT value above is worth reporting" if found["preview"] else ""))
    elif args.command == "restore":
        done = write.restore(rig(args, lister, sleep, ask), args.folder, args.partition, other_board=args.other_board, preview_board=args.preview_board)
        print(f"wrote {', '.join(done['partitions'])} in {done['sessions']} session(s); the board said it was done and reset itself. "
              f"Back it up again to compare: soundtap-recovery backup NEWFOLDER")
    elif args.command == "install":
        done = write.install(rig(args, lister, sleep, ask), args.stu, args.images, boot_chain_only=args.boot_chain_only, erase_env=args.erase_env)
        what = (f"{'SoundTap' if done['kind'] == 'soundtap' else 'Bose firmware'} into the {done['slot']} slot, with its boot chain and environment,"
                if "kind" in done else "the release's boot chain")
        print(f"wrote {what} in {done['sessions']} session(s); the board said each was done. {DONE}")
    elif args.command == "rescue":
        done = write.rescue(rig(args, lister, sleep, ask), args.folder, other_board=args.other_board, preview_board=args.preview_board)
        print(f"wrote the backup back ({len(done['partitions'])} partitions) in {done['sessions']} session(s); the board said each was done. {DONE}")
    elif args.command == "backup":
        commands.private_umask()
        manifest = commands.backup(rig(args, lister, sleep), args.folder)
        print(f"backup of the {manifest['title']} written to {args.folder} ({len(manifest['partitions'])} partitions). "
              f"It holds the speaker's own Bose bytes: keep it local, never upload it. Check it any time with: soundtap-recovery verify {args.folder}")
    return 0


def main(argv: list[str] | None = None, *, lister: Callable | None = None, sleep: Callable | None = None, ask: Callable | None = None) -> int:
    """Run the command line; lister, sleep and ask replace the USB bus, the clock and the typed confirmation in tests."""
    args = parser().parse_args(argv)
    try:
        return run(args, lister, sleep, ask)
    except RecoveryError as exc:
        print(f"soundtap-recovery: {exc}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("soundtap-recovery: interrupted; if this was install, rescue or restore the speaker may hold a partial write: run the same command again", file=sys.stderr)
        return 1
