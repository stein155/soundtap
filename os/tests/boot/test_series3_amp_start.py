# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The amplifier of a SoundTouch 20 or 30 Series III gets its standby line driven, and only there.

Stock's APServer drives ampstby (gpio2_11) on the sm2 spotty and mojo, not on the rhino. The
line here is a file of a fake sysfs.
"""
import tempfile
import unittest

from boot.init_script import LIB, InitScript, init_text

BASE = 576  # gpio2's chip base on a 6.12 kernel; the script takes it as an argument
AMP = BASE + 11


class Series3AmpStart(unittest.TestCase):
    """series3_amp_start and the one place that calls it."""

    def setUp(self) -> None:
        """Make an init root with the exported line."""
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.init = InitScript(self.dir.name)
        self.gpio = self.init.sys / "class/gpio"
        self.line = self.gpio / f"gpio{AMP}"
        self.line.mkdir(parents=True)

    def test_standby_first_and_the_line_is_soundtapds(self) -> None:
        """The line is an output, low, and soundtapd gets it as its power line."""
        r = self.init.run(f'series3_amp_start {BASE}\necho "power=[$AMP_POWER_GPIO]"\nenv | grep -c "^AMP_POWER_GPIO="')
        self.assertEqual((self.gpio / "export").read_text().strip(), str(AMP))
        self.assertEqual((self.line / "direction").read_text().strip(), "low")
        self.assertIn(f"power=[{self.line}/value]\n1\n", r.stdout)
        self.assertIn(f"Series III amplifier in standby (gpio{AMP}=0)", self.init.log.read_text())

    def test_a_line_that_cannot_be_driven_is_an_error_and_names_no_power_line(self) -> None:
        """Without the line nothing is handed to soundtapd, the log says so and the boot goes on."""
        self.line.rmdir()
        r = self.init.run(f'series3_amp_start {BASE} 2>/dev/null\necho "power=[${{AMP_POWER_GPIO:-}}]"')
        self.assertIn("power=[]", r.stdout)
        self.assertIn(f"ERROR: Series III amplifier standby line gpio{AMP} cannot be driven", self.init.log.read_text())

    def test_only_the_series_iii_runs_it(self) -> None:
        """select_audio_output calls it once on the exact variants spotty3 and mojo3, and on no other."""
        # select_audio_output finds gpio2 under the real /sys and makes its pipes under the real /run.
        self.assertEqual(init_text().count('series3_amp_start "'), 1)
        audio = (LIB / "audio.sh").read_text()
        for real, fake in (("/sys/class/gpio/gpiochip", self.gpio / "gpiochip"), ("/run/soundtap", self.init.run_dir)):
            self.assertIn(real, audio, f"audio.sh no longer names {real}")
            audio = audio.replace(real, str(fake))
        chip = self.init.sys / f"devices/481ac000.gpio/gpiochip{BASE}"
        chip.mkdir(parents=True)
        (self.gpio / f"gpiochip{BASE}").symlink_to(chip)
        for name in ("CMD_VARIANT", "PROC_VARIANT"):
            for variant in ("", "rhino", "spotty", "mojo", "burns", "lisa2", "spotty33", "Mojo3", "mojo3 x", "spotty3", "mojo3"):
                r = self.init.run(f'{audio}\nseries3_amp_start() {{ echo ran "$@"; }}\n'
                                  "sa5_amp_start() { :; }\nbus_writers() { :; }\n"
                                  f"MODEL=st10 NOCODEC=0\nunset CMD_VARIANT PROC_VARIANT\n{name}='{variant}'\n"
                                  "set_audio_defaults\nselect_audio_output")
                ran = [line for line in r.stdout.splitlines() if line.startswith("ran")]
                self.assertEqual(ran, [f"ran {BASE}"] if variant in ("spotty3", "mojo3") else [], (name, variant))


if __name__ == "__main__":
    unittest.main()
