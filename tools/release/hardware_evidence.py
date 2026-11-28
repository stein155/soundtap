#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The pieces of a release's hardware report that release_approval.py checks it with.

The ST10 and ST20 check sets, the evidence every model's report carries, and the checks of
the evidence files beside a report. release_approval.py holds the WLA and ST300 sets and the
report itself; hardware_report.py writes reports that pass it.
"""

import hashlib
import json
import re
from collections.abc import Iterable
from pathlib import Path

ST10_CHECKS = (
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
    "buttons",
    "infrared",
    "leds",
    "bluetooth",
    "airplay",
    "apple-home",
    "spotify",
    "wifi",
    "security",
    "soak-24h",
    "official-usb-recovery",
    "serial-slot-rollback",
)
ST20_CHECKS = (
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
    "buttons",
    "infrared",
    "oled",
    "bco-network",
    "bco-stock-payloads",
    "airplay",
    "spotify",
    "wifi",
    "security",
    "soak-24h",
    "official-usb-recovery",
    "serial-slot-rollback",
)
REQUIRED_EVIDENCE = ("serial_log", "dmesg", "soundtap_log", "network", "mounts")
SHA256 = re.compile(r"[0-9a-f]{64}")
TIMESTAMP = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z")


class ReportShapeError(ValueError):
    """A report object is not an object or does not hold exactly the expected keys."""


def sha256(path: Path) -> str:
    """Return the SHA-256 of the file at path, in hex."""
    value = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()


def require_exact_keys(value: dict, expected: set[str], label: str) -> None:
    """Raise ValueError unless value is an object with exactly the expected keys."""
    if not isinstance(value, dict):
        msg = f"{label} must be an object"
        raise ReportShapeError(msg)
    if set(value) != expected:
        missing = sorted(expected - set(value))
        extra = sorted(set(value) - expected)
        msg = f"{label} keys differ; missing={missing}, extra={extra}"
        raise ReportShapeError(msg)


def reject_duplicate_keys(pairs: list[tuple[str, object]]) -> dict:
    """Build a JSON object from pairs, raising ValueError on a repeated key."""
    result = {}
    for name, value in pairs:
        if name in result:
            msg = f"duplicate JSON key: {name}"
            raise ValueError(msg)
        result[name] = value
    return result


def load_report(path: Path) -> dict:
    """Load the JSON report at path, refusing duplicate keys."""
    return json.loads(path.read_text(), object_pairs_hook=reject_duplicate_keys)


def validate_evidence(report_dir: Path, evidence: dict, target: str, required: Iterable[str]) -> None:
    """Check that every required evidence file sits next to the report, is non-empty and hashes as recorded."""
    require_exact_keys(evidence, set(required), "evidence")
    evidence_paths = set()
    for name, record in evidence.items():
        require_exact_keys(record, {"path", "sha256"}, f"evidence {name}")
        if not isinstance(record["sha256"], str) or not SHA256.fullmatch(
            record["sha256"],
        ):
            msg = f"evidence {name} SHA-256 is not canonical"
            raise ValueError(msg)
        if not isinstance(record["path"], str) or not record["path"]:
            msg = f"evidence {name} path must be a nonempty string"
            raise ValueError(msg)
        relative = Path(record["path"])
        if (
            relative.is_absolute()
            or relative != Path(relative.name)
            or not relative.name.startswith(f"hardware-{target}-")
        ):
            msg = f"evidence {name} path must be one hardware-{target}-* asset name"
            raise ValueError(
                msg,
            )
        path = (report_dir / relative).resolve()
        if report_dir not in path.parents or not path.is_file():
            msg = f"evidence {name} path is missing or escapes the report directory"
            raise ValueError(msg)
        if path in evidence_paths:
            msg = "evidence records must reference unique files"
            raise ValueError(msg)
        evidence_paths.add(path)
        if path.stat().st_size == 0:
            msg = f"evidence {name} file is empty"
            raise ValueError(msg)
        if sha256(path) != record["sha256"]:
            msg = f"evidence {name} hash mismatch"
            raise ValueError(msg)
