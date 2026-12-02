# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""What scripts/rom-usb-restore.py already knows: the partition table, the SPL checks and the sums reader.

That file has hyphens in its name, so it is loaded by path. It is the one place these
constants and checks live; this package does not copy them.
"""

import importlib.util
import sys
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "rom-usb-restore.py"


def _load() -> object:
    """Load rom-usb-restore.py as the module rom_usb_restore."""
    spec = importlib.util.spec_from_file_location("rom_usb_restore", SCRIPT)
    if spec is None or spec.loader is None:
        msg = f"cannot load {SCRIPT}"
        raise ImportError(msg)
    module = importlib.util.module_from_spec(spec)
    sys.modules["rom_usb_restore"] = module  # its dataclasses look their module up there
    spec.loader.exec_module(module)
    return module


R = _load()
