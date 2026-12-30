# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The pairing window lives in soundtapd (internal/bluez), not in BlueZ or bt.sh.

BlueZ must not run a window of its own, and bt.sh must not grow an agent again.
"""
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT = (ROOT / "os/overlay/opt/soundtap/bt.sh").read_text()
CONF = (ROOT / "os/overlay/etc/bluetooth/main.conf").read_text()


class PairingWindow(unittest.TestCase):
    """BlueZ and bt.sh leave the pairing window to soundtapd."""

    def test_bluez_timeouts_stay_off(self) -> None:
        """BlueZ's own discoverable and pairable timeouts stay off.

        BlueZ's own DiscoverableTimeout leaves the controller answering inquiries while
        it reports Discoverable: no; the agent closes the window with a real write.
        """
        self.assertIn("DiscoverableTimeout = 0", CONF)
        self.assertIn("PairableTimeout = 0", CONF)

    def test_repairing_asks_the_agent(self) -> None:
        """A phone that forgot the speaker can pair again, as the agent decides.

        BlueZ 5.79 defaults JustWorksRepairing to never: a just-works pairing from a device
        it still holds a key for is refused without asking the agent, so a phone that forgot
        the speaker could not pair until the speaker forgot it too.
        """
        self.assertIn("JustWorksRepairing = confirm", CONF)

    def test_bt_sh_runs_no_agent(self) -> None:
        """bt.sh starts no pairing agent and sets no discoverable, pairable or alias state."""
        code = "\n".join(line for line in BT.splitlines() if not line.lstrip().startswith("#"))
        for word in ("--agent", "default-agent", "Discoverable", "Pairable", "system-alias"):
            self.assertNotIn(word, code)


if __name__ == "__main__":
    unittest.main()
