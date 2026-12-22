# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""st20.sh's wait for the BCO's USB link: st20_bco_link.

The BCO's eth0 may be late or lost to a musb probe that gave up; one rebind of the host
controller brings it back. Bounded: 20 s, one rebind, 15 s. sleep is a stub that can make eth0
appear after a given number of seconds.
"""
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript


def link(d: str, eth0_after: int | None, *, own: bool = False) -> tuple[str, str, list[str], Path]:
    """Run st20_bco_link in d, eth0 appearing after eth0_after seconds (None: never; 0: there already).

    Returns stdout (BCO_OWN), the log, the sleep and rebind calls, and the sysfs root.
    """
    init = InitScript(d)
    net = init.sys / "class/net"
    net.mkdir(parents=True)
    drivers = init.sys / "bus/platform/drivers/musb-hdrc"
    drivers.mkdir(parents=True)
    if own:
        (net / "bcolink0").mkdir()
    if eth0_after == 0:
        (net / "eth0").mkdir()
    appear = "" if eth0_after in (None, 0) else \
        f'[ "$(grep -c "^sleep" "{init.calls_file}")" -lt {eth0_after} ] || mkdir -p "{net}/eth0"'
    init.stub("sleep", appear)
    done = init.run('BCO_OWN=0\nst20_bco_link\necho "BCO_OWN=$BCO_OWN"')
    log = init.log.read_text() if init.log.exists() else ""
    return done.stdout.splitlines()[-1], log, init.calls(), drivers


class BcoLink(unittest.TestCase):
    """st20_bco_link."""

    def link(self, eth0_after: int | None, *, own: bool = False) -> tuple[str, str, list[str], Path]:
        """Run link in a temp root that is removed after the test."""
        return link(self.enterContext(tempfile.TemporaryDirectory()), eth0_after, own=own)

    def test_a_link_already_there_costs_nothing(self) -> None:
        """With eth0 there no wait and no rebind; stock's BCO app leaves BCO_OWN at 0."""
        own, log, calls, drivers = self.link(0)
        self.assertEqual((own, log, calls), ("BCO_OWN=0", "", []))
        self.assertFalse((drivers / "unbind").exists())

    def test_the_own_bco_app_is_recognised(self) -> None:
        """soundtap_bco's bcolink0 means the own BCO app: BCO_OWN=1, logged."""
        own, log, _, _ = self.link(0, own=True)
        self.assertEqual(own, "BCO_OWN=1")
        self.assertIn("st20: own BCO link, wlan0 and eth0 are the BCO's ports", log)

    def test_a_late_link_is_waited_for_without_a_rebind(self) -> None:
        """eth0 within 20 s ends the wait there, without a rebind."""
        _, log, calls, drivers = self.link(5)
        self.assertEqual(calls, ["sleep 1"] * 5)
        self.assertEqual(log, "")
        self.assertFalse((drivers / "unbind").exists())

    def test_a_missing_link_gets_one_rebind(self) -> None:
        """After 20 s without eth0 the host controller is rebound once, and eth0 that comes is taken."""
        _, log, calls, drivers = self.link(23)
        self.assertEqual(calls, ["sleep 1"] * 23)
        self.assertEqual(((drivers / "unbind").read_text(), (drivers / "bind").read_text()),
                         ("musb-hdrc.1\n", "musb-hdrc.1\n"))
        self.assertIn("st20: no BCO link after 20s, rebinding musb-hdrc.1", log)
        self.assertNotIn("ERROR", log)

    def test_a_link_that_never_comes_is_logged_after_35_s(self) -> None:
        """Without eth0 after the rebind and 15 s more, the boot goes on with an ERROR."""
        _, log, calls, _ = self.link(None)
        self.assertEqual(calls, ["sleep 1"] * 35)
        self.assertIn("ERROR: st20 BCO link still missing", log)


if __name__ == "__main__":
    unittest.main()
