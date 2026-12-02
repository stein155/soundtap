# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The soundtap-recovery command line: detect, backup, verify."""

import argparse
import json
import os
import shutil
import sys
from collections.abc import Callable
from pathlib import Path

from . import __version__, bundle, commands, plan, session
from .bundle import RecoveryError

LOADER_NAME = "rom-usb-loader"
EXIT_USAGE = 2


def parser() -> argparse.ArgumentParser:
    """Return the command line parser."""
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--bundle", type=Path, default=os.environ.get("SOUNDTAP_RECOVERY_BUNDLE"),
                        help="the folder with the RAM SPL and U-Boot images (default: the release folder this tool is in, or recovery/bundle)")
    common.add_argument("--loader", type=Path, help=f"the {LOADER_NAME} binary (default: in the bundle, in recovery/loader, or on PATH)")
    common.add_argument("--spl", choices=bundle.SPLS, default="sm2",
                        help="sm2 for the ST10, WLA and ST300 (the default); st20 for an ST20 held in ROM USB mode by its BUSY pad")
    common.add_argument("--power-cycle", default="", metavar="CMD", help="a command run as `CMD off` and `CMD on` to power-cycle the speaker; unset: you do it")
    common.add_argument("--wait", type=int, default=session.ROM_WAIT, metavar="SECONDS", help="how long to wait for the ROM to show up (default %(default)s)")
    ap = argparse.ArgumentParser(prog="soundtap-recovery", description="Find a SoundTouch in ROM USB mode, read which model it is, and back up its NAND. Nothing here writes to the speaker.")
    ap.add_argument("--version", action="version", version=f"soundtap-recovery {__version__}")
    sub = ap.add_subparsers(dest="command", required=True)
    detect = sub.add_parser("detect", parents=[common], help="boot the speaker's RAM U-Boot and read its model")
    detect.add_argument("--json", action="store_true", help="print the answer as JSON")
    back = sub.add_parser("backup", parents=[common], help="back up the whole NAND with OOB into a new folder, with a manifest")
    back.add_argument("folder", type=Path)
    check = sub.add_parser("verify", help="check a backup folder against its manifest")
    check.add_argument("folder", type=Path)
    check.add_argument("--json", action="store_true", help="print the answer as JSON")
    entry = sub.add_parser("entry", help="how to get a speaker into ROM USB mode")
    entry.add_argument("model", nargs="?", choices=list(session.ENTRY))
    sub.add_parser("bundle-spec", help="(maintainers) print each bundle session and its WLA_UBOOT_NAND_DUMP value")
    seal = sub.add_parser("bundle-seal", help="(maintainers) write bundle.json and SHA256SUMS for a folder of built images")
    seal.add_argument("folder", type=Path)
    seal.add_argument("--st20-mlo", type=Path, help="the release's ST20 MLO, to be cut down to the raw SPL the ROM takes")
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


def rig(args: argparse.Namespace, lister: Callable | None, sleep: Callable | None) -> session.Rig:
    """Return the session rig for the command's arguments."""
    folder = args.bundle or bundle.default_dir()
    kit = session.Rig(bundle.load(folder), find_loader(args.loader, folder), args.spl, args.power_cycle, args.wait)
    if lister:
        kit.lister = lister
    if sleep:
        kit.sleep = sleep
    return kit


def run(args: argparse.Namespace, lister: Callable | None, sleep: Callable | None) -> int:
    """Run one parsed command; return its exit status."""
    if args.command == "entry":
        print(session.entry_text(args.model))
    elif args.command == "bundle-spec":
        for name, spec in plan.bundle_sessions().items():
            print(f"{name}\t{spec}")
    elif args.command == "bundle-seal":
        bundle.seal(args.folder, args.st20_mlo)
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
                  f"bad blocks: {', '.join(found['bad_blocks']) or 'none'}")
    elif args.command == "backup":
        commands.private_umask()
        manifest = commands.backup(rig(args, lister, sleep), args.folder)
        print(f"backup of the {manifest['title']} written to {args.folder} ({len(manifest['partitions'])} partitions). "
              f"It holds the speaker's own Bose bytes: keep it local, never upload it. Check it any time with: soundtap-recovery verify {args.folder}")
    return 0


def main(argv: list[str] | None = None, *, lister: Callable | None = None, sleep: Callable | None = None) -> int:
    """Run the command line; lister and sleep replace the USB bus and the clock in tests."""
    args = parser().parse_args(argv)
    try:
        return run(args, lister, sleep)
    except RecoveryError as exc:
        print(f"soundtap-recovery: {exc}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("soundtap-recovery: interrupted; nothing was written to the speaker", file=sys.stderr)
        return 1
