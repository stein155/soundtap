# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""docs/installer/versions.json is the one table of models every installer applies.

install.sh and install.ps1 run here against the cases the table itself yields (each
model under any Bose software version, the unsupported models, an unknown one) and must give the
same verdict as the reference below, with the same words. No installer checks the version.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from collections.abc import Mapping
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools/release"))
import feed_check  # noqa: E402
from mock_update_server import MODELS, UNTESTED_MODELS, build_index  # noqa: E402

INSTALLER = ROOT / "docs/installer"
TABLE_TEXT = (INSTALLER / "versions.json").read_text()
TABLE = json.loads(TABLE_TEXT)

# CI's runner step (build-stu.yml) sets this. `make test-python`'s image has neither PowerShell
# nor Docker, so there the cases that need one skip; on the runner a missing tool is an error.
ON_RUNNER = os.environ.get("SOUNDTAP_RUNNER_TESTS") == "1"
if ON_RUNNER and not (shutil.which("pwsh") and shutil.which("docker")):
    msg = "SOUNDTAP_RUNNER_TESTS=1 and pwsh or docker is missing: install.ps1's cases and the page's would skip"
    raise RuntimeError(msg)

# Opens the installer page (argv: its directory) in Chromium with the release lookup answered
# three ways, picks the first supported and the first preview model, and prints what step 4 offers.
PAGE_DRIVER = """\
import { chromium } from 'playwright';

const site = process.argv[2];
const asset = (name) => ({ name, size: 5e7, browser_download_url: 'https://downloads.test/' + name });
const releases = (preview) => [{ tag_name: 'v9.9.9', published_at: '2026-01-01T00:00:00Z',
  assets: [asset('SoundTap-9.9.9.stu'), ...(preview ? [asset('SoundTap-9.9.9-preview.stu')] : [])] }];
const browser = await chromium.launch();
const seen = {};
for (const lookup of ['found', 'no preview package', 'failed']) {
  const page = await browser.newPage();
  await page.route('**/*', (route) => {
    const url = new URL(route.request().url());
    if (url.hostname === 'api.github.com') {
      return lookup === 'failed' ? route.abort() : route.fulfill({ json: releases(lookup === 'found') });
    }
    if (url.hostname !== 'installer.test') return route.abort();
    return route.fulfill({ path: site + url.pathname + (url.pathname.endsWith('/') ? 'index.html' : '') })
      .catch(() => route.fulfill({ status: 404 }));
  });
  await page.goto('http://installer.test/');
  await page.locator('#agree').check();
  await page.locator('#startButton').click();
  await page.locator('#release a').first().waitFor({ state: 'attached' });
  seen[lookup] = {};
  for (const pick of ['s0', 'p0']) {
    await page.locator(`label:has(input[name="pick"][value="${pick}"])`).click();
    seen[lookup][pick] = await page.evaluate(() => ({
      link: (document.querySelector('#release a.button') || {}).href || '',
      sameFile: !document.getElementById('sameFile').hidden,
      check: document.getElementById('checkCmd').textContent,
    }));
  }
  await page.close();
}
await browser.close();
console.log(JSON.stringify(seen));
"""


def matches(rule: Mapping[str, object], type_: str, module: str) -> bool:
    """Return whether a table rule matches the device type and module type."""
    return ((not rule.get("type") or type_ == rule["type"])
            and (not rule.get("typeContains") or rule["typeContains"] in type_)
            and (not rule.get("moduleType") or module == rule["moduleType"]))


PREVIEW = TABLE.get("preview", [])
UNTESTED = TABLE.get("untested", [])


def reference(type_: str, module: str, _software: str = "") -> tuple[str, dict[str, object] | None]:
    """Return the reference (status, rule) for a speaker.

    Unsupported rules first, then the preview ones, the untested ones and the supported ones, else
    unknown. A preview is "preview" and an untested model "untested": installable once its owner
    confirms it. The Bose software version never counts.
    """
    for rule in TABLE["unsupported"]:
        if matches(rule, type_, module):
            return "no", rule
    for rule in PREVIEW + UNTESTED + TABLE["supported"]:
        if matches(rule, type_, module):
            return next((mark for mark in ("preview", "untested") if rule.get(mark)), "ok"), rule
    return "no", None


def device_type(rule: Mapping[str, object]) -> str:
    """Return the device type a speaker matching ``rule`` reports."""
    return rule.get("type") or "SoundTouch " + rule["typeContains"] + " Adapter"


def cases() -> list[tuple[str, str, str]]:
    """Return (type, moduleType, softwareVersion) per model, from the table alone.

    The versions, old, new, unreadable and none, show that the version does not change the
    verdict.
    """
    out = []
    for rule in PREVIEW + UNTESTED + TABLE["supported"]:
        t, m = device_type(rule), rule.get("moduleType", "")
        out.extend((t, m, version) for version in (
            "27.0.6.46330.5043500 epdbuild.trunk.hepdswbld04.2022-08-04T11:20:29",
            "1.0.0", "99.0.0", "", "unknown"))
    for rule in TABLE["unsupported"]:
        out.extend((device_type(rule), rule.get("moduleType", ""), version) for version in ("99.0.0", "1.0.0"))
    out.append(("Some Other Speaker", "", "99.0.0"))
    return out


CASES = cases()


class TableTest(unittest.TestCase):
    """The shape of docs/installer/versions.json and the verdicts it yields."""

    def test_rules_are_complete_and_one_per_line(self) -> None:
        """Every rule is complete and sits on one line of the file.

        The file's layout is install.sh's input format (it reads one rule per line),
        so the layout itself is checked as text.
        """
        for rule in TABLE["supported"] + PREVIEW + UNTESTED + TABLE["unsupported"]:
            self.assertTrue(rule.get("model"), rule)
            self.assertTrue(rule.get("type") or rule.get("typeContains"), rule)
            line = json.dumps(rule, separators=(", ", ": "))
            self.assertIn(line, TABLE_TEXT, "install.sh reads one rule per line")
        for rule in TABLE["supported"] + PREVIEW + UNTESTED + TABLE["unsupported"]:
            self.assertNotIn("minimum", rule, "no installer checks the Bose software version")
        for rule in PREVIEW:
            self.assertIs(rule.get("preview"), expr2=True, msg='install.sh tells previews apart by "preview": true')
            self.assertNotIn("supported", rule)
            self.assertNotIn("untested", rule)
        for rule in UNTESTED:
            self.assertIs(rule.get("untested"), expr2=True, msg='install.sh tells untested rules apart by "untested": true')
            self.assertNotIn("supported", rule)
            self.assertNotIn("preview", rule)
        for rule in TABLE["supported"]:
            self.assertIs(rule.get("supported"), expr2=True,
                          msg='install.sh tells supported rules apart by "supported": true')
            self.assertNotIn("preview", rule)
            self.assertNotIn("untested", rule)
        for rule in TABLE["unsupported"]:
            for mark in ("supported", "preview", "untested"):
                self.assertNotIn(mark, rule)

    def test_the_links_to_one_speaker_pick_a_model_of_the_table(self) -> None:
        """Every ?model= of the README and the website is one the installer knows, by a rule's name.

        The SoundTouch 30 has a rule per series, so its link names the start of both.
        """
        page = (ROOT / "docs/installer/index.html").read_text()
        block = page.partition("const LINKED = {")[2].partition("};")[0]
        linked = dict(re.findall(r"'([\w-]+)': '([^']+)'", block))
        models = [rule["model"] for rule in TABLE["supported"] + UNTESTED + PREVIEW]
        for slug, name in linked.items():
            with self.subTest(slug=slug):
                if slug == "st30":
                    self.assertGreater(sum(m.startswith(name + " ") for m in models), 1)
                else:
                    self.assertIn(name, models)
        readme = set(re.findall(r"installer/\?model=([\w-]+)", (ROOT / "README.md").read_text()))
        home = (ROOT / "docs/overrides/home.html").read_text()
        shelf = set(re.findall(r'\("([\w-]+)", ', home.partition("set shelf = [")[2].partition("] %}")[0]))
        self.assertTrue(shelf)
        self.assertEqual(readme, set(linked))
        self.assertLessEqual(shelf, set(linked))

    @unittest.skipUnless(ON_RUNNER, "drives the page in the Playwright image: needs Docker and the network, CI's runner step")
    def test_a_preview_model_is_offered_the_preview_package(self) -> None:
        """The upload route gives a preview model the package that installs on it (ADR 0133).

        The ordinary package refuses a preview, so the page neither offers it there nor says
        that one file works on every model. The page runs in the Chromium of the Makefile's
        PLAYWRIGHT_IMAGE, as `make test-e2e` runs the web UI.
        """
        self.assertTrue(PREVIEW)
        image = re.search(r"^PLAYWRIGHT_IMAGE := (\S+:v([\d.]+)-\S+)$", (ROOT / "Makefile").read_text(), re.MULTILINE)
        with tempfile.TemporaryDirectory() as tmp:
            Path(tmp).chmod(0o755)
            (Path(tmp) / "drive.mjs").write_text(PAGE_DRIVER)
            out = subprocess.run(
                ["docker", "run", "--rm", "--init", "--ipc=host", "--user", f"{os.getuid()}:{os.getgid()}", "--env", "HOME=/tmp",
                 "--env", "npm_config_update_notifier=false", "--volume", f"{INSTALLER}:/site:ro", "--volume", f"{tmp}:/drive:ro",
                 image.group(1), "sh", "-euc", "mkdir /tmp/w && cd /tmp/w && "
                 f"npm i --no-audit --no-fund playwright@{image.group(2)} >/dev/null 2>&1 && cp /drive/drive.mjs . && node drive.mjs /site"],
                text=True, capture_output=True, check=False, timeout=600)
        self.assertEqual(out.returncode, 0, out.stdout + out.stderr)
        seen = json.loads(out.stdout)
        ordinary, preview = seen["found"]["s0"], seen["found"]["p0"]
        self.assertEqual(ordinary["link"], "https://downloads.test/SoundTap-9.9.9.stu")
        self.assertTrue(ordinary["sameFile"])
        self.assertEqual(preview["link"], "https://downloads.test/SoundTap-9.9.9-preview.stu")
        self.assertIn("sha256sum SoundTap-9.9.9-preview.stu ", preview["check"])
        # The system's name stands clear of every command, however long the file's name, and in one column.
        for offered in (ordinary, preview):
            lines = offered["check"].splitlines()
            self.assertEqual([line.split("  # ")[-1] for line in lines], ["macOS", "Linux", "Windows"], lines)
            self.assertEqual(len({line.index("#") for line in lines}), 1, lines)
        self.assertFalse(preview["sameFile"])
        # Also when the lookup failed, or the release has no preview package: the file the page then names is the preview's.
        for lookup in ("no preview package", "failed"):
            with self.subTest(lookup=lookup):
                preview = seen[lookup]["p0"]
                self.assertEqual(preview["link"], "")
                self.assertIn("sha256sum SoundTap-X.Y.Z-preview.stu ", preview["check"])
                self.assertFalse(preview["sameFile"])
        self.assertEqual(seen["no preview package"]["s0"]["link"], ordinary["link"])
        self.assertEqual(seen["failed"]["s0"]["link"], "")
        self.assertIn("sha256sum SoundTap-X.Y.Z.stu ", seen["failed"]["s0"]["check"])

    def test_the_untested_models_are_the_boards_marked_so(self) -> None:
        """The untested rules are os/models.json's untested boards, and no other list has one of them."""
        variants = json.loads((ROOT / "os/models.json").read_text())["variants"].values()
        boards = {(v["product"], v["module_type"]) for v in variants if v.get("untested")}
        self.assertEqual(boards, {("SoundTouch 20", "sm2"), ("SoundTouch 30", "sm2"), ("SoundTouch 30", "scm")})
        self.assertEqual(len(UNTESTED), len(boards))
        for type_, module in boards:
            self.assertEqual(reference(type_, module)[0], "untested", (type_, module))

    def test_an_untested_rule_names_its_device_and_the_last_release_without_it(self) -> None:
        """The feed lists every untested model by the rule's device, from the release after the rule's."""
        for rule in UNTESTED:
            with self.subTest(rule["model"]):
                self.assertEqual(dict(UNTESTED_MODELS).get(rule["device"]), rule["type"])
                self.assertEqual(rule["after"], feed_check.LAST_WITHOUT_UNTESTED)
        self.assertEqual({rule["device"] for rule in UNTESTED}, set(dict(UNTESTED_MODELS)))

    def test_series_iii_is_untested(self) -> None:
        """An SM2 SoundTouch 20 (Series III) is untested; the SCM one and the ST10 are supported."""
        self.assertEqual(reference("SoundTouch 20", "sm2")[0], "untested")
        self.assertEqual(reference("SoundTouch 20", "scm")[0], "ok")
        self.assertEqual(reference("SoundTouch 10", "sm2")[0], "ok")

    def test_the_lifestyle_module_is_never_offered(self) -> None:
        """No installer offers the Lifestyle 600/650 module.

        The Lifestyle 600/650 module (bardeen, sm2) has no way back: no installer offers it,
        under any name that says Lifestyle. An SM2 Lifestyle adapter (lisa2) looks the same to
        the installers, so only the SCM adapter is a preview.
        """
        for type_ in ("Lifestyle", "Lifestyle 650", "Lifestyle 600"):
            for version in ("27.0.6", "99.0.0"):
                self.assertEqual(reference(type_, "sm2", version)[0], "no", type_)
        self.assertEqual(reference("Lifestyle", "scm", "27.0.6")[0], "preview")
        self.assertEqual(reference("Lifestyle", "", "27.0.6")[0], "no")
        for rule in PREVIEW + UNTESTED + TABLE["supported"]:
            if "Lifestyle" in (rule.get("type") or rule.get("typeContains") or ""):
                self.assertEqual(rule.get("moduleType"), "scm", rule)
                self.assertNotRegex(rule["model"], r"600|650|module", rule)

    def test_every_model_with_the_network_chip_gets_the_longer_wait(self) -> None:
        """Both scripts wait longer for each model whose network chip the first start rewrites."""
        variants = json.loads((ROOT / "os/models.json").read_text())["variants"].values()
        # The adapter reports the product it is in; its owner is told no time.
        chip = {v["product"] for v in variants if v["module_type"] == "scm"} - {"SoundTouch adapter"}
        for name, line in (("install.sh", r"^\t\t(.*)\) st20=1 ;;$"), ("install.ps1", r"-cin (.*)\) \{ \$st20 = ")):
            with self.subTest(name):
                found = re.search(line, (INSTALLER / name).read_text(), re.MULTILINE)
                self.assertEqual(set(re.findall(r"""["']([^"']+)["']""", found.group(1))), chip)

    def test_install_guide_lists_the_supported_models(self) -> None:
        """The guide is prose for people; comparing its table's models with the file is the check."""
        guide = (ROOT / "docs/owners/install.md").read_text()
        rows = re.search(r"\| Model \| Oldest Bose software to install from \|\n\| --- \| --- \|\n((?:\|.*\n)+)",
                         guide)
        self.assertIsNotNone(rows, "docs/owners/install.md lost its table of the oldest Bose software per model")
        listed = [row.strip("|").split("|")[0].strip() for row in rows.group(1).splitlines()]
        self.assertEqual(listed, [r["model"] for r in TABLE["supported"]])


class InstallersAgreeTest(unittest.TestCase):
    """install.sh and install.ps1 give the reference verdict for every case."""

    def check(self, name: str, got: list[tuple[str, ...]]) -> None:
        """Check that an installer's (status, note) per case agrees with the reference."""
        self.assertEqual(len(got), len(CASES), got)
        for case, (status, note) in zip(CASES, got, strict=False):
            want, rule = reference(*case)
            self.assertEqual(status, want, f"{name}: {case}: {note}")
            if want == "no":
                self.assertRegex(note, r"(?i)not supported", f"{name}: {case}")
                self.assertNotIn("update Bose", note, f"{name}: {case}")
                if rule:
                    self.assertIn(rule["model"], note, f"{name}: {case}")
            if want == "preview":
                self.assertIn("preview", note.lower(), f"{name}: {case}")
                self.assertIn(rule["model"], note, f"{name}: {case}")
            if want == "untested":
                self.assertIn("SoundTap has not been tested on this model yet", note, f"{name}: {case}")
                self.assertIn(rule["model"], note, f"{name}: {case}")
            self.assertNotIn("update Bose", note, f"{name}: {case}")

    def test_install_sh(self) -> None:
        """install.sh agrees with the reference for every case, under sh and dash."""
        script = r"""
. docs/installer/install.sh
table=$(cat docs/installer/versions.json)
while IFS='|' read -r t m v; do
	classify "$table" "$t" "$m" "$v"
	printf '%s|%s\n' "$status" "$note"
done
"""
        lines = "".join(f"{t}|{m}|{v}\n" for t, m, v in CASES)
        for shell in ("sh", "dash"):  # macOS sh is bash; Debian sh is dash
            if not shutil.which(shell):
                continue
            with self.subTest(shell=shell):
                out = subprocess.run([shutil.which(shell), "-c", script], cwd=ROOT, input=lines,
                                     text=True, capture_output=True, check=True,
                                     env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})
                self.check(shell, [tuple(line.split("|", 1)) for line in out.stdout.splitlines()])

    @unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
    def test_install_ps1_takes_the_feeds_of_the_newest_release(self) -> None:
        """install.ps1 picks the same release as install.sh (see there)."""
        source = (INSTALLER / "install.ps1").read_text().replace("\n& {\n", "\n. {\n", 1)
        for releases, tag in RELEASE_CASES:
            with self.subTest(tag=tag), tempfile.TemporaryDirectory() as tmp:
                for n, page in enumerate([*pages(releases), []], 1):
                    (Path(tmp) / f"page{n}.json").write_text(json.dumps(page))
                program = source + ("\nfunction Invoke-RestMethod { param($Uri, $TimeoutSec, $Headers) "
                                    "$n = [regex]::Match($Uri, '[?&]page=(\\d+)').Groups[1].Value; "
                                    '$f = Join-Path $env:RELEASES "page$n.json"; '
                                    "if (Test-Path $f) { ,@(Get-Content -Raw $f | ConvertFrom-Json) } else { ,@() } }\n"
                                    "$latest = Get-ReleaseFeeds\n"
                                    "if ($latest) { Write-Output $latest.Feed; Write-Output $latest.Preview } else { Write-Output 'none' }\n")
                out = subprocess.run(["pwsh", "-NoProfile", "-NonInteractive", "-Command", program],
                                     cwd=ROOT, text=True, capture_output=True, check=False,
                                     env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1",
                                          "RELEASES": tmp})
                self.assertEqual(out.returncode, 0, out.stdout + out.stderr)
                want = [f"{RELEASE_BASE}{tag}/soundtouch", f"{RELEASE_BASE}{tag}/soundtouch-preview"] if tag else ["none"]
                self.assertEqual(out.stdout.split(), want)

    @unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
    def test_install_ps1(self) -> None:
        """install.ps1 agrees with the reference for every case.

        The script runs inside & { }; dot-sourcing the same block keeps its functions.
        """
        source = (INSTALLER / "install.ps1").read_text().replace("\n& {\n", "\n. {\n", 1)
        program = source + r"""
$table = Get-Content -Raw docs/installer/versions.json | ConvertFrom-Json
foreach ($line in [Console]::In.ReadToEnd().Split("`n")) {
    if (-not $line) { continue }
    $t, $m, $v = $line.Split('|')
    $r = Get-Verdict $table $t $m
    Write-Output "$($r.Status)|$($r.Note)"
}
"""
        lines = "".join(f"{t}|{m}|{v}\n" for t, m, v in CASES)
        out = subprocess.run(["pwsh", "-NoProfile", "-NonInteractive", "-Command", program],
                             cwd=ROOT, input=lines, text=True, capture_output=True, check=False,
                             env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})
        self.assertEqual(out.returncode, 0, out.stdout + out.stderr)
        self.check("install.ps1", [tuple(line.split("|", 1)) for line in out.stdout.splitlines()])


FEED = "https://raw.githubusercontent.com/stein155/soundtap/main/updates/soundtouch"
PREVIEW_FEED = FEED + "-preview"


# The installers' list of found speakers (n|ip|name|type|status), and the feed each gets.
LISTED = ("1|192.168.1.10|Kitchen|SoundTouch 10|ok\n"
          "2|192.168.1.11|Bedroom|SoundTouch Portable|preview\n"
          "3|192.168.1.110|Den|SoundTouch 30|no\n"
          "4|192.168.1.1|Hall|SoundTouch 300|ok\n"
          "5|192.168.1.12|Attic|SoundTouch 20|untested\n")
WANT_FEEDS = {"192.168.1.10": FEED, "192.168.1.11": PREVIEW_FEED, "192.168.1.110": FEED,
              "192.168.1.1": FEED, "192.168.1.12": FEED}


RELEASE_BASE = "https://github.com/stein155/soundtap/releases/download/"


def rel(tag: str, **extra: object) -> dict[str, object]:
    """One entry of GitHub's release list, with the feed assets unless assets says otherwise."""
    assets = [{"name": n, "browser_download_url": f"{RELEASE_BASE}{tag}/{n}"}
              for n in ("SoundTap.stu", "soundtouch", "soundtouch-preview")]
    return {"tag_name": tag, "draft": False, "body": "notes", "assets": assets, **extra}


# GitHub's release list, and the release whose feeds an installer takes (None: the files on main).
RELEASE_CASES = [
    ([rel("os-v0.1.0-alpha.9"), rel("os-v0.1.0-alpha.16"), rel("app-v0.1.0-alpha.20")],
     "os-v0.1.0-alpha.16"),
    ([rel("os-v0.1.0-alpha.20"), rel("os-v0.1.9"), rel("os-v0.1.10"),
      rel("os-v0.2.0", body="Withdrawn: bad"), rel("os-v0.3.0", draft=True)], "os-v0.1.10"),
    ([rel("os-v0.1.0-alpha.15", assets=[])], None),
    # A stable release without the feeds (made before they were assets) leaves the files on main,
    # whatever alpha has them.
    ([rel("os-v0.1.0-alpha.15"), rel("os-v0.1.5", assets=[])], None),
    # A stable release older than a page of alphas is still found, on the second page.
    ([rel(f"os-v0.1.0-alpha.{n}") for n in range(120, 0, -1)] + [rel("os-v0.1.5")], "os-v0.1.5"),
    # Tags are v<version> after the 0.1.0-alpha.22 bridge, os-v<version> up to it.
    ([rel("v0.1.0-alpha.23"), rel("os-v0.1.0-alpha.22")], "v0.1.0-alpha.23"),
    ([rel("os-v0.1.0-alpha.24"), rel("v0.1.0"), rel("os-v0.1.0-alpha.22")], "v0.1.0"),
]


def pages(releases: list[dict[str, object]]) -> list[list[dict[str, object]]]:
    """GitHub's release list as the pages of 100 an installer asks for."""
    return [releases[i:i + 100] for i in range(0, len(releases), 100)]


def feed(devices: list[tuple[str, str]]) -> str:
    """Return the feed a release offers these devices, as the release steps write it."""
    with tempfile.TemporaryDirectory() as tmp:
        package = Path(tmp) / "SoundTap.stu"
        package.write_bytes(b"package")
        return build_index(package, devices, "99.0.0.1.1", "https://github.com", "o/r/releases/download/v1").decode()


# What the newest release's ordinary feed answers, and whether an untested speaker is offered then
# (None: the feed cannot be read), with a word of what the owner reads.
RELEASE_FEEDS = [
    (feed(MODELS), "untested", "has not been tested"),
    (feed([d for d in MODELS if d not in UNTESTED_MODELS]), "no", "does not install on this model yet"),
    ("<html>sign in to this network</html>", "no", "could not read"),
    (None, "no", "could not read"),
]


class ReleaseTakesItTest(unittest.TestCase):
    """An untested speaker is offered only when the newest release's feed lists its device.

    The site is published from main and may be ahead of the release: a package from before
    ADR 0146 refuses these boards.
    """

    def test_install_sh(self) -> None:
        """install.sh leaves an untested speaker out, and says why, while the release does not have it."""
        script = r"""
. docs/installer/install.sh
curl() { [ -n "$FEED_FILE" ] || return 22; cat "$FEED_FILE"; }
table=$(cat docs/installer/versions.json)
while IFS='|' read -r t m; do
	classify "$table" "$t" "$m"
	check_release https://example.test/soundtouch
	printf '%s|%s\n' "$status" "$note"
done
"""
        speakers = [(rule["type"], rule.get("moduleType", "scm")) for rule in UNTESTED]
        lines = "".join(f"{t}|{m}\n" for t, m in [*speakers, ("SoundTouch 10", "sm2")])
        for shell in ("sh", "dash"):
            if not shutil.which(shell):
                continue
            for text, status, words in RELEASE_FEEDS:
                with self.subTest(shell=shell, words=words), tempfile.TemporaryDirectory() as tmp:
                    file = Path(tmp) / "feed"
                    file.write_text(text or "")
                    out = subprocess.run([shutil.which(shell), "-c", script], cwd=ROOT, input=lines, text=True,
                                         capture_output=True, check=True,
                                         env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1",
                                              "FEED_FILE": str(file) if text else ""})
                    *untested, tested = out.stdout.splitlines()
                    self.assertEqual(len(untested), len(UNTESTED), out.stdout)
                    for line, rule in zip(untested, UNTESTED, strict=True):
                        self.assertTrue(line.startswith(f"{status}|  ({rule['model']}: "), line)
                        self.assertIn(words, line)
                    self.assertEqual(tested, "ok|", "a tested model does not depend on it")

    @unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
    def test_install_ps1(self) -> None:
        """install.ps1 does the same."""
        source = (INSTALLER / "install.ps1").read_text().replace("\n& {\n", "\n. {\n", 1)
        program = source + r"""
function Invoke-WebRequest {
    param([switch]$UseBasicParsing, $TimeoutSec, $Uri)
    if (-not $env:FEED_FILE) { throw 'no answer' }
    [pscustomobject]@{ RawContentStream = [IO.MemoryStream]::new([IO.File]::ReadAllBytes($env:FEED_FILE)) }
}
$table = Get-Content -Raw docs/installer/versions.json | ConvertFrom-Json
foreach ($line in [Console]::In.ReadToEnd().Split("`n")) {
    if (-not $line) { continue }
    $t, $m = $line.Split('|')
    $r = Confirm-Release (Get-Verdict $table $t $m) 'https://example.test/soundtouch'
    Write-Output "$($r.Status)|$($r.Note)"
}
"""
        lines = "".join(f"{rule['type']}|{rule.get('moduleType', 'scm')}\n" for rule in UNTESTED) + "SoundTouch 10|sm2\n"
        for text, status, words in RELEASE_FEEDS:
            with self.subTest(words=words), tempfile.TemporaryDirectory() as tmp:
                file = Path(tmp) / "feed"
                file.write_text(text or "")
                out = subprocess.run(["pwsh", "-NoProfile", "-NonInteractive", "-Command", program], cwd=ROOT,
                                     input=lines, text=True, capture_output=True, check=False,
                                     env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1",
                                          "FEED_FILE": str(file) if text else ""})
                self.assertEqual(out.returncode, 0, out.stdout + out.stderr)
                *untested, tested = out.stdout.splitlines()
                for line, rule in zip(untested, UNTESTED, strict=True):
                    self.assertTrue(line.startswith(f"{status}|  ({rule['model']}: "), line)
                    self.assertIn(words, line)
                self.assertEqual(tested, "ok|")


class FeedTest(unittest.TestCase):
    """Each installer sends a preview speaker to the preview feed and every other to the supported one.

    ADR 0133: a preview installs only from the preview package, so a speaker whose verdict
    is preview, picked and confirmed, is sent to the preview feed; every other one, an untested
    one too (ADR 0146), to the ordinary feed.
    """

    def test_every_installer_names_both_feeds(self) -> None:
        """Every installer names both the supported and the preview feed."""
        for name in ("install.sh", "install.ps1"):
            text = (INSTALLER / name).read_text()
            self.assertIn(f"'{FEED}'", text, name)
            self.assertIn(f"'{PREVIEW_FEED}'", text, name)

    def test_install_sh(self) -> None:
        """install.sh picks the preview feed for a preview speaker only."""
        script = r"""
. docs/installer/install.sh
for ip in 192.168.1.10 192.168.1.11 192.168.1.110 192.168.1.1 192.168.1.12; do
	printf '%s|%s\n' "$ip" "$(feed_for "$ip" "$LIST")"
done
"""
        for shell in ("sh", "dash"):
            if not shutil.which(shell):
                continue
            with self.subTest(shell=shell), tempfile.TemporaryDirectory() as tmp:
                listed = Path(tmp) / "list"
                listed.write_text(LISTED)
                out = subprocess.run([shutil.which(shell), "-c", script], cwd=ROOT, text=True,
                                     capture_output=True, check=True,
                                     env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1",
                                          "LIST": str(listed)})
                self.assertEqual(dict(line.split("|", 1) for line in out.stdout.splitlines()), WANT_FEEDS)

    def test_install_sh_keeps_a_name_with_the_separator_in_its_field(self) -> None:
        """A speaker named with a | keeps its status and its feed: | separates the list's fields."""
        script = r"""
. docs/installer/install.sh
xml='<info deviceID="AABBCCDDEEFF"><name>Living | Kitchen</name><type>SoundTouch 20</type></info>'
printf '%s|%s|%s|%s|%s\n' 1 192.168.1.11 "$(tag name "$xml")" "$(tag type "$xml")" preview >"$LIST"
cut -d'|' -f5 "$LIST"
feed_for 192.168.1.11 "$LIST"
"""
        for shell in ("sh", "dash"):
            if not shutil.which(shell):
                continue
            with self.subTest(shell=shell), tempfile.TemporaryDirectory() as tmp:
                out = subprocess.run([shutil.which(shell), "-c", script], cwd=ROOT, text=True,
                                     capture_output=True, check=True,
                                     env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1",
                                          "LIST": str(Path(tmp) / "list")})
                self.assertEqual(out.stdout.splitlines(), ["preview", PREVIEW_FEED])

    def test_install_sh_takes_the_feeds_of_the_newest_release(self) -> None:
        """install.sh sends a speaker to the feeds of the newest published release.

        A release beats any alpha, an alpha only while no release is out, alphas and releases go by
        number, a withdrawn or draft one never counts, and a release without the feed assets
        (made before they existed) leaves the files on main.
        """
        base = RELEASE_BASE
        for pretty in (2, None):
            for releases, tag in RELEASE_CASES:
                with self.subTest(tag=tag, pretty=pretty), tempfile.TemporaryDirectory() as tmp:
                    for n, page in enumerate([*pages(releases), []], 1):
                        (Path(tmp) / f"page{n}.json").write_text(json.dumps(page, indent=pretty))
                    curl = Path(tmp) / "curl"
                    curl.write_text(f'#!/bin/sh\nfor a; do case $a in *page=*) n=${{a##*page=}} ;; esac; done\n'
                                    f'cat "{tmp}/page$n.json" 2>/dev/null || echo "[]"\n')
                    curl.chmod(0o755)
                    out = subprocess.run(
                        ["sh", "-c", '. docs/installer/install.sh; release_feeds; printf "%s\\n%s\\n" "$FEED" "$PREVIEW_FEED"'],
                        cwd=ROOT, text=True, capture_output=True, check=True,
                        env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1", "PATH": f"{tmp}:{os.environ['PATH']}"})
                    want = (f"{base}{tag}/soundtouch", f"{base}{tag}/soundtouch-preview") if tag else (FEED, PREVIEW_FEED)
                    self.assertEqual(tuple(out.stdout.splitlines()), want)

    @unittest.skipUnless(shutil.which("pwsh"), "install.ps1 runs under PowerShell")
    def test_install_ps1(self) -> None:
        """install.ps1 picks the preview feed for a preview speaker only."""
        source = (INSTALLER / "install.ps1").read_text().replace("\n& {\n", "\n. {\n", 1)
        program = source + r"""
foreach ($line in [Console]::In.ReadToEnd().Split("`n")) {
    if (-not $line) { continue }
    $n, $ip, $name, $type, $status = $line.Split('|')
    Write-Output "$ip|$(Get-Feed ([pscustomobject]@{ Ip = $ip; Model = $status }))"
}
"""
        out = subprocess.run(["pwsh", "-NoProfile", "-NonInteractive", "-Command", program],
                             cwd=ROOT, input=LISTED, text=True, capture_output=True, check=False,
                             env={**os.environ, "SOUNDTAP_INSTALLER_FUNCTIONS": "1"})
        self.assertEqual(out.returncode, 0, out.stdout + out.stderr)
        self.assertEqual(dict(line.split("|", 1) for line in out.stdout.splitlines()), WANT_FEEDS)


if __name__ == "__main__":
    unittest.main()
