# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Which USB devices the host sees: the mask ROM (0451:6141) and our SPL (0451:d022).

Three ways to ask, the first that works wins: pyusb when it is installed, /sys/bus/usb on
Linux and system_profiler on macOS. None needs root. The loader does the real USB work.
"""

import json
import subprocess
import time
from collections.abc import Callable
from pathlib import Path

ROM_ID = (0x0451, 0x6141)
SPL_ID = (0x0451, 0xD022)
SYSFS = Path("/sys/bus/usb/devices")
HEX = 16


def _pyusb() -> list[tuple[int, int]] | None:
    """Return every (vendor, product) pair pyusb sees, or None when pyusb or its backend is missing."""
    try:
        import usb.core  # type: ignore[import-not-found]
        return [(d.idVendor, d.idProduct) for d in usb.core.find(find_all=True)]
    except (ImportError, ValueError, OSError):
        return None


def _sysfs() -> list[tuple[int, int]] | None:
    """Return every (vendor, product) pair under /sys/bus/usb/devices, or None when it is not there."""
    if not SYSFS.is_dir():
        return None
    found = []
    for vendor in SYSFS.glob("*/idVendor"):
        try:
            found.append((int(vendor.read_text(), HEX), int(vendor.with_name("idProduct").read_text(), HEX)))
        except (OSError, ValueError):
            continue
    return found


def rom_busy(root: Path = SYSFS) -> bool:
    """Whether a 0451:6141 with more than one configuration is on the bus: our RAM SPL's gadget, not the ROM (Linux only)."""
    for vendor in root.glob("*/idVendor"):
        try:
            if (vendor.read_text().strip(), vendor.with_name("idProduct").read_text().strip()) == ("0451", "6141") and \
                    int(vendor.with_name("bNumConfigurations").read_text()) > 1:
                return True
        except (OSError, ValueError):
            continue
    return False


def wait_rom_free(seconds: float, sleep: Callable[[float], None], root: Path = SYSFS) -> bool:
    """Wait up to seconds until rom_busy is over; return whether it is."""
    end = time.monotonic() + seconds
    while rom_busy(root):
        if time.monotonic() >= end:
            return False
        sleep(1)
    return True


def walk_profiler(items: list) -> list[tuple[int, int]]:
    """Return the (vendor, product) pairs in system_profiler's nested `_items` lists."""
    found = []
    for item in items:
        vid, pid = item.get("vendor_id", ""), item.get("product_id", "")
        if vid.startswith("0x") and pid.startswith("0x"):
            # The vendor reads like "0x0451" or "0x0451  (Texas Instruments)".
            found.append((int(vid.split()[0], HEX), int(pid.split()[0], HEX)))
        found += walk_profiler(item.get("_items", []))
    return found


def _profiler() -> list[tuple[int, int]] | None:
    """Return every (vendor, product) pair macOS system_profiler lists, or None when it is not there."""
    try:
        out = subprocess.run(["system_profiler", "SPUSBDataType", "-json"], capture_output=True, text=True, check=True, timeout=30).stdout
        return walk_profiler(json.loads(out).get("SPUSBDataType", []))
    except (OSError, subprocess.SubprocessError, ValueError):
        return None


def list_ids() -> list[tuple[int, int]]:
    """Return every (vendor, product) pair on the host's USB buses; an empty list when nothing can be asked."""
    for ask in (_pyusb, _sysfs, _profiler):
        found = ask()
        if found is not None:
            return found
    return []


def wait_for(wanted: set[tuple[int, int]], seconds: float, lister: Callable[[], list[tuple[int, int]]] = list_ids,
             sleep: Callable[[float], None] = time.sleep) -> tuple[int, int] | None:
    """Poll once a second for a device in wanted; return it, or None after seconds."""
    for waited in range(int(seconds) + 1):
        for device in lister():
            if device in wanted:
                return device
        if waited < seconds:
            sleep(1)
    return None
