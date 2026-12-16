# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Keep release hardware, untested models and installation exclusions distinct."""
import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3]
TESTED_NAMES = {"ST10": "SoundTouch 10", "ST20": "SoundTouch 20 Series I",
                "WLA": "Wireless Link adapter", "ST300": "SoundTouch 300"}


def cells(line: str) -> list[str]:
    """Return the stripped cells of a Markdown table row."""
    return [c.strip() for c in line.strip().strip("|").split("|")]


def release_models() -> list[str]:
    """Return the models the release checklist has a column for."""
    lines = (ROOT / "docs/hardware/hardware-test.md").read_text().splitlines()
    return cells(next(row for row in lines if row.startswith("| Path | ")))[1:]


class ModelStatus(unittest.TestCase):
    """Every release model is called Supported."""

    def test_the_checklist_covers_the_four_release_models(self) -> None:
        """The release checklist covers the four models."""
        self.assertEqual(sorted(release_models()), sorted(TESTED_NAMES))

    def test_readme(self) -> None:
        """The README directs owners to the matrix instead of repeating a model list."""
        readme = (ROOT / "README.md").read_text()
        self.assertIn("Bose SoundTouch speakers", readme)
        self.assertIn("docs/owners/compatibility.md", readme)
        self.assertNotIn(", ".join(TESTED_NAMES.values()), readme)

    def test_hardware_status(self) -> None:
        """Every release model has run on hardware. Previews and exclusions stay separate."""
        text = (ROOT / "docs/owners/compatibility.md").read_text()
        rows = [cells(line) for line in text.splitlines() if line.startswith("| ")]
        tested = [row[1] for row in rows if row[0] == "Tested on hardware"]
        expected = [TESTED_NAMES[key] for key in release_models()]
        self.assertCountEqual(", ".join(tested).split(", "), expected)
        untested = ", ".join(row[1] for row in rows if row[0] == "Expected to work, not yet tested")
        self.assertIn("SoundTouch 20 Series II", untested.split(", "))
        self.assertIn("SoundTouch 30", untested)
        blocked = ", ".join(row[1] for row in rows if row[0] == "Installation blocked")
        self.assertIn("Lifestyle 600/650", blocked)

    def test_compatibility_matrix(self) -> None:
        """The compatibility matrix's overall status is Supported for all four models."""
        text = (ROOT / "docs/owners/compatibility.md").read_text()
        line = next(row for row in text.splitlines() if row.startswith("| Overall status"))
        self.assertEqual(cells(line)[1:], ["Supported"] * 4)


if __name__ == "__main__":
    unittest.main()
