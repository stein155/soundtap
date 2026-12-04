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


def make_kernel(name: bytes, size: int = 0x3000, *, linub: bool = False) -> bytes:
    """Build a legacy kernel uImage; with linub its name says Linub, as Bose packs it, and the header CRC is the one over Linux."""
    data = bytes((i * 13) & 0xFF for i in range(size))
    def header(hcrc: int, title: bytes) -> bytes:
        return struct.pack(">7I4B32s", UIMAGE_MAGIC, hcrc, 0, len(data), 0x80008000, 0x80008000,
                           crc(data), 5, 2, 2, 0, title)
    image = header(crc(header(0, name)), name) + data
    return image.replace(b"Linux", b"Linub", 1) if linub else image


def make_ubi(blocks: int = 2, seed: int = 0) -> bytes:
    """Build a UBI image of whole 128 KiB erase blocks."""
    return b"".join(b"UBI#" + bytes([seed + n]) * (0x20000 - 4) for n in range(blocks))


def make_stu(modules: list[tuple[str, bytes, str]]) -> bytes:
    """Build a .stu as build-stu.py does: each (name, payload, version tag) after its 0x138-byte header, every CRC set.

    A module's declared size runs 0x14 bytes into the next header, except the last one's.
    """
    hdr, overlap = 0x138, 0x14
    out, heads = bytearray(), []
    for index, (name, payload, tag) in enumerate(modules):
        head = bytearray(hdr)
        head[4:8] = b"BOSE" if index == 0 else b"\0" * 4
        head[0x18:0x18 + len(name)] = name.encode()
        head[0xA8:0xA8 + len(tag)] = tag.encode()
        size = len(payload) + (0 if index == len(modules) - 1 else overlap)
        struct.pack_into(">I", head, 0x98, size)
        heads.append((len(out), size))
        out += head + payload
    for at, size in heads:
        image = at + hdr
        struct.pack_into(">I", out, at + 0x12C, crc(bytes(out[image:image + size])))
        struct.pack_into(">I", out, at + 0x134, crc(bytes(out[at + overlap:at + 0x134])))
    struct.pack_into(">I", out, 0x08, len(out))
    struct.pack_into(">I", out, 0x10, crc(bytes(out[:0x10])))
    return bytes(out)
