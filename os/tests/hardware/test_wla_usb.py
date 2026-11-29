# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The WLA's USB controllers in its kernel device tree: usb0 alone, as in stock binky_sm2.dtb."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
WLA_DTS = ROOT / "os/board/common/dts/ti/omap/am335x-soundtap-wla.dts"


def overrides(source: str) -> dict[str, dict[str, str]]:
    """Return the top-level `&label { ... }` blocks of a tree: label -> property -> value.

    Child nodes are dropped, so a property belongs to the block it is written in.
    Comments are dropped first. A label written twice keeps the later value, as dtc does.
    """
    source = re.sub(r"/\*.*?\*/", "", source, flags=re.DOTALL)
    source = re.sub(r"//[^\n]*", "", source)
    blocks: dict[str, dict[str, str]] = {}
    for m in re.finditer(r"^&(\w+)\s*\{", source, flags=re.MULTILINE):
        depth, i = 1, m.end()
        while depth:
            depth += {"{": 1, "}": -1}.get(source[i], 0)
            i += 1
        body, nested = source[m.end():i - 1], None
        while nested != body:  # child nodes, innermost first
            nested, body = body, re.sub(r"[\w@,.:+-]+\s*\{[^{}]*\}\s*;", "", body)
        props = blocks.setdefault(m.group(1), {})
        for stmt in filter(None, (part.strip() for part in body.split(";"))):
            name, _, value = stmt.partition("=")
            props[name.strip()] = value.strip().strip('"')
    return blocks


class OverridesTests(unittest.TestCase):
    """The parser on small trees, so the WLA assertions below rest on something tested."""

    def test_reads_status_and_skips_nested_nodes_and_comments(self) -> None:
        """A child node's status is not the parent's, and a commented-out line does not count."""
        tree = ('&usb1 {\n\t/* status = "okay"; */\n\tstatus = "disabled";\n'
                '\tchild { status = "okay"; };\n};\n&usb0 {\n\tdr_mode = "peripheral";\n};\n')
        got = overrides(tree)
        self.assertEqual(got["usb1"], {"status": "disabled"})
        self.assertEqual(got["usb0"], {"dr_mode": "peripheral"})

    def test_a_later_block_wins(self) -> None:
        """Two blocks for one label merge, the later value winning."""
        got = overrides('&usb1 {\n\tstatus = "okay";\n};\n&usb1 {\n\tstatus = "disabled";\n};\n')
        self.assertEqual(got["usb1"]["status"], "disabled")


class WlaUsbTests(unittest.TestCase):
    """What the WLA tree asks of the AM335x's two MUSB controllers."""

    def setUp(self) -> None:
        """Parse the WLA tree."""
        self.blocks = overrides(WLA_DTS.read_text())

    def test_usb0_is_the_gadget(self) -> None:
        """usb0, the micro-B port, is the gadget console's controller."""
        self.assertEqual(self.blocks["usb0"].get("dr_mode"), "peripheral")
        self.assertEqual(self.blocks["usb0"].get("status"), "okay")
        self.assertEqual(self.blocks["usb0_phy"].get("status"), "okay")

    def test_usb1_and_its_phy_are_off(self) -> None:
        """usb1 and its PHY are disabled, as stock binky_sm2.dtb has them.

        am33xx.dtsi gives neither a status, so leaving them out of this tree would leave them
        on: the tree has to say it. As a host on the Wireless Link, usb1 (musb-hdrc.1) logged
        VBUS_ERROR in a_wait_vrise.
        """
        self.assertEqual(self.blocks["usb1"].get("status"), "disabled")
        self.assertEqual(self.blocks["usb1_phy"].get("status"), "disabled")
        self.assertNotIn("dr_mode", self.blocks["usb1"])


if __name__ == "__main__":
    unittest.main()
