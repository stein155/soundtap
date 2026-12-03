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
import io
import itertools
import json
import os
import sys
import tempfile
import unittest
from collections.abc import Callable
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
RECOVERY = ROOT / "recovery"
sys.path.insert(0, str(RECOVERY))

from soundtap_recovery import bundle, cli, commands, plan, session, usb  # noqa: E402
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


def make_bundle(folder: Path, *, st20: bool = True) -> bundle.Bundle:
    """Build a bundle of fake images: each U-Boot is the dump spec the fake board plays."""
    for name, spec in plan.bundle_sessions().items():
        (folder / name).mkdir(parents=True)
        (folder / name / "u-boot.img").write_text(spec)
        (folder / name / "MLO").write_bytes(b"spl-" + name.encode())
    if st20:
        (folder / "st20").mkdir()
        (folder / "st20/MLO").write_bytes(b"spl-st20")
    bundle.seal(folder)
    return bundle.load(folder)


class Fixture(unittest.TestCase):
    """A fake board, a bundle and a rig, with the partition table cut down."""

    def setUp(self) -> None:
        """Cut the table, make the bundle and the working folder."""
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.dir = Path(self.tmp.name)
        for patcher in (mock.patch.object(R, "PARTITIONS", MINI), mock.patch.object(plan, "PIECE", 0x40000), mock.patch.object(plan, "SESSION", 0x80000)):
            patcher.start()
            self.addCleanup(patcher.stop)
        self.bundle = make_bundle(self.dir / "bundle")
        self.calls = self.dir / "calls"
        self.said: list[str] = []

    def board(self, model: str = "wla", **extra: object) -> dict:
        """Return a FAKE_BOARD for a model, with extra properties."""
        return {**BOARDS[model], "mfg_piece": plan.detect_pieces()[0].name, **extra}

    def rig(self, spl: str = "sm2", lister: Callable | None = None) -> session.Rig:
        """Return a rig on the fake loader that sleeps for nothing."""
        return session.Rig(self.bundle, FAKE_LOADER, spl, "", 1, 5, lister or (lambda: ROM), lambda _s: None, self.said.append)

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

    def test_bundle_sessions_name_detect_and_every_backup_session(self) -> None:
        """The bundle has a detect image reading only the manufacturing data, then backup1..N."""
        named = plan.bundle_sessions()
        self.assertEqual(named["detect"], "mtd12.0:0xfe00000:0x40000")
        self.assertEqual(list(named)[1:], [f"backup{n}" for n in range(1, len(plan.sessions()) + 1)])

    def test_the_board_build_asks_for_the_same_reads(self) -> None:
        """The bootcmd the build script and its checker bake in reads raw pages, 2112 bytes each."""
        checker = (ROOT / "os/support/check_wla_uboot_ram.py").read_text()
        build = (ROOT / "os/bootloader/build-wla-uboot.sh").read_text()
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
        """All four boards are told apart; the ST20 needs its own SPL and its SYSBOOT strap."""
        for model in BOARDS:
            with self.subTest(model=model):
                found = self.run_with(self.board(model), lambda model=model: commands.detect(self.rig("st20" if model == "st20" else "sm2")))
                self.assertEqual(found["model"], model)
                self.assertEqual(found["board"], BOARDS[model]["rt_b"])

    def test_bad_blocks_and_manufacturing_check_are_reported(self) -> None:
        """The bad block list comes back, and the manufacturing data was checked against the board code."""
        found = self.run_with(self.board("wla", bad=[0x180000]), lambda: commands.detect(self.rig()))
        self.assertEqual(found["bad_blocks"], ["0x180000"])
        self.assertTrue(found["manufacturing_data_checked"])

    def test_unknown_boards_are_refused(self) -> None:
        """A board code this tool does not know, one on the wrong module, wrong straps or a contradicting name stop it."""
        cases = {
            "unknown board": ({"rt_b": "spotty3", "rt_m": "sm2", "sysboot": 0x0040030B}, "unknown board 'spotty3'"),
            "other scm board": ({"rt_b": "lisa", "rt_m": "scm", "sysboot": 0x00420312}, "unknown board 'lisa'"),
            "wrong module": ({"rt_b": "binky", "rt_m": "scm", "sysboot": 0x0040030B}, "unknown board 'binky' on module 'scm'"),
            "st20 with sm2 straps": ({"rt_b": "spotty", "rt_m": "scm", "sysboot": 0x0040030B}, "SYSBOOT"),
            "sm2 with st20 straps": ({"rt_b": "binky", "rt_m": "sm2", "sysboot": 0x00420312}, "SYSBOOT"),
            "name contradicts": ({"mfg_name": "rhino"}, "manufacturing data names 'rhino'"),
        }
        for name, (change, text) in cases.items():
            with self.subTest(name), self.assertRaises(bundle.RecoveryError) as caught:
                self.run_with({**self.board("wla"), **change}, lambda: commands.detect(self.rig()))
            self.assertIn(text, str(caught.exception))

    def test_a_silent_board_is_refused(self) -> None:
        """No identity in the console means no model: nothing is guessed."""
        silent = {k: v for k, v in self.board("wla").items() if k not in ("rt_b", "rt_m")}
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(silent, lambda: commands.detect(self.rig()))
        self.assertIn("did not say what it is", str(caught.exception))

    def test_no_rom_on_the_bus_says_what_to_check(self) -> None:
        """Without 0451:6141 the error names the cable and the OTG adapter; with 0451:d022 it says to power-cycle."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(self.board(), lambda: commands.detect(self.rig(lister=list)))
        self.assertIn("OTG adapter", str(caught.exception))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(self.board(), lambda: commands.detect(self.rig(lister=lambda: [usb.SPL_ID])))
        self.assertIn("power-cycle", str(caught.exception))

    def test_a_loader_that_fails_gets_the_st20_hint(self) -> None:
        """When the board never reaches U-Boot on the sm2 SPL, the error points at the ST20's BUSY pad."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with({**self.board(), "no_rom": True}, lambda: commands.detect(self.rig()))
        self.assertIn("BUSY pad", str(caught.exception))
        self.assertIn("--spl st20", str(caught.exception))

    def test_missing_spl_is_refused(self) -> None:
        """--spl st20 on a bundle without the ST20 SPL stops before any USB."""
        other = make_bundle(self.dir / "plain", st20=False)
        rig = self.rig("st20")
        rig.bundle = other
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.run_with(self.board("st20"), lambda: commands.detect(rig))
        self.assertIn("no st20 SPL", str(caught.exception))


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
        self.assertFalse((out / "manifest.json").exists())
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
        self.assertIn("not the board of the earlier sessions", str(caught.exception))

    def test_an_unknown_board_is_refused_before_anything_is_kept(self) -> None:
        """The first session already refuses an unknown board."""
        with self.assertRaises(bundle.RecoveryError):
            self.backup({**self.board(), "rt_b": "burns"})
        self.assertEqual(list((self.dir / "backup/.partial").glob("mtd*")), [])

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


class Bundles(Fixture):
    """The bundle is only used whole and as built for this tool."""

    def test_a_missing_bundle_says_where_it_comes_from(self) -> None:
        """No bundle.json: the error names the release and the build script."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            bundle.load(self.dir / "nowhere")
        self.assertIn("build-bundle.sh", str(caught.exception))

    def test_a_changed_image_is_refused(self) -> None:
        """An image that no longer matches SHA256SUMS never reaches the loader."""
        (self.dir / "bundle/backup1/u-boot.img").write_text("x")
        with self.assertRaises(bundle.RecoveryError) as caught:
            bundle.load(self.dir / "bundle")
        self.assertIn("does not match", str(caught.exception))

    def test_a_bundle_for_another_plan_or_version_is_refused(self) -> None:
        """A bundle built for other sessions, or by another tool version, is not used."""
        meta = json.loads((self.dir / "bundle/bundle.json").read_text())
        for change, text in (({"sessions": {"detect": ""}}, "another dump plan"), ({"version": "9.9.9"}, "9.9.9")):
            (self.dir / "bundle/bundle.json").write_text(json.dumps({**meta, **change}))
            with self.assertRaises(bundle.RecoveryError) as caught:
                bundle.load(self.dir / "bundle")
            self.assertIn(text, str(caught.exception))

    def test_the_loader_command_pins_both_images(self) -> None:
        """The loader is given the SHA-256 of the SPL and the U-Boot it serves, and the upload folder."""
        cmd = session.loader_command(self.rig(), "backup1", self.dir, check=False)
        self.assertIn(self.bundle.digest("backup1/MLO"), cmd)
        self.assertIn(self.bundle.digest("backup1/u-boot.img"), cmd)
        self.assertEqual(cmd[cmd.index("--upload-dir") + 1], str(self.dir))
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


if __name__ == "__main__":
    unittest.main()
