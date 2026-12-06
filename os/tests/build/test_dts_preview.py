# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The preview boards' device trees against facts read from Bose's own trees.

A preview tree is a tested board's tree plus what stock changes for that board. Stock's trees are
not in this repository; each test names the stock fact it holds a tree to.
"""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
TREES = ROOT / "os/board/common/dts/ti/omap"

# What the ST10's tree adds for its infrared receiver, by the block each sits in: the receiver
# node, its two UART0 pads (0x170, 0x174) and the hog that drives the transmit pad high.
ST10_IR = {"/": "ir-receiver", "&am33xx_pinmux": "pinmux-ir-pins", "&gpio1": "ir-power-hog"}


def source(name: str) -> str:
    """Return the tree's source with its comments removed."""
    text = (TREES / f"am335x-soundtap-{name}.dts").read_text()
    return re.sub(r"/\*.*?\*/|//[^\n]*", "", text, flags=re.DOTALL)


def children(text: str, block: str) -> str:
    """Return what sits directly in the block of that name, without its nested blocks."""
    start = re.search(rf"^{re.escape(block)} \{{", text, re.MULTILINE).end()
    depth, own = 1, []
    for char in text[start:]:
        depth += (char == "{") - (char == "}")
        if depth == 0:
            break
        if depth == 1:
            own.append(char)
    return "".join(own)


class PreviewTreeTest(unittest.TestCase):
    """A preview tree drops what stock's tree for that board does not use."""

    def test_the_st10_tree_still_has_the_receiver_under_these_names(self) -> None:
        """The names the preview trees delete are the ST10 tree's own."""
        text = source("st10")
        for node in ST10_IR.values():
            self.assertRegex(text, rf"(^|[\s:]){re.escape(node)} \{{", node)

    def test_boards_without_a_receiver_delete_the_st10s(self) -> None:
        """Stock's burns_sm2 and lisa_sm2 trees run no infrared receiver and the ST10's is deleted.

        burns_sm2 keeps the bose,shelby-ir node but disables it, so its UART0 pad group (0x170, 0x174) is never
        applied; lisa_sm2 has no bose,shelby-ir (a plain ti,am3352-uart, status okay) and makes the pads the Bose
        link. A tree that includes the ST10's must delete the receiver, its pads and the hog, or it drives a pad
        stock leaves alone. Each delete must sit in the block that holds the node: dtc ignores one elsewhere.
        """
        for name in ("sa5", "lisa"):
            text = source(name)
            self.assertIn('#include "am335x-soundtap-st10.dts"', text)
            for block, node in ST10_IR.items():
                self.assertIn(f"/delete-node/ {node};", children(text, block), f"{name}: {node} in {block}")

    def test_a_delete_in_another_block_does_not_count(self) -> None:
        """A delete under a nested or another block is not one of the block's own."""
        text = "/ {\n\tleds {\n\t\t/delete-node/ a;\n\t};\n\t/delete-node/ b;\n};\n&gpio1 {\n\t/delete-node/ c;\n};\n"
        self.assertNotIn("/delete-node/ a;", children(text, "/"))
        self.assertIn("/delete-node/ b;", children(text, "/"))
        self.assertNotIn("/delete-node/ b;", children(text, "&gpio1"))
        self.assertIn("/delete-node/ c;", children(text, "&gpio1"))


if __name__ == "__main__":
    unittest.main(verbosity=1)
