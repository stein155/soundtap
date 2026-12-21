# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Unconfirmed-boot recovery follows the bootloader's count, not the module name."""
import re
import tempfile
import unittest

from boot.init_script import INIT, InitScript

BOOTSELECT = (INIT.parents[4] / "app/internal/flash/bootselect.go").read_text()
LIMIT = int(re.search(r"const BootLimit = (\d+)", BOOTSELECT).group(1))


def scratch2(count: int) -> str:
    """Return SCRATCH2 holding U-Boot's count as Linux reads it: big-endian, so byte-swapped."""
    return f"0x{count:02X}0001B0"


def run(scratch2: str, cmdline: str = "soundtap.nandroot=1", model: str = "") -> str:
    """Run unconfirmed_boot_guard; return "CRASH_REBOOT/WATCHDOG_SECONDS/WATCHDOG_NETWORK reboot-mode"."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        (init.proc / "cmdline").write_text(cmdline + "\n")
        mode = init.sys / "kernel/reboot/mode"
        mode.parent.mkdir(parents=True)
        mode.write_text("cold\n")
        init.stub("devmem", f"echo {scratch2}")
        out = init.run(f"NANDROOT=1 WATCHDOG_SECONDS= WATCHDOG_NETWORK=1 CRASH_REBOOT= MODEL={model}\n"
                       "unconfirmed_boot_guard >/dev/null\n"
                       'echo "$CRASH_REBOOT/$WATCHDOG_SECONDS/$WATCHDOG_NETWORK"').stdout.strip()
        return f"{out} {mode.read_text().strip()}"


def crash_loop(scratch2: str) -> list[str]:
    """Run a soundtapd that dies at once, over and over, before it ever confirms the boot; return its starts and reboots."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        init.stub("devmem", f"echo {scratch2}")
        init.stub("soundtapd", "exit 1")
        init.stub("reboot", "kill $PPID")  # ends the subshell the loop runs in
        init.stub("sync")
        # The health watcher's first minute outlasts a soundtapd that dies at once. Without it,
        # a busy host let five missed /api/info checks kill a start before it was recorded.
        calls = init.calls_file
        init.stub("sleep", f'[ "$1" = 60 ] || exit 0\n'
                           f'until [ "$(grep -c "^soundtapd " "{calls}")" -ge "$(grep -c "^sleep 60$" "{calls}")" ]; do\n'
                           "\tcommand -p sleep 0.01\ndone")
        init.stub("wget", "exit 1")
        init.run(f"NANDROOT=1 WATCHDOG_SECONDS= WATCHDOG_NETWORK=1 CRASH_REBOOT=\n"
                 f"BOOT_TRACE={d}/trace SOUNDTAPD_BIN={init.bin}/soundtapd SOUNDTAPD_OVERRIDE={d}/none\n"
                 f"WATCHDOG_DISARM={d}/booted\n"
                 "unconfirmed_boot_guard >/dev/null\n"
                 "(soundtapd_loop >/dev/null)", check=False)
        return [c for c in init.calls() if c.startswith(("soundtapd", "reboot"))]


class UnconfirmedBootGuard(unittest.TestCase):
    """unconfirmed_boot_guard and the crash-loop reboot it arms."""

    def test_the_module_does_not_change_the_verdict(self) -> None:
        """The module type or model a board boots as does not decide whether recovery is armed.

        Every board under our U-Boot counts boots the same way.
        """
        for count in ("0x010001B0", "0x00000000"):
            verdicts = {run(count, f"soundtap.nandroot=1 variant={variant} module_type={module}", model)
                        for variant, module, model in (("rhino", "sm2", "st10"), ("spotty", "scm", "st20"),
                                                       ("binky", "sm2", "wla"), ("ginger", "sm2", "st300"))}
            self.assertEqual(len(verdicts), 1, verdicts)

    def test_counting_bootloader_arms_recovery(self) -> None:
        """A counting bootloader arms recovery.

        The reboot mode is set_reboot_mode's alone (test_reboot_mode.py): the guard leaves the
        one the test seeds, cold, as it is.
        """
        self.assertEqual(run("0x010001B0"), "1/300/0 cold")

    def test_confirmed_or_non_counting_boot_stays_unarmed(self) -> None:
        """A confirmed or non-counting boot leaves recovery unarmed."""
        self.assertEqual(run("0x00000000"), "//1 cold")

    def test_both_slots_tried_stays_up(self) -> None:
        """Recovery stays armed through the fallback slot's last try, not past it.

        Counts 1 to bootlimit try the selected slot, bootlimit+1 to 2*bootlimit+1 the
        fallback (ADR 0010).
        """
        self.assertEqual(run(scratch2(2 * LIMIT + 1)), "1/300/0 cold")
        self.assertEqual(run(scratch2(2 * LIMIT + 2)), "//1 cold")

    def test_crash_loop_on_counting_bootloader_reboots(self) -> None:
        """A crash loop under a counting bootloader reboots after five starts.

        The ST20 path: daemon exits keep the hardware watchdog fed, so only this
        reboot lets U-Boot count the slot out.
        """
        self.assertEqual(crash_loop("0x010001B0"), ["soundtapd -home /mnt/nv/soundtap"] * 5 + ["reboot -f"])

    def test_keeps_the_count_for_health(self) -> None:
        """The count U-Boot booted by goes to /run/soundtap/uboot-boot-count, for /api/health.

        Also past the fallback slot's last try; a boot without a count writes no file.
        """
        for value, want in ((scratch2(1), "1"), (scratch2(2), "2"), (scratch2(2 * LIMIT + 2), str(2 * LIMIT + 2)),
                            ("0x00000000", None)):
            with self.subTest(scratch2=value), tempfile.TemporaryDirectory() as d:
                init = InitScript(d)
                init.stub("devmem", f"echo {value}")
                init.run("NANDROOT=1 unconfirmed_boot_guard >/dev/null")
                kept = init.run_dir / "uboot-boot-count"
                self.assertEqual(kept.read_text().strip() if kept.exists() else None, want)

    def test_boot_watchdog_lines_logged_once(self) -> None:
        """The guard and the mainline watchdog each log their arming once.

        The order init runs them in, on a NAND boot of the mainline kernel that U-Boot counts.
        """
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            (init.proc / "cmdline").write_text("soundtap.nandroot=1\n")
            init.stub("devmem", f"echo {scratch2(1)}")
            init.run(f"NANDROOT=1 WATCHDOG_DISARM={d}/booted NETWORK_READY={d}/net\n"
                     f": >{d}/booted\n"
                     "unconfirmed_boot_guard >/dev/null\n"
                     "start_boot_watchdog >/dev/null\n"
                     "wait")
            lines = init.log.read_text().splitlines()
            for line in ("[soundtap] nand boot: boot watchdog armed, U-Boot boot count 1",
                         "[soundtap] mainline watchdog: armed for 300s"):
                self.assertEqual(lines.count(line), 1, lines)
            self.assertFalse(any("mainline watchdog armed:" in line for line in lines), lines)


if __name__ == "__main__":
    unittest.main()
