# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The hardening ADR says why the Bluetooth watchers run as root."""

import unittest
from pathlib import Path


class BluetoothWatcherDocumentationTest(unittest.TestCase):
    """ADR 0066 on the bt.sh supervisor."""

    def test_supervisor_and_root_rationale(self) -> None:
        """The ADR names the supervisor, both monitors and why they need root."""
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
