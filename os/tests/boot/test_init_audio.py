# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""audio-bus.sh's and audio.sh's steps where no codec answers: what stays muted and what is said.

The codec loaders and the PCM node sit at fixed paths (/usr/sbin, /dev/snd) a test host does
not have, which is the case these hold: no codec, so audio stays off and the amplifier muted.
"""
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript

HOST_HAS_AUDIO = Path("/dev/snd/pcmC0D0p").exists() or Path("/usr/sbin/aic3256-loader").exists()


class AudioBus(unittest.TestCase):
    """bus_writers."""

    def test_the_bus_goes_to_group_audio(self) -> None:
        """The source bus becomes group audio's, 0660, and nothing is logged."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            init.stub("chgrp")
            init.stub("chmod")
            init.run("bus_writers /run/soundtap/source.pcm")
            self.assertEqual(init.calls(), ["chgrp audio /run/soundtap/source.pcm",
                                            "chmod 0660 /run/soundtap/source.pcm"])
            self.assertFalse(init.log.exists())

    def test_a_bus_that_stays_root_s_is_an_error(self) -> None:
        """A bus the receivers cannot write is logged as an error, and the boot goes on."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            init.stub("chgrp", "exit 1")
            done = init.run('bus_writers /x; echo "rc=$?"')
            self.assertIn("ERROR: /x not writable for group audio; receivers stay silent", init.log.read_text())
            self.assertEqual(done.stdout.splitlines()[-1], "rc=0")


@unittest.skipIf(HOST_HAS_AUDIO, "this host has a codec loader or a PCM node")
class NoCodec(unittest.TestCase):
    """st20_codec and init_audio_hardware without a codec."""

    def run_init(self, code: str) -> tuple[str, str, str]:
        """Run code; return stdout, the log and the boot trace."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            trace = Path(d) / "trace"
            init.stub("date", "echo now")
            done = init.run(f'BOOT_TRACE="{trace}"\n{code}')
            return (done.stdout, init.log.read_text() if init.log.exists() else "",
                    trace.read_text() if trace.exists() else "")

    def test_an_st20_without_its_pcm_stays_muted(self) -> None:
        """The ST20 with no ALSA playback node disables audio and says so."""
        out, log, _ = self.run_init('st20_codec\necho "noinit=$AUDIO_NOINIT"')
        self.assertIn("noinit=1", out)
        self.assertIn("WARNING: ST20 ALSA playback device unavailable", log)

    def test_a_codec_that_does_not_load_keeps_the_amplifier_muted(self) -> None:
        """An ST10 whose codec cannot be loaded writes its mute line low and disables unmute."""
        with tempfile.TemporaryDirectory() as d:
            mute = Path(d) / "mute"
            mute.write_text("1")
            out, log, trace = self.run_init(f'MODEL=st10 NOCODEC=0 MUTE_GPIO="{mute}"\ninit_audio_hardware\n'
                                            'echo "noinit=$AUDIO_NOINIT"')
            self.assertEqual(mute.read_text(), "0")
        self.assertIn("noinit=1", out)
        self.assertIn("ERROR: mainline codec init unavailable; unmute disabled", log)
        self.assertIn("amp GPIOs: mainline muted", log)
        self.assertEqual(trace, "now codec and amplifier initialized\n")

    def test_without_a_mute_line_unmute_is_disabled(self) -> None:
        """Without a mute line no codec is loaded, so soundtapd never unmutes."""
        out, log, _ = self.run_init('MODEL=st10 NOCODEC=0\ninit_audio_hardware\necho "noinit=$AUDIO_NOINIT"')
        self.assertIn("noinit=1", out)
        self.assertIn("ERROR: mainline codec init unavailable", log)

    def test_the_st300_has_no_codec_and_its_lines_are_the_tree_s(self) -> None:
        """The ST300 loads no codec and leaves its amplifier lines to the device tree."""
        out, log, trace = self.run_init('MODEL=st300 NOCODEC=1\ninit_audio_hardware\necho "noinit=${AUDIO_NOINIT:-}"')
        self.assertIn("noinit=\n", out)
        self.assertIn("mainline st300: no AIC3256 codec", log)
        self.assertIn("amp GPIOs: st300 held by the device tree", log)
        self.assertEqual(trace, "now codec and amplifier initialized\n")


if __name__ == "__main__":
    unittest.main()
