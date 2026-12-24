# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""What a boot did, read off U-Boot's console and Linux's log, and whether that was right."""
import re
from typing import NamedTuple

from . import slots

BANNER = "\nU-Boot 20"
STARTED = "\nStarting kernel ..."
RESET = "\n(U-Boot starts again)"
STAND_IN_END = "STAND-IN end"
FELL_BACK = "Bootlimit ("
# What Linux logs of itself as it starts. The format strings of these lines are in the image
# too, and the tree and command line are in RAM before Linux runs; only a running kernel puts
# them together.
LINUX_LINES = {"version": rb"Linux version (6\.[^\0%]{5,})", "tree": rb"Machine model: ([^\0%]+)",
               "bootargs": rb"Kernel command line: ([^\0%]{20,})"}


class Boot(NamedTuple):
    """One start of a kernel, as the console tells it: the text from U-Boot's banner on."""

    slot: str
    trees: list[str]
    image: str
    fell_back: bool
    stand_in_tree: str
    stand_in_bootargs: str


def last_boot(console: str) -> Boot:
    """Return the facts of the last start on the console; a field it does not show is empty."""
    text = console[max(console.rfind(BANNER), 0):]

    def one(pattern: str) -> str:
        found = re.findall(pattern, text)
        return found[-1].strip() if found else ""

    return Boot(slot=one(r'attached mtd\d+ \(name "NAND\.File-System-(\w+)"').upper(),
                trees=re.findall(r"Loading file '/boot/(\S+\.dtb)'", text),
                image=one(r"Image Name: +(.+)"), fell_back=FELL_BACK in text,
                stand_in_tree=one(r"STAND-IN tree=(.*)"), stand_in_bootargs=one(r"STAND-IN bootargs=(.*)"))


def argument(bootargs: str, key: str) -> list[str]:
    """Return every value bootargs gives key."""
    return [word.split("=", 1)[1] for word in bootargs.split() if word.startswith(key + "=")]


def linux_log(memory: bytes) -> dict[str, str]:
    """Return what the running kernel logged about itself, off its log in RAM.

    printk moves a line over the two bytes of its level, so the last two characters of the line
    are there twice (printk_sprint in kernel/printk/printk.c).
    """
    found = {}
    for key, pattern in LINUX_LINES.items():
        if match := re.search(pattern, memory):
            line = re.split(rb"[^\x20-\x7e]", match[1])[0].decode()
            found[key] = line[:-2] if line[-4:-2] == line[-2:] else line
    return found


def want_installed(board: slots.Board, slot: str, boot: Boot) -> list[str]:
    """Return what is wrong with a boot that must have started the installed SoundTap."""
    problems = []
    if boot.slot != slot:
        problems.append(f"started slot {boot.slot or 'none'}, not the installed {slot}")
    if boot.fell_back:
        problems.append("U-Boot gave up on the installed slot")
    if boot.stand_in_tree:
        problems.append("the other slot's stand-in ran")
    want = f"SoundTap {board.kernel_name}"
    if not boot.image.startswith("Linux-") or not boot.image.endswith(want):
        problems.append(f"started kernel {boot.image or 'none'!r}, not {want!r}")
    return problems


def want_linux(board: slots.Board, rmtd: str, log: dict[str, str]) -> list[str]:
    """Return what is wrong with what Linux logged: it must run, on this board's tree and name."""
    if missing := sorted(set(LINUX_LINES) - set(log)):
        return [f"Linux did not start: its log in RAM has no {', '.join(missing)}"]
    problems = []
    if log["tree"] != board.model:
        problems.append(f"Linux runs on the tree of {log['tree']!r}, not {board.model!r}")
    want = {"variant": [board.name], "module_type": [board.module], "soundtap.nandroot": ["1"],
            "ubi.mtd": [f"{rmtd},2048", "NAND.Persistent-Storage,2048"]}
    for key, values in want.items():
        if argument(log["bootargs"], key) != values:
            problems.append(f"Linux got {key}={argument(log['bootargs'], key)}, not {values}")
    return problems


def want_other_slot(board: slots.Board, slot: str, rmtd: str, boot: Boot) -> list[str]:
    """Return what is wrong with a boot that must have gone back to the other slot."""
    problems = []
    if not boot.fell_back:
        problems.append("U-Boot did not give up on the installed slot")
    if boot.slot != slot:
        problems.append(f"started slot {boot.slot or 'none'}, not {slot}")
    if not boot.stand_in_tree:
        problems.append("the kernel in the other slot did not start")
        return problems
    if boot.stand_in_tree != board.stock_tree:
        problems.append(f"it got the tree {boot.stand_in_tree!r}, not {board.stock_tree!r}")
    want = {"variant": [board.stock_name], "ubi.mtd": [f"{rmtd},2048"], "soundtap.nandroot": []}
    for key, values in want.items():
        if argument(boot.stand_in_bootargs, key) != values:
            problems.append(f"it got {key}={argument(boot.stand_in_bootargs, key)}, not {values}")
    return problems
