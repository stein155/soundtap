# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""tools/release/hardware_report.py writes reports release_approval.py accepts, and nothing else.

Each test fills a results file from the tool's own template, saves a fake support archive as
GET /api/debug?download=1 returns it and builds the report into a releases/vX.Y.Z
directory; the full approval then runs over the four reports. The candidate is a few bytes:
the approval checks its name and digest, not its modules.
"""

import argparse
import json
import subprocess
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "tools/release"))
import hardware_report as hr
import release_approval as ra

ROOT = Path(__file__).resolve().parents[3]

TOOL = ROOT / "tools/release/hardware_report.py"
VERSION = "0.1.0"
VARIANTS = {model: spec["device"]["variant"] for model, spec in ra.MODELS.items()}
MAC = "a4:5e:60:12:34:56"
# Reasons and risks the builder and the approval both refuse, each with the refusal.
BAD_LIMITS = {"\t": "needs a word", "\u00a0": "needs a word", " . ": "needs a word",
              "a\nRELEASE APPROVAL OK: forged": "must be one line", "a\r": "must be one line",
              "a. Risk: b": "must not hold 'Risk:'"}
UBIFS_MOUNT = '[    6.000000] UBIFS (ubi1:0): UBIFS: mounted UBI device 1, volume 0, name "persistent_volume"\n'


def wilink_conf(**override: str) -> str:
    """Return system/wl18xx-conf.txt as the speaker writes it, DF loaded, with the pinned digests unless overridden."""
    pinned = {**hr.pinned_wl18xx(), **override}
    lines = [
        "link        : /run/soundtap-root/firmware/ti-connectivity/wl18xx-conf.bin -> /lib/firmware/ti-connectivity/wl18xx-conf.binDF",
        f"loaded      : {pinned['wl18xx-conf.binDF']}",
        "search path : /run/soundtap-root/firmware",
    ]
    lines += [f"{digest}  {name}" for name, digest in sorted(pinned.items())]
    return "\n".join(lines) + "\n"


def bundle_files(model: str, version: str = VERSION) -> dict[str, str]:
    """Return a support archive's files for a speaker of model running Core version."""
    files = {
        "debug.txt": (
            "SoundTap debug bundle\n"
            f"version    : {version}\n"
            f"core       : {version} 0123456789ab\n"
            f"variant    : {VARIANTS[model]}\n"
            "model      : SoundTouch\n"
            "device id  : A45E60123456\n"
            "\n== network ==\n"
            "type       : wifi\n"
            "ip         : 10.0.1.42\n"
            "ssid       : <wifi-ssid-1>\n"
            "signal     : -55\n"
            "\n== resources ==\n"
            "disk       : 20 MiB free\n"
        ),
        "version.json": '{"api": 1}\n',
        "kernel.log": (
            "[    0.000000] Booting Linux on physical CPU 0x0\n"
            f"[    5.100000] wlcore: wl18xx HW: 183x or 180x, PG 2.2 (ROM 0x11) mac {MAC}\n"
            "[    5.200000] wlcore: loaded\n"
            f"{UBIFS_MOUNT}"
        ),
        "logs/tmp/soundtap.log.0": 'time=1 level=INFO msg="older line"\n',
        "logs/tmp/soundtap.log": (
            'time=2 level=INFO msg="mdns announce" name="Kitchen" serial=SERIAL1234567890Z addr=10.0.1.42 lo=127.0.0.1 '
            "mask=255.255.255.0 doc=192.0.2.5 ll=fe80::a65e:60ff:fe12:3456 setup=SoundTap-123456\n"
        ),
        "system/mounts": "ubi0:rootfs / ubifs ro,relatime 0 0\nubi1:persistent_volume /mnt/nv ubifs rw,relatime 0 0\n",
        "system/net-dev": f"Inter-|   Receive\n wlan0: 1234 5 0 0 0 0 0 0 4321 6 0 0 0 0 0 0 {MAC.upper()}\n",
        "system/net-fib_trie": "Main:\n  +-- 0.0.0.0/0 3 0 5\n     |-- 10.0.1.42\n        /32 host LOCAL\n",
        "system/net-wireless": "Inter-| sta-|   Quality\n wlan0: 0000   55.  -55.  -256\n",
        "last-boot/how": "reboot\n",
        "last-boot/console-ramoops-0": f"[    0.000000] Booting Linux on physical CPU 0x0\n[    5.1] wlcore: mac {MAC}\nreboot: Restarting system\n",
    }
    if "rf_config" in ra.MODELS[model]["evidence"]:
        files["system/wl18xx-conf.txt"] = wilink_conf()
    return files


class Bench:
    """A candidate, a filled results file, a saved support archive and a console capture per model, under one directory."""

    def __init__(self, root: Path) -> None:
        """Write the candidate and the release directory under root."""
        self.root = root
        self.stu = root / "SoundTap-0.1.0.stu"
        self.stu.write_bytes(b"the candidate package")
        self.out = root / "releases" / f"v{VERSION}"

    def results(self, model: str, **verdicts: str) -> Path:
        """Return a results file from the tool's template, every check passed except those given."""
        results = hr.template(model, self.stu)
        for name, entry in results["checks"].items():
            entry.update(result=verdicts.get(name.replace("-", "_"), "pass"), date="2026-11-30", note="seen on the bench")
        path = self.root / f"results-{model}.json"
        path.write_text(json.dumps(results))
        return path

    def bundle(self, model: str, files: dict[str, str] | None = None) -> Path:
        """Return a saved support archive for model; given files, a separate one of them."""
        path = self.root / f"soundtap-support-{model}{'-custom' if files else ''}.zip"
        with zipfile.ZipFile(path, "w") as archive:
            for name, body in (files or bundle_files(model)).items():
                archive.writestr(name, body)
        return path

    def args(self, model: str, **change: object) -> argparse.Namespace:
        """Return build's arguments for model, changed as given."""
        values = {
            "model": model, "stu": self.stu, "results": self.results(model), "bundle": self.bundle(model),
            "serial_log_from_bundle": True, "serial_log": None, "serial_log_source": None, "out": self.out,
            "redact": ["Kitchen"], "commit": None, "completed_at": "2026-11-30T12:00:00Z", "replace": False,
        }
        values.update(change)
        return argparse.Namespace(**values)


class HardwareReportTests(unittest.TestCase):
    """A report is written only when every check passed and the evidence holds, and then the approval takes it."""

    def setUp(self) -> None:
        """Give each test its own bench."""
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.bench = Bench(Path(self.tmp.name))

    def test_four_reports_pass_the_release_approval(self) -> None:
        """One report per model, each from its own archive, and release_approval.py accepts the directory."""
        for model in ra.MODELS:
            path = hr.build(self.bench.args(model))
            self.assertEqual(path, self.bench.out / f"hardware-{model}.json")
        ra.validate(self.bench.stu, self.bench.out)
        self.assertEqual(hr.check(self.bench.stu, self.bench.out), ([], []))
        wla = json.loads((self.bench.out / "hardware-wla.json").read_text())
        self.assertEqual(set(wla["evidence"]), {*ra.MODELS["wla"]["evidence"]})
        self.assertIn("wlcore: loaded", (self.bench.out / "hardware-wla-rf-config.txt").read_text())

    def test_evidence_is_redacted_before_it_is_hashed(self) -> None:
        """MACs, the device id, serials, private and link-local addresses and given names go; the rest stays."""
        hr.build(self.bench.args("st10"))
        out = self.bench.out
        log = (out / "hardware-st10-soundtap-log.txt").read_text()
        everything = "".join(p.read_text() for p in out.iterdir())
        for gone in (MAC, MAC.upper(), "A45E60123456", "SoundTap-123456", "SERIAL1234567890Z", "10.0.1.42",
                     "fe80::a65e:60ff:fe12:3456", "Kitchen"):
            self.assertNotIn(gone, everything)
        for kept in ("lo=127.0.0.1", "mask=255.255.255.0", "doc=192.0.2.5", "serial=SERIAL0000000000A",
                     'name="<redacted>"', "addr=192.0.2.1", "ll=fe80::1", "setup=SoundTap-000001", "older line"):
            self.assertIn(kept, log)
        # One MAC, one placeholder, in every file it appears in.
        for name in ("dmesg", "network", "serial-log"):
            self.assertIn("02:00:00:00:00:01", (out / f"hardware-st10-{name}.txt").read_text())
        serial = (out / "hardware-st10-serial-log.txt").read_text()
        self.assertTrue(serial.startswith("# hardware-st10-serial-log.txt: the candidate's previous-boot kernel console as ramoops kept it, "
                                          "support archive last-boot/console-ramoops-0; that boot ended: reboot\n"), serial)
        self.assertIn("reboot: Restarting system", serial)

    def test_serial_log_needs_the_previous_boots_console(self) -> None:
        """An archive without a ramoops console, taken before any warm reboot, makes no report."""
        files = bundle_files("st300")
        del files["last-boot/console-ramoops-0"]
        with self.assertRaisesRegex(hr.ReportError, "no previous-boot console[\\s\\S]*reboot the candidate warm"):
            hr.build(self.bench.args("st300", bundle=self.bench.bundle("st300", files)))
        files["last-boot/console-ramoops-0"] = "  \n"
        with self.assertRaisesRegex(hr.ReportError, "no previous-boot console"):
            hr.build(self.bench.args("st300", bundle=self.bench.bundle("st300", files)))

    def test_a_console_capture_still_serves(self) -> None:
        """Whoever has a console passes its capture, named by its source; a capture without a source is refused."""
        capture = self.bench.root / "console-st20.txt"
        capture.write_text(f"U-Boot SPL\nLinux version 6.12 mac {MAC}\n")
        with self.assertRaisesRegex(hr.ReportError, "needs --serial-log-source"):
            hr.build(self.bench.args("st20", serial_log_from_bundle=False, serial_log=capture))
        hr.build(self.bench.args("st20", serial_log_from_bundle=False, serial_log=capture, serial_log_source="UART3, 115200 baud"))
        serial = (self.bench.out / "hardware-st20-serial-log.txt").read_text()
        self.assertTrue(serial.startswith("# hardware-st20-serial-log.txt: console capture: UART3, 115200 baud\n"))
        self.assertIn("02:00:00:00:00:01", serial)

    def test_a_check_not_passed_writes_nothing(self) -> None:
        """A failed or not-run check is named and no file lands in the release directory."""
        args = self.bench.args("st300")
        args.results = self.bench.results("st300", tv_input="fail", bass_module="")
        with self.assertRaisesRegex(hr.ReportError, r"tv-input: fail[\s\S]*bass-module: not run"):
            hr.build(args)
        self.assertFalse(self.bench.out.exists() and any(self.bench.out.iterdir()))

    def test_a_pass_needs_its_date(self) -> None:
        """A pass without the date it passed is not a pass."""
        args = self.bench.args("st10")
        results = json.loads(args.results.read_text())
        results["checks"]["wifi"]["date"] = ""
        args.results.write_text(json.dumps(results))
        with self.assertRaisesRegex(hr.ReportError, "wifi: a pass needs the date"):
            hr.build(args)

    def accept(self, model: str, check: str, **entry: str) -> argparse.Namespace:
        """Return build's arguments for model with check accepted with a known limit, its entry changed as given."""
        args = self.bench.args(model)
        results = json.loads(args.results.read_text())
        results["checks"][check].update({"result": "accepted", "release": VERSION, "date": "2026-12-31",
                                         "reason": "a phone back within a minute can be dropped once.",
                                         "risk": "the phone connects again by hand", **entry})
        args.results.write_text(json.dumps(results))
        return args

    def test_an_accepted_check_stays_accepted_and_is_listed_apart(self) -> None:
        """A known limit accepted with its release, date, reason and risk lands as accepted, never as a pass."""
        for model in ra.MODELS:
            hr.build(self.accept(model, "source-lifecycle") if model == "st10" else self.bench.args(model))
        report = json.loads((self.bench.out / "hardware-st10.json").read_text())
        self.assertEqual(report["checks"]["source-lifecycle"],
                         f"accepted for {VERSION}, 2026-12-31: a phone back within a minute can be dropped once. "
                         "Risk: the phone connects again by hand")
        limits = ra.validate(self.bench.stu, self.bench.out)
        self.assertEqual([(c.model, c.row, c.date, c.risk) for c in limits],
                         [("st10", "source-lifecycle", "2026-12-31", "the phone connects again by hand")])
        self.assertEqual(hr.check(self.bench.stu, self.bench.out), ([], limits))
        run = subprocess.run([sys.executable, TOOL, "check", "--stu", self.bench.stu, "--reports", self.bench.out],
                             capture_output=True, text=True, check=False)
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertNotIn("all four models pass", run.stdout)
        self.assertIn("ACCEPTED st10 source-lifecycle, accepted 2026-12-31: a phone back", run.stdout)

    def test_an_accepted_check_needs_its_release_date_reason_and_risk(self) -> None:
        """Without any one of them, or for another release, nothing is written."""
        for entry, refusal in (({"release": ""}, "needs the release it was accepted for"),
                               ({"release": ["0.1.0"]}, "needs the release it was accepted for"),
                               ({"reason": ""}, "the reason needs a word"),
                               ({"reason": 5}, "the reason needs a word"),
                               ({"risk": ""}, "the risk needs a word"),
                               ({"date": ""}, "an accepted check needs the date"),
                               ({"date": "2026-13-45"}, "source-lifecycle: accepted on 2026-13-45, which is not a date"),
                               ({"date": "2999-01-01"}, "accepted on 2999-01-01, a day after today"),
                               ({"release": "0.2.0"}, "accepted for 0.2.0, not for this release"),
                               ({"release": "one"}, "an accepted check says 'accepted for X.Y.Z"),
                               ({"approved_by": "me"}, "source-lifecycle: needs result, date and note")):
            with self.subTest(entry=entry), self.assertRaisesRegex(hr.ReportError, refusal):
                hr.build(self.accept("wla", "source-lifecycle", **entry))
        self.assertFalse(self.bench.out.exists() and any(self.bench.out.iterdir()))

    def test_a_reason_and_a_risk_say_something_on_one_line(self) -> None:
        """The builder and the approval refuse the same reasons and risks: no word, a line break, a 'Risk:' inside."""
        hr.build(self.bench.args("st10"))
        path = self.bench.out / "hardware-st10.json"
        report = json.loads(path.read_text())
        for text, refusal in BAD_LIMITS.items():
            for field in ("reason", "risk"):
                with self.subTest(field=field, text=text):
                    with self.assertRaisesRegex(hr.ReportError, refusal):
                        hr.build(self.accept("wla", "source-lifecycle", **{field: text}))
                    limit = f"{text}. Risk: a risk" if field == "reason" else f"a limit. Risk: {text}"
                    report["checks"]["source-lifecycle"] = f"accepted for {VERSION}, 2026-12-31: {limit}"
                    path.write_text(json.dumps(report))
                    with self.assertRaisesRegex(ValueError, refusal):
                        ra.validate_report(path, self.bench.stu, hr.hw.sha256(self.bench.stu), "st10")

    def test_a_pass_carries_no_limit_and_no_day_to_come(self) -> None:
        """A limit written down under a pass, or a pass dated after today, writes nothing."""
        for entry, refusal in (({"reason": "a limit"}, "a pass carries no release, reason or risk"),
                               ({"release": VERSION, "risk": "a risk"}, "a pass carries no release, reason or risk"),
                               ({"date": "2999-01-01"}, "wifi: passed on 2999-01-01, a day after today")):
            args = self.bench.args("st10")
            results = json.loads(args.results.read_text())
            results["checks"]["wifi"].update(entry)
            args.results.write_text(json.dumps(results))
            with self.subTest(entry=entry), self.assertRaisesRegex(hr.ReportError, refusal):
                hr.build(args)
        self.assertFalse(self.bench.out.exists() and any(self.bench.out.iterdir()))

    def test_some_checks_may_never_be_accepted(self) -> None:
        """Install, boot, storage, recovery, security and memory checks pass, or no report is written."""
        self.assertEqual(ra.NEVER_ACCEPTED, {
            "inactive-slot-install", "boot-contract", "persistent-storage", "kernel-log", "cold-boots-3",
            "warm-reboots-3", "slot-persistence", "bootcount-rollback", "usb-recovery", "security", "memory-short",
            "soak-12h", "read-only-preflight"})
        self.assertLessEqual(ra.NEVER_ACCEPTED - {"soak-12h"}, {c for spec in ra.MODELS.values() for c in spec["checks"]})
        for model, spec in ra.MODELS.items():
            for check in ra.NEVER_ACCEPTED & set(spec["checks"]):
                with self.subTest(model=model, check=check), self.assertRaisesRegex(hr.ReportError, f"{check} may never be accepted"):
                    hr.build(self.accept(model, check))

    def test_1_0_0_may_carry_the_soak_of_the_candidate_before_it(self) -> None:
        """Only 1.0.0, only the 12 hours of sha256:a6bebe1a without a fault, and only app/ and the CVE ignore list changed."""
        changed = "app/internal/audio, app/internal/safehttp and os/ignore-cves.mk"
        reason = ("12.0 hours on 1.0.0 sha256:a6bebe1a 2026-12-20 without a restart or a failed check; the build "
                  f"released is that candidate changed since only in {changed}")
        good = f"accepted for 1.0.0, 2026-12-21: {reason}. Risk: the changed parts ran less than 12 hours"
        self.assertEqual(ra.accepted_check(good, "st10", "soak-12h", "1.0.0").row, "soak-12h")
        self.assertEqual(ra.accepted_check(good.replace(f" {changed}", " app/cmd/soundtapd"), "st10", "soak-12h",
                                           "1.0.0").row, "soak-12h")
        unlisted = "without the 12 hours on the candidate it ran on"
        for result, version, refusal in (
                (good, "0.1.0", "soak-12h may never be accepted"),
                (good, "1.0.1", "soak-12h may never be accepted"),
                (good, "1.0.0-alpha.1", "soak-12h may never be accepted"),
                (good.replace("accepted for 1.0.0", "accepted for 1.0"), "1.0.0", "only 1.0.0 may carry"),
                (good.replace(" 2026-12-20", ""), "1.0.0", unlisted),
                (good.replace("a6bebe1a", "1a2b3c4d"), "1.0.0", unlisted),
                (good.replace("12.0 hours", "6.0 hours"), "1.0.0", unlisted),
                (good.replace("without a restart or a failed check", "restarted twice, 20 MiB free"), "1.0.0", unlisted),
                (good.replace(changed, "app/internal/audio, os/board"), "1.0.0", unlisted),
                (good.replace(changed, "app/../os/board"), "1.0.0", unlisted),
                (good.replace(changed, "app/internal/audio and os/ignore-cves.mk.bak"), "1.0.0", unlisted),
                (good.replace("changed since only", "not changed since only"), "1.0.0", unlisted),
                (good.replace(changed, f"{changed}; and os/board too"), "1.0.0", unlisted),
                (good.replace(changed, "the group fixes"), "1.0.0", unlisted),
                (good.replace("1.0.0, 2026-12-21", "1.0.0, 2026-12-19"), "1.0.0", "before its run on 2026-12-20")):
            with self.subTest(result=result, version=version), self.assertRaisesRegex(ValueError, refusal):
                ra.accepted_check(result, "st10", "soak-12h", version)
        for check in ra.NEVER_ACCEPTED - {"soak-12h"}:
            with self.subTest(check=check), self.assertRaisesRegex(ValueError, f"{check} may never be accepted"):
                ra.accepted_check(good, "st10", check, "1.0.0")

    def test_the_approval_reads_an_accepted_check_whole_or_refuses_it(self) -> None:
        """A report changed by hand after the build is held to the same form and the same list."""
        hr.build(self.bench.args("st10"))
        path = self.bench.out / "hardware-st10.json"
        good = f"accepted for {VERSION}, 2026-12-31: a known limit. Risk: a small one"
        for check, result in (("source-lifecycle", "accepted"), ("source-lifecycle", good.replace(" Risk: a small one", "")),
                              ("source-lifecycle", good.replace("a known limit.", ".")),
                              ("source-lifecycle", good.replace(VERSION, "0.2")), ("memory-short", good),
                              ("source-lifecycle", "passed")):
            report = json.loads(path.read_text())
            report["checks"][check] = result
            path.write_text(json.dumps(report))
            with self.subTest(check=check, result=result), self.assertRaises(ValueError):
                ra.validate_report(path, self.bench.stu, hr.hw.sha256(self.bench.stu), "st10")
            report["checks"][check] = "pass"
            path.write_text(json.dumps(report))
        for date, refusal in (("2026-13-45", "st10 source-lifecycle was accepted on 2026-13-45, which is not a date"),
                              ("2999-01-01", "st10 source-lifecycle was accepted on 2999-01-01, a day after today")):
            report["checks"]["source-lifecycle"] = good.replace("2026-12-31", date)
            path.write_text(json.dumps(report))
            with self.subTest(date=date), self.assertRaisesRegex(ValueError, refusal):
                ra.validate_report(path, self.bench.stu, hr.hw.sha256(self.bench.stu), "st10")
        report["checks"]["source-lifecycle"] = good.replace(VERSION, "0.1")
        path.write_text(json.dumps(report))
        self.assertEqual(len(ra.validate_report(path, self.bench.stu, hr.hw.sha256(self.bench.stu), "st10")), 1)

    def test_results_for_other_bytes_are_refused(self) -> None:
        """A results file filled against another candidate is refused."""
        args = self.bench.args("st20")
        self.bench.stu.write_bytes(b"a rebuilt candidate")
        with self.assertRaisesRegex(hr.ReportError, "other bytes"):
            hr.build(args)

    def test_an_archive_from_another_model_or_core_is_refused(self) -> None:
        """The archive must come from this model, running the release's version."""
        args = self.bench.args("st20", bundle=self.bench.bundle("st20", bundle_files("st10")))
        with self.assertRaisesRegex(hr.ReportError, "variant rhino, not the st20's spotty"):
            hr.build(args)
        args = self.bench.args("st20", bundle=self.bench.bundle("st20", bundle_files("st20", "0.0.9")))
        with self.assertRaisesRegex(hr.ReportError, "SoundTap 0.0.9, not the candidate 0.1.0"):
            hr.build(args)

    def test_an_archive_without_the_evidence_is_refused(self) -> None:
        """An archive whose system/mounts shows no /mnt/nv flash makes no report."""
        files = bundle_files("st10")
        files["system/mounts"] = "tmpfs /mnt/nv tmpfs rw 0 0\n"
        with self.assertRaisesRegex(hr.ReportError, "persistent_volume"):
            hr.build(self.bench.args("st10", bundle=self.bench.bundle("st10", files)))

    def without_mounts(self, total: int = 33 << 20, path: str = "/mnt/nv/soundtap", kernel: str = UBIFS_MOUNT) -> Path:
        """Return an ST10 archive as the speaker saves it: no system/mounts, the given kernel lines and health disk."""
        files = bundle_files("st10")
        del files["system/mounts"]
        files["kernel.log"] = kernel
        files["health.json"] = json.dumps({"disk": {"path": path, "freeBytes": 1 << 20, "totalBytes": total}})
        return self.bench.bundle("st10", files)

    def test_mounts_from_kernel_log_and_health(self) -> None:
        """Without system/mounts the kernel's mount line and health's disk on /mnt/nv make the mounts evidence."""
        hr.build(self.bench.args("st10", bundle=self.without_mounts()))
        mounts = (self.bench.out / "hardware-st10-mounts.txt").read_text()
        self.assertTrue(mounts.startswith("# hardware-st10-mounts.txt: support archive kernel.log and health.json; "
                                          "the archive has no system/mounts\n"), mounts)
        self.assertIn('name "persistent_volume"', mounts)
        self.assertIn('"totalBytes": 34603008', mounts)
        ra.validate_report(self.bench.out / "hardware-st10.json", self.bench.stu, hr.hw.sha256(self.bench.stu), "st10")

    def test_mounts_fallback_needs_the_kernels_standing_mount(self) -> None:
        """No mount line, a read-only one, or one un-mounted after, makes no report."""
        unmounted = UBIFS_MOUNT + "[    6.100000] UBIFS (ubi1:0): un-mount UBI device 1\n"
        read_only = UBIFS_MOUNT.replace('"\n', '", R/O mode\n')
        for kernel in ("[    0.000000] Booting Linux on physical CPU 0x0\n", unmounted, read_only):
            with self.assertRaisesRegex(hr.ReportError, "no standing mount of ubi1:persistent_volume"):
                hr.build(self.bench.args("st10", bundle=self.without_mounts(kernel=kernel)))

    def test_mounts_fallback_refuses_a_volume_gone_read_only(self) -> None:
        """A volume the kernel switched to read-only after its mount makes no report."""
        gone = UBIFS_MOUNT + ("[  900.000000] UBIFS error (ubi1:0 pid 412): ubifs_wbuf_write_nolock: cannot write 2048 bytes\n"
                              "[  900.000100] UBIFS warning (ubi1:0 pid 412): ubifs_ro_mode: switched to read-only mode, error -5\n")
        with self.assertRaisesRegex(hr.ReportError, "switched to read-only mode after its mount"):
            hr.build(self.bench.args("st10", bundle=self.without_mounts(kernel=gone)))
        mounted_again = gone + UBIFS_MOUNT.replace("6.000000", "950.000000")
        hr.build(self.bench.args("st10", bundle=self.without_mounts(kernel=mounted_again)))

    def test_mounts_fallback_refuses_the_volatile_tmpfs(self) -> None:
        """A small disk (the 8 MiB tmpfs), a disk off /mnt/nv or no health.json makes no report."""
        # Bench.bundle writes every archive to one file: build each before the next is saved.
        for change in ({"total": 8 << 20}, {"path": "/var/lib/soundtap"}):
            with self.assertRaisesRegex(hr.ReportError, "not the flash on /mnt/nv"):
                hr.build(self.bench.args("st10", bundle=self.without_mounts(**change)))
        files = bundle_files("st10")
        del files["system/mounts"]
        with self.assertRaisesRegex(hr.ReportError, r"health.json disk \(none, 0 bytes\)"):
            hr.build(self.bench.args("st10", bundle=self.bench.bundle("st10", files)))

    def test_commit_must_be_the_candidates(self) -> None:
        """With --commit the archive's build commit must match it; version.json wins over debug.txt's core line."""
        with self.assertRaisesRegex(hr.ReportError, "runs commit 0123456789ab, not the candidate's fedcba9"):
            hr.build(self.bench.args("st10", commit="fedcba9"))
        files = bundle_files("st10")
        files["version.json"] = json.dumps({"api": 1, "commit": "fedcba9876543210" * 2 + "fedcba98"})
        for commit in ("xyz", ""):
            with self.assertRaisesRegex(hr.ReportError, "not a commit id"):
                hr.build(self.bench.args("st10", bundle=self.bench.bundle("st10", files), commit=commit))
        hr.build(self.bench.args("st10", bundle=self.bench.bundle("st10", files), commit="fedcba98765"))

    def test_wla_board_configuration_must_be_pinned(self) -> None:
        """A WiLink file whose digest is not the image's pinned one makes no WLA report."""
        files = bundle_files("wla")
        files["system/wl18xx-conf.txt"] = wilink_conf(**{"wl18xx-conf.binJP": "0" * 64})
        with self.assertRaisesRegex(hr.ReportError, "wl18xx-conf.binJP is not the pinned"):
            hr.build(self.bench.args("wla", bundle=self.bench.bundle("wla", files)))
        files["system/wl18xx-conf.txt"] = wilink_conf(**{"wl18xx-conf.binDF": "1" * 64})
        with self.assertRaisesRegex(hr.ReportError, "loaded board configuration"):
            hr.build(self.bench.args("wla", bundle=self.bench.bundle("wla", files)))

    def test_an_existing_report_is_replaced_only_on_request(self) -> None:
        """A second build for one model refuses to overwrite, unless told to."""
        hr.build(self.bench.args("st10"))
        with self.assertRaisesRegex(hr.ReportError, "already holds"):
            hr.build(self.bench.args("st10"))
        hr.build(self.bench.args("st10", replace=True))

    def test_check_names_what_is_missing(self) -> None:
        """Check lists each model without a passing report."""
        hr.build(self.bench.args("st10"))
        problems, _ = hr.check(self.bench.stu, self.bench.out)
        self.assertEqual([p.split(":")[0] for p in problems], ["st20", "wla", "st300"])

    def test_template_lists_every_check_with_its_hint(self) -> None:
        """Every check of every model has a hint, and the template holds exactly the model's checks, empty."""
        for model, spec in ra.MODELS.items():
            results = hr.template(model, self.bench.stu)
            self.assertEqual(list(results["checks"]), list(spec["checks"]))
            for entry in results["checks"].values():
                self.assertEqual((entry["result"], entry["date"], entry["note"]), ("", "", ""))
                self.assertTrue(entry["hint"])
        self.assertEqual(set(hr.CHECK_HINTS), {c for spec in ra.MODELS.values() for c in spec["checks"]} | {"soak-12h"})

    def test_bco_check_asks_only_for_the_route_users_take(self) -> None:
        """The ST20's BCO check needs no development tool: going back to Bose restores Bose's BCO app."""
        hint = hr.CHECK_HINTS["bco-stock-payloads"]
        self.assertNotIn("bcoflash", hint)
        self.assertIn("Bose's own update", hint)

    def test_command_line(self) -> None:
        """The template and build subcommands run as a tester runs them."""
        results = self.bench.root / "results-wla.json"
        subprocess.run([sys.executable, TOOL, "template", "--model", "wla", "--stu", self.bench.stu, "-o", results], check=True)
        filled = json.loads(results.read_text())
        for entry in filled["checks"].values():
            entry.update(result="pass", date="2026-11-30")
        results.write_text(json.dumps(filled))
        args = self.bench.args("wla")
        run = subprocess.run([sys.executable, TOOL, "build", "--model", "wla", "--stu", self.bench.stu, "--results", results,
                              "--bundle", args.bundle, "--serial-log-from-bundle", "--out", self.bench.out], capture_output=True, text=True, check=False)
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertIn("HARDWARE REPORT OK", run.stdout)
        run = subprocess.run([sys.executable, TOOL, "check", "--stu", self.bench.stu, "--reports", self.bench.out],
                             capture_output=True, text=True, check=False)
        self.assertNotEqual(run.returncode, 0)
        self.assertIn("st10: no hardware-st10.json", run.stderr)


class RedactorTests(unittest.TestCase):
    """The redactor leaves what is not an identifier alone."""

    def test_times_versions_and_hashes_stay(self) -> None:
        """Clock times, version numbers, digests and C++ scopes are not addresses or serials."""
        text = "12:34:56 v6.12.43 1.2.3.4.5 " + "ab" * 32 + " std::bad_alloc ::1 2001:db8::7 0.0.0.0/0"
        self.assertEqual(hr.Redactor().scrub(text), text)

    def test_an_address_that_ends_a_sentence_goes(self) -> None:
        """Avahi writes its addresses with a full stop behind them."""
        out = hr.Redactor().scrub("Joining group on wlan0 with address 10.1.2.3.\nversion 1.2.3.44.5")
        self.assertEqual(out, "Joining group on wlan0 with address 192.0.2.1.\nversion 1.2.3.44.5")

    def test_ipv6_global_and_ula_go(self) -> None:
        """A global or unique-local IPv6 address becomes a documentation one."""
        out = hr.Redactor().scrub("a 2a02:1234:5678::1 b fd12:3456:789a::2")
        self.assertEqual(out, "a 2001:db8::1 b 2001:db8::2")


if __name__ == "__main__":
    unittest.main()
