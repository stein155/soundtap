# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Tests for dtb_stock_pads.py, which holds the preview boards' pads to Bose's trees."""

import contextlib
import importlib.util
import io
import json
import struct
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location("dtb_stock_pads", ROOT / "os/support/dtb_stock_pads.py")
tool = importlib.util.module_from_spec(spec)
sys.modules["dtb_stock_pads"] = tool
spec.loader.exec_module(tool)

FACTS = json.loads(tool.FACTS.read_text())["boards"]
# One board as the facts file writes it: Bose muxes two pads, and SoundTap sets one of them differently.
BOARD = {"pads": {"0x170": ["0x30"], "0x1b0": ["0x2"]}, "differs": {"0x1b0": {"ours": ["0xa"], "why": "pull off"}}}


def words(*values: int) -> bytes:
    """Return the values as 32-bit cells."""
    return struct.pack(f">{len(values)}I", *values)


def fdt(tree: tuple) -> bytes:
    """Return a flattened device tree for (name, properties, children) nodes."""
    strings = bytearray()

    def node(name: str, props: dict[str, bytes], kids: list) -> bytes:
        out = words(tool.FDT_BEGIN_NODE) + name.encode() + b"\0" * (4 - len(name) % 4)
        for key, value in props.items():
            out += words(tool.FDT_PROP, len(value), len(strings)) + value + b"\0" * (-len(value) % 4)
            strings.extend(key.encode() + b"\0")
        return out + b"".join(node(*kid) for kid in kids) + words(tool.FDT_END_NODE)

    body = node(*tree) + words(9)
    return words(tool.FDT_MAGIC, 16 + len(body) + len(strings), 16, 16 + len(body)) + body + bytes(strings)


def tree(pads: dict[str, list[str]]) -> bytes:
    """Return a compiled tree, in the mainline three-cell form, whose one enabled device asks for these pads."""
    pins = b"".join(words(int(offset, 16), int(value, 16) & ~7, int(value, 16) & 7) for offset, values in pads.items() for value in values)
    return fdt(("", {}, [
        ("pinmux", {"#pinctrl-cells": words(2)}, [("group", {"phandle": words(1), "pinctrl-single,pins": pins}, [])]),
        ("device", {"pinctrl-0": words(1)}, []),
    ]))


def ours(board: str) -> dict[str, list[str]]:
    """Return the pads the facts say SoundTap's tree for a board has."""
    facts = FACTS[board]
    merged = facts["pads"] | {offset: entry["ours"] for offset, entry in facts["differs"].items()}
    return {offset: values for offset, values in merged.items() if values}


class PadsTest(unittest.TestCase):
    """The pads of a compiled tree, as Bose's 3.14 trees and mainline's write them."""

    def test_reads_both_cell_forms_and_skips_devices_that_are_off(self) -> None:
        """Bose's offset-and-value pairs and mainline's three cells give the same pads; a disabled device's group counts for nothing."""
        blob = fdt(("", {}, [
            ("old", {}, [("a", {"phandle": words(1), "pinctrl-single,pins": words(0x170, 0x30, 0x174, 0x100)}, [])]),
            ("new", {"#pinctrl-cells": words(2)}, [
                ("b", {"phandle": words(2), "pinctrl-single,pins": words(0x1b0, 0x08, 2)}, []),
                ("c", {"phandle": words(3), "pinctrl-single,pins": words(0x0e4, 0x08, 7)}, []),
            ]),
            ("uart", {"pinctrl-0": words(1, 2)}, []),
            ("bus", {"status": b"disabled\0"}, [("lamp", {"pinctrl-0": words(3)}, [])]),
        ]))
        self.assertEqual(tool.pads(blob), {"0x170": ["0x30"], "0x174": ["0x0"], "0x1b0": ["0xa"]})

    def test_refuses_what_is_not_a_tree(self) -> None:
        """A file that is no flattened device tree is an error, not an empty set of pads."""
        with self.assertRaises(ValueError):
            tool.pads(b"\0" * 64)


class CheckTest(unittest.TestCase):
    """A preview tree's pads are Bose's, but for the differences on record."""

    def test_accepts_boses_pads_with_the_recorded_difference(self) -> None:
        """A tree as Bose's, with the one difference as recorded, passes."""
        self.assertEqual(tool.check("x.dtb", BOARD, {"0x170": ["0x30"], "0x1b0": ["0xa"]}), [])

    def test_refuses_a_pad_bose_does_not_mux(self) -> None:
        """A pad muxed here and not in Bose's tree, as the ST10's infrared receiver on the SA-5, fails."""
        problems = tool.check("x.dtb", BOARD, {"0x170": ["0x30"], "0x174": ["0xf"], "0x1b0": ["0xa"]})
        self.assertEqual(len(problems), 1)
        self.assertIn("pad 0x174 is ['0xf'], Bose's tree has []", problems[0])

    def test_refuses_a_pad_that_differs_from_bose_unrecorded(self) -> None:
        """A pad set differently from Bose's tree, or dropped, with no entry fails."""
        self.assertEqual(len(tool.check("x.dtb", BOARD, {"0x170": ["0x37"], "0x1b0": ["0xa"]})), 1)
        self.assertEqual(len(tool.check("x.dtb", BOARD, {"0x1b0": ["0xa"]})), 1)

    def test_refuses_a_recorded_difference_that_changed_or_went(self) -> None:
        """An entry holds the pad to what it records; a pad back at Bose's value asks for the entry to go."""
        self.assertIn("SoundTap has ['0xa']", tool.check("x.dtb", BOARD, {"0x170": ["0x30"], "0x1b0": ["0xf"]})[0])
        self.assertIn("take it out", tool.check("x.dtb", BOARD, {"0x170": ["0x30"], "0x1b0": ["0x2"]})[0])


class FactsTest(unittest.TestCase):
    """preview_pads.json is whole, and the check runs over the trees an image carries."""

    def run_main(self, boards: dict[str, dict[str, list[str]]]) -> tuple[int, str]:
        """Run the check over a boot directory holding these trees; return its exit code and what it wrote."""
        with tempfile.TemporaryDirectory() as tmp:
            for name, pads in boards.items():
                (Path(tmp) / name).write_bytes(tree(pads))
            err = io.StringIO()
            with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(err):
                return tool.main([tmp]), err.getvalue()

    def test_every_board_is_a_tree_the_image_installs(self) -> None:
        """Each board is a preview tree that post-build.sh requires in /boot, and none of the four tested models' trees."""
        required = (ROOT / "os/board/image/post-build.sh").read_text()
        for name in FACTS:
            self.assertIn(f" {name}", required)
            self.assertNotIn(name, ("rhino_sm2.dtb", "binky_sm2.dtb", "ginger_sm2.dtb", "spotty_scm.dtb"))

    def test_every_difference_differs_and_says_why(self) -> None:
        """An entry names a pad SoundTap sets differently from Bose, and carries its reason."""
        for name, facts in FACTS.items():
            self.assertRegex(facts["sha256"], r"^[0-9a-f]{64}$")
            for offset, entry in facts["differs"].items():
                self.assertNotEqual(entry["ours"], facts["pads"].get(offset, []), f"{name} {offset}")
                self.assertGreater(len(entry["why"]), 20, f"{name} {offset}")

    def test_passes_the_trees_the_facts_describe(self) -> None:
        """Trees with exactly the recorded pads pass."""
        self.assertEqual(self.run_main({name: ours(name) for name in FACTS}), (0, ""))

    def test_fails_when_one_preview_tree_drifts(self) -> None:
        """One pad of one board off the record fails the run and names the board and the pad."""
        boards = {name: ours(name) for name in FACTS}
        boards["taigan_scm.dtb"]["0x188"] = ["0x37"]
        code, err = self.run_main(boards)
        self.assertEqual(code, 1)
        self.assertEqual(err.count("\n"), 1)
        self.assertIn("taigan_scm.dtb: pad 0x188", err)


if __name__ == "__main__":
    unittest.main()
