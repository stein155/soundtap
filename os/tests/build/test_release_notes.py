# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Tests for the release notes tools/release/notes.py writes."""

import importlib.util
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location(
    "notes", Path(__file__).parents[3] / "tools/release/notes.py")
notes = importlib.util.module_from_spec(spec)
spec.loader.exec_module(notes)


class ReleaseNotes(unittest.TestCase):
    """The notes for each lane, alphas and the preview package."""

    def test_first_os_release(self) -> None:
        """The first Core release says so and names its package and checksum."""
        text = notes.render(notes.Release("0.1.0", "SoundTap-Core-0.1.0.stu", "ab" * 32), "", [])
        self.assertIn("## SoundTap 0.1.0", text)
        self.assertIn("The first SoundTap release", text)
        self.assertIn("SoundTap-Core-0.1.0.stu", text)
        self.assertIn("ab" * 32, text)

    def test_an_alpha_says_it_is_one(self) -> None:
        """An alpha's notes say it is an alpha; a release's never mention one."""
        alpha = notes.render(notes.Release("0.1.0-alpha.1", "a", "00"), "", [])
        self.assertIn("**This is an alpha**", alpha)
        self.assertNotIn("alpha", notes.render(notes.Release("1.0.0", "a", "00"), "", []))

    def test_groups(self) -> None:
        """Commit subjects are grouped, other changes first, against the previous tag."""
        subjects = ["Fix the preset start", "ci: cache ccache", "docs: README", "Add a sleep timer"]
        text = notes.render(notes.Release("0.2.0", "a.stu", "00"), "os-v0.1.0", subjects)
        for head in ("**Changes**", "**Fixes**", "**Build and CI**", "**Documentation**"):
            self.assertIn(head, text)
        self.assertLess(text.index("**Changes**"), text.index("**Fixes**"))
        self.assertIn("Compared with os-v0.1.0.", text)

    def test_install_steps_name_the_signature(self) -> None:
        """A production speaker refuses an upload without its .sig."""
        asset = "SoundTap-Core-0.1.0.stu"
        text = notes.render(notes.Release("0.1.0", asset, "00"), "", [])
        self.assertIn(f"**{asset}.sig**", text)
        self.assertIn("both files together", text)

    def test_the_preview_package_has_its_section_and_checksum(self) -> None:
        """ADR 0133: the preview package is an asset of its own, with its own signature."""
        preview = ("SoundTap-Core-0.1.0-preview.stu", "cd" * 32)
        text = notes.render(notes.Release("0.1.0", "SoundTap-Core-0.1.0.stu", "ab" * 32, preview=preview),
                            "", [])
        self.assertIn("### Preview package", text)
        self.assertIn("**SoundTap-Core-0.1.0-preview.stu.sig**", text)
        self.assertIn(f"`{'cd' * 32}  SoundTap-Core-0.1.0-preview.stu`", text)
        self.assertNotIn("Preview package", notes.render(notes.Release("0.1.0", "a", "00"), "", []))


if __name__ == "__main__":
    unittest.main()
