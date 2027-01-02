# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""docs/hardware/tested.md says what the release checklist in hardware-test.md says."""
import subprocess
import sys
import unittest
from pathlib import Path
from typing import ClassVar
from unittest import mock

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools/release"))
import tested_page  # noqa: E402

NA = tested_page.MARK["n/a"]

CHECKLIST = """## Release checklist per model

| Path | WLA | ST10 | ST20 | ST300 |
| --- | --- | --- | --- | --- |
| A row nobody gave a title | open | n/a | open | open |
| Spotify on two phones | open | open | open | open |
| Spotify on two speakers | open | open | open | open |
"""


class TestedPageTest(unittest.TestCase):
    """The generated overview against the checklist."""

    def test_page_is_current(self) -> None:
        """The page is what tested_page.py writes from the checklist today."""
        run = subprocess.run([sys.executable, "tools/release/tested_page.py", "--check"], cwd=ROOT,
                             capture_output=True, text=True, check=False)
        self.assertEqual(run.returncode, 0, run.stderr)

    def test_names_a_row_without_a_title(self) -> None:
        """A checklist row without a title is named, and so is a title left without its row."""
        with self.assertRaises(ValueError) as caught:
            tested_page.match(CHECKLIST)
        self.assertIn("checklist row 'A row nobody gave a title' has no title", str(caught.exception))
        self.assertIn("title for 'TuneIn' matches no checklist row", str(caught.exception))
        self.assertIn("checklist row 'Spotify on two phones' has no title", str(caught.exception))

    def test_names_a_key_that_matches_two_rows(self) -> None:
        """A key that ends in ... and starts two rows is named with one of them."""
        titles = (("Sound sources", (("A row nobody gave a title", "A"), ("Spotify on two...", "B"))),)
        with self.assertRaises(ValueError) as caught:
            tested_page.match(CHECKLIST, titles)
        self.assertEqual(str(caught.exception),
                         "key 'Spotify on two...' matches more than one checklist row, 'Spotify on two speakers' among them")

    def test_an_accepted_limit_has_its_own_state_and_is_not_counted(self) -> None:
        """A cell the approval passes but whose limit was accepted is accepted, not passed."""
        accepted = "1.0.0 sha256:abcdef12 2027-01-01 (the line fell 6 MiB, over the 2 MiB limit, accepted on 2027-01-01)"
        text = (CHECKLIST.split("| A row")[0]
                + f"| Spotify on two phones | {accepted} | open | n/a | 1.0.0 sha256:abcdef12 2027-01-01 (played) |\n")
        titles = (("Sound sources", (("Spotify on two phones", "Two phones"),)),)
        self.assertEqual(tested_page.match(text, titles)["Spotify on two phones"], ["accepted", "open", "n/a", "passed"])
        self.assertEqual(tested_page.ra.cell_state(accepted), "passed")  # the approval still takes the cell
        memory = ("accepted for 1.0.0, 2027-01-01: fall 2.60 MiB in hours 6 to 12, 3.1 MiB below hours 1 to 2, "
                  "46.0 MiB free in hours 11 to 12. Risk: a speaker that runs out of memory restarts itself")
        over = ("1.0.0 sha256:abcdef12 2027-01-01 (fall 2.60 MiB in hours 6 to 12, 3.1 MiB below hours 1 to 2, "
                "46.0 MiB free in hours 11 to 12)")
        text = (CHECKLIST.split("| A row")[0] + f"| Release soak, memory (step 2) | {memory} | {over} | n/a | open |\n")
        titles = (("Reliability", (("Release soak, memory...", "Memory"),)),)
        # Accepted stays accepted, a pass whose figures break a limit no tick, and the memory row is never n/a.
        self.assertEqual(tested_page.match(text, titles)["Release soak, memory..."], ["accepted", "open", "open", "open"])
        group = ("accepted for 1.0.0, 2027-01-02: on 1.0.0 sha256:abcdef12 2027-01-02, every listener lost 0.1 to 1.5 s "
                 "about every 48 s. Risk: a group it leads drops out")
        text = CHECKLIST.split("| A row")[0] + f"| Multiroom on the FLAC stream (section D.6): x | {group} | n/a | {group} | open |\n"
        titles = (("Multiroom", (("Multiroom on the FLAC stream...", "Group on FLAC"),)),)
        # The D.6 cell accepted for 1.0.0 is accepted as the memory row's is; an accepted cell in another row stays open.
        self.assertEqual(tested_page.match(text, titles)["Multiroom on the FLAC stream..."], ["accepted", "n/a", "accepted", "open"])
        self.assertEqual(tested_page.ra.cell_state(group, "Spotify on two phones"), "open")
        for cell in ("accepted nonsense", group.replace("for 1.0.0,", "for 1.0.1,")):  # cells the approval refuses
            self.assertEqual(tested_page.ra.cell_state(cell, "Multiroom on the FLAC stream (section D.6): x"), "open")

    HEAD = CHECKLIST.split("| A row")[0]
    LIMIT = "1.0.0 sha256:abcdef12 2027-01-01 (two phones took turns, one dropped, accepted on 2027-01-01)"
    PLAYED = "1.0.0 sha256:abcdef12 2027-01-01 (played)"
    TITLES: ClassVar[tuple] = ((
        "Sound sources", (("Spotify on two phones", "Two phones"), ("Spotify on two speakers", "Two speakers"))),
        ("Reliability", (("Release soak, memory...", "Memory"),)))

    @staticmethod
    def memory(fall: str, free: str, *, accepted: bool = False) -> str:
        """Return a memory cell with these figures, accepted for 1.0.0 or passed."""
        figures = f"fall {fall} MiB in hours 6 to 12, 3.1 MiB below hours 1 to 2, {free} MiB free in hours 11 to 12"
        if accepted:
            return f"accepted for 1.0.0, 2027-01-01: on 1.0.0 sha256:abcdef12, {figures}. Risk: it restarts itself"
        return f"1.0.0 sha256:abcdef12 2027-01-01 ({figures})"

    def page(self, phones: str, memory: str) -> str:
        """Return the page for a phones row and a memory row under the test's titles."""
        played = " | ".join([self.PLAYED] * 4)
        return tested_page.page(self.HEAD + f"| Spotify on two phones | {phones} |\n| Spotify on two speakers | {played} |\n"
                                f"| Release soak, memory (step 2) | {memory} |\n", self.TITLES)

    def test_the_memory_row_shows_its_figures_and_the_limits_missed(self) -> None:
        """The memory row shows the free memory of every speaker, never a tick; a footnote names the limits missed."""
        memory = " | ".join([self.memory("1.34", "47.0", accepted=True), self.memory("0.71", "45.5"),
                             self.memory("1.16", "44.9", accepted=True), self.memory("0.73", "45.4")])
        with mock.patch.object(tested_page, "RELEASE", "1.0.0"):  # the soak, and so this row, was 1.0.0's
            page = self.page(" | ".join([self.PLAYED] * 4), memory)
        self.assertIn("| Memory ¹ | 47 MiB | 46 MiB | 45 MiB | 45 MiB |\n\n¹ Our limits: at least 36 MiB free, a fall "
                      "of at most 1 MiB over the last six hours, and at most 4 MiB less than in the first hours. "
                      "Wireless Link (1.3 MiB) and SoundTouch 20 (1.2 MiB) fell slightly more over the last six hours, "
                      "so they are not counted as passed; we accepted that for this release. We found no leak. The 12 hours "
                      "ran on the last build before the group fix, not on this release's own package.\n", page)
        self.assertNotIn("🟡", page)
        self.assertEqual(page.count("¹"), 2)
        self.assertIn(f"\n✅ passed · {NA} not tested on this speaker", page)  # no open cell, so no open mark in the legend
        self.assertIn("Passed: Wireless Link 2 of 3 (1 accepted) · SoundTouch 10 3 of 3 · SoundTouch 20 2 of 3 "
                      "(1 accepted) · SoundTouch 300 3 of 3.", page)

    def test_an_open_cell_keeps_the_open_mark_and_so_far(self) -> None:
        """With an open cell the legend shows the open mark and the counts say so far; all passed, no footnote."""
        memory = " | ".join([self.memory("0.5", "46.0"), "open", self.memory("0.5", "44.4"), "open"])
        page = self.page(f"{self.PLAYED} | open | n/a | {self.PLAYED}", memory)
        self.assertIn("| Memory | 46 MiB | ⬜ | 44 MiB | ⬜ |", page)
        self.assertIn(f"✅ passed · ⬜ still open · {NA} not tested on this speaker", page)
        self.assertIn("Passed so far: Wireless Link 3 of 3 · SoundTouch 10 1 of 3 · SoundTouch 20 2 of 2", page)
        self.assertNotIn("¹", page)

    def test_a_section_for_one_speaker_shows_only_its_column(self) -> None:
        """A section whose rows apply to one speaker alone shows only that speaker's column, named in the heading."""
        titles = (("Display", (("Spotify on two phones", "Two phones"), ("Spotify on two speakers", "Two speakers"))),)
        page = tested_page.page(self.HEAD + f"| Spotify on two phones | n/a | n/a | {self.PLAYED} | n/a |\n"
                                f"| Spotify on two speakers | n/a | n/a | open | n/a |\n", titles)
        self.assertIn("## Display (SoundTouch 20 only)\n\n| Test | SoundTouch 20 |\n| --- | :---: |\n"
                      "| Two phones | ✅ |\n| Two speakers | ⬜ |\n", page)

    def test_an_accepted_cell_elsewhere_or_unnamed_fails(self) -> None:
        """An accepted cell outside the memory row, or a memory limit the footnote does not name, fails."""
        held = " | ".join([self.memory("0.5", "46.0")] * 4)
        with self.assertRaises(ValueError) as caught:
            self.page(" | ".join([self.LIMIT] + [self.PLAYED] * 3), held)
        self.assertEqual(str(caught.exception),
                         "checklist row 'Spotify on two phones' has an accepted cell, which the overview cannot show")
        below = self.memory("0.5", "46.0", accepted=True).replace("3.1 MiB below", "5.0 MiB below")
        with self.assertRaises(ValueError) as caught:
            self.page(" | ".join([self.PLAYED] * 4), " | ".join([below] + [self.memory("0.5", "46.0")] * 3))
        self.assertIn("accepted for the Wireless Link for a limit the footnote does not name", str(caught.exception))
        with self.assertRaises(ValueError) as caught:
            tested_page.memory_row("Memory", ["passed"] * 4, ["1.0.0 sha256:abcdef12 2027-01-01 (held)"] * 4)
        self.assertIn("has no 'MiB free in hours 11 to 12' figure for the Wireless Link", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
