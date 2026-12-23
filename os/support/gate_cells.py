#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The install gate's models and cells, from the model table (os/models.json), as shell assignments.

Used by os/tests/installer/nandsim-install-test.sh: no model is named in that script, so a model
added to the table is gated with no edit there.

    gate_cells.py

prints per model M_<model>="<variant> <module_type> <dtb> <kernel> <four nandsim ID bytes>", VARIANTS (the
variants whose kernel the guest checks) and CELLS, the default scenarios: the full cells (both
slots, a clean and a worn chip, the power cut) for the first model of each module family (sm2,
scm), and one cell per other model, which checks its own boot settings (variant, device tree,
kernel, slot switch) on a worn chip in the mirror slot. The preview boards in PREVIEWS get that
one cell too, named after their variant: they run as another model, but with a variant, device
tree and package path of their own.
"""
import models_gen

# READIDs recorded on a board; nandsim takes four bytes. A model without one gets the 3.3 V
# 256 MiB part (same geometry): docs/contributors/testing/install-gate.md, Geometry per model.
CHIP_ID = {
    "wla": "0x2c 0xaa 0x90 0x15",  # READID 2c aa 90 15 06 read on the WLA
    "st300": "0x2c 0xaa 0x90 0x15",  # 2c aa from the ST300's dmesg; the rest follows the WLA
}
DEFAULT_CHIP_ID = "0x2c 0xda 0x90 0x95"

# The SoundTouch 30 Series I/II and the SoundTouch 20 and 30 Series III. No chip ID is recorded for
# them, so they take the default part. A pass says nothing about the speaker itself (ADR 0133).
PREVIEWS = ("mojo", "spotty3", "mojo3")


def lines(table: models_gen.Table) -> list[str]:
    """Return the shell assignments for table."""
    out, variants, cells, families = [], [], [], set()
    for name, model in table["models"].items():
        variant = table["variants"][model["variant"]]
        out.append(f'M_{name}="{model["variant"]} {variant["module_type"]} {variant["dtb"]} '
                   f'{variant["kernel"]} '
                   f'{CHIP_ID.get(name, DEFAULT_CHIP_ID)}"')
        variants.append(model["variant"])
        if variant["module_type"] in families:
            cells.append(f"{name}/9/some")
        else:
            families.add(variant["module_type"])
            cells += [f"{name}/8/none", f"{name}/9/some/cut"]
    for name in PREVIEWS:
        variant = table["variants"][name]
        out.append(f'M_{name}="{name} {variant["module_type"]} {variant["dtb"]} '
                   f'{variant["kernel"]} {DEFAULT_CHIP_ID}"')
        variants.append(name)
        cells.append(f"{name}/9/some")
    out += [f'VARIANTS="{" ".join(variants)}"', f'CELLS="{" ".join(cells)}"']
    return out


if __name__ == "__main__":
    print("\n".join(lines(models_gen.load())))
