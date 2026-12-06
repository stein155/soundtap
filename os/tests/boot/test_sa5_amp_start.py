# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The SA-5's amplifier controller is started as stock's shelby_sound starts it, and only on the SA-5.

Stock on variant burns: ampstby (gpio2_11) low, 200 ms, stm32reset (gpio2_6) low, 200 ms,
stm32reset high. The lines here are files of a fake sysfs; the sleep stub copies what they
hold at each wait, so the order shows.
"""
import re
import tempfile
import unittest
from pathlib import Path

from boot.init_script import INIT, InitScript

ROOT = Path(__file__).resolve().parents[3]
BASE = 576  # gpio2's chip base on a 6.12 kernel; the script takes it as an argument
AMP, RESET = BASE + 11, BASE + 6


class SA5AmpStart(unittest.TestCase):
    """sa5_amp_start and the one place that calls it."""

    def setUp(self) -> None:
        """Make an init root whose sleep records the two lines' directions."""
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.init = InitScript(self.dir.name)
        self.gpio = self.init.sys / "class/gpio"
        for line in (AMP, RESET):
            (self.gpio / f"gpio{line}").mkdir(parents=True)
        self.seen = Path(self.dir.name) / "seen"
        self.init.stub("sleep", f'echo "$(cat {self.gpio}/gpio{AMP}/direction 2>/dev/null)/$(cat {self.gpio}/gpio{RESET}/direction 2>/dev/null)" >>{self.seen}')

    def test_the_sequence_is_stocks(self) -> None:
        """Ampstby goes low, then the reset line low, then high, 200 ms apart; soundtapd gets ampstby as its power line."""
        r = self.init.run(f'sa5_amp_start {BASE}\necho "power=[$AMP_POWER_GPIO]"\nenv | grep -c "^AMP_POWER_GPIO="')
        self.assertEqual([c for c in self.init.calls() if c.startswith("sleep")], ["sleep 0.2", "sleep 0.2"])
        self.assertEqual(self.seen.read_text().split(), ["low/", "low/low"])
        self.assertEqual((self.gpio / f"gpio{AMP}/direction").read_text().strip(), "low")
        self.assertEqual((self.gpio / f"gpio{RESET}/direction").read_text().strip(), "high")
        self.assertEqual((self.gpio / "export").read_text().strip(), str(RESET))  # the last of the two it asked for
        self.assertIn(f"power=[{self.gpio}/gpio{AMP}/value]\n1\n", r.stdout)
        self.assertIn(f"amplifier in standby (gpio{AMP}=0 gpio{RESET}=1)", self.init.log.read_text())

    def test_a_line_that_cannot_be_driven_is_an_error_and_names_no_power_line(self) -> None:
        """Without the reset line nothing is handed to soundtapd, and the log says so."""
        (self.gpio / f"gpio{RESET}").rmdir()
        r = self.init.run(f'sa5_amp_start {BASE} 2>/dev/null\necho "power=[${{AMP_POWER_GPIO:-}}]"')
        self.assertIn("power=[]", r.stdout)
        self.assertIn("ERROR: SA-5 amplifier controller not reset", self.init.log.read_text())

    def test_only_the_sa5_runs_it(self) -> None:
        """The script calls it once, behind the variant burns: no other board's lines are touched."""
        calls = [line.strip() for line in INIT.read_text().splitlines() if "sa5_amp_start " in line and not line.lstrip().startswith("#")]
        self.assertEqual(calls, ['[ "${CMD_VARIANT:-${PROC_VARIANT:-}}" != burns ] || sa5_amp_start "${gpio2_base}"'])
        for name in ("CMD_VARIANT", "PROC_VARIANT"):
            for variant in ("", "rhino", "spotty", "binky", "ginger", "burns2", "Burns", "burns x", "burns"):
                r = self.init.run(f"sa5_amp_start() {{ echo ran; }}\ngpio2_base={BASE}\nunset CMD_VARIANT PROC_VARIANT\n{name}='{variant}'\n{calls[0]}\necho end")
                self.assertEqual(r.stdout.split(), ["ran", "end"] if variant == "burns" else ["end"], (name, variant))

    def test_the_tree_leaves_the_reset_line_to_init(self) -> None:
        """A hog on stm32reset would keep init from the line; the pad stays muxed as a GPIO."""
        tree = (ROOT / "os/board/common/dts/ti/omap/am335x-soundtap-sa5.dts").read_text()
        self.assertNotIn("gpio-hog", tree)
        self.assertRegex(tree, re.compile(r"AM335X_PIN_LCD_DATA0, PIN_OUTPUT, MUX_MODE7\) /\* gpio2_6 stm32reset"))


if __name__ == "__main__":
    unittest.main()
