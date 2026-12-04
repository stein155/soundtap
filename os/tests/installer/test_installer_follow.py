# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""After the install starts, install.sh and install.ps1 find a speaker that came back at another address.

They look for it by the deviceID stock reported. The scripts' own functions run against a
stubbed curl or HTTP client; no LAN access.
"""
import http.server
import os
import shutil
import stat
import subprocess
import tempfile
import threading
import time
import unittest
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
INSTALLER = ROOT / "docs/installer"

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

    def __init__(self, replies: list[str], *, start_status: int = 200, soundtap: bool = False) -> None:
        """Serve ``replies`` in turn; ``start_status`` answers swUpdateStart; ``soundtap`` answers /api/version at the end."""
        self.replies, self.queries, self.starts = list(replies), 0, []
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
                if self.path == "/swUpdateQuery":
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
                done = self.run_script(shell, speaker, ': >"$tmp/github.127.0.0.1"\nfollow_install 127.0.0.1')
                self.assertNotEqual(done.returncode, 0, done.stdout)
                self.assertIn("the install did not start", done.stdout)
                self.assertIn("did not start, also not after asking twice", done.stdout)
                self.assertNotIn("Installing", done.stdout)
                self.assertIn("cannot open while its clock is not set", done.stdout)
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

    def test_the_package_is_handed_over_from_this_computer(self) -> None:
        """serve_feed fetches the feed and the package and serves them over http, with the feed rewritten to that address."""
        package = b"SoundTap package " * 1000
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "up").mkdir()
            (root / "up/SoundTap-Core-1.stu").write_bytes(package)
            crc = zlib.crc32(package)
            index = ('<INDEX><DEVICE ID="0x0939"><HARDWARE><RELEASE REVISION="99" HTTPHOST="file://' + str(root) +
                     '" URLPATH="up" USBPATH="/up/Update.stu">\n<IMAGE SUBID="0" LENGTH="' + str(len(package)) +
                     f'" CRC="0x{crc:08x}" FILENAME="SoundTap-Core-1.stu"/></RELEASE></HARDWARE></DEVICE></INDEX>')
            (root / "index").write_text(index)
            for shell in self.shells():
                with self.subTest(shell=shell):
                    done = subprocess.run(
                        [shell, "-c", f""". docs/installer/install.sh
tmp=$(mktemp -d)
url=$(serve_feed file://{root}/index 127.0.0.1)
echo "$url"
curl -s "$url"
echo ---
curl -s "${{url%/feed}}/p/SoundTap-Core-1.stu" | cksum
echo ---
for path in / /p/ /orig /name /ok; do curl -s -o /dev/null -w '%{{http_code}} ' "${{url%/feed}}$path"; done
echo
echo ---
cleanup
curl -s -m 2 "$url" >/dev/null || echo stopped
"""], cwd=ROOT, text=True, capture_output=True, timeout=120, check=False,
                        env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})
                    url, rest = done.stdout.split("\n", 1)
                    served, checksum, codes, stopped = rest.split("---\n")
                    self.assertRegex(url, r"^http://127\.0\.0\.1:\d+/feed$", done.stdout + done.stderr)
                    self.assertIn(f'HTTPHOST="{url.removesuffix("/feed")}"', served)
                    self.assertIn('URLPATH="p"', served)
                    self.assertNotIn("file://", served)
                    self.assertIn("\n", served, "the feed keeps its lines")
                    self.assertEqual(checksum.split()[1], str(len(package)))
                    self.assertEqual(codes.split() + stopped.split(), ["404"] * 5 + ["stopped"], "only the feed and the package are served")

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

    def serve(self, shell: str, index_len: int, index_crc: int, package: bytes, python: str = "") -> subprocess.CompletedProcess[str]:
        """Run serve_feed on a feed that names ``package`` with the given length and CRC."""
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "up").mkdir()
            (root / "up/P.stu").write_bytes(package)
            (root / "index").write_text(
                f'<INDEX><DEVICE><HARDWARE><RELEASE HTTPHOST="file://{root}" URLPATH="up">\n'
                f'<IMAGE LENGTH="{index_len}" CRC="0x{index_crc:08x}" FILENAME="P.stu"/></RELEASE></HARDWARE></DEVICE></INDEX>')
            return subprocess.run([shell, "-c", f". docs/installer/install.sh\n{python}\ntmp=$(mktemp -d)\n"
                                   f'echo "url=[$(serve_feed file://{root}/index 127.0.0.1)]"'], cwd=ROOT, text=True,
                                  capture_output=True, timeout=60, check=False,
                                  env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})

    def test_a_package_that_does_not_match_the_feed_is_not_handed_over(self) -> None:
        """A wrong size or CRC gives no feed and the true reason; an unusable python3 gives no download at all."""
        package = b"x" * 5000
        crc = zlib.crc32(package)
        for shell in self.shells():
            with self.subTest(shell=shell):
                done = self.serve(shell, len(package) + 1, crc, package)
                self.assertIn("url=[]", done.stdout)
                self.assertIn("wrong size", done.stderr)
                done = self.serve(shell, len(package), crc ^ 1, package)
                self.assertIn("url=[]", done.stdout)
                self.assertIn("damaged", done.stderr)
                self.assertNotIn("wrong size", done.stderr)
                # A python3 that fails (the macOS stub) or is too old: nothing is downloaded, and it says python3.
                done = self.serve(shell, len(package), crc, package, python="python3() { return 1; }")
                self.assertIn("url=[]", done.stdout)
                self.assertIn("python3 3.7 or newer is missing", done.stderr)
                self.assertNotIn("Downloading", done.stderr)
                self.assertNotIn("damaged", done.stderr)

    def test_the_web_server_stops_with_the_script_that_started_it(self) -> None:
        """When that script ends without cleaning up (kill -9, a lost ssh session), the server stops by itself."""
        package = b"y" * 3000
        for shell in self.shells():
            with self.subTest(shell=shell):
                done = self.serve(shell, len(package), zlib.crc32(package), package)
                url = done.stdout.split("[", 1)[1].split("]")[0]
                self.assertRegex(url, r"^http://127\.0\.0\.1:\d+/feed$", done.stdout + done.stderr)
                time.sleep(3)
                refused = subprocess.run(["curl", "-s", "-m", "2", url], capture_output=True, check=False)
                self.assertNotEqual(refused.returncode, 0, "the server outlived its script")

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
                self.assertNotIn("while its clock is not set", done.stdout, "only a speaker sent to GitHub gets that hint")
                self.assertEqual(len(speaker.starts), 1)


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


class FeedHost:
    """A web server on 127.0.0.1 serving /feed (an index naming one package) and the package at /up/."""

    def __init__(self, package: bytes, *, crc: int | None = None) -> None:
        """Serve ``package`` with an index that names its CRC (``crc`` if given, else the true one)."""
        self.package = package
        host = self
        crc = zlib.crc32(package) if crc is None else crc

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args: object) -> None:
                pass

            def do_GET(self) -> None:
                if self.path == "/feed":
                    body = (f'<INDEX><DEVICE ID="0x0939"><HARDWARE><RELEASE REVISION="99" HTTPHOST="http://127.0.0.1:{host.port}"'
                            f' URLPATH="up" USBPATH="/up/Update.stu">\n<IMAGE SUBID="0" LENGTH="{len(package)}" CRC="0x{crc:08x}"'
                            f' FILENAME="SoundTap-Core-1.stu"/></RELEASE></HARDWARE></DEVICE></INDEX>').encode()
                elif self.path == "/up/SoundTap-Core-1.stu":
                    body = package
                else:
                    self.send_error(404)
                    return
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def close(self) -> None:
        """Stop serving."""
        self.server.shutdown()
        self.server.server_close()


@unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
class InstallPs1StatusTest(unittest.TestCase):
    """install.ps1 hands the package over from this computer, and follows Bose's status like install.sh."""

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

    def test_the_package_is_handed_over_from_this_computer(self) -> None:
        """Start-Feed serves the feed (rewritten to this computer) and the package, nothing else, and stops with the script."""
        package = b"SoundTap package " * 5000
        host = FeedHost(package)
        self.addCleanup(host.close)
        done = self.run_ps(f"""$url = Start-Feed 'http://127.0.0.1:{host.port}/feed' '127.0.0.1'
$url
$base = $url -replace '/feed$', ''
(Invoke-WebRequest -UseBasicParsing $url).Content
'---'
(Invoke-WebRequest -UseBasicParsing "$base/p/SoundTap-Core-1.stu").RawContentLength
'---'
foreach ($path in '/', '/p/', '/p/other', '/feed/x', '/up/SoundTap-Core-1.stu') {{
    try {{ $null = Invoke-WebRequest -UseBasicParsing "$base$path"; '200' }} catch {{ [string][int]$_.Exception.Response.StatusCode }}
}}
'---'
foreach ($c in $script:cleanups) {{ & $c }}
try {{ $null = Invoke-WebRequest -UseBasicParsing -TimeoutSec 3 $url; 'still up' }} catch {{ 'stopped' }}
""")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        _progress, url, rest = done.stdout.split("\n", 2)
        self.assertIn("Downloading SoundTap-Core-1.stu", _progress)
        served, size, codes, stopped = rest.split("---\n")
        self.assertRegex(url, r"^http://127\.0\.0\.1:\d+/feed$", done.stdout)
        self.assertIn(f'HTTPHOST="{url.removesuffix("/feed")}"', served)
        self.assertIn('URLPATH="p"', served)
        self.assertNotIn(f":{host.port}", served)
        self.assertEqual(size.strip(), str(len(package)))
        self.assertEqual(codes.split(), ["404"] * 5, "only the feed and the package are served")
        self.assertEqual(stopped.strip(), "stopped")

    def test_a_package_that_does_not_match_the_feed_is_not_handed_over(self) -> None:
        """A wrong CRC gives no feed and says why; the speaker is then sent to the feed on GitHub."""
        package = b"x" * 5000
        host = FeedHost(package, crc=zlib.crc32(package) ^ 1)
        self.addCleanup(host.close)
        done = self.run_ps(f"""$url = Start-Feed 'http://127.0.0.1:{host.port}/feed' '127.0.0.1'
"url=[$url]"
""")
        self.assertIn("url=[]", done.stdout, done.stdout + done.stderr)
        self.assertIn("damaged", done.stdout)

    def follow(self, speaker: FakeSpeaker, setup: str = "") -> subprocess.CompletedProcess[str]:
        """Run Wait-Install on the fake speaker for one minute at most."""
        return self.run_ps(f"""$ip = '127.0.0.1'
$waitMinutes = 1; $prefixes = @(); $ids = @{{ $ip = 'AABBCCDDEEFF' }}
$confirmed = @{{}}; $github = @{{}}; $speakerFeed = @{{ $ip = 'http://127.0.0.1/feed' }}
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
        """Idle at 0 % forever: one more request, then the failure, with the GitHub hint when it was sent there."""
        speaker = FakeSpeaker([query("IDLE", 0)] * 100, start_status=500)
        self.addCleanup(speaker.close)
        out = self.follow(speaker, "$github[$ip] = $true").stdout
        self.assertIn("the install did not start", out)
        self.assertIn("did not start, also not after asking twice", out)
        self.assertIn("cannot fetch from GitHub over https", out)
        self.assertNotIn("done, it runs SoundTap", out)
        self.assertEqual(len(speaker.starts), 1, "one more try, no more")
        self.assertIn('<swUpdateStart indexUrl="http://127.0.0.1/feed"/>', speaker.starts[0])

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
