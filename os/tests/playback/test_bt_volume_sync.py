# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh carries AVRCP absolute volume between the phone and the speaker as a level, at once.

The real functions run against a model of soundtapd: GET /api/volume reads the speaker's
level, POST /api/bluetooth/volume applies the phone's level only while the speaker is still
at the expected one, and caps the raise (to one phone step on a connection's first event), as
speakerstate.SetBluetoothVolume does.
"""
import os
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT_SH = ROOT / "os/overlay/opt/soundtap/bt.sh"
BT = BT_SH.read_text()


WGET = """#!/bin/sh
D=@D@
case "$*" in
*/api/bluetooth/volume*)
  body=$(echo "$*" | sed -n 's/.*--post-data=\\([^ ]*\\).*/\\1/p')
  want=$(echo "$body" | sed -n 's/.*"volume":\\([0-9]*\\).*/\\1/p')
  exp=$(echo "$body" | sed -n 's/.*"expected":\\([0-9]*\\).*/\\1/p')
  spk=$(cat $D/spk)
  [ "$exp" = "$spk" ] || exit 1
  hi=$((spk + 10)); case "$body" in *'"first":true'*) hi=$((spk + 5)) ;; esac
  [ $hi -le 100 ] || hi=100
  [ "$want" -le $hi ] || want=$hi
  echo "$want" >$D/spk
  echo "{\\"volume\\":$want}"
  ;;
*post-data*) echo "unexpected $*" >>$D/errors; exit 1 ;;
*) echo "{\\"volume\\": $(cat $D/spk), \\"muted\\": false}" ;;
esac
"""
BLUEALSA = '#!/bin/sh\n[ "$1" = volume ] && [ $# -eq 3 ] && echo "$3" >>@D@/sent\n'
HARNESS = """
log() { :; }
bt_selected() { :; }
D=@D@
uptime_s() { cat $D/clock; }
ev() { phone_volume "PropertyChanged ${2:-/pcm/x} Volume 0x$(printf %02X%02X "$1" "$1")"; echo "$(cat $D/spk)" >>$D/levels; }
key() { echo "$1" >$D/spk; }
tick() { echo $(($(cat $D/clock) + $1)) >$D/clock; }
pass() { push_speaker_volume; }
pcm=/pcm/x streaming=1 btvol= btsent= btsent_t= btfirst=1
"""


def run(script: str, spk: int = 30) -> dict[str, object]:
    """Run `script` (ev, key, tick, pass) against the model; return the speaker's level and what reached the phone."""
    with tempfile.TemporaryDirectory() as d:
        dd = Path(d)
        for name, text in (("wget", WGET), ("bluealsa-cli", BLUEALSA)):
            (dd / name).write_text(text.replace("@D@", d))
            (dd / name).chmod(0o755)
        (dd / "spk").write_text(f"{spk}\n")
        (dd / "clock").write_text("100\n")
        body = f'. "{BT_SH}"\n' + HARNESS.replace("@D@", d) + script
        env = {**os.environ, "PATH": f"{d}:{os.environ['PATH']}", "SOUNDTAP_BT_LIB": "1"}
        subprocess.run(["sh", "-ec", body], capture_output=True, text=True, check=True, env=env, timeout=30)

        def lines(name: str) -> list[int]:
            p = dd / name
            return [int(x) for x in p.read_text().split()] if p.exists() else []

        if (dd / "errors").exists():
            raise AssertionError((dd / "errors").read_text())
        return {"spk": int((dd / "spk").read_text()), "sent": lines("sent"), "levels": lines("levels")}


def level(raw: int) -> int:
    """Map a phone's raw 0-127 to a speaker level."""
    return (raw * 100 + 63) // 127


IPHONE = [round(i * 127 / 16) for i in range(17)]  # an iPhone's 16 steps


class PhoneLevelToSpeaker(unittest.TestCase):
    """phone_volume applies each phone level at once, as a level."""

    def test_a_burst_up_and_down_ends_on_the_phones_last_level(self) -> None:
        """Key presses up and down in quick succession: every event sets its own level, none overshoots, the last one stays."""
        raws = [IPHONE[i] for i in (5, 6, 7, 8, 9, 8, 7, 6, 7, 6, 5, 4)]
        out = run("pass\nbtfirst=\n" + "".join(f"ev {r}\n" for r in raws), spk=30)
        self.assertEqual(out["levels"], [level(r) for r in raws])
        self.assertEqual(out["spk"], level(raws[-1]))
        self.assertLessEqual(max(out["levels"]), level(max(raws)))

    def test_a_down_step_right_after_a_burst_lowers_the_level(self) -> None:
        """After a burst up the very next event, a step down, lowers the speaker; nothing holds it."""
        raws = [IPHONE[i] for i in (5, 6, 7, 8, 9, 10)]
        out = run("pass\nbtfirst=\n" + "".join(f"ev {r}\n" for r in raws) + f"ev {IPHONE[9]}\n", spk=30)
        self.assertEqual(out["spk"], level(IPHONE[9]))
        self.assertLess(out["levels"][-1], out["levels"][-2])

    def test_a_connect_at_127_does_not_jump(self) -> None:
        """The phone's 127 before and after the first sync raises the speaker one phone step at most, and the phone is told the level."""
        out = run("ev 127\npass\nev 127\n", spk=30)
        self.assertEqual(out["spk"], 35)
        self.assertEqual(out["sent"], [38, 44])

    def test_a_vol_up_right_after_a_connect_counts(self) -> None:
        """One phone step up as the first event of a connection raises the speaker by that step."""
        out = run("pass\nev 44\n", spk=30)
        self.assertEqual((out["spk"], out["sent"]), (35, [38]))

    def test_a_connect_may_lower(self) -> None:
        """The first event of a connection may turn the speaker down."""
        self.assertEqual(run("pass\nev 13\n", spk=30)["spk"], 10)

    def test_a_raise_is_capped_per_event(self) -> None:
        """A bogus 127 while playing raises by ten levels, and the phone is told the level played."""
        out = run("pass\nbtfirst=\nev 127\n", spk=30)
        self.assertEqual(out["spk"], 40)
        self.assertEqual(out["sent"], [38, 51])

    def test_an_echo_is_ignored_and_an_equal_real_step_is_applied(self) -> None:
        """The speaker keys wrote 64 then 51; the late echo of 64 moves nothing. After the phone's own 72, its 64 is a real step down."""
        out = run("pass\nbtfirst=\nkey 50\npass\nkey 40\npass\nev 64\n", spk=30)
        self.assertEqual((out["spk"], out["sent"]), (40, [38, 64, 51]))
        out = run("pass\nbtfirst=\nkey 50\npass\nev 64\nev 72\nev 64\n", spk=30)
        self.assertEqual(out["levels"][-3:], [50, 57, 50])

    def test_only_the_last_two_writes_are_echoes(self) -> None:
        """After three speaker key writes, a phone level equal to the oldest is the phone's own step."""
        out = run("pass\nbtfirst=\nkey 50\npass\nkey 55\npass\nkey 60\npass\nev 64\n", spk=30)
        self.assertEqual((out["spk"], out["sent"]), (50, [38, 64, 70, 76]))
        out = run("pass\nbtfirst=\nkey 50\npass\nkey 55\npass\nkey 60\npass\nev 70\n", spk=30)
        self.assertEqual(out["spk"], 60)

    def test_an_echo_counts_only_in_its_window(self) -> None:
        """A level equal to one written long ago is the phone's own."""
        out = run("pass\nbtfirst=\nkey 50\npass\ntick 5\nev 64\n", spk=30)
        self.assertEqual(out["spk"], 50)
        out = run("pass\nbtfirst=\nkey 60\npass\nkey 50\npass\ntick 5\nev 76\n", spk=30)
        self.assertEqual(out["spk"], 60)

    def test_a_speaker_key_wins_over_a_stale_phone_event(self) -> None:
        """A key moved the speaker to 45 before the phone's older 20 was handled: 45 stays and goes to the phone."""
        out = run("pass\nbtfirst=\nkey 45\nev 20\n", spk=30)
        self.assertEqual((out["spk"], out["sent"]), (45, [38, 57]))

    def test_nothing_moves_before_the_first_sync_or_off_the_stream(self) -> None:
        """Before the first sync, from another PCM, or while not streaming, a phone level moves nothing."""
        self.assertEqual(run("ev 13\n", spk=30)["spk"], 30)
        self.assertEqual(run("pass\nbtfirst=\nev 13 /pcm/other\n", spk=30)["spk"], 30)
        self.assertEqual(run("pass\nbtfirst=\nstreaming=0\nev 13\n", spk=30)["spk"], 30)

    def test_the_mute_bit_is_not_part_of_the_level(self) -> None:
        """A left channel with its mute bit set still reads as its 7-bit level."""
        out = run('pass\nbtfirst=\nphone_volume "PropertyChanged /pcm/x Volume 0xA0A0"\n', spk=30)
        self.assertEqual(out["spk"], level(0x20))

    def test_a_malformed_line_is_ignored(self) -> None:
        """A line that is not a 4-digit hex volume moves nothing."""
        script = 'pass\nbtfirst=\nphone_volume "PropertyChanged /pcm/x Volume 0xZZ"\nphone_volume "PropertyChanged /pcm/x Volume 0x12345"\n'
        self.assertEqual(run(script, spk=30)["spk"], 30)


class SpeakerLevelToPhone(unittest.TestCase):
    """push_speaker_volume writes the speaker's level to the phone."""

    def test_the_first_sync_and_each_change_are_written(self) -> None:
        """The first sync, then a key's change, reach the phone; an unchanged level writes nothing."""
        self.assertEqual(run("pass\npass\nkey 35\npass\n", spk=30)["sent"], [38, 44])

    def test_what_is_written_reads_back_as_the_same_speaker_level(self) -> None:
        """Every written level maps back to the same speaker level."""
        for v in range(101):
            self.assertEqual(level((v * 127 + 50) // 100), v, v)


class WaitLoop(unittest.TestCase):
    """The poll loop hands each line to phone_volume at once."""

    def test_a_line_is_handled_before_the_burst_settles(self) -> None:
        """Lines keep coming; each is applied as it arrives, not after a second of silence."""
        with tempfile.TemporaryDirectory() as d:
            fifo = Path(d) / "wake"
            os.mkfifo(fifo)
            script = (
                f'. "{BT_SH}"\nfollow_selection() {{ :; }}\nphone_volume() {{ echo "$1" >>{d}/seen; }}\nexec 8<>{fifo}\n'
                "wait_events\n"
            )
            # dash has no read -t; BusyBox ash and bash do
            proc = subprocess.Popen(["bash", "-ec", script], env={**os.environ, "SOUNDTAP_BT_LIB": "1"})
            try:
                with fifo.open("w") as w:
                    for i in range(6):
                        w.write(f"line{i}\n")
                        w.flush()
                        deadline = time.monotonic() + 0.5
                        while time.monotonic() < deadline:
                            seen = Path(d, "seen").read_text().split() if Path(d, "seen").exists() else []
                            if f"line{i}" in seen:
                                break
                            time.sleep(0.02)
                        else:
                            self.fail(f"line{i} not handled within 0.5 s")
                        time.sleep(0.3)
            finally:
                proc.kill()
                proc.wait()

    def test_the_settle_is_bounded(self) -> None:
        """The settle after a burst stops after twenty lines, so a stream of events cannot hold off the pass."""
        with tempfile.TemporaryDirectory() as d:
            fifo = Path(d) / "wake"
            os.mkfifo(fifo)
            script = (
                f'. "{BT_SH}"\nfollow_selection() {{ :; }}\nphone_volume() {{ echo "$1"; }}\nexec 8<>{fifo}\n'
                'for i in $(seq 30); do echo "line$i" >&8; done\nwait_events\n'
            )
            out = subprocess.run(["bash", "-ec", script], capture_output=True, text=True, check=True, timeout=20,
                                 env={**os.environ, "SOUNDTAP_BT_LIB": "1"})
            self.assertEqual(len(out.stdout.split()), 21)  # the wake and twenty more

    def test_another_pcm_starts_anew(self) -> None:
        """A second phone's PCM gets a first sync and first-event protection of its own."""
        self.assertIn('[ "${running}" = "${pcm}" ] || btvol= btsent= btsent_t= btfirst=1\n\t\t\tpcm=${running}\n', BT)
        self.assertIn("grep -q '^Running: true' && s=1 running=${p} && break", BT)

    def test_the_pass_finds_the_pcm_before_pushing(self) -> None:
        """The speaker's level goes to the PCM the pass found."""
        self.assertLess(BT.index("\t\t\tpcm=${running}\n"), BT.index('[ -z "${pcm}" ] || push_speaker_volume\n\t\tfi\n'))


if __name__ == "__main__":
    unittest.main()
