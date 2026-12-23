#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""A stand-in for rom-usb-loader and the board behind it, for the soundtap-recovery tests.

It takes the loader's command line. The "RAM U-Boot" it is given is a text file holding the
SOUNDTAP_UBOOT_NAND_DUMP pieces the real build would bake into its bootcmd; this program plays
that bootcmd against a fake NAND and writes what the board would print to its log and the
pieces it would upload into --upload-dir. FAKE_BOARD (JSON) shapes the board.

Given --watch-file it plays the generic restore U-Boot instead: it checks the blob against
its own header the way the bootcmd does, and says RU-complete, or what FAKE_BOARD says goes
wrong ("blob": "refused" | "failed" | "silent"; "blob_board": the board code the write session
reads, when another board than the detected one comes up). "restart" (properties of the board a
first boot printed) plays a read the loader started over. FAKE_SAVE names a folder that keeps a copy of the blob.
"""

import json
import os
import re
import struct
import sys
import time
import zlib
from pathlib import Path

PAGE = 2048
OOB = 64
HEADER_LEN = 32


def page(number: int, salt: int) -> bytes:
    """Return one raw page of the fake NAND: 2048 data bytes and 64 OOB bytes."""
    seed = struct.pack("<II", number, salt)
    return (seed * (PAGE // len(seed))) + (seed * (OOB // len(seed)))


def say(text: str) -> None:
    """Write one U-Boot console fragment to the log the way the loader does."""
    sys.stdout.write(f"[ {int(time.monotonic() * 1000) % 100000}ms] stage=UBOOT session=3 uboot: {text} \n")
    sys.stdout.flush()


def say_header(board: dict) -> None:
    """Print the board identity and the NAND geometry."""
    for line in ("DP-start", "DP-board"):
        say(line)
    if "rt_b" in board:
        say(f"rt_b={board['rt_b']}")
        say(f"rt_m={board['rt_m']}")
    say(f"44e10040: {board['sysboot']:08x}    ..@.")
    say("DP-board-end")
    say("Device 0: nand0, sector size 128 KiB")
    for key, value in (("Page size", PAGE), ("OOB size", OOB), ("Erase size", 131072)):
        say(f"  {key}   {value} b")
    say("Device 0 bad blocks:")
    for block in board.get("bad", []):
        say(f"  {block:08x}")


def blob_holds(blob: bytes) -> bool:
    """Return whether blob is what the generic U-Boot sources: its magic, total length, body length and crc32 all agree."""
    if len(blob) < HEADER_LEN:
        return False
    magic, total, length, _reserved = struct.unpack("<4sIII", blob[:16])
    crc = blob[16:24].decode("ascii", "replace")
    body = blob[HEADER_LEN:]
    return magic == b"SRB1" and total == len(blob) and length + HEADER_LEN == total and f"{zlib.crc32(body) & 0xFFFFFFFF:08x}" == crc


def play_write(args: list[str], board: dict) -> int:
    """Play the generic restore U-Boot: take the blob, check its header, and say how the script went."""
    given = args.index("--watch-file")
    blob = Path(args[given + 3]).read_bytes()
    if "FAKE_SAVE" in os.environ:
        Path(os.environ["FAKE_SAVE"], f"blob{len(list(Path(os.environ['FAKE_SAVE']).iterdir()))}").write_bytes(blob)
    say("RU-start")
    mode = board.get("blob", "")
    named = re.search(rb"itest\.s x\$\{rt_b\} == x(\w+);", blob)
    if mode == "lost":
        say("RU-fetch-failed")
        time.sleep(board.get("linger", 0))  # the loader keeps looking for the gadget the reset took away
    elif not blob_holds(blob) or mode == "refused":
        say("RU-blob-refused")
    elif named and named.group(1).decode() != board.get("blob_board", board.get("rt_b")):
        say("RU-failed-board")
    elif mode == "failed":
        say("RU-failed-backup-kernel-ping")
    elif mode == "flaky" and sum("--watch-file" in c for c in Path(os.environ["FAKE_CALLS"]).read_text().splitlines()) <= board["flaky"]:
        pass  # says nothing: the first board["flaky"] sessions are lost
    elif mode != "silent":
        say("RU-complete")
    return 0


def main() -> int:
    """Play one session; return the loader's exit status."""
    args = sys.argv[1:]
    if "--check" in args:
        return 0 if all(Path(a).is_file() for a in args if a.endswith(("MLO", "u-boot.img"))) else 1
    board = json.loads(os.environ["FAKE_BOARD"])
    if "FAKE_CALLS" in os.environ:
        with Path(os.environ["FAKE_CALLS"]).open("a") as calls:
            calls.write(" ".join(args) + "\n")
    if "--watch-file" in args:
        return play_write(args, board) if Path(args[args.index("--uboot-sha256") + 2]).is_file() else 1
    upload = Path(args[args.index("--upload-dir") + 1])
    pieces = Path(args[args.index("--uboot-sha256") + 3]).read_text().split()
    mlo = Path(args[args.index("--uboot-sha256") + 2])
    if board.get("no_rom") or not mlo.is_file():
        return 1
    if board.get("no_uboot"):
        sys.stdout.write("[ 9000ms] stage=SPL session=3 attempt 3 did not reach U-Boot's gadget\n")
        sys.stdout.flush()
        return 1
    if "restart" in board:
        # A first boot that told another board apart and then lost its host: the loader starts it over.
        say_header({**board, **board["restart"]})
        sys.stdout.write("[ 120000ms] stage=ROM session=1 board is back in the ROM; serving the MLO again, boot 2 of 3\n")
    say_header(board)
    for piece in pieces:
        name, offset, length = piece.split(":")
        first, count = int(offset, 0) // PAGE, int(length, 0) // PAGE
        data = bytearray(b"".join(page(first + n, board.get("salt", 0)) for n in range(count)))
        if name == board.get("mfg_piece") and "mfg_name" in board:
            data[0x170:0x170 + 16] = board["mfg_name"].encode().ljust(16, b"\0")
        say("NAND read: device 0 offset ")
        say(f"crc32 for 82000000 ... {0x82000000 + len(data) - 1:08x} ==> ")
        crc = zlib.crc32(bytes(data)) & 0xFFFFFFFF
        if name in board.get("bad_crc", []):
            crc ^= 1
        for index in range(0, 8, 2):
            say(f"{crc:08x}"[index:index + 2])
        say(f"DP-{name}-crc")
        if name in board.get("lost", []):
            continue
        if name in board.get("short", []):
            data = data[:-100]
        (upload / name).write_bytes(bytes(data))
        say(f"DP-{name}-sent")
    say("DP-end")
    return 0


if __name__ == "__main__":
    sys.exit(main())
