# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Init keeps the AM335x's reset status for /api/health and clears what it read (ADR 0052)."""
import re
import tempfile
import unittest

from boot.init_script import INIT, InitScript

WRITE = 4  # "devmem ADDR WIDTH VALUE": a write, as the stub records it


def record(read: str) -> tuple[str | None, list[str], list[str]]:
    """Run record_reset_cause with devmem reading read; return the kept file, devmem's writes and the log."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        # devmem ADDR WIDTH reads; devmem ADDR WIDTH VALUE writes and prints nothing.
        init.stub("devmem", f"[ $# -eq 3 ] || {{ {read}; }}")
        init.run("record_reset_cause")
        kept = init.run_dir / "reset-status"
        writes = [c for c in init.calls() if c.startswith("devmem") and len(c.split()) == WRITE]
        log = init.log.read_text().splitlines() if init.log.exists() else []
        return (kept.read_text().strip() if kept.exists() else None), writes, log


class ResetCause(unittest.TestCase):
    """record_reset_cause and where init calls it."""

    def test_keeps_logs_and_clears_what_it_read(self) -> None:
        """The value read goes to /run/soundtap/reset-status and the log, and is written back to clear it.

        PRM_RSTST is write-1-to-clear, so writing back what was read clears exactly those bits
        and no reset that lands between the read and the write.
        """
        kept, writes, log = record("echo 0x00000011")
        self.assertEqual(kept, "0x00000011")
        self.assertEqual(writes, ["devmem 0x44e00f08 32 0x00000011"])
        self.assertIn("[soundtap] reset status: PRM_RSTST 0x00000011", log)

    def test_zero_is_kept_and_not_written(self) -> None:
        """A status with no bit set is kept as read, with nothing to clear."""
        kept, writes, _ = record("echo 0x00000000")
        self.assertEqual((kept, writes), ("0x00000000", []))

    def test_no_devmem_or_garbage_keeps_nothing(self) -> None:
        """A build without devmem, or output that is not a hex value, keeps and clears nothing."""
        for read in ("exit 1", "echo nonsense", "echo 0x", "echo '0x1; reboot'"):
            with self.subTest(read=read):
                kept, writes, _ = record(read)
                self.assertEqual((kept, writes), (None, []))

    def test_a_failed_clear_is_logged(self) -> None:
        """When the write back fails, the log says the next boot reads this one's status too."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            init.stub("devmem", "[ $# -eq 3 ] && exit 1; echo 0x00000002")
            init.run("record_reset_cause")
            self.assertIn("[soundtap] WARNING: reset status not cleared; the next boot reads this one's too",
                          init.log.read_text().splitlines())

    def test_runs_once_early_in_the_boot(self) -> None:
        """Init's main reads it once, after the logging starts and before the boot watchdog is armed.

        Read as text: main boots the host when run, and "once" is an absence.
        """
        body = re.search(r"^main\(\) \{\n(.*?)^\}\n", INIT.read_text(), re.DOTALL | re.MULTILINE).group(1)
        steps = [line.strip() for line in body.splitlines()]
        self.assertEqual(steps.count("record_reset_cause"), 1)
        self.assertLess(steps.index("start_logging"), steps.index("record_reset_cause"))
        self.assertLess(steps.index("record_reset_cause"), steps.index("unconfirmed_boot_guard"))


if __name__ == "__main__":
    unittest.main()
