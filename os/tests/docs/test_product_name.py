# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The docs call the product SoundTap, not SoundTap Core or Core.

Since ADR 0140 there is one release, named SoundTap; "Core" was the name of one of two lanes.
CHANGELOG.md keeps the old name in its history, and a dated record of an old build (such as
"0.1.0-alpha.9 Core release build") names that build as it was called then.
"""
import re
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
HISTORY = {"CHANGELOG.md", "docs/hardware/install-records.md"}
# "Core" as a word, except right after a version, where it names an old build.
CORE = re.compile(r"(?<![\w.-])(?<!\d )Core\b")


def docs() -> list:
    """Return the tracked Markdown files outside vendored code."""
    out = subprocess.run(["git", "ls-files", "*.md"], cwd=ROOT, check=True, capture_output=True, text=True)
    return [p for p in out.stdout.split() if not p.startswith("app/vendor/") and p not in HISTORY]


class ProductName(unittest.TestCase):
    """No doc names a Core release or SoundTap Core."""

    def test_no_core_lane(self) -> None:
        """No doc uses Core as a product name."""
        found = []
        for path in docs():
            for number, line in enumerate((ROOT / path).read_text(errors="replace").splitlines(), 1):
                if CORE.search(re.sub(r"\d+\.\d+\.\d+(-[\w.]+)? Core\b", "", line)):
                    found.append(f"{path}:{number}")
        self.assertEqual(found, [], "call it SoundTap, a release or the system")

    def test_the_check_sees_a_core_lane(self) -> None:
        """The pattern finds the lane's name and leaves an old build's name alone."""
        line = "Every Core release carries two packages"
        self.assertTrue(CORE.search(re.sub(r"\d+\.\d+\.\d+(-[\w.]+)? Core\b", "", line)))
        line = "on 0.1.0-alpha.9 Core release build"
        self.assertFalse(CORE.search(re.sub(r"\d+\.\d+\.\d+(-[\w.]+)? Core\b", "", line)))


if __name__ == "__main__":
    unittest.main()
