# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Tests for the release notes tools/release/notes.py writes."""

import importlib.util
import json
import re
import unittest
from pathlib import Path
from unittest import mock

spec = importlib.util.spec_from_file_location(
    "notes", Path(__file__).parents[3] / "tools/release/notes.py")
notes = importlib.util.module_from_spec(spec)
spec.loader.exec_module(notes)
ROOT = Path(__file__).parents[3]
CHANGED = "#### Fixed\n\n- A fix."


class ReleaseNotes(unittest.TestCase):
    """The notes for each lane, alphas and the preview package."""

    def test_alpha_48(self) -> None:
        """The notes of 0.1.0-alpha.48 from its CHANGELOG.md section: no commit list, every supported model, both update routes."""
        version, asset = "0.1.0-alpha.48", "SoundTap-0.1.0-alpha.48.stu"
        changed = notes.changes(version, (ROOT / "CHANGELOG.md").read_text())
        text = notes.render(notes.Release(version, asset, "ab" * 32,
                                          preview=("SoundTap-0.1.0-alpha.48-preview.stu", "cd" * 32)), changed)
        lines = [line for line in text.splitlines() if line.strip()]
        self.assertEqual(len(lines), len(set(lines)), [line for line in lines if lines.count(line) > 1])
        for line in lines:
            # A commit subject: "fix(app): ...", a merge, a release or a screenshot commit.
            self.assertIsNone(re.search(r"^- [a-z]+(\([^)]*\))?!?: |^- Merge |(?i:screenshot|chore\(release\))",
                                        line), line)
        self.assertIn("Podcasts hosted by Acast now play.", text)
        # The speaker shows the notes from "What changed" on (ReleaseNotes.tsx).
        self.assertIn("\n### What changed\n", text)
        self.assertIn("\n#### Fixed\n", text)
        supported = text.split("### Supported speakers")[1].split("###")[0]
        table = json.loads((ROOT / "docs/installer/versions.json").read_text())
        self.assertEqual([line[2:] for line in supported.splitlines() if line.startswith("- ")],
                         [f"Bose {rule['model']}" for rule in table["supported"]])
        self.assertIn("- Bose SoundTouch 300\n", supported)
        update = text.split("### How to update")[1].split("###")[0]
        self.assertLess(update.index("tap **Update** and confirm once"), update.index("**Other ways → Upload a file**"))
        self.assertIn("SoundTap app", update)

    def test_no_other_maker_is_named(self) -> None:
        """The notes' own words name Bose, who makes the speakers, and no other maker's speaker brand."""
        text = notes.render(notes.Release("0.1.0", "a.stu", "00", preview=("p.stu", "11")), CHANGED)
        self.assertIn("Bose SoundTouch 10", text)
        for brand in ("Sonos", "JBL", "Sony", "Bang & Olufsen", "B&O", "Harman", "Denon", "Marshall",
                      "Yamaha", "Ultimate Ears", "Bowers", "Libratone", "Teufel", "Philips", "Samsung", "LG "):
            self.assertNotIn(brand, text)

    def test_what_changed_is_the_changelog_section(self) -> None:
        """What changed is the tag's section, its headings under the notes' own; a missing one stops the notes."""
        log = "# Changelog\n\n## [v0.2.0] - 2026-12-01\n\n### Fixed\n\n- A fix.\n\n## [v0.1.0] - 2026-11-01\n\n- Old.\n"
        self.assertEqual(notes.changes("0.2.0", log), "#### Fixed\n\n- A fix.")
        with self.assertRaisesRegex(ValueError, "no '## \\[v0.3.0\\]"):
            notes.changes("0.3.0", log)

    def test_a_section_never_withdraws_its_release(self) -> None:
        """A line starting with Withdrawn: would hide the release from every speaker (RELEASING.md)."""
        log = "## [v0.2.0] - 2026-12-01\n\n- A fix.\nWithdrawn: oops\n"
        with self.assertRaisesRegex(ValueError, "withdraws"):
            notes.changes("0.2.0", log)
        self.assertEqual((ROOT / "app/internal/update/update.go").read_text().count(
            f'const WithdrawnMarker = "{notes.WITHDRAWN}"'), 1)

    def test_first_os_release(self) -> None:
        """The notes name the release, its package and its checksum."""
        text = notes.render(notes.Release("0.1.0", "SoundTap-0.1.0.stu", "ab" * 32), CHANGED)
        self.assertIn("## SoundTap 0.1.0", text)
        self.assertIn("SoundTap-0.1.0.stu", text)
        self.assertIn("ab" * 32, text)

    def test_an_alpha_says_it_is_one(self) -> None:
        """An alpha's notes say it is an alpha; a release's never mention one."""
        alpha = notes.render(notes.Release("0.1.0-alpha.1", "a", "00"), CHANGED)
        self.assertIn("**This is an alpha**", alpha)
        self.assertNotIn("alpha", notes.render(notes.Release("1.0.0", "a", "00"), CHANGED))

    def test_install_steps_name_the_signature(self) -> None:
        """A production speaker refuses an upload without its .sig."""
        asset = "SoundTap-0.1.0.stu"
        text = notes.render(notes.Release("0.1.0", asset, "00"), CHANGED)
        self.assertIn(f"**{asset}.sig**", text)
        self.assertIn("both files together", text)

    def test_the_preview_package_has_its_section_and_checksum(self) -> None:
        """ADR 0133: the preview package is an asset of its own, with its own signature."""
        preview = ("SoundTap-0.1.0-preview.stu", "cd" * 32)
        text = notes.render(notes.Release("0.1.0", "SoundTap-0.1.0.stu", "ab" * 32, preview=preview),
                            CHANGED)
        self.assertIn("### Preview package", text)
        self.assertIn("**SoundTap-0.1.0-preview.stu.sig**", text)
        self.assertIn(f"`{'cd' * 32}  SoundTap-0.1.0-preview.stu`", text)
        self.assertNotIn("Preview package", notes.render(notes.Release("0.1.0", "a", "00"), CHANGED))

    def test_the_untested_models_are_named_and_not_as_tested(self) -> None:
        """ADR 0146: the notes name every untested model, say it was not tested and what the owner answers."""
        text = notes.render(notes.Release("1.0.0", "SoundTap-1.0.0.stu", "ab" * 32,
                                          preview=("SoundTap-1.0.0-preview.stu", "cd" * 32)), CHANGED)
        section = text.split("### Models not tested yet")[1].split("###")[0]
        table = json.loads((ROOT / "docs/installer/versions.json").read_text())
        self.assertEqual([line[2:] for line in section.splitlines() if line.startswith("- ")],
                         [rule["model"] for rule in table["untested"]])
        for words in ("nobody has run SoundTap on one yet", "was not tested on them", "24 hours", "a network in the first hour after switching on"):
            self.assertIn(words, section)
        with mock.patch.object(notes, "models", lambda kind: [] if kind == "untested" else ["M"]):
            self.assertNotIn("not tested yet", notes.render(notes.Release("1.0.0", "a", "00"), CHANGED))


if __name__ == "__main__":
    unittest.main()
