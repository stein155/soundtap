# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Keep supported models, untested ones, previews and installation exclusions distinct."""
import json
import pathlib
import re
import sys
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools/release"))
import release_approval  # noqa: E402

RELEASE_NAMES = {"ST10": "SoundTouch 10", "ST20": "SoundTouch 20 Series I",
                "WLA": "Wireless Link adapter", "ST300": "SoundTouch 300"}


def cells(line: str) -> list[str]:
    """Return the stripped cells of a Markdown table row."""
    return [c.strip() for c in line.strip().strip("|").split("|")]


def release_models() -> list[str]:
    """Return the models the release checklist has a column for."""
    lines = (ROOT / "docs/hardware/hardware-test.md").read_text().splitlines()
    return cells(next(row for row in lines if row.startswith("| Path | ")))[1:]


class ModelStatus(unittest.TestCase):
    """Every release model is labelled Tested on hardware."""

    def test_the_checklist_covers_the_four_release_models(self) -> None:
        """The release checklist covers the four models."""
        self.assertEqual(sorted(release_models()), sorted(RELEASE_NAMES))

    def test_readme(self) -> None:
        """The README names the software and directs owners to the matrix."""
        readme = (ROOT / "README.md").read_text()
        self.assertIn("Bose SoundTouch speakers", readme)
        self.assertIn("docs/owners/compatibility.md", readme)
        self.assertNotIn(", ".join(RELEASE_NAMES.values()), readme)

    def test_the_readmes_speakers_have_the_matrix_status(self) -> None:
        """Each speaker to click in the README says what the matrix says about it."""
        readme = (ROOT / "README.md").read_text()
        tiles = dict(re.findall(r"<b>([^<]+)</b></a><br>\S+ ([^<]+)</td>", readme))
        text = (ROOT / "docs/owners/compatibility.md").read_text()
        matrix = dict(re.findall(r"^\| ([^|]+) \| ([^|]+) \|$", text, re.MULTILINE))
        self.assertEqual(len(tiles), 8)
        for name, status in tiles.items():
            with self.subTest(model=name):
                # "Series I and II" stands for a row each, "SoundTouch 30" for all its series.
                rows = [name.replace(" and II", ""), name.replace("I and II", "II"), f"{name} Series I, II and III"]
                self.assertEqual({matrix[row] for row in rows if row in matrix}, {status})

    def test_model_status(self) -> None:
        """Release models and Series II are Tested on hardware; every other model is labelled untested or a preview."""
        text = (ROOT / "docs/owners/compatibility.md").read_text()
        rows = [cells(line) for line in text.splitlines()
                if line.startswith(("| SoundTouch", "| Wireless"))]
        supported = [row[0] for row in rows if row[1] == "Tested on hardware"]
        expected = [RELEASE_NAMES[key] for key in release_models()] + ["SoundTouch 20 Series II"]
        self.assertCountEqual(supported, expected)
        untested = [row[0] for row in rows if row[1] == "Not tested yet"]
        self.assertCountEqual(untested, ["SoundTouch 20 Series III", "SoundTouch 30 Series I, II and III"])
        previews = [row for row in rows if row[1] not in {"Tested on hardware", "Not tested yet"}]
        self.assertTrue(previews)
        self.assertEqual({row[1] for row in previews}, {"Preview, not validated"})

    def test_the_untested_models_are_the_boards_marked_so(self) -> None:
        """What the matrix calls Not tested yet is what os/models.json marks untested, and no release model is."""
        variants = json.loads((ROOT / "os/models.json").read_text())["variants"]
        untested = {name: v for name, v in variants.items() if v.get("untested")}
        self.assertEqual({(v["product"], v["module_type"]) for v in untested.values()},
                         {("SoundTouch 20", "sm2"), ("SoundTouch 30", "sm2"), ("SoundTouch 30", "scm")})
        approved = {spec["device"]["variant"] for spec in release_approval.MODELS.values()}
        self.assertFalse(approved & set(untested), "an untested board has no hardware report to approve a release")
        text = (ROOT / "docs/owners/compatibility.md").read_text()
        self.assertIn("Without an answer within 24 hours, or without a network in the first hour after switching on", text)

    def test_blocked_models_are_not_in_the_table(self) -> None:
        """The Lifestyle 600/650 module is named as refused, never listed as installable."""
        text = (ROOT / "docs/owners/compatibility.md").read_text()
        self.assertIn("Lifestyle 600/650 module", text)
        self.assertFalse([line for line in text.splitlines()
                          if line.startswith("|") and "600/650" in line])


if __name__ == "__main__":
    unittest.main()
