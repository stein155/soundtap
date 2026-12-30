# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh reports a streaming phone, selected or not, and keeps its metadata and volume for the selected source.

Whether a claim takes a source that plays is soundtapd's: it listens to the stream for sound, and
the Go tests cover both orders of the phone's play and its stream, and a phone that streams only
silence (TestAStartedPhoneTakesWhatPlays, TestClaimBluetoothStream, TestHearPhoneHearsSoundNotSilence).
"""
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT_SH = ROOT / "os/overlay/opt/soundtap/bt.sh"
BT = BT_SH.read_text()


def passes(
    states: list[bool | None], *, selected: bool = True, select_after: int | None = None, select_until: int | None = None,
) -> list[str]:
    """Run follow_phone once per entry of `states` and return what it told bt-source.sh, in order.

    In `states`, None = no phone, False = connected and idle, True = streaming. `selected` says
    whether Bluetooth is the selected source at the start; before pass `select_after` it is not and
    from there on it is, and from pass `select_until` on it no longer is.
    """
    with tempfile.TemporaryDirectory() as d:
        root = Path(d)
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
        env = {**os.environ, "PATH": f"{root}:{os.environ['PATH']}", "SELECTED_SOURCE": str(root / "selected"),
               "SOUNDTAP_BT_LIB": "1"}
        def selected_at(i: int) -> bool:
            on = selected if select_after is None else i >= select_after
            return on and (select_until is None or i < select_until)

        # The loop has already seen the selection the first pass starts with.
        sel = int(selected_at(0))
        script = f'. "{BT_SH}"\nbt_source() {{ echo "$1" >>{root}/calls; }}\nprev=0 streaming=0 sel={sel} meta= btvol=\n'
        for i, st in enumerate(states):
            name = "none" if st is None else "streaming" if st else "idle"
            on = selected_at(i)
            script += f"rm -f {root}/selected\n" + (f"echo BLUETOOTH >{root}/selected\n" if on else "")
            script += f"STATE={name}\nexport STATE\nfollow_phone\n"
        subprocess.run(["sh", "-ec", script], check=True, env=env, capture_output=True)
        calls = root / "calls"
        return calls.read_text().split() if calls.exists() else []


class SourceOnStream(unittest.TestCase):
    """The poll loop's source claims follow the phone's stream."""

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
        """bt.sh never turns the Bluetooth source off, and reaches bt-source.sh only through bt_source."""
        self.assertEqual(BT.count("/opt/soundtap/bt-source.sh"), 1)
        self.assertNotIn("bt_source off", BT)

    def test_a_phone_streaming_under_another_source_asks_for_the_source(self) -> None:
        """A stream under another source claims once; soundtapd decides whether it may."""
        self.assertEqual(passes([False, True, True], selected=False), ["on"])

    def test_selecting_bluetooth_reports_a_stream_already_running_as_playing(self) -> None:
        """A phone streaming before Bluetooth was selected, by hand or by its own claim, is reported as playing.

        Never as a second claim: Bluetooth was selected after a phone took over, and a late
        claim would take back what was started in between.
        """
        self.assertEqual(passes([True, True], selected=False, select_after=1), ["on", "playing"])

    def test_a_stream_that_ends_as_bluetooth_is_selected_reports_the_pause(self) -> None:
        """A stream ending in the pass that selects Bluetooth says so: soundtapd keeps whether the phone streams."""
        self.assertEqual(passes([True, False], selected=False, select_after=1), ["on", "pause"])

    def test_a_takeover_claims_once(self) -> None:
        """A stream refused at first and taken a pass later claims once, then only says it plays."""
        self.assertEqual(passes([False, True, True, True], selected=False, select_after=2), ["on", "playing"])

    def test_a_restarted_stream_after_leaving_claims_for_soundtapd_to_decide(self) -> None:
        """A stream the phone stops and starts again after Bluetooth was left claims again.

        soundtapd takes it from a source that plays only when the phone was started too and its
        stream carries sound.
        """
        self.assertEqual(passes([True, True, False, True], select_until=1), ["on", "pause", "on"])

    def test_leaving_bluetooth_does_not_reclaim_a_stream_that_runs_on(self) -> None:
        """A phone that streams on after the source was left claims nothing more."""
        self.assertEqual(passes([True, True, True], select_until=2), ["on"])

    def test_metadata_and_volume_wait_for_the_selection(self) -> None:
        """The metadata and volume block runs for the selected source only."""
        self.assertRegex(BT, r'if \[ "\$\{streaming\}" = 1 \] && bt_selected; then\n\t\t\tnow=')


BT_SOURCE = ROOT / "os/overlay/opt/soundtap/bt-source.sh"


def posts(verb: str) -> list[str]:
    """Run bt-source.sh with verb against a wget stub and return the bodies it posted, in order."""
    with tempfile.TemporaryDirectory() as d:
        root = Path(d)
        (root / "wget").write_text(
            '#!/bin/sh\nfor a; do case "$a" in --post-data=*) echo "${a#--post-data=}" >>"$POSTS" ;; esac; done\n',
        )
        (root / "wget").chmod(0o755)
        env = {**os.environ, "PATH": f"{root}:{os.environ['PATH']}", "POSTS": str(root / "posts")}
        subprocess.run(["sh", str(BT_SOURCE), verb], check=True, env=env, capture_output=True)
        out = root / "posts"
        return out.read_text().splitlines() if out.exists() else []


class SourceVerbs(unittest.TestCase):
    """What bt-source.sh tells soundtapd for each verb."""

    def test_on_claims_then_plays(self) -> None:
        """`on` is a plain claim, the one soundtapd lets a phone take a source with once it heard its sound."""
        self.assertEqual(posts("on"), ['{"source":"BLUETOOTH"}', '{"source":"BLUETOOTH","event":"play"}'])

    def test_playing_claims_nothing(self) -> None:
        """`playing` only says the phone plays: soundtapd ignores it while another source has the speaker."""
        self.assertEqual(posts("playing"), ['{"source":"BLUETOOTH","event":"play"}'])


if __name__ == "__main__":
    unittest.main()
