# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""watchdog.sh's log bound without syslogd: trim_log_without_syslogd.

With syslogd the log is its file and syslogd rotates it; without, this keeps the shared file
under 512 KiB by cutting it back to its last 256 KiB. sleep is stubbed: one look, then the loop ends.
"""
import tempfile
import unittest

from boot.init_script import InitScript


def trim(size: int, *, syslogd: bool) -> tuple[bytes, bytes, list[str]]:
    """Run one look of trim_log_without_syslogd on a log of size bytes; return it before and after, and the calls."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        init.stub("sleep", f'[ ! -e "{d}/slept" ] && : >"{d}/slept"')
        before = bytes(i % 251 for i in range(size))
        init.log.write_bytes(before)
        log_file = f"{d}/syslogd-file" if syslogd else "$LOG"
        init.run(f'LOG_FILE="{log_file}"\ntrim_log_without_syslogd\nwait')
        return before, init.log.read_bytes(), init.calls()


class TrimWithoutSyslogd(unittest.TestCase):
    """trim_log_without_syslogd."""

    def test_with_syslogd_nothing_runs(self) -> None:
        """With syslogd's file in use (LOG is the FIFO) no trim loop starts."""
        before, after, calls = trim(600_000, syslogd=True)
        self.assertEqual((after, calls), (before, []))

    def test_a_big_log_keeps_its_last_256_kib(self) -> None:
        """A log over 512 KiB is cut to its last 256 KiB in place."""
        before, after, calls = trim(600_000, syslogd=False)
        self.assertEqual(after, before[-262_144:])
        self.assertEqual(calls[0], "sleep 60")

    def test_a_small_log_is_left_alone(self) -> None:
        """A log up to 512 KiB stays as it is."""
        before, after, _ = trim(524_288, syslogd=False)
        self.assertEqual(after, before)


if __name__ == "__main__":
    unittest.main()
