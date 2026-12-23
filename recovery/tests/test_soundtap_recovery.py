# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Test soundtap-recovery (detect, backup, verify) against a fake board behind a fake loader.

`fake_rom_usb_loader.py` plays the rom-usb-loader command line and the RAM U-Boot's bootcmd
against a fake NAND, so the whole path runs: the bundle checks, the session, the console
parse, the crc32 of every piece, the join into one .oob per partition, the manifest and verify.
The partition table is cut down to a few small partitions so that a backup takes milliseconds;
the real table's plan is checked separately.
"""
import contextlib
import functools
import hashlib
import io
import itertools
import json
import os
import re
import shutil
import sys
import tempfile
import time
import unittest
from collections.abc import Callable
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
RECOVERY = ROOT / "recovery"
sys.path.insert(0, str(RECOVERY))

from release_images import make_mlo, make_uboot, write_images  # noqa: E402
from soundtap_recovery import bundle, cli, commands, plan, session, usb, write  # noqa: E402
from soundtap_recovery._restore import R  # noqa: E402

FAKE_LOADER = RECOVERY / "tests/fake_rom_usb_loader.py"
ROM = [usb.ROM_ID]
MINI = [
    ("NAND.SPL", 0x0, 0x20000),
    ("NAND.U-Boot", 0x20000, 0x60000),
    ("NAND.Kernel-Ping", 0x80000, 0x100000),
    ("NAND.Manufacturing-Data", 0x180000, 0x40000),
]
BOARDS = {
    "st10": {"rt_b": "rhino", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "rhino"},
    "wla": {"rt_b": "binky", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "binky"},
    "st300": {"rt_b": "ginger", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "ginger"},
    "st20": {"rt_b": "spotty", "rt_m": "scm", "sysboot": 0x00420312},
}
# The boards nobody owns, as the RAM U-Boot names them. Their straps are not known: the SCM ones are given a value no tested board has.
PREVIEW = {
    "spotty3": {"rt_b": "spotty3", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "spotty"},
    "mojo3": {"rt_b": "mojo3", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "mojo"},
    "burns": {"rt_b": "burns", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "burns"},
    "lisa2": {"rt_b": "lisa2", "rt_m": "sm2", "sysboot": 0x0040030B, "mfg_name": "lisa"},
    "mojo": {"rt_b": "mojo", "rt_m": "scm", "sysboot": 0x00420312},
    "taigan": {"rt_b": "taigan", "rt_m": "scm", "sysboot": 0x00400317},
    "lisa": {"rt_b": "lisa", "rt_m": "scm", "sysboot": 0x00400317},
}


def make_bundle(folder: Path) -> bundle.Bundle:
    """Build a bundle of fake images: each U-Boot is the dump spec the fake board plays."""
    for name, spec in plan.bundle_sessions().items():
        (folder / name).mkdir(parents=True)
        (folder / name / "u-boot.img").write_text(spec)
        (folder / name / "MLO").write_bytes(b"spl-" + name.encode())
    (folder / bundle.GENERIC).mkdir()
    (folder / bundle.GENERIC / "u-boot.img").write_text("generic")
    (folder / bundle.GENERIC / "MLO").write_bytes(b"spl-generic")
    bundle.seal(folder)
    return bundle.load(folder)


class Fixture(unittest.TestCase):
    """A fake board, a bundle and a rig, with the partition table cut down."""

    def setUp(self) -> None:
        """Cut the table, make the bundle and the working folder."""
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.dir = Path(self.tmp.name)
        # write.STATE: the record of confirmed sessions goes to this test's folder, never the host's own; so do the temporary
        # folders a run makes, which a failed detect keeps for its loader log.
        for patcher in (mock.patch.object(R, "PARTITIONS", MINI), mock.patch.object(plan, "PIECE", 0x40000), mock.patch.object(plan, "SESSION", 0x80000),
                        mock.patch.object(write, "STATE", self.dir / "state"), mock.patch.object(tempfile, "tempdir", str(self.dir))):
            patcher.start()
            self.addCleanup(patcher.stop)
        self.bundle = make_bundle(self.dir / "bundle")
        self.calls = self.dir / "calls"
        self.said: list[str] = []

    def board(self, model: str = "wla", **extra: object) -> dict:
        """Return a FAKE_BOARD for a model, with extra properties."""
        return {**(BOARDS | PREVIEW)[model], "mfg_piece": plan.detect_pieces()[0].name, **extra}

    def rig(self, lister: Callable | None = None) -> session.Rig:
        """Return a rig on the fake loader that sleeps for nothing."""
        return session.Rig(self.bundle, FAKE_LOADER, "", 1, 5, lister or (lambda: ROM), lambda _s: None, self.said.append)

    def run_with(self, board: dict, call: Callable[[], object]) -> object:
        """Call with the fake board in the environment and the loader's call log on."""
        with mock.patch.dict(os.environ, {"FAKE_BOARD": json.dumps(board), "FAKE_CALLS": str(self.calls)}):
            return call()


class Plan(unittest.TestCase):
    """The dump plan of the real partition table."""

    def test_real_plan_covers_every_partition_once(self) -> None:
        """Every byte of the table is in exactly one piece, pieces stay inside a partition and a session holds at most 64 MiB."""
        got = plan.pieces()
        for index, (label, offset, size) in enumerate(R.PARTITIONS):
            mine = [p for p in got if p.index == index]
            self.assertEqual(sum(p.length for p in mine), size, label)
            self.assertEqual(mine[0].offset, offset)
            self.assertTrue(all(p.length <= plan.PIECE and p.length % plan.PAGE == 0 for p in mine))
            self.assertTrue(all(a.offset + a.length == b.offset for a, b in itertools.pairwise(mine)))
        self.assertEqual(len({p.name for p in got}), len(got))
        flat = [p for group in plan.sessions() for p in group]
        self.assertEqual(flat, got)
        self.assertTrue(all(sum(p.length for p in group) <= plan.SESSION for group in plan.sessions()))
        self.assertEqual(sum(p.length for p in got), 0xFE40000)

    def test_a_read_session_is_no_bigger_than_what_ran_on_hardware_and_leaves_the_watch_room(self) -> None:
        """No session holds more than the 64 MiB the Wireless Link ran, and at the slowest rate seen each ends well before the loader gives up."""
        self.assertLessEqual(plan.SESSION, 0x4000000)
        for group in plan.sessions():
            self.assertLessEqual(sum(p.length for p in group), plan.SESSION)
            self.assertLessEqual(plan.seconds(group) + 30, plan.SPL_S + session.WATCH)
        # The largest session of the real plan: 60 MiB took 141 s before the pause after each piece, which `seconds` reproduces.
        self.assertAlmostEqual(max(plan.seconds(g) - plan.PAUSE_S * len(g) for g in plan.sessions()), 141, delta=8)

    def test_bundle_sessions_name_detect_and_every_backup_session(self) -> None:
        """The bundle has a detect image reading only the manufacturing data, then backup1..N."""
        named = plan.bundle_sessions()
        self.assertEqual(named["detect"], "mtd12.0:0xfe00000:0x40000")
        self.assertEqual(list(named)[1:], [f"backup{n}" for n in range(1, len(plan.sessions()) + 1)])

    def test_the_board_build_asks_for_the_same_reads(self) -> None:
        """The bootcmd the build script and its checker bake in reads raw pages, 2112 bytes each."""
        checker = (ROOT / "os/support/check_uboot_ram.py").read_text()
        build = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        for text in (checker, build):
            self.assertIn("nand read.raw 0x82000000", text)
            self.assertIn("printenv rt_b rt_m; md.l 0x44e10040 1", text)

    def test_console_parse_survives_fragments(self) -> None:
        """The board's words arrive in pieces; the identity, geometry, bad blocks and crc32 still come out."""
        log = "\n".join(f"[ 1ms] stage=UBOOT session=3 uboot: {t}" for t in (
            "DP-board", "rt_b=bin", "ky ", "rt_m=sm2 ", "44e10040: 0040030b    ..@. ", "DP-board-end", "nand0, sector size 128 KiB ",
            "  Page size         2048 b ", "  OOB size            64 b ", "  Erase size      131072 b ", " Device 0 bad blocks: ", "  00180000 ",
            "crc32 for 82000000 ... 8200ffff ==> ", "08", "2d", "4a", "71", "DP-x-crc", "DP-x-sent"))
        board = plan.parse_board(plan.console(log))
        self.assertEqual((board.rt_b, board.rt_m, board.sysboot, board.geometry_ok, board.bad_blocks), ("binky", "sm2", 0x0040030B, True, (0x180000,)))
        self.assertEqual(plan.board_crc(plan.console(log), "x"), 0x082D4A71)
        self.assertIsNone(plan.board_crc(plan.console(log), "y"))
        self.assertTrue(plan.sent(plan.console(log), "x"))


class Detect(Fixture):
    """detect: the model comes from the board, never from the user."""

    def test_each_model_is_read_from_its_board(self) -> None:
        """All four boards are told apart on the one RAM SPL; the ST20 by its SYSBOOT strap."""
        for model in BOARDS:
            with self.subTest(model=model):
                found = self.run_with(self.board(model), lambda: commands.detect(self.rig()))
                self.assertEqual(found["model"], model)
                self.assertEqual(found["board"], BOARDS[model]["rt_b"])

    def test_a_board_the_loader_started_over_is_read_from_its_last_boot(self) -> None:
        """A run with two boots in its log is read from the second: the first one's lines say nothing about the board now."""
        st10 = BOARDS["st10"]
        found = self.run_with(self.board("wla", restart={"rt_b": st10["rt_b"], "rt_m": st10["rt_m"], "sysboot": st10["sysboot"]}),
                              lambda: commands.detect(self.rig()))
        self.assertEqual(found["model"], "wla")

    def test_the_loader_and_both_tools_agree_on_the_boots_of_a_session(self) -> None:
        """The tool's and rom-usb-restore.py's waits cover as many boots as the loader makes."""
        source = (ROOT / "recovery/loader/rom-usb-loader.c").read_text()
        restore = (ROOT / "recovery/scripts/rom-usb-restore.py").read_text()
        attempts = int(re.search(r"^#define BOOT_ATTEMPTS (\d+)$", source, re.MULTILINE).group(1))
        self.assertEqual(session.BOOTS, attempts)
        self.assertIn(f"\nBOOTS = {attempts}\n", restore)
        self.assertIn(f'"{session.RESTARTED}, boot %u of %u"', source)

    def test_bad_blocks_and_manufacturing_check_are_reported(self) -> None:
        """The bad block list comes back, and the manufacturing data was checked against the board code."""
        found = self.run_with(self.board("wla", bad=[0x180000]), lambda: commands.detect(self.rig()))
        self.assertEqual(found["bad_blocks"], ["0x180000"])
        self.assertTrue(found["manufacturing_data_checked"])

    def test_unknown_boards_are_refused(self) -> None:
        """A board code this tool does not know, one on the wrong module, wrong straps or a contradicting name stop it."""
        cases = {
            "unknown board": ({"rt_b": "bardeen", "rt_m": "sm2", "sysboot": 0x0040030B}, "unknown board 'bardeen'"),
            "preview board on the wrong module": ({"rt_b": "lisa", "rt_m": "sm2", "sysboot": 0x0040030B}, "unknown board 'lisa' on module 'sm2'"),
            "preview name contradicts": ({"rt_b": "spotty3", "mfg_name": "rhino"}, "manufacturing data names 'rhino'"),
            "wrong module": ({"rt_b": "binky", "rt_m": "scm", "sysboot": 0x0040030B}, "unknown board 'binky' on module 'scm'"),
            "st20 with sm2 straps": ({"rt_b": "spotty", "rt_m": "scm", "sysboot": 0x0040030B}, "SYSBOOT"),
            "sm2 with st20 straps": ({"rt_b": "binky", "rt_m": "sm2", "sysboot": 0x00420312}, "SYSBOOT"),
            "name contradicts": ({"mfg_name": "rhino"}, "manufacturing data names 'rhino'"),
        }
        for name, (change, text) in cases.items():
            with self.subTest(name), self.assertRaises(bundle.RecoveryError) as caught:
                self.run_with({**self.board("wla"), **change}, lambda: commands.detect(self.rig()))
            self.assertIn(text, str(caught.exception))

    def test_each_preview_board_is_read_as_what_it_is(self) -> None:
        """A preview board is named by its board code, marked preview, and its straps are reported, not judged."""
        self.assertEqual(set(PREVIEW), set(plan.PREVIEW))
        self.assertEqual(set(plan.PREVIEW) & set(plan.BOARDS), set())
        for code, (model, module, _name, title) in plan.PREVIEW.items():
            with self.subTest(board=code):
                found = self.run_with(self.board(code), lambda: commands.detect(self.rig()))
                self.assertEqual((found["model"], found["board"], found["module"], found["title"], found["preview"]), (model, code, module, title, True))
                self.assertEqual(found["sysboot"], f"{PREVIEW[code]['sysboot']:#010x}")

    def test_the_four_tested_boards_are_not_preview_and_keep_their_rows(self) -> None:
        """The rows of the boards this tool writes are what they were, and none is marked preview."""
        self.assertEqual(plan.BOARDS, {"rhino": ("st10", "sm2"), "binky": ("wla", "sm2"), "ginger": ("st300", "sm2"), "spotty": ("st20", "scm")})
        for model in BOARDS:
            self.assertFalse(self.run_with(self.board(model), lambda: commands.detect(self.rig()))["preview"])

    def test_a_silent_board_is_refused(self) -> None:
        """No identity in the console means no model: nothing is guessed."""
        silent = {k: v for k, v in self.board("wla").items() if k not in ("rt_b", "rt_m")}
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(silent, lambda: commands.detect(self.rig()))
        self.assertIn("did not say what it is", str(caught.exception))

    def test_a_detect_that_never_reaches_u_boot_keeps_its_loader_log(self) -> None:
        """The error names the loader log of a failed detect, and that log is still there to read."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with({**self.board("wla"), "no_uboot": True}, lambda: commands.detect(self.rig()))
        message = str(caught.exception)
        self.assertIn("the SPL ran but U-Boot did not come up: power-cycle the speaker and run it again. The loader log is ", message)
        log = Path(message.rsplit("The loader log is ", 1)[1].rstrip("."))
        self.assertEqual(log.parent.parent, self.dir)
        self.assertEqual(log.name, session.LOG)
        self.assertIn("did not reach U-Boot", log.read_text())
        self.run_with(self.board("wla"), lambda: commands.detect(self.rig()))
        self.assertEqual(list(self.dir.glob("soundtap-detect-*")), [log.parent])  # a detect that succeeds keeps nothing

    def test_no_rom_on_the_bus_says_what_to_check(self) -> None:
        """Without 0451:6141 the error names the cable and the OTG adapter; with 0451:d022 it says to power-cycle."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(self.board(), lambda: commands.detect(self.rig(lister=list)))
        self.assertIn("OTG adapter", str(caught.exception))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(self.board(), lambda: commands.detect(self.rig(lister=lambda: [usb.SPL_ID])))
        self.assertIn("power-cycle", str(caught.exception))

    def test_a_board_still_in_the_last_session_is_waited_for(self) -> None:
        """After a session the board resets itself into the ROM: the next session starts then, with no power-cycle and no prompt to plug."""
        polls = iter([[usb.SPL_ID]] * 5)

        def lister() -> list[tuple[int, int]]:
            return next(polls, ROM)

        self.run_with(self.board(), lambda: commands.detect(self.rig(lister=lister)))
        self.assertTrue(any("reset itself" in line for line in self.said))
        self.assertFalse(any("Put the speaker into ROM USB mode" in line for line in self.said))

    def test_a_loader_that_fails_gets_the_st20_hint(self) -> None:
        """When the board never reaches U-Boot, the error points at the ST20's BUSY pad."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with({**self.board(), "no_rom": True}, lambda: commands.detect(self.rig()))
        self.assertIn("BUSY pad", str(caught.exception))
        self.assertNotIn("--spl", str(caught.exception))

    def test_every_model_boots_the_session_spl(self) -> None:
        """SoundTap has one SPL: every session, the ST20's too, sends its own RAM SPL; the tool has no --spl."""
        cmd = session.loader_command(self.rig(), "backup1", self.dir, check=False)
        self.assertIn(self.bundle.digest("backup1/MLO"), cmd)
        with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
            cli.parser().parse_args(["detect", "--spl", "st20"])


class Backup(Fixture):
    """backup and verify."""

    def backup(self, board: dict, out: Path | None = None) -> dict:
        """Run a backup on the fake board into out (default: backup in the temp folder)."""
        return self.run_with(board, lambda: commands.backup(self.rig(), out or self.dir / "backup"))

    def test_a_full_backup_is_a_restore_readable_folder_with_a_manifest(self) -> None:
        """One .oob per partition, SHA256SUMS, manifest with model, sha256 per partition and the tool version; verify passes."""
        manifest = self.backup(self.board("st10"))
        out = self.dir / "backup"
        self.assertEqual((manifest["model"], manifest["board"], manifest["version"]), ("st10", "rhino", "0.1.0"))
        self.assertEqual([p["file"] for p in manifest["partitions"]],
                         ["mtd0-SPL.oob", "mtd1-U-Boot.oob", "mtd2-Kernel-Ping.oob", "mtd3-Manufacturing-Data.oob"])
        for entry in manifest["partitions"]:
            self.assertEqual(entry["sha256"], commands.sha256(out / entry["file"]))
            self.assertEqual((out / entry["file"]).stat().st_size, entry["size"] // 2048 * 2112)
        self.assertEqual(json.loads((out / "manifest.json").read_text()), manifest)
        self.assertFalse((out / ".partial").exists())
        self.assertEqual(commands.verify(out), [])
        # rom-usb-restore.py reads it back: the data pages without their OOB.
        data = R.backup_data(out, "NAND.SPL")
        self.assertEqual(len(data), 0x20000)
        self.assertEqual(data[:2048], (out / "mtd0-SPL.oob").read_bytes()[:2048])
        self.assertEqual((out / "mtd0-SPL.oob").stat().st_mode & 0o077, 0)

    def test_the_pieces_join_in_flash_order(self) -> None:
        """A partition read in several pieces is one file whose pages run on without a gap."""
        self.backup(self.board("wla"))
        kernel = (self.dir / "backup/mtd2-Kernel-Ping.oob").read_bytes()
        self.assertEqual(len(kernel), 0x100000 // 2048 * 2112)

        def page_number(n: int) -> int:
            """Return the page number the fake NAND stamped into page n of the file."""
            return int.from_bytes(kernel[n * 2112:n * 2112 + 4], "little")

        self.assertEqual([page_number(n) for n in (0, 1, 255, 256, 511)], [0x80000 // 2048 + n for n in (0, 1, 255, 256, 511)])

    def test_a_lost_piece_keeps_the_rest_and_a_second_run_resumes(self) -> None:
        """A piece the board never sent stops the run, names the piece, keeps what arrived, and the same command finishes it."""
        out = self.dir / "backup"
        sessions = plan.sessions()
        lost = sessions[1][0].name
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.backup(self.board(lost=[lost]))
        self.assertIn(lost, str(caught.exception))
        self.assertIn("run the same command again", str(caught.exception))
        self.assertTrue((out / ".partial" / sessions[0][0].name).is_file())
        self.assertTrue((out / ".partial/session2/loader.log").is_file(), "the log of the failed session is kept")
        self.assertIn(f"The loader log is {out / '.partial/session2/loader.log'}.", str(caught.exception))
        self.assertFalse((out / "manifest.json").exists())
        with self.assertRaises(bundle.RecoveryError):
            self.backup(self.board(lost=[lost]))
        self.assertTrue((out / ".partial/session2-try1-loader.log").is_file(), "a second try keeps the log the first error named")
        first_calls = len(self.calls.read_text().splitlines())
        manifest = self.backup(self.board())
        self.assertEqual(manifest["model"], "wla")
        self.assertEqual(commands.verify(out), [])
        self.assertEqual(len(self.calls.read_text().splitlines()) - first_calls, len(sessions) - 1, "session 1 was read once, not twice")

    def test_a_corrupt_transfer_is_never_kept(self) -> None:
        """A piece whose crc32 differs from the board's, or that is short, is refused and not banked."""
        for what in ("bad_crc", "short"):
            with self.subTest(what), tempfile.TemporaryDirectory() as tmp:
                out = Path(tmp) / "b"
                name = plan.sessions()[0][0].name
                with self.assertRaises(bundle.RecoveryError):
                    self.backup(self.board(**{what: [name]}), out)
                self.assertFalse((out / ".partial" / name).exists())

    def test_a_second_board_in_the_same_folder_is_refused(self) -> None:
        """Sessions of one backup must come from one board."""
        out = self.dir / "backup"
        with self.assertRaises(bundle.RecoveryError):
            self.backup(self.board(lost=[plan.sessions()[1][0].name]))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.backup(self.board("st300"), out)
        self.assertIn("not the one the earlier sessions of this folder read", str(caught.exception))

    def test_an_unknown_board_is_refused_before_anything_is_kept(self) -> None:
        """The first session already refuses an unknown board."""
        with self.assertRaises(bundle.RecoveryError):
            self.backup({**self.board(), "rt_b": "bardeen"})
        self.assertEqual(list((self.dir / "backup/.partial").glob("mtd*")), [])

    def test_a_preview_board_is_backed_up_under_its_own_name(self) -> None:
        """The backup of a preview board names the board, and verify takes it."""
        manifest = self.backup(self.board("burns"))
        self.assertEqual((manifest["model"], manifest["board"], manifest["module"], manifest["title"]), ("st10", "burns", "sm2", "SoundTouch SA-5"))
        self.assertEqual(commands.verify(self.dir / "backup"), [])
        manifest = self.backup(self.board("taigan"), self.dir / "portable")
        self.assertEqual((manifest["board"], manifest["sysboot"]), ("taigan", "0x00400317"))
        self.assertEqual(commands.verify(self.dir / "portable"), [])

    def test_an_existing_folder_is_not_reused(self) -> None:
        """A folder that is not an unfinished backup, or a finished one, is refused untouched."""
        (self.dir / "taken").mkdir()
        (self.dir / "taken/precious").write_text("x")
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.backup(self.board(), self.dir / "taken")
        self.assertIn("already exists", str(caught.exception))
        self.assertEqual((self.dir / "taken/precious").read_text(), "x")
        self.backup(self.board())
        with self.assertRaises(bundle.RecoveryError):
            self.backup(self.board())

    def test_verify_finds_every_kind_of_damage(self) -> None:
        """A flipped byte, a missing file, a changed sums line, a changed manifest and a foreign file are all named."""
        self.backup(self.board())
        out = self.dir / "backup"
        manifest = json.loads((out / "manifest.json").read_text())

        def broken(change: Callable[[Path], object]) -> list[str]:
            """Copy the backup, apply change to the copy and verify it."""
            copy = self.dir / f"copy{len(list(self.dir.glob('copy*')))}"
            copy.mkdir()
            for path in out.iterdir():
                (copy / path.name).write_bytes(path.read_bytes())
            change(copy)
            return commands.verify(copy)

        def flip(copy: Path) -> None:
            """Flip one byte of the U-Boot file."""
            data = bytearray((copy / "mtd1-U-Boot.oob").read_bytes())
            data[5] ^= 1
            (copy / "mtd1-U-Boot.oob").write_bytes(bytes(data))

        self.assertIn("mtd1-U-Boot.oob: sha256 differs from the manifest", broken(flip))
        self.assertIn("mtd0-SPL.oob: missing or not a plain file", broken(lambda c: (c / "mtd0-SPL.oob").unlink()))
        self.assertTrue(any("differs from SHA256SUMS" in p for p in broken(lambda c: (c / "SHA256SUMS").write_text("0" * 64 + "  mtd0-SPL.oob\n"))))
        self.assertTrue(any("wrong" in p or "bytes, expected" in p for p in broken(lambda c: (c / "mtd0-SPL.oob").write_bytes(b"short"))))
        self.assertTrue(any("do not go together" in p for p in broken(lambda c: (c / "manifest.json").write_text(json.dumps({**manifest, "model": "st10"})))))
        self.assertTrue(any("partition table" in p for p in broken(lambda c: (c / "manifest.json").write_text(json.dumps({**manifest, "partitions": manifest["partitions"][:2]})))))
        self.assertTrue(any("not a finished" in p for p in commands.verify(self.dir / "nothing")))
        self.assertTrue(any("lists files the manifest does not" in p for p in broken(lambda c: (c / "SHA256SUMS").write_text((c / "SHA256SUMS").read_text() + "0" * 64 + "  other.oob\n"))))


class Write(Fixture):
    """restore and install: a verified source, the model and unit it is for, a typed word, and a board that says RU-complete."""

    def setUp(self) -> None:
        """Take a backup of a fake Wireless Link, and a folder that keeps the blobs the loader is given."""
        super().setUp()
        # The real table with the cut-down Kernel-Ping, the one partition the backup of the fake board holds at those numbers.
        patcher = mock.patch.object(R, "PART", {**R.PART, "NAND.Kernel-Ping": MINI[2][1:]})
        patcher.start()
        self.addCleanup(patcher.stop)
        self.saved = self.dir / "saved"
        self.saved.mkdir()
        self.backup = self.dir / "backup"
        self.run_with(self.board("wla"), lambda: commands.backup(self.rig(), self.backup))
        self.calls.unlink()
        self.words = ["write"]
        # The host running the tests may have a real speaker on its bus.
        busy = mock.patch.object(usb, "rom_busy", return_value=False)
        busy.start()
        self.addCleanup(busy.stop)

    def rig(self, lister: Callable | None = None) -> session.Rig:
        """Return a rig whose typed confirmation is self.words."""
        kit = super().rig(lister)
        kit.ask = lambda _prompt: self.words.pop(0) if self.words else ""
        return kit

    def go(self, board: dict, call: Callable[[], object]) -> object:
        """Call with the board, the call log and the blob folder."""
        with mock.patch.dict(os.environ, {"FAKE_SAVE": str(self.saved)}):
            return self.run_with(board, call)

    def writes(self) -> list[str]:
        """Return the loader calls that carried a blob."""
        return [c for c in (self.calls.read_text().splitlines() if self.calls.exists() else []) if "--watch-file" in c]

    def test_a_write_session_is_watched_longer_than_a_16_mib_write_takes(self) -> None:
        """A 16 MiB blob took about 195 s on a Wireless Link, from the SPL to the reset; the watch must clear it twice over."""
        self.assertLessEqual(R.BLOB_MAX, 0x1000000)
        self.assertGreaterEqual(write.WATCH, 2 * 195)

    def test_restore_writes_the_chosen_partition_from_a_blob_that_holds(self) -> None:
        """The board is read, the typed word is asked for, and the blob is the generic one with the plan's script and a header that holds."""
        done = self.go(self.board("wla"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertEqual((done["model"], done["sessions"], done["partitions"]), ("wla", 1, ["NAND.Kernel-Ping"]))
        self.assertEqual(len(self.writes()), 1)
        self.assertIn(f"{self.dir}/bundle/restore/u-boot.img", self.writes()[0])  # the generic images are the ones served
        self.assertIn(f"{self.dir}/bundle/restore/MLO", self.writes()[0])
        sessions = R.plan(R.Request(backup=self.backup, labels=["NAND.Kernel-Ping"], backup_only=True))
        blob = (self.saved / "blob0").read_bytes()
        self.assertEqual(blob, R.script_and_blob(sessions[0], generic=True, board="binky")[1])
        self.assertTrue(blob.startswith(b"SRB1"))

    def test_a_lost_session_is_tried_again_and_the_earlier_ones_are_not_written_twice(self) -> None:
        """Two sessions that the board never confirms are repeated whole; a refusal or a lost session beyond TRIES stops."""
        sessions = len(R.plan(R.Request(backup=self.backup, labels=["NAND.Kernel-Ping"], backup_only=True)))
        self.go(self.board("wla", blob="flaky", flaky=2), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertEqual(len(self.writes()), sessions + 2)
        self.assertEqual(len([m for m in self.said if "trying this session again" in m]), 2)
        self.calls.unlink()
        self.words = ["write"]
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", blob="flaky", flaky=write.TRIES), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertIn(f"tried {write.TRIES} times", str(caught.exception))
        self.assertEqual(len(self.writes()), write.TRIES)
        self.calls.unlink()
        self.words = ["write"]
        with self.assertRaises(write.RefusedError):
            self.go(self.board("wla", blob="refused"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertEqual(len(self.writes()), 1)

    def test_a_retry_waits_for_the_rom_and_keeps_each_tries_log(self) -> None:
        """A try that leaves our RAM SPL up (a 0451:6141 too) is not retried until the watchdog has put the ROM back."""
        busy = iter([True, True, False])
        with mock.patch.object(usb, "rom_busy", side_effect=lambda *_: next(busy, False)):
            self.go(self.board("wla", blob="flaky", flaky=1), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertEqual(len([m for m in self.said if "still in the last try's SPL" in m]), 1)

    def test_a_write_starts_at_the_session_it_is_told(self) -> None:
        """--from-session skips only sessions this unit confirmed before, and one past the last is refused; neither writes."""
        with mock.patch.object(R, "MAX_DATA_BLOCKS", 4):
            kit = self.rig()
            kit.first_session = 2
            with self.assertRaises(bundle.RecoveryError) as caught:
                self.go(self.board("wla"), lambda: write.restore(kit, self.backup, ["Kernel-Ping"]))
            self.assertIn("session(s) 1 of this write never said RU-complete", str(caught.exception))
            self.assertEqual(self.writes(), [])
            self.calls.unlink(missing_ok=True)
            self.words = ["write"]
            self.go(self.board("wla"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
            self.calls.unlink()
            self.words = ["write"]
            kit = self.rig()
            kit.first_session = 2
            done = self.go(self.board("wla"), lambda: write.restore(kit, self.backup, ["Kernel-Ping"]))
            self.assertGreater(done["sessions"], 1)
            self.assertEqual(len(self.writes()), done["sessions"] - 1)
            self.assertIn("session 1/", next(m for m in self.said if "skipped" in m))
            self.calls.unlink()
            # Another unit of the same model has the same blobs, but not this unit's record.
            self.words = ["write"]
            kit = self.rig()
            kit.first_session = 2
            with self.assertRaises(bundle.RecoveryError) as caught:
                self.go(self.board("wla", salt=1), lambda: write.restore(kit, self.backup, ["Kernel-Ping"], other_board=True))
            self.assertIn("never said RU-complete", str(caught.exception))
            self.calls.unlink(missing_ok=True)
            self.words = ["write"]
            kit = self.rig()
            kit.first_session = done["sessions"] + 1
            with self.assertRaises(bundle.RecoveryError):
                self.go(self.board("wla"), lambda: write.restore(kit, self.backup, ["Kernel-Ping"]))
            self.assertEqual(self.writes(), [])

    def test_restore_reads_the_board_first_and_writes_nothing_without_the_word(self) -> None:
        """Anything but the typed word stops with no blob served."""
        for word in ("", "yes", "WRITE"):
            self.words = [word]
            with self.assertRaises(bundle.RecoveryError) as caught:
                self.go(self.board("wla"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
            self.assertIn("nothing was written", str(caught.exception))
        self.assertEqual(self.writes(), [])
        self.assertTrue(self.calls.exists())  # the board was read (detect) before it asked

    def test_a_backup_is_never_written_to_another_model(self) -> None:
        """A speaker that is another model than the backup's is refused after it is read and before the word is asked for."""
        for model in ("st10", "st300", "st20"):
            self.calls.unlink(missing_ok=True)
            with self.subTest(model=model), self.assertRaises(bundle.RecoveryError) as caught:
                self.go(self.board(model), functools.partial(write.restore, self.rig(), self.backup, ["Kernel-Ping"]))
            self.assertIn("not writing one over the other", str(caught.exception))
            self.assertEqual(self.writes(), [])
        self.assertEqual(self.words, ["write"])  # never asked

    def test_a_backup_of_another_model_or_a_damaged_one_is_refused_before_a_write(self) -> None:
        """The manifest says the model, verify says the files; neither starts a write, and a damaged one not even the board."""
        other = self.dir / "other"
        self.run_with(self.board("st10"), lambda: commands.backup(self.rig(), other))
        self.calls.unlink()
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla"), lambda: write.restore(self.rig(), other, ["Kernel-Ping"]))
        self.assertIn("backup is of a rhino", str(caught.exception))
        self.assertEqual(self.writes(), [])
        self.calls.unlink()
        (self.backup / "mtd2-Kernel-Ping.oob").write_bytes(b"x")
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertIn("does not check out", str(caught.exception))
        self.assertFalse(self.calls.exists())

    def test_a_blob_the_tool_refuses_stops_before_the_typed_word(self) -> None:
        """A session whose blob is refused is a RecoveryError, and the person is never asked to type write."""
        with mock.patch.object(write.R, "script_and_blob", side_effect=write.R.RefusedError("blob too big")), self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertIn("blob too big", str(caught.exception))
        self.assertEqual((self.writes(), self.words), ([], ["write"]))

    def test_a_backup_of_another_unit_of_the_same_model_is_refused(self) -> None:
        """Every Wireless Link has the board code binky; only the per-unit manufacturing data tells them apart, and it must match."""
        other = self.board("wla", salt=1)
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(other, lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertIn("not of this speaker", str(caught.exception))
        self.assertIn("--other-board", str(caught.exception))
        self.assertEqual((self.writes(), self.words), ([], ["write"]))  # never asked

    def test_another_units_backup_can_be_written_on_purpose_but_never_its_manufacturing_data(self) -> None:
        """--other-board lets the kernel of another unit's backup through; the manufacturing data would hand over its identity and is refused."""
        other = self.board("wla", salt=1)
        done = self.go(other, lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"], other_board=True))
        self.assertEqual(done["partitions"], ["NAND.Kernel-Ping"])
        self.assertEqual(len(self.writes()), 1)
        for flag in (False, True):
            self.words = ["write"]
            with self.assertRaises(bundle.RecoveryError) as caught:
                self.go(other, lambda flag=flag: write.restore(self.rig(), self.backup, ["Kernel-Ping", "Manufacturing-Data"], other_board=flag))
            self.assertIn("never gets another one's manufacturing data", str(caught.exception))
        self.assertEqual(len(self.writes()), 1)

    def test_a_speaker_whose_identity_did_not_arrive_is_not_taken_for_the_same_unit(self) -> None:
        """Without the manufacturing pages the speaker cannot be told from another, so restore refuses."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", lost=[plan.detect_pieces()[0].name]), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertIn("not of this speaker", str(caught.exception))
        self.assertEqual(self.writes(), [])

    def test_a_session_the_board_does_not_confirm_is_unconfirmed_not_done(self) -> None:
        """A refused blob, a lost transfer, a failed step and a silent board each end in their own message, never in success."""
        for mode, text in (("refused", "refused the blob (it can also be a short or corrupt transfer)"), ("failed", "stopped at step backup-kernel-ping"),
                           ("lost", "transfer of the blob failed, so this session wrote nothing"), ("silent", "unconfirmed, not done")):
            self.words = ["write"]
            with self.subTest(mode=mode), self.assertRaises(bundle.RecoveryError) as caught:
                self.go(self.board("wla", blob=mode), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
            self.assertIn(text, str(caught.exception))

    def test_a_lost_transfer_is_tried_again_and_never_counts_as_a_refusal(self) -> None:
        """RU-fetch-failed wrote nothing, so the session gets all its attempts, unlike a refused blob."""
        self.words = ["write"]
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", blob="lost"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertNotIsInstance(caught.exception, write.RefusedError)
        self.assertIn(f"tried {write.TRIES} times", str(caught.exception))
        self.assertEqual(len(self.writes()), write.TRIES)

    def test_a_lost_transfer_ends_its_session_at_once(self) -> None:
        """The board resets after RU-fetch-failed, so the tool stops that loader instead of waiting out its watch."""
        self.words = ["write"]
        started = time.monotonic()
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go({**self.board("wla", blob="lost"), "linger": 60}, lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"]))
        self.assertLess(time.monotonic() - started, 30)
        self.assertIn("transfer of the blob failed", str(caught.exception))
        self.assertEqual(len(self.writes()), write.TRIES)
        self.assertFalse(any("did not reset itself" in line for line in self.said))

    def test_a_preview_board_is_written_only_when_asked_and_only_from_its_own_backup(self) -> None:
        """A restore refuses a preview board without --preview-board, install always; with it, its own backup goes back."""
        own = self.dir / "own"
        self.run_with(self.board("burns"), lambda: commands.backup(self.rig(), own))
        images = self.dir / "images"
        write_images(images, make_mlo(1), make_uboot())
        self.calls.unlink()
        for call in (lambda: write.restore(self.rig(), own, ["Kernel-Ping"]), lambda: write.install(self.rig(), images=images)):
            with self.assertRaises(bundle.RecoveryError) as caught:
                self.go(self.board("burns"), call)
            self.assertIn("a preview board", str(caught.exception))
            self.assertIn("Nothing was written", str(caught.exception))
        self.assertEqual(self.writes(), [])
        self.assertEqual(self.words, ["write"])  # never asked
        with self.assertRaises(bundle.RecoveryError) as caught:  # the Wireless Link's backup, on purpose or not
            self.go(self.board("burns"), lambda: write.restore(self.rig(), self.backup, ["Kernel-Ping"], preview_board=True))
        self.assertIn("not writing one over the other", str(caught.exception))
        self.assertEqual(self.writes(), [])
        done = self.go(self.board("burns"), lambda: write.restore(self.rig(), own, ["Kernel-Ping"], preview_board=True))
        self.assertEqual((done["model"], done["partitions"]), ("st10", ["NAND.Kernel-Ping"]))
        self.assertEqual(len(self.writes()), done["sessions"])
        self.assertIn(b"itest.s x${rt_b} == xburns;", (self.saved / "blob0").read_bytes())
        self.assertTrue(any("preview board" in line for line in self.said))

    def test_install_writes_the_release_boot_chain(self) -> None:
        """The boot chain of the images is planned, the board read, the word asked, and every session served as its own blob."""
        images = self.dir / "images"
        write_images(images, make_mlo(1), make_uboot())
        done = self.go(self.board("wla"), lambda: write.install(self.rig(), images=images))
        self.assertEqual((done["model"], done["erase_env"]), ("wla", False))
        self.assertEqual(len(self.writes()), done["sessions"])
        self.assertTrue((self.saved / "blob0").read_bytes().startswith(b"SRB1"))

    def test_install_refuses_unchecked_images_and_two_sources(self) -> None:
        """Images without their SHA256SUMS never start a write; a .stu and --images together, or neither, never reach the board."""
        images = self.dir / "images"
        write_images(images, make_mlo(1), make_uboot(), sums=False)
        with self.assertRaises(bundle.RecoveryError):
            self.go(self.board("wla"), lambda: write.install(self.rig(), images=images))
        self.assertEqual(self.writes(), [])
        self.calls.unlink(missing_ok=True)
        for stu_path, folder in ((None, None), (self.dir / "a.stu", images)):
            with self.assertRaises(bundle.RecoveryError):
                write.install(self.rig(), stu_path, folder)
        self.assertFalse(self.calls.exists())

    def test_the_command_line_restores_and_installs(self) -> None:
        """Restore and install through main: the same refusals, exit codes and the typed word."""
        images = self.dir / "images"
        write_images(images, make_mlo(1), make_uboot())
        common = ["--bundle", str(self.dir / "bundle"), "--loader", str(FAKE_LOADER), "--wait", "1"]
        quiet = {"lister": lambda: ROM, "sleep": lambda _s: None}
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = self.go(self.board("wla"), lambda: cli.main(["restore", str(self.backup), "--partition", "mtd2", *common], ask=lambda _p: "write", **quiet))
        self.assertEqual(code, 0, err.getvalue())
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(err):
            code = self.go(self.board("wla", salt=1), lambda: cli.main(["restore", str(self.backup), "--partition", "mtd2", *common], ask=lambda _p: "write", **quiet))
        self.assertEqual(code, 1)
        self.assertIn("--other-board", err.getvalue())
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            code = self.go(self.board("wla", salt=1), lambda: cli.main(["restore", str(self.backup), "--partition", "mtd2", "--other-board", *common], ask=lambda _p: "write", **quiet))
        self.assertEqual(code, 0)
        self.assertIn("NAND.Kernel-Ping", out.getvalue())
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(err):
            code = self.go(self.board("wla"), lambda: cli.main(["install", "--images", str(images), *common], ask=lambda _p: "no", **quiet))
        self.assertEqual(code, 1)
        self.assertIn("nothing was written", err.getvalue())
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
            cli.main(["restore", str(self.backup), *common])  # --partition is required


class Bundles(Fixture):
    """The bundle is only used whole and as built for this tool."""

    def test_a_missing_bundle_says_where_it_comes_from(self) -> None:
        """No bundle.json: the error names the release and the build script."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            bundle.load(self.dir / "nowhere")
        self.assertIn("build-bundle.sh", str(caught.exception))

    def test_the_digest_streams_empty_and_multi_chunk_files(self) -> None:
        """sha256 equals hashlib's on an empty file and on one of several chunks; any read of the file without a size, or above one chunk, fails."""
        real_open = open

        class Chunked:
            """An open file that only reads a bounded chunk at a time."""

            def __init__(self, handle: object) -> None:
                self.handle = handle

            def __enter__(self) -> "Chunked":
                return self

            def __exit__(self, *_: object) -> None:
                self.handle.close()

            def read(self, size: int = -1) -> bytes:
                if not 0 < size <= bundle.CHUNK:
                    msg = f"whole or oversized read: {size}"
                    raise AssertionError(msg)
                return self.handle.read(size)

        def chunked_open(file: object, mode: str = "r", *args: object, **kwargs: object) -> object:
            return Chunked(real_open(file, mode, *args, **kwargs))

        for size in (0, 1, bundle.CHUNK, 3 * bundle.CHUNK + 5):
            path = self.dir / f"blob{size}"
            path.write_bytes(bytes(range(256)) * (size // 256) + b"x" * (size % 256))
            want = hashlib.sha256(path.read_bytes()).hexdigest()
            with self.subTest(size=size), mock.patch("builtins.open", chunked_open), mock.patch("io.open", chunked_open):
                self.assertEqual(bundle.sha256(path), want)

    def test_a_changed_image_is_refused(self) -> None:
        """An image that no longer matches SHA256SUMS never reaches the loader."""
        (self.dir / "bundle/backup1/u-boot.img").write_text("x")
        with self.assertRaises(bundle.RecoveryError) as caught:
            bundle.load(self.dir / "bundle")
        self.assertIn("does not match", str(caught.exception))

    def test_external_session_directory_is_refused(self) -> None:
        """Session images cannot escape the bundle through a directory link."""
        folder = self.dir / "bundle"
        outside = self.dir / "external-session"
        (folder / "backup1").rename(outside)
        (folder / "backup1").symlink_to(outside, target_is_directory=True)
        for operation in (bundle.load, bundle.seal):
            with self.subTest(operation=operation.__name__), self.assertRaises(bundle.RecoveryError):
                operation(folder)

    def test_seal_refuses_metadata_symlinks_before_writing(self) -> None:
        """Neither metadata file is written when either destination is a link."""
        folder = self.dir / "bundle"
        for name in ("SHA256SUMS", "bundle.json"):
            with self.subTest(name=name):
                paths = [folder / n for n in ("SHA256SUMS", "bundle.json")]
                original = {p: p.read_bytes() for p in paths}
                sentinel = self.dir / (name + "-sentinel")
                sentinel.write_text("sentinel")
                target = folder / name
                target.unlink()
                target.symlink_to(sentinel)
                with self.assertRaises(bundle.RecoveryError):
                    bundle.seal(folder)
                self.assertEqual(sentinel.read_text(), "sentinel")
                self.assertEqual(next(p for p in paths if p != target).read_bytes(), original[next(p for p in paths if p != target)])
                target.unlink()
                target.write_bytes(original[target])

    def test_non_object_metadata_is_refused(self) -> None:
        """Malformed metadata yields a recovery error."""
        for value in (None, [], 42, "text", True):
            with self.subTest(value=value):
                (self.dir / "bundle/bundle.json").write_text(json.dumps(value))
                with self.assertRaises(bundle.RecoveryError):
                    bundle.load(self.dir / "bundle")

    def test_non_integer_format_is_refused(self) -> None:
        """JSON booleans and floats are not integer format identifiers."""
        path = self.dir / "bundle/bundle.json"
        meta = json.loads(path.read_text())
        for value in (True, 1.0):
            with self.subTest(value=value):
                path.write_text(json.dumps({**meta, "format": value}))
                with self.assertRaises(bundle.RecoveryError):
                    bundle.load(self.dir / "bundle")

    def test_a_bundle_for_another_plan_or_version_is_refused(self) -> None:
        """A bundle built for other sessions, or by another tool version, is not used."""
        meta = json.loads((self.dir / "bundle/bundle.json").read_text())
        for change, text in (({"sessions": {"detect": ""}}, "another dump plan"), ({"version": "9.9.9"}, "9.9.9")):
            (self.dir / "bundle/bundle.json").write_text(json.dumps({**meta, **change}))
            with self.assertRaises(bundle.RecoveryError) as caught:
                bundle.load(self.dir / "bundle")
            self.assertIn(text, str(caught.exception))

    def test_a_bundle_without_the_generic_u_boot_is_refused(self) -> None:
        """Restore and install boot the generic U-Boot, so a bundle without it is not complete."""
        shutil.rmtree(self.dir / "bundle" / bundle.GENERIC)
        with self.assertRaises(bundle.RecoveryError) as caught:
            bundle.load(self.dir / "bundle")
        self.assertIn(bundle.GENERIC, str(caught.exception))

    def test_a_write_session_serves_its_blob_and_waits_for_the_done_marker(self) -> None:
        """With a blob the loader gets --watch-file with the blob's SHA-256 and RU-complete, and no upload folder."""
        blob = self.dir / R.TFTP_NAME
        blob.write_bytes(b"blob")
        cmd = session.loader_command(self.rig(), bundle.GENERIC, self.dir, check=False, blob=blob)
        self.assertEqual(cmd[cmd.index("--watch-file") + 1:cmd.index("--watch-file") + 4], [R.TFTP_NAME, hashlib.sha256(b"blob").hexdigest(), str(blob)])
        self.assertEqual(cmd[cmd.index("--watch-marker") + 1], "RU-complete")
        self.assertNotIn("--upload-dir", cmd)

    def test_the_loader_command_pins_both_images(self) -> None:
        """The loader is given the SHA-256 of the SPL and the U-Boot it serves, the upload folder and DP-end."""
        cmd = session.loader_command(self.rig(), "backup1", self.dir, check=False)
        self.assertIn(self.bundle.digest("backup1/MLO"), cmd)
        self.assertIn(self.bundle.digest("backup1/u-boot.img"), cmd)
        # The loader reads --upload-dir only as the last pair of its command line.
        self.assertEqual(cmd[-2:], ["--upload-dir", str(self.dir)])
        # The marker lets the loader start the board over when it resets before a read is done.
        self.assertEqual(cmd[cmd.index("--watch-marker") + 1], "DP-end")
        self.assertEqual(session.loader_command(self.rig(), "backup1", self.dir, check=True)[-1], "--check")


class Entry(unittest.TestCase):
    """The per-model steps and the command line."""

    def test_every_model_has_its_entry_and_the_st20_keeps_its_pad_warning(self) -> None:
        """The ST20 steps name the BUSY pad (R/B#, pad 9) and never pad 4; the others need only a plain cable."""
        text = session.entry_text("st20")
        self.assertIn("BUSY", text)
        self.assertIn("pad 9", text)
        self.assertIn("NEVER connect pad 4 to ground", text)
        for model in ("st10", "wla", "st300"):
            self.assertIn("plain micro-USB cable", session.entry_text(model))
        self.assertIn("Unplug the cable", session.entry_text("st300"))
        self.assertEqual(set(session.ENTRY), {"st10", "wla", "st300", "st20"})

    def run_cli(self, *argv: str, **kwargs: object) -> tuple[int, str, str]:
        """Run the command line; return its exit status, stdout and stderr."""
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = cli.main(list(argv), **kwargs)
        return code, out.getvalue(), err.getvalue()

    def test_entry_and_bundle_spec_commands(self) -> None:
        """`entry` and `bundle-spec` print without a bundle or a board."""
        code, out, _ = self.run_cli("entry", "st20")
        self.assertEqual(code, 0)
        self.assertIn("pad 4", out)
        code, out, _ = self.run_cli("bundle-spec")
        self.assertEqual(out.splitlines()[0], "detect\tmtd12.0:0xfe00000:0x40000")

    def test_detect_backup_verify_through_the_command_line(self) -> None:
        """The three commands end to end: exit codes, JSON and the messages."""
        with tempfile.TemporaryDirectory() as tmp, contextlib.ExitStack() as stack:
            folder = Path(tmp)
            for patcher in (mock.patch.object(R, "PARTITIONS", MINI), mock.patch.object(plan, "PIECE", 0x40000), mock.patch.object(plan, "SESSION", 0x80000)):
                stack.enter_context(patcher)
            make_bundle(folder / "bundle")
            board = {**BOARDS["wla"], "mfg_piece": plan.detect_pieces()[0].name}
            stack.enter_context(mock.patch.dict(os.environ, {"FAKE_BOARD": json.dumps(board), "FAKE_CALLS": str(folder / "calls")}))
            common = ["--bundle", str(folder / "bundle"), "--loader", str(FAKE_LOADER), "--wait", "1"]
            quiet = {"lister": lambda: ROM, "sleep": lambda _s: None}
            code, out, err = self.run_cli("detect", "--json", *common, **quiet)
            self.assertEqual(code, 0, err)
            self.assertEqual(json.loads(out)["model"], "wla")
            code, out, err = self.run_cli("backup", str(folder / "b"), *common, **quiet)
            self.assertEqual(code, 0, err)
            self.assertIn("never upload", out)
            code, out, _ = self.run_cli("verify", str(folder / "b"))
            self.assertEqual((code, out.strip()), (0, "backup ok"))
            (folder / "b/mtd0-SPL.oob").write_bytes(b"x")
            code, out, _ = self.run_cli("verify", str(folder / "b"), "--json")
            self.assertEqual(code, 1)
            self.assertFalse(json.loads(out)["ok"])
            code, _, err = self.run_cli("detect", "--bundle", str(folder / "none"), "--loader", str(FAKE_LOADER), **quiet)
            self.assertEqual(code, 1)
            self.assertIn("no rescue bundle", err)


class UsbBus(unittest.TestCase):
    """Finding the ROM and the SPL on the bus."""

    def test_our_spl_gadget_is_told_from_the_rom(self) -> None:
        """The ROM's 0451:6141 has one configuration, our RAM SPL's two: only the SPL's counts as busy."""
        with tempfile.TemporaryDirectory() as tmp:
            dev = Path(tmp) / "1-1"
            dev.mkdir()
            for name, value in (("idVendor", "0451\n"), ("idProduct", "6141\n"), ("bNumConfigurations", " 1\n")):
                (dev / name).write_text(value)
            self.assertFalse(usb.rom_busy(Path(tmp)))
            (dev / "bNumConfigurations").write_text(" 2\n")
            self.assertTrue(usb.rom_busy(Path(tmp)))
            self.assertFalse(usb.wait_rom_free(0, lambda _s: None, Path(tmp)))

    def test_wait_for_polls_until_the_rom_shows_up(self) -> None:
        """The ROM may come a few seconds after the call; the wait returns it, or None after the time."""
        seen = iter([[], [], [(0x1D6B, 2), usb.ROM_ID]])
        self.assertEqual(usb.wait_for({usb.ROM_ID}, 5, lambda: next(seen), lambda _s: None), usb.ROM_ID)
        self.assertIsNone(usb.wait_for({usb.ROM_ID}, 2, list, lambda _s: None))

    def test_system_profiler_output_is_read(self) -> None:
        """The nested macOS system_profiler JSON gives the same pairs."""
        tree = [{"_name": "hub", "vendor_id": "0x05ac  (Apple)", "product_id": "0x1234",
                 "_items": [{"_name": "AM335x USB", "vendor_id": "0x0451", "product_id": "0x6141"}]}]
        self.assertEqual(usb.walk_profiler(tree), [(0x05AC, 0x1234), usb.ROM_ID])

    def test_hints_name_the_fix(self) -> None:
        """Known loader failures give a sentence: permissions, two speakers, no U-Boot."""
        self.assertIn("sudo", session.hint_for("open failed: LIBUSB_ERROR_ACCESS"))
        self.assertIn("one at a time", session.hint_for("found more than one device"))
        self.assertEqual(session.hint_for("fine"), "")

    def test_polls_before_u_boot_spoke_are_no_hint(self) -> None:
        """Every session polls for U-Boot's gadget before U-Boot is up: once U-Boot has spoken, that is not the failure."""
        polls = "attempt 3 did not reach U-Boot's gadget\n"
        self.assertIn("U-Boot did not come up", session.hint_for(polls))
        self.assertEqual(session.hint_for(polls + "[ 57622ms] stage=UBOOT session=3 uboot: DP-start\n"), "")

    def test_a_piece_the_loader_received_whole_counts_as_sent(self) -> None:
        """The board's sent marker can be lost on netconsole; the loader's own line for the whole piece stands in for it."""
        log = "[103081ms] stage=UBOOT session=3 TFTP upload complete file=mtd9.5 bytes=17301504\n"
        self.assertTrue(plan.received(log, "mtd9.5"))
        self.assertFalse(plan.received(log, "mtd9"))
        self.assertFalse(plan.received("TFTP WRQ accepted file=mtd9.5 -> x\n", "mtd9.5"))


if __name__ == "__main__":
    unittest.main()
