#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The install gate's models and cells, from the model table (os/models.json), as shell assignments.

Used by os/tests/installer/nandsim-install-test.sh: no model is named in that script, so a model
added to the table is gated with no edit there.

    gate_cells.py

prints per model M_<model>="<variant> <module_type> <dtb> <kernel> <four nandsim ID bytes>", VARIANTS (the
variants whose kernel the guest checks) and CELLS, the gate's default scenarios: the full
cells (both slots, a clean and a worn chip, the power cut) for the first model of each module
family (sm2, scm), and one cell per other model, which checks its own boot settings (variant,
device tree, kernel, slot switch) on a worn chip in the mirror slot.

UNTESTED_CELLS are the full cells of every board marked `untested` in the table (ADR 0146). Such
a board is named after its variant: it runs as another model, but with a variant, device tree and
boot settings of its own, and nobody has run SoundTap on it, so the simulator is all there is
before its first owner. The NAND these installs leave goes on to the boot test
(os/tests/boot/slot-boot-test.sh).
"""
import models_gen

# READIDs recorded on a board; nandsim takes four bytes. A model without one gets the 3.3 V
# 256 MiB part (same geometry): docs/contributors/testing/install-gate.md, Geometry per model.
CHIP_ID = {
    "wla": "0x2c 0xaa 0x90 0x15",  # READID 2c aa 90 15 06 read on the WLA
    "st300": "0x2c 0xaa 0x90 0x15",  # 2c aa from the ST300's dmesg; the rest follows the WLA
}
DEFAULT_CHIP_ID = "0x2c 0xda 0x90 0x95"

# No chip ID is recorded for an untested board, so each takes the default part. A pass says
# nothing about the speaker itself (ADR 0146).


def untested(table: models_gen.Table) -> list[str]:
    """Return the variants the ordinary package installs on although nobody ran SoundTap on them (ADR 0146)."""
    return [name for name, variant in table["variants"].items() if variant.get("untested")]


def full_cells(name: str) -> list[str]:
    """Return the full cells: both slots, a clean and a worn chip, the power cut."""
    return [f"{name}/8/none", f"{name}/9/some/cut"]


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
            cells += full_cells(name)
    trials = []
    for name in untested(table):
        variant = table["variants"][name]
        out.append(f'M_{name}="{name} {variant["module_type"]} {variant["dtb"]} '
                   f'{variant["kernel"]} {DEFAULT_CHIP_ID}"')
        variants.append(name)
        trials += full_cells(name)
    out += [f'VARIANTS="{" ".join(variants)}"', f'CELLS="{" ".join(cells)}"', f'UNTESTED_CELLS="{" ".join(trials)}"']
    return out


if __name__ == "__main__":
    print("\n".join(lines(models_gen.load())))
