# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Feed install's .stu reader damaged packages: it refuses them or takes checked images, and never fails any other way.

A package is an owner's file. The mutations keep every CRC of the container right, since a wrong
one is refused at the door, and change what lies behind them: the modules, their names, sizes,
version tags and the first bytes of their images. A normal run does a fixed few hundred of them;
SOUNDTAP_FUZZ_SECONDS=N searches for N seconds from a new seed, which a failure names;
SOUNDTAP_FUZZ_SEED=S runs that search again.
"""

import os
import random
import struct
import sys
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "recovery"))

from release_images import crc, make_stu  # noqa: E402
from soundtap_recovery import stu  # noqa: E402
from soundtap_recovery._restore import R  # noqa: E402
from soundtap_recovery.bundle import RecoveryError  # noqa: E402
from test_install import bose_stu, soundtap_stu  # noqa: E402

BOARDS = (("st10", "rhino", "sm2"), ("wla", "binky", "sm2"), ("st20", "spotty", "sm2"), ("st300", "ginger", "sm2"))
ROUNDS = 300
HDR, OVERLAP = R.STU_HDR, R.STU_OVERLAP


def split(data: bytes) -> list[tuple[str, bytes, str]]:
    """Return a good package as make_stu's (name, payload, tag) rows."""
    chain = stu.modules(data)
    return [(m.name, stu.payload(data, chain, m.name), m.tag) for m in chain]


def seal(data: bytearray) -> bytes:
    """Set every CRC and the package size of a container, as far as its chain can be walked."""
    header = 0
    while header + HDR <= len(data):
        size = struct.unpack_from(">I", data, header + R.STU_SIZE_OFF)[0]
        image = header + HDR
        if size <= OVERLAP or image + size > len(data):
            break
        struct.pack_into(">I", data, header + R.STU_IMGCRC_OFF, crc(bytes(data[image:image + size])))
        if header == 0:
            struct.pack_into(">I", data, R.STU_PKG_SIZE_OFF, len(data))
            struct.pack_into(">I", data, R.STU_PKG_HCRC_OFF, crc(bytes(data[:R.STU_PKG_HCRC_OFF])))
        struct.pack_into(">I", data, header + R.STU_HCRC_OFF, crc(bytes(data[header + OVERLAP:header + R.STU_HCRC_OFF])))
        header = image + size - OVERLAP
    return bytes(data)


def drop(_rng: random.Random, rows: list, at: int, _names: list[str]) -> None:
    """Take a module out."""
    if len(rows) > 1:
        del rows[at]


def repeat(rng: random.Random, rows: list, at: int, _names: list[str]) -> None:
    """Put a module in a second time."""
    rows.insert(rng.randrange(len(rows) + 1), rows[at])


def swap(rng: random.Random, rows: list, at: int, _names: list[str]) -> None:
    """Change two modules' places."""
    other = rng.randrange(len(rows))
    rows[at], rows[other] = rows[other], rows[at]


def rename(rng: random.Random, rows: list, at: int, names: list[str]) -> None:
    """Give a module another one's name."""
    rows[at] = (rng.choice(names), *rows[at][1:])


def cut(rng: random.Random, rows: list, at: int, _names: list[str]) -> None:
    """Cut a module's image short, at the lengths the image checks turn on and anywhere."""
    name, payload, tag = rows[at]
    rows[at] = (name, payload[:rng.choice((1, 4, 63, 64, 65, 0x20B, 0x20C, rng.randrange(1, len(payload) + 1)))], tag)


def retag(rng: random.Random, rows: list, at: int, _names: list[str]) -> None:
    """Give a module another version tag."""
    rows[at] = (*rows[at][:2], rng.choice(("", "@", "@/", "1@sm2/", "1@sm2/binky", "x@sm2/rhino+binky+", "@" * 0x80)))


def scribble(rng: random.Random, rows: list, at: int, _names: list[str]) -> None:
    """Change bytes in the headers the image checks read: a uImage's 64 bytes, an SPL's first 0x20c."""
    name, payload, tag = rows[at]
    body = bytearray(payload)
    for _ in range(rng.randint(1, 4)):
        spot = rng.randrange(min(len(body), rng.choice((16, 64, 0x20C))))
        body[spot] = rng.choice((0, 1, 0x7F, 0x80, 0xFF, rng.randrange(256)))
    rows[at] = (name, bytes(body), tag)


STEPS = (drop, repeat, swap, rename, cut, retag, scribble, scribble)


def mutated(rng: random.Random, rows: list[tuple[str, bytes, str]], names: list[str]) -> bytes:
    """Return a sealed package a few steps away from rows."""
    rows = list(rows)
    for _ in range(rng.randint(1, 3)):
        rng.choice(STEPS)(rng, rows, rng.randrange(len(rows)), names)
    data = bytearray(make_stu(rows))
    if rng.randrange(3) == 0:
        # The container's own fields: a size, a name or a tag of some header, written over raw.
        header = rng.choice([sum(HDR + len(payload) for _, payload, _ in rows[:index]) for index in range(len(rows))])
        field = rng.choice((R.STU_SIZE_OFF, R.STU_NAME_OFF, R.STU_NAME_END - 1, R.STU_TAG_OFF, R.STU_IMGCRC_OFF - 1, 4))
        struct.pack_into(">I", data, header + field, rng.choice((0, OVERLAP, OVERLAP + 1, 0xFFFFFFFF, rng.getrandbits(32),
                                                                 rng.randrange(len(data)))))
    return seal(data)


class StuFuzz(unittest.TestCase):
    """install's reader against packages that are wrong behind right CRCs."""

    def check(self, data: bytes) -> None:
        """Hold what every board makes of data to: refused, or four images that pass their own checks."""
        for model, board, module in BOARDS:
            try:
                images = stu.images(data, "fuzz.stu", model, board, module)
            except RecoveryError:
                continue
            R.check_mlo(images.mlo, "taken SPL")
            R.check_uboot(images.uboot, "taken U-Boot")
            self.assertEqual(stu.uimage(images.kernel, "taken kernel", stu.KERNEL_MAX), images.kernel)
            self.assertEqual(images.rootfs[:4], b"UBI#")
            self.assertEqual(len(images.rootfs) % R.BLOCK, 0)
            self.assertLessEqual(len(images.rootfs), stu.ROOTFS_MAX)

    def test_mutated_packages(self) -> None:
        """A package wrong behind right CRCs is refused or yields checked images."""
        seconds = float(os.environ.get("SOUNDTAP_FUZZ_SECONDS", "0"))
        seed = int(os.environ.get("SOUNDTAP_FUZZ_SEED", random.SystemRandom().getrandbits(32) if seconds else 20261224))
        rng = random.Random(seed)  # noqa: S311 - a test's mutations, not a secret
        good = [split(soundtap_stu(rootfs_blocks=1)), split(bose_stu())]
        names = sorted({name for rows in good for name, _, _ in rows} | {"soundtap-kernel", "soundtap-spl", "soundtap-uboot", ""})
        for rows in good:
            self.check(make_stu(rows))
        until, done = time.monotonic() + seconds, 0
        while done < ROUNDS or time.monotonic() < until:
            done += 1
            data = mutated(rng, rng.choice(good), names)
            try:
                self.check(data)
            except Exception as exc:
                if seconds:
                    (Path(os.environ.get("SOUNDTAP_FUZZ_OUT", ".")) / f"stu-fuzz-crash-{seed}-{done}.stu").write_bytes(data)
                msg = f"seed {seed}, round {done}, a package of {len(data)} bytes"
                raise AssertionError(msg) from exc


if __name__ == "__main__":
    unittest.main()
