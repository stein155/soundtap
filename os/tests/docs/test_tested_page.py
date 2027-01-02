# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""docs/hardware/tested.md says what the release checklist in hardware-test.md says."""
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools/release"))
import tested_page  # noqa: E402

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

    def test_an_accepted_limit_has_its_own_mark_and_is_not_counted(self) -> None:
        """A cell the approval passes but whose limit was accepted shows 🟡 and counts as not passed."""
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
        # Accepted gets 🟡, a pass whose figures break a limit no tick, and the memory row is never n/a.
        self.assertEqual(tested_page.match(text, titles)["Release soak, memory..."], ["accepted", "open", "open", "open"])
        group = ("accepted for 1.0.0, 2027-01-02: on 1.0.0 sha256:abcdef12 2027-01-02, every listener lost 0.1 to 1.5 s "
                 "about every 48 s. Risk: a group it leads drops out")
        text = CHECKLIST.split("| A row")[0] + f"| Multiroom on the FLAC stream (section D.6): x | {group} | n/a | {group} | open |\n"
        titles = (("Multiroom", (("Multiroom on the FLAC stream...", "Group on FLAC"),)),)
        # The D.6 cell accepted for 1.0.0 gets 🟡 as the memory row's does; an accepted cell in another row stays open.
        self.assertEqual(tested_page.match(text, titles)["Multiroom on the FLAC stream..."], ["accepted", "n/a", "accepted", "open"])
        self.assertEqual(tested_page.ra.cell_state(group, "Spotify on two phones"), "open")
        for cell in ("accepted nonsense", group.replace("for 1.0.0,", "for 1.0.1,")):  # cells the approval refuses
            self.assertEqual(tested_page.ra.cell_state(cell, "Multiroom on the FLAC stream (section D.6): x"), "open")
        page = tested_page.page(tested_page.ra.CHECKLIST.read_text(encoding="utf-8"))
        self.assertIn("🟡 accepted with a known limit, not counted as passed", page)


if __name__ == "__main__":
    unittest.main()
