# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh stops Bluetooth's bus writer before it says the writer is gone.

soundtapd waits for the routed marker to go before another source writes the bus; two
writers on the bus chop each other's audio into a crackle (2026-12-01).
"""
import os
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT_SH = ROOT / "os/overlay/opt/soundtap/bt.sh"
ENV = {**os.environ, "SOUNDTAP_BT_LIB": "1"}


def run(script: str, root: Path, *, writer: str = "exec sleep 30") -> str:
    """Run `script` after follow_selection, with bluealsa-aplay standing in as `writer`."""
    prelude = (
        f'. "{BT_SH}"\nas_bluealsa() {{ {writer}; }}\n'
        f"LOG=/dev/null SELECTED_SOURCE={root}/selected BT_ROUTED={root}/routed APLAY_STOP_SECONDS=1 APLAY_PID=\n"
    )
    out = subprocess.run(["sh", "-ec", prelude + script], capture_output=True, text=True, check=True, timeout=20, env=ENV)
    return out.stdout


def alive(pid: str) -> bool:
    """Whether pid is a live process (not a zombie)."""
    try:
        return " Z" not in Path(f"/proc/{pid}/stat").read_text().split(")")[1][:3]
    except FileNotFoundError:
        return False


class WriterStops(unittest.TestCase):
    """follow_selection and the routed marker."""

    def test_selected_starts_the_writer_and_marks_it_routed(self) -> None:
        """With Bluetooth selected the writer runs and the routed marker exists."""
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            (root / "selected").write_text("BLUETOOTH\n")
            out = run(f'follow_selection\n[ -e {root}/routed ] && echo routed\necho "$APLAY_PID"\nkill "$APLAY_PID"\n', root)
            self.assertEqual(out.split()[0], "routed")

    def test_leaving_reaps_the_writer_before_the_marker_goes(self) -> None:
        """Once the routed marker is gone, the writer has exited."""
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            (root / "selected").write_text("BLUETOOTH\n")
            out = run(
                f'follow_selection\npid=$APLAY_PID\necho SPOTIFY >{root}/selected\nfollow_selection\n'
                f'[ -e {root}/routed ] && echo routed\necho "pid $pid"\n',
                root,
            )
            self.assertNotIn("routed", out.split())
            self.assertFalse(alive(out.split()[-1]))

    def test_a_writer_that_ignores_term_is_killed(self) -> None:
        """A writer that does not exit on TERM is killed after the bound."""
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            (root / "selected").write_text("BLUETOOTH\n")
            start = time.monotonic()
            out = run(
                f'follow_selection\npid=$APLAY_PID\nsleep 0.2\necho SPOTIFY >{root}/selected\nfollow_selection\necho "pid $pid"\n',
                root,
                writer="exec sh -c 'trap \"\" TERM; while :; do sleep 0.1; done'",
            )
            self.assertLess(time.monotonic() - start, 10)
            self.assertFalse(alive(out.split()[-1]))

    def test_a_wake_is_followed_before_the_burst_settles(self) -> None:
        """The poll loop follows the selection on every line, before that line's volume."""
        with tempfile.TemporaryDirectory() as d:
            fifo = Path(d) / "wake"
            os.mkfifo(fifo)
            script = (
                f'. "{BT_SH}"\nfollow_selection() {{ echo sel; }}\nphone_volume() {{ echo "vol $1"; }}\n'
                f"exec 8<>{fifo}\necho a >&8\necho b >&8\nwait_events\n"
            )
            # dash has no read -t; BusyBox ash and bash do
            out = subprocess.run(["bash", "-ec", script], capture_output=True, text=True, check=True, timeout=20, env=ENV)
            self.assertEqual(out.stdout.splitlines(), ["sel", "vol a", "sel", "vol b"])


if __name__ == "__main__":
    unittest.main()
