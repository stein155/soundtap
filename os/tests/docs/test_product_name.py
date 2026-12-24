# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The docs call the product SoundTap, not by the old lane name Core.

Since ADR 0140 there is one release, named SoundTap; "Core" was the name of one of two lanes.
CHANGELOG.md keeps the old name in its history, and a dated record of an old build (such as
"0.1.0-alpha.9 Core release build") names that build as it was called then. The hyphenated
asset name "SoundTap-Core-" is left alone: releases up to alpha.22 are named that way.
"""
import json
import re
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
HISTORY = {"CHANGELOG.md"}
# "Core" as a word; right after a version it names an old build and is left alone.
CORE = re.compile(r"(?<![\w.-])Core\b")
OLD_BUILD = re.compile(r"\d+\.\d+\.\d+(-[\w.]+)? Core\b")


def names_core(line: str) -> bool:
    """Return whether line uses Core as a product name."""
    return bool(CORE.search(OLD_BUILD.sub("", line)))


def descriptions(node: object) -> list:
    """Return every description string in a parsed OpenAPI document."""
    if isinstance(node, dict):
        own = [node["description"]] if isinstance(node.get("description"), str) else []
        return own + [d for value in node.values() for d in descriptions(value)]
    if isinstance(node, list):
        return [d for value in node for d in descriptions(value)]
    return []


def docs() -> list:
    """Return the tracked Markdown files outside vendored code."""
    out = subprocess.run(["git", "ls-files", "*.md"], cwd=ROOT, check=True, capture_output=True, text=True)
    return [p for p in out.stdout.split() if not p.startswith("app/vendor/") and p not in HISTORY]


class ProductName(unittest.TestCase):
    """No doc uses Core as a product name."""

    def test_no_core_lane(self) -> None:
        """No doc uses Core as a product name."""
        found = []
        for path in docs():
            for number, line in enumerate((ROOT / path).read_text(errors="replace").splitlines(), 1):
                if names_core(line):
                    found.append(f"{path}:{number}")
        self.assertEqual(found, [], "call it SoundTap, a release or the system")

    def test_no_core_lane_in_the_api_docs(self) -> None:
        """No description in openapi.json, which /api/docs shows, uses Core as a product name."""
        spec = json.loads((ROOT / "app/internal/web/openapi.json").read_text())
        self.assertEqual([d for d in descriptions(spec) if names_core(d)], [], "call it SoundTap or a release")

    def test_the_check_sees_a_core_lane(self) -> None:
        """The pattern finds the lane's name and leaves an old build's name alone."""
        self.assertTrue(names_core("Every Core release carries two packages"))
        self.assertFalse(names_core("on 0.1.0-alpha.9 Core release build"))
        self.assertFalse(names_core("the WLAN core and app/internal/core"))


if __name__ == "__main__":
    unittest.main()
