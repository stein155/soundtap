# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh reports a streaming phone, selected or not, and keeps its metadata and volume for the selected source."""
import os
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT = (ROOT / "os/overlay/opt/soundtap/bt.sh").read_text()
# The transition block of the poll loop: from listing the PCMs to the streaming edge.
# How the loop reads the selected source soundtapd publishes.
SELECTED = re.search(r"^bt_selected\(\) \{\n.*?^\}\n", BT, re.DOTALL | re.MULTILINE)
BLOCK = re.search(r"^\t\tpcms=\$\(bluealsa-cli list-pcms.*?^\t\t\tstreaming=\$s\n.*?^\t\tfi\n", BT, re.DOTALL | re.MULTILINE)


def passes(
    states: list[bool | None], *, selected: bool = True, select_after: int | None = None, select_until: int | None = None,
) -> list[str]:
    """Run one poll pass per entry of `states` and return the bt-source.sh calls made, in order.

    In `states`, None = no phone, False = connected and idle, True = streaming. `selected` says
    whether Bluetooth is the selected source at the start; before pass `select_after` it is not and
    from there on it is, and from pass `select_until` on it no longer is.
    """
    with tempfile.TemporaryDirectory() as d:
        root = Path(d)
        (root / "bt-source.sh").write_text(f'#!/bin/sh\necho "$1" >>{root}/calls\n')
        (root / "bt-source.sh").chmod(0o755)
        (root / "bluealsa-cli").write_text(
            """#!/bin/sh
case "$1" in
list-pcms) [ "$STATE" = none ] || echo /org/bluealsa/hci0/dev_X/a2dpsnk/source ;;
info) [ "$STATE" = streaming ] && echo "Running: true" || echo "Running: false" ;;
esac
""",
        )
        (root / "bluealsa-cli").chmod(0o755)
        # The block posts the connect chime to 127.0.0.1:80. A host with something on :80
        # that hangs up made wget retry 20 times, 145 s per test on the build host.
        (root / "wget").write_text("#!/bin/sh\nexit 0\n")
        (root / "wget").chmod(0o755)
        block = BLOCK.group(0).replace("/opt/soundtap/bt-source.sh", f"{root}/bt-source.sh")
        env = {**os.environ, "PATH": f"{root}:{os.environ['PATH']}", "SELECTED_SOURCE": str(root / "selected")}
        script = SELECTED.group(0) + "prev=0 streaming=0 sel=0 meta= btvol=\n"
        for i, st in enumerate(states):
            name = "none" if st is None else "streaming" if st else "idle"
            on = selected if select_after is None else i >= select_after
            if select_until is not None and i >= select_until:
                on = False
            script += f"rm -f {root}/selected\n" + (f"echo BLUETOOTH >{root}/selected\n" if on else "")
            script += f"STATE={name}\nexport STATE\n{block}"
        subprocess.run(["sh", "-ec", script], check=True, env=env, capture_output=True)
        calls = root / "calls"
        return calls.read_text().split() if calls.exists() else []


class SourceOnStream(unittest.TestCase):
    """The poll loop's source claims follow the phone's stream."""

    def test_block_found(self) -> None:
        """The transition block of the poll loop is where the test looks for it."""
        self.assertIsNotNone(BLOCK)

    def test_a_phone_that_only_connects_does_not_claim_the_source(self) -> None:
        """A phone that connects but does not stream claims nothing."""
        self.assertEqual(passes([None, False, False]), [])

    def test_streaming_claims_it_once(self) -> None:
        """A phone that starts streaming claims the source once."""
        self.assertEqual(passes([False, True, True]), ["on"])

    def test_a_pause_keeps_the_source_and_a_resume_claims_again(self) -> None:
        """A pause reports a pause and a resume claims the source again."""
        self.assertEqual(passes([True, False, True]), ["on", "pause", "on"])

    def test_a_phone_that_stops_streaming_reports_a_pause_once(self) -> None:
        """A phone that stops streaming reports one pause, not one per pass."""
        self.assertEqual(passes([True, False, False]), ["on", "pause"])

    def test_disconnect_pauses_it_and_the_phone_resumes_it(self) -> None:
        """A disconnect pauses the source, which waits for the phone instead of being released."""
        self.assertEqual(passes([True, None, False, True]), ["on", "disconnected", "on"])

    def test_disconnect_of_an_idle_phone_pauses_too(self) -> None:
        """An idle phone that disconnects also reports a pause."""
        self.assertEqual(passes([False, None]), ["disconnected"])

    def test_a_lost_phone_never_stops_the_source(self) -> None:
        """bt.sh never turns the Bluetooth source off."""
        self.assertNotIn("bt-source.sh off", BT)

    def test_a_phone_streaming_under_another_source_asks_for_the_source(self) -> None:
        """A stream under another source claims once; soundtapd decides whether it may."""
        self.assertEqual(passes([False, True, True], selected=False), ["on"])

    def test_selecting_bluetooth_by_hand_reports_a_stream_already_running(self) -> None:
        """A phone streaming before Bluetooth was picked is reported again when it is."""
        self.assertEqual(passes([True, True], selected=False, select_after=1), ["on", "on"])

    def test_leaving_bluetooth_does_not_reclaim_a_stream_that_runs_on(self) -> None:
        """A phone that streams on after the source was left claims nothing more."""
        self.assertEqual(passes([True, True, True], select_until=2), ["on"])

    def test_metadata_and_volume_wait_for_the_selection(self) -> None:
        """The metadata and volume block runs for the selected source only."""
        self.assertRegex(BT, r'if \[ "\$\{streaming\}" = 1 \] && bt_selected; then\n\t\t\tnow=')

    def test_connect_itself_never_posts_on(self) -> None:
        """A connect alone never turns the Bluetooth source on."""
        self.assertNotRegex(BT, r"\[ \"\$n\" = 1 \] && /opt/soundtap/bt-source\.sh on")


if __name__ == "__main__":
    unittest.main()
