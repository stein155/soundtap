# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bt.sh pushes the speaker's volume to the phone's bluealsa PCM, once, and never echoes it."""
import os
import random
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BT = (ROOT / "os/overlay/opt/soundtap/bt.sh").read_text()
FUNC = re.search(r"^\tpush_speaker_volume\(\) \{\n.*?^\t\}\n", BT, re.DOTALL | re.MULTILINE)
IGNORE = re.search(r"^\tignore_phone_volume\(\) \{\n.*?^\t\}\n", BT, re.DOTALL | re.MULTILINE)
POST = re.search(r"^\tpost_phone_volume\(\) \{\n.*?^\t\}\n", BT, re.DOTALL | re.MULTILINE)


def phone(raws: list[int], now: int = 100, cur: int = 10, **state: int | str) -> tuple[list[str], dict[str, str]]:
    """Feed the PCM's raw levels to the function one pass each, the clock at `now`; return (volumes posted, state after).

    `state` sets btvol, btsync, btwin, btrw, btbase, btstale, btecho, btelo and behi before the first pass.
    A pass that finds btvol empty first runs push_speaker_volume, which writes the speaker's level again.
    """
    names = ("btvol", "btsync", "btwin", "btrw", "btbase", "btstale", "btecho", "btelo", "behi")
    with tempfile.TemporaryDirectory() as d:
        bin_dir = Path(d)
        (bin_dir / "wget").write_text(f'#!/bin/sh\ncase "$*" in *post-data*) echo "$*" >>{d}/posts ;; *) echo "{{\\"volume\\":$cur}}" ;; esac\n')
        (bin_dir / "bluealsa-cli").write_text("#!/bin/sh\n")
        for f in ("wget", "bluealsa-cli"):
            (bin_dir / f).chmod(0o755)
        script = IGNORE.group(0) + POST.group(0) + FUNC.group(0)
        script += f"log() {{ :; }}\nuptime_s() {{ echo {now}; }}\nexport cur={cur}\npcm=x\nbtfail=\n"
        script += "".join(f"{n}={state.get(n, '')}\n" for n in names)
        for raw in raws:
            script += f'[ -n "$btvol" ] || push_speaker_volume\npost_phone_volume {raw}\n[ -z "$btvol" ] || cur=$btvol\n'
        script += "".join(f'echo "{n}=${n}"\n' for n in names)
        env = {**os.environ, "PATH": f"{d}:{os.environ['PATH']}"}
        out = subprocess.run(["sh", "-ec", script], capture_output=True, text=True, check=True, env=env)
        posts = (bin_dir / "posts").read_text().splitlines() if (bin_dir / "posts").exists() else []
        after = dict(line.split("=", 1) for line in out.stdout.splitlines())
        return [v for p in posts for v in re.findall(r"volume.:(\d+)", p)], after


def push(speaker: int, btvol: int | str, *, wget_ok: bool = True) -> tuple[list[str], str]:
    """Run the function with `speaker` as GET /api/volume; return (bluealsa-cli calls, btvol after)."""
    with tempfile.TemporaryDirectory() as d:
        bin_dir = Path(d)
        body = f"echo '{{\"volume\":{speaker}}}'" if wget_ok else "exit 1"
        (bin_dir / "wget").write_text(f"#!/bin/sh\n{body}\n")
        (bin_dir / "bluealsa-cli").write_text(f'#!/bin/sh\necho "$*" >>{d}/calls\n')
        for f in ("wget", "bluealsa-cli"):
            (bin_dir / f).chmod(0o755)
        script = FUNC.group(0) + f'uptime_s() {{ echo 100; }}\npcm=/pcm/x\nbtvol={btvol}\npush_speaker_volume\necho "$btvol"\n'
        env = {**os.environ, "PATH": f"{d}:{os.environ['PATH']}"}
        out = subprocess.run(["sh", "-ec", script], capture_output=True, text=True, check=True, env=env)
        calls = (bin_dir / "calls").read_text().splitlines() if (bin_dir / "calls").exists() else []
        return calls, out.stdout.strip()


FIRST = {"btvol": 10, "btsync": 13, "btwin": 100, "btrw": 0, "btbase": 10}


class PhoneVolumeToSpeaker(unittest.TestCase):
    """post_phone_volume does not move the speaker before the phone has taken the speaker's level."""

    def test_the_phones_old_level_is_not_posted_before_the_write_came_back(self) -> None:
        """The PCM still reads the phone's 127 after the speaker's 10 was written: nothing is posted, the write repeats."""
        posts, after = phone([127], **FIRST)
        self.assertEqual((posts, after["btvol"], after["btrw"]), ([], "", "1"))

    def test_a_phone_that_rounds_to_its_own_steps_ends_the_wait(self) -> None:
        """A read within one phone step of the written level counts as the answer; nothing is posted."""
        posts, after = phone([20], **FIRST)
        self.assertEqual((posts, after["btsync"]), ([], ""))

    def test_repeated_readbacks_that_do_not_match_stop_the_rewrites(self) -> None:
        """After three rewrites the wait is over, and the old level still does not reach the speaker."""
        posts, after = phone([127] * 6, **FIRST)
        self.assertEqual((posts, after["btsync"], after["btrw"]), ([], "", "3"))

    def test_the_window_closes_and_the_phone_counts_again(self) -> None:
        """After the window the old level is not posted; the first move off it moves the speaker by as much."""
        held = {**FIRST, "btsync": "", "btstale": 127}
        self.assertEqual(phone([127], now=103, **held)[0], [])
        self.assertEqual(phone([127, 119], now=103, **held)[0], ["4"])

    def test_a_late_old_level_after_a_matching_readback_is_not_posted(self) -> None:
        """The write came back, then the phone's 127 arrives late: nothing above the old speaker level is posted."""
        posts, after = phone([13, 127], **FIRST)
        self.assertEqual((posts, after["btstale"]), ([], "127"))

    def test_the_rewrite_after_an_ignored_level_is_an_echo_not_a_move(self) -> None:
        """13 read back, a late 127 ignored, the speaker's 13 written again and read back: nothing is posted, the speaker stays."""
        self.assertEqual(phone([13, 127, 13], **FIRST)[0], [])

    def test_a_step_down_from_the_old_level_is_a_step_down_for_the_speaker(self) -> None:
        """The phone still at 127 steps down to 119 once the window is over: the speaker goes 10 to 4, not to 94."""
        held = {**FIRST, "btsync": "", "btstale": 127}
        self.assertEqual(phone([119], now=103, **held)[0], ["4"])

    def test_a_level_ignored_in_the_window_writes_the_speakers_level_again(self) -> None:
        """A level ignored as above the speaker's old one clears btvol, so the speaker's level is written to the phone again."""
        self.assertEqual(phone([13, 127], **FIRST)[1]["btvol"], "")

    def test_the_next_move_after_a_relative_one_stays_relative(self) -> None:
        """127, 119, 111: the speaker goes 10, 4, then 0 at most one step lower; never to 87."""
        held = {**FIRST, "btsync": "", "btstale": 127}
        self.assertEqual(phone([127, 119, 111], now=103, **held)[0], ["4", "0"])

    def test_a_phone_that_stays_at_127_never_moves_the_speaker(self) -> None:
        """The phone never answers: after the repeats and the window, four passes at 127 post nothing."""
        self.assertEqual(phone([127] * 4, **FIRST)[0], [])
        self.assertEqual(phone([127] * 4, now=103, **FIRST)[0], [])
        after = phone([127] * 5, **FIRST)[1]
        self.assertEqual(phone([127] * 4, now=103, **after)[0], [])

    def test_a_repeated_answer_does_not_write_the_speakers_level_again(self) -> None:
        """The rounded 17 again after the answer is no move and no reason to write."""
        posts, after = phone([17, 17], **FIRST)
        self.assertEqual((posts, after["btvol"], after["btrw"]), ([], "10", "0"))

    def test_a_phone_that_rounds_up_keeps_its_volume_up_key(self) -> None:
        """Android with 15 steps answers 17 to a written 13: not a request, and its next step up raises the speaker 10 to 16."""
        posts, after = phone([17], **FIRST)
        self.assertEqual((posts, after["btstale"]), ([], "17"))
        later = {k: after[k] for k in ("btvol", "btsync", "btwin", "btrw", "btbase", "btstale")}
        self.assertEqual(phone([25], now=103, **later)[0], ["16"])

    def test_a_key_press_below_the_old_speaker_level_in_the_window_is_posted(self) -> None:
        """In the window a move down by more than a phone step is the phone's own and counts."""
        self.assertEqual(phone([13, 1], **FIRST)[0], ["1"])

    def test_two_key_writes_before_the_first_echo_are_both_echoes(self) -> None:
        """Speaker keys wrote 25 and 51 before the phone answered: the late 25, then 51, move nothing."""
        held = {"btvol": 40, "btwin": "-", "btbase": 10, "btstale": 13, "btecho": 51, "btelo": 25, "behi": 51}
        posts, after = phone([25, 51], cur=40, **held)
        self.assertEqual((posts, after["btstale"], after["btecho"]), ([], "51", ""))

    def test_a_key_press_after_the_sync_is_posted(self) -> None:
        """After the sync, with the window closed, a changed level is posted."""
        self.assertEqual(phone([64], btvol=10, btwin="-", btbase=10)[0], ["50"])


WGET = """#!/bin/sh
case "$*" in
*post-data*) echo "$*" | sed -n 's/.*"volume":\\([0-9]*\\).*/\\1/p' >@D@/spk ;;
*) echo "{\\"volume\\":$(cat @D@/spk)}" ;;
esac
"""
BLUEALSA = """#!/bin/sh
if [ $# -eq 3 ]; then
  case "@MODE@" in
  exact) echo "$3" >@D@/phone ;;
  round) echo "$3 $(cat @D@/wait)" >>@D@/q ;;
  *) ;;
  esac
else
  p=$(cat @D@/phone); echo "Volume: L: $p R: $p"
fi
"""
LOOP = """
log() { :; }
uptime_s() { cat @D@/clock; }
pcm=x btvol= btsync= btwin= btrw= btbase= btstale= btecho= btelo= behi= btfail=
S=@S@
echo @SPK@ >@D@/spk; echo @START@ >@D@/phone; echo @START@ >@D@/prevraw; echo 0 >@D@/clock; echo 0 >@D@/wait; : >@D@/q
onepass() {
  key=$1; kr=${2:-0}; spk0=$(cat @D@/spk); push_speaker_volume
  raw=$(bluealsa-cli volume x | sed -n 's/^Volume: L: \\([0-9][0-9]*\\).*/\\1/p' | head -1)
  post_phone_volume "$raw"
  echo "$spk0 $(cat @D@/spk) $raw $(cat @D@/prevraw) $key $kr" >>@D@/log; echo "$raw" >@D@/prevraw
  if [ -s @D@/q ]; then
    read -r p w <@D@/q
    if [ "$w" -le 0 ]; then
      i=$(((p * S + 63) / 127)); echo $(((i * 127 + S / 2) / S)) >@D@/phone; sed -i 1d @D@/q
    else
      sed -i "1s/ .*/ $((w - 1))/" @D@/q
    fi
  fi
}
"""
EVENT = {
    "pass": "onepass 0\n",
    "tick": "echo $(($(cat @D@/clock) + @N@)) >@D@/clock\n",
    "delay": "echo @N@ >@D@/wait\n",
    "phone": (
        "p=$(cat @D@/phone); i=$(((p * S + 63) / 127 + (@N@))); [ $i -ge 0 ] || i=0; [ $i -le $S ] || i=$S\n"
        "n=$(((i * 127 + S / 2) / S)); kr=$((n - p))\n"
        "echo $n >@D@/phone; : >@D@/q; onepass 0 $kr\n"
    ),
    "speaker": (
        "v=$(($(cat @D@/spk) + (@N@))); [ $v -ge 0 ] || v=0; [ $v -le 100 ] || v=100; echo $v >@D@/spk; onepass 1\n"
    ),
}


def random_run(events: list[tuple[str, int]], start: int, steps: int, mode: str, spk: int) -> list[tuple[int, int, int]]:
    """Run the real functions through poll passes against a model of the speaker and a phone.

    The phone has `steps` volume steps and takes a written level `mode`: "exact", "round" (to its steps, after
    0-2 passes) or "never". Events: pass, tick (seconds), delay (passes an echo takes), phone (+-1 step), speaker
    (key press, +-n). Every write the speaker makes is queued and answered in order (a phone key press drops the queue).
    Returns, per pass: (speaker before, speaker after, phone key move in raw).
    """
    with tempfile.TemporaryDirectory() as d:
        bin_dir = Path(d)

        def fill(text: str, n: int = 0) -> str:
            pairs = {"@D@": d, "@MODE@": mode, "@S@": str(steps), "@SPK@": str(spk), "@START@": str(start), "@N@": str(n)}
            for key, value in pairs.items():
                text = text.replace(key, value)
            return text

        (bin_dir / "wget").write_text(fill(WGET))
        (bin_dir / "bluealsa-cli").write_text(fill(BLUEALSA))
        for f in ("wget", "bluealsa-cli"):
            (bin_dir / f).chmod(0o755)
        script = IGNORE.group(0) + POST.group(0) + FUNC.group(0) + fill(LOOP) + "".join(fill(EVENT[k], n) for k, n in events)
        env = {**os.environ, "PATH": f"{d}:{os.environ['PATH']}"}
        subprocess.run(["sh", "-ec", script], capture_output=True, text=True, check=True, env=env)
        rows = [tuple(int(x) for x in line.split()) for line in (bin_dir / "log").read_text().splitlines()]
        return [(a, b, kr) for a, b, _raw, _prev, _key, kr in rows]


class RandomSequences(unittest.TestCase):
    """Whatever order a phone's levels and the speaker's keys come in, only the phone's own moves raise the speaker."""

    def test_no_event_raises_the_speaker_more_than_the_phone_did(self) -> None:
        """Random sequences: the speaker's rise without its own keys stays within the phone's key-press rises plus a step; a still phone moves nothing."""
        rng = random.Random(20261203)  # noqa: S311 # a fixed seed, not a secret
        for n in range(1500):
            steps = rng.choice([15, 16, 25, 127])
            mode = rng.choice(["exact", "round", "round", "never"])
            start = rng.choice([127, 127, 100, 64, 13, 0, rng.randrange(128)])
            spk = rng.choice([0, 3, 10, 10, 30, rng.randrange(101)])
            still = rng.choice([True, False, False])
            kinds = ["pass", "pass", "tick", "delay"] + ([] if still else ["phone", "phone", "speaker"])
            sizes = {"phone": [-1, 1], "tick": [1, 2, 3], "delay": [0, 1, 2], "speaker": [-7, -1, 1, 7], "pass": [0]}
            events = [(k, rng.choice(sizes[k])) for k in (rng.choice(kinds) for _ in range(rng.randrange(1, 14)))]
            rows = random_run([("pass", 0), *events], start, steps, mode, spk)
            case = (n, steps, mode, start, spk, events)
            total = 0
            for before, after, _kr in rows:
                total += after - before
                if still:
                    self.assertEqual(after, before, case)
            rises = sum(max(0, kr) for _b, _a, kr in rows) * 100 // 127
            self.assertLessEqual(total, rises + 9, case)

    def test_the_phones_key_presses_after_the_sync_are_not_lost(self) -> None:
        """Random presses after the sync and the window: the speaker's net rise is the phone's, lost by one step at most."""
        rng = random.Random(20261204)  # noqa: S311 # a fixed seed, not a secret
        settle = [("pass", 0)] * 5 + [("tick", 3), ("pass", 0)]
        for n in range(300):
            steps = rng.choice([15, 16, 25, 127])
            mode = rng.choice(["exact", "round", "round", "never"])
            start = rng.choice([127, 100, 64, 13, 0, rng.randrange(128)])
            spk = rng.choice([0, 3, 10, 30, rng.randrange(101)])
            kinds = ["pass", "delay", "phone", "phone"]
            sizes = {"phone": [1, 1, 12], "delay": [0, 1, 2], "pass": [0]}
            events = [(k, rng.choice(sizes[k])) for k in (rng.choice(kinds) for _ in range(rng.randrange(1, 10)))]
            rows = random_run([*settle, *events], start, steps, mode, spk)[6:]
            if not rows:
                continue
            case = (n, steps, mode, start, spk, events)
            rises = sum(kr for _b, _a, kr in rows) * 100 // 127
            total = sum(after - before for before, after, _kr in rows)
            self.assertGreaterEqual(total, min(rises, 100 - rows[0][0]) - 9, case)
            self.assertLessEqual(total, rises + 9, case)


class SpeakerVolumeToPhone(unittest.TestCase):
    """push_speaker_volume writes the speaker's volume to the phone's PCM."""

    def test_a_speaker_change_is_written_to_the_pcm_and_remembered(self) -> None:
        """A changed speaker volume is written to the PCM and remembered."""
        self.assertEqual(push(35, 30), (["volume /pcm/x 44"], "35"))

    def test_an_unchanged_volume_writes_nothing(self) -> None:
        """An unchanged volume writes nothing to the PCM."""
        self.assertEqual(push(30, 30), ([], "30"))

    def test_the_speaker_level_wins_the_first_sync_of_a_connection(self) -> None:
        """The first sync of a connection writes the speaker's level to the phone."""
        self.assertEqual(push(35, ""), (["volume /pcm/x 44"], "35"))

    def test_a_phone_level_does_not_count_before_the_first_sync(self) -> None:
        """The poll loop ignores the phone's level until the first sync has happened."""
        self.assertIn('if [ -n "$btvol" ] && [ "$want" != "$btvol" ]; then', BT)

    def test_a_failed_read_writes_nothing(self) -> None:
        """A failed read of the speaker's volume writes nothing."""
        self.assertEqual(push(35, 30, wget_ok=False), ([], "30"))

    def test_what_is_written_reads_back_as_the_same_speaker_volume(self) -> None:
        """Every written level maps back to the same speaker volume, so the change is not posted back."""
        for v in range(101):
            raw = (v * 127 + 50) // 100
            self.assertEqual((raw * 100 + 63) // 127, v, v)

    def test_the_poll_loop_calls_it_after_finding_the_pcm(self) -> None:
        """The poll loop pushes the volume only after it has found the PCM."""
        self.assertLess(BT.index("pcm=$(bluealsa-cli list-pcms"), BT.index("\t\t\tpush_speaker_volume\n"))


if __name__ == "__main__":
    unittest.main()
