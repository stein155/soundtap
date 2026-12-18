# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""BlueZ 5.79 is patched so a phone can register for the speaker's volume.

BlueZ 5.79's target_init() marks AVRCP_EVENT_VOLUME_CHANGED supported only when
avrcp_volume_supported() is false (bluez issue 1007, fixed in 5.80). A phone that supports
absolute volume then has its RegisterNotification(VOLUME_CHANGED) rejected and falls back to
its own software volume: the phone's slider and the speaker's volume become two stacked
levels that never follow each other. The fix is one line, taken from upstream until
Buildroot carries a BlueZ with it.

A phone that connects AVRCP before the audio stream has the same registration rejected:
with no transport yet, the device's volume is still -1 and the interim answer fails. The
phone's own volume keys still reach the speaker, but the speaker's level never reaches the
phone's slider. Upstream 121e5ca79b (after 5.83) starts that volume at the maximum; the image
carries it backported to 5.79.
"""
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCHES = ROOT / "os/board/common/patches/bluez5_utils"

# target_init() as it reads in 5.79, around the lines the patches change.
SOURCE_5_79 = """\
\tif (target->version < 0x0104)
\t\treturn;

\tif (!avrcp_volume_supported(target))
\t\tsession->supported_events |=
\t\t\t\t(1 << AVRCP_EVENT_VOLUME_CHANGED);

\tsession->supported_events |=
\t\t\t\t(1 << AVRCP_EVENT_ADDRESSED_PLAYER_CHANGED) |
"""


# The same lines once the first patch is in, as the second one finds them.
SOURCE_5_79_FIXED_EVENT = SOURCE_5_79.replace("(!avrcp_volume_supported", "(avrcp_volume_supported")


def git_apply(patch: str, src: str) -> tuple[subprocess.CompletedProcess[str], str]:
    """Apply `patch` to an avrcp.c holding `src`; return git apply's result and the file after it."""
    with tempfile.TemporaryDirectory() as d:
        f = Path(d) / "profiles/audio/avrcp.c"
        f.parent.mkdir(parents=True)
        f.write_text(src)
        # git apply, which finds the hunk at an offset in this short file as patch does.
        r = subprocess.run(["git", "apply", "-"], input=patch, cwd=d, check=False, capture_output=True, text=True, timeout=30)
        return r, f.read_text()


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
        r, out = git_apply(self.patch_file().read_text(), SOURCE_5_79)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("\tif (avrcp_volume_supported(target))", out)
        self.assertNotIn("(!avrcp_volume_supported(target))", out)


class BluezVolumeBeforeTransportPatch(unittest.TestCase):
    """The phone may register for the speaker's volume before the stream exists."""

    PATCH = PATCHES / "0002-transport-fix-set-volume-failure-with-invalid-device-volume.patch"

    def test_it_sorts_after_the_event_fix_it_builds_on(self) -> None:
        """Buildroot applies the patches in name order; this one's context is the first one's result."""
        names = sorted(p.name for p in PATCHES.glob("*.patch"))
        self.assertLess(names.index(BluezAbsoluteVolumePatch().patch_file().name), names.index(self.PATCH.name))

    def test_it_starts_an_unset_device_volume_at_the_maximum(self) -> None:
        """Applied after the first patch, an unset volume becomes 127 where the event is marked supported."""
        r, out = git_apply(self.PATCH.read_text(), SOURCE_5_79_FIXED_EVENT)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn(
            "\tif (avrcp_volume_supported(target)) {\n"
            "\t\tsession->supported_events |=\n"
            "\t\t\t\t(1 << AVRCP_EVENT_VOLUME_CHANGED);\n",
            out,
        )
        # 5.79's names: upstream's media_transport_get/set_a2dp_volume do not exist there.
        self.assertIn(
            "\t\tif (media_transport_get_device_volume(session->dev) < 0)\n"
            "\t\t\tmedia_transport_update_device_volume(session->dev, 127);\n\t}\n",
            out,
        )

    def test_it_does_not_apply_without_the_event_fix(self) -> None:
        """On 5.79 as released the context does not match: the two patches go together."""
        r, _ = git_apply(self.PATCH.read_text(), SOURCE_5_79)
        self.assertNotEqual(r.returncode, 0)


if __name__ == "__main__":
    unittest.main()
