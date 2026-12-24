# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The boot test's own logic (os/tests/boot/slot_boot): the chip it builds and what it calls a good boot.

The boots themselves need Docker, QEMU and a built package: `tools/ci/run-build.sh gate boot`.
"""
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "os/tests"))
from boot.slot_boot import __main__ as boot_test  # noqa: E402
from boot.slot_boot import nand, slots, verdict  # noqa: E402

sys.path.insert(0, str(ROOT / "os/support"))
import models_gen  # noqa: E402
import uboot_env  # noqa: E402

ENV_BLOCK, SPARE_ENV_BLOCK = 19, 18


def export(bad: str = "") -> nand.Export:
    """Return an erased chip, as if SoundTap was installed into PONG."""
    return nand.Export(bytearray(b"\xff" * nand.CHIP), {
        "scenario": "mojo3/8/none", "variant": "mojo3", "module": "sm2", "running": "PING", "installed": "PONG",
        "badblocks": bad, "package": "0" * 64})


def put_environment(chip: nand.Export, block: int, entries: list[bytes], flag: int) -> None:
    """Put one copy of the environment at the start of block."""
    at = block * nand.BLOCK
    chip.data[at:at + uboot_env.SIZE] = uboot_env.encode_copy(entries, flag)


def board(name: str) -> slots.Board:
    """Return one of the untested boards."""
    return next(b for b in slots.boards() if b.name == name)


class Chip(unittest.TestCase):
    """The NAND image the machine reads."""

    def test_the_code_is_the_remainder_the_gpmc_computes(self) -> None:
        """Data and code together divide by the generator, which is what the reader checks."""
        sector = bytes(range(256)) * 2
        value = int.from_bytes(sector + nand.bch8(sector), "big")
        divisor = (1 << nand.CODE_BITS) | nand.GENERATOR
        while value.bit_length() > nand.CODE_BITS:
            value ^= divisor << (value.bit_length() - divisor.bit_length())
        self.assertEqual(value, 0)
        self.assertEqual(nand.bch8(b"\0" * nand.SECTOR), b"\0" * nand.CODE)

    def test_the_image_has_a_spare_area_per_page_and_marks_the_bad_blocks(self) -> None:
        """A written page carries its code, an erased one 0xff, a bad block no free marker."""
        chip = export("3")
        chip.data[:4] = b"data"
        with tempfile.TemporaryDirectory() as tmp:
            nand.to_image(chip, Path(tmp) / "nand")
            with (Path(tmp) / "nand").open("rb") as image:
                size = image.seek(0, 2)
                image.seek(0)
                written, erased = image.read(nand.PAGE + nand.OOB), image.read(nand.PAGE + nand.OOB)
                image.seek(3 * 64 * (nand.PAGE + nand.OOB) + nand.PAGE)
                marker = image.read(nand.MARKER)
        self.assertEqual(size, nand.CHIP // nand.PAGE * (nand.PAGE + nand.OOB))
        self.assertEqual(written[nand.PAGE:], nand.spare(written[:nand.PAGE]))
        self.assertEqual(written[nand.PAGE:nand.PAGE + 2], b"\xff\xff")
        self.assertEqual(erased, b"\xff" * (nand.PAGE + nand.OOB))
        self.assertEqual(marker, b"\0\0")

    def test_the_pages_of_a_chip_are_learned_once(self) -> None:
        """What the processes compute is what one page gives."""
        chip = export()
        chip.data[:4] = b"once"
        page = bytes(chip.data[:nand.PAGE])
        nand.learn([chip, chip])
        self.assertEqual(nand.KNOWN[page], nand.spare(page))

    def test_an_image_follows_its_chip_block_by_block(self) -> None:
        """The updated image is the one that would be written for the changed chip."""
        before, after = export("3"), export("3")
        before.data[:4] = b"data"
        after.data[:4], after.data[5 * nand.BLOCK:5 * nand.BLOCK + 3] = b"DATA", b"new"
        with tempfile.TemporaryDirectory() as tmp:
            changed, whole = Path(tmp) / "changed", Path(tmp) / "whole"
            nand.to_image(before, changed)
            nand.update_image(before, after, changed)
            nand.to_image(after, whole)
            self.assertEqual(changed.read_bytes(), whole.read_bytes())

    def test_a_partition_is_written_and_read_around_its_bad_blocks(self) -> None:
        """Data skips a bad block, as nandwrite writes it and `nand read` reads it."""
        chip = export("20")  # the first block of Kernel-Ping
        content = b"k" * nand.BLOCK + b"rest"
        nand.write_partition(chip, "NAND.Kernel-Ping", content)
        self.assertEqual(chip.data[20 * nand.BLOCK:21 * nand.BLOCK], b"\xff" * nand.BLOCK)
        self.assertEqual(chip.data[21 * nand.BLOCK], ord("k"))
        self.assertTrue(nand.read_partition(chip, "NAND.Kernel-Ping").startswith(content))

    def test_an_export_without_its_facts_is_refused(self) -> None:
        """A chip whose guest never finished the export is an error, not an erased speaker."""
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "mojo3-8-none.nand"
            path.write_bytes(b"\0" * 1024)
            with self.assertRaisesRegex(SystemExit, "not a finished export"):
                nand.read_export(path)


class Environment(unittest.TestCase):
    """The environment on the chip, changed as fw_setenv changes it."""

    def test_a_change_goes_into_the_older_copy(self) -> None:
        """The newer copy stays as it was, and the changed one is what counts from then on."""
        chip = export()
        put_environment(chip, ENV_BLOCK, [b"a=1", b"b=1"], 2)
        put_environment(chip, SPARE_ENV_BLOCK, [b"a=0"], 1)
        slots.set_environment(chip, {"bootcount": "4", "b": "2"})
        self.assertEqual(slots.environment(chip), ([b"a=1", b"b=2", b"bootcount=4"], 3, ("NAND.U-Boot", 0x1C0000)))
        kept = bytes(chip.data[ENV_BLOCK * nand.BLOCK:][:uboot_env.SIZE])
        self.assertEqual(uboot_env.parse(kept), ([b"a=1", b"b=1"], 2))

    def test_the_flag_wraps(self) -> None:
        """After 255 comes 0, which is then the newer one."""
        chip = export()
        put_environment(chip, ENV_BLOCK, [b"a=old"], 255)
        put_environment(chip, SPARE_ENV_BLOCK, [b"a=new"], 0)
        self.assertEqual(slots.environment(chip)[0], [b"a=new"])

    def test_a_worn_chip_has_one_copy(self) -> None:
        """With the spare copy's block bad, the change goes into the only copy there is."""
        chip = export(str(SPARE_ENV_BLOCK))
        put_environment(chip, ENV_BLOCK, [b"a=1"], 2)
        slots.set_environment(chip, {"a": "2"})
        self.assertEqual(slots.environment(chip), ([b"a=2"], 3, ("NAND.U-Boot-Env", 0)))


class Boards(unittest.TestCase):
    """What the table says of the boards."""

    def test_the_mark_picks_the_boards(self) -> None:
        """Every board marked untested is booted, and no other."""
        marked = [name for name, row in models_gen.load()["variants"].items() if row.get("untested")]
        self.assertEqual([b.name for b in slots.boards()], marked)

    def test_the_other_slot_never_has_our_name_for_the_tree(self) -> None:
        """The stand-in is only a test of Bose's name while that name differs from ours."""
        for b in slots.boards():
            self.assertNotEqual(b.stock_dtb, b.dtb, b.name)
            self.assertTrue(b.model.startswith("Bose SoundTouch"), b.model)
            self.assertTrue(b.adc if b.module == "scm" else b.mfg, b.name)

    def test_the_old_recipe_names_our_tree_alone(self) -> None:
        """The fault --must-fail puts back is the recipe of before: one load of a tree, ours."""
        b = board("mojo3")
        new = (b"slot_boot=if ubifsload 0x83000000 /boot/mojo_sm2.dtb; "
               b"itest.l *0x83000000 == 0xedfe0dd0 || ubifsload 0x83000000 /boot/spotty3_sm2.dtb; "
               b"then mw.l 0x82000000 0 1; ubifsload 0x82000000 /boot/uImage-rhino; fi; reset")
        self.assertEqual(slots.our_tree_only([b"a=1", new], b),
                         "if ubifsload 0x83000000 /boot/spotty3_sm2.dtb; then mw.l 0x82000000 0 1; "
                         "ubifsload 0x82000000 /boot/uImage-rhino; fi; reset")


INSTALLED = """
U-Boot 2026.07 (x)
ubi0: attached mtd9 (name "NAND.File-System-Pong", size 96 MiB)
Loading file '/boot/mojo_sm2.dtb' to addr 0x83000000...
Loading file '/boot/spotty3_sm2.dtb' to addr 0x83000000...
   Image Name:   Linux-6.12.1 SoundTap ST10

Starting kernel ...
"""
SENT_BACK = """
U-Boot 2026.07 (x)
Warning: Bootlimit (4) exceeded. Using altbootcmd.
ubi0: attached mtd8 (name "NAND.File-System-Ping", size 96 MiB)
Loading file '/boot/mojo_sm2.dtb' to addr 0x83000000...
   Image Name:   Linux-stand-in

Starting kernel ...

STAND-IN tree=stand-in for mojo_sm2.dtb
STAND-IN bootargs=console=ttyO3 ubi.mtd=8,2048 variant=mojo variant_raw=1
STAND-IN end
"""


class Verdicts(unittest.TestCase):
    """What a boot may look like, and what it may not."""

    def installed(self, console: str) -> list[str]:
        """Judge console as a start of the installed slot of a mojo3."""
        b = board("mojo3")._replace(kernel_name="ST10")
        return verdict.want_installed(b, "PONG", verdict.last_boot(console))

    def other(self, console: str) -> list[str]:
        """Judge console as the way back of a mojo3 to PING."""
        return verdict.want_other_slot(board("mojo3"), "PING", "8", verdict.last_boot(console))

    def test_the_two_good_boots(self) -> None:
        """Each good boot passes its own judgement and fails the other's."""
        self.assertEqual(self.installed(INSTALLED), [])
        self.assertEqual(self.other(SENT_BACK), [])
        self.assertTrue(self.installed(SENT_BACK))
        self.assertTrue(self.other(INSTALLED))

    def test_only_the_last_boot_counts(self) -> None:
        """A warm reset starts another boot on the same console."""
        self.assertEqual(self.other(INSTALLED + SENT_BACK), [])
        self.assertTrue(self.other(SENT_BACK + INSTALLED))

    def test_every_wrong_way_back_is_named(self) -> None:
        """The wrong slot, tree, variant or root, our own arguments, or no kernel at all."""
        for right, wrong, named in (
                ("Ping", "Pong", "slot PONG"),
                ("tree=stand-in for mojo_sm2.dtb", "tree=stand-in for spotty3_sm2.dtb", "the tree"),
                ("variant=mojo ", "variant=mojo3 ", "variant="),
                ("ubi.mtd=8", "ubi.mtd=9", "ubi.mtd="),
                ("variant_raw=1", "soundtap.nandroot=1", "soundtap.nandroot="),
                ("Bootlimit (4)", "", "give up"),
                ("STAND-IN", "", "did not start")):
            problems = self.other(SENT_BACK.replace(right, wrong))
            self.assertTrue(any(named in problem for problem in problems), (wrong, problems))

    def test_linux_is_read_off_its_log(self) -> None:
        """The format strings in the image are no log; the lines a running kernel wrote are."""
        b = board("mojo3")
        image = b"Linux version 6.%s\0Machine model: %s\n\0Kernel command line: %s\n\0"
        self.assertEqual(verdict.linux_log(image), {})
        self.assertIn("did not start", verdict.want_linux(b, "9", verdict.linux_log(image))[0])
        args = (b"console=ttyGS0 ubi.mtd=9,2048 variant=mojo3 module_type=sm2 soundtap.nandroot=1 "
                b"ubi.mtd=NAND.Persistent-Storage,2048")
        log = (image + b"Linux version 6.12.1 (x)\0\0Machine model: " + b.model.encode()
               + b"\0\0Kernel command line: " + args + b"\0")
        self.assertEqual(verdict.want_linux(b, "9", verdict.linux_log(log)), [])
        moved = log.replace(b.model.encode(), b.model.encode() + b"p)\n")
        self.assertEqual(verdict.want_linux(b, "9", verdict.linux_log(moved)), [])
        wrong = verdict.linux_log(log.replace(b"variant=mojo3", b"variant=rhino"))
        self.assertIn("variant=", verdict.want_linux(b, "9", wrong)[0])


class Missing(unittest.TestCase):
    """Nothing is skipped quietly."""

    def test_a_board_or_slot_without_an_export_is_a_failure(self) -> None:
        """An empty directory names every board, twice: once per slot."""
        with tempfile.TemporaryDirectory() as tmp:
            found, missing = boot_test.exports(Path(tmp), slots.boards())
        self.assertEqual(found, [])
        self.assertEqual(len(missing), 2 * len(slots.boards()))

    def test_a_chip_of_another_package_is_refused(self) -> None:
        """What boots is what this package installed, not what an earlier one left in the directory."""
        with tempfile.TemporaryDirectory() as tmp:
            path, package = Path(tmp) / "mojo3-8-none.nand", Path(tmp) / "package.stu"
            chip = export()
            path.write_bytes(bytes(chip.data) + "".join(f"{k}={v}\n" for k, v in chip.facts.items()).encode())
            package.write_bytes(b"another package")
            with self.assertRaisesRegex(SystemExit, "another package"):
                boot_test.prepare(path, package, board("mojo3"), Path(tmp))

    def test_every_fault_has_a_case_that_must_find_it(self) -> None:
        """--must-fail runs a case the test itself runs."""
        self.assertLessEqual({case for _fault, case in boot_test.FAULTS.values()}, set(boot_test.CASES))


if __name__ == "__main__":
    unittest.main()
