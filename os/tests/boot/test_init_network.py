# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""network.sh's host name: set_hostname.

The room name soundtapd keeps wins; without it the name comes from the identity MAC, and a
name the kernel refuses falls back to the model. The room name's file sits on /mnt/nv, which a
test host does not have, so these hold the fallbacks.
"""
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript


@unittest.skipIf(Path("/mnt/nv/soundtap/hostname").exists(), "this host keeps a room name")
class Hostname(unittest.TestCase):
    """set_hostname."""

    def names(self, mac: str, refuse: str = "") -> list[str]:
        """Run set_hostname with identity_mac=mac, the hostname stub refusing the names in refuse."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            init.stub("hostname", f'case " {refuse} " in *" $1 "*) exit 1 ;; esac')
            init.run(f"MODEL=st10 identity_mac={mac}\nset_hostname")
            return init.calls()

    def test_the_mac_names_the_speaker(self) -> None:
        """Without a room name the host is soundtap- and the MAC's last six digits."""
        self.assertEqual(self.names("0017EB123456"), ["hostname soundtap-123456"])

    def test_a_refused_name_falls_back_to_the_model(self) -> None:
        """A name the kernel refuses falls back to soundtap-<model>."""
        self.assertEqual(self.names("0017EB123456", refuse="soundtap-123456"),
                         ["hostname soundtap-123456", "hostname soundtap-st10"])

    def test_no_identity_names_the_model(self) -> None:
        """Without an identity MAC the model names the speaker."""
        self.assertEqual(self.names(""), ["hostname soundtap-st10"])


if __name__ == "__main__":
    unittest.main()
