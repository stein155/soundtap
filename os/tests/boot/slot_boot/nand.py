# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The chip: the export of the install gate turned into the NAND image QEMU's am335x machine reads.

The gate's flash is nandsim's, whose spare area (OOB) holds Linux's software ECC. The speaker's
GPMC writes BCH8 there, in the layout of U-Boot and Linux for a 2 KiB page: two marker bytes,
then 14 bytes per 512 bytes of data, 13 of code and a zero. So the export carries the data alone
and to_image() adds the spare area as the speaker's controller would have written it.
"""
import re
import struct
import sys
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path
from typing import NamedTuple

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "support"))
import uboot_recipes

PAGE, OOB, BLOCK = 2048, 64, 128 * 1024
SECTOR = 512
CHIP = 256 * 1024 * 1024
ERASED_PAGE, ERASED_BLOCK = b"\xff" * PAGE, b"\xff" * BLOCK
IMAGE_BLOCK = BLOCK // PAGE * (PAGE + OOB)
MARKER, CODE = 2, 13

# x^104 mod the generator of BCH(8191, 8087): m=13, t=8, primitive polynomial 0x201b.
GENERATOR = 0x15F914E07B0C138741C5C4FB23
CODE_BITS = 8 * CODE
WORDS = struct.Struct(f">{SECTOR // 2}H")


def code_table() -> list[int]:
    """Return the remainder of every 16-bit word followed by 104 zero bits."""
    table = [0] * 65536
    value = GENERATOR
    for bit in range(16):
        table[1 << bit] = value
        value <<= 1
        if value >> CODE_BITS:
            value ^= (1 << CODE_BITS) | GENERATOR
    for word in range(1, 65536):
        low = word & -word
        table[word] = table[word ^ low] ^ table[low]
    return table


CODES = code_table()


def bch8(sector: bytes) -> bytes:
    """Return the 13 bytes of BCH8 code over 512 bytes, as the GPMC gives them to the driver."""
    value, low = 0, (1 << (CODE_BITS - 16)) - 1
    for word in WORDS.unpack(sector):
        value = ((value & low) << 16) ^ CODES[(value >> (CODE_BITS - 16)) ^ word]
    return value.to_bytes(CODE, "big")


def spare(page: bytes) -> bytes:
    """Return the 64 spare bytes of a written page: the free marker, then the code of each sector."""
    code = b"".join(bch8(page[at:at + SECTOR]) + b"\0" for at in range(0, PAGE, SECTOR))
    return (b"\xff" * MARKER + code).ljust(OOB, b"\xff")


class Export(NamedTuple):
    """One NAND the install gate left: its data and the scenario that made it."""

    data: bytearray
    facts: dict[str, str]

    @property
    def bad_blocks(self) -> set[int]:
        """The factory bad blocks of the scenario."""
        return {int(block) for block in self.facts["badblocks"].split(",") if block}


def read_export(path: Path) -> Export:
    """Read what nandsim-install-test.sh exported: the data of the chip, then a block of text."""
    raw = path.read_bytes()
    text = raw[CHIP:].rstrip(b"\0").decode("ascii", "replace")
    facts = dict(line.split("=", 1) for line in text.splitlines() if "=" in line)
    missing = {"scenario", "variant", "module", "running", "installed", "badblocks", "package"} - set(facts)
    if missing:
        msg = f"{path}: not a finished export of the install gate, it lacks {', '.join(sorted(missing))}"
        raise SystemExit(msg)
    return Export(bytearray(raw[:CHIP]), facts)


def partitions() -> dict[str, tuple[int, int]]:
    """Return each partition's offset and size, from the table our boot recipes carry (mtdparts)."""
    found = re.findall(r"(0x[0-9A-Fa-f]+)@(0x[0-9A-Fa-f]+)\(([^)]+)\)", uboot_recipes.MTDPARTS.decode())
    return {name: (int(offset, 16), int(size, 16)) for size, offset, name in found}


def write_partition(export: Export, name: str, content: bytes) -> None:
    """Erase the partition and write content at its start, over good blocks only, as nandwrite and `nand read` skip bad ones."""
    offset, size = partitions()[name]
    export.data[offset:offset + size] = b"\xff" * size
    good = [at for at in range(offset, offset + size, BLOCK) if at // BLOCK not in export.bad_blocks]
    pieces = [content[at:at + BLOCK] for at in range(0, len(content), BLOCK)]
    if len(pieces) > len(good):
        msg = f"{name}: {len(content)} bytes do not fit"
        raise SystemExit(msg)
    for at, piece in zip(good, pieces, strict=False):
        export.data[at:at + len(piece)] = piece


def read_partition(export: Export, name: str) -> bytes:
    """Return the data of the partition's good blocks."""
    offset, size = partitions()[name]
    return b"".join(export.data[at:at + BLOCK] for at in range(offset, offset + size, BLOCK)
                    if at // BLOCK not in export.bad_blocks)


# The spare area of every page seen: the boards share a rootfs, and each chip is written a few times.
KNOWN: dict[bytes, bytes] = {}


def learn(exports: list[Export]) -> None:
    """Compute the spare area of every page on these chips once, on all processors."""
    pages = {bytes(export.data[at:at + PAGE]) for export in exports for at in range(0, CHIP, PAGE)}
    todo = list(pages - {ERASED_PAGE} - set(KNOWN))
    with ProcessPoolExecutor() as pool:
        KNOWN.update(zip(todo, pool.map(spare, todo, chunksize=256), strict=True))


def image_page(page: bytes) -> bytes:
    """Return a page with its spare area; an erased one has nothing in it."""
    if page == ERASED_PAGE:
        return page + b"\xff" * OOB
    if page not in KNOWN:
        KNOWN[page] = spare(page)
    return page + KNOWN[page]


def image_block(export: Export, block: int) -> bytes:
    """Return an eraseblock as the machine reads it: every page with its spare area, a bad block marked."""
    if block in export.bad_blocks:
        return b"\0" * IMAGE_BLOCK
    data = bytes(export.data[block * BLOCK:(block + 1) * BLOCK])
    if data == ERASED_BLOCK:
        return b"\xff" * IMAGE_BLOCK
    return b"".join(image_page(data[at:at + PAGE]) for at in range(0, BLOCK, PAGE))


def to_image(export: Export, path: Path) -> None:
    """Write the whole chip as the machine reads it."""
    with path.open("wb") as out:
        for block in range(CHIP // BLOCK):
            out.write(image_block(export, block))


def update_image(before: Export, after: Export, path: Path) -> None:
    """Turn the image of one chip into that of the same chip with other data, block by block."""
    with path.open("r+b") as out:
        for block in range(CHIP // BLOCK):
            at = slice(block * BLOCK, (block + 1) * BLOCK)
            if before.data[at] != after.data[at]:
                out.seek(block * IMAGE_BLOCK)
                out.write(image_block(after, block))
