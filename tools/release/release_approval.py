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

The release checklist in docs/hardware/hardware-test.md must agree: no cell of it may be open.
A cell may say that its row was not tested for this release, with the date that was accepted,
the reason and the risk (`not tested for 1.0, accepted 2026-12-29: <reason>. Risk: <risk>`).
Such a cell is never a pass: the approval lists it apart.

A report records what was tested; it never authorises a hardware action. Making the tests
happen is the maintainer's call, and signing stays a separate, local step.

    release_approval.py --asset SoundTap-X.Y.Z.stu --reports DIR [--checklist hardware-test.md]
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
    "soak-24h",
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
    "soak-24h",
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


def validate_report(path: Path, asset: Path, asset_sha: str, model: str) -> None:
    """Raise ValueError unless path is a passing report for model, made against these asset bytes."""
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
    hw.require_exact_keys(checks, set(spec["checks"]), f"{model} checks")
    failed = sorted(name for name, result in checks.items() if result != "pass")
    if failed:
        raise ValueError(f"{model} hardware checks did not pass: " + ", ".join(failed))
    hw.validate_evidence(path.parent.resolve(), report["evidence"], model, spec["evidence"])


def validate(asset: Path, reports: Path) -> None:
    """Raise ValueError unless every model has a passing report for asset in reports."""
    if not asset.is_file():
        msg = f"{asset} is missing"
        raise ValueError(msg)
    asset_sha = hw.sha256(asset)
    for model in MODELS:
        path = reports / f"hardware-{model}.json"
        if not path.is_file():
            msg = f"no {model} hardware report ({path.name}) for this release"
            raise ValueError(msg)
        validate_report(path, asset, asset_sha, model)
        release_gate.validate(model, "stu", "production", "promotion",
                              release_gate.Evidence(hardware=True, wla_rf_config=model == "wla"))


CHECKLIST = Path(__file__).resolve().parents[2] / "docs/hardware/hardware-test.md"
CHECKLIST_HEADING = "## Release checklist per model"
CHECKLIST_COLUMNS = {"WLA": "wla", "ST10": "st10", "ST20": "st20", "ST300": "st300"}
NOT_TESTED = re.compile(r"not tested for (?P<release>\d+\.\d+), accepted (?P<date>\d{4}-\d{2}-\d{2}): "
                        r"(?P<reason>.*?)\s*\bRisk: (?P<risk>.*)", re.DOTALL)
OPEN_SHOWN = 5  # open cells named in the refusal
ASSET_RELEASE = re.compile(r"SoundTap-(\d+)\.(\d+)\.\d+(?:-[0-9A-Za-z.]+)?\.stu")


class NotTested(NamedTuple):
    """A checklist cell whose row was not tested for this release, and accepted so."""

    model: str
    row: str
    date: str
    reason: str
    risk: str


def cells(line: str) -> list[str]:
    """Split one markdown table line into its cells."""
    return [cell.strip() for cell in line.strip().strip("|").split(" | ")]


def validate_checklist(text: str, release: str | None) -> list[NotTested]:
    """Raise ValueError if a release checklist cell is open; return the cells not tested and accepted.

    release is the release's major.minor (1.0 for 1.0.0); a cell not tested must name it.
    """
    if CHECKLIST_HEADING not in text:
        msg = f"the hardware test has no '{CHECKLIST_HEADING}'"
        raise ValueError(msg)
    section = text.split(CHECKLIST_HEADING, 1)[1].split("\n## ", 1)[0]
    lines = [line for line in section.splitlines() if line.startswith("|")]
    head = cells(lines[0]) if lines else []
    if not head or any(name not in CHECKLIST_COLUMNS for name in head[1:]):
        msg = f"the release checklist's columns are not {', '.join(CHECKLIST_COLUMNS)}: {head}"
        raise ValueError(msg)
    models = [CHECKLIST_COLUMNS[name] for name in head[1:]]
    open_cells, not_tested = [], []
    for line in lines[2:]:
        row, *values = cells(line)
        name = textwrap.shorten(row, 80, placeholder="...")
        if len(values) != len(models):
            msg = f"release checklist row '{name}' has {len(values)} model cells, not {len(models)}"
            raise ValueError(msg)
        for model, cell in zip(models, values, strict=True):
            if cell.lower().startswith("open"):
                open_cells.append(f"{model} '{name}'")
            elif cell.lower().startswith("not tested"):
                not_tested.append(accepted(cell, model, name, release))
    if open_cells:
        more = f" and {len(open_cells) - OPEN_SHOWN} more" if len(open_cells) > OPEN_SHOWN else ""
        msg = f"{len(open_cells)} release checklist cells are open: " + "; ".join(open_cells[:OPEN_SHOWN]) + more
        raise ValueError(msg)
    return not_tested


def accepted(cell: str, model: str, row: str, release: str | None) -> NotTested:
    """Read a cell not tested; raise ValueError unless it names this release, a date, a reason and a risk."""
    found = NOT_TESTED.fullmatch(cell)
    if not found or not found["reason"].strip(" .") or not found["risk"].strip(" ."):
        msg = (f"{model} '{row}': a row not tested says 'not tested for X.Y, accepted YYYY-MM-DD: "
               f"<reason>. Risk: <risk>', not '{cell[:80]}'")
        raise ValueError(msg)
    if found["release"] != release:
        msg = f"{model} '{row}' was accepted untested for {found['release']}, not for this release ({release})"
        raise ValueError(msg)
    datetime.date.fromisoformat(found["date"])
    return NotTested(model, row, found["date"], found["reason"].strip(), found["risk"].strip())


def main() -> None:
    """Check the reports given on the command line and report the approval."""
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--asset", required=True, type=Path)
    parser.add_argument("--reports", required=True, type=Path)
    parser.add_argument("--checklist", type=Path, default=CHECKLIST)
    args = parser.parse_args()
    found = ASSET_RELEASE.fullmatch(args.asset.name)
    release = f"{found[1]}.{found[2]}" if found else None
    try:
        validate(args.asset, args.reports)
        not_tested = validate_checklist(args.checklist.read_text(encoding="utf-8"), release)
    except (OSError, ValueError, json.JSONDecodeError) as error:
        msg = f"RELEASE APPROVAL REJECT: {error}"
        raise SystemExit(msg) from error
    if not not_tested:
        print(f"RELEASE APPROVAL OK: ST10, ST20, WLA and ST300 passed on {args.asset.name}")
        return
    print(f"RELEASE APPROVAL OK: ST10, ST20, WLA and ST300 passed their checks on {args.asset.name}, "
          f"except {len(not_tested)} checklist cells NOT TESTED for {release} and accepted so:")
    for cell in not_tested:
        print(f"  NOT TESTED {cell.model} '{cell.row}', accepted {cell.date}: {cell.reason} Risk: {cell.risk}")


if __name__ == "__main__":
    main()
