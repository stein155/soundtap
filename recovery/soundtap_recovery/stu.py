# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""A .stu as install reads it: SoundTap's own package or Bose's update for this speaker.

The container is Bose's (build-stu.py, internal/stu): a chain of 0x138-byte module headers,
each followed by its image, the next header starting 0x14 bytes before the image ends. Every
CRC the container carries is checked before anything else: the package header's, and each
module's header and image CRC. Then the package is sorted the way SoundTap's U-Boot sorts a
USB stick's Update.stu (ADR 0130, rt_classify): SoundTap's when it carries soundtap-rootfs;
Bose's when its module chain is one of the stock families of the four models and its ubi.img's
version tag (27.0.6.46330.5043500@sm2/spotty+mojo+binky) names this board's module and one of
its stock variants. Only the SPL, U-Boot, kernel and root filesystem are ever taken from it.
"""

import re
import struct
import zlib
from dataclasses import dataclass
from pathlib import Path

from ._restore import R
from .bundle import RecoveryError

HDR = 0x138
OVERLAP = 0x14
NAME, NAME_END = 0x18, 0x40
SIZE_AT = 0x98
TAG_AT, IMGCRC_AT, HCRC_AT = 0xA8, 0x12C, 0x134
PKG_SIZE_AT, PKG_HCRC_AT = 0x08, 0x10
MAGIC = b"BOSE"
UIMAGE_HEADER = 64
KERNEL_MAX = R.PART["NAND.Kernel-Ping"][1]
ROOTFS_MAX = R.PART["NAND.File-System-Ping"][1]

# The SoundTap kernel module each model takes (os/models.json module_suffix).
KERNEL_SUFFIX = {"st10": "rhino", "wla": "binky", "st20": "spotty", "st300": "binky"}

# Bose's module chains of the four models (rt_bose_chains in the USB stick's U-Boot patch,
# app/internal/stu/profiles.go): the ST10 and the Wireless Link share one, the ST20 and the
# ST300 have their own. A '*' is Bose's build number, digits only.
BOSE_CHAINS = (
    ("SoftwareUpdateInstaller", "ARMUpdate", "UbootUpdate", "SCMReset_Update", "linuxPatched", "ubi.img", "MLO", "u-boot.img"),
    ("SoftwareUpdateInstaller", "ARMUpdate", "UbootUpdate", "STP_Update", "linuxPatched", "ubi.img", "MLO", "u-boot.img",
     "ginger_1.16.7.*.bos"),
    ("SoftwareUpdateInstaller", "ARMUpdate", "CC2540_Update", "SMSC_Update", "UbootUpdate", "SCMReset_Update", "linuxPatched",
     "ubi.img", "SCMBLC_CC2540_6.0.18.738.bin", "Bootloader_CE2_Release_8MB_3.x-3_8_0-942", "App_BD_DMP 3.x-3_8_0-9423_ER.bcd",
     "MLO", "u-boot.img"),
)
# The stock variants Bose's ubi.img may name each board by (rt_bose_boards): the ST10 takes its
# own package and the one it shares with the Wireless Link; the Wireless Link only the shared one.
BOSE_VARIANTS = {"rhino": ("rhino", "binky"), "binky": ("binky",), "spotty": ("spotty",), "ginger": ("ginger",)}


@dataclass(frozen=True)
class Module:
    """One module of the chain: where its header and image are, its declared size and its version tag."""

    name: str
    header: int
    image: int
    size: int
    tag: str


@dataclass(frozen=True)
class Images:
    """What install writes, taken from a package and checked."""

    kind: str          # "soundtap" or "bose"
    mlo: bytes
    uboot: bytes
    kernel: bytes
    rootfs: bytes
    names: dict        # which module each came from, and the rootfs version tag


def crc(data: bytes) -> int:
    """Return the unsigned crc32 of data."""
    return zlib.crc32(data) & 0xFFFFFFFF


def word(data: bytes, at: int) -> int:
    """Return the big-endian 32-bit word at offset at."""
    return struct.unpack_from(">I", data, at)[0]


def modules(data: bytes) -> list[Module]:
    """Return the module chain of a package whose every CRC checks out, or raise RecoveryError."""
    if len(data) < HDR or data[4:8] != MAGIC:
        msg = "this is not a .stu: it does not start with the BOSE container header"
        raise RecoveryError(msg)
    if word(data, PKG_SIZE_AT) != len(data) or word(data, PKG_HCRC_AT) != crc(data[:PKG_HCRC_AT]):
        msg = "the .stu's own header does not check out (size or CRC): the file is incomplete or damaged"
        raise RecoveryError(msg)
    found, header = [], 0
    while header + HDR <= len(data):
        size = word(data, header + SIZE_AT)
        image = header + HDR
        if size <= OVERLAP or image + size > len(data):
            break
        name = data[header + NAME:header + NAME_END].split(b"\0", 1)[0].decode("latin1")
        tag = data[header + TAG_AT:header + IMGCRC_AT].split(b"\0", 1)[0].decode("latin1")
        if word(data, header + HCRC_AT) != crc(data[header + OVERLAP:header + HCRC_AT]):
            msg = f"module {name}: its header CRC does not check out; the file is damaged"
            raise RecoveryError(msg)
        if word(data, header + IMGCRC_AT) != crc(data[image:image + size]):
            msg = f"module {name}: its image CRC does not check out; the file is damaged"
            raise RecoveryError(msg)
        found.append(Module(name, header, image, size, tag))
        header = image + size - OVERLAP
    if not found or found[-1].image + found[-1].size != len(data):
        msg = "the .stu's module chain does not end where the file does: incomplete or damaged"
        raise RecoveryError(msg)
    return found


def chain_is(names: list[str], chain: tuple[str, ...]) -> bool:
    """Return whether names is chain, a '*' in it standing for digits."""
    return len(names) == len(chain) and all(
        re.fullmatch(re.escape(want).replace(r"\*", r"\d+"), name) for name, want in zip(names, chain, strict=True))


def tag_names(tag: str, module: str, variant: str) -> bool:
    """Return whether a version tag names module and, among its variants, variant."""
    _, at, rest = tag.partition("@")
    mod, slash, variants = rest.partition("/")
    return bool(at and slash) and mod == module and variant in variants.split("+")


def payload(data: bytes, chain: list[Module], name: str) -> bytes:
    """Return a module's payload: its image without the bytes the next header takes."""
    module = next(m for m in chain if m.name == name)
    last = module is chain[-1]
    return data[module.image:module.image + module.size - (0 if last else OVERLAP)]


def uimage(image: bytes, what: str, limit: int) -> bytes:
    """Return the legacy uImage at the start of image, cut to its own length, when its CRCs check out.

    Bose's packaging leaves `Linub` in a kernel's name, which its fixsig turns back into `Linux`
    at boot; the header CRC is the one over `Linux` (flash.ValidateKernel).
    """
    if len(image) < UIMAGE_HEADER or word(image, 0) != R.UIMAGE_MAGIC:
        msg = f"{what}: not a legacy uImage"
        raise RecoveryError(msg)
    size = word(image, 12)
    header = bytearray(image[:UIMAGE_HEADER])
    struct.pack_into(">I", header, 4, 0)
    if header[32:37] == b"Linub":
        header[32:37] = b"Linux"
    if size + UIMAGE_HEADER > len(image) or crc(image[UIMAGE_HEADER:UIMAGE_HEADER + size]) != word(image, 24) or crc(bytes(header)) != word(image, 4):
        msg = f"{what}: its uImage header or data CRC is wrong"
        raise RecoveryError(msg)
    if size + UIMAGE_HEADER > limit:
        msg = f"{what}: {size + UIMAGE_HEADER:#x} bytes do not fit its {limit:#x} partition"
        raise RecoveryError(msg)
    return image[:UIMAGE_HEADER + size]


def ubi_body(data: bytes, module: Module) -> bytes:
    """Return the UBI image of a rootfs module: whichever of its two lengths is whole erase blocks (ubiBodySize)."""
    for length in (module.size, module.size - OVERLAP):
        if length % R.BLOCK == 0 and 0 < length <= ROOTFS_MAX:
            body = data[module.image:module.image + length]
            if body[:4] != b"UBI#":
                break
            return body
    msg = f"{module.name}: not a UBI image of whole 128 KiB blocks that fits the {ROOTFS_MAX:#x} root filesystem partition"
    raise RecoveryError(msg)


def refused(call: object) -> object:
    """Return call(); the release checks' refusals become RecoveryError."""
    try:
        return call()
    except R.RefusedError as exc:
        raise RecoveryError(str(exc)) from exc


def soundtap_images(name: str, data: bytes, chain: list[Module], model: str) -> Images:
    """Return what install writes from SoundTap's package for model."""
    mlo, uboot, source = refused(lambda: R.images_from_stu_bytes(data, R.MODELS[model], name))
    refused(lambda: (R.check_mlo(mlo, source["spl"]), R.check_uboot(uboot, source["uboot"])))
    names = [m.name for m in chain]
    kernel_name = f"soundtap-kernel.{KERNEL_SUFFIX[model]}"
    if kernel_name not in names:
        kernel_name = "soundtap-kernel"
    if kernel_name not in names:
        msg = f"this SoundTap package carries no kernel for the {model}"
        raise RecoveryError(msg)
    kernel = uimage(payload(data, chain, kernel_name), kernel_name, KERNEL_MAX)
    rootfs = ubi_body(data, next(m for m in chain if m.name == "soundtap-rootfs"))
    return Images("soundtap", mlo, uboot, kernel, rootfs,
                  {"spl": source["spl"], "uboot": source["uboot"], "kernel": kernel_name, "rootfs": "soundtap-rootfs"})


def bose_images(data: bytes, chain: list[Module], board: str, module: str) -> Images:
    """Return what install writes from Bose's package, when it is Bose's firmware for this board."""
    names = [m.name for m in chain]
    rootfs = next((m for m in chain if m.name == "ubi.img"), None)
    tag = rootfs.tag if rootfs else "missing"
    if not any(chain_is(names, c) for c in BOSE_CHAINS) or rootfs is None:
        msg = "this .stu is neither a SoundTap package nor Bose's firmware for a SoundTouch this tool knows"
        raise RecoveryError(msg)
    if not any(tag_names(tag, module, v) for v in BOSE_VARIANTS.get(board, ())):
        msg = f"this is Bose's firmware for another speaker (its root filesystem is {tag}; this board is {board} on {module})"
        raise RecoveryError(msg)
    # The SPL is taken whole, as the stick takes it: Bose's MLO declares more bytes than its payload holds.
    spl = next(m for m in chain if m.name == "MLO")
    mlo = data[spl.image:spl.image + spl.size]
    refused(lambda: R.check_mlo(mlo, "MLO"))
    uboot = uimage(payload(data, chain, "u-boot.img"), "u-boot.img", R.MAX_UBOOT)
    kernel = uimage(payload(data, chain, "linuxPatched"), "linuxPatched", KERNEL_MAX)
    if b"SoundTap" in kernel[32:64]:
        msg = "this package wears Bose's chain but carries a SoundTap kernel: not taken"
        raise RecoveryError(msg)
    return Images("bose", mlo, uboot, kernel, ubi_body(data, rootfs),
                  {"spl": "MLO", "uboot": "u-boot.img", "kernel": "linuxPatched", "rootfs": f"ubi.img ({tag})"})


def read(path: Path) -> bytes:
    """Return the bytes of the .stu at path, read once: every check and every image after this is taken from them."""
    try:
        return path.read_bytes()
    except OSError as exc:
        msg = f"cannot read {path}: {exc.strerror}"
        raise RecoveryError(msg) from exc


def images(data: bytes, name: str, model: str, board: str, module: str) -> Images:
    """Return what install writes from a .stu's bytes on this board, or raise RecoveryError for a package it does not take."""
    chain = modules(data)
    if any(m.name == "soundtap-rootfs" for m in chain):
        return soundtap_images(name, data, chain, model)
    return bose_images(data, chain, board, module)
