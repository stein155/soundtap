# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh's wake FIFO is writable by soundtapd, which runs as its own user.

soundtapd wakes the loop on every source change. A root-only FIFO made that open
fail unseen, and Bluetooth's writer stayed on the bus until the loop's 10 s tick.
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
FIFO = re.search(r"^\tmake_wake_fifo\(\) \{\n.*?^\t\}\n", BT, re.DOTALL | re.MULTILINE)


class WakeFifo(unittest.TestCase):
    """The FIFO bt.sh makes for soundtapd's wake."""

    def make(self, tmp: Path, *, chgrp_ok: bool = True) -> tuple[Path, list[str]]:
        """Run make_wake_fifo with a stub chgrp; return the FIFO and the chgrp calls."""
        if FIFO is None:
            msg = "bt.sh no longer has make_wake_fifo as this test reads it"
            raise AssertionError(msg)
        stubs = tmp / "bin"
        stubs.mkdir()
        calls = tmp / "calls"
        chgrp = stubs / "chgrp"
        chgrp.write_text(f'#!/bin/sh\necho "chgrp $*" >>"{calls}"\nexit {0 if chgrp_ok else 1}\n')
        chgrp.chmod(chgrp.stat().st_mode | stat.S_IXUSR)
        fifo = tmp / "wake"
        script = f'BT_WAKE="{fifo}"\n{FIFO.group(0)}\nmake_wake_fifo\n'
        env = {**os.environ, "PATH": f"{stubs}:{os.environ['PATH']}"}
        subprocess.run(["sh", "-ec", script], env=env, check=True, capture_output=True, text=True)
        return fifo, (calls.read_text().splitlines() if calls.exists() else [])

    def test_group_soundtapd_and_mode_0660(self) -> None:
        """The FIFO is a pipe in group soundtapd with mode 0660."""
        with tempfile.TemporaryDirectory() as d:
            fifo, calls = self.make(Path(d))
            self.assertTrue(stat.S_ISFIFO(fifo.stat().st_mode))
            self.assertEqual(stat.S_IMODE(fifo.stat().st_mode), 0o660)
            self.assertEqual(calls, [f"chgrp soundtapd {fifo}"])

    def test_missing_group_still_makes_the_pipe(self) -> None:
        """A failing chgrp does not stop the pipe from being made."""
        with tempfile.TemporaryDirectory() as d:
            fifo, _ = self.make(Path(d), chgrp_ok=False)
            self.assertTrue(stat.S_ISFIFO(fifo.stat().st_mode))


if __name__ == "__main__":
    unittest.main()
