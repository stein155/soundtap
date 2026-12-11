# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""An ALSA underrun on the ST20 must not stop the clocks its McASP gives the aic3256."""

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

    def test_st20_tree_asks_for_it(self) -> None:
        """The ST20's McASP0 carries the property; the portable tree includes the ST20's."""
        dts = (TREES / "am335x-soundtap-st20.dts").read_text()
        node = dts[dts.index("&mcasp0 {"):]
        node = node[:node.index("};")]
        self.assertIn("ti,keep-tx-clocks;", node)
        self.assertIn('#include "am335x-soundtap-st20.dts"',
                      (TREES / "am335x-soundtap-portable.dts").read_text())


if __name__ == "__main__":
    unittest.main()
