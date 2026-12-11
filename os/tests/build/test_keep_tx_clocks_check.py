# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""os/support/keep_tx_clocks_check.py: the built kernel and trees keep the McASP clocks."""

import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "os/support"))

import keep_tx_clocks_check as check  # noqa: E402

TREE = """/dts-v1/;
/ {
\tocp {
\t\ttarget-module@48038000 {
\t\t\tmcasp@0 {
\t\t\t\tcompatible = "ti,am33xx-mcasp-audio";
\t\t\t\tstatus = "okay";
\t\t\t\top-mode = <0x00>;
%s\t\t\t};
\t\t};
\t\ttarget-module@4803c000 {
\t\t\tmcasp@0 {
\t\t\t\tstatus = "okay";
\t\t\t\top-mode = <0x01>;
\t\t\t};
\t\t};
\t};
};
"""


class KeepTxClocksCheckTest(unittest.TestCase):
    """An I2S McASP without the property, or a kernel without the patch, fails the build."""

    def test_i2s_node_needs_the_property(self) -> None:
        """Only the enabled I2S node counts; the S/PDIF one needs nothing."""
        self.assertEqual(check.i2s_without_property(TREE % ""), ["mcasp@0"])
        self.assertEqual(check.i2s_without_property(TREE % "\t\t\t\tti,keep-tx-clocks;\n"), [])
        disabled = (TREE % "").replace('status = "okay";\n\t\t\t\top-mode = <0x00>',
                                       'status = "disabled";\n\t\t\t\top-mode = <0x00>')
        self.assertEqual(check.i2s_without_property(disabled), [])

    def test_kernel_and_tree(self) -> None:
        """A kernel without the patch fails, and so does a tree without the property."""
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp)
            dtc = d / "dtc"
            dtc.write_text(f"#!{sys.executable}\nimport sys\nsys.stdout.write(open(sys.argv[-1]).read())\n")
            dtc.chmod(0o755)
            good, bad = d / "good.dtb", d / "bad.dtb"
            good.write_text(TREE % "\t\t\t\tti,keep-tx-clocks;\n")
            bad.write_text(TREE % "")
            patched, stock = d / "vmlinux", d / "vmlinux-stock"
            patched.write_bytes(b"\0ti,keep-tx-clocks\0")
            stock.write_bytes(b"\0ti,tx-clock-only\0")
            self.assertEqual(check.main([str(patched), str(dtc), str(good)]), 0)
            self.assertEqual(check.main([str(patched), str(dtc), str(good), str(bad)]), 1)
            self.assertEqual(check.main([str(stock), str(dtc), str(good)]), 1)

    def test_image_build_runs_it(self) -> None:
        """post-image.sh runs the check on the kernel and every tree it ships."""
        text = (ROOT / "os/board/image/post-image.sh").read_text()
        self.assertIn('support/keep_tx_clocks_check.py" \\\n\t"${BUILD_DIR}/linux-${kver}/vmlinux"', text)
        self.assertIn('"${images}"/*.dtb', text)


if __name__ == "__main__":
    unittest.main()
