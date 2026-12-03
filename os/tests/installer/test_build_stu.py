# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""build-stu.py: UBI packing and validation, boot payload checks and the self-contained chain."""
import importlib.util
import struct
import sys
import tempfile
import unittest
import zlib
from collections.abc import Mapping
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[3]

SPEC = importlib.util.spec_from_file_location("build_stu", ROOT / "os/installer/build-stu.py")
build = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(build)


def ubi_image(path: Path) -> tuple[bytearray, int, int]:
    """Write a minimal valid UBI image to ``path``; return it with its record and superblock offsets."""
    data = bytearray(build.UBI_PEB * 3)
    record = build.UBI_MIN_IO * 2
    struct.pack_into(">I", data, record, build.UBI_VOLUME_LEBS)
    data[record + 144] = 1
    vid = build.UBI_PEB * 2 + build.UBI_MIN_IO
    data[vid:vid + 4] = b"UBI!"
    struct.pack_into(">II", data, vid + 8, 0, 0)
    superblock = build.UBI_PEB * 2 + build.UBI_MIN_IO * 2
    data[superblock:superblock + 4] = b"1\x18\x10\x06"
    struct.pack_into("<I", data, superblock + 28, build.UBIFS_FLG_SPACE_FIXUP)
    struct.pack_into("<II", data, superblock + 40,
                     build.UBI_VOLUME_LEBS, build.UBI_MAX_LEBS)
    path.write_bytes(data)
    return data, record, superblock


def valid_mlo(payload: bytes = b"spl") -> bytes:
    """Return an MLO in the shape the mask ROM reads from NAND.

    As found on a stock WLA's mtd0: a TI configuration header, then a GP header at 0x200 whose size covers
    everything after that header, then the SPL.
    """
    ch = bytearray(b"\xff" * 0x200)
    ch[0:8] = struct.pack("<II", 0x40, 0x0c)
    ch[20:30] = b"CHSETTINGS"
    return bytes(ch) + struct.pack("<II", len(payload) + 8, 0x402F0400) + payload


def valid_uboot(payload: bytes = b"u-boot") -> bytes:
    """Return a legacy uImage U-Boot with valid header and payload CRCs."""
    header = bytearray(64)
    struct.pack_into(">IIIIIII", header, 0, 0x27051956, 0, 0, len(payload),
                     0x80800000, 0x80800000, zlib.crc32(payload) & 0xFFFFFFFF)
    struct.pack_into(">I", header, 4, zlib.crc32(header) & 0xFFFFFFFF)
    return bytes(header) + payload


def valid_kernel(model: str = "st10", payload: bytes = b"kernel") -> bytes:
    """Return a legacy uImage kernel named for ``model``, with valid CRCs."""
    name = f"Linux-6.12 SoundTap {model}".encode()
    header = bytearray(64)
    header[32:32 + len(name)] = name
    struct.pack_into(">IIIIIII", header, 0, 0x27051956, 0, 0, len(payload),
                     0x80008000, 0x80008000, zlib.crc32(payload) & 0xFFFFFFFF)
    struct.pack_into(">I", header, 4, zlib.crc32(header) & 0xFFFFFFFF)
    return bytes(header) + payload


class UbiValidationTest(unittest.TestCase):
    """UBIFS packing and the UBI geometry contract build-stu.py checks."""

    def test_geometry_and_autoresize_contract(self) -> None:
        """A UBI image off the autoresize or LEB geometry contract is refused."""
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "ubi.img"
            data, record, superblock = ubi_image(path)
            build.validate_ubi(path)

            smaller = bytearray(data)
            struct.pack_into("<I", smaller, superblock + 40, 686)
            path.write_bytes(smaller)
            build.validate_ubi(path)

            for offset, value, message in (
                (record + 144, 0, "stock autoresize semantics"),
                (superblock + 44, build.UBI_MAX_LEBS - 1, "unsafe UBI geometry"),
                (superblock + 44, build.UBI_MAX_LEBS + 1, "unsafe UBI geometry"),
                (superblock + 40, 0, "unsafe UBI geometry"),
                (superblock + 40, build.UBI_VOLUME_LEBS + 1, "unsafe UBI geometry"),
            ):
                broken = bytearray(data)
                if offset == record + 144:
                    broken[offset] = value
                else:
                    struct.pack_into("<I", broken, offset, value)
                path.write_bytes(broken)
                with self.subTest(message=message), self.assertRaisesRegex(RuntimeError, message):
                    build.validate_ubi(path)

    def test_ubi_capacity_contract(self) -> None:
        """The volume LEB count is what the partition leaves after UBI overhead and the bad-block reserve."""
        geometry = build.NAND_GEOMETRY
        overhead = (geometry["layout_pebs"] + geometry["wear_leveling_pebs"]
                    + geometry["atomic_leb_change_pebs"])
        self.assertEqual(geometry["chip_pebs"] * geometry["beb_limit_per_1024"] // 1024,
                         geometry["bad_peb_reserve"])
        self.assertEqual(geometry["partition_pebs"] - overhead
                         - geometry["bad_peb_reserve"], geometry["volume_lebs"])

    def test_missing_space_fixup_is_rejected(self) -> None:
        """A UBIFS superblock without the free-space fixup flag is refused."""
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "ubi.img"
            data, _record, superblock = ubi_image(path)
            struct.pack_into("<I", data, superblock + 28, 0)
            path.write_bytes(data)
            with self.assertRaisesRegex(RuntimeError, "differs from NAND contract"):
                build.validate_ubi(path)


class MainlineStuTest(unittest.TestCase):
    """The mainline boot payloads and the self-contained WLA chain."""

    def test_bose_kernel_marker_keeps_canonical_crc(self) -> None:
        """The Linub kernel marker still repairs to the canonical header CRC."""
        payload = b"kernel"
        header = bytearray(64)
        struct.pack_into(">IIIIIII4B", header, 0, 0x27051956, 0, 0,
                         len(payload), 0x80008000, 0x80008000,
                         zlib.crc32(payload) & 0xFFFFFFFF, 5, 2, 2, 0)
        header[32:64] = b"Linux-6.12 SoundTap st10".ljust(32, b"\0")
        struct.pack_into(">I", header, 4, zlib.crc32(header) & 0xFFFFFFFF)
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "uImage"
            path.write_bytes(header + payload)
            marked = build.bose_kernel_payload(path)
        self.assertEqual(marked[32:37], b"Linub")
        self.assertEqual(len(marked) % build.UBI_MIN_IO, 0)
        repaired = bytearray(marked[:64])
        repaired[32:37] = b"Linux"
        stored = struct.unpack_from(">I", repaired, 4)[0]
        struct.pack_into(">I", repaired, 4, 0)
        self.assertEqual(zlib.crc32(repaired) & 0xFFFFFFFF, stored)

    def test_bootloader_header_and_partition_checks(self) -> None:
        """MLO and U-Boot images with a bad header or over their partition size are refused."""
        build.validate_mlo(valid_mlo())
        build.validate_uboot(valid_uboot())
        for image, validator, message in (
            # Trailing bytes are allowed -- the stock image has them -- but a GP
            # header claiming more than is present is not.
            (valid_mlo()[:-1], build.validate_mlo, "declares more"),
            (b"x" * (build.NAND_SPL + 1), build.validate_mlo, "mtd0"),
            # The raw vectors-at-zero form is the USB path's and must never reach mtd0.
            (b"\x0f\x00\x00\xea" + b"spl" * 200, build.validate_mlo,
             "TI configuration header"),
            (valid_uboot() + b"x", build.validate_uboot, "legacy uImage"),
            (b"x" * (build.NAND_UBOOT + 1), build.validate_uboot, "mtd4"),
        ):
            with self.subTest(message=message), self.assertRaisesRegex(RuntimeError, message):
                validator(image)
        build.validate_mlo(valid_mlo() + b"x")

    def test_the_tri_chain_is_the_one_release_shape(self) -> None:
        """The universal chain validates, wears BOSE and numbers its modules from 1."""
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "Update-soundtap.stu"
            payloads = {name: f"repo-built:{name}".encode() for name in build.SOUNDTAP_TRI_MODULES}
            build.assemble_self_contained_stu(payloads, out)
            data = out.read_bytes()
            modules = build.validate_stu(bytearray(data), "soundtap-tri")
        self.assertEqual([module[3] for module in modules], build.SOUNDTAP_TRI_MODULES)
        self.assertEqual(struct.unpack_from(">I4sII", data), (build.OVERLAP, b"BOSE", len(data), 0x124))
        for index, (header, _image, size, _name) in enumerate(modules):
            self.assertEqual(struct.unpack_from(">I", data, header + 0x9C)[0], size)
            self.assertEqual(struct.unpack_from(">I", data, header + 0xA0)[0], index + 1)

    def test_no_bring_up_profile_is_left(self) -> None:
        """Only stock identities and the one release chain are profiles; the probe is a test fixture."""
        self.assertEqual(sorted(build.PROFILES),
                         ["soundtap-tri", "st10", "st20", "wla-probe", "wla-stock"])

    def test_offline_wla_probe_uses_stock_module_names_without_stock_input(self) -> None:
        """The offline probe package wears stock module names and ordinals without any stock input."""
        with tempfile.TemporaryDirectory() as tmp_name:
            tmp = Path(tmp_name)
            payloads = {name: f"repo-built-probe:{name}".encode() for name in build.WLA_PROBE_MODULES}
            build.assemble_self_contained_stu(payloads, tmp / "probe.stu", "wla-probe")
            data = (tmp / "probe.stu").read_bytes()
            modules = build.validate_stu(bytearray(data), "wla-probe")
        self.assertEqual(data[4:8], b"BOSE")
        self.assertEqual([module[3] for module in modules], build.WLA_PROBE_MODULES)
        self.assertEqual([struct.unpack_from(">I", data, h + 0xA0)[0] for h, *_ in modules], list(build.WLA_STOCK_ORDINALS))
        self.assertEqual([struct.unpack_from(">I", data, h + 0x130)[0] for h, *_ in modules], [0, 2, 2, 0, 0, 0, 0, 0])

    def test_the_cli_refuses_the_old_shapes_and_a_partial_call(self) -> None:
        """Only --tri-model with every input is accepted; the old shapes are not options any more."""
        for argv in (["--universal"], ["--stock-route"], ["--self-contained"],
                     ["--target", "soundtap-duo", "--tri-model"], ["--tri-model"], []):
            with self.subTest(argv=argv), \
                    mock.patch.object(sys, "argv", ["build-stu.py", *argv]), \
                    mock.patch.object(build, "assemble_self_contained_stu") as assemble, \
                    mock.patch("sys.stderr"), self.assertRaises(SystemExit) as stop:
                build.main()
            self.assertEqual(stop.exception.code, 2)
            assemble.assert_not_called()

    def test_the_tri_command_reaches_the_assembler_with_every_payload(self) -> None:
        """--tri-model passes the eight payloads, in chain order, to the assembler."""
        with tempfile.TemporaryDirectory() as tmp_name:
            tmp = Path(tmp_name)
            files = {name: tmp / name for name in ("installer", "rootfs", "MLO", "SPL20", "u-boot")}
            files["installer"].write_bytes(b"\x7fELF" + b"\0" * build.INSTALLER_MIN_BYTES)
            files["MLO"].write_bytes(valid_mlo(b"\x0f\x00\x00\xeaSPL"))
            files["SPL20"].write_bytes(valid_mlo(b"\x0f\x00\x00\xeaSPL"))
            files["u-boot"].write_bytes(valid_uboot())
            kernels = {}
            for model in ("st10", "st20"):
                kernels[model] = tmp / f"uImage-{model}"
                kernels[model].write_bytes(valid_kernel(model))
            captured = {}

            def assemble(payloads: Mapping[str, bytes], out: Path, target: str, _versions: object) -> None:
                captured.update(payloads)
                self.assertEqual(target, "soundtap-tri")
                out.write_bytes(b"stu")

            args = ["build-stu.py", "--tri-model", "--installer", str(files["installer"]),
                    "--rhino-kernel", str(kernels["st10"]), "--binky-kernel", str(kernels["st10"]),
                    "--spotty-kernel", str(kernels["st20"]), "--spotty-mlo", str(files["SPL20"]),
                    "--rhino-rootfs", str(files["rootfs"]), "--mlo", str(files["MLO"]),
                    "--u-boot", str(files["u-boot"]), "--out", str(tmp / "Update.stu")]
            with mock.patch("sys.argv", args), mock.patch.object(build, "validate_ubi"), \
                    mock.patch.object(build, "assemble_self_contained_stu", side_effect=assemble):
                files["rootfs"].write_bytes(b"ubi")
                build.main()
            self.assertEqual(list(captured), build.SOUNDTAP_TRI_MODULES)
            self.assertEqual(captured["soundtap-rootfs"], b"ubi")


if __name__ == "__main__":
    unittest.main()
