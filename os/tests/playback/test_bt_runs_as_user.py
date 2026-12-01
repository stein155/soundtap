# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh starts bluealsa and bluealsa-aplay as the user bluealsa, never as root (ADR 0066).

The Bluetooth stack start and the aplay bridge run against stub commands that record their
arguments, so the test runs on any host.
"""
import os
import re
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT = (ROOT / "os/overlay/opt/soundtap/bt.sh").read_text()
STACK = re.search(r"^BLUEALSA_USER=.*?^start_bt_stack\(\) \{\n.*?^\}\n", BT, re.DOTALL | re.MULTILINE)
APLAY = re.search(r"^follow_selection\(\) \{\n.*?^\}\n", BT, re.DOTALL | re.MULTILINE)
SELECTED = re.search(r"^bt_selected\(\) \{\n.*?^\}\n", BT, re.DOTALL | re.MULTILINE)


def run(body: str, *, user_exists: bool = True) -> tuple[list[str], str]:
    """Run body after the extracted functions with stubbed commands; return the calls and the log."""
    with tempfile.TemporaryDirectory() as d:
        tmp = Path(d)
        calls, log, stubs = tmp / "calls", tmp / "log", tmp / "bin"
        stubs.mkdir()
        for name in ("setuidgid", "chown", "bluetoothd", "bluealsa", "bluealsa-aplay", "sleep", "cut"):
            script = stubs / name
            script.write_text(f'#!/bin/sh\necho "{name} $*" >>"{calls}"\n')
            script.chmod(script.stat().st_mode | stat.S_IXUSR)
        id_stub = stubs / "id"
        id_stub.write_text(f'#!/bin/sh\necho "id $*" >>"{calls}"\nexit {0 if user_exists else 1}\n')
        id_stub.chmod(id_stub.stat().st_mode | stat.S_IXUSR)
        if STACK is None or APLAY is None or SELECTED is None:
            msg = "bt.sh no longer has start_bt_stack or follow_selection as this test reads them"
            raise AssertionError(msg)
        script = (
            f'LOG="{log}"; log() {{ echo "$*" >>"{log}"; }}\n'
            f'BLUETOOTHD="{stubs}/bluetoothd"; BT_OUT="{log}"\n'
            f'SELECTED_SOURCE="{tmp}/selected"; BT_ROUTED="{tmp}/routed"; APLAY_PID=\n'
            + SELECTED.group(0) + STACK.group(0) + APLAY.group(0) + body + "\nwait\n"
        )
        env = {**os.environ, "PATH": f"{stubs}:{os.environ['PATH']}"}
        subprocess.run(["sh", "-ec", script], env=env, cwd=tmp, check=True, capture_output=True, text=True)
        return (calls.read_text().splitlines() if calls.exists() else []), (log.read_text() if log.exists() else "")


class BluealsaUser(unittest.TestCase):
    """Who bluealsa and bluealsa-aplay run as."""

    def test_bluealsa_starts_as_its_user_and_owns_its_state(self) -> None:
        """The daemon runs through setuidgid bluealsa, bluetoothd stays root, and the state is chowned first."""
        calls, _ = run("start_bt_stack")
        self.assertIn("chown -R bluealsa:audio /mnt/nv/bluealsa", calls)
        self.assertIn("setuidgid bluealsa bluealsa -p a2dp-sink --a2dp-volume", calls)
        self.assertIn("bluetoothd -n", calls)
        self.assertNotIn("bluealsa -p a2dp-sink --a2dp-volume", calls)  # never run directly as root

    def test_aplay_starts_as_its_user_without_a_mixer(self) -> None:
        """While Bluetooth is selected the bridge runs as bluealsa, with --volume=none (ADR 0012)."""
        calls, _ = run('echo BLUETOOTH >"$SELECTED_SOURCE"; follow_selection')
        self.assertEqual(
            [c for c in calls if "aplay" in c],
            ["setuidgid bluealsa bluealsa-aplay --single-audio --volume=none 00:00:00:00:00:00"])

    def test_a_missing_user_starts_nothing_as_root(self) -> None:
        """Without the user neither daemon starts, and the log says why."""
        calls, log = run('start_bt_stack; echo BLUETOOTH >"$SELECTED_SOURCE"; follow_selection', user_exists=False)
        self.assertFalse([c for c in calls if c.startswith(("setuidgid", "bluealsa"))])
        self.assertIn("no user bluealsa; bluealsa not started", log)
        self.assertIn("no user bluealsa; bluealsa-aplay not started", log)


if __name__ == "__main__":
    unittest.main()
