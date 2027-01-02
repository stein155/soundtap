# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""sign-release.sh signs an OS release only with passing reports for all four models.

The reports must be made against the exact asset, and the release is left a draft; --publish makes public only a draft whose
.sig states that release. An OS release carries the preview package (ADR 0133) beside it,
signed alike only when it differs from the asset in its installer alone. gh and sign.sh are
stubbed: nothing reaches GitHub and no key is used; the packages are real STU chains, small.
"""
import hashlib
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from typing import TypedDict, Unpack
from unittest import mock

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT))
from tools.release import feed_check  # noqa: E402
from tools.release import release_approval as ra  # noqa: E402

_spec = importlib.util.spec_from_file_location("bstu", ROOT / "os/installer/build-stu.py")
bstu = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(bstu)


def package(**changed: bytes) -> bytes:
    """Return a small soundtap-tri chain, as build-stu.py assembles it; changed swaps payloads."""
    payloads = {name: name.encode() + b"x" * 64 for name in bstu.SOUNDTAP_TRI_MODULES}
    payloads.update(changed)
    with tempfile.TemporaryDirectory() as tmp:
        out = Path(tmp) / "Update.stu"
        bstu.assemble_self_contained_stu(payloads, out, "soundtap-tri")
        return out.read_bytes()


ASSET = package()
# The preview package: the preview build of the installer as module 0, nothing else changed.
PREVIEW = package(**{"soundtap-installer": b"the preview package's installer"})


def sha(data: bytes) -> str:
    """Return the SHA-256 of data in hex."""
    return hashlib.sha256(data).hexdigest()


def write_reports(d: Path, asset_sha: str | None = None, fail: tuple[str, ...] | None = None,
                  skip: str | None = None, asset: str = "SoundTap-1.0.0.stu") -> None:
    """Write a passing report per model into d, except skip, with fail's check (model, check[, result]) failed."""
    asset_sha = asset_sha or sha(ASSET)
    d.mkdir(parents=True, exist_ok=True)
    for model, spec in ra.MODELS.items():
        if model == skip:
            continue
        evidence = {}
        for name in spec["evidence"]:
            f = d / f"hardware-{model}-{name}.txt"
            f.write_text(f"{model} {name}\n")
            evidence[name] = {"path": f.name, "sha256": sha(f.read_bytes())}
        found = ra.ASSET_VERSION.fullmatch(asset)
        checks = dict.fromkeys(ra.report_checks(model, found[1] if found else None), "pass")
        if fail and fail[0] == model:
            _, name, *result = fail
            checks[name] = result[0] if result else "fail"
        report = {
            "schema_version": 2, "target": model, "completed_at": "2026-10-24T12:00:00Z",
            "artifact": {"name": asset, "sha256": asset_sha},
            "device": spec["device"], "checks": checks, "evidence": evidence,
        }
        (d / f"hardware-{model}.json").write_text(json.dumps(report))


def statement(kind: str = "core", version: str = "1.0.0", profile: str = "production", data: bytes = ASSET) -> str:
    """Return a .sig line as sign.sh writes it; the signature itself is not checked here."""
    return (f"soundtap-package v1 kind={kind} profile={profile} version={version} "
            f"sha256={sha(data)} sig={'A' * 86}==\n")


class RunOptions(TypedDict, total=False):
    """How run_sign runs sign-release.sh; see run_sign for each option."""

    publish: bool
    sig: str | None
    draft: bool
    preview: str
    preview_sig: str | None
    reserve: str
    publishing: bool
    recovery: bool
    swapped: bool


FIGURES = "fall {} MiB in hours 6 to 12, {} MiB below hours 1 to 2, {} MiB free in hours 11 to 12"
MEMORY_PASS = "1.0.0 sha256:1a2b3c4d 2027-01-01 (12.0 hours: " + FIGURES.format("0.75", "0.7", "45.1") + ")"
MEMORY_ROW = "| Release soak, memory (step 2) | "
PASSED_CHECKLIST = f"""## Release checklist per model

| Path | WLA | ST10 | ST20 | ST300 |
|---|---|---|---|---|
| Install from stock | 1.0.0 sha256:1a2b3c4d 2026-12-30 | 1.0.0 sha256:1a2b3c4d 2026-12-30 | 1.0.0 sha256:1a2b3c4d 2026-12-30 | 1.0.0 sha256:1a2b3c4d 2026-12-30 |
{MEMORY_ROW}{MEMORY_PASS} | {MEMORY_PASS} | {MEMORY_PASS} | {MEMORY_PASS} |
"""


def checklist(st20: str) -> str:
    """Return a release checklist with one more row, the ST20 panel's, whose ST20 cell is st20."""
    return PASSED_CHECKLIST + f"| ST20 panel screens, measured | n/a | n/a | {st20} | n/a |\n"


ACCEPTED = ("not tested for 1.0, accepted 2026-12-29: the frame times need a measurement the closed speaker "
            "does not allow. Risk: animations may run slower than planned")


ACCEPTED_CHECK = ("accepted for 1.0.0, 2026-12-31: a phone back within a minute of a lost link can be dropped once. "
                  "Risk: the phone connects again by hand")


MEMORY_ACCEPTED = ("accepted for 1.0.0, 2027-01-01: " + FIGURES.format("2.60", "3.1", "46.0")
                   + ", 12.0 hours on 1.0.0 sha256:1a2b3c4d without a restart or a failed check. "
                   "Risk: a speaker that runs out of memory restarts itself")


def memory_checklist(wla: str, row: str = "Release soak, memory (step 2)") -> str:
    """Return the passed checklist with the soak's memory row, named row, whose WLA cell is wla."""
    return PASSED_CHECKLIST.replace(f"{MEMORY_ROW}{MEMORY_PASS} |", f"| {row} | {wla} |")


GROUP_ACCEPTED = ("accepted for 1.0.0, 2027-01-02: on 1.0.0 sha256:1a2b3c4d 2027-01-02, leading two speakers on the "
                  "FLAC stream, every listener lost 0.1 to 1.5 s about every 48 s. Risk: a group led by the "
                  "speaker drops out for up to about three seconds roughly every 48 seconds")
KNOWN_LIMIT = ("- A group led by a Wireless Link, SoundTouch 10 or SoundTouch 20 that plays radio to two or more\n"
               "  listeners can drop out at the listeners for up to about three seconds, roughly every 48 seconds.\n")
NOTES = "## [v1.0.0] - 2027-01-02\n\n### Known limits\n\n{}- No login.\n\n### Changed since 0.1.0-alpha.57\n\n- A change.\n"


def group_checklist(wla: str, st300: str = "n/a") -> str:
    """Return the passed checklist with the group row on the FLAC stream (D.6), its WLA cell wla and ST300 cell st300."""
    return PASSED_CHECKLIST + f"| Multiroom on the FLAC stream (section D.6): follower dropouts | {wla} | n/a | n/a | {st300} |\n"


class ReleaseChecklistTest(unittest.TestCase):
    """release_approval.py and docs/hardware/hardware-test.md's release checklist."""

    def approve(self, cell: str, asset: str = "SoundTap-1.0.0.stu", text: str | None = None,
                accept: tuple[str, str] | None = None, notes: str | None = None) -> subprocess.CompletedProcess[str]:
        """Run release_approval.py on passing reports for asset, the ST20 checklist cell being cell (or text).

        notes, when given, is the CHANGELOG.md the approval reads the release's known limits from.
        """
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        (tmp / asset).write_bytes(ASSET)
        write_reports(tmp / "reports", asset=asset, fail=(*accept, ACCEPTED_CHECK) if accept else None)
        (tmp / "hardware-test.md").write_text(checklist(cell) if text is None else text)
        (tmp / "CHANGELOG.md").write_text((ROOT / "CHANGELOG.md").read_text() if notes is None else notes)
        return subprocess.run([sys.executable, "-I", str(ROOT / "tools/release/release_approval.py"),
                               "--asset", str(tmp / asset), "--reports", str(tmp / "reports"),
                               "--checklist", str(tmp / "hardware-test.md"), "--changelog", str(tmp / "CHANGELOG.md")],
                              check=False, capture_output=True, text=True)

    def test_an_accepted_row_is_listed_apart_and_never_as_passed(self) -> None:
        """A row not tested for 1.0 with its date, reason and risk is approved, and shown as not tested."""
        done = self.approve(ACCEPTED)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("passed their checks on SoundTap-1.0.0.stu, except 1 checklist cells NOT TESTED for 1.0.0", done.stdout)
        self.assertIn("NOT TESTED st20 'ST20 panel screens, measured', accepted 2026-12-29: the frame times", done.stdout)
        self.assertNotIn("passed on SoundTap-1.0.0.stu\n", done.stdout)
        cell = ra.validate_checklist(checklist(ACCEPTED), "1.0.0")
        self.assertEqual([(c.model, c.date, c.risk) for c in cell],
                         [("st20", "2026-12-29", "animations may run slower than planned")])

    def test_an_accepted_hardware_check_is_listed_apart_and_never_as_passed(self) -> None:
        """A report's check with an accepted known limit is approved and shown as accepted, beside the cells not tested."""
        done = self.approve("1.0.0 sha256:1a2b3c4d 2026-12-30", accept=("wla", "source-lifecycle"))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("passed their checks on SoundTap-1.0.0.stu, except 1 hardware checks ACCEPTED with a known limit:", done.stdout)
        self.assertIn("ACCEPTED wla source-lifecycle, accepted 2026-12-31: a phone back within a minute", done.stdout)
        self.assertNotIn("passed on SoundTap-1.0.0.stu\n", done.stdout)
        done = self.approve(ACCEPTED, accept=("wla", "source-lifecycle"))
        self.assertIn("except 1 hardware checks ACCEPTED with a known limit and 1 checklist cells NOT TESTED", done.stdout)
        for model, check in (("wla", "security"), ("st300", "soak-12h")):
            with self.subTest(check=check):
                done = self.approve("1.0.0 sha256:1a2b3c4d 2026-12-30", accept=(model, check))
                self.assertNotEqual(done.returncode, 0)
                refusal = "was accepted without the 12 hours on the candidate it ran on" if check == "soak-12h" else "may never be accepted"
                self.assertIn(f"RELEASE APPROVAL REJECT: {model} {check} {refusal}", done.stderr)

    def test_the_soak_memory_passes_by_its_figures(self) -> None:
        """The memory row gives its three figures once; a pass holds all three limits, and the row is never left untested."""
        done = self.approve("", text=memory_checklist(MEMORY_PASS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("passed on SoundTap-1.0.0.stu\n", done.stdout)
        for cell in (MEMORY_PASS.replace("0.75", "1.01"), MEMORY_PASS.replace("0.7 MiB", "4.1 MiB"),
                     MEMORY_PASS.replace("45.1", "35.9"), "1.0.0 sha256:1a2b3c4d 2027-01-01 (12.0 hours, memory held)",
                     MEMORY_PASS[:-1] + "; " + FIGURES.format("0.1", "0.1", "50.0") + ")",
                     "1.0.0 sha256:1a2b3c4d 2027-01-01 (fall 2.6 MiB, accepted on 2027-01-01)",
                     "not tested for 1.0.0, accepted 2027-01-01: no soak. Risk: memory may run out", "n/a",
                     "n/a (no soak)", MEMORY_PASS.replace("45.1", "\u0663\u0666.0")):
            with self.subTest(cell=cell):
                done = self.approve("", text=memory_checklist(cell))
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("RELEASE APPROVAL REJECT: ", done.stderr)

    def test_a_measured_memory_result_is_accepted_for_1_0_0_only_and_never_as_passed(self) -> None:
        """For 1.0.0 the maintainer alone may accept a memory result outside the first two limits, after seeing the figures.

        The cell gives the three figures in its reason and at least 36 MiB free; the approval lists it
        as ACCEPTED, never as passed. soak-12h (a restart, a failed check, too few readings, the 36 MiB)
        stays a pass or a refusal, and no other row takes the accepted form.
        """
        done = self.approve("", text=memory_checklist(MEMORY_ACCEPTED))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("passed their checks on SoundTap-1.0.0.stu, except 1 checklist cells ACCEPTED with a known limit:",
                      done.stdout)
        self.assertIn("ACCEPTED wla 'Release soak, memory', accepted 2027-01-01: fall 2.60 MiB in hours 6 to 12, 3.1 MiB "
                      "below hours 1 to 2, 46.0 MiB free", done.stdout)
        self.assertNotIn("passed on SoundTap-1.0.0.stu\n", done.stdout)
        self.assertNotIn("NOT TESTED", done.stdout)
        [cell] = ra.validate_checklist(memory_checklist(MEMORY_ACCEPTED), "1.0.0")
        self.assertTrue(cell.accepted)
        refused = {
            "for the line": memory_checklist(MEMORY_ACCEPTED.replace("for 1.0.0,", "for 1.0,")),
            "under 36 MiB": memory_checklist(MEMORY_ACCEPTED.replace("46.0", "35.9")),
            "no figures": memory_checklist("accepted for 1.0.0, 2027-01-01: the line fell. Risk: memory may run out"),
            "figures in the risk alone": memory_checklist(
                "accepted for 1.0.0, 2027-01-01: the line fell. Risk: " + FIGURES.format("2.6", "3.1", "46.0")),
            "no risk": memory_checklist(MEMORY_ACCEPTED.split(" Risk:")[0]),
            "a day to come": memory_checklist(MEMORY_ACCEPTED.replace("2027-01-01", "2999-01-01")),
            "no build": memory_checklist(MEMORY_ACCEPTED.replace(" on 1.0.0 sha256:1a2b3c4d", "")),
            "another row": checklist(MEMORY_ACCEPTED),
            "no memory row": PASSED_CHECKLIST.replace(PASSED_CHECKLIST.splitlines()[5] + "\n", ""),
            "the row renamed": memory_checklist(MEMORY_PASS, row="Soak, memory (step 2)"),
            "the row twice": memory_checklist(MEMORY_ACCEPTED) + memory_checklist(MEMORY_PASS).splitlines()[5] + "\n",
        }
        for name, text in refused.items():
            with self.subTest(name):
                done = self.approve("", text=text)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("RELEASE APPROVAL REJECT: ", done.stderr)
        for version in ("1.0.1", "1.1.0"):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, "only 1.0.0 may carry this row accepted"):
                ra.validate_checklist(memory_checklist(MEMORY_ACCEPTED), version)
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, "release checklist cells are open"):
                ra.validate_checklist(memory_checklist(MEMORY_ACCEPTED.replace("1.0.0,", f"{version},")), version)
        done = self.approve("", text=memory_checklist(MEMORY_ACCEPTED), accept=("wla", "soak-12h"))
        self.assertIn("RELEASE APPROVAL REJECT: wla soak-12h was accepted without the 12 hours on the candidate it ran on", done.stderr)

    def test_the_group_row_on_flac_is_accepted_for_1_0_0_only_with_its_losses_and_known_limit(self) -> None:
        """For 1.0.0 the D.6 cell may be accepted with the run, the losses and the known limit in the notes, never as passed."""
        done = self.approve("", text=group_checklist(GROUP_ACCEPTED), notes=NOTES.format(KNOWN_LIMIT))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("passed their checks on SoundTap-1.0.0.stu, except 1 checklist cells ACCEPTED with a known limit:",
                      done.stdout)
        self.assertIn("ACCEPTED wla 'Multiroom on the FLAC stream (section D.6)', accepted 2027-01-02: on 1.0.0 "
                      "sha256:1a2b3c4d 2027-01-02, leading two", done.stdout)
        self.assertNotIn("passed on SoundTap-1.0.0.stu\n", done.stdout)
        self.assertNotIn("NOT TESTED", done.stdout)
        done = self.approve("", text=group_checklist(GROUP_ACCEPTED), notes=NOTES.format(""))
        self.assertIn("RELEASE APPROVAL REJECT: wla 'Multiroom on the FLAC stream (section D.6)' was accepted, but the "
                      "known limits of the release notes (CHANGELOG.md) have no sentence", done.stderr)
        limits = ra.release_known_limits(NOTES.format(KNOWN_LIMIT), "1.0.0")
        [cell] = ra.validate_checklist(group_checklist(GROUP_ACCEPTED), "1.0.0", limits)
        self.assertTrue(cell.accepted)
        run, losses, notes = "without its build with the date of the run", "losses measured", "no sentence 'A group led by"
        spread = ra.release_known_limits(NOTES.format("- A group led by a Wireless Link is fine.\n- Music can drop out.\n"),
                                         "1.0.0")
        refused = {
            "no losses": (group_checklist(GROUP_ACCEPTED.replace("lost 0.1 to 1.5 s", "lost sound")), "1.0.0", limits, losses),
            "no date of the run": (group_checklist(GROUP_ACCEPTED.replace(" 2027-01-02,", ",")), "1.0.0", limits, run),
            "no build": (group_checklist(GROUP_ACCEPTED.replace("on 1.0.0 sha256:1a2b3c4d ", "on ")), "1.0.0", limits, run),
            "a run after the acceptance": (group_checklist(GROUP_ACCEPTED.replace("2027-01-02:", "2027-01-01:")),
                                           "1.0.0", limits, "before its run on 2027-01-02"),
            "a second run after it": (group_checklist(GROUP_ACCEPTED.replace(" s. Risk:", " s, again on 1.0.0 sha256:1a2b3c4d "
                                                                             "2999-01-01. Risk:")), "1.0.0", limits, "2999-01-01"),
            "no risk": (group_checklist(GROUP_ACCEPTED.split(" Risk:")[0]), "1.0.0", limits, "without the form"),
            "for the line": (group_checklist(GROUP_ACCEPTED.replace("for 1.0.0,", "for 1.0,")), "1.0.0", limits, "are open"),
            "for 1.0.1": (group_checklist(GROUP_ACCEPTED.replace("for 1.0.0,", "for 1.0.1,")), "1.0.1", limits, "are open"),
            "on 1.0.1": (group_checklist(GROUP_ACCEPTED), "1.0.1", limits, "only 1.0.0 may carry this row accepted"),
            "another row": (checklist(GROUP_ACCEPTED), "1.0.0", limits, "are open"),
            "no known limit": (group_checklist(GROUP_ACCEPTED), "1.0.0", "", notes),
            "the known limit over two bullets": (group_checklist(GROUP_ACCEPTED), "1.0.0", spread, notes),
            "a model the known limit does not name": (group_checklist(MEMORY_PASS, st300=GROUP_ACCEPTED), "1.0.0", limits,
                                                      "SoundTouch 300 ... can drop out"),
        }
        for name, (text, version, known, why) in refused.items():
            with self.subTest(name), self.assertRaisesRegex(ValueError, re.escape(why)):
                ra.validate_checklist(text, version, known)

    def test_only_1_0_0_reports_carry_the_soak(self) -> None:
        """1.0.0's reports carry soak-12h and later ones memory-short; neither takes the other's place, and memory-short is never accepted."""
        cell = "1.0.0 sha256:1a2b3c4d 2026-12-30"
        done = self.approve(cell, asset="SoundTap-1.0.1.stu")
        self.assertEqual(done.returncode, 0, done.stderr)
        done = self.approve(cell, asset="SoundTap-1.0.1.stu", accept=("st10", "memory-short"))
        self.assertIn("RELEASE APPROVAL REJECT: st10 memory-short may never be accepted", done.stderr)
        for asset, old, new in (("SoundTap-1.0.1.stu", "memory-short", "soak-12h"), ("SoundTap-1.0.0.stu", "soak-12h", "memory-short")):
            with self.subTest(asset=asset):
                tmp = Path(tempfile.mkdtemp())
                self.addCleanup(shutil.rmtree, tmp)
                (tmp / asset).write_bytes(ASSET)
                write_reports(tmp, asset=asset)
                path = tmp / "hardware-st10.json"
                report = json.loads(path.read_text())
                report["checks"][new] = report["checks"].pop(old)
                path.write_text(json.dumps(report))
                with self.assertRaisesRegex(ValueError, "keys differ"):
                    ra.validate_report(path, tmp / asset, sha(ASSET), "st10")

    def test_only_a_pass_n_a_or_an_accepted_row_passes(self) -> None:
        """Every cell that is not n/a, a pass naming its build, or accepted in the exact form counts as open."""
        for cell in ("open", "open: partial, on 0.1.0-alpha.54", "`open`", "**open**", "(open)", "still open", "",
                     "?", "pending", "tbd", "2026-12-23", "pass", "fail 1.0.0 sha256:1a2b3c4d 2026-12-30", "FAILED",
                     "untested", "skipped for 1.0: no time", "not-tested", "not\u00a0tested for 1.0",
                     "*not tested for 1.0*", "accepted untested for 1.0", "never tested", "n/a!",
                     "1.0.0 sha256:1a2b3c4 2026-12-30", "1.0.0 2026-12-30",
                     "candidate build of ced8d54c (alpha.54 plus the ST20 AUX fix) 2026-12-27"):
            with self.subTest(cell=cell):
                done = self.approve(cell)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("RELEASE APPROVAL REJECT: 1 release checklist cells are open", done.stderr)
                self.assertIn("st20 'ST20 panel screens, measured'", done.stderr)
        for cell in ("n/a", "n/a (no AUX)", "0.1.0-alpha.54 sha256:35107293 2026-12-27 (a hand test)",
                     "1.0.0 sha256:1a2b3c4d 2026-12-30"):
            with self.subTest(cell=cell):
                done = self.approve(cell)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertIn("passed on SoundTap-1.0.0.stu\n", done.stdout)

    def test_a_row_one_model_must_pass_is_not_n_a_everywhere(self) -> None:
        """A row that says one model is enough stays open while every cell is n/a."""
        row = "| Standby refresh. One model is enough: the others say n/a | {} | n/a | n/a | n/a |\n"
        with self.assertRaisesRegex(ValueError, "every model n/a 'Standby refresh"):
            ra.validate_checklist(PASSED_CHECKLIST + row.format("n/a (the ST10 passed)"), "1.0.0")
        self.assertEqual(ra.validate_checklist(PASSED_CHECKLIST + row.format("1.0.0 sha256:1a2b3c4d 2026-12-31"), "1.0.0"), [])

    def test_the_checklist_table_is_read_whole_or_refused(self) -> None:
        """The heading once as a line, the exact header, a row, and no table-like line it skips."""
        row = "| ST20 panel screens, measured | n/a | n/a | open | n/a |\n"
        refused = {
            "row indented": PASSED_CHECKLIST + " " + row,
            "row without its leading pipe": PASSED_CHECKLIST + row.removeprefix("| "),
            "no rows": PASSED_CHECKLIST.rsplit("| Install", 1)[0],
            "header alone": PASSED_CHECKLIST.split("|---")[0],
            "models missing": PASSED_CHECKLIST.replace("| ST10 | ST20 | ST300 |", "|").replace(
                " | 1.0.0 sha256:1a2b3c4d 2026-12-30 |\n", " |\n"),
            "a model twice": PASSED_CHECKLIST.replace("| ST10 |", "| WLA |"),
            "an earlier ### section": "### Release checklist per model (old)\n\n" + PASSED_CHECKLIST.split("\n", 1)[1]
                                      + "\n" + checklist("open"),
            "the heading twice": PASSED_CHECKLIST + "\n" + checklist("open"),
            "a second table": PASSED_CHECKLIST + "\nText.\n\n| Path | WLA |\n|---|---|\n| x | open |\n",
            "no heading line": checklist("1.0.0 sha256:1a2b3c4d 2026-12-30").replace("## Release", "Release"),
        }
        for name, text in refused.items():
            with self.subTest(name):
                done = self.approve("", text=text)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("RELEASE APPROVAL REJECT: ", done.stderr)
        done = self.approve("", text=PASSED_CHECKLIST + "\nText after the table.\n\n## Next\n\n" + row)
        self.assertEqual(done.returncode, 0, done.stderr)

    def test_an_alpha_is_signed_without_the_checklist(self) -> None:
        """The checklist is for a release: an alpha's reports are checked, its open cells are not."""
        done = self.approve("open", asset="SoundTap-1.0.0-alpha.1.stu")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("passed on SoundTap-1.0.0-alpha.1.stu", done.stdout)

    def test_an_acceptance_names_its_release_or_its_line(self) -> None:
        """A cell for 1.0 holds for 1.0.1; a cell for 1.0.0 holds for 1.0.0 only."""
        line = checklist(ACCEPTED)
        exact = checklist(ACCEPTED.replace("for 1.0,", "for 1.0.0,"))
        self.assertEqual(len(ra.validate_checklist(line, "1.0.1")), 1)
        self.assertEqual(len(ra.validate_checklist(exact, "1.0.0")), 1)
        for text, version in ((exact, "1.0.1"), (line, "1.1.0"), (exact, "1.1.0")):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, "accepted untested for"):
                ra.validate_checklist(text, version)

    def test_an_accepted_row_needs_its_reason_risk_date_and_release(self) -> None:
        """A cell not tested without a reason, a risk or a date, or for another release, is refused."""
        for cell in ("not tested for 1.0, accepted 2026-12-29: Risk: animations may run slower",
                     "not tested for 1.0, accepted 2026-12-29: . Risk: animations may run slower",
                     "not tested for 1.0, accepted 2026-12-29: no measurement possible",
                     "not tested for 1.0, accepted 2026-12-29: no measurement possible. Risk:",
                     "not tested for 1.0: no measurement possible. Risk: slower animations",
                     "not tested for 1.0, accepted 2026-13-45: no measurement possible. Risk: slower animations",
                     "not tested for 1.0, accepted 2999-01-01: no measurement possible. Risk: slower animations",
                     "not tested for 1.0, accepted 2026-12-29: no measurement possible. Risk: \u00a0.",
                     "not tested for 1.0, accepted 2026-12-29: \u00a0. Risk: slower animations",
                     "not tested",
                     ACCEPTED.replace("for 1.0", "for 0.9"),
                     ACCEPTED.replace("for 1.0", "for 1.0.1")):
            with self.subTest(cell=cell):
                done = self.approve(cell)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("RELEASE APPROVAL REJECT: ", done.stderr)
                self.assertNotIn("RELEASE APPROVAL OK", done.stdout)

    def test_the_hardware_tests_accept_no_row_untested(self) -> None:
        """The real checklist, 1.0.1's, accepts no cell untested; the made-up rows above prove the form and the refusals.

        A cell accepted for 1.0.0 does not carry to 1.0.1, so none may stand.
        """
        text = (ROOT / "docs/hardware/hardware-test.md").read_text()
        passed = re.sub(r"\| open[^|]*", f"| {MEMORY_PASS} ", text)
        limits = ra.release_known_limits((ROOT / "CHANGELOG.md").read_text(), "1.0.1")
        self.assertEqual(ra.validate_checklist(passed, "1.0.1", limits), [])
        self.assertNotIn("not tested for", "\n".join(ra.checklist_rows(text)))
        # The panel's transfers are checked through its log row, not accepted untested.
        log = [ra.cells(r) for r in ra.checklist_rows(text) if "`oled: SPI transfer failed`" in r]
        self.assertEqual([r[3].startswith("not tested") for r in log], [False])


class SignReleaseTests(unittest.TestCase):
    """sign-release.sh against stubbed gh and sign.sh."""

    def run_sign(self, tag: str, reports: Path | None,  # noqa: PLR0915
                 **options: Unpack[RunOptions]) -> tuple[subprocess.CompletedProcess[str], bool]:
        """Run sign-release.sh for tag; return the run and whether it published.

        publish passes --publish; sig is the asset's .sig; draft is what gh says the release is.
        preview: the preview package of an OS release, "same" (only its installer differs),
        "other" (a payload differs too), "missing", "extra" (a second -preview asset) or "stray" (a second package that is no preview).
        preview_sig is its .sig, by default the asset's statement over its bytes.
        reserve is release.ReservePublicKey in the draft's commit; publishing sets SOUNDTAP_PUBLISHING.
        recovery False: the draft lacks its rescue bundle, which recovery_bundle.py then refuses.
        swapped: the arm64 bundle tar on the draft is not the one release.yml attested.
        """
        publish = options.get("publish", False)
        sig = options.get("sig")
        draft = options.get("draft", True)
        preview = options.get("preview", "same")
        preview_sig = options.get("preview_sig")
        reserve = options.get("reserve", "MCowBQYDK2VwAyEAreserve")
        tmp = Path(self.make_temp_dir())
        release = tmp / "release"
        release.mkdir()
        version = tag.removeprefix("v")
        asset = f"SoundTap-{version}.stu"
        preview_name = f"SoundTap-{version}-preview.stu"
        (release / asset).write_bytes(ASSET)
        (release / (asset + ".sha256")).write_text(f"{sha(ASSET)}  {asset}\n")
        if sig is not None:
            (release / (asset + ".sig")).write_text(sig)
        if tag.startswith("v") and preview != "missing":
            data = PREVIEW if preview != "other" else package(
                **{"soundtap-installer": b"preview", "soundtap-rootfs": b"another rootfs" * 5})
            names = [preview_name, *(["Other-preview.stu"] if preview == "extra" else []), *(["Stray.stu"] if preview == "stray" else [])]
            for name in names:
                (release / name).write_bytes(data)
                (release / f"{name}.sha256").write_text(f"{sha(data)}  {name}\n")
            if preview_sig is None and sig:
                preview_sig = sig.replace(sha(ASSET), sha(data))
            if preview_sig is not None:
                (release / (preview_name + ".sig")).write_text(preview_sig)
        # The rescue bundle's two tars, and the digests release.yml's recovery-attest job attested.
        attested = tmp / "attested"
        for arch in ("x64", "arm64"):
            data = f"{arch} bundle".encode()
            (release / f"SoundTap-{version}-recovery-linux-{arch}.tar").write_bytes(
                b"replaced" if arch == "arm64" and options.get("swapped") else data)
            with attested.open("a") as f:
                f.write(sha(data) + "\n")
        bin_ = tmp / "bin"
        bin_.mkdir()
        log = tmp / "gh.log"
        (bin_ / "gh").write_text(f"""#!/bin/sh
echo "$*" >> {log}
case "$1 $2" in
"release view") if [ "$5" = targetCommitish ]; then echo c0ffee; else echo {'true' if draft else 'false'}; fi ;;
"api -H") printf 'package release\n\nconst ReservePublicKey = "%s"\n' '{reserve}' ;;
"release download") cp {release}/* "$5" ;;
"repo view") echo stein155/soundtap ;;
"attestation verify")
	case " $* " in *" -R stein155/soundtap --signer-workflow stein155/soundtap/.github/workflows/release.yml --source-digest c0ffee "*) ;; *) exit 1 ;; esac
	grep -qx "$(sha256sum < "$3" | cut -d ' ' -f 1)" {attested} ;;
"release upload") for f; do case $f in */soundtouch*) cp "$f" {tmp}/up-$(basename "$f") ;; esac; done ;;
esac
""")
        (bin_ / "gh").chmod(0o755)
        tools = tmp / "tools"
        shutil.copytree(ROOT / "tools/release", tools / "release")
        shutil.copytree(ROOT / "os/support", tmp / "os/support")
        (tools / "__init__.py").touch()
        (tmp / "os/board").mkdir(parents=True)
        # release_approval.py reads the release checklist beside the tools (ReleaseChecklistTest).
        (tmp / "docs/hardware").mkdir(parents=True)
        (tmp / "docs/hardware/hardware-test.md").write_text(PASSED_CHECKLIST)
        shutil.copy(ROOT / "os/board/nand-geometry.json", tmp / "os/board")
        signed = tmp / "sign.log"
        signed_files = tmp / "signed-files.log"
        (tools / "release" / "sign.sh").write_text(
            "#!/bin/sh\n"
            f'echo "$SOUNDTAP_PACKAGE_KIND $SOUNDTAP_SIGN_PROFILE $SOUNDTAP_PACKAGE_VERSION" >> {signed}\n'
            f'for a in "$@"; do basename "$a" >> {signed_files}; touch "$a.sig"; done\n')
        (tools / "release" / "sign.sh").chmod(0o755)
        # feed_check.py verifies real signatures against the compiled keys, which this test has
        # none of (test_feed_check.py covers it): here it only records what it was asked to check.
        (tools / "release" / "feed_check.py").write_text(
            "import sys\n"
            f"open({str(tmp / 'feed_check.log')!r}, 'a').write(' '.join(sys.argv[1:]) + '\\n')\n")
        # recovery_bundle.py has its own test (test_recovery_bundle.py): here it records its checks
        # and refuses a draft without the bundle.
        rescue = tmp / "recovery.log"
        (tools / "release" / "recovery_bundle.py").write_text(
            "import sys\n"
            f"open({str(rescue)!r}, 'a').write(' '.join(sys.argv[1:6]) + '\\n')\n"
            + ("" if options.get("recovery", True) else "sys.exit('recovery_bundle.py: no rescue bundle')\n"))
        env = dict(os.environ, PATH=f"{bin_}:{os.environ['PATH']}",
                   SOUNDTAP_PUBLISHING="true" if options.get("publishing") else "false")
        args = ["sh", str(tools / "release/sign-release.sh")]
        if publish:
            args.append("--publish")
        args.append(tag)
        if reports is not None:
            args.append(str(reports))
        done = subprocess.run(args, check=False, env=env, capture_output=True, text=True)
        self.calls = log.read_text() if log.exists() else ""
        self.read_feeds(tmp)
        self.signed = signed.read_text() if signed.exists() else ""
        self.signed_files = signed_files.read_text().split() if signed_files.exists() else []
        self.rescue_checks = rescue.read_text().splitlines() if rescue.exists() else []
        return done, "--draft=false" in self.calls

    def read_feeds(self, tmp: Path) -> None:
        """Note whether and what the run uploaded, and the checks it asked feed_check.py for."""
        self.uploaded = "release upload" in self.calls
        self.feeds = {n: (tmp / f"up-{n}").read_text() for n in ("soundtouch", "soundtouch-preview")
                      if (tmp / f"up-{n}").exists()}
        self.uploads = list(self.feeds)
        checked = tmp / "feed_check.log"
        self.feed_checks = checked.read_text().splitlines() if checked.exists() else []

    def make_temp_dir(self) -> str:
        """Make a temporary directory removed after the test."""
        d = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, d)
        return d

    def reports(self, **kw: str | tuple[str, str]) -> Path:
        """Write reports into a fresh directory, as write_reports takes kw, and return it."""
        d = Path(self.make_temp_dir()) / "reports"
        write_reports(d, **kw)
        return d

    def test_all_four_models_pass(self) -> None:
        """With passing reports for all four models the release is signed, uploaded and left a draft."""
        done, published = self.run_sign("v1.0.0", self.reports())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.signed, "core production 1.0.0\n")
        self.assertTrue(self.uploaded)
        # Signed, still a draft: the maintainer's bench speakers take it first.
        self.assertFalse(published)

    def test_os_release_without_reports_is_refused(self) -> None:
        """An OS release without reports is refused."""
        done, published = self.run_sign("v1.0.0", None)
        self.assertNotEqual(done.returncode, 0)
        self.assertFalse(self.uploaded)
        self.assertFalse(published)

    def test_missing_wla_report_is_refused(self) -> None:
        """A missing WLA report is refused."""
        done, _published = self.run_sign("v1.0.0", self.reports(skip="wla"))
        self.assertIn("no wla hardware report", done.stderr)
        self.assertFalse(self.uploaded)

    def test_missing_st300_report_is_refused(self) -> None:
        """A missing ST300 report is refused."""
        done, _published = self.run_sign("v1.0.0", self.reports(skip="st300"))
        self.assertIn("no st300 hardware report", done.stderr)
        self.assertFalse(self.uploaded)

    def test_failed_st300_tv_input_is_refused(self) -> None:
        """A failed ST300 TV input check is refused."""
        done, _published = self.run_sign("v1.0.0", self.reports(fail=("st300", "tv-input")))
        self.assertIn("tv-input", done.stderr)
        self.assertFalse(self.uploaded)

    def test_failed_wla_rf_check_is_refused(self) -> None:
        """A failed WLA RF configuration check is refused."""
        done, _published = self.run_sign("v1.0.0", self.reports(fail=("wla", "rf-config")))
        self.assertIn("rf-config", done.stderr)
        self.assertFalse(self.uploaded)

    def test_report_for_other_bytes_is_refused(self) -> None:
        """A report made against other bytes is refused."""
        done, _published = self.run_sign("v1.0.0", self.reports(asset_sha=sha(b"other")))
        self.assertIn("other bytes", done.stderr)
        self.assertFalse(self.uploaded)

    def test_changed_evidence_is_refused(self) -> None:
        """Evidence changed after the report is refused."""
        d = self.reports()
        (d / "hardware-st20-dmesg.txt").write_text("edited afterwards\n")
        done, _published = self.run_sign("v1.0.0", d)
        self.assertIn("hash mismatch", done.stderr)
        self.assertFalse(self.uploaded)

    def test_app_release_is_refused(self) -> None:
        """The retired app tag can never be signed."""
        done, published = self.run_sign("app-v1.0.0", None)
        self.assertNotEqual(done.returncode, 0)
        self.assertFalse(published)
        self.assertFalse(self.uploaded)

    def test_other_tags_are_not_signed(self) -> None:
        """A tag that is no release's is not signed."""
        done, published = self.run_sign("candidate-abc", None)
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.signed, "")
        self.assertFalse(published)

    def test_publish_makes_the_signed_draft_public(self) -> None:
        """--publish makes the signed draft public and latest, signing and uploading nothing."""
        done, published = self.run_sign("v1.0.0", None, publish=True, sig=statement())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertTrue(published)
        self.assertIn("--latest\n", self.calls)
        # Publishing signs nothing and uploads only the feeds.
        self.assertEqual(self.signed, "")
        self.assertEqual(self.uploads, ["soundtouch", "soundtouch-preview"])

    def test_publish_attaches_the_feeds_before_the_release_goes_public(self) -> None:
        """An OS release carries its two feeds, named for its own tag and checked, as assets."""
        done, published = self.run_sign("v1.0.0", None, publish=True, sig=statement())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertTrue(published)
        self.assertLess(self.calls.index("release upload"), self.calls.index("--draft=false"))
        self.assertEqual(len(self.feed_checks), 2)
        self.assertIn("--preview", self.feed_checks[1])
        for name in ("soundtouch", "soundtouch-preview"):
            feed = self.feeds[name]
            self.assertIn('HTTPHOST="https://github.com"', feed)
            self.assertIn('URLPATH="stein155/soundtap/releases/download/v1.0.0"', feed)

    def test_the_rescue_bundle_of_the_tags_commit_is_checked_before_signing_and_publishing(self) -> None:
        """The draft's rescue bundle is checked against the tag's commit; without it nothing is signed or published."""
        for tag, reports in (("v1.0.0", self.reports()), ("v1.0.0-alpha.1", None)):
            with self.subTest(tag=tag):
                done, _ = self.run_sign(tag, reports)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertEqual(self.rescue_checks, [f"check --version {tag[1:]} --commit c0ffee"])
                done, published = self.run_sign(tag, reports, recovery=False)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("no rescue bundle", done.stderr)
                self.assertEqual(self.signed, "")
                self.assertFalse(published)
        done, published = self.run_sign("v1.0.0", None, publish=True, sig=statement())
        self.assertTrue(published, done.stderr)
        self.assertEqual(self.rescue_checks, ["check --version 1.0.0 --commit c0ffee"])
        done, published = self.run_sign("v1.0.0", None, publish=True, sig=statement(), recovery=False)
        self.assertNotEqual(done.returncode, 0)
        self.assertFalse(published)
        self.assertNotIn("release upload", self.calls)

    def test_a_bundle_tar_without_the_release_workflows_provenance_is_neither_signed_nor_published(self) -> None:
        """Each tar's attestation, signed by release.yml for the tag's commit, is verified; a replaced tar stops both."""
        done, _ = self.run_sign("v1.0.0", self.reports())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.calls.count("attestation verify"), 2)
        for publish in (False, True):
            with self.subTest(publish=publish):
                done, published = self.run_sign("v1.0.0", None if publish else self.reports(), publish=publish,
                                                sig=statement() if publish else None, swapped=True)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("SoundTap-1.0.0-recovery-linux-arm64.tar on v1.0.0 has no provenance from release.yml at c0ffee",
                              done.stderr)
                self.assertEqual(self.signed, "")
                self.assertFalse(published)
                self.assertNotIn("release upload", self.calls)

    def test_an_alpha_is_signed_without_reports_and_says_so(self) -> None:
        """ADR 0140: an alpha (X.Y.Z-alpha.N) is signed as a production release without the four hardware reports, and says so."""
        done, published = self.run_sign("v1.0.0-alpha.1", None)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.signed, "core production 1.0.0-alpha.1\n")
        self.assertIn("WITHOUT the four hardware reports", done.stderr)
        self.assertTrue(self.uploaded)
        self.assertFalse(published)

    def test_reports_given_for_an_alpha_are_still_checked(self) -> None:
        """Reports given for an alpha are still checked."""
        done, _ = self.run_sign("v1.0.0-alpha.1", self.reports(fail=("st20", "wifi")))
        self.assertNotEqual(done.returncode, 0)
        self.assertFalse(self.uploaded)

    def test_only_an_alpha_suffix_skips_the_reports(self) -> None:
        """Other suffixes still need the reports (and the real sign.sh refuses their version)."""
        for tag in ("v1.0.0-alpha", "v1.0.0-beta.1", "v1.0.0-rc.1"):
            done, _ = self.run_sign(tag, None)
            self.assertIn("needs the hardware reports", done.stderr, tag)
            self.assertFalse(self.uploaded, tag)

    def test_publish_of_an_alpha_is_a_prerelease_never_latest(self) -> None:
        """A published alpha is a prerelease, never latest."""
        for tag, kind in (("v1.0.0-alpha.2", "core"),):
            done, published = self.run_sign(tag, None, publish=True,
                                            sig=statement(kind=kind, version="1.0.0-alpha.2"))
            self.assertEqual(done.returncode, 0, done.stderr)
            self.assertTrue(published)
            self.assertIn("--draft=false --prerelease --latest=false\n", self.calls)

    def test_publish_of_a_release_is_not_a_prerelease(self) -> None:
        """A published release is not a prerelease."""
        done, _published = self.run_sign("v1.0.0", None, publish=True, sig=statement())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("--draft=false --prerelease=false --latest\n", self.calls)

    def test_publish_of_an_alpha_needs_the_alphas_statement(self) -> None:
        """Publishing an alpha needs the alpha's own statement."""
        done, published = self.run_sign("v1.0.0-alpha.2", None, publish=True,
                                        sig=statement(version="1.0.0"))
        self.assertNotEqual(done.returncode, 0)
        self.assertFalse(published)

    def test_publish_needs_this_releases_statement(self) -> None:
        """Publishing needs a .sig stating this release."""
        for name, sig in {
            "no .sig": None,
            "empty .sig": "",
            "another version": statement(version="0.9.0"),
            "an app": statement(kind="app"),
            "alpha": statement(profile="alpha"),
            "other bytes": statement(data=b"other"),
        }.items():
            done, published = self.run_sign("v1.0.0", None, publish=True, sig=sig)
            self.assertNotEqual(done.returncode, 0, name)
            self.assertFalse(published, name)

    def test_a_release_needs_the_reserve_key_in_its_commit(self) -> None:
        """No release that is not an alpha is signed or published while its commit has no reserve key."""
        reports = Path(self.make_temp_dir())
        write_reports(reports)
        for publish in (False, True):
            with self.subTest(publish=publish):
                done, published = self.run_sign("v1.0.0", None if publish else reports, publish=publish,
                                                sig=statement() if publish else None, reserve="")
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("release.ReservePublicKey is empty in c0ffee, the commit of v1.0.0", done.stderr)
                self.assertIn("contents/app/internal/release/release.go?ref=c0ffee", self.calls)
                self.assertFalse(published)
                self.assertEqual(self.signed, "")
        done, _ = self.run_sign("v1.0.0-alpha.1", None, reserve="")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertNotIn("release.go", self.calls)

    def test_before_a_publish_a_draft_is_signed_again_only_over_its_signed_bytes(self) -> None:
        """sign.yml with publish: a .sig over other bytes refuses; a matching .sig or none signs."""
        reports = Path(self.make_temp_dir())
        write_reports(reports)
        other = statement(data=b"the bytes that were signed")
        for sig, preview_sig in ((other, None), (statement(), other)):
            with self.subTest(sig=sig[:60]):
                done, _ = self.run_sign("v1.0.0", reports, sig=sig, preview_sig=preview_sig, publishing=True)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("is not the bytes its .sig states", done.stderr)
                self.assertEqual(self.signed, "")
        for sig in (statement(), None):
            with self.subTest(sig=sig and sig[:60]):
                done, _ = self.run_sign("v1.0.0", reports, sig=sig, publishing=True)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertEqual(self.signed, "core production 1.0.0\n")
        done, _ = self.run_sign("v1.0.0", reports, sig=other)
        self.assertEqual(done.returncode, 0, done.stderr)
        # sign.yml sets it for a run with publish.
        self.assertIn("          SOUNDTAP_PUBLISHING: ${{ inputs.publish }}\n",
                      (ROOT / ".github/workflows/sign.yml").read_text())

    def test_publish_needs_a_draft(self) -> None:
        """Publishing needs a draft."""
        done, published = self.run_sign("v1.0.0", None, publish=True, sig=statement(),
                                        draft=False)
        self.assertIn("not a draft", done.stderr)
        self.assertFalse(published)

    def test_the_preview_package_is_signed_with_the_release(self) -> None:
        """ADR 0133: the preview package is signed with the release, as the same kind, profile and version over its own bytes."""
        for tag, reports in (("v1.0.0", self.reports()), ("v1.0.0-alpha.1", None)):
            with self.subTest(tag=tag):
                done, published = self.run_sign(tag, reports)
                self.assertEqual(done.returncode, 0, done.stderr)
                self.assertEqual(self.signed, f"core production {tag[1:]}\n")
                self.assertEqual(self.signed_files, [f"SoundTap-{tag[1:]}.stu", f"SoundTap-{tag[1:]}-preview.stu"])
                upload = next(line for line in self.calls.splitlines() if line.startswith("release upload"))
                self.assertIn(f"SoundTap-{tag[1:]}.stu.sig", upload)
                self.assertIn(f"SoundTap-{tag[1:]}-preview.stu.sig", upload)
                self.assertFalse(published)

    def test_an_os_release_without_its_preview_package_is_not_signed(self) -> None:
        """An OS release without exactly one preview package is not signed."""
        for preview in ("missing", "extra"):
            with self.subTest(preview=preview):
                done, _ = self.run_sign("v1.0.0", self.reports(), preview=preview)
                self.assertNotEqual(done.returncode, 0)
                self.assertIn("preview package", done.stderr)
                self.assertEqual(self.signed, "")
                self.assertFalse(self.uploaded)

    def test_a_second_package_in_the_draft_is_not_signed(self) -> None:
        """A draft with a package besides the release's own is refused; nothing is signed or uploaded."""
        done, _ = self.run_sign("v1.0.0", self.reports(), preview="stray")
        self.assertNotEqual(done.returncode, 0)
        self.assertIn("exactly one asset", done.stderr)
        self.assertEqual(self.signed, "")
        self.assertFalse(self.uploaded)

    def test_a_release_is_signed_as_core_production_over_both_packages(self) -> None:
        """The one kind of release signs the asset and its preview twin, as core and production, with the tag's version."""
        done, _ = self.run_sign("v1.0.0", self.reports())
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.signed.split(), ["core", "production", "1.0.0"])
        self.assertEqual(self.signed_files, ["SoundTap-1.0.0.stu", "SoundTap-1.0.0-preview.stu"])

    def test_a_preview_package_with_other_payloads_is_not_signed(self) -> None:
        """A preview package that differs beyond its installer is not signed."""
        done, _ = self.run_sign("v1.0.0", self.reports(), preview="other")
        self.assertNotEqual(done.returncode, 0)
        self.assertIn("only its installer swapped", done.stderr)
        self.assertEqual(self.signed, "")
        self.assertFalse(self.uploaded)

    def test_publish_needs_the_preview_packages_statement_too(self) -> None:
        """Publishing an OS release needs the preview package's own statement too."""
        for name, preview_sig in {
            "no .sig": None,
            "the asset's statement": statement(),
            "another version": statement(version="0.9.0", data=PREVIEW),
            "alpha": statement(profile="alpha", data=PREVIEW),
        }.items():
            with self.subTest(name=name):
                done, published = self.run_sign("v1.0.0", None, publish=True, sig=statement(),
                                                preview_sig=preview_sig or "")
                self.assertNotEqual(done.returncode, 0, name)
                self.assertIn("SoundTap-1.0.0-preview.stu.sig", done.stderr)
                self.assertFalse(published, name)


class FeedPublicationChecks(unittest.TestCase):
    """Exercise each real feed check against its own index and release assets."""

    def test_each_feed_checks_statement_and_asset(self) -> None:
        """Both feeds reject mismatched statements and missing release files."""
        for preview, data in ((False, ASSET), (True, PREVIEW)):
            with self.subTest(preview=preview), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                name = f"SoundTap-1.0.0{'-preview' if preview else ''}.stu"
                asset = root / name
                asset.write_bytes(data)
                signature = root / f"{name}.sig"
                signature.write_text(statement(data=data))
                index = root / "index"
                command = [sys.executable, str(ROOT / "tools/release/mock_update_server.py"),
                           "--serve", str(asset), "--write-index", str(index),
                           "--host", "https://github.com", "--urlpath",
                           "stein155/soundtap/releases/download/v1.0.0"]
                if preview:
                    command.append("--preview")
                subprocess.run(command, check=True, capture_output=True)
                with mock.patch.object(feed_check, "release_keys", return_value=["test-key"]), \
                     mock.patch.object(feed_check, "verify_ed25519", return_value=True):
                    feed_check.check(index, root, preview=preview)
                    for bad in (statement(version="0.9.0", data=data),
                                statement(profile="alpha", data=data),
                                statement(data=b"other")):
                        signature.write_text(bad)
                        with self.assertRaises(feed_check.FeedError):
                            feed_check.check(index, root, preview=preview)
                    signature.write_text(statement(data=data))
                    asset.unlink()
                    with self.assertRaises(feed_check.FeedError):
                        feed_check.check(index, root, preview=preview)
                    asset.write_bytes(data)
                    signature.unlink()
                    with self.assertRaises(feed_check.FeedError):
                        feed_check.check(index, root, preview=preview)

    def test_feed_check_accepts_a_different_self_consistent_tag(self) -> None:
        """The checker has no requested tag: it accepts the tag named by the feed."""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            asset = root / "SoundTap-0.9.0.stu"
            asset.write_bytes(ASSET)
            (root / f"{asset.name}.sig").write_text(statement(version="0.9.0"))
            index = root / "index"
            subprocess.run([sys.executable, str(ROOT / "tools/release/mock_update_server.py"),
                            "--serve", str(asset), "--write-index", str(index),
                            "--host", "https://github.com", "--urlpath",
                            "stein155/soundtap/releases/download/v0.9.0"],
                           check=True, capture_output=True)
            with mock.patch.object(feed_check, "release_keys", return_value=["test-key"]), \
                 mock.patch.object(feed_check, "verify_ed25519", return_value=True):
                _, version = feed_check.check(index, root)
            self.assertEqual(version, "0.9.0")


if __name__ == "__main__":
    unittest.main()
