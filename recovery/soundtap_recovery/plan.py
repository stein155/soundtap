# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The dump plan: which NAND ranges one power cycle reads, and what the board says about itself.

The RAM U-Boot reads a fixed list of ranges, so the plan is fixed too: the release's bundle
holds one U-Boot per session, built from the same plan (`soundtap-recovery bundle-spec`).
Every piece is a range inside one partition, read raw (2048 data bytes, then the page's 64 OOB
bytes), which is the form `nanddump -o` and rom-usb-restore.py's backups use.
"""

import re
from dataclasses import dataclass

from ._restore import R

PAGE = R.PAGE
OOB = R.OOB
RAW_PAGE = PAGE + OOB
PIECE = 0x1000000          # at most 16 MiB of data per piece: the board's RAM holds the raw read
# What a read session may hold, from the proof runs on the Wireless Link (33 session runs with the 5-session
# layout): U-Boot's gadget is up 58 s after the ROM, and the slowest session, 60 MiB, was done 141 s after
# the ROM. The SPL's 120 s watchdog ended none of them, nor a 195 s write session. Two sessions died, each
# in its second piece, at 81-91 s: that is not a size, and the loader's log shows no read error then. The
# likely cause is the loader ending an upload on a message that was not a packet (rndis_receive_ethernet),
# fixed since but not yet run on the speaker. So the size stays at what ran.
SESSION = 0x4000000        # at most 64 MiB of data per power cycle: 60 MiB is the largest that ran
BOOT_S = 58                # ROM to U-Boot's gadget
SECONDS_PER_MIB = 1.4      # the slowest session seen: (141 - 58) s for 60 MiB
SPL_S = 45                 # ROM to the SPL's gadget, which is when the loader's watch starts
PAUSE_S = 5                # after each piece's upload, for the loader to attach to the gadget again
MFG = "NAND.Manufacturing-Data"
MFG_NAME_AT = 0x170        # the product name in the first page of NAND.Manufacturing-Data
SYSBOOT_REG = 0x44E10040
SYSBOOT_MASK = 0x1F
SYSBOOT_SM2 = 0x0B         # 01011b: USB before NAND (ST10, WLA, ST300)
SYSBOOT_SCM = 0x12         # 10010b: NAND before USB (ST20)
GEOMETRY = {"page": PAGE, "oob": OOB, "erase": R.BLOCK}

# rt_b is the board the U-Boot's board code recognised; rt_m the module it sits on.
BOARDS = {
    "rhino": ("st10", "sm2"),
    "binky": ("wla", "sm2"),
    "ginger": ("st300", "sm2"),
    "spotty": ("st20", "scm"),
}
# The boards nobody here owns (os/models.json "preview" and "untested"), as the RAM U-Boot's board code names
# them: the tested model whose boot chain each takes, its module, the name its manufacturing
# data carries, and what it is: os/models.json's product, with "Series III" where that name is
# the Series I's too (test_models_table.py holds all four to the table). They are read and
# backed up like any board. Their SYSBOOT straps are not known, so a strap is reported and not
# held against a read; nothing is written to one unless the person says so, and never when its
# strap is the other module's (write.py).
PREVIEW = {
    "spotty3": ("st10", "sm2", "spotty", "SoundTouch 20 Series III"),
    "mojo3": ("st10", "sm2", "mojo", "SoundTouch 30 Series III"),
    "burns": ("st10", "sm2", "burns", "SoundTouch SA-5"),
    "lisa2": ("st10", "sm2", "lisa", "SoundTouch adapter"),
    "mojo": ("st20", "scm", "mojo", "SoundTouch 30"),
    "taigan": ("st20", "scm", "taigan", "SoundTouch Portable"),
    "lisa": ("st20", "scm", "lisa", "SoundTouch adapter"),
}


def row(rt_b: str | None) -> tuple[str, str] | None:
    """Return the model and module of a board code, tested or preview, or None for a board this tool does not know."""
    return BOARDS.get(rt_b) or (PREVIEW[rt_b][:2] if rt_b in PREVIEW else None)


def mfg_name(rt_b: str) -> str:
    """Return the product name the manufacturing data of a board carries: its board code, but for the Series III and the SM2 adapter."""
    return PREVIEW[rt_b][2] if rt_b in PREVIEW else rt_b


@dataclass(frozen=True)
class Piece:
    """One range of one partition, read in one go."""

    name: str      # the file name the board uploads it under
    index: int     # the partition's number: mtd<index>
    label: str
    offset: int
    length: int    # data bytes
    part: int      # the piece's number inside its partition

    @property
    def pages(self) -> int:
        """Return the pages the piece covers."""
        return self.length // PAGE

    @property
    def raw_length(self) -> int:
        """Return the bytes the board uploads: every page with its OOB."""
        return self.pages * RAW_PAGE


def pieces() -> list[Piece]:
    """Return every piece of the partition table, in flash order."""
    found = []
    for index, (label, offset, size) in enumerate(R.PARTITIONS):
        for part, start in enumerate(range(0, size, PIECE)):
            found.append(Piece(f"mtd{index}.{part}", index, label, offset + start, min(PIECE, size - start), part))
    return found


def seconds(group: list[Piece]) -> float:
    """Return how long a session of group takes after the ROM, at the slowest rate seen."""
    return BOOT_S + SECONDS_PER_MIB * sum(p.length for p in group) / 0x100000 + PAUSE_S * len(group)


def sessions() -> list[list[Piece]]:
    """Return the backup's sessions: consecutive pieces up to SESSION data bytes each."""
    out: list[list[Piece]] = [[]]
    for piece in pieces():
        if out[-1] and sum(p.length for p in out[-1]) + piece.length > SESSION:
            out.append([])
        out[-1].append(piece)
    return out


def detect_pieces() -> list[Piece]:
    """Return the one piece detect reads: the manufacturing data, which names the board."""
    return [p for p in pieces() if p.label == MFG]


def dump_spec(group: list[Piece]) -> str:
    """Return the SOUNDTAP_UBOOT_NAND_DUMP value for a session: name:offset:length pieces."""
    return " ".join(f"{p.name}:{p.offset:#x}:{p.length:#x}" for p in group)


def bundle_sessions() -> dict[str, str]:
    """Return every session of a bundle by name, with its SOUNDTAP_UBOOT_NAND_DUMP value."""
    named = {"detect": dump_spec(detect_pieces())}
    named.update({f"backup{n}": dump_spec(group) for n, group in enumerate(sessions(), 1)})
    return named


# --- what the board prints ----------------------------------------------------------------

def console(log: str) -> str:
    """Return U-Boot's console text of a loader log: the part after each `uboot: `, run together."""
    return "".join(line.partition("uboot: ")[2] for line in log.splitlines() if "uboot: " in line)


@dataclass(frozen=True)
class Board:
    """What the RAM U-Boot says about the board it runs on."""

    rt_b: str | None
    rt_m: str | None
    sysboot: int | None
    geometry_ok: bool
    bad_blocks: tuple[int, ...]


def parse_board(text: str) -> Board:
    """Read the board's identity, geometry and bad blocks from the console text."""
    ident = text.partition("DP-board")[2].partition("DP-board-end")[0]
    rt_b = re.search(r"rt_b=(\w+)", ident)
    rt_m = re.search(r"rt_m=(\w+)", ident)
    sysboot = re.search(rf"{SYSBOOT_REG:x}:\s*([0-9a-f]{{8}})", ident)
    info = text.partition("nand0")[2].partition("bad blocks")[0]
    sizes = {key: re.search(rf"{pattern}\s+(\d+)", info) for key, pattern in
             (("page", "Page size"), ("oob", "OOB size"), ("erase", "Erase size"))}
    geometry_ok = all(m and int(m.group(1)) == GEOMETRY[key] for key, m in sizes.items())
    bad = text.partition("bad blocks:")[2]
    bad = re.split(r"NAND read|crc32 for|DP-", bad, maxsplit=1)[0]
    return Board(rt_b.group(1) if rt_b else None, rt_m.group(1) if rt_m else None,
                 int(sysboot.group(1), 16) if sysboot else None, geometry_ok,
                 tuple(int(b, 16) for b in re.findall(r"\b[0-9a-f]{8}\b", bad)))


def board_crc(text: str, name: str) -> int | None:
    """Return the crc32 the board printed for piece name, or None when it never did."""
    before, marker, _ = text.rpartition(f"DP-{name}-crc")
    start = before.rfind("crc32 for ")
    if not marker or start < 0 or "==>" not in before[start:]:
        return None
    digits = "".join(before[start:].partition("==>")[2].split())
    return int(digits, 16) if re.fullmatch(r"[0-9a-f]{1,8}", digits) else None


def sent(text: str, name: str) -> bool:
    """Return whether the board says it uploaded piece name."""
    return f"DP-{name}-sent" in text


def received(log: str, name: str) -> bool:
    """Return whether the loader logged receiving all of piece name.

    The board's DP-<name>-sent comes right after the upload, while U-Boot's gadget re-enumerates
    and the loader is not attached yet, so netconsole can lose it; the loader's own line cannot be lost.
    """
    return re.search(rf"TFTP upload complete file={re.escape(name)} bytes=\d+", log) is not None
