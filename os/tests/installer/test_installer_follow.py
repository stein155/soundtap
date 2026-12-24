# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""After the install starts, install.sh and install.ps1 find a speaker that came back at another address.

They look for it by the deviceID stock reported. The scripts' own functions run against a
stubbed curl or HTTP client; no LAN access.
"""
import http.server
import os
import pty
import shutil
import stat
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
INSTALLER = ROOT / "docs/installer"
sys.path.insert(0, str(ROOT / "tools/release"))
from mock_update_server import MODELS, UNTESTED_MODELS, build_index  # noqa: E402

# CI's runner step (build-stu.yml) sets this. `make test-python`'s image has no PowerShell, so
# there install.ps1's cases skip; on the runner a missing pwsh is an error.
if os.environ.get("SOUNDTAP_RUNNER_TESTS") == "1" and not shutil.which("pwsh"):
    msg = "SOUNDTAP_RUNNER_TESTS=1 and pwsh is missing: install.ps1's cases would skip"
    raise RuntimeError(msg)

# What SoundTap's /api/info answers, at the address the speaker moved to.
MOVED_TO = "192.168.7.42"
INFO = '{"deviceId":"020000A1B230","id":"SERIAL0000000000A","ip":"192.168.7.42","model":"SoundTouch 20","name":"Kitchen"}'
OTHER = '{"deviceId":"020000C3D450","id":"020000C3D450","ip":"192.168.7.9","model":"SoundTouch 10","name":"Hall"}'

STUB_CURL = f"""#!/bin/sh
# The last argument is the URL; only two addresses run SoundTap.
for url; do :; done
case "$url" in
  http://{MOVED_TO}/api/info) printf '%s' '{INFO}' ;;
  http://192.168.7.9/api/info) printf '%s' '{OTHER}' ;;
  *) exit 7 ;;
esac
"""


class InstallShFollowTest(unittest.TestCase):
    """install.sh's find_moved."""

    @staticmethod
    def find_moved(shell: str, device_id: str) -> str:
        """Run find_moved under ``shell`` with the stub curl first on PATH; return what it prints."""
        with tempfile.TemporaryDirectory() as tmp:
            curl = Path(tmp) / "curl"
            curl.write_text(STUB_CURL)
            curl.chmod(curl.stat().st_mode | stat.S_IEXEC)
            script = f'. docs/installer/install.sh\nfind_moved "{device_id}" "192.168.7"\n'
            out = subprocess.run([shell, "-c", script], cwd=ROOT, text=True, capture_output=True,
                                 check=True, timeout=120,
                                 env={**os.environ, "PATH": tmp + os.pathsep + os.environ["PATH"],
                                      "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})
            return out.stdout.strip()

    def test_finds_the_speaker_by_its_device_id(self) -> None:
        """The speaker with the remembered deviceID is found at its new address, and no other."""
        for shell in ("sh", "dash"):  # macOS sh is bash; Debian sh is dash
            if not shutil.which(shell):
                continue
            with self.subTest(shell=shell):
                self.assertEqual(self.find_moved(shell, "020000A1B230"), MOVED_TO)
                # Stock and SoundTap may write the MAC in another case.
                self.assertEqual(self.find_moved(shell, "020000a1b230"), MOVED_TO)
                # Another SoundTap speaker on the network is not the one installed.
                self.assertEqual(self.find_moved(shell, "020000FFFFFF"), "")


def query(state: str, percent: int) -> str:
    """Return a swUpdateQuery reply of Bose's software."""
    return (f'<?xml version="1.0" encoding="UTF-8" ?><swUpdateQueryResponse deviceID="AABBCCDDEEFF">'
            f"<state>{state}</state><percentComplete>{percent}</percentComplete>"
            f"<canAbort>false</canAbort></swUpdateQueryResponse>")


class FakeSpeaker:
    """A speaker on 127.0.0.1: Bose's :8090 and SoundTap's /api/version on one port.

    ``replies`` are what swUpdateQuery answers in turn; after the last one Bose's software is
    gone (404), and /api/version answers only when ``soundtap`` is set and the replies ran out.
    """

    def __init__(self, replies: list[str], *, start_status: int = 200, soundtap: bool = False,
                 clocks: list[int | None] | None = None) -> None:
        """Serve ``replies`` in turn; ``start_status`` answers swUpdateStart; ``soundtap`` answers /api/version at the end.

        ``clocks`` are the utcTime values /clockTime answers in turn (the last one stays); ``None`` is an
        answer without one. By default the clock is right.
        """
        self.replies, self.queries, self.starts, self.clock_reads = list(replies), 0, [], 0
        self.clocks = clocks if clocks is not None else [int(time.time())]
        speaker = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args: object) -> None:
                pass

            def reply(self, code: int, body: str) -> None:
                self.send_response(code)
                self.send_header("Content-Length", str(len(body.encode())))
                self.end_headers()
                self.wfile.write(body.encode())

            def do_GET(self) -> None:
                if self.path == "/clockTime":
                    value = speaker.clocks[min(speaker.clock_reads, len(speaker.clocks) - 1)]
                    speaker.clock_reads += 1
                    attribute = "" if value is None else f' utcTime="{value}" clockError="0"'
                    self.reply(200, f'<?xml version="1.0" encoding="UTF-8" ?><clockTime domain="0"{attribute}/>')
                elif self.path == "/swUpdateQuery":
                    n = speaker.queries
                    speaker.queries += 1
                    if n < len(speaker.replies):
                        self.reply(200, speaker.replies[n])
                    else:
                        self.reply(404, "gone")
                elif self.path == "/api/version" and soundtap and speaker.queries > len(speaker.replies):
                    self.reply(200, '{"api":1,"version":"x","app":"x","os":"x"}')
                else:
                    self.reply(404, "gone")

            def do_POST(self) -> None:
                speaker.starts.append(self.rfile.read(int(self.headers.get("Content-Length", 0))).decode())
                refused = '<errors><error value="1005" name="SW_UPDATE_START_NOT_ALLOWED"/></errors>'
                self.reply(start_status, refused if start_status != http.HTTPStatus.OK else "<status>/swUpdateStart</status>")

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def close(self) -> None:
        """Stop serving."""
        self.server.shutdown()
        self.server.server_close()


class InstallShStatusTest(unittest.TestCase):
    """install.sh's start_install and follow_install against a fake speaker."""

    def run_script(self, shell: str, speaker: FakeSpeaker, body: str) -> subprocess.CompletedProcess[str]:
        """Run ``body`` with install.sh's functions loaded and the fake speaker as the speaker."""
        script = f""". docs/installer/install.sh
open_page() {{ :; }}
tmp=$(mktemp -d); nets=''; WAIT_MINUTES=1
printf '1|127.0.0.1|Test|SoundTouch 10|ok\n' >"$tmp/list"
{body}
"""
        return subprocess.run([shell, "-c", script], cwd=ROOT, text=True, capture_output=True, timeout=120,
                              check=False, env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1",
                                                "SOUNDTAP_STOCK_PORT": str(speaker.port),
                                                "SOUNDTAP_WEB_PORT": str(speaker.port),
                                                "SOUNDTAP_TICK": "1", "SOUNDTAP_GRACE": "3",
                                                "SOUNDTAP_GRACE_UNCONFIRMED": "2"})

    def shells(self) -> list[str]:
        """Return the shells to try: macOS sh is bash, Debian sh is dash."""
        return [s for s in ("sh", "dash") if shutil.which(s)]

    def test_a_speaker_that_stays_idle_did_not_start(self) -> None:
        """Idle at 0 % forever: the start is retried once, then it says so and fails; it never says "Installing"."""
        for shell in self.shells():
            speaker = FakeSpeaker([query("IDLE", 0)] * 100, start_status=500)
            self.addCleanup(speaker.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, speaker, "follow_install 127.0.0.1")
                self.assertNotEqual(done.returncode, 0, done.stdout)
                self.assertIn("the install did not start", done.stdout)
                self.assertIn("did not start, also not after asking twice", done.stdout)
                self.assertNotIn("Installing", done.stdout)
                self.assertIn("downloads SoundTap from GitHub over https", done.stdout)
                self.assertNotIn("done, it runs SoundTap", done.stdout)
                self.assertEqual(len(speaker.starts), 1, "one more try, no more")
                self.assertIn('<swUpdateStart indexUrl="https://raw.githubusercontent.com/', speaker.starts[0])

    def test_progress_then_gone_then_soundtap_is_done(self) -> None:
        """Bose's state is shown as it changes, then the restart, then /api/version: done."""
        replies = [query("IDLE", 0), query("DOWNLOADING", 34), query("DOWNLOADING", 34), query("DOWNLOADING", 80),
                   query("INSTALLING", 20), query("COMPLETED", 100)]
        for shell in self.shells():
            speaker = FakeSpeaker(replies, soundtap=True)
            self.addCleanup(speaker.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, speaker, "follow_install 127.0.0.1")
                self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
                out = done.stdout
                for line in ("downloading 34%", "downloading 80%", "installing\n", "install finished, restarting",
                             "restarting into SoundTap", "done, it runs SoundTap"):
                    self.assertIn(line, out)
                self.assertEqual(out.count("downloading 34%"), 1, "a line is shown when it changes")
                self.assertLess(out.index("downloading 34%"), out.index("installing\n"))
                self.assertLess(out.index("restarting into SoundTap"), out.index("done, it runs SoundTap"))
                self.assertEqual(speaker.starts, [])

    def test_the_start_records_the_status_and_the_body(self) -> None:
        """A refused start says the HTTP status and the body; an accepted one says nothing."""
        for shell in self.shells():
            refused = FakeSpeaker([], start_status=500)
            accepted = FakeSpeaker([])
            self.addCleanup(refused.close)
            self.addCleanup(accepted.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, refused, "start_install 127.0.0.1 https://example.test/feed\n"
                                       'echo "ok=[$start_ok] why=[$start_why]"')
                self.assertIn('ok=[] why=[HTTP 500: <errors><error value="1005" name="SW_UPDATE_START_NOT_ALLOWED"/></errors>]',
                              done.stdout)
                done = self.run_script(shell, accepted, "start_install 127.0.0.1 https://example.test/feed\n"
                                       'echo "ok=[$start_ok] why=[$start_why]"')
                self.assertIn("ok=[1] why=[]", done.stdout)

    def test_the_state_and_the_percent_are_read_from_the_reply(self) -> None:
        """The state is found whichever way Bose's markup spells it, and the percent defaults to 0."""
        speaker = FakeSpeaker([])
        self.addCleanup(speaker.close)
        body = "\n".join(f"""swu_state '{reply}'; swu_percent '{reply}'""" for reply in (
            query("DOWNLOADING", 7), '<swUpdateQueryResponse state="installing" percentComplete="55"/>',
            '<swUpdateQueryResponse><state value="COMPLETED"/></swUpdateQueryResponse>', "<html>not Bose</html>",
            '<r name="installing checking"><state>IDLE</state></r>'))
        done = self.run_script("sh", speaker, body)
        self.assertEqual(done.stdout.split(), ["downloading", "7", "installing", "55", "completed", "0", "0", "idle", "0"])

    def test_the_install_waits_for_the_speakers_clock(self) -> None:
        """A speaker at 2015 is waited for until its clock is within five minutes of this computer's; then it goes on."""
        now = int(time.time())
        for shell in self.shells():
            speaker = FakeSpeaker([], clocks=[1436000000, 1436000010, now - 120])
            self.addCleanup(speaker.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, speaker, 'wait_clock 127.0.0.1; echo "rc=$?"')
                self.assertIn("the speaker's clock is not set yet", done.stdout)
                self.assertIn("rc=0", done.stdout)
                self.assertGreaterEqual(speaker.clock_reads, 3)

    def test_a_clock_that_stays_wrong_gives_up_with_advice(self) -> None:
        """A clock that never comes right (or is not reported) ends the wait, says what to try, and fails."""
        for shell in self.shells():
            for clocks in ([1436000000], [None]):
                speaker = FakeSpeaker([], clocks=clocks)
                self.addCleanup(speaker.close)
                with self.subTest(shell=shell, clocks=clocks):
                    done = self.run_script(shell, speaker, 'SOUNDTAP_CLOCK_WAIT=3; wait_clock 127.0.0.1; echo "rc=$?"')
                    self.assertIn("still not set after", done.stdout)
                    self.assertIn("Check that it has internet access", done.stdout)
                    self.assertIn("unplug it for 10 seconds", done.stdout)
                    self.assertIn("rc=1", done.stdout)
                    self.assertEqual(speaker.starts, [], "nothing is asked of the speaker")

    def test_idle_after_progress_is_a_stopped_install(self) -> None:
        """Idle again after downloading: the install stopped, and it says so without asking again."""
        for shell in self.shells():
            speaker = FakeSpeaker([query("DOWNLOADING", 30)] + [query("IDLE", 0)] * 100)
            self.addCleanup(speaker.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, speaker, "follow_install 127.0.0.1")
                self.assertNotEqual(done.returncode, 0, done.stdout)
                self.assertIn("went back to idle: the install stopped", done.stdout)
                self.assertNotIn("asking again", done.stdout.lower())
                self.assertEqual(speaker.starts, [])

    def test_idle_after_installing_is_a_restart_not_a_failure(self) -> None:
        """Bose's software may read idle in the gap before it dies: after installing that is the restart."""
        replies = [query("INSTALLING", 100)] + [query("IDLE", 0)] * 6
        for shell in self.shells():
            speaker = FakeSpeaker(replies, soundtap=True)
            self.addCleanup(speaker.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, speaker, "follow_install 127.0.0.1")
                self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
                self.assertNotIn("stopped", done.stdout)
                self.assertIn("done, it runs SoundTap", done.stdout)

    def test_a_confirmed_start_that_stays_idle_is_asked_again_once(self) -> None:
        """A confirmed start gets the longer wait, then one more request, then the honest failure."""
        for shell in self.shells():
            speaker = FakeSpeaker([query("IDLE", 0)] * 100)
            self.addCleanup(speaker.close)
            with self.subTest(shell=shell):
                done = self.run_script(shell, speaker, ': >"$tmp/confirmed.127.0.0.1"\nfollow_install 127.0.0.1')
                self.assertNotEqual(done.returncode, 0, done.stdout)
                self.assertIn("install request sent again", done.stdout)
                self.assertIn("did not start, also not after asking twice", done.stdout)
                self.assertEqual(len(speaker.starts), 1)


    def test_an_untested_speaker_ends_with_the_owners_question(self) -> None:
        """Done on an untested model points at the question and its limits; it does not wait for the answer (ADR 0146)."""
        for shell in self.shells():
            for status in ("untested", "ok"):
                speaker = FakeSpeaker([query("INSTALLING", 20)], soundtap=True)
                self.addCleanup(speaker.close)
                with self.subTest(shell=shell, status=status):
                    done = self.run_script(shell, speaker, "printf '1|127.0.0.1|Test|SoundTouch 30|" + status +
                                           """\\n' >"$tmp/list"; follow_install 127.0.0.1""")
                    self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
                    self.assertIn("done, it runs SoundTap", done.stdout)
                    for words in ("answer whether its sound and network work", "within 24 hours",
                                  "without a network in the first hour after switching on", "Bose's software by itself"):
                        (self.assertIn if status == "untested" else self.assertNotIn)(words, done.stdout)


# A curl for a whole run of install.sh: GitHub's release list, the release's feed, the model table
# and one speaker at 10.9.8.7, which runs SoundTap once it was asked to install. Its directory
# holds info (what the speaker says it is), feed and, afterwards, start (what it was asked).
RUN_CURL = r"""#!/bin/sh
data= release=https://github.com/o/r/releases/download/v9.0.0
while [ $# -gt 1 ]; do [ "$1" = --data ] && data=$2; shift; done
case "$1" in
https://api.github.com/*page=1)
	echo '[{"tag_name": "v9.0.0", "draft": false, "body": "", "assets":' \
		"[{\"browser_download_url\": \"$release/soundtouch\"}, {\"browser_download_url\": \"$release/soundtouch-preview\"}]}]" ;;
"$release/soundtouch") cat "$DIR/feed" ;;
*/versions.json) cat docs/installer/versions.json ;;
http://10.9.8.7:8090/info) cat "$DIR/info" ;;
http://10.9.8.7:8090/clockTime) echo "<clockTime utcTime=\"$(date +%s)\"/>" ;;
http://10.9.8.7:8090/swUpdateStart) printf '%s' "$data" >"$DIR/start"; printf '<status/>\n200' ;;
http://10.9.8.7/api/version) [ -e "$DIR/start" ] && echo '{"api":1}' ;;
*) exit 7 ;;
esac
"""


class InstallShRunTest(unittest.TestCase):
    """install.sh from start to end in a terminal, with every address it asks answered by a stub."""

    def run_it(self, type_: str, module: str, answers: list[str], devices: list[tuple[str, str]]) -> tuple[int, str, str]:
        """Type answers at the prompts; return the exit status, what was shown and what the speaker was asked."""
        with tempfile.TemporaryDirectory() as tmp:
            stubs = Path(tmp) / "bin"
            stubs.mkdir()
            for name, text in (("curl", RUN_CURL), ("ip", "#!/bin/sh\necho '2: eth0 inet 10.9.8.2/24'\n"),
                               ("xdg-open", "#!/bin/sh\n"), ("open", "#!/bin/sh\n")):
                (stubs / name).write_text(text)
                (stubs / name).chmod(0o755)
            package = Path(tmp) / "SoundTap.stu"
            package.write_bytes(b"package")
            (Path(tmp) / "feed").write_bytes(build_index(package, devices, "99.0.0.1.1", "https://github.com", "o/r"))
            (Path(tmp) / "info").write_text(f'<info deviceID="AABBCCDDEEFF"><name>Attic</name><type>{type_}</type>'
                                            f"<moduleType>{module}</moduleType></info>")
            pid, terminal = pty.fork()
            if pid == 0:  # The installer's own process: its terminal is the test's.
                os.chdir(ROOT)
                os.execvpe("sh", ["sh", "docs/installer/install.sh"],  # noqa: S606
                           {**os.environ, "PATH": f"{stubs}{os.pathsep}{os.environ['PATH']}", "DIR": tmp, "SOUNDTAP_TICK": "1"})
            os.write(terminal, "".join(f"{a}\n" for a in answers).encode())
            shown = b""
            while True:
                try:
                    more = os.read(terminal, 65536)
                except OSError:  # Linux: the other side closed.
                    break
                if not more:
                    break
                shown += more
            os.close(terminal)
            start = Path(tmp) / "start"
            return (os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]), shown.decode().replace("\r\n", "\n"),
                    start.read_text() if start.exists() else "")

    def test_an_untested_speaker_is_picked_confirmed_and_sent_to_the_ordinary_feed(self) -> None:
        """Its number, the word untested and a yes: then the ordinary feed, and the question at the end."""
        for type_, module in (("SoundTouch 20", "sm2"), ("SoundTouch 30", "sm2"), ("SoundTouch 30", "scm")):
            with self.subTest(type=type_, module=module):
                code, shown, start = self.run_it(type_, module, ["1", "untested", "y"], MODELS)
                self.assertEqual(code, 0, shown)
                self.assertEqual(start, '<swUpdateStart indexUrl="https://github.com/o/r/releases/download/v9.0.0/soundtouch"/>')
                self.assertIn("SoundTap has not been tested on this model yet", shown)
                self.assertLess(shown.index("Without an answer within 24 hours"), shown.index("Type untested"))
                self.assertIn("done, it runs SoundTap", shown)
                self.assertIn("answer whether its sound and network work", shown)

    def test_without_the_word_nothing_is_asked_of_an_untested_speaker(self) -> None:
        """Enter picks no untested speaker, and any answer but the word stops."""
        for answers in ([""], ["1", "y"], ["1", "preview"], ["1", "untested", "n"]):
            with self.subTest(answers=answers):
                code, shown, start = self.run_it("SoundTouch 30", "scm", answers, MODELS)
                self.assertEqual((code, start), (1, ""), shown)

    def test_a_release_that_does_not_have_the_model_yet_is_not_offered(self) -> None:
        """Between this page and the next release the speaker is left alone, with the reason."""
        code, shown, start = self.run_it("SoundTouch 20", "sm2", [], [d for d in MODELS if d not in UNTESTED_MODELS])
        self.assertEqual((code, start), (1, ""), shown)
        self.assertIn("the newest SoundTap release does not install on this model yet", shown)
        self.assertIn("None of these speakers can get SoundTap", shown)


@unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
class InstallPs1FollowTest(unittest.TestCase):
    """install.ps1's Find-Moved."""

    def test_finds_the_speaker_by_its_device_id(self) -> None:
        """The speaker with the remembered deviceID is found at its new address, and no other."""
        # The script runs inside & { }; dot-sourcing the same block keeps its functions.
        source = (INSTALLER / "install.ps1").read_text().replace("\n& {\n", "\n. {\n", 1)
        info, other = INFO.replace("'", "''"), OTHER.replace("'", "''")
        program = source + f"""
# A stand-in for HttpClient: GetStringAsync answers from a table, or fails as a dead address.
$fake = New-Object psobject
$fake | Add-Member ScriptMethod GetStringAsync {{
    param($url)
    $answers = @{{ 'http://{MOVED_TO}/api/info' = '{info}'; 'http://192.168.7.9/api/info' = '{other}' }}
    if ($answers.ContainsKey($url)) {{ return [System.Threading.Tasks.Task]::FromResult([string]$answers[$url]) }}
    [System.Threading.Tasks.Task]::FromException[string]([System.Net.Http.HttpRequestException]::new('no answer'))
}}
foreach ($id in '020000A1B230', '020000a1b230', '020000FFFFFF') {{
    Write-Output ("" + (Find-Moved $fake $id @('192.168.7')))
}}
"""
        out = subprocess.run(["pwsh", "-NoProfile", "-NonInteractive", "-Command", program],
                             cwd=ROOT, text=True, capture_output=True, check=False, timeout=120,
                             env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})
        self.assertEqual(out.returncode, 0, out.stdout + out.stderr)
        self.assertEqual(out.stdout.splitlines(), [MOVED_TO, MOVED_TO, ""])


@unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
class InstallPs1StatusTest(unittest.TestCase):
    """install.ps1 waits for the speaker's clock, and follows Bose's status like install.sh."""

    @staticmethod
    def run_ps(program: str, speaker: FakeSpeaker | None = None) -> subprocess.CompletedProcess[str]:
        """Run ``program`` with install.ps1's functions loaded (the script's own block, dot-sourced)."""
        source = (INSTALLER / "install.ps1").read_text().replace("\n& {\n", "\n. {\n", 1)
        env = {**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1", "SOUNDTAP_TICK": "1", "SOUNDTAP_GRACE": "3",
               "SOUNDTAP_GRACE_UNCONFIRMED": "2"}
        if speaker:
            env |= {"SOUNDTAP_STOCK_PORT": str(speaker.port), "SOUNDTAP_WEB_PORT": str(speaker.port)}
        return subprocess.run(["pwsh", "-NoProfile", "-NonInteractive", "-Command", source + "\n" + program],
                              cwd=ROOT, text=True, capture_output=True, check=False, timeout=180, env=env)

    def follow(self, speaker: FakeSpeaker, setup: str = "") -> subprocess.CompletedProcess[str]:
        """Run Wait-Install on the fake speaker for one minute at most."""
        return self.run_ps(f"""$ip = '127.0.0.1'
$waitMinutes = 1; $prefixes = @(); $ids = @{{ $ip = 'AABBCCDDEEFF' }}
$confirmed = @{{}}; $speakerFeed = @{{ $ip = 'https://example.test/feed' }}
Add-Type -AssemblyName System.Net.Http
$http = New-Object System.Net.Http.HttpClient
function Start-Process {{ }}
{setup}
"ok=$(Wait-Install @($ip))"
""", speaker)

    def test_progress_then_gone_then_soundtap_is_done(self) -> None:
        """Bose's state is shown as it changes, then the restart, then /api/version: done."""
        replies = [query("IDLE", 0), query("DOWNLOADING", 34), query("DOWNLOADING", 34), query("DOWNLOADING", 80),
                   query("INSTALLING", 20), query("COMPLETED", 100)]
        speaker = FakeSpeaker(replies, soundtap=True)
        self.addCleanup(speaker.close)
        out = self.follow(speaker).stdout
        for line in ("downloading 34%", "downloading 80%", "installing\n", "install finished, restarting",
                     "restarting into SoundTap", "done, it runs SoundTap"):
            self.assertIn(line, out)
        self.assertEqual(out.count("downloading 34%"), 1, "a line is shown when it changes")
        self.assertLess(out.index("restarting into SoundTap"), out.index("done, it runs SoundTap"))
        self.assertEqual(speaker.starts, [])

    def test_a_speaker_that_stays_idle_is_asked_again_once_then_fails_honestly(self) -> None:
        """Idle at 0 % forever: one more request, then the failure, with the GitHub hint."""
        speaker = FakeSpeaker([query("IDLE", 0)] * 100, start_status=500)
        self.addCleanup(speaker.close)
        out = self.follow(speaker).stdout
        self.assertIn("the install did not start", out)
        self.assertIn("did not start, also not after asking twice", out)
        self.assertIn("downloads SoundTap from GitHub over https", out)
        self.assertNotIn("done, it runs SoundTap", out)
        self.assertEqual(len(speaker.starts), 1, "one more try, no more")
        self.assertIn('<swUpdateStart indexUrl="https://example.test/feed"/>', speaker.starts[0])

    def test_idle_after_installing_is_a_restart_not_a_failure(self) -> None:
        """Bose's software may read idle in the gap before it dies: after installing that is the restart."""
        speaker = FakeSpeaker([query("INSTALLING", 100)] + [query("IDLE", 0)] * 6, soundtap=True)
        self.addCleanup(speaker.close)
        out = self.follow(speaker).stdout
        self.assertNotIn("stopped\n", out.replace("stopped answering", ""))
        self.assertIn("done, it runs SoundTap", out)
        self.assertIn("ok=True", out)

    def test_the_state_element_is_read_first(self) -> None:
        """A word of the reply that is not its state (a name) does not decide it."""
        speaker = FakeSpeaker(['<r name="installing checking"><state>IDLE</state></r>'] * 100, start_status=500)
        self.addCleanup(speaker.close)
        out = self.follow(speaker).stdout
        self.assertIn("the install did not start", out)
        self.assertNotIn("installing\n", out)
        self.assertIn("ok=False", out)

    def test_the_install_waits_for_the_speakers_clock(self) -> None:
        """A speaker at 2015 is waited for until its clock is within five minutes of this computer's."""
        speaker = FakeSpeaker([], clocks=[1436000000, 1436000010, int(time.time()) - 120])
        self.addCleanup(speaker.close)
        out = self.run_ps("$tick = 1; $clockWait = 60\n\"ok=$(Wait-Clock '127.0.0.1')\"", speaker).stdout
        self.assertIn("the speaker's clock is not set yet", out)
        self.assertIn("ok=True", out)

    def test_a_clock_that_stays_wrong_gives_up_with_advice(self) -> None:
        """A clock that never comes right ends the wait, says what to try, and fails."""
        speaker = FakeSpeaker([], clocks=[1436000000])
        self.addCleanup(speaker.close)
        out = self.run_ps("$tick = 1; $clockWait = 3\n\"ok=$(Wait-Clock '127.0.0.1')\"", speaker).stdout
        self.assertIn("still not set after", out)
        self.assertIn("Check that it has internet access", out)
        self.assertIn("ok=False", out)
        self.assertEqual(speaker.starts, [])

    def test_idle_after_progress_is_a_stopped_install(self) -> None:
        """Idle again after downloading: the install stopped, and it says so without asking again."""
        speaker = FakeSpeaker([query("DOWNLOADING", 30)] + [query("IDLE", 0)] * 100)
        self.addCleanup(speaker.close)
        out = self.follow(speaker).stdout
        self.assertIn("went back to idle: the install stopped", out)
        self.assertNotIn("asking again", out.lower())
        self.assertEqual(speaker.starts, [])


if __name__ == "__main__":
    unittest.main()
