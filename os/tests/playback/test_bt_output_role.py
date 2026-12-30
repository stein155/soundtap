# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh takes the A2DP source role only for kept Bluetooth speakers, and never at a phone's cost (ADR 0154)."""
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT_SH = ROOT / "os/overlay/opt/soundtap/bt.sh"


def run(body: str, *, outputs: str = "", pcms: str = "", running: bool = False, selected: bool = False) -> list[str]:
    """Source bt.sh as a library, run body and return what the stubs recorded, in order.

    outputs is the bt-outputs file's text; pcms what bluealsa-cli list-pcms prints. The stack's
    start and stop are stubbed to record, and bt_source records what soundtapd is told.
    """
    with tempfile.TemporaryDirectory() as d:
        root = Path(d)
        (root / "bluealsa-cli").write_text(
            f"""#!/bin/sh
case "$1" in
list-pcms) printf '%s' '{pcms}' ;;
info) echo "Running: {"true" if running else "false"}" ;;
esac
""",
        )
        (root / "bluealsa-cli").chmod(0o755)
        (root / "wget").write_text("#!/bin/sh\nexit 0\n")
        (root / "wget").chmod(0o755)
        if outputs:
            (root / "bt-outputs").write_text(outputs)
        if selected:
            (root / "selected").write_text("BLUETOOTH\n")
        calls = root / "calls"
        env = {
            **os.environ,
            "PATH": f"{root}:{os.environ['PATH']}",
            "SELECTED_SOURCE": str(root / "selected"),
            "BT_OUTPUTS": str(root / "bt-outputs"),
            "SOUNDTAP_BT_LIB": "1",
        }
        script = f""". "{BT_SH}"
LOG={root}/log
rec() {{ echo "$*" >>{calls}; }}
bt_source() {{ rec "source $1"; }}
stop_bt_stack() {{ rec stop; }}
stop_bt_watchers() {{ rec unwatch; }}
start_bt_watchers() {{ rec watch; }}
prev=0 streaming=0 sel=0 meta= btvol=
{body}
"""
        subprocess.run(["sh", "-ec", script], check=True, env=env, capture_output=True, timeout=30)
        return calls.read_text().splitlines() if calls.exists() else []


# bluealsa starts in the background, so its stub records late on purpose; the role is
# recorded once that start has run.
START = """BLUETOOTHD=true
sleep() { :; }
chown() { :; }
as_bluealsa() { command sleep 0.2; rec "$*"; }
start_bt_stack
wait "$BLUEALSA_PID"
rec "role ${BT_SOURCE_ROLE}"
"""

ROLE = """start_bluealsa() { BT_SOURCE_ROLE=$want_role; rec start; }
sleep 30 &
BLUEALSA_PID=$!
old=$BLUEALSA_PID
BT_SOURCE_ROLE=$had_role
follow_role
kill -0 "$old" 2>/dev/null || rec "old bluealsa gone"
kill "$old" 2>/dev/null || :
"""


class StartsWithTheRole(unittest.TestCase):
    """bluealsa gets the source role exactly when there is a Bluetooth speaker to play to."""

    def test_no_speakers_receive_only(self) -> None:
        """Without kept Bluetooth speakers bluealsa runs as every speaker ran it before."""
        got = run(START)
        self.assertIn("bluealsa -p a2dp-sink --a2dp-volume", got)
        self.assertEqual(got[-1], "role 0")

    def test_a_kept_speaker_adds_the_source_role(self) -> None:
        """A kept Bluetooth speaker adds the A2DP source role beside the sink."""
        got = run(START, outputs="AA:BB:CC:DD:EE:01\n")
        self.assertIn("bluealsa -p a2dp-sink -p a2dp-source --a2dp-volume", got)
        self.assertEqual(got[-1], "role 1")


class FollowsTheRole(unittest.TestCase):
    """bluealsa starts again when the wanted role changes, but never under a phone, and bluetoothd stays."""

    def role(self, had: int, want: int, **kw: object) -> list[str]:
        """Run follow_role with bluealsa started in role had; a restart starts it in role want.

        stop_bt_stack records "stop": it never shows, because bluetoothd keeps running and with
        it a speaker that was found but not yet paired.
        """
        return run(f"had_role={had} want_role={want}\n" + kw.pop("pre", "") + ROLE, **kw)  # type: ignore[arg-type]

    def test_first_speaker_restarts_bluealsa(self) -> None:
        """The first kept speaker restarts bluealsa with the source role, and bluetoothd stays."""
        self.assertEqual(self.role(0, 1, outputs="AA:BB:CC:DD:EE:01\n"), ["unwatch", "start", "watch", "old bluealsa gone"])

    def test_last_speaker_forgotten_restarts_it_too(self) -> None:
        """Forgetting the last speaker drops the role again."""
        self.assertEqual(self.role(1, 0), ["unwatch", "start", "watch", "old bluealsa gone"])

    def test_unchanged_role_leaves_it_alone(self) -> None:
        """Nothing restarts while the role is the wanted one."""
        self.assertEqual(self.role(1, 1, outputs="AA:BB:CC:DD:EE:01\n"), [])
        self.assertEqual(self.role(0, 0), [])

    def test_waits_while_a_phone_streams(self) -> None:
        """A streaming phone is never cut off for a speaker: the restart waits."""
        self.assertEqual(self.role(0, 1, outputs="AA:BB:CC:DD:EE:01\n", pre="streaming=1\n"), [])

    def test_waits_while_bluetooth_is_selected(self) -> None:
        """While Bluetooth is the selected source the phone may start any moment: it waits too."""
        self.assertEqual(self.role(0, 1, outputs="AA:BB:CC:DD:EE:01\n", selected=True), [])

    def test_a_connected_phone_is_told_it_left(self) -> None:
        """A phone that was only connected drops with bluealsa, and soundtapd hears so first."""
        got = self.role(0, 1, outputs="AA:BB:CC:DD:EE:01\n", pre="prev=1\n")
        self.assertEqual(got, ["source disconnected", "unwatch", "start", "watch", "old bluealsa gone"])


GONE = """sleep() { :; }
as_bluealsa() { rec "$*"; }
note_bt_death() { restarts=$((restarts + 1)); }
true &
BLUEALSA_PID=$!
wait "$BLUEALSA_PID"
check_bluealsa || rec "left down"
"""


class BluealsaIsLookedAfter(unittest.TestCase):
    """A bluealsa that exited starts again with the role it should have, under the restart budget."""

    def test_gone_bluealsa_starts_again_with_its_role(self) -> None:
        """A bluealsa that died after a role restart comes back, with the source role while a speaker is kept."""
        got = run("restarts=0\n" + GONE, outputs="AA:BB:CC:DD:EE:01\n")
        self.assertEqual(got, ["unwatch", "bluealsa -p a2dp-sink -p a2dp-source --a2dp-volume", "watch"])

    def test_a_connected_phone_is_told_it_left(self) -> None:
        """A phone that was connected went with bluealsa: soundtapd hears so before the restart."""
        got = run("restarts=0 prev=1\n" + GONE)
        self.assertEqual(got, ["source disconnected", "unwatch", "bluealsa -p a2dp-sink --a2dp-volume", "watch"])

    def test_too_many_deaths_leave_bluetooth_down(self) -> None:
        """Past the budget it stays down, as for bluetoothd: no restart loop on 128 MB."""
        self.assertEqual(run("restarts=5\n" + GONE), ["unwatch", "stop", "left down"])

    def test_a_running_bluealsa_is_left_alone(self) -> None:
        """While bluealsa runs, the check does nothing."""
        body = "sleep 30 &\nBLUEALSA_PID=$!\ncheck_bluealsa\nkill $BLUEALSA_PID\n"
        self.assertEqual(run(body), [])


class SpeakerIsNoPhone(unittest.TestCase):
    """The PCM of a speaker played to is not a phone to follow."""

    def test_a_speaker_played_to_claims_nothing(self) -> None:
        """A playing Bluetooth speaker (a2dpsrc PCM) neither connects nor streams as a phone."""
        got = run("follow_phone\nfollow_phone\n", pcms="/org/bluealsa/hci0/dev_X/a2dpsrc/sink\n", running=True, selected=True)
        self.assertEqual(got, [])

    def test_a_phone_beside_it_still_does(self) -> None:
        """A phone that streams beside a speaker's PCM still claims the source."""
        pcms = "/org/bluealsa/hci0/dev_X/a2dpsrc/sink\n/org/bluealsa/hci0/dev_Y/a2dpsnk/source\n"
        self.assertEqual(run("follow_phone\n", pcms=pcms, running=True, selected=False), ["source on"])


if __name__ == "__main__":
    unittest.main()
