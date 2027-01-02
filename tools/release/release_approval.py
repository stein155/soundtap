#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Refuse to publish an OS release without passing hardware reports for every model.

SoundTap ships one universal STU (one release for ST10, ST20, WLA and ST300). sign-release.sh runs
this before it signs: each model needs a report in the reports directory, made against the
exact asset bytes being published, with every check passed and every evidence file present
and unchanged. The WLA report also carries its RF configuration evidence. The WLA has no USB-stick
route (dropped 2026-12-01), so its set has no usb-recovery check: it goes back with
soundtap-recovery over ROM USB.

For a release that is not an alpha, the release checklist in docs/hardware/hardware-test.md must
agree: every cell is n/a or names the build it passed on (`1.0.0 sha256:1a2b3c4d 2026-12-30`).
A cell may instead say that its row was not tested for this release, with the date that was
accepted, the reason and the risk (`not tested for 1.0.0, accepted 2026-12-29: <reason>. Risk:
<risk>`); `for 1.0` covers every 1.0.x. Such a cell is never a pass: the approval lists it apart.
The soak's memory row (MEMORY_ROW, once in the checklist of 1.0.0) is never n/a or left untested:
it gives its three figures in one fixed phrase (FIGURES), and a pass holds all three limits. For
1.0.0 only, the maintainer may accept a measured result outside the first two limits after seeing
the figures: `accepted for 1.0.0, 2027-01-02: <reason with the build and the figures>. Risk:
<risk>`, with at least 36 MiB free. A restart, a failed check, too few readings or less free
memory fail the report's soak-12h, which is never accepted, save for 1.0.0 as below.
For 1.0.0 only, two rows may hold a cell accepted with a known limit, the soak's memory row and
the group on the FLAC stream (D.6): `accepted for 1.0.0, <date>: <reason>. Risk: <risk>`. The
memory row's reason gives the build and the three figures; the D.6 row's reason gives the build
with the date of the run (`1.0.0 sha256:1a2b3c4d 2027-01-02`), not after the acceptance, and the
losses measured (`lost 0.1 to 3.3 s about every 48 s`), and one bullet of the known limits of the
release's CHANGELOG section, which are the release notes', names the model (`A group led by a
Wireless Link ... can drop out`). Such a
cell is never a pass: the approval lists it as ACCEPTED. Any other accepted cell is open, and so
is any other cell that is none of these.

A report's check passes as "pass". A check that ran and showed a known limit the release accepted
says so in the same form (`accepted for 1.0.0, 2026-12-31: <reason>. Risk: <risk>`, from
hardware_report.py's verdict "accepted"); it is never a pass either, and the approval lists it apart.
The checks in NEVER_ACCEPTED (install, boot, storage, recovery, security, memory, soak) only pass, with one
exception for 1.0.0 alone: its soak-12h may be accepted when the 12 hours ran on the candidate before
it and the build released differs from that candidate only in parts of the speaker program. The
reason then names the 12 hours on that candidate, sha256:a6bebe1a, with the date of the run and no
restart or failed check (`12.0 hours on 1.0.0 sha256:a6bebe1a 2027-01-01 ... without a restart or a
failed check`), not after the acceptance, and ends with the parts changed (`changed since only in
app/internal/audio, ... and os/ignore-cves.mk`).
1.0.0's reports carried soak-12h where the reports after it carry memory-short (report_checks).

A report records what was tested; it never authorises a hardware action. Making the tests
happen is the maintainer's call, and signing stays a separate, local step.

    release_approval.py --asset SoundTap-X.Y.Z.stu --reports DIR [--checklist hardware-test.md]
                        [--changelog CHANGELOG.md]
"""

import argparse
import datetime
import json
import re
import sys
import textwrap
from pathlib import Path
from typing import NamedTuple

sys.path.insert(0, str(Path(__file__).resolve().parent))
import changelog
import hardware_evidence as hw
import release_gate

WLA_CHECKS = (
    "read-only-preflight",
    "inactive-slot-install",
    "boot-contract",
    "persistent-storage",
    "kernel-log",
    "cold-boots-3",
    "warm-reboots-3",
    "slot-persistence",
    "audio-arbiter",
    "source-lifecycle",
    "snapcast",
    "leds",
    "airplay",
    "spotify",
    "wifi",
    "rf-config",
    "security",
    "memory-short",
    "bootcount-rollback",
)
ST300_CHECKS = (
    "read-only-preflight",
    "inactive-slot-install",
    "boot-contract",
    "persistent-storage",
    "kernel-log",
    "cold-boots-3",
    "warm-reboots-3",
    "slot-persistence",
    "audio-arbiter",
    "source-lifecycle",
    "snapcast",
    "infrared",
    "leds",
    "soundbar-link",
    "tv-input",
    "bass-module",
    "bluetooth",
    "airplay",
    "spotify",
    "wifi",
    "security",
    "memory-short",
    "usb-recovery",
    "bootcount-rollback",
)
MODELS = {
    "st10": {"device": {"model": "SoundTouch 10", "variant": "rhino", "module_type": "sm2"},
             "checks": hw.ST10_CHECKS, "evidence": hw.REQUIRED_EVIDENCE},
    "st20": {"device": {"model": "SoundTouch 20", "variant": "spotty", "module_type": "scm"},
             "checks": hw.ST20_CHECKS, "evidence": hw.REQUIRED_EVIDENCE},
    "wla": {"device": {"model": "SoundTouch Wireless Link Adapter", "variant": "binky",
                       "module_type": "sm2"},
            "checks": WLA_CHECKS, "evidence": (*hw.REQUIRED_EVIDENCE, "rf_config")},
    "st300": {"device": {"model": "SoundTouch 300", "variant": "ginger", "module_type": "sm2"},
              "checks": ST300_CHECKS, "evidence": hw.REQUIRED_EVIDENCE},
}
SCHEMA_VERSION = 2
# Checks a report may never carry as accepted: they pass, or the release waits.
NEVER_ACCEPTED = frozenset({
    "inactive-slot-install", "boot-contract", "persistent-storage", "kernel-log", "cold-boots-3", "warm-reboots-3",
    "slot-persistence", "bootcount-rollback", "usb-recovery", "security", "memory-short", "soak-12h", "read-only-preflight",
})


def report_checks(model: str, version: str | None) -> tuple[str, ...]:
    """Return the checks model's report for version carries: 1.0.0's had the 12-hour soak where later ones have memory-short."""
    checks = MODELS[model]["checks"]
    return tuple("soak-12h" if name == "memory-short" else name for name in checks) if version == "1.0.0" else checks


def validate_report(path: Path, asset: Path, asset_sha: str, model: str) -> list["NotTested"]:
    """Raise ValueError unless path is a passing report for model, made against these asset bytes.

    Return its checks accepted with a known limit, each in the form release_approval reads.
    """
    spec = MODELS[model]
    report = hw.load_report(path)
    hw.require_exact_keys(
        report,
        {"schema_version", "target", "completed_at", "artifact", "device", "checks", "evidence"},
        f"{model} report",
    )
    if report["schema_version"] != SCHEMA_VERSION or report["target"] != model:
        msg = f"{path.name} must be a schema 2 report for target {model}"
        raise ValueError(msg)
    stamp = report["completed_at"]
    if not isinstance(stamp, str) or not hw.TIMESTAMP.fullmatch(stamp):
        msg = f"{model}: completed_at must be an exact UTC timestamp"
        raise ValueError(msg)
    datetime.datetime.strptime(stamp, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=datetime.UTC)
    artifact = report["artifact"]
    hw.require_exact_keys(artifact, {"name", "sha256"}, f"{model} artifact")
    if artifact["name"] != asset.name or artifact["sha256"] != asset_sha:
        msg = f"{model} report was made against other bytes than {asset.name}"
        raise ValueError(msg)
    if report["device"] != spec["device"]:
        msg = f"{model} report device does not match the {model}"
        raise ValueError(msg)
    checks = report["checks"]
    found = ASSET_VERSION.fullmatch(asset.name)
    hw.require_exact_keys(checks, set(report_checks(model, found[1] if found else None)), f"{model} checks")
    limits, failed = [], []
    for name, result in sorted(checks.items()):
        if isinstance(result, str) and result.startswith("accepted"):
            limits.append(accepted_check(result, model, name, found[1] if found else None))
        elif result != "pass":
            failed.append(name)
    if failed:
        raise ValueError(f"{model} hardware checks did not pass: " + ", ".join(failed))
    hw.validate_evidence(path.parent.resolve(), report["evidence"], model, spec["evidence"])
    return limits


def validate(asset: Path, reports: Path) -> list["NotTested"]:
    """Raise ValueError unless every model has a passing report for asset in reports; return the checks accepted."""
    if not asset.is_file():
        msg = f"{asset} is missing"
        raise ValueError(msg)
    asset_sha = hw.sha256(asset)
    limits = []
    for model in MODELS:
        path = reports / f"hardware-{model}.json"
        if not path.is_file():
            msg = f"no {model} hardware report ({path.name}) for this release"
            raise ValueError(msg)
        limits += validate_report(path, asset, asset_sha, model)
        release_gate.validate(model, "stu", "production", "promotion",
                              release_gate.Evidence(hardware=True, wla_rf_config=model == "wla"))
    return limits


CHECKLIST = Path(__file__).resolve().parents[2] / "docs/hardware/hardware-test.md"
CHANGELOG = Path(__file__).resolve().parents[2] / "CHANGELOG.md"
CHECKLIST_HEADING = "## Release checklist per model"
CHECKLIST_HEADER = ["Path", "WLA", "ST10", "ST20", "ST300"]
CHECKLIST_SEPARATOR = re.compile(r"\|(?: *:?-+:? *\|)+")
# A cell passes only as n/a, as a pass that names its build (version, SHA-256, date), or as
# a row accepted untested in the exact form below. Anything else counts as open.
NOT_APPLICABLE = re.compile(r"n/a(?: |$)")
PASSED = re.compile(r"\d+\.\d+\.\d+(?:-alpha\.\d+)? sha256:[0-9a-f]{8} \d{4}-\d{2}-\d{2}(?: |$)")
NOT_TESTED = re.compile(r"not tested for (?P<release>\d+\.\d+(?:\.\d+)?), accepted (?P<date>\d{4}-\d{2}-\d{2}): "
                        r"(?P<reason>.*?)\s*\bRisk: (?P<risk>.*)", re.DOTALL)
ACCEPTED = re.compile(r"accepted for (?P<release>\d+\.\d+(?:\.\d+)?), (?P<date>\d{4}-\d{2}-\d{2}): "
                      r"(?P<reason>.*?)\s*\bRisk: (?P<risk>.*)", re.DOTALL)
# The soak's memory row, its figures and their limits (RELEASING.md, Route to public, step 2). Its
# cell passes within all three limits; for 1.0.0 alone it may be accepted outside the first two.
MEMORY_ROW = "Release soak, memory"
ACCEPTED_FOR = "1.0.0"  # the one release whose memory and D.6 rows may be accepted
FIGURES = re.compile(r"fall (?P<fall>-?\d+(?:\.\d+)?) MiB in hours 6 to 12, (?P<below>-?\d+(?:\.\d+)?) MiB below "
                     r"hours 1 to 2, (?P<free>\d+(?:\.\d+)?) MiB free in hours 11 to 12", re.ASCII)
BUILD = re.compile(r"\b1\.0\.0 sha256:[0-9a-f]{8}\b")  # the candidate an accepted memory cell was measured on
FALL_LIMIT, BELOW_LIMIT, FREE_FLOOR = 1.0, 4.0, 36.0
# The group on the FLAC stream (D.6): accepted for 1.0.0 with the run, its losses and the known limit.
GROUP_ROW = "Multiroom on the FLAC stream (section D.6)"
RUN = re.compile(r"\b1\.0\.0 sha256:[0-9a-f]{8} (?P<date>\d{4}-\d{2}-\d{2})\b", re.ASCII)
LOSSES = re.compile(r"\blost \d+(?:\.\d+)? to \d+(?:\.\d+)? s about every \d+ s\b", re.ASCII)
MODEL_NAMES = {"wla": "Wireless Link", "st10": "SoundTouch 10", "st20": "SoundTouch 20", "st300": "SoundTouch 300"}
# The soak (soak-12h) of the candidate before, carried to 1.0.0 as accepted: that candidate, its 12 hours
# and, at the end of the reason, what changed since: parts of the speaker program under app/, and the CVE
# scan's ignore list, which is not in the image. A path segment holds no empty or dot-only part.
SOAK_CHECK = "soak-12h"
SOAK_RUN = re.compile(r"\b12(?:\.0)? hours on 1\.0\.0 sha256:a6bebe1a (?P<date>\d{4}-\d{2}-\d{2})\b[^.]*"
                      r"\bwithout a restart or a failed check\b", re.ASCII)
_SOAK_PATH = r"(?:app(?:/[\w-]+(?:\.[\w-]+)*)+|os/ignore-cves\.mk)"
SOAK_CHANGED = re.compile(rf"(?<!\bnot )(?<!n't )\bchanged since only in {_SOAK_PATH}(?:, {_SOAK_PATH})*"
                          rf"(?:,? and {_SOAK_PATH})?\.?\Z", re.ASCII)
OPEN_SHOWN = 5  # open cells named in the refusal
ONE_MODEL = "One model is enough"  # a row one model must pass: n/a in all its cells leaves it open
ASSET_VERSION = re.compile(r"SoundTap-(\d+\.\d+\.\d+(?:-[0-9A-Za-z.]+)?)\.stu")


class NotTested(NamedTuple):
    """A checklist cell whose row was not tested for this release, or a report's check with a known limit; accepted so."""

    model: str
    row: str
    date: str
    reason: str
    risk: str
    accepted: bool = False  # a checklist cell accepted with a known limit, not left untested


def cells(line: str) -> list[str]:
    """Split one markdown table line into its cells."""
    return [cell.strip() for cell in line.strip().strip("|").split(" | ")]


def checklist_rows(text: str) -> list[str]:
    """Return the rows of the release checklist table; raise ValueError unless it is the one table there."""
    lines = text.splitlines()
    if lines.count(CHECKLIST_HEADING) != 1:
        msg = f"the hardware test needs '{CHECKLIST_HEADING}' as a heading exactly once"
        raise ValueError(msg)
    section = lines[lines.index(CHECKLIST_HEADING) + 1:]
    section = section[:next((i for i, line in enumerate(section) if line.startswith("## ")), len(section))]
    table = [i for i, line in enumerate(section) if line.startswith("|")]
    if not table or table != list(range(table[0], table[0] + len(table))):
        msg = "the release checklist needs one table"
        raise ValueError(msg)
    stray = [line for i, line in enumerate(section) if "|" in line and i not in table]
    if stray:
        msg = f"the release checklist has a line it cannot read as a row: '{textwrap.shorten(stray[0], 80)}'"
        raise ValueError(msg)
    head, separator, *rows = [section[i] for i in table] + ["", ""]
    if cells(head) != CHECKLIST_HEADER or not CHECKLIST_SEPARATOR.fullmatch(separator):
        msg = f"the release checklist's header is not {', '.join(CHECKLIST_HEADER)}: {head}"
        raise ValueError(msg)
    rows = rows[:-2]
    if not rows:
        msg = "the release checklist has no rows"
        raise ValueError(msg)
    return rows


def cell_state(cell: str, row: str = "") -> str:
    """Say how the release reads one cell of row: 'not tested', 'accepted', 'n/a', 'passed' or 'open'.

    Only the soak's memory row and the group on the FLAC stream (D.6) have an accepted form. The
    memory row is never n/a or untested: its pass gives figures within the limits (memory_problem).
    """
    memory = row.startswith(MEMORY_ROW)
    if cell.startswith("not tested"):
        return "open" if memory else "not tested"
    if cell.startswith("accepted"):
        accepted_row = memory or row.startswith(GROUP_ROW)
        return "accepted" if accepted_row and cell.startswith(f"accepted for {ACCEPTED_FOR}, ") else "open"
    if NOT_APPLICABLE.match(cell):
        return "open" if memory else "n/a"
    return "passed" if PASSED.match(cell) and not (memory and memory_problem(cell)) else "open"


def row_states(values: list[str], row: str) -> list[str]:
    """Return each model cell's state; a one-model row with every cell n/a is open in every cell."""
    states = [cell_state(cell, row) for cell in values]
    if ONE_MODEL in row and set(states) == {"n/a"}:
        return ["open"] * len(states)
    return states


def validate_checklist(text: str, version: str | None, known_limits: str = "") -> list[NotTested]:
    """Raise ValueError unless every release checklist cell passed; return the cells not tested or accepted.

    version is the release's own (1.0.0); a cell not tested names it, or its line (1.0). A memory or
    D.6 cell accepted with a known limit names 1.0.0 and comes back with accepted set; known_limits
    is the release notes' (CHANGELOG.md, release_known_limits), which a D.6 cell needs.
    """
    models = [name.lower() for name in CHECKLIST_HEADER[1:]]
    open_cells, not_tested = [], []
    rows = checklist_rows(text)
    if version == ACCEPTED_FOR and [cells(line)[0].startswith(MEMORY_ROW) for line in rows].count(True) != 1:
        msg = f"the release checklist for {version} needs one row that starts with '{MEMORY_ROW}'"
        raise ValueError(msg)
    for line in rows:
        row, *values = cells(line)
        name = textwrap.shorten(row, 80, placeholder="...")
        if len(values) != len(models):
            msg = f"release checklist row '{name}' has {len(values)} model cells, not {len(models)}"
            raise ValueError(msg)
        states = row_states(values, row)
        if states != [cell_state(cell, row) for cell in values]:
            open_cells.append(f"every model n/a '{name}'")
            continue
        for model, cell, state in zip(models, values, states, strict=True):
            if state == "not tested":
                not_tested.append(accepted(cell, model, name, version))
            elif state == "accepted" and row.startswith(MEMORY_ROW):
                not_tested.append(memory_accepted(cell, model, version))
            elif state == "accepted":
                not_tested.append(group_accepted(cell, model, version, known_limits))
            elif state == "open":
                problem = memory_problem(cell) if row.startswith(MEMORY_ROW) and PASSED.match(cell) else ""
                open_cells.append(f"{model} '{name}'" + (f" ({problem})" if problem else ""))
    if open_cells:
        more = f" and {len(open_cells) - OPEN_SHOWN} more" if len(open_cells) > OPEN_SHOWN else ""
        msg = (f"{len(open_cells)} release checklist cells are open (a cell passes as n/a or as "
               "'<version> sha256:<8 hex> <date>'): " + "; ".join(open_cells[:OPEN_SHOWN]) + more)
        raise ValueError(msg)
    return not_tested


def accepted(cell: str, model: str, row: str, version: str | None) -> NotTested:
    """Read a cell not tested; raise ValueError unless it names this release, a date, a reason and a risk."""
    found = NOT_TESTED.fullmatch(cell)
    if not found or limit_problem(found["reason"], found["risk"]):
        msg = (f"{model} '{row}': a row not tested says 'not tested for X.Y.Z (or X.Y), accepted YYYY-MM-DD: "
               f"<reason>. Risk: <risk>', not '{cell[:80]}'")
        raise ValueError(msg)
    return for_release(found, model, row, f"{model} '{row}' was accepted untested", version)


def memory_figures(text: str) -> dict[str, float] | None:
    """Return the soak's three memory figures when text gives them exactly once, else None."""
    found = list(FIGURES.finditer(text))
    return {key: float(value) for key, value in found[0].groupdict().items()} if len(found) == 1 else None


def memory_problem(cell: str) -> str:
    """Say why a memory cell written as a pass is none, or '' when its figures hold all three limits."""
    f = memory_figures(cell)
    if f is None:
        return ("no pass without the three figures once, as 'fall <x> MiB in hours 6 to 12, <y> MiB below hours 1 to 2, "
                "<z> MiB free in hours 11 to 12'")
    if f["fall"] > FALL_LIMIT or f["below"] > BELOW_LIMIT or f["free"] < FREE_FLOOR:
        return (f"no pass: fall {f['fall']:g} MiB (at most {FALL_LIMIT:g}), {f['below']:g} MiB below (at most "
                f"{BELOW_LIMIT:g}), {f['free']:g} MiB free (at least {FREE_FLOOR:g})")
    return ""


def accepted_cell(cell: str, what: str, version: str | None) -> re.Match:
    """Return the parts of a cell accepted for 1.0.0; raise ValueError naming what unless it has the form and the release."""
    found = ACCEPTED.fullmatch(cell)
    if not found or limit_problem(found["reason"], found["risk"]):
        msg = f"{what} without the form 'accepted for 1.0.0, YYYY-MM-DD: <reason>. Risk: <risk>'"
        raise ValueError(msg)
    if found["release"] != ACCEPTED_FOR or version != ACCEPTED_FOR:
        msg = f"{what} for {found['release']}, on {version}: only 1.0.0 may carry this row accepted"
        raise ValueError(msg)
    return found


def memory_accepted(cell: str, model: str, version: str | None) -> NotTested:
    """Read a memory cell accepted for 1.0.0; raise ValueError unless its reason gives the figures, with enough memory free."""
    what = f"{model} '{MEMORY_ROW}' was accepted"
    found = accepted_cell(cell, what, version)
    figures = memory_figures(cell)
    if figures is None or not FIGURES.search(found["reason"]) or not BUILD.search(found["reason"]):
        msg = f"{what} without its build (1.0.0 sha256:<8 hex>) and the three figures once, in its reason"
        raise ValueError(msg)
    if figures["free"] < FREE_FLOOR:
        msg = f"{what} with less than {FREE_FLOOR:g} MiB free in hours 11 to 12, which is never accepted"
        raise ValueError(msg)
    return for_release(found, model, MEMORY_ROW, what, version)._replace(accepted=True)


def group_accepted(cell: str, model: str, version: str | None, known_limits: str) -> NotTested:
    """Read a D.6 cell accepted for 1.0.0; raise ValueError unless it gives the run and its losses, and the notes the limit."""
    what = f"{model} '{GROUP_ROW}' was accepted"
    found = accepted_cell(cell, what, version)
    runs = [past_day(run["date"], what) for run in RUN.finditer(found["reason"])]
    if not runs or not LOSSES.search(found["reason"]):
        msg = (f"{what} without its build with the date of the run (1.0.0 sha256:<8 hex> YYYY-MM-DD) and the "
               "losses measured ('lost <x> to <y> s about every <n> s') in its reason")
        raise ValueError(msg)
    if max(runs) > past_day(found["date"], what):
        msg = f"{what} on {found['date']}, before its run on {max(runs)}"
        raise ValueError(msg)
    name = MODEL_NAMES[model]
    if not re.search(rf"^- [^\n]*?\bA group led by [^.\n]*\b{name}\b[^.\n]* can drop out\b", known_limits, re.MULTILINE):
        msg = (f"{what}, but the known limits of the release notes (CHANGELOG.md) have no sentence "
               f"'A group led by ... {name} ... can drop out'")
        raise ValueError(msg)
    return for_release(found, model, GROUP_ROW, what, version)._replace(accepted=True)


def release_known_limits(text: str, version: str | None) -> str:
    """Return the known limits of version's CHANGELOG section, one bullet a line, or '' when it has none."""
    try:
        body = changelog.section(text, f"v{version}")
    except ValueError:
        return ""
    found = re.search(r"^### Known limits[ \t]*$(?P<part>.*?)(?=^#|\Z)", body, re.MULTILINE | re.DOTALL)
    bullets = re.split(r"^- ", found["part"], flags=re.MULTILINE)[1:] if found else []
    return "".join(f"- {' '.join(bullet.split())}\n" for bullet in bullets)


def accepted_check(result: str, model: str, check: str, version: str | None) -> NotTested:
    """Read a report's check accepted with a known limit; raise ValueError unless it may be and names it in full."""
    if check in NEVER_ACCEPTED and not (check == SOAK_CHECK and version == ACCEPTED_FOR):
        msg = f"{model} {check} may never be accepted: it passes, or the release waits"
        raise ValueError(msg)
    found = ACCEPTED.fullmatch(result)
    if not found:
        msg = (f"{model} {check}: an accepted check says 'accepted for X.Y.Z (or X.Y), YYYY-MM-DD: <reason>. "
               f"Risk: <risk>', not {result[:80]!r}")
        raise ValueError(msg)
    problem = limit_problem(found["reason"], found["risk"])
    if problem:
        msg = f"{model} {check}: {problem}"
        raise ValueError(msg)
    if check == SOAK_CHECK:
        soak_carried(found, model)
    return for_release(found, model, check, f"{model} {check} was accepted", version)


def soak_carried(found: re.Match, model: str) -> None:
    """Raise ValueError unless an accepted soak names the candidate it ran on, when, and what changed since then."""
    what = f"{model} {SOAK_CHECK} was accepted"
    if found["release"] != ACCEPTED_FOR:
        msg = f"{what} for {found['release']}: only {ACCEPTED_FOR} may carry the soak of the candidate before it"
        raise ValueError(msg)
    runs = [past_day(run["date"], what) for run in SOAK_RUN.finditer(found["reason"])]
    if not runs or not SOAK_CHANGED.search(found["reason"]):
        msg = (f"{what} without the 12 hours on the candidate it ran on with their date and no restart or failed "
               "check ('12.0 hours on 1.0.0 sha256:a6bebe1a YYYY-MM-DD ... without a restart or a failed check') and, "
               "at the end of its reason, the parts changed since ('changed since only in app/..., os/ignore-cves.mk')")
        raise ValueError(msg)
    if max(runs) > past_day(found["date"], what):
        msg = f"{what} on {found['date']}, before its run on {max(runs)}"
        raise ValueError(msg)


def limit_problem(reason: object, risk: object) -> str:
    """Say what keeps a reason and a risk from being read back as written, or '' when nothing does.

    Each needs a word, stays on one line (a line break could forge a line of the approval) and
    holds no 'Risk:', which would move the split between them.
    """
    for what, text in (("reason", reason), ("risk", risk)):
        if not isinstance(text, str) or not re.search(r"\w", text):
            return f"the {what} needs a word"
        if re.search(r"[\r\n]", text):
            return f"the {what} must be one line"
        if "Risk:" in text:
            return f"the {what} must not hold 'Risk:'"
    return ""


def past_day(text: str, what: str) -> datetime.date:
    """Return the day text names; raise ValueError naming what unless it is a real day, not after today (UTC)."""
    try:
        day = datetime.date.fromisoformat(text)
    except ValueError:
        msg = f"{what} on {text}, which is not a date"
        raise ValueError(msg) from None
    if day > datetime.datetime.now(datetime.UTC).date():
        msg = f"{what} on {text}, a day after today (UTC)"
        raise ValueError(msg)
    return day


def for_release(found: re.Match, model: str, row: str, what: str, version: str | None) -> NotTested:
    """Return what found accepted; raise ValueError unless it was accepted for this release or its line on a past day.

    A line (1.0) covers every 1.0.x and their alphas; 1.0.0 covers 1.0.0 only, not 1.0.0-alpha.N.
    """
    line = ".".join((version or "").split("-")[0].split(".")[:2])
    if found["release"] not in {version, line}:
        msg = f"{what} for {found['release']}, not for this release ({version})"
        raise ValueError(msg)
    past_day(found["date"], what)
    return NotTested(model, row, found["date"], found["reason"].strip(), found["risk"].strip())


def main() -> None:
    """Check the reports given on the command line and report the approval."""
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--asset", required=True, type=Path)
    parser.add_argument("--reports", required=True, type=Path)
    parser.add_argument("--checklist", type=Path, default=CHECKLIST)
    parser.add_argument("--changelog", type=Path, default=CHANGELOG)
    args = parser.parse_args()
    found = ASSET_VERSION.fullmatch(args.asset.name)
    version = found[1] if found else None
    alpha = version is not None and "-alpha." in version
    try:
        limits = validate(args.asset, args.reports)
        # An alpha is a prerelease: its reports are checked, the checklist is for a release.
        checked = [] if alpha else validate_checklist(
            args.checklist.read_text(encoding="utf-8"), version,
            release_known_limits(args.changelog.read_text(encoding="utf-8") if args.changelog.is_file() else "", version))
    except (OSError, ValueError, json.JSONDecodeError) as error:
        msg = f"RELEASE APPROVAL REJECT: {error}"
        raise SystemExit(msg) from error
    accepted_cells = [cell for cell in checked if cell.accepted]
    not_tested = [cell for cell in checked if not cell.accepted]
    if not checked and not limits:
        print(f"RELEASE APPROVAL OK: ST10, ST20, WLA and ST300 passed on {args.asset.name}")
        return
    parts = [f"{len(limits)} hardware checks ACCEPTED with a known limit"] if limits else []
    parts += [f"{len(accepted_cells)} checklist cells ACCEPTED with a known limit"] if accepted_cells else []
    parts += [f"{len(not_tested)} checklist cells NOT TESTED for {version} and accepted so"] if not_tested else []
    print(f"RELEASE APPROVAL OK: ST10, ST20, WLA and ST300 passed their checks on {args.asset.name}, "
          f"except {' and '.join(parts)}:")
    for check in limits:
        print(f"  ACCEPTED {check.model} {check.row}, accepted {check.date}: {check.reason} Risk: {check.risk}")
    for cell in accepted_cells:
        print(f"  ACCEPTED {cell.model} '{cell.row}', accepted {cell.date}: {cell.reason} Risk: {cell.risk}")
    for cell in not_tested:
        print(f"  NOT TESTED {cell.model} '{cell.row}', accepted {cell.date}: {cell.reason} Risk: {cell.risk}")


if __name__ == "__main__":
    main()
