# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""BlueZ 5.79 is patched so a phone can register for the speaker's volume.

BlueZ 5.79's target_init() marks AVRCP_EVENT_VOLUME_CHANGED supported only when
avrcp_volume_supported() is false (bluez issue 1007, fixed in 5.80). A phone that supports
absolute volume then has its RegisterNotification(VOLUME_CHANGED) rejected and falls back to
its own software volume: the phone's slider and the speaker's volume become two stacked
levels that never follow each other. The fix is one line, taken from upstream until
Buildroot carries a BlueZ with it.
"""
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCHES = ROOT / "os/board/common/patches/bluez5_utils"

# target_init() as it reads in 5.79, down to the line the patch changes.
SOURCE_5_79 = """\
\tif (target->version < 0x0104)
\t\treturn;

\tif (!avrcp_volume_supported(target))
\t\tsession->supported_events |=
\t\t\t\t(1 << AVRCP_EVENT_VOLUME_CHANGED);

"""


class BluezAbsoluteVolumePatch(unittest.TestCase):
    """The AVRCP volume event fix ships with the image."""

    def patch_file(self) -> Path:
        """Return the one patch file, which must exist."""
        found = sorted(PATCHES.glob("*avrcp*volume*.patch"))
        self.assertEqual(len(found), 1, "the AVRCP volume patch is missing from os/board/common/patches/bluez5_utils")
        return found[0]

    def test_the_patch_turns_the_inverted_check_around(self) -> None:
        """The patch removes the `!` before avrcp_volume_supported(target), and nothing else."""
        text = self.patch_file().read_text()
        self.assertEqual(re.findall(r"^-\t(.*)$", text, re.MULTILINE), ["if (!avrcp_volume_supported(target))"])
        self.assertEqual(re.findall(r"^\+\t(.*)$", text, re.MULTILINE), ["if (avrcp_volume_supported(target))"])
        self.assertIn("profiles/audio/avrcp.c", text)

    def test_the_patch_applies_to_the_5_79_source_and_marks_the_event(self) -> None:
        """Applied to target_init() as 5.79 has it, the volume event is marked supported when volume is."""
        patch = self.patch_file().read_text()
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "profiles/audio/avrcp.c"
            src.parent.mkdir(parents=True)
            src.write_text(SOURCE_5_79)
            # git apply, which finds the hunk at an offset in this short file as patch does.
            r = subprocess.run(
                ["git", "apply", "-"],
                input=patch, cwd=d, check=False, capture_output=True, text=True, timeout=30,
            )
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertIn("\tif (avrcp_volume_supported(target))\n", src.read_text())
            self.assertNotIn("(!avrcp_volume_supported(target))", src.read_text())


if __name__ == "__main__":
    unittest.main()
