# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Tests for the SBOM CVE check tools/release/os_cves.py, with NVD answers recorded."""

import contextlib
import importlib.util
import io
import json
import os
import tempfile
import unittest
import urllib.error
from pathlib import Path
from unittest import mock

spec = importlib.util.spec_from_file_location(
    "os_cves", Path(__file__).parents[3] / "tools/release/os_cves.py")
os_cves = importlib.util.module_from_spec(spec)
spec.loader.exec_module(os_cves)

AVAHI = "cpe:2.3:a:avahi:avahi:0.8:-:*:*:*:*:*:*"
BUSYBOX = "cpe:2.3:a:busybox:busybox:1.38.0:-:*:*:*:*:*:*"
UBOOT = "cpe:2.3:a:denx:u-boot:2026.07:-:*:*:*:*:*:*"
MUSL = "cpe:2.3:a:musl-libc:musl:1.2.6:-:*:*:*:*:*:*"

# Shaped like `make legal-info`'s sbom.cdx.json from a real build, trimmed.
SBOM = {
    "components": [
        {"bom-ref": "avahi", "name": "avahi", "version": "0.8", "cpe": AVAHI,
         "properties": [{"name": "BR_TYPE", "value": "target"}]},
        {"bom-ref": "busybox", "name": "busybox", "version": "1.38.0", "cpe": BUSYBOX,
         "properties": [{"name": "BR_TYPE", "value": "target"}]},
        {"bom-ref": "musl", "name": "musl", "version": "1.2.6", "cpe": MUSL,
         "properties": [{"name": "BR_TYPE", "value": "target"}]},
        {"bom-ref": "host-flex", "name": "flex", "version": "2.6.4", "cpe": "cpe:2.3:a:westes:flex:2.6.4:-:*:*:*:*:*:*",
         "properties": [{"name": "BR_TYPE", "value": "host"}]},
        {"bom-ref": "soundtapd", "name": "soundtapd", "version": "1",
         "properties": [{"name": "BR_TYPE", "value": "target"}]},
        {"bom-ref": "host-soundtap-bootloaders", "name": "soundtap-bootloaders", "version": "2026.07", "cpe": UBOOT,
         "properties": [{"name": "BR_TYPE", "value": "host"}]},
        {"bom-ref": "host-soundtap-bco-app", "name": "soundtap-bco-app", "version": "1",
         "properties": [{"name": "BR_TYPE", "value": "host"}]},
    ],
    "vulnerabilities": [
        {"id": "CVE-2021-26720", "analysis": {"state": "in_triage"}, "affects": [{"ref": "avahi"}]},
        {"id": "CVE-2021-3468", "analysis": {"state": "resolved_with_pedigree"}, "affects": [{"ref": "avahi"}]},
    ],
}


def cve(id_: str, base: float, version: str = "cvssMetricV31", status: str = "Analyzed") -> dict[str, object]:
    """Return one NVD vulnerability entry with a base score under the given CVSS version."""
    return {"cve": {"id": id_, "vulnStatus": status, "metrics": {version: [{"cvssData": {"baseScore": base}}]}}}


class Answers(dict):
    """NVD's answers by CPE; a lookup by name that none is recorded for finds nothing."""

    def __missing__(self, _query: str) -> dict[str, object]:
        """Answer a lookup by name with no CVEs."""
        return {"totalResults": 0, "vulnerabilities": []}


# NVD API 2.0 answers to cpeName=...&isVulnerable on 2026-11-12, trimmed to the fields read.
NVD = Answers({
    AVAHI: {"totalResults": 4, "vulnerabilities": [
        cve("CVE-2021-26720", 7.8), cve("CVE-2021-3468", 5.5), cve("CVE-2025-59529", 5.5),
        cve("CVE-2025-00000", 9.8, status="Rejected")]},
    BUSYBOX: {"totalResults": 1, "vulnerabilities": [cve("CVE-2026-38754", 5.1)]},
    UBOOT: {"totalResults": 0, "vulnerabilities": []},
    MUSL: {"totalResults": 0, "vulnerabilities": []},
})
# A synthetic finding, to see whether the checker asks about the bootloaders at all.
UBOOT_HIT = {"totalResults": 1, "vulnerabilities": [cve("CVE-2099-0001", 9.8)]}


def with_uboot_hit(cpe: str, _start: int) -> dict[str, object]:
    """Answer like NVD, with the synthetic finding for the bootloaders."""
    return UBOOT_HIT if cpe == UBOOT else NVD[cpe]


class OsCves(unittest.TestCase):
    """Which packages are asked about and which CVEs count, are cleared or are not checked."""

    def test_shipped_packages_with_a_cpe(self) -> None:
        """Shipped packages are checked: flex only builds the image; the bootloaders are a host package whose output ships."""
        self.assertEqual(os_cves.packages(SBOM), {
            AVAHI: ("avahi", "0.8", "avahi"), BUSYBOX: ("busybox", "1.38.0", "busybox"), MUSL: ("musl", "1.2.6", "musl"),
            UBOOT: ("soundtap-bootloaders", "2026.07", "host-soundtap-bootloaders")})
        self.assertEqual(os_cves.uncovered(SBOM), ["soundtap-bco-app", "soundtapd"])

    def test_shipped_host_package_is_asked_about(self) -> None:
        """NVD is asked about a shipped host package, and its CVEs count."""
        out = io.StringIO()
        self.assertEqual(os_cves.check(dict(SBOM, vulnerabilities=[]), get=with_uboot_hit, out=out), 2)
        text = out.getvalue()
        self.assertIn("soundtap-bootloaders 2026.07: 1 open\n  CVE-2099-0001   9.8", text)
        self.assertIn("4 package(s) checked: avahi, busybox, musl, soundtap-bootloaders\n", text)
        self.assertIn("No CPE, not checked: soundtap-bco-app, soundtapd\n", text)

    def test_host_package_cves_are_cleared_by_bom_ref(self) -> None:
        """A host package's CVE is cleared through its bom-ref."""
        sbom = dict(SBOM, vulnerabilities=[
            {"id": "CVE-2099-0001", "affects": [{"ref": "host-soundtap-bootloaders"}]}])
        out = io.StringIO()
        self.assertEqual(os_cves.check(sbom, get=with_uboot_hit, out=out), 1)  # avahi's 7.8 stays open
        self.assertIn("  soundtap-bootloaders CVE-2099-0001", out.getvalue())

    def test_empty_or_partial_inventory_is_refused(self) -> None:
        """An empty or partial SBOM is refused before NVD is asked."""
        comps = SBOM["components"]
        hosts_only = [c for c in comps if c["properties"][0]["value"] == "host"]
        no_bootloaders = [c for c in comps if c["name"] != "soundtap-bootloaders"]
        no_libc = [c for c in comps if c["name"] != "musl"]
        for bad in ({}, [], {"components": {}}, {"components": []},
                    {"components": hosts_only}, {"components": no_bootloaders}, {"components": no_libc}):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                os_cves.check(bad, get=lambda _cpe, _start: self.fail("NVD asked"), out=io.StringIO())

    def test_main_exits_2_on_empty_or_broken_json(self) -> None:
        """The command exits 2 on an empty SBOM or one that is not JSON."""
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "sbom.json"
            for text in ("{}", "not json"):
                path.write_text(text)
                with self.subTest(text=text), contextlib.redirect_stderr(io.StringIO()):
                    self.assertEqual(os_cves.main(["os_cves.py", str(path)]), 2)

    def test_score_prefers_newest_cvss(self) -> None:
        """The score is the newest CVSS version's; None without one."""
        both = {"metrics": {"cvssMetricV2": [{"cvssData": {"baseScore": 4.3}}],
                            "cvssMetricV31": [{"cvssData": {"baseScore": 7.5}}]}}
        self.assertEqual(os_cves.score(both), 7.5)
        self.assertIsNone(os_cves.score({"metrics": {}}))

    def test_unscored_open_cve_counts(self) -> None:
        """An open CVE NVD has not scored yet counts."""
        sbom = dict(SBOM, vulnerabilities=[])
        nvd = Answers({k: {"totalResults": 1, "vulnerabilities": [{"cve": {"id": "CVE-2026-1", "metrics": {}}}]}
                       for k in NVD})
        out = io.StringIO()
        self.assertEqual(os_cves.check(sbom, get=lambda cpe, _start: nvd[cpe], out=out), len(nvd))
        self.assertIn("CVE-2026-1  unscored", out.getvalue())

    def test_cpe_unknown_to_nvd_is_not_checked(self) -> None:
        """A CPE NVD does not know is listed as not checked and counts nothing."""
        out = io.StringIO()
        self.assertEqual(os_cves.check(SBOM, get=lambda _cpe, _start: None, out=out), 0)
        self.assertRegex(out.getvalue(), r"CPE unknown to NVD, not checked: \S")

    def test_ignored_cves_are_cleared_not_open(self) -> None:
        """CVEs Buildroot ignores are listed as cleared, not open; rejected ones are dropped."""
        out = io.StringIO()
        serious = os_cves.check(SBOM, get=lambda cpe, _start: NVD[cpe], out=out)
        text = out.getvalue()
        self.assertEqual(serious, 0)
        self.assertIn("avahi 0.8: 1 open\n  CVE-2025-59529   5.5", text)
        self.assertIn("Cleared by Buildroot:\n  avahi CVE-2021-26720\n  avahi CVE-2021-3468", text)
        self.assertNotIn("CVE-2025-00000", text)

    def test_open_high_score_counts(self) -> None:
        """An open CVE at the minimum score or above counts."""
        sbom = dict(SBOM, vulnerabilities=[])
        self.assertEqual(os_cves.check(sbom, get=lambda cpe, _start: NVD[cpe], out=io.StringIO()), 1)

    def test_unanalysed_cves_are_found_by_name(self) -> None:
        """A CVE NVD has not analysed yet has no CPE, so it is found by the package's name, and counts."""
        waiting = {"id": "CVE-2026-2", "vulnStatus": "Awaiting Analysis",
                   "metrics": {"cvssMetricV31": [{"type": "Secondary", "cvssData": {"baseScore": 8.1}}]}}
        unscored = {"id": "CVE-2026-3", "vulnStatus": "Received", "metrics": {}}
        low = {"id": "CVE-2026-4", "vulnStatus": "Awaiting Analysis",
               "metrics": {"cvssMetricV31": [{"cvssData": {"baseScore": 5.0}}]}}
        analysed = {"id": "CVE-2026-5", "vulnStatus": "Analyzed", "configurations": [{}], "metrics": {}}
        kernels = {"id": "CVE-2026-8", "vulnStatus": "Received", "sourceIdentifier": os_cves.KERNEL_CNA, "metrics": {}}
        nvd = Answers(NVD, busybox={"totalResults": 5, "vulnerabilities": [
            {"cve": c} for c in (waiting, unscored, low, analysed, kernels)]})
        asked = []

        def get(query: str, _start: int) -> dict[str, object]:
            asked.append(query)
            return nvd[query]

        out = io.StringIO()
        self.assertEqual(os_cves.check(dict(SBOM, vulnerabilities=[]), get=get, out=out), 1 + 2)  # avahi's 7.8
        text = out.getvalue()
        self.assertIn("busybox 1.38.0: 4 open\n  CVE-2026-3  unscored  not analysed by NVD yet\n"
                      "  CVE-2026-2   8.1  not analysed by NVD yet\n  CVE-2026-38754   5.1\n"
                      "  CVE-2026-4   5.0  not analysed by NVD yet\n", text)
        self.assertNotIn("CVE-2026-5", text)  # analysed: NVD would list it by the CPE if it applied
        self.assertNotIn("CVE-2026-8", text)  # the kernel CNA's: the kernel's line counts it
        self.assertEqual(asked, [AVAHI, "avahi", BUSYBOX, "busybox", MUSL, "musl", UBOOT, "u-boot"])
        cleared = [{"id": "CVE-2026-2", "affects": [{"ref": "busybox"}]},
                   {"id": "CVE-2026-3", "affects": [{"ref": "busybox"}]}]
        self.assertEqual(os_cves.check(dict(SBOM, vulnerabilities=cleared), get=get, out=io.StringIO()), 1)

    def test_deferred_cves_and_every_spelling_count(self) -> None:
        """A CVE NVD deferred never gets a CPE; dbus is found as 'D-Bus' too, each CVE once."""
        dbus = "cpe:2.3:a:freedesktop:dbus:1.14.10:-:*:*:*:*:*:*"
        comp = {"bom-ref": "dbus", "name": "dbus", "version": "1.14.10", "cpe": dbus,
                "properties": [{"name": "BR_TYPE", "value": "target"}]}
        sbom = {"components": [*SBOM["components"], comp], "vulnerabilities": []}
        deferred = {"id": "CVE-2026-9", "vulnStatus": "Deferred", "metrics": {}}
        both = {"id": "CVE-2026-10", "vulnStatus": "Awaiting Analysis", "metrics": {}}
        nvd = Answers(NVD, **{dbus: {"totalResults": 0, "vulnerabilities": []},
                              "dbus": {"totalResults": 1, "vulnerabilities": [{"cve": both}]},
                              "D-Bus": {"totalResults": 2, "vulnerabilities": [{"cve": deferred}, {"cve": both}]}})
        out = io.StringIO()
        self.assertEqual(os_cves.check(sbom, get=lambda query, _start: nvd[query], out=out), 1 + 2)  # avahi's 7.8
        self.assertIn("dbus 1.14.10: 2 open\n  CVE-2026-10  unscored  not analysed by NVD yet\n"
                      "  CVE-2026-9  unscored  not analysed by NVD yet\n", out.getvalue())
        self.assertEqual(os_cves.keywords("cpe:2.3:a:libexpat_project:libexpat:2.11.0:-:*:*:*:*:*:*"),
                         ("libexpat", "Expat"))

    def test_kernel_unanalysed_cves_are_only_counted(self) -> None:
        """The kernel's unanalysed CVEs, found as 'Linux kernel', get a count line and fail nothing."""
        kernel = "cpe:2.3:o:linux:linux_kernel:6.12.121:-:*:*:*:*:*:*"
        comp = {"bom-ref": "linux", "name": "linux", "version": "6.12.121", "cpe": kernel,
                "properties": [{"name": "BR_TYPE", "value": "target"}]}
        sbom = {"components": [*SBOM["components"], comp], "vulnerabilities": []}
        nvd = Answers(NVD, **{kernel: {"totalResults": 0, "vulnerabilities": []},
                              "Linux kernel": {"totalResults": 2, "vulnerabilities": [
                                  {"cve": {"id": f"CVE-2026-{n}", "vulnStatus": "Received", "metrics": {}}}
                                  for n in (6, 7)]}})
        out = io.StringIO()
        self.assertEqual(os_cves.check(sbom, get=lambda query, _start: nvd[query], out=out), 1)  # avahi's 7.8
        self.assertIn("linux 6.12.121: 2 CVE(s) NVD has not analysed yet, judged by the kernel CNA's fix releases,"
                      " not counted\n", out.getvalue())
        self.assertNotIn("CVE-2026-6", out.getvalue())

    def test_pages_until_total(self) -> None:
        """NVD is paged until the total is reached."""
        starts = []

        def get(_cpe: str, start: int) -> dict[str, object]:
            starts.append(start)
            return {"totalResults": 2 * os_cves.PAGE + 1, "vulnerabilities": [cve(f"CVE-2026-{start}", 1.0)]}

        self.assertEqual(len(os_cves.cves(AVAHI, get)), 3)
        self.assertEqual(starts, [0, os_cves.PAGE, 2 * os_cves.PAGE])


def unavailable() -> urllib.error.HTTPError:
    """Return NVD's 503, as fetch raises it."""
    return urllib.error.HTTPError(os_cves.NVD, 503, "Service Unavailable", None, None)


def nvd_down_for(down: set[str]) -> os_cves.Lookup:
    """Answer like NVD, with a 503 for the CPEs in down, as fetch raises it once its retries are spent."""
    def get(cpe: str, _start: int) -> dict[str, object]:
        if cpe in down:
            raise unavailable()
        return NVD[cpe]
    return get


class NvdOutage(unittest.TestCase):
    """An NVD outage: retried with growing waits, fails closed by default, warns only when asked."""

    def run_main(self, get: os_cves.Lookup, env: dict[str, str]) -> tuple[int, str]:
        """Run main on SBOM with the given NVD and environment; return the exit code and stdout."""
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "sbom.json"
            path.write_text(json.dumps(dict(SBOM, vulnerabilities=[])))
            out = io.StringIO()
            real = os_cves.check
            with (mock.patch.dict(os.environ, env, clear=True),
                  mock.patch.object(os_cves, "check", lambda sbom, pause: real(sbom, get=get, pause=pause, out=out)),
                  mock.patch.object(os_cves.time, "sleep"),
                  contextlib.redirect_stdout(out), contextlib.redirect_stderr(io.StringIO())):
                code = os_cves.main(["os_cves.py", str(path)])
            return code, out.getvalue()

    def test_fetch_backs_off_then_gives_up(self) -> None:
        """Fetch waits 30, 60, 120 and 240 s on a 503 and then raises it."""
        err = unavailable()
        with (mock.patch.object(os_cves.urllib.request, "urlopen", side_effect=err) as urlopen,
              mock.patch.object(os_cves.time, "sleep") as sleep, self.assertRaises(urllib.error.HTTPError)):
            os_cves.fetch(AVAHI, 0)
        self.assertEqual(urlopen.call_count, os_cves.ATTEMPTS)
        self.assertEqual([c.args[0] for c in sleep.call_args_list], [30, 60, 120, 240])

    def test_fetch_recovers_within_the_retries(self) -> None:
        """An outage shorter than the retries is not seen."""
        err = unavailable()
        body = io.BytesIO(json.dumps(NVD[AVAHI]).encode())
        with (mock.patch.object(os_cves.urllib.request, "urlopen", side_effect=[err, err, err, body]),
              mock.patch.object(os_cves.time, "sleep")):
            self.assertEqual(os_cves.fetch(AVAHI, 0), NVD[AVAHI])

    def test_cloudflare_52x_is_retried(self) -> None:
        """NVD's Cloudflare front answers 520 to 524 when NVD behind it is down: retried like a 503."""
        body = io.BytesIO(json.dumps(NVD[AVAHI]).encode())
        gateway = urllib.error.HTTPError(os_cves.NVD, 522, "", None, None)
        with (mock.patch.object(os_cves.urllib.request, "urlopen", side_effect=[gateway, gateway, body]),
              mock.patch.object(os_cves.time, "sleep") as sleep):
            self.assertEqual(os_cves.fetch(AVAHI, 0), NVD[AVAHI])
        self.assertEqual([c.args[0] for c in sleep.call_args_list], [30, 60])
        for code in range(520, 525):
            with self.subTest(code=code):
                err = urllib.error.HTTPError(os_cves.NVD, code, "", None, None)
                with (mock.patch.object(os_cves.urllib.request, "urlopen", side_effect=err) as urlopen,
                      mock.patch.object(os_cves.time, "sleep"), self.assertRaises(urllib.error.HTTPError)):
                    os_cves.fetch(AVAHI, 0)
                self.assertEqual(urlopen.call_count, os_cves.ATTEMPTS)

    def test_cloudflare_52x_that_lasts_is_an_outage(self) -> None:
        """A 522 that outlasts the retries is an NVD outage: a warning on an alpha, a failure on a release."""
        def gateway(_cpe: str, _start: int) -> dict[str, object]:
            raise urllib.error.HTTPError(os_cves.NVD, 522, "", None, None)

        code, text = self.run_main(gateway, {"NVD_OUTAGE_WARNS": "1"})
        self.assertEqual(code, 0)
        self.assertIn("::warning title=CVE check incomplete::NVD unreadable (HTTP Error 522: )", text)
        code, text = self.run_main(gateway, {})
        self.assertEqual(code, 2)
        self.assertIn("NVD unreadable (HTTP Error 522: ), not checked: avahi 0.8", text)

    def test_outage_fails_closed_by_default(self) -> None:
        """Without NVD_OUTAGE_WARNS, as on a release build, an unreadable NVD exits 2."""
        for env in ({}, {"NVD_OUTAGE_WARNS": ""}, {"NVD_OUTAGE_WARNS": "0"}):
            with self.subTest(env=env):
                code, text = self.run_main(nvd_down_for({AVAHI}), env)
                self.assertEqual(code, 2)
                self.assertNotIn("::warning", text)
                self.assertIn("NVD unreadable (HTTP Error 503: Service Unavailable), not checked: "
                              "avahi 0.8, busybox 1.38.0, musl 1.2.6, soundtap-bootloaders 2026.07\n", text)

    def test_outage_warns_on_alpha(self) -> None:
        """With NVD_OUTAGE_WARNS=1 an unreadable NVD warns and passes when nothing serious was found before it."""
        code, text = self.run_main(nvd_down_for({AVAHI}), {"NVD_OUTAGE_WARNS": "1"})
        self.assertEqual(code, 0)
        self.assertIn("::warning title=CVE check incomplete::NVD unreadable", text)

    def test_serious_cve_before_outage_still_fails(self) -> None:
        """A CVE of 7.0 or more found before the outage fails the check, warnings asked for or not."""
        for env in ({}, {"NVD_OUTAGE_WARNS": "1"}):
            with self.subTest(env=env):
                code, text = self.run_main(nvd_down_for({BUSYBOX}), env)  # avahi's 7.8 comes first
                self.assertEqual(code, 1)
                self.assertIn("  CVE-2021-26720   7.8", text)
                self.assertNotIn("::warning", text)

    def test_other_http_errors_are_no_outage(self) -> None:
        """An HTTP error NVD is not retried for exits 2, warnings asked for or not."""
        def bad_request(_cpe: str, _start: int) -> dict[str, object]:
            raise urllib.error.HTTPError(os_cves.NVD, 400, "Bad Request", None, None)

        for env in ({}, {"NVD_OUTAGE_WARNS": "1"}):
            with self.subTest(env=env):
                code, text = self.run_main(bad_request, env)
                self.assertEqual(code, 2)
                self.assertNotIn("::warning", text)
                self.assertNotIn("NVD unreadable", text)


if __name__ == "__main__":
    unittest.main()
