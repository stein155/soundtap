# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The bench scripts in tools/hil/ run against a fake speaker (tools/ci/fake_speaker.py).

They have to work on a production image, which has no SSH (ADR 0119): the boot is read from
/api/health, and every install and reboot waits for a key held on the speaker, which the
script asks for. These tests run the scripts as an owner would, with a person at the fake
speaker who holds the key when the script says so, and pulls the plug when it asks.
"""
import os
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
HIL = ROOT / "tools/hil"
sys.path.insert(0, str(ROOT / "tools/ci"))
from fake_speaker import FakeSpeaker, serve  # noqa: E402

PROMPT = ">>> Hold a button on the speaker now"
# What the stand-in for a switched socket prints; the test cuts the fake's power on it.
CYCLE = "socket: power cycle"


class Run:
    """One script run, with a person at the speaker who reads its prompts."""

    def __init__(self, sp: FakeSpeaker, script: str, *args: str, env: dict[str, str] | None = None,
                 hold: bool = True, hold_after: float = 0.0) -> None:
        """Run `script` with `args` to the end, holding the key `hold_after` seconds after each prompt if `hold`."""
        self.sp = sp
        self.prompts, self.manual, self.cycles, self.err, self.out = 0, 0, 0, [], []
        self.hold, self.hold_after = hold, hold_after
        self.proc = subprocess.Popen(["sh", str(HIL / script), *args], env=env,
                                     stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                     stderr=subprocess.PIPE, text=True)
        out = threading.Thread(target=lambda: self.out.extend(self.proc.stdout))
        out.start()
        # A script that waits for a prompt nobody answers must not hang the test run.
        watchdog = threading.Timer(90, self.proc.kill)
        watchdog.start()
        for line in self.proc.stderr:
            self.err.append(line)
            if line.startswith(PROMPT):
                self.prompts += 1
                if self.hold:
                    threading.Timer(self.hold_after, sp.press).start()
            elif line.startswith(CYCLE):
                self.cycles += 1  # the switched socket's command, which waits for it
                sp.tick()
                sp.power_cut()
            elif line.startswith((">>> Cold boot", ">>> Cut the power")):
                self.manual += 1
                time.sleep(self.hold_after)
                sp.tick()  # a boot confirm that fell due while the person walked over
                sp.power_cut()
                self.proc.stdin.write("\n")
                self.proc.stdin.flush()
        self.code = self.proc.wait(timeout=120)
        watchdog.cancel()
        out.join()
        for pipe in (self.proc.stdin, self.proc.stdout, self.proc.stderr):
            pipe.close()
        self.stdout, self.stderr = "".join(self.out), "".join(self.err)


class HilScriptTest(unittest.TestCase):
    """The tools/hil scripts against a fake speaker on a production or alpha image."""

    def setUp(self) -> None:
        """Make a temporary bin with an ssh that finds no port 22, and a signed candidate STU."""
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.dir = Path(self.tmp.name)
        self.bin = self.dir / "bin"
        self.bin.mkdir()
        self.ssh_calls = self.dir / "ssh-calls"
        self.token = self.dir / "confirm-token"
        # A production image: nothing listens on port 22.
        self.stub_ssh("exit 255")
        self.stu = self.dir / "SoundTap-0.2.0.stu"
        self.stu.write_text("0.2.0\n")
        Path(str(self.stu) + ".sig").write_text("c2lnbmF0dXJl\n")

    def stub_ssh(self, body: str) -> None:
        """Replace ssh with a stub that logs its command and then runs `body`."""
        ssh = self.bin / "ssh"
        ssh.write_text("#!/bin/sh\n"
                       f"for last; do :; done\nprintf '%s\\n' \"$last\" >>'{self.ssh_calls}'\n"
                       + body + "\n")
        ssh.chmod(0o755)

    def speaker(self, **kw: float | str) -> tuple[FakeSpeaker, str]:
        """Serve a fake speaker made with `kw`; return it and its address."""
        kw.setdefault("token_file", str(self.token))
        sp = FakeSpeaker(**kw)
        httpd = serve(sp)
        self.addCleanup(httpd.server_close)
        self.addCleanup(httpd.shutdown)
        return sp, f"127.0.0.1:{httpd.server_address[1]}"

    def env(self, **extra: str) -> dict[str, str]:
        """Return the scripts' environment with the stub ssh first on PATH and `extra` on top."""
        env = dict(os.environ, PATH=f"{self.bin}{os.pathsep}{os.environ['PATH']}",
                   SOUNDTAP_HIL_POLL="0.05", SOUNDTAP_HIL_TIMEOUT="20", SOUNDTAP_HIL_SSH="auto",
                   SOUNDTAP_HIL_SERIAL="")
        env.update(extra)
        return env

    def ssh_commands(self) -> list[str]:
        """Return the commands the stub ssh was asked to run."""
        return self.ssh_calls.read_text().splitlines() if self.ssh_calls.exists() else []

    def gated(self, sp: FakeSpeaker) -> list[tuple[str, str]]:
        """Return each gated POST the speaker took (volume aside) with how it was authorised."""
        return [(p, how) for m, p, how in sp.requests if m == "POST" and p != "/api/volume"]

    def test_install_candidate_on_a_production_image(self) -> None:
        """Without SSH the install and the reboot each wait for the hold, and the slot switches."""
        sp, addr = self.speaker()
        run = Run(sp, "install-candidate.sh", addr, str(self.stu), env=self.env())
        self.assertEqual(run.code, 0, run.stderr + run.stdout)
        self.assertIn("PASS", run.stdout)
        self.assertIn("after: PONG", run.stdout)
        self.assertIn('"os": "0.2.0"', run.stdout)
        self.assertIn("no ssh (production image)", run.stderr)
        # The install and the reboot each waited for the hold, after the script asked for it.
        self.assertEqual(run.prompts, 2)
        self.assertEqual(self.gated(sp), [("/api/firmware", "hold"), ("/api/reboot", "hold")])
        self.assertEqual((sp.running, sp.selected, sp.confirmed), ("PONG", "PONG", True))
        self.assertEqual(sp.volume, 12, "the volume is not back")
        # Only the probe for SSH went to port 22.
        self.assertEqual(self.ssh_commands(), ["true"])

    def run_with_no_slot_from_boot(self, script: str, n: int) -> Run:
        """Run script against a speaker whose boots from its nth reboot on report no NAND slot."""
        sp, addr = self.speaker(confirm_after=2.0)
        health = sp.health

        def no_slot() -> dict[str, object]:
            body = health()
            if len(sp.boots) >= n and isinstance(boot := body["boot"], dict):
                boot["slot"] = ""
            return body

        sp.health = no_slot
        return Run(sp, script, addr, str(self.stu), env=self.env())

    def test_a_new_boot_that_names_no_slot_is_no_pass(self) -> None:
        """A boot that reports no NAND slot after the reboot proves no switch, in either script."""
        for script in ("install-candidate.sh", "rollback-check.sh"):
            with self.subTest(script):
                run = self.run_with_no_slot_from_boot(script, 1)
                self.assertNotEqual(run.code, 0, run.stdout)
                self.assertNotIn("PASS", run.stdout)
                self.assertIn("runs from no NAND slot", run.stderr + run.stdout)

    def test_a_fallback_boot_that_names_no_slot_is_no_pass(self) -> None:
        """After four cuts, a boot that reports no NAND slot proves no fallback."""
        run = self.run_with_no_slot_from_boot("rollback-check.sh", 5)
        self.assertNotEqual(run.code, 0, run.stdout)
        self.assertNotIn("PASS", run.stdout)
        self.assertIn("the fallback boot runs from no NAND slot", run.stderr + run.stdout)

    def test_install_without_the_hold_stops_before_anything_is_written(self) -> None:
        """An install nobody holds the key for fails with 403 and writes and reboots nothing."""
        sp, addr = self.speaker(hold_window=0.5)
        run = Run(sp, "install-candidate.sh", addr, str(self.stu), env=self.env(), hold=False)
        self.assertEqual(run.code, 1)
        self.assertIn("install: HTTP 403", run.stdout)
        self.assertEqual(run.prompts, 1)
        self.assertEqual((sp.selected, sp.builds["PONG"]), ("PING", "0.1.0"))
        self.assertEqual(sp.boots, [], "it rebooted")

    def test_install_candidate_on_an_alpha_image_uses_the_token(self) -> None:
        """With root SSH the script reads the confirm token and asks for no hold."""
        self.stub_ssh(f"case $last in true) exit 0 ;; *confirm-token*) cat '{self.token}' ;; "
                      "*) exit 1 ;; esac")
        sp, addr = self.speaker()
        run = Run(sp, "install-candidate.sh", addr, str(self.stu), env=self.env(), hold=False)
        self.assertEqual(run.code, 0, run.stderr + run.stdout)
        self.assertIn("root ssh (alpha image)", run.stderr)
        self.assertEqual(run.prompts, 0)
        self.assertEqual(self.gated(sp), [("/api/firmware", "token"), ("/api/reboot", "token")])
        self.assertEqual(sp.running, "PONG")

    def test_a_reboot_that_does_not_come_back_fails_with_the_console(self) -> None:
        """A speaker that does not come back fails the run and shows and logs the serial console."""
        console = self.dir / "uart"
        console.write_text("U-Boot SPL 2026.01\nTrying to boot from NAND\n")
        log = self.dir / "console.log"
        sp, addr = self.speaker()
        sp.never_back = True
        run = Run(sp, "install-candidate.sh", addr, str(self.stu),
                  env=self.env(SOUNDTAP_HIL_TIMEOUT="1", SOUNDTAP_HIL_SERIAL=str(console),
                               SOUNDTAP_HIL_CONSOLE_LOG=str(log)))
        self.assertEqual(run.code, 1)
        self.assertIn("FAIL: not back 1 s after the reboot", run.stderr)
        self.assertIn("Trying to boot from NAND", run.stderr, "no console lines with the failure")
        self.assertIn("U-Boot SPL 2026.01", log.read_text())
        self.assertNotIn("PASS", run.stdout)

    def test_boot_soak(self) -> None:
        """boot-soak.sh reports the install, each warm reboot and the cold boot, then passes."""
        sp, addr = self.speaker()
        run = Run(sp, "boot-soak.sh", addr, str(self.stu), "1", "2", "1", env=self.env())
        self.assertEqual(run.code, 0, run.stderr + run.stdout)
        lines = run.stdout.splitlines()
        self.assertRegex(lines[0], r"^install 1: rebooted after \d+ s total \d+ s, after: PONG, ")
        self.assertRegex(lines[1], r"^warm reboot 1: up \d+s confirmed \d+s PONG previous=reboot count=1 reset=warm-sw$")
        self.assertRegex(lines[2], r"^warm reboot 2: up \d+s confirmed \d+s PONG previous=reboot count=1 reset=warm-sw$")
        self.assertRegex(lines[3], r"^cold boot 1: up \d+s confirmed \d+s PONG previous=power loss count=1 reset=cold$")
        self.assertEqual(lines[4], "PASS")
        # Two holds for the install, one per warm reboot; the power cut was asked for.
        self.assertEqual((run.prompts, run.manual), (4, 1))
        self.assertEqual(sp.boots, ["PONG"] * 4)

    def test_boot_soak_cold_boot_through_the_socket_command(self) -> None:
        """With SOUNDTAP_HIL_POWER_CYCLE the soak's cold boot runs that command and asks nobody."""
        sp, addr = self.speaker()
        env = self.env(SOUNDTAP_HIL_POWER_CYCLE=f"echo '{CYCLE}'; sleep 0.3")
        run = Run(sp, "boot-soak.sh", addr, str(self.stu), "0", "0", "1", env=env)
        self.assertEqual(run.code, 0, run.stderr + run.stdout)
        self.assertRegex(run.stdout, r"cold boot 1: up \d+s confirmed \d+s PING previous=power loss count=1 reset=cold")
        self.assertEqual((run.manual, run.cycles), (0, 1))

    def test_rollback_on_a_production_image(self) -> None:
        """rollback-check.sh installs, cuts the power on four unconfirmed boots and sees the fallback stay."""
        sp, addr = self.speaker(confirm_after=2.0)
        run = Run(sp, "rollback-check.sh", addr, str(self.stu), env=self.env())
        self.assertEqual(run.code, 0, run.stderr + run.stdout)
        self.assertIn("slot under test: PONG", run.stdout)
        self.assertIn("fell back to PING after 4 unconfirmed boots", run.stdout)
        self.assertIn("PASS: PONG -> PING, kept after a reboot", run.stdout)
        # Four boots of the new slot cut before their confirm, the fallback, and the reboot after.
        self.assertEqual(sp.boots, ["PONG"] * 4 + ["PING", "PING"])
        self.assertEqual(sp.selected, "PING")
        # Holds: the install, the reboot into it, the final reboot; four power cuts asked for.
        self.assertEqual((run.prompts, run.manual), (3, 4))

    def test_rollback_cuts_the_power_through_the_socket_command(self) -> None:
        """With SOUNDTAP_HIL_POWER_CYCLE the four cuts run that command and ask nobody."""
        sp, addr = self.speaker(confirm_after=2.0)
        env = self.env(SOUNDTAP_HIL_POWER_CYCLE=f"echo '{CYCLE}'; sleep 0.3")
        run = Run(sp, "rollback-check.sh", addr, str(self.stu), env=env)
        self.assertEqual(run.code, 0, run.stderr + run.stdout)
        self.assertIn("PASS: PONG -> PING, kept after a reboot", run.stdout)
        self.assertEqual((run.prompts, run.manual, run.cycles), (3, 0, 4))
        self.assertEqual(sp.boots, ["PONG"] * 4 + ["PING", "PING"])

    def test_a_failing_socket_command_fails_the_run(self) -> None:
        """A power cycle command that fails stops the run at the first cut."""
        sp, addr = self.speaker(confirm_after=2.0)
        run = Run(sp, "rollback-check.sh", addr, str(self.stu),
                  env=self.env(SOUNDTAP_HIL_POWER_CYCLE="exit 3"))
        self.assertEqual(run.code, 1)
        self.assertIn("FAIL: SOUNDTAP_HIL_POWER_CYCLE failed (exit 3)", run.stderr)
        self.assertEqual(sp.boots, ["PONG"])

    def test_a_log_on_stderr_keeps_what_came_before_a_gated_request(self) -> None:
        """A run whose stderr goes to a file keeps its lines: the gated request's body is appended, not reopened."""
        self.stub_ssh(f"case $last in true) exit 0 ;; *confirm-token*) cat '{self.token}' ;; "
                      "*) exit 1 ;; esac")
        sp, addr = self.speaker()
        log = self.dir / "run.log"
        with log.open("w") as err:
            code = subprocess.run(["sh", str(HIL / "install-candidate.sh"), addr, str(self.stu)],
                                  env=self.env(), stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                                  stderr=err, timeout=90, check=False).returncode
        text = log.read_text()
        self.assertEqual(code, 0, text)
        self.assertNotIn("\0", text, "the log was truncated under the writer")
        # The line before the first gated request survives the requests after it.
        self.assertIn("root ssh (alpha image)", text)
        self.assertEqual(self.gated(sp), [("/api/firmware", "token"), ("/api/reboot", "token")])

    def test_rollback_needs_a_candidate_on_a_production_image(self) -> None:
        """Without a signed STU the script stops: a power cut on a confirmed slot proves nothing."""
        sp, addr = self.speaker()
        run = Run(sp, "rollback-check.sh", addr, env=self.env())
        self.assertEqual(run.code, 2)
        self.assertEqual(sp.boots, [])

    def test_the_fake_keeps_an_install_through_three_power_cuts(self) -> None:
        """The fake keeps an unconfirmed slot through three power cuts and falls back after the fourth.

        ADR 0010, bootlimit 4: an unconfirmed selection keeps its count across power cuts,
        so three cuts before the confirm leave the fourth boot on the new slot; after four
        unconfirmed boots the fifth boots the old one.
        """
        sp = FakeSpeaker(confirm_after=60.0, down_for=0.0)

        def gated() -> dict[str, str]:
            return {"X-SoundTap-Device-Token": sp.token, "X-SoundTap-Signature": "c2ln",
                    "X-SoundTap-Confirm": "install"}

        self.assertEqual(sp.post("/api/firmware", "install=1", gated(), b"0.2.0")[0], 200)
        self.assertEqual(sp.post("/api/reboot", "", gated(), b'{"confirm":true}')[0], 200)
        sp.tick()
        for _ in range(3):
            sp.power_cut()
            sp.tick()
        self.assertEqual((sp.boots, sp.count), (["PONG"] * 4, 4))
        sp.power_cut()
        sp.tick()
        self.assertEqual(sp.boots[-1], "PING")

    def test_rollback_fails_when_a_cut_comes_after_the_boot_confirm(self) -> None:
        """The check fails when a boot confirms before its power cut: the count starts over."""
        sp, addr = self.speaker(confirm_after=0.3)
        run = Run(sp, "rollback-check.sh", addr, str(self.stu), env=self.env(), hold_after=0.8)
        self.assertEqual(run.code, 1, run.stdout)
        self.assertRegex(run.stderr, r"FAIL: boot 2 on PONG reads boot count 1, not 2")


if __name__ == "__main__":
    unittest.main()
