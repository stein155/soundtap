# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The app's Core level covers the selected-source file bt.sh reads (ADR 0138).

soundtapd publishes the selected source in one file, and bt.sh routes a phone only while it
reads BLUETOOTH there. A Core from before level 2 ships a bt.sh that waits for the old
bt-selected marker instead, so an app that only writes the new file must not install on it:
Bluetooth would never play.
"""
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT = (ROOT / "os/overlay/opt/soundtap/bt.sh").read_text()
SWITCH = (ROOT / "app/cmd/soundtapd/source_switch.go").read_text()
LEVEL = int((ROOT / "app/internal/osapi/level").read_text().strip())

# The first Core level whose bt.sh reads the selected-source file.
SELECTED_SOURCE_LEVEL = 2


class SelectedSourceLevel(unittest.TestCase):
    """bt.sh, soundtapd and the Core level agree on the selected-source file."""

    def test_bt_sh_reads_the_file_soundtapd_writes(self) -> None:
        """bt.sh's default path is the one soundtapd's source switch writes."""
        written = re.search(r'const selectedSourceFile = "([^"]+)"', SWITCH)
        read = re.search(r"^SELECTED_SOURCE=\$\{SELECTED_SOURCE:-([^}]+)\}", BT, re.MULTILINE)
        self.assertIsNotNone(written)
        self.assertIsNotNone(read)
        self.assertEqual(read.group(1), written.group(1))

    def test_no_old_marker(self) -> None:
        """Neither side keeps the bt-selected marker."""
        self.assertNotIn("bt-selected", BT)
        self.assertNotIn("bt-selected", SWITCH)

    def test_the_app_needs_a_core_that_reads_it(self) -> None:
        """The level the app needs is at least the one whose bt.sh reads the file."""
        self.assertGreaterEqual(LEVEL, SELECTED_SOURCE_LEVEL)


if __name__ == "__main__":
    unittest.main()
