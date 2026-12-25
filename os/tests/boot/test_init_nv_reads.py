# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Init reads a path soundtapd could make only when it is a regular file of its own.

/mnt/nv/soundtap is soundtapd's, and soundtapd may make a path that is missing from /mnt/nv
(the boot trace after a factory reset, the saved clock). What it puts there need not be a
file: a FIFO blocks a read until a writer comes, so the boot would stop there and the
watchdog reset into the same stop; a link to a file of root's would be read into the log.
Each test puts a FIFO or a link where the boot reads, and runs the step with a time limit.
"""
import os
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript

# A FIFO read without the guard waits for a writer; the step must be done well before this.
LIMIT = 10


class NVReads(unittest.TestCase):
    """nv_file and nv_dir, and the boot steps that read through them."""

    def setUp(self) -> None:
        """Make an init script root with its persistent soundtap directory."""
        self.dir = tempfile.TemporaryDirectory()
        self.root = Path(self.dir.name)
        self.init = InitScript(self.root)
        self.home = self.init.nv / "soundtap"
        self.home.mkdir()

    def tearDown(self) -> None:
        """Let a reader still blocked on a FIFO go, then remove the temp root."""
        for path in self.root.rglob("*"):
            if stat.S_ISFIFO(path.lstat().st_mode):
                os.close(os.open(path, os.O_RDWR | os.O_NONBLOCK))
        self.dir.cleanup()

    def run_step(self, code: str) -> str:
        """Run code within LIMIT seconds and return its output; a hang fails the test."""
        try:
            done = self.init.run(f"{code}\necho step-done", check=False, timeout=LIMIT)
        except subprocess.TimeoutExpired:
            self.fail(f"the step did not finish in {LIMIT} s")
        self.assertIn("step-done", done.stdout, f"the step did not finish: {done.stderr}")
        return done.stdout

    def test_only_a_regular_file_counts(self) -> None:
        """A FIFO, a link (to a file, a device or nowhere) and a directory are no file to nv_file."""
        os.mkfifo(self.home / "fifo")
        (self.home / "file").write_text("x\n")
        (self.home / "link").symlink_to(self.home / "file")
        (self.home / "dangling").symlink_to(self.home / "none")
        (self.home / "device").symlink_to("/dev/null")
        (self.home / "dir").mkdir()
        out = self.run_step(" ".join(
            f'nv_file "{self.home / n}" && echo "{n}=file";' for n in ("fifo", "file", "link", "dangling", "device", "dir")))
        self.assertEqual([line for line in out.splitlines() if "=file" in line], ["file=file"])

    def test_a_link_in_place_of_a_directory_is_replaced(self) -> None:
        """nv_dir removes a link where a directory belongs and makes the directory."""
        target = self.root / "elsewhere"
        target.mkdir()
        (self.home / "codec").symlink_to(target)
        self.run_step(f'nv_dir "{self.home / "codec"}"')
        self.assertTrue((self.home / "codec").is_dir())
        self.assertFalse((self.home / "codec").is_symlink())

    def test_a_fifo_at_the_boot_trace_is_replaced(self) -> None:
        """rotate_boot_logs removes a FIFO at the trace, and the next mark makes a file of it."""
        self.init.stub("init.d-soundtap")
        self.init.stub("date", "echo now")
        trace = self.init.nv / "soundtap-boot.log"
        os.mkfifo(trace)
        self.run_step("rotate_boot_logs\nbootmark persistent storage ready")
        self.assertTrue(trace.is_file())
        self.assertEqual(trace.read_text(), "now persistent storage ready\n")

    def test_a_link_at_the_boot_trace_takes_no_mark(self) -> None:
        """A link at the trace is removed, so a bootmark never appends to its target as root."""
        self.init.stub("init.d-soundtap")
        target = self.root / "roots-file"
        target.write_text("root's\n")
        (self.init.nv / "soundtap-boot.log").symlink_to(target)
        self.run_step("rotate_boot_logs\nbootmark x")
        self.assertEqual(target.read_text(), "root's\n")
        self.assertFalse((self.init.nv / "soundtap-boot.log").is_symlink())

    def test_a_directory_at_the_trimmed_trace_is_no_lasting_block(self) -> None:
        """A directory at the trim's .tmp name goes, so a long trace is still cut."""
        self.init.stub("init.d-soundtap")
        trace = self.init.nv / "soundtap-boot.log"
        trace.write_text("x" * 70000)
        (self.init.nv / "soundtap-boot.log.tmp" / "sub").mkdir(parents=True)
        self.run_step("rotate_boot_logs")
        self.assertEqual(trace.stat().st_size, 32768)

    def test_a_link_at_the_trimmed_trace_takes_no_trim(self) -> None:
        """The trace soundtapd made long, with a link at its .tmp name: the trim writes no target."""
        self.init.stub("init.d-soundtap")
        target = self.root / "roots-file"
        target.write_text("root's\n")
        trace = self.init.nv / "soundtap-boot.log"
        trace.write_text("x" * 70000)
        (self.init.nv / "soundtap-boot.log.tmp").symlink_to(target)
        self.run_step("rotate_boot_logs")
        self.assertEqual(target.read_text(), "root's\n")
        self.assertFalse(trace.is_symlink())
        self.assertEqual(trace.stat().st_size, 32768)

    def test_a_directory_at_the_codec_script_is_not_taken(self) -> None:
        """A directory named like the codec script is no script: the copy from the other slot is tried."""
        self.init.stub("ubiattach", "exit 1")
        codec = self.home / "codec"
        (codec / "rhino_sm2_normal.cfg").mkdir(parents=True)
        self.run_step(f'CODEC_DIR="{codec}"\ncodec_script_from_other_slot rhino_sm2_normal.cfg || :')
        self.assertFalse((codec / "rhino_sm2_normal.cfg").is_dir())

    def test_a_fifo_at_the_snapserver_probe_does_not_hold_the_boot(self) -> None:
        """start_snapserver removes a FIFO at its write probe's name and goes on."""
        (self.home / "snapserver").mkdir()
        out = self.run_step('mkfifo "$NV_DIR/soundtap/snapserver/.writable.$$"\n'
                            'start_snapserver >/dev/null 2>&1; echo "probe=$?"')
        self.assertNotIn("probe=1", out)

    def probe(self, where: Path) -> subprocess.CompletedProcess[str]:
        """Run nv_writable on where, and say its return code and that the script went on."""
        return self.init.run(f'nv_writable "{where}"; echo "rc=$?"', timeout=LIMIT)

    def test_the_probe_of_a_writable_directory_leaves_nothing(self) -> None:
        """A directory that takes a file is writable, and the probe's file is gone again."""
        done = self.probe(self.home)
        self.assertEqual((done.stdout, done.stderr, list(self.home.iterdir())), ("rc=0\n", "", []))

    def test_a_probe_that_cannot_write_says_nothing(self) -> None:
        """A failed write, as on read-only flash: return code 1, nothing on init's stderr, and the boot goes on.

        A missing directory stands in for read-only flash, which root (CI's user) cannot make of a
        folder: the shell fails the same redirection either way.
        """
        done = self.probe(self.home / "missing")
        self.assertEqual((done.stdout, done.stderr), ("rc=1\n", ""))

    def test_a_probe_name_that_cannot_be_cleared_says_nothing(self) -> None:
        """When what is at the probe's name cannot go, that is the answer: return code 1, no write tried, nothing on stderr."""
        self.init.stub("rm", "echo rm: read-only file system >&2; exit 1")
        done = self.probe(self.home)
        self.assertEqual((done.stdout, done.stderr, list(self.home.iterdir())), ("rc=1\n", "", []))

    def test_a_marker_that_cannot_be_made_does_not_end_the_boot(self) -> None:
        """mark_network_ready goes on when its run directory takes no file: the watchdog's answer, not the shell's end."""
        marker = self.root / "no/such/dir/network-ready"
        self.run_step(f'NETWORK_READY="{marker}" SOUNDTAPD_USER=\nmark_network_ready')
        self.assertFalse(marker.exists())

    def test_the_snapserver_directory_is_no_link(self) -> None:
        """start_snapserver replaces a link at its directory instead of writing through it."""
        target = self.root / "elsewhere"
        target.mkdir()
        (self.home / "snapserver").symlink_to(target)
        self.run_step("start_snapserver >/dev/null 2>&1 || :")
        self.assertFalse((self.home / "snapserver").is_symlink())
        self.assertEqual(list(target.iterdir()), [])

    def test_a_fifo_at_the_saved_clock_is_not_read(self) -> None:
        """restore_clock goes on past a FIFO at the saved clock."""
        os.mkfifo(self.init.nv / "soundtap-clock")
        self.run_step("PERSISTENT_CLOCK=1\nrestore_clock")

    def test_a_fifo_at_the_room_name_falls_back_to_the_mac(self) -> None:
        """set_hostname goes on past a FIFO at the room name and names the speaker by its MAC."""
        self.init.stub("hostname")
        os.mkfifo(self.home / "hostname")
        self.run_step("MODEL=st10 identity_mac=0017EB123456\nset_hostname")
        self.assertEqual(self.init.calls(), ["hostname soundtap-123456"])

    def test_the_room_name_still_names_the_speaker(self) -> None:
        """A room name in a file of its own still wins."""
        self.init.stub("hostname")
        (self.home / "hostname").write_text("keuken\n")
        self.run_step("MODEL=st10 identity_mac=0017EB123456\nset_hostname")
        self.assertEqual(self.init.calls(), ["hostname keuken"])

    def test_a_link_at_the_st20_address_is_not_read(self) -> None:
        """st20_eth0 reads no address through a link; the defaults stay."""
        for name in ("ifconfig", "ip"):
            self.init.stub(name)
        self.init.stub("lan-allow.sh", where=self.init.opt)
        target = self.root / "roots-file"
        target.write_text("10.9.9.9/24 10.9.9.1\n")
        (self.home / "st20-eth0").symlink_to(target)
        self.run_step("a=edge\nst20_eth0")
        self.assertIn("st20 eth0: 192.168.1.101/24", self.init.log.read_text())

    def test_a_link_at_the_codec_script_is_copied_over(self) -> None:
        """A link in place of the codec script is removed, so the copy from the other slot is tried."""
        self.init.stub("ubiattach", "exit 1")
        target = self.root / "roots-file"
        target.write_text("w 30 00 00\n")
        codec = self.home / "codec"
        codec.mkdir()
        (codec / "rhino_sm2_normal.cfg").symlink_to(target)
        self.run_step(f'CODEC_DIR="{codec}"\ncodec_script_from_other_slot rhino_sm2_normal.cfg || :')
        self.assertFalse((codec / "rhino_sm2_normal.cfg").is_symlink())


if __name__ == "__main__":
    unittest.main()
