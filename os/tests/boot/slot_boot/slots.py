# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""What the test puts on the exported chip, and what it reads off it: the other slot, the environment, the board's name."""
import os
import struct
import subprocess
import sys
import tempfile
import zlib
from collections.abc import Iterator
from pathlib import Path
from typing import NamedTuple

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "support"))
import models_gen
import stu_check
import uboot_env

from . import nand

DTS = Path(__file__).resolve().parents[3] / "board/common/dts/ti/omap"
TOOLS = Path("/opt/soundtap-boot")
KERNEL_LOAD = 0x80008000
STAND_IN_NAME = "Linux-stand-in"
MFG_VARIANT = 0x170
# A UBIFS node starts with this and has its kind in byte 20: a directory entry, file data.
UBIFS_MAGIC = b"\x31\x18\x10\x06"
DATA_NODE, DENT_NODE = 1, 2
# The two environment copies our U-Boot reads: the partition and the offset in it (ADR 0010).
ENV_COPIES = (("NAND.U-Boot-Env", 0), ("NAND.U-Boot", uboot_env.REDUNDANT_OFFSET))


class Board(NamedTuple):
    """A row of os/models.json, as far as the boot goes."""

    name: str
    stock_name: str
    module: str
    dtb: str
    kernel: str
    kernel_name: str
    model: str
    adc: int
    mfg: str

    @property
    def stock_dtb(self) -> str:
        """The tree's name in a slot with Bose's software."""
        return f"{self.stock_name}_{self.module}.dtb"

    @property
    def stock_tree(self) -> str:
        """The model string of the stand-in's tree."""
        return f"stand-in for {self.stock_dtb}"


def tree_model(dts: str) -> str:
    """Return the model a device tree of ours names, which Linux logs when it starts on it."""
    source = (DTS / f"{dts}.dts").read_text()
    return source.split('\tmodel = "', 1)[1].split('"', 1)[0]


def boards() -> list[Board]:
    """Return the boards marked untested in os/models.json."""
    table = models_gen.load()
    found = []
    for name, row in table["variants"].items():
        if not row.get("untested"):
            continue
        low, high = row["detect"].get("variant_raw", (0, 0))
        found.append(Board(
            name=name, stock_name=models_gen.stock_name(name, row), module=row["module_type"],
            dtb=row["dtb"], kernel=row["kernel"], kernel_name=table["models"][row["model"]]["kernel_name"],
            model=tree_model(row["dts"]), adc=(low + high) // 2, mfg=row["detect"].get("mfg", "")))
    return found


def uimage(kernel: bytes, name: str) -> bytes:
    """Return kernel as an uncompressed ARM Linux uImage that loads and starts where Bose's does."""
    head = struct.pack(">7I4B32s", 0x27051956, 0, 0, len(kernel), KERNEL_LOAD, KERNEL_LOAD,
                       zlib.crc32(kernel), 5, 2, 2, 0, name.encode())
    return head[:4] + struct.pack(">I", zlib.crc32(head)) + head[8:] + kernel


def tree_source(model: str) -> str:
    """Return the source of a device tree that is nothing but its name and the memory."""
    return (f'/dts-v1/;\n/ {{\n\tmodel = "{model}";\n\tcompatible = "soundtap,stand-in";\n'
            "\t#address-cells = <1>;\n\t#size-cells = <1>;\n\tchosen { };\n"
            '\tmemory@80000000 { device_type = "memory"; reg = <0x80000000 0x8000000>; };\n};\n')


def other_slot(board: Board) -> tuple[bytes, bytes]:
    """Return the stand-in for Bose's software: a kernel partition and a rootfs partition.

    Bose's layout: the kernel in the kernel partition, and in /boot of the UBIFS the board's
    tree under Bose's own name for the board. No other tree is there, so a recipe that asks for
    ours alone finds nothing, as it did on 2026-12-24.
    """
    kernel = uimage((TOOLS / "standin.bin").read_bytes(), STAND_IN_NAME)
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        boot = work / "root/boot"
        boot.mkdir(parents=True)
        subprocess.run(["dtc", "-q", "-I", "dts", "-O", "dtb", "-o", str(boot / board.stock_dtb), "-"],
                       input=tree_source(board.stock_tree).encode(), check=True)
        subprocess.run(["mkfs.ubifs", "-m", "2048", "-e", "126976", "-c", "740", "-r", str(work / "root"),
                        "-o", str(work / "rootfs.ubifs")], check=True, stdout=subprocess.DEVNULL)
        (work / "ubi.cfg").write_text(f"[rootfs]\nmode=ubi\nimage={work}/rootfs.ubifs\nvol_id=0\n"
                                      "vol_type=dynamic\nvol_name=rootfs\nvol_size=16MiB\n")
        subprocess.run(["ubinize", "-o", str(work / "ubi.img"), "-m", "2048", "-p", "128KiB", "-s", "2048",
                        str(work / "ubi.cfg")], check=True, stdout=subprocess.DEVNULL)
        return kernel, (work / "ubi.img").read_bytes()


def manufacturing_data(board: Board) -> bytes:
    """Return a manufacturing partition with only the field U-Boot reads: the product name (SM2 boards)."""
    return (b"\0" * MFG_VARIANT + board.mfg.encode()).ljust(nand.PAGE, b"\0")


def installed_uboot(export: nand.Export) -> bytes:
    """Return the U-Boot the install wrote, off the chip, its header and checksums checked."""
    image = nand.read_partition(export, "NAND.U-Boot")
    image = image[:64 + int.from_bytes(image[12:16], "big")]
    stu_check.validate_uboot(image)
    return image


def environment(export: nand.Export) -> tuple[list[bytes], int, tuple[str, int]]:
    """Return the entries of the newer good copy, its flag, and the partition and offset it is at."""
    parts, found = nand.partitions(), []
    for name, offset in ENV_COPIES:
        start = parts[name][0] + offset
        if start // nand.BLOCK in export.bad_blocks:
            continue
        try:
            entries, flag = uboot_env.parse(bytes(export.data[start:start + uboot_env.SIZE]))
        except SystemExit:
            continue
        if flag is not None:
            found.append((entries, flag, (name, offset)))
    if not found:
        msg = "no copy of the environment our U-Boot reads checks out"
        raise SystemExit(msg)
    # U-Boot's rule: the higher flag, and 0 comes after 255.
    wrapped = {flag for _entries, flag, _at in found} == {0, 255}
    return (min if wrapped else max)(found, key=lambda copy: copy[1])


def set_environment(export: nand.Export, changes: dict[str, str]) -> None:
    """Change entries as fw_setenv does: the older copy gets the new environment and the next flag."""
    entries, flag, current = environment(export)
    kept = [entry for entry in entries if entry.split(b"=", 1)[0].decode() not in changes]
    kept += [f"{key}={value}".encode() for key, value in changes.items()]
    parts = nand.partitions()
    good = [copy for copy in ENV_COPIES if (parts[copy[0]][0] + copy[1]) // nand.BLOCK not in export.bad_blocks]
    name, offset = next((copy for copy in good if copy != current), current)
    start = parts[name][0] + offset
    export.data[start:start + nand.BLOCK] = uboot_env.encode_copy(kept, (flag + 1) % 256).ljust(nand.BLOCK, b"\xff")


def installer_recipes(package: Path, board: Board) -> dict[str, str]:
    """Return the boot entries the package's own installer writes on this board when it runs Bose's software.

    Module 0 of the package, run under QEMU's ARM user mode with what Bose's software says of
    the board: its name for the variant and the module in the device tree's compatible.
    """
    data = package.read_bytes()
    _header, start, size, _name = stu_check.modules(data)[0]
    with tempfile.TemporaryDirectory() as tmp:
        installer, compatible = Path(tmp) / "installer", Path(tmp) / "compatible"
        installer.write_bytes(data[start:start + size])
        installer.chmod(0o755)
        compatible.write_bytes(f"bose,{board.module}\0".encode())
        out = subprocess.run([str(TOOLS / "qemu-arm"), str(installer), "--print-env"], check=True,
                             capture_output=True, text=True,
                             env=dict(os.environ, SOUNDTAP_VARIANT=board.stock_name,
                                      SOUNDTAP_DT_COMPATIBLE=str(compatible))).stdout
    return dict(line.split("=", 1) for line in out.splitlines())


def our_tree_only(entries: list[bytes], board: Board) -> str:
    """Return slot_boot as it was until 2026-12-24: loading the tree under our name for the board and no other."""
    recipe = next(entry for entry in entries if entry.startswith(b"slot_boot=")).decode().split("=", 1)[1]
    head, _sep, rest = recipe.partition("then mw.l ")
    return f"{head[:head.index('ubifsload ')]}ubifsload 0x83000000 /boot/{board.dtb}; then mw.l {rest}"


def damage_kernel(export: nand.Export, board: Board) -> None:
    """Damage the installed kernel in both its places: the slot's kernel partition and /boot of its rootfs.

    One byte in every UBIFS data node of the file, as flash that went bad would have it.
    """
    slot = export.facts["installed"].title()
    nand.write_partition(export, f"NAND.Kernel-{slot}", b"")
    offset, size = nand.partitions()[f"NAND.File-System-{slot}"]
    name = board.kernel.encode()
    numbers = set()
    for at in ubifs_nodes(export.data, offset, size, DENT_NODE):
        length = int.from_bytes(export.data[at + 50:at + 52], "little")
        if export.data[at + 56:at + 56 + length] == name:
            numbers.add(int.from_bytes(export.data[at + 40:at + 48], "little"))
    damaged = 0
    for at in ubifs_nodes(export.data, offset, size, DATA_NODE):
        if int.from_bytes(export.data[at + 24:at + 28], "little") in numbers:
            export.data[at + 60] ^= 0xFF
            damaged += 1
    if not damaged:
        msg = f"found no /boot/{board.kernel} to damage in the installed rootfs"
        raise SystemExit(msg)


def ubifs_nodes(data: bytearray, offset: int, size: int, kind: int) -> Iterator[int]:
    """Yield where each UBIFS node of this kind starts."""
    at = data.find(UBIFS_MAGIC, offset, offset + size)
    while at >= 0:
        if data[at + 20] == kind:
            yield at
        at = data.find(UBIFS_MAGIC, at + 8, offset + size)
