# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""An ALSA underrun must not stop the clocks a McASP gives its converter."""

import re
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

    def test_patch_keeps_the_module_awake(self) -> None:
        """Once playback ran, a closed stream does not let runtime PM idle the McASP.

        An idle module stops its clocks as a stop does, so every aplay close and reopen (a
        daemon restart, the AUX sink's reopen) would plop the codec just the same.
        """
        patch = PATCH.read_text()
        self.assertIn("+\t\tif (mcasp->keep_tx_clocks && !mcasp->tx_clocks_held) {\n"
                      "+\t\t\tpm_runtime_get_noresume(mcasp->dev);", patch)
        self.assertIn("+\t    !mcasp->keep_tx_clocks) {", patch)

    def test_i2s_trees_ask_for_it(self) -> None:
        """Every McASP that clocks a converter over I2S (op-mode 0) carries the property.

        The ST20, ST10 and WLA drive BCLK and WCLK with no pull on the pads, and so would any
        new model with an analog codec: the rule is per node, not per known model. A tree that
        includes another inherits its node and may not delete the property. The ST300's
        McASP0 and the WLA's McASP1 send S/PDIF (op-mode 1), whose clocks never leave the
        board.
        """
        i2s = []
        for tree in sorted(TREES.glob("am335x-soundtap-*.dts")):
            dts = tree.read_text()
            self.assertNotIn("/delete-property/ ti,keep-tx-clocks", dts, tree.name)
            for node in re.findall(r"(?ms)^&(mcasp\d) \{\n(.*?)^\};", dts):
                if re.search(r"op-mode = <0>;", node[1]):
                    i2s.append(tree.name)
                    self.assertIn("ti,keep-tx-clocks;", node[1], f"{tree.name} {node[0]}")
        for name in ("st20", "st10", "wla"):
            self.assertIn(f"am335x-soundtap-{name}.dts", i2s)
        for name, base in (("portable", "st20"), ("sa5", "st10"), ("st20-iii", "st10"),
                           ("lisa", "st10"), ("lisa-scm", "st20")):
            self.assertIn(f'#include "am335x-soundtap-{base}.dts"',
                          (TREES / f"am335x-soundtap-{name}.dts").read_text(), name)


if __name__ == "__main__":
    unittest.main()
