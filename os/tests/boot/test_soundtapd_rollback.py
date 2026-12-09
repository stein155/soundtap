# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""soundtapd_loop in init.d rolls a failing app override back to the built-in soundtapd.

The daemon is a stub; sleep, cut (the uptime clock), wget (the liveness probe) and the file
commands of the restore are stubbed too. The stub daemon ends the run by killing the loop
once the built-in binary has been moved into place.
"""
import tempfile
import unittest

from boot.init_script import InitScript

RESTORE = "mv /run/audio-bin/app/soundtapd.new /run/audio-bin/app/soundtapd"
COPY = "cp /opt/soundtap/soundtapd /run/audio-bin/app/soundtapd.new"


def run_loop(daemon_body: str, uptime_step: int, *, cp_fails_once: bool = False,
             fails: str | None = None, unwritable: bool = False) -> tuple[list[str], str, list[str]]:
    """Run soundtapd_loop with an override installed; return (calls, log, override files left).

    fails is the override's .fails count from earlier boots, if any; unwritable makes every
    write of the count fail, as on a full or read-only /mnt/nv.
    """
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        override = init.nv / "soundtap/soundtapd.override"
        override.parent.mkdir()
        for ext in (".gz", ".base", ".trial"):
            override.with_name(override.name + ext).touch()
        if fails is not None:
            override.with_name(override.name + ".fails").write_text(fails)
        if unwritable:
            override.with_name(override.name + ".fails.tmp").mkdir()  # no write gets through, root or not
        init.stub("sleep")
        # The probe misses only while the daemon is up and the built-in binary is not in yet.
        # The stubbed sleep makes the watchdog instant: without this it could kill a daemon
        # before it started (a run not counted) or the last one before it ended the loop.
        init.stub("wget", f'! grep -qx "{RESTORE}" "{init.calls_file}" || exit 0\n'
                          f'! kill -0 "$(cat "{d}/daemon.pid" 2>/dev/null)" 2>/dev/null || exit 1')
        init.stub("cut", f'n=$(($(cat "{d}/uptime" 2>/dev/null || echo 0) + {uptime_step}))\n'
                         f'echo $n >"{d}/uptime"\necho $n')
        init.stub("cp", f'[ -e "{d}/cp-failed" ] || {{ : >"{d}/cp-failed"; exit 1; }}' if cp_fails_once else "")
        init.stub("chmod")
        init.stub("mv", 'case "$1" in *.fails.tmp) /bin/mv "$@" ;; esac')  # the count is real
        init.stub("sync")
        init.stub("devmem", "echo 0x00000000")  # a confirmed boot: no crash-loop reboot
        init.stub("reboot")
        init.stub("soundtapd", f'! grep -qx "{RESTORE}" "{init.calls_file}" || {{ kill $PPID; exit 0; }}\n'
                               f'echo $$ >"{d}/daemon.pid"\n{daemon_body}')
        init.run(f'APP_DIR=/run/audio-bin/app SOUNDTAPD_BIN="{init.bin}/soundtapd" SOUNDTAPD_OVERRIDE="{override}"\n'
                 f'WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT=1 BOOT_TRACE="{d}/boot-trace"\n'
                 'soundtapd_loop', check=False)
        left = sorted(p.name for p in override.parent.iterdir())
        return init.calls(), init.log.read_text(), left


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
        init.run(f'APP_DIR=/run/audio-bin/app SOUNDTAPD_BIN="{init.bin}/soundtapd" SOUNDTAPD_OVERRIDE="{d}/none"\n'
                 f'WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT= BOOT_TRACE="{d}/boot-trace"\n'
                 'soundtapd_loop', check=False)
        return [int(line.split("restarting in ")[1].rstrip("s"))
                for line in init.log.read_text().splitlines() if "restarting in " in line]


def run_trial(*, usable: bool) -> tuple[list[str], str, list[str]]:
    """Run soundtapd_loop on an override on trial whose /api/info answers; return (calls, log, override files left).

    Only when usable do its web page and update routes answer too.
    """
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        override = init.nv / "soundtap/soundtapd.override"
        override.parent.mkdir()
        for ext in (".gz", ".base", ".trial"):
            override.with_name(override.name + ext).touch()
        trial = override.with_name(override.name + ".trial")
        init.stub("sleep")
        page = ('case "$*" in *api/info*) exit 0 ;; *--post-data*) '
                'echo "wget: server returned error: HTTP/1.1 400 Bad Request" >&2; exit 1 ;; '
                '*) echo "<!doctype html><html>" ;; esac') if usable else \
            'case "$*" in *api/info*) exit 0 ;; esac\nexit 1'
        init.stub("wget", page)
        init.stub("cut", "echo 1000")
        init.stub("cp")
        init.stub("chmod")
        init.stub("mv")
        init.stub("devmem", "echo 0x00000000")
        init.stub("reboot")
        # The first run ends the loop once its trial is over, either way; a second run (the
        # built-in copy after a rollback) ends it at once.
        init.stub("soundtapd", f'[ ! -e "{d}/ran" ] || {{ kill $PPID; exit 0; }}\n: >"{d}/ran"\n'
                               f'while [ -e "{trial}" ]; do /bin/sleep 0.05; done\nkill $PPID')
        init.run(f'APP_DIR=/run/audio-bin/app SOUNDTAPD_BIN="{init.bin}/soundtapd" SOUNDTAPD_OVERRIDE="{override}"\n'
                 f'WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT= BOOT_TRACE="{d}/boot-trace"\n'
                 'soundtapd_loop', check=False)
        left = sorted(p.name for p in override.parent.iterdir())
        return init.calls(), init.log.read_text(), left


def boot_check(*, reset_status: str | None, fails: str | None) -> tuple[str, list[str], str | None]:
    """Run check_soundtapd_override on a confirmed override (no .trial) of this firmware.

    reset_status is what record_reset_cause kept of PRM_RSTST, fails the override's .fails.
    Returns (log, override files left, .fails content).
    """
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        override = init.nv / "soundtap/soundtapd.override"
        override.parent.mkdir()
        override.with_name(override.name + ".gz").touch()
        override.with_name(override.name + ".base").write_text("f00d")
        if fails is not None:
            override.with_name(override.name + ".fails").write_text(fails)
        if reset_status is not None:
            (init.run_dir / "reset-status").write_text(reset_status + "\n")
        init.stub("sha256sum", 'echo "f00d  $1"')
        init.stub("gunzip")
        init.stub("chmod")
        init.stub("mv", '/bin/mv "$@"')
        init.stub("sync")
        init.run(f'APP_DIR="{init.app}" SOUNDTAPD_BIN="{init.app}/soundtapd" BOOT_TRACE="{d}/boot-trace"\n'
                 'check_soundtapd_override')
        left = sorted(p.name for p in override.parent.iterdir())
        count = override.with_name(override.name + ".fails")
        return init.log.read_text(), left, count.read_text() if count.exists() else None


def run_healthy(fails: str) -> list[str]:
    """Run soundtapd_loop on a confirmed override that answers for 10 minutes; return the override files left."""
    with tempfile.TemporaryDirectory() as d:
        init = InitScript(d)
        override = init.nv / "soundtap/soundtapd.override"
        override.parent.mkdir()
        for ext in (".gz", ".base"):
            override.with_name(override.name + ext).touch()
        override.with_name(override.name + ".fails").write_text(fails)
        init.stub("sleep")
        init.stub("wget")
        init.stub("cut", "echo 1000")
        init.stub("sync")
        init.stub("devmem", "echo 0x00000000")
        init.stub("soundtapd", f'while [ ! -e "{init.root_run}/soundtapd.healthy" ]; do /bin/sleep 0.05; done\n'
                               'kill $PPID')
        init.run(f'APP_DIR=/run/audio-bin/app SOUNDTAPD_BIN="{init.bin}/soundtapd" SOUNDTAPD_OVERRIDE="{override}"\n'
                 f'WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT= BOOT_TRACE="{d}/boot-trace"\n'
                 'soundtapd_loop', check=False)
        return sorted(p.name for p in override.parent.iterdir())


class SoundtapdRollback(unittest.TestCase):
    """soundtapd_loop's restarts and override rollback."""

    def test_override_answering_only_api_info_rolls_back(self) -> None:
        """An override whose web page and update routes do not answer is rolled back."""
        calls, log, left = run_trial(usable=False)
        self.assertIn("soundtapd override dropped: its web page or update routes do not answer", log)
        self.assertEqual(calls.count(RESTORE), 1)
        self.assertEqual(left, [])

    def test_usable_override_is_kept(self) -> None:
        """A usable override is kept and leaves its trial marker behind."""
        calls, log, left = run_trial(usable=True)
        self.assertNotIn("override dropped", log)
        self.assertEqual(calls.count(RESTORE), 0)
        self.assertEqual(left, ["soundtapd.override.base", "soundtapd.override.gz"])

    def test_restarts_back_off_and_never_give_up(self) -> None:
        """Short runs double the wait from 2 s to at most 30 s; a run over 60 s starts at 2 s again."""
        self.assertEqual(restart_delays([1, 1, 1, 1, 1, 1, 1, 61, 1, 60, 1]),
                         [2, 4, 8, 16, 30, 30, 30, 2, 4, 8, 16])

    def test_hung_override_rolls_back(self) -> None:
        """A hung override is rolled back.

        Each run lives 200 s, past the 120 s window, and is killed by the liveness check:
        before, the count reset on every kill and the override ran forever.
        """
        calls, log, left = run_loop("exec /bin/sleep 600", 200)
        self.assertGreaterEqual(log.count("no answer on /api/info 5 times"), 3)
        self.assertIn("soundtapd override dropped: it failed 3 times in a row", log)
        self.assertEqual(calls.count(RESTORE), 1)
        self.assertEqual(calls.count("soundtapd -home /mnt/nv/soundtap"), 4)
        self.assertEqual(left, [])

    def test_failed_restore_is_retried(self) -> None:
        """A failed restore of the built-in binary is retried.

        The first copy of the built-in binary fails: the override and its markers
        stay, so the next quick exit tries again and that copy goes in.
        """
        calls, log, left = run_loop("exit 1", 10, cp_fails_once=True)
        self.assertIn("restoring the firmware's soundtapd failed, retrying", log)
        self.assertEqual(calls.count(COPY), 2)
        self.assertEqual(calls.count(RESTORE), 1)
        self.assertEqual(calls.count("soundtapd -home /mnt/nv/soundtap"), 5)
        self.assertNotIn("reboot -f", calls)
        self.assertEqual(left, [])

    def test_watchdog_resets_drop_a_confirmed_override(self) -> None:
        """A confirmed override that ends in a watchdog reset each boot is dropped at the third.

        W40 on the ST300: a soundtapd whose HTTP hangs stops feeding the hardware watchdog,
        which resets the board before the third liveness kill. Before, the boot after found
        no .trial and ran the same override again, a reset every few minutes for ever.
        """
        log, left, count = boot_check(reset_status="0x00000010", fails=None)
        self.assertIn("running the uploaded override", log)
        self.assertEqual(count, "1\n")
        log, left, count = boot_check(reset_status="0x00000010", fails="1\n")
        self.assertIn("running the uploaded override", log)
        self.assertEqual(count, "2\n")
        log, left, count = boot_check(reset_status="0x00000010", fails="2\n")
        self.assertIn("soundtapd override dropped: it failed 3 times in a row (the last a watchdog reset)", log)
        self.assertNotIn("running the uploaded override", log)
        self.assertEqual(left, [])

    def test_other_resets_do_not_count(self) -> None:
        """A cold start or a reboot leaves the count as it was; an unreadable count reads as 0."""
        for status in (None, "0x00000001", "0x00000002"):
            log, _, count = boot_check(reset_status=status, fails="2\n")
            self.assertIn("running the uploaded override", log)
            self.assertEqual(count, "2\n")
        log, _, count = boot_check(reset_status="0x00000012", fails="09\n")
        self.assertIn("running the uploaded override", log)
        self.assertEqual(count, "1\n")

    def test_kills_and_watchdog_resets_add_up(self) -> None:
        """Two watchdog resets and then a liveness kill drop the override: the count is kept on /mnt/nv."""
        calls, log, left = run_loop("exec /bin/sleep 600", 200, fails="2\n")
        self.assertEqual(log.count("no answer on /api/info 5 times"), 1)
        self.assertIn("soundtapd override dropped: it failed 3 times in a row", log)
        self.assertEqual(calls.count(RESTORE), 1)
        self.assertEqual(left, [])

    def test_ten_minutes_of_answers_clear_the_count(self) -> None:
        """An override that answers for 10 minutes starts again from no failures."""
        self.assertEqual(run_healthy("2\n"), ["soundtapd.override.base", "soundtapd.override.gz"])

    def test_unwritable_count_still_drops_a_crash_loop(self) -> None:
        """With .fails unwritable (a full or read-only /mnt/nv) the count in memory still drops the override."""
        calls, log, left = run_loop("exit 1", 10, unwritable=True)
        self.assertIn("soundtapd override failure 1 not kept on /mnt/nv", log)
        self.assertIn("soundtapd override dropped: it failed 3 times in a row", log)
        self.assertEqual(calls.count(RESTORE), 1)
        self.assertEqual(calls.count("soundtapd -home /mnt/nv/soundtap"), 4)
        self.assertEqual(left, ["soundtapd.override.fails.tmp"])

    def test_restart_into_a_new_app_is_not_a_failure(self) -> None:
        """An upload or delete swaps the binary and restarts soundtapd within seconds: not a quick exit."""
        swap = ('/bin/cp "$0" "$0.new" && /bin/mv "$0.new" "$0"\n'
                'n=$(($(cat "$0.runs" 2>/dev/null || echo 0) + 1)); echo $n >"$0.runs"\n'
                '[ $n -lt 5 ] || kill $PPID\nexit 0')
        calls, log, left = run_loop(swap, 10)
        self.assertEqual(log.count("restarted into a new app, not counted as a failure"), 4)
        self.assertNotIn("override dropped", log)
        self.assertEqual(calls.count(RESTORE), 0)
        self.assertEqual(left, ["soundtapd.override.base", "soundtapd.override.gz", "soundtapd.override.trial"])


if __name__ == "__main__":
    unittest.main()
