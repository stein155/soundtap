# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""lan-allow.sh keeps the production filter's lan_nets equal to the speaker's own subnets."""

import subprocess
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript

ROOT = Path(__file__).resolve().parents[3]
SCRIPT = ROOT / "os/overlay/opt/soundtap/lan-allow.sh"
HOOK = ROOT / "os/overlay/usr/share/udhcpc/default.script.d/soundtap-log"


class LanAllow:
    """lan-allow.sh run against a recording nft stub in a temp directory."""

    def __init__(self, tmp: str, *, ruleset: bool = True) -> None:
        """Put the nft stub in tmp; `list set` answers whether the production ruleset is loaded, everything else is logged."""
        self.tmp = Path(tmp)
        self.calls = self.tmp / "nft.calls"
        nft = self.tmp / "nft"
        nft.write_text("#!/bin/sh\n"
                       f'[ "$1" = list ] && exit {0 if ruleset else 1}\n'
                       f'echo "$*" >>{self.calls}\n')
        nft.chmod(0o755)
        self.log = self.tmp / "soundtap.log"
        self.env = {"PATH": "/usr/bin:/bin", "SOUNDTAP_NFT": str(nft),
                    "SOUNDTAP_LAN_STATE": str(self.tmp / "state/lan-net"), "SOUNDTAP_LAN_LOG": str(self.log)}

    def __call__(self, *args: str) -> subprocess.CompletedProcess[str]:
        """Run lan-allow.sh with args."""
        return subprocess.run(["sh", str(SCRIPT), *args], check=False, env=self.env,
                              capture_output=True, text=True, timeout=10)

    def nft(self) -> list[str]:
        """Return the logged nft calls."""
        return self.calls.read_text().splitlines() if self.calls.exists() else []


class LanAllowTest(unittest.TestCase):
    """lan-allow.sh and the udhcpc hook that calls it."""

    def test_a_lease_adds_its_network_not_its_address(self) -> None:
        """A lease adds its network to lan_nets, not its address."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            self.assertEqual(lan("add", "wlan0", "192.168.178.57", "255.255.255.0").returncode, 0)
            lan("add", "wlan1", "192.168.42.1", "24")
            lan("add", "eth0", "10.1.2.3/16")
            self.assertEqual(lan.nft(), [
                "add element inet filter lan_nets { 192.168.178.0/24 }",
                "add element inet filter lan_nets { 192.168.42.0/24 }",
                "add element inet filter lan_nets { 10.1.0.0/16 }",
            ])

    def test_a_renewal_changes_nothing_and_a_new_subnet_replaces_the_old(self) -> None:
        """A renewal changes nothing and a lease on a new subnet replaces the old one."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            lan("add", "wlan0", "192.168.1.20", "255.255.255.0")
            lan("add", "wlan0", "192.168.1.20", "255.255.255.0")
            lan("add", "wlan0", "10.0.0.9", "255.0.0.0")
            self.assertEqual(lan.nft(), [
                "add element inet filter lan_nets { 192.168.1.0/24 }",
                "delete element inet filter lan_nets { 192.168.1.0/24 }",
                "add element inet filter lan_nets { 10.0.0.0/8 }",
            ])

    def test_two_interfaces_on_one_subnet_share_one_element(self) -> None:
        """Two interfaces on one subnet share one element, removed only with the last."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            lan("add", "wlan0", "192.168.1.20", "255.255.255.0")
            lan("add", "eth0", "192.168.1.21", "255.255.255.0")
            lan("del", "wlan0")
            self.assertEqual(lan.nft(), ["add element inet filter lan_nets { 192.168.1.0/24 }"])
            lan("del", "eth0")
            self.assertEqual(lan.nft()[-1], "delete element inet filter lan_nets { 192.168.1.0/24 }")

    def test_failed_add_is_retried_on_renewal(self) -> None:
        """A failed nft add must not make the next lease look installed."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            nft = Path(tmp) / "nft"
            failed = Path(tmp) / "failed"
            nft.write_text('#!/bin/sh\n[ "$1" = list ] && exit 0\n'
                           f'echo "$*" >>{lan.calls}\n'
                           f'[ -e {failed} ] && exit 0\ntouch {failed}\nexit 1\n')
            self.assertEqual(lan("add", "wlan0", "192.168.1.20", "24").returncode, 1)
            state = Path(tmp) / "state/lan-net.wlan0"
            self.assertFalse(state.exists() and state.read_text())
            self.assertEqual(lan("add", "wlan0", "192.168.1.20", "24").returncode, 0)
            self.assertEqual(state.read_text(), "192.168.1.0/24\n")
            self.assertEqual(len(lan.nft()), 2)

    def test_static_eth0_retries_failed_add(self) -> None:
        """The static address has no lease renewal to retry a failed add."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            init = InitScript(tmp)
            nft = Path(tmp) / "nft"
            failed = Path(tmp) / "failed"
            nft.write_text('#!/bin/sh\n[ "$1" = list ] && exit 0\n'
                           f'echo "$*" >>{lan.calls}\n'
                           f'[ -e {failed} ] && exit 0\ntouch {failed}\nexit 1\n')
            init.stub("ip", 'echo "2: eth0    inet 192.168.1.101/24 scope global eth0"')
            init.stub("sleep")
            (init.sys / "class/net/eth0").mkdir(parents=True)
            (init.opt / "lan-allow.sh").symlink_to(SCRIPT)
            env = " ".join(f"{key}='{value}'" for key, value in lan.env.items() if key != "PATH")
            init.run(f"export {env}\nst20_lan_allow 192.168.1.101/24")
            self.assertEqual(len(lan.nft()), 2)
            self.assertEqual((Path(tmp) / "state/lan-net.eth0").read_text(), "192.168.1.0/24\n")

    def test_static_eth0_stops_retrying_a_permanent_failure(self) -> None:
        """A permanent failure cannot fill the log for the whole uptime."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            init.stub("lan-allow.sh", "exit 1", where=init.opt)
            init.stub("ip", 'echo "2: eth0    inet 192.168.1.101/24 scope global eth0"')
            init.stub("sleep")
            (init.sys / "class/net/eth0").mkdir(parents=True)
            init.run("st20_lan_allow 192.168.1.101/24", check=False)
            self.assertEqual(sum(c.startswith("lan-allow.sh ") for c in init.calls()), 8)
            self.assertEqual(init.log.read_text().count("LAN filter failed after 8 attempts"), 1)

    def test_del_empties_the_state_file_init_made_shared(self) -> None:
        """Del empties the shared state file instead of removing it.

        init makes lan-net.<iface> root's and writable for soundtapd's DHCP in a sticky
        directory (ADR 0066): neither may remove the other's file, so del empties it, and an
        empty file is no subnet.
        """
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            state = Path(tmp) / "state"
            state.mkdir()
            for iface in ("wlan0", "eth0"):
                (state / f"lan-net.{iface}").write_text("")
            lan("add", "wlan0", "192.168.1.20", "255.255.255.0")
            lan("del", "wlan0")
            self.assertTrue((state / "lan-net.wlan0").is_file())
            self.assertEqual((state / "lan-net.wlan0").read_text(), "")
            lan("add", "eth0", "192.168.1.21", "255.255.255.0")
            self.assertEqual(lan.nft(), ["add element inet filter lan_nets { 192.168.1.0/24 }",
                                         "delete element inet filter lan_nets { 192.168.1.0/24 }",
                                         "add element inet filter lan_nets { 192.168.1.0/24 }"])

    def test_del_of_an_interface_without_address_is_quiet(self) -> None:
        """Del of an interface that never had an address succeeds and changes nothing."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            self.assertEqual(lan("del", "wlan1").returncode, 0)
            self.assertEqual(lan.nft(), [])

    def test_a_malformed_lease_is_refused_and_adds_nothing(self) -> None:
        """A malformed address or mask is refused and adds nothing."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            for addr, mask in (("", ""), ("192.168.1.300", "24"), ("1.2.3", "255.255.255.0"),
                               ("1.2.3.4", "33"), ("1.2.3.4", "x"), ("1.2.3.4;reboot", "24")):
                with self.subTest(addr=addr, mask=mask):
                    self.assertEqual(lan("add", "wlan0", addr, mask).returncode, 1)
            self.assertEqual(lan.nft(), [])

    def test_a_lease_wider_than_slash_8_is_refused(self) -> None:
        """A /0 to /7 lease is refused and logged, so no DHCP server can open the filter to the internet."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp)
            no_mask = ".".join(["0"] * 4)
            for args in (("1.2.3.4", "0"), ("1.2.3.4", no_mask), ("1.2.3.4", "7"), ("1.2.3.4/1",),
                         ("10.1.2.3", "254.0.0.0")):
                with self.subTest(args=args):
                    self.assertEqual(lan("add", "wlan0", *args).returncode, 1)
            self.assertEqual(lan.nft(), [])
            log = lan.log.read_text()
            self.assertIn("[firewall] refusing 1.2.3.4/0: wider than /8", log)
            self.assertIn("[firewall] refusing 10.1.2.3/7: wider than /8", log)
            self.assertEqual(lan("add", "wlan0", "10.1.2.3", "8").returncode, 0)
            self.assertEqual(lan.nft(), ["add element inet filter lan_nets { 10.0.0.0/8 }"])

    def test_without_the_production_ruleset_it_does_nothing(self) -> None:
        """Without the production ruleset loaded it changes nothing and keeps no state."""
        with tempfile.TemporaryDirectory() as tmp:
            lan = LanAllow(tmp, ruleset=False)
            self.assertEqual(lan("add", "wlan0", "192.168.1.20", "255.255.255.0").returncode, 0)
            self.assertEqual(lan.nft(), [])
            self.assertFalse((Path(tmp) / "state").exists())

    def test_the_udhcpc_hook_hands_the_lease_to_it(self) -> None:
        """The udhcpc hook hands bound and renew leases to it and a deconfig as del."""
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp, "out")
            stub = Path(tmp, "lan-allow")
            stub.write_text(f'#!/bin/sh\necho "$*" >>{out}\n')
            stub.chmod(0o755)
            env = {"PATH": "/usr/bin:/bin", "SOUNDTAP_LAN_ALLOW": str(stub), "interface": "wlan0",
                   "ip": "192.168.1.20", "subnet": "255.255.255.0"}
            for event in ("bound", "renew", "deconfig"):
                # bound and renew chmod resolv.conf; that may fail off the speaker, the hook goes on.
                subprocess.run(["sh", str(HOOK), event], check=False, env=env, capture_output=True, timeout=10)
            self.assertEqual(out.read_text().splitlines(), [
                "add wlan0 192.168.1.20 255.255.255.0",
                "add wlan0 192.168.1.20 255.255.255.0",
                "del wlan0",
            ])


if __name__ == "__main__":
    unittest.main()
