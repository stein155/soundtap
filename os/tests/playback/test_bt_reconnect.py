# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Selecting Bluetooth makes bt-ctl.sh call the trusted phones, newest first, bounded."""
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
CTL = ROOT / "os/overlay/opt/soundtap/bt-ctl.sh"
MAC = "AA:BB:CC:DD:EE:%02X"


def reconnect(  # noqa: PLR0913 # one knob per case below
    devices: list[tuple[int, int, bool]],
    *,
    connects_after: int | None = None,
    verb: str = "reconnect",
    connected: str = "",
    outputs: tuple[int, ...] = (),
    output_connected: bool = False,
) -> list[str]:
    """Run `bt-ctl.sh reconnect`. devices: [(n, mtime, trusted)]. Return the addresses connected to.

    The stub bluetoothctl reports a connected device once `connects_after` connect calls were made.
    outputs are the devices soundtapd plays to (ADR 0154), listed in lower case as a check that
    the match ignores case; with output_connected the first of them is connected throughout.
    """
    with tempfile.TemporaryDirectory() as d:
        root = Path(d)
        for n, mtime, trusted in devices:
            info = root / "state" / "00:11:22:33:44:55" / (MAC % n) / "info"
            info.parent.mkdir(parents=True)
            info.write_text("[General]\n" + ("Trusted=true\n" if trusted else "Trusted=false\n"))
            os.utime(info, (mtime, mtime))
        (root / "bt-outputs").write_text("".join((MAC % n).lower() + "\n" for n in outputs))
        conn_output = f"Device {MAC % outputs[0]} speaker" if output_connected else ""
        bin_dir = root / "bin"
        bin_dir.mkdir()
        calls = root / "calls"
        stub = f"""#!/bin/sh
case "$*" in
connect*) echo "$2" >>{calls} ;;
remove*) echo "rm-$2" >>{calls} ;;
disconnect*) echo "dc-$2" >>{calls} ;;
"info "*) [ "$2" = "{connected}" ] && echo "	Connected: yes" ;;
"devices Connected")
	[ -z "{conn_output}" ] || echo "{conn_output}"
	n=$(wc -l <{calls} 2>/dev/null || echo 0)
	[ -n "{connects_after}" ] && [ "$n" -ge "{connects_after}" ] && echo "Device AA:BB:CC:DD:EE:99 phone" ;;
esac
"""
        (bin_dir / "bluetoothctl").write_text(stub)
        (bin_dir / "bluetoothctl").chmod(0o755)
        env = {**os.environ, "PATH": f"{bin_dir}:{os.environ['PATH']}", "BT_STATE": str(root / "state"), "BT_OUTPUTS": str(root / "bt-outputs")}
        rc = subprocess.run(["sh", str(CTL), verb], check=False, env=env, capture_output=True, timeout=30).returncode
        got = calls.read_text().split() if calls.exists() else []
        # 3 only when phones were called and none came; everything else succeeds.
        came = connects_after is not None and len(got) >= connects_after
        want = 3 if verb == "reconnect" and got and not came else 0
        if verb == "disconnect":
            want = 0
        if rc != want:
            msg = f"exit {rc}, want {want}"
            raise AssertionError(msg)
        return got


class Reconnect(unittest.TestCase):
    """bt-ctl.sh reconnect calls the trusted phones."""

    def test_newest_trusted_first_and_untrusted_skipped(self) -> None:
        """Trusted phones are called newest first and untrusted ones are skipped."""
        got = reconnect([(1, 100, True), (2, 300, True), (3, 200, False), (4, 200, True)])
        self.assertEqual(got, [MAC % 2, MAC % 4, MAC % 1])

    def test_stops_once_a_phone_is_connected(self) -> None:
        """No further phone is called once one has connected."""
        self.assertEqual(reconnect([(1, 100, True), (2, 300, True), (3, 200, True)], connects_after=1), [MAC % 2])

    def test_gives_up_after_five(self) -> None:
        """At most five phones are called."""
        self.assertEqual(len(reconnect([(n, n, True) for n in range(1, 9)])), 5)

    def test_skips_bluetooth_speakers_played_to(self) -> None:
        """A Bluetooth speaker the speaker plays to is no phone: never called."""
        got = reconnect([(1, 100, True), (2, 300, True), (4, 200, True)], outputs=(2,))
        self.assertEqual(got, [MAC % 4, MAC % 1])

    def test_a_connected_speaker_is_not_a_connected_phone(self) -> None:
        """A Bluetooth speaker that plays along does not count as a phone that came."""
        got = reconnect([(1, 100, True), (2, 300, True)], outputs=(2,), output_connected=True)
        self.assertEqual(got, [MAC % 1])

    def test_nothing_paired_does_nothing(self) -> None:
        """With no paired phones nothing is called."""
        self.assertEqual(reconnect([]), [])


class Trim(unittest.TestCase):
    """bt-ctl.sh trim keeps the paired list bounded."""

    def test_forgets_the_oldest_beyond_eight(self) -> None:
        """Beyond eight paired devices the oldest are removed."""
        got = reconnect([(n, n, True) for n in range(1, 11)], verb="trim")
        self.assertEqual(got, ["rm-" + MAC % 2, "rm-" + MAC % 1])

    def test_keeps_a_connected_device(self) -> None:
        """A connected device is never removed, even when it is the oldest."""
        got = reconnect([(n, n, True) for n in range(1, 11)], verb="trim", connected=MAC % 1)
        self.assertEqual(got, ["rm-" + MAC % 2])

    def test_speakers_played_to_neither_counted_nor_removed(self) -> None:
        """A Bluetooth speaker played to is soundtapd's to forget: kept, and not one of the eight."""
        got = reconnect([(n, n, True) for n in range(1, 11)], verb="trim", outputs=(1, 10))
        self.assertEqual(got, [])

    def test_eight_or_fewer_untouched(self) -> None:
        """Eight or fewer paired devices are left alone."""
        self.assertEqual(reconnect([(n, n, True) for n in range(1, 9)], verb="trim"), [])


class Disconnect(unittest.TestCase):
    """bt-ctl.sh disconnect drops the idle phone a minute after Bluetooth was left."""

    def test_leaves_a_speaker_played_to(self) -> None:
        """A Bluetooth speaker that plays along keeps playing: only the phone is dropped."""
        got = reconnect([(1, 100, True), (2, 300, True)], connects_after=0, verb="disconnect", outputs=(2,), output_connected=True)
        self.assertEqual(got, ["dc-AA:BB:CC:DD:EE:99"])


class LeavesNamesOut(unittest.TestCase):
    """bluetoothctl names a device after its owner ("iPhone van Jan"): that stays out of the log.

    The log is the support bundle's, which owners paste into public issues.
    """

    def run_ctl(self, verb: str, devices: int = 0, *, connected: bool = False) -> str:
        """Run `bt-ctl.sh verb` against a bluetoothctl that says names; return the log it wrote.

        With connected, a phone is connected throughout.
        """
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for n in range(1, devices + 1):
                info = root / "state" / "00:11:22:33:44:55" / (MAC % n) / "info"
                info.parent.mkdir(parents=True)
                info.write_text("[General]\nTrusted=true\n")
                os.utime(info, (n, n))
            bin_dir = root / "bin"
            bin_dir.mkdir()
            ran = root / "ran"
            # As BlueZ 5's bluetoothctl answers, colours included: remove names the device it
            # drops, connect and disconnect may report a new name, and the piped player menu
            # prompts with the connected phone's name.
            stub = f"""#!/bin/sh
touch {ran}
esc=$(printf '\\033')
case "$*" in
remove*) echo "[${{esc}}[0;91mDEL${{esc}}[0m] Device $2 iPhone van Jan"; echo "Device has been removed" ;;
connect*) echo "Attempting to connect to $2"; echo "[${{esc}}[0;93mCHG${{esc}}[0m] Device $2 Name: iPhone van Jan" ;;
disconnect*) echo "[${{esc}}[0;93mCHG${{esc}}[0m] Device $2 Alias: iPhone van Jan"; echo "Disconnection successful" ;;
"devices Connected") {"echo 'Device AA:BB:CC:DD:EE:42 iPhone van Jan'" if connected else ":"} ;;
"") while read -r line; do echo "[iPhone van Jan]> $line"; done; echo "No default player available" ;;
esac
"""
            (bin_dir / "bluetoothctl").write_text(stub)
            (bin_dir / "bluetoothctl").chmod(0o755)
            log = root / "log"
            env = {
                **os.environ,
                "PATH": f"{bin_dir}:{os.environ['PATH']}",
                "BT_STATE": str(root / "state"),
                "BT_OUTPUTS": str(root / "bt-outputs"),
                "BT_LOG": str(log),
            }
            subprocess.run(["sh", str(CTL), verb], check=False, env=env, capture_output=True, timeout=30)
            self.assertTrue(ran.exists(), "bluetoothctl was not run")
            return log.read_text() if log.exists() else ""

    def test_a_player_key_logs_no_name(self) -> None:
        """A track key pressed while a phone plays leaves bluetoothctl's prompt out of the log."""
        for verb in ("next", "prev", "play", "pause"):
            with self.subTest(verb=verb):
                self.assertNotIn("Jan", self.run_ctl(verb))

    def test_trim_logs_the_address_and_no_name(self) -> None:
        """A device the full list forgets is logged by its address, not by its name."""
        log = self.run_ctl("trim", devices=9)
        self.assertNotIn("Jan", log)
        self.assertIn(f"forgetting {MAC % 1}", log)

    def test_reconnect_logs_the_address_and_no_name(self) -> None:
        """Calling a phone logs its address and what bluetoothctl said, without the phone's name."""
        log = self.run_ctl("reconnect", devices=1)
        self.assertNotIn("Jan", log)
        self.assertIn(f"Device {MAC % 1} Name:", log)

    def test_disconnect_logs_no_name(self) -> None:
        """Dropping the idle phone logs no name either."""
        log = self.run_ctl("disconnect", connected=True)
        self.assertNotIn("Jan", log)
        self.assertIn("Disconnection successful", log)


if __name__ == "__main__":
    unittest.main()
