#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The underrun plop fix must be in what ships: kernel patch 0012 and the trees that use it.

Without ti,keep-tx-clocks every ALSA underrun stops the McASP clocks an I2S codec runs on,
and the ST20 gives a loud plop each time (2026-12-11). The patch applies at build time and
the property sits in the trees, so either can be lost without a test failing: a kernel bump
whose patch set no longer carries 0012, or a new tree that leaves the property out. This
checks the built kernel and every built tree:

    keep_tx_clocks_check.py VMLINUX DTC DTB...

The kernel must contain the property's name (the driver reads it), and every enabled McASP
in I2S mode (op-mode 0) must carry it. Exit 1 otherwise.
"""

import argparse
import re
import subprocess
import sys
from pathlib import Path

PROPERTY = "ti,keep-tx-clocks"


def i2s_without_property(dts: str) -> list[str]:
    """Return the enabled I2S McASP nodes in decompiled dts that lack the property."""
    missing = []
    for name, body in re.findall(r"(?ms)^\s*(mcasp@[0-9a-f]+) \{\n(.*?)^\s*\};", dts):
        enabled = 'status = "disabled"' not in body
        if enabled and re.search(r"op-mode = <0x0*0>;", body) and f"{PROPERTY};" not in body:
            missing.append(name)
    return missing


def main(argv: list[str] | None = None) -> int:
    """Check the kernel and each tree."""
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("vmlinux", type=Path)
    parser.add_argument("dtc", type=Path)
    parser.add_argument("dtbs", nargs="+", type=Path)
    args = parser.parse_args(argv)
    errors = []
    if PROPERTY.encode() not in args.vmlinux.read_bytes():
        errors.append(f"{args.vmlinux.name} does not read {PROPERTY}: kernel patch 0012 is not in it")
    for dtb in args.dtbs:
        dts = subprocess.run([str(args.dtc), "-q", "-I", "dtb", "-O", "dts", str(dtb)],  # noqa: S603 - the build's own dtc
                             check=True, capture_output=True, text=True).stdout
        errors += [f"{dtb.name}: {node} runs I2S without {PROPERTY}" for node in i2s_without_property(dts)]
    for error in errors:
        sys.stderr.write(f"error: {error}\n")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
