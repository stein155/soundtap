# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

from pathlib import Path
import unittest


class BluetoothWatcherDocumentationTest(unittest.TestCase):
    def test_supervisor_and_root_rationale(self):
        root = Path(__file__).resolve().parents[3]
        adr = (root / "docs/decisions/0066-production-hardening.md").read_text()
        for detail in (
            "bt.sh itself runs as root, started by init",
            "bluealsa-cli monitor",
            "dbus-monitor --system",
            "BecomeMonitor",
            "volume sync",
        ):
            self.assertIn(detail, adr)
