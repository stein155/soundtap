# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""soundtapd_loop in init.d keeps soundtapd running and kills one that hangs.

The daemon is a stub; sleep, cut (the uptime clock), wget (the liveness probe) and devmem are
stubbed too. The stub daemon ends the run by killing the loop.
"""
import tempfile
import unittest

from boot.init_script import InitScript


def restart_delays(run_lengths: list[int]) -> list[int]:
    """Run soundtapd_loop over runs of the given lengths; return the logged restart delays."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        init.stub("sleep")
        init.stub("wget")  # answers: a liveness kill must not end a run before it counts itself
        # cut is read once at the start and once at the end of a run: the end adds this run's length.
        lengths = " ".join(str(n) for n in run_lengths)
        init.stub("cut", f'n=$(cat "{d}/uptime" 2>/dev/null || echo 0)\n'
                         f'if [ -e "{d}/running" ]; then rm "{d}/running"; i=$(cat "{d}/runs")\n'
                         f'  n=$((n + $(echo {lengths} | awk -v i=$i "{{print \\$i}}"))); else : >"{d}/running"; fi\n'
                         f'echo $n >"{d}/uptime"\necho $n')
        init.stub("soundtapd", f'i=$(($(cat "{d}/runs" 2>/dev/null || echo 0) + 1)); echo $i >"{d}/runs"\n'
                               f'[ $i -le {len(run_lengths)} ] || kill $PPID\nexit 1')
        init.run(f'SOUNDTAPD_BIN="{init.bin}/soundtapd"\n'
                 f'WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT= BOOT_TRACE="{d}/boot-trace"\n'
                 'soundtapd_loop', check=False)
        return [int(line.split("restarting in ")[1].rstrip("s"))
                for line in init.log.read_text().splitlines() if "restarting in " in line]


def run_hung(runs: int) -> tuple[list[str], str]:
    """Run soundtapd_loop over a soundtapd that never answers, on an unconfirmed boot; return (calls, log)."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        init.stub("sleep")
        init.stub("wget", "exit 1")  # no answer
        init.stub("cut", f'n=$(($(cat "{d}/uptime" 2>/dev/null || echo 0) + 200))\n'
                         f'echo $n >"{d}/uptime"\necho $n')
        init.stub("sync")
        init.stub("devmem", "echo 0x000001B0")  # U-Boot still counts this boot
        init.stub("reboot", "kill $PPID")
        init.stub("soundtapd", f'i=$(($(cat "{d}/runs" 2>/dev/null || echo 0) + 1)); echo $i >"{d}/runs"\n'
                               f'[ $i -le {runs} ] || {{ kill $PPID; exit 0; }}\nexec /bin/sleep 600')
        init.run(f'SOUNDTAPD_BIN="{init.bin}/soundtapd"\n'
                 f'WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT=1 BOOT_TRACE="{d}/boot-trace"\n'
                 'soundtapd_loop', check=False)
        return init.calls(), init.log.read_text()


class SoundtapdLoop(unittest.TestCase):
    """soundtapd_loop's restarts."""

    def test_restarts_back_off_and_never_give_up(self) -> None:
        """Short runs double the wait from 2 s to at most 30 s; a run over 60 s starts at 2 s again."""
        self.assertEqual(restart_delays([1, 1, 1, 1, 1, 1, 1, 61, 1, 60, 1]),
                         [2, 4, 8, 16, 30, 30, 30, 2, 4, 8, 16])

    def test_hung_soundtapd_is_killed_and_counts_towards_a_reboot(self) -> None:
        """A soundtapd that stops answering is killed each time; five kills on an unconfirmed boot reboot.

        Each run lives 200 s, past the 120 s window, so only the kill makes it a failure.
        """
        calls, log = run_hung(6)
        self.assertGreaterEqual(log.count("no answer on /api/info 5 times"), 5)
        self.assertIn("reboot -f", calls)


if __name__ == "__main__":
    unittest.main()
