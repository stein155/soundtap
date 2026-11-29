# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Hardware checklist names the operations a tester must use."""
import unittest
from pathlib import Path


class HardwareInstructionsTest(unittest.TestCase):
    """Hardware checklist wording."""

    def test_checklist_names_endpoints_and_conditions(self) -> None:
        """The checklist keeps the endpoints and conditions a tester needs."""
        text = (Path(__file__).resolve().parents[3] / "docs/hardware/hardware-test.md").read_text()
        for item in ("POST /api/firmware", "GET /api/debug", "GET /api/spotify/me/tracks",
                     "<speaker>:5353", "AirPlay 2 sender", "regulatory.db",
                     "router advertisements", "/opt/soundtap/"):
            with self.subTest(item=item):
                self.assertIn(item, text)
        self.assertNotIn("six small speaker scripts", text)
        self.assertNotIn("read endpoint unproven", text)
