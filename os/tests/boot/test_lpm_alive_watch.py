# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""lpm_alive_watch in init.d kills an ST300 soundtapd whose lpm heartbeat stops counting.

sleep is stubbed: each look is instant, and the stub plays soundtapd's heartbeat.
"""
import signal
import subprocess
import tempfile
import threading
import unittest
from pathlib import Path

from boot.init_script import InitScript


def watch(heartbeat: str) -> tuple[bool, str, list[str]]:
    """Run lpm_alive_watch on a live process; heartbeat is shell run on each sleep.

    Returns (whether the process was killed, the log, the calls).
    """
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        alive = Path(d) / "lpm.alive"
        # Ten looks at most, then the process ends by itself: the watch must end with it.
        init.stub("sleep", f'n=$(($(cat "{d}/n" 2>/dev/null || echo 0) + 1)); echo $n >"{d}/n"\n'
                           f'{heartbeat}\n[ $n -lt 10 ] || kill "$(cat "{d}/pid")"')
        proc = subprocess.Popen(["/bin/sh", "-c", "while :; do /bin/sleep 1; done"])
        # Reaped at once: a zombie would still answer the watch's kill -0.
        reaper = threading.Thread(target=proc.wait)
        reaper.start()
        try:
            Path(d, "pid").write_text(str(proc.pid))
            init.run(f'LPM_ALIVE="{alive}"\nlpm_alive_watch {proc.pid}')
            reaper.join(timeout=10)
            killed = proc.returncode == -signal.SIGKILL
        finally:
            if proc.poll() is None:
                proc.kill()
            reaper.join()
        log = init.log.read_text() if init.log.exists() else ""
        return killed, log, [c for c in init.calls() if not c.startswith("sleep")]


class LpmAliveWatchTest(unittest.TestCase):
    """The heartbeat watch on the ST300's soundtapd."""

    def test_kills_a_stuck_heartbeat(self) -> None:
        """A count that stays the same for four looks gets soundtapd killed."""
        killed, log, _ = watch('echo 7 >"$(dirname "$0")/../lpm.alive"')
        self.assertTrue(killed)
        self.assertIn("lpm heartbeat stuck at 7", log)

    def test_keeps_a_counting_heartbeat(self) -> None:
        """A count that goes up leaves soundtapd running."""
        killed, log, _ = watch('echo $n >"$(dirname "$0")/../lpm.alive"')
        self.assertFalse(killed)
        self.assertNotIn("stuck", log)

    def test_leaves_a_soundtapd_without_a_heartbeat(self) -> None:
        """A soundtapd that never writes the file is not watched."""
        killed, log, _ = watch(":")
        self.assertFalse(killed)
        self.assertNotIn("stuck", log)


if __name__ == "__main__":
    unittest.main()
