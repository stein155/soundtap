# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Release images as small as the real checks allow, for the restore and install tests."""

import hashlib
import struct
import zlib
from pathlib import Path

UIMAGE_MAGIC = 0x27051956


def crc(data: bytes) -> int:
    """Return the unsigned crc32 of data."""
    return zlib.crc32(data) & 0xFFFFFFFF


def make_mlo(seed: int, size: int = 0x5000) -> bytes:
    """Build a NAND-form SPL whose body starts with a branch, as mkimage makes one."""
    body = bytes([0x0F, 0x00, 0x00, 0xEA]) + bytes((seed + i) & 0xFF for i in range(size - 4))
    head = bytearray(b"\xff" * 0x200)
    struct.pack_into("<I", head, 0, 0x40)
    head[0x14:0x1E] = b"CHSETTINGS"
    # As mkimage writes it: the size counts the 8-byte GP header too.
    return bytes(head) + struct.pack("<II", len(body) + 8, 0x402F0400) + body


def make_uboot(size: int = 0x81234) -> bytes:
    """Build a legacy U-Boot uImage of size bytes with correct CRCs."""
    data = bytes((i * 7) & 0xFF for i in range(size - 64))
    def header(hcrc: int) -> bytes:
        return struct.pack(">7I4B32s", UIMAGE_MAGIC, hcrc, 0, len(data), 0x80100000, 0x80100000,
                           crc(data), 17, 2, 5, 0, b"U-Boot SoundTap RAM net")
    return header(crc(header(0))) + data


def write_images(root: Path, mlo: bytes, uboot: bytes, *, sums: bool = True) -> None:
    """Write a built images directory, with its SHA256SUMS unless sums is false."""
    files = {"spl/MLO": mlo, "uboot/u-boot.img": uboot}
    for rel, data in files.items():
        (root / rel).parent.mkdir(parents=True, exist_ok=True)
        (root / rel).write_bytes(data)
    if sums:
        (root / "SHA256SUMS").write_text("".join(
            f"{hashlib.sha256(d).hexdigest()}  {rel}\n" for rel, d in files.items()))
