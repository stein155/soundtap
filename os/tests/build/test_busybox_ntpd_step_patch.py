# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""BusyBox ntpd is patched so the one-shot sync at boot steps the clock, whatever the offset.

clock.sh runs `ntpd -n -q` once, then a long-running `ntpd -n`. BusyBox 1.37's one-shot exits
without touching the clock when the offset is under STEP_THRESHOLD (1 s); the daemon then slews
the offset away, which runs CLOCK_MONOTONIC off its rate for minutes. Snapserver schedules its
reads on that clock while the leader's audio follows the DAC crystal, so after a cold boot the
multiroom backlog drifted by the whole offset (about 300 ms) and the leader's delay jumped.
"""
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCHES = ROOT / "os/board/common/patches/busybox"

# update_local_clock() as it reads in 1.37.0, around the line the patch changes.
SOURCE_1_37 = """\

\t/* There are two main regimes: when the
\t * offset exceeds the step threshold and when it does not.
\t */
\tif (abs_offset > STEP_THRESHOLD) {
\t\t/* Step the time and clamp down the poll interval.
\t\t *
\t\t * In NSET state an initial frequency correction is
"""


class BusyboxNtpdStepPatch(unittest.TestCase):
    """The one-shot step fix ships with the image."""

    def patch_file(self) -> Path:
        """Return the one patch file, which must exist."""
        found = sorted(PATCHES.glob("*ntpd*step*.patch"))
        self.assertEqual(len(found), 1, "the ntpd one-shot step patch is missing from os/board/common/patches/busybox")
        return found[0]

    def test_the_patch_steps_on_a_one_shot_sync(self) -> None:
        """The patch changes the step condition only, adding the -q case."""
        text = self.patch_file().read_text()
        self.assertIn("networking/ntpd.c", text)
        self.assertEqual(re.findall(r"^-\t(if .*)$", text, re.MULTILINE), ["if (abs_offset > STEP_THRESHOLD) {"])
        self.assertEqual(
            re.findall(r"^\+\t(if .*)$", text, re.MULTILINE),
            ["if (abs_offset > STEP_THRESHOLD || (option_mask32 & OPT_q)) {"],
        )

    def test_the_patch_applies_to_the_1_37_source(self) -> None:
        """Applied to update_local_clock() as 1.37.0 has it, the step branch also takes -q."""
        patch = self.patch_file().read_text()
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "networking/ntpd.c"
            src.parent.mkdir(parents=True)
            src.write_text(SOURCE_1_37)
            r = subprocess.run(
                ["git", "apply", "-"],
                input=patch, cwd=d, check=False, capture_output=True, text=True, timeout=30,
            )
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertIn("\tif (abs_offset > STEP_THRESHOLD || (option_mask32 & OPT_q)) {\n", src.read_text())


if __name__ == "__main__":
    unittest.main()
