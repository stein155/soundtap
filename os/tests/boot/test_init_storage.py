# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""storage.sh's steps around persistent storage: the boot trace, the clock saver and Bose's retry.

mount_persistent, rotate_boot_logs and the saved clock read fixed paths under /mnt/nv; what
they do on the speaker is pinned by rootfs_check.py. These run the steps whose paths a test
can point elsewhere.
"""
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript

# A date stub: "+%s" prints NOW, a set is recorded, anything else prints a fixed date.
DATE = 'case "$1" in +%s) echo "${NOW:-1700000000}" ;; -u) ;; *) echo "Tue Dec 22 2026" ;; esac'


class Storage(unittest.TestCase):
    """bootmark, mark_storage_ready, forget_bose_retry, the clock save and restore_clock."""

    def setUp(self) -> None:
        """Make an init script root with date stubbed."""
        self.dir = tempfile.TemporaryDirectory()
        self.init = InitScript(self.dir.name)
        self.init.stub("date", DATE)
        self.root = Path(self.dir.name)
        self.trace = self.root / "boot-trace"

    def tearDown(self) -> None:
        """Remove the temp root."""
        self.dir.cleanup()

    def log(self) -> str:
        """Return the init log, empty when nothing was logged."""
        return self.init.log.read_text() if self.init.log.exists() else ""

    def test_bootmark_appends_a_dated_line(self) -> None:
        """A bootmark appends the date and its words to the boot trace."""
        self.trace.write_text("old\n")
        self.init.run(f'BOOT_TRACE="{self.trace}"\nbootmark one two\nbootmark three')
        self.assertEqual(self.trace.read_text(), "old\nTue Dec 22 2026 one two\nTue Dec 22 2026 three\n")

    def test_bootmark_without_a_trace_goes_on(self) -> None:
        """A trace that cannot be written (flash full or absent) costs nothing but the line.

        The shell still names the failed redirection on stderr: >> opens before 2> applies.
        """
        done = self.init.run(f'BOOT_TRACE="{self.root}/no/such/trace"\nbootmark x; echo "rc=$?"')
        self.assertEqual(done.stdout, "rc=0\n")

    def test_mark_storage_ready_marks_the_trace_and_names_the_netfail_log(self) -> None:
        """mark_storage_ready marks the trace and sets where netwatch keeps a failed network's state."""
        done = self.init.run(f'BOOT_TRACE="{self.trace}"\nmark_storage_ready\necho "$NETFAIL_LOG"')
        self.assertEqual(self.trace.read_text(), "Tue Dec 22 2026 persistent storage ready\n")
        self.assertEqual(done.stdout, f"{self.init.nv}/soundtap-netfail.log\n")

    def test_forget_bose_retry(self) -> None:
        """soundtap-root is asked to drop Bose's retry; a failure is logged and the boot goes on."""
        helper = self.root / "soundtap-root"
        for present, rc, calls, warned in ((False, 0, [], False), (True, 0, ["soundtap-root bose-retry"], False),
                                           (True, 1, ["soundtap-root bose-retry"], True)):
            with self.subTest(present=present, rc=rc):
                self.init.calls_file.unlink(missing_ok=True)
                self.init.log.unlink(missing_ok=True)
                helper.unlink(missing_ok=True)
                if present:
                    self.init.stub("soundtap-root", f"exit {rc}", where=self.root)
                done = self.init.run(f'ROOT_HELPER="{helper}"\nforget_bose_retry; echo "rc=$?"')
                self.assertEqual(done.stdout.splitlines()[-1], "rc=0")
                self.assertEqual(self.init.calls(), calls)
                self.assertEqual("WARNING: Bose's update retry not checked" in self.log(), warned)

    def test_save_clock_only_with_persistent_storage(self) -> None:
        """save_clock asks the script to save the clock only where the clock is kept."""
        self.init.stub("init.d-soundtap")
        self.init.run("PERSISTENT_CLOCK=0\nsave_clock")
        self.assertEqual(self.init.calls(), [])
        self.init.run("PERSISTENT_CLOCK=1\nsave_clock")
        self.assertEqual(self.init.calls(), ["init.d-soundtap save-clock"])

    def test_the_clock_saver_saves_the_clock_and_the_log(self) -> None:
        """Every 15 minutes the saver saves the clock and the log's tail; none runs without storage."""
        self.init.stub("init.d-soundtap")
        # The first wait ends at once, the second ends the loop.
        self.init.stub("sleep", f'[ ! -e "{self.root}/slept" ] && : >"{self.root}/slept"')
        self.init.run("PERSISTENT_CLOCK=0\nstart_clock_saver\nwait")
        self.assertEqual(self.init.calls(), [])
        self.init.run("PERSISTENT_CLOCK=1\nstart_clock_saver\nwait")
        self.assertEqual(self.init.calls(), ["sleep 900", "init.d-soundtap save-clock", "init.d-soundtap save-log",
                                             "sleep 900"])

    def test_a_set_clock_is_left_alone(self) -> None:
        """A clock past 2020 without a kept clock is not set; the boot line is logged either way."""
        self.init.run("PERSISTENT_CLOCK=0\nrestore_clock")
        self.assertNotIn("date -u -s", "\n".join(self.init.calls()))
        self.assertEqual(self.log(), "[soundtap] boot Tue Dec 22 2026\n")


if __name__ == "__main__":
    unittest.main()
