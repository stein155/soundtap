# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""docs/owners/music-assistant.md uses Music Assistant 2.11's names and layout."""
import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[3]
DOC = ROOT / "docs/owners/music-assistant.md"


class MusicAssistantDocTest(unittest.TestCase):
    """docs/owners/music-assistant.md against Music Assistant 2.11."""

    def test_names_the_settings_music_assistant_shows(self) -> None:
        """The page names the settings as Music Assistant 2.11 shows them."""
        text = DOC.read_text()
        for name in ("Preferred output protocol", "Playback method", "Continuous stream",
                     "Playback quality", "Streaming mode"):
            self.assertIn(name, text)

    def test_one_player_per_speaker(self) -> None:
        """2.11 lists one player per speaker with its protocols, not a DLNA and an AirPlay player."""
        text = DOC.read_text()
        self.assertIn("one player", text)
        self.assertNotIn("twice", text)
        self.assertNotIn("Flow mode", text)
        self.assertNotIn("output codec", text)


if __name__ == "__main__":
    unittest.main()
