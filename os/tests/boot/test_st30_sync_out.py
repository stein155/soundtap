# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The ST30's sync-out clock is started with stock's values, and only on mojo and mojo3.

Stock's sync_out.ko on mojo_scm and mojo_sm2: DM timer 7 from the system clock, load -8, match NOT 5,
output toggling on overflow and on match. Here the kernel's PWM driver holds the timer and
init sets a period and a duty cycle through sysfs, which is a fake one in these tests.
"""
import tempfile
import unittest
from pathlib import Path

from boot.init_script import INIT, InitScript

ROOT = Path(__file__).resolve().parents[3]
TREES = ROOT / "os/board/common/dts/ti/omap"
SYSTEM_CLOCK = 24_000_000
PERIOD_NS, DUTY_NS = 333, 125


class ST30SyncOut(unittest.TestCase):
    """st30_sync_out, the one place that calls it, and the tree it needs."""

    def setUp(self) -> None:
        """Make an init root with two PWM chips: a lamp's and the sync-out's."""
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.init = InitScript(self.dir.name)
        self.lamp = self.chip("pwmchip0", "dmtimer-pwm")
        self.sync = self.chip("pwmchip2", "sync-out-pwm")

    def chip(self, name: str, node: str) -> Path:
        """Return a PWM chip with one exported channel, whose tree node is node."""
        chip = self.init.sys / "class/pwm" / name
        (chip / "device/of_node").mkdir(parents=True)
        (chip / "device/of_node/name").write_bytes(node.encode() + b"\0")
        (chip / "pwm0").mkdir()
        return chip

    def test_the_clock_is_stocks(self) -> None:
        """The sync-out chip gets 333 ns, 125 ns and enable; the lamp's chip is not touched."""
        self.init.run("st30_sync_out")
        self.assertEqual([(self.sync / "pwm0" / f).read_text().strip() for f in ("period", "duty_cycle", "enable")],
                         [str(PERIOD_NS), str(DUTY_NS), "1"])
        self.assertEqual((self.sync / "export").read_text().strip(), "0")
        self.assertEqual(sorted(p.name for p in self.lamp.iterdir()), ["device", "pwm0"])
        self.assertEqual(list((self.lamp / "pwm0").iterdir()), [])
        self.assertIn("ST30 sync-out clock on (pwmchip2: period 333 ns, duty 125 ns, enable 1)", self.init.log.read_text())

    def test_the_values_are_the_stock_trees(self) -> None:
        """At 24 MHz the period is stock's divider 8 and the duty cycle gives stock's match register."""
        ticks = lambda ns: round(SYSTEM_CLOCK * ns / 1_000_000_000)  # noqa: E731  the kernel driver's rounding
        self.assertEqual(ticks(PERIOD_NS), 8)
        load = -ticks(PERIOD_NS) & 0xFFFFFFFF
        self.assertEqual(load, 0xFFFFFFF8)  # sync_out.ko: set_load(-divider)
        self.assertEqual((load + ticks(DUTY_NS) - 1) & 0xFFFFFFFF, ~5 & 0xFFFFFFFF)  # set_match(NOT match)

    def test_a_missing_or_unwilling_chip_is_logged_and_the_boot_goes_on(self) -> None:
        """Without the chip, or with one that takes no period, init logs an error and returns."""
        (self.sync / "pwm0").rmdir()
        r = self.init.run("st30_sync_out 2>/dev/null\necho went-on")
        self.assertIn("went-on", r.stdout)
        self.assertIn("ERROR: ST30 sync-out clock not started: pwmchip2 refused", self.init.log.read_text())
        (self.sync / "device/of_node/name").write_bytes(b"other\0")
        r = self.init.run("st30_sync_out\necho went-on")
        self.assertIn("went-on", r.stdout)
        self.assertIn("ERROR: ST30 sync-out clock not started: no PWM chip of sync-out-pwm", self.init.log.read_text())

    def test_only_the_st30_runs_it(self) -> None:
        """The script calls it once, behind the exact variants mojo and mojo3, from the command line or from /proc."""
        calls = [line.strip() for line in INIT.read_text().splitlines() if "st30_sync_out ;;" in line]
        self.assertEqual(calls, ['case "${CMD_VARIANT:-${PROC_VARIANT:-}}" in mojo|mojo3) st30_sync_out ;; *) ;; esac'])
        for name in ("CMD_VARIANT", "PROC_VARIANT"):
            for variant in ("", "spotty", "spotty3", "taigan", "lisa", "rhino", "binky", "ginger", "burns", "mojo33", "Mojo3", "MOJO",
                            "mojo3 x", "mojo x", "xmojo", "mojo|mojo3", "mojo2", "mojo", "mojo3"):
                r = self.init.run(f"st30_sync_out() {{ echo ran; }}\nunset CMD_VARIANT PROC_VARIANT\n{name}='{variant}'\n{calls[0]}\necho end")
                self.assertEqual(r.stdout.split(), ["ran", "end"] if variant in ("mojo", "mojo3") else ["end"], (name, variant))

    def test_the_timer_is_in_the_two_trees_an_st30_boots_and_stands_still_there(self) -> None:
        """Timer 7 is in the ST20's and the Series III's tree, stopped: nothing consumes the PWM, so only init can start it."""
        for name in ("st10.dts", "st300.dts", "wla.dts", "nand.dtsi", "ramoops.dtsi"):
            text = (TREES / f"am335x-soundtap-{name}").read_text()
            for word in ("timer7", "sync-out", "sync_out", "XDMA_EVENT_INTR1", "0x9b4"):
                self.assertNotIn(word, text, name)
        for name, pad in (("st20.dts", "AM33XX_PADCONF(0x968, 0x00, MUX_MODE5) /* uart0_ctsn timer7 */"),
                          ("st20-iii.dts", "AM33XX_PADCONF(AM335X_PIN_XDMA_EVENT_INTR1, PIN_OUTPUT_PULLDOWN, MUX_MODE4) /* timer7 */")):
            tree = (TREES / f"am335x-soundtap-{name}").read_text()
            self.assertEqual(tree.count("ti,timers = <&timer7>;"), 1, name)
            self.assertIn("ti,clock-source = <0x00>;", tree)
            self.assertEqual([line.strip() for line in tree.splitlines() if "timer7 */" in line], [pad])
            self.assertEqual(tree.count("&sync_out_pwm"), 0, name)  # no pwms = <&sync_out_pwm ...>: no driver turns it on
            self.assertEqual(tree.count("&sync_out_pins"), 1, name)
        # The ST20's keypad strobe stays where it is, on the other pad, as a GPIO.
        st20 = (TREES / "am335x-soundtap-st20.dts").read_text()
        self.assertEqual([line.strip() for line in st20.splitlines() if "0x9b4" in line],
                         ["AM33XX_PADCONF(0x9b4, 0x08, MUX_MODE7) /* strobe  gpio0_20 */"])


if __name__ == "__main__":
    unittest.main()
