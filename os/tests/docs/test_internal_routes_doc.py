# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""ADR 0108 names the same internal routes as openapi.json's x-soundtap-internal.

The ADR spells the internal set out for people; openapi.json lists it for clients, and a Go test
holds that list to the registered routes. A route added to one list only drifts from the other.
"""
import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
ADR = ROOT / "docs/decisions/0108-http-api-compatibility-for-1-0.md"
OPENAPI = ROOT / "app/internal/web/openapi.json"


def adr_routes() -> set:
    """Return the routes the ADR's sentence on the internal set names, none without it."""
    text = " ".join(ADR.read_text().split())
    sentence = re.search(r"The internal set is (.*?)\. Internal routes may change", text)
    return set(re.findall(r"`((?:GET|POST|PUT|DELETE|PATCH) /[^`]*)`", sentence.group(1) if sentence else ""))


class InternalRoutesDoc(unittest.TestCase):
    """ADR 0108 against openapi.json."""

    def test_adr_lists_every_internal_route(self) -> None:
        """The ADR and openapi.json name the same internal routes."""
        listed = set(json.loads(OPENAPI.read_text())["x-soundtap-internal"]["routes"])
        self.assertEqual(sorted(adr_routes() ^ listed), [], "align ADR 0108 with openapi.json")


if __name__ == "__main__":
    unittest.main()
