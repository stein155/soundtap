# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""An ALSA underrun must not stop the clocks a McASP gives its converter."""

import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCH = ROOT / "os/board/rootfs/linux-patches/0012-asoc-davinci-mcasp-keep-tx-clocks.patch"
TREES = ROOT / "os/board/common/dts/ti/omap"


class KeepTxClocks(unittest.TestCase):
    """Kernel patch 0012 and the trees that use it."""

    def test_patch_keeps_clocks_on_a_playback_stop(self) -> None:
        """The property is read from the tree and keeps clocks and frame sync out of reset on a stop.

        Without it every underrun writes GBLCTLX to 0 and turns ACLKX and AHCLKX into inputs; they
        have no pull on the ST20, so the codec lost its clocks and the speaker plopped loudly
        (found 2026-12-11).
        """
        patch = PATCH.read_text()
        self.assertIn('+\tmcasp->keep_tx_clocks = of_property_read_bool(np, "ti,keep-tx-clocks");', patch)
        self.assertIn("+\tif ((mcasp_is_synchronous(mcasp) && mcasp->streams) ||\n"
                      "+\t    mcasp->keep_tx_clocks)\n"
                      " \t\tval =  TXHCLKRST | TXCLKRST | TXFSRST;", patch)

    def test_i2s_trees_ask_for_it(self) -> None:
        """Every McASP0 that clocks a converter over I2S carries the property.

        The ST20, ST10 and WLA drive BCLK and WCLK with no pull on the pads. The portable
        includes the ST20's tree, the SA5 and the ST20 Series III the ST10's. The ST300's
        McASP0 and the WLA's McASP1 send S/PDIF, whose clocks never leave the board.
        """
        for name in ("st20", "st10", "wla"):
            dts = (TREES / f"am335x-soundtap-{name}.dts").read_text()
            node = dts[dts.index("&mcasp0 {"):]
            node = node[:node.index("\n};")]
            self.assertIn("ti,keep-tx-clocks;", node, name)
        for name, base in (("portable", "st20"), ("sa5", "st10"), ("st20-iii", "st10")):
            self.assertIn(f'#include "am335x-soundtap-{base}.dts"',
                          (TREES / f"am335x-soundtap-{name}.dts").read_text(), name)

if __name__ == "__main__":
    unittest.main()
