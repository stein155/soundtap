#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Hold the pad settings of the preview boards' device trees to Bose's own trees.

Nobody here owns a preview board, so nothing but Bose's device tree says how its pads are
wired. preview_pads.json records, per board, the pad settings of Bose's tree (facts read from
it, not the tree) and every pad where SoundTap's tree differs on purpose, with what SoundTap
sets there and why. This reads the compiled trees of a root file system and fails on any pad
that is neither as Bose has it nor as that list says: a preview tree that drifts, in either
direction, stops the build.

    dtb_stock_pads.py output/os/target/boot    check the preview trees in that directory
    dtb_stock_pads.py --pads some.dtb          print one tree's pad settings as JSON

A pad setting is the low seven bits of the pad register (mode, pull, receiver, slew) of every
pin group that an enabled device uses as its default state, keyed by the register's offset.
"""

import argparse
import json
import struct
import sys
from dataclasses import dataclass, field
from pathlib import Path

FACTS = Path(__file__).with_name("preview_pads.json")
FDT_MAGIC = 0xD00DFEED
FDT_BEGIN_NODE, FDT_END_NODE, FDT_PROP, FDT_NOP = 1, 2, 3, 4
# Mode, pull enable, pull type, receiver and slew: the pad register's bits that mean something.
PAD_BITS = 0x7F
# pinctrl-single,pins holds an offset and a value, or with #pinctrl-cells = <2> an offset, a configuration and a mode.
SPLIT_VALUE_CELLS = 2

Pads = dict[str, list[str]]


@dataclass
class Node:
    """One node of a flattened device tree."""

    name: str
    parent: "Node | None" = None
    props: dict[str, bytes] = field(default_factory=dict)
    kids: list["Node"] = field(default_factory=list)

    def walk(self) -> list["Node"]:
        """Return this node and every node under it."""
        return [self, *(n for kid in self.kids for n in kid.walk())]

    def enabled(self) -> bool:
        """Report whether neither this node nor one above it is switched off."""
        status = self.props.get("status", b"okay").rstrip(b"\0")
        return status in (b"okay", b"ok") and (self.parent is None or self.parent.enabled())


def cells(value: bytes) -> list[int]:
    """Return a property's 32-bit cells."""
    return list(struct.unpack(f">{len(value) // 4}I", value))


def parse(blob: bytes) -> Node:
    """Return the root node of a flattened device tree."""
    magic, _, off_struct, off_strings = struct.unpack_from(">4I", blob)
    if magic != FDT_MAGIC:
        msg = "not a flattened device tree"
        raise ValueError(msg)
    pos, node, root = off_struct, None, None
    while root is None or node is not None:
        token, = struct.unpack_from(">I", blob, pos)
        pos += 4
        if token == FDT_BEGIN_NODE:
            end = blob.index(b"\0", pos)
            node = Node(blob[pos:end].decode(), node)
            if node.parent is None:
                root = node
            else:
                node.parent.kids.append(node)
            pos = (end + 4) & ~3
        elif token == FDT_END_NODE and node is not None:
            node = node.parent
        elif token == FDT_PROP and node is not None:
            size, name = struct.unpack_from(">2I", blob, pos)
            pos += 8
            end = blob.index(b"\0", off_strings + name)
            node.props[blob[off_strings + name:end].decode()] = blob[pos:pos + size]
            pos = (pos + size + 3) & ~3
        elif token != FDT_NOP:
            msg = f"unexpected token {token} in the device tree"
            raise ValueError(msg)
    return root


def pads(blob: bytes) -> Pads:
    """Return the pad settings of a compiled tree: register offset to the settings its enabled devices ask for."""
    nodes = parse(blob).walk()
    by_handle = {cells(n.props["phandle"])[0]: n for n in nodes if "phandle" in n.props}
    found: dict[int, set[int]] = {}
    for node in nodes:
        if not node.enabled():
            continue
        for handle in cells(node.props.get("pinctrl-0", b"")):
            group = by_handle[handle]
            split = group.parent is not None and cells(group.parent.props.get("#pinctrl-cells", b"")) == [SPLIT_VALUE_CELLS]
            width = 3 if split else 2
            pins = cells(group.props.get("pinctrl-single,pins", b""))
            for i in range(0, len(pins), width):
                found.setdefault(pins[i], set()).add((pins[i + 1] | pins[i + width - 1]) & PAD_BITS)
    return {f"0x{offset:03x}": [hex(v) for v in sorted(values)] for offset, values in sorted(found.items())}


def check(name: str, facts: dict, ours: Pads) -> list[str]:
    """Return every pad of the tree `name` that is neither as Bose's tree has it nor as the facts say SoundTap differs."""
    stock, differs = facts["pads"], facts["differs"]
    problems = []
    for offset in sorted(stock.keys() | ours.keys() | differs.keys()):
        have, bose = ours.get(offset, []), stock.get(offset, [])
        want = differs[offset]["ours"] if offset in differs else bose
        if have == want:
            continue
        if offset in differs and have == bose:
            problems.append(f"{name}: pad {offset} is {have} as in Bose's tree now; take it out of \"differs\" in {FACTS.name}")
        else:
            problems.append(f"{name}: pad {offset} is {have}, Bose's tree has {bose}"
                            + (f" and {FACTS.name} says SoundTap has {want}" if offset in differs else "")
                            + f"; follow Bose's tree, or record the difference and its reason in {FACTS.name}")
    return problems


def main(argv: list[str] | None = None) -> int:
    """Check the preview trees of a boot directory, or print one tree's pads."""
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--pads", action="store_true", help="print the pad settings of the tree at PATH")
    parser.add_argument("path", type=Path)
    args = parser.parse_args(argv)
    if args.pads:
        sys.stdout.write(json.dumps(pads(args.path.read_bytes()), indent=1) + "\n")
        return 0
    boards = json.loads(FACTS.read_text())["boards"]
    problems = [p for name, facts in boards.items() for p in check(name, facts, pads((args.path / name).read_bytes()))]
    for problem in problems:
        sys.stderr.write(problem + "\n")
    if problems:
        return 1
    sys.stdout.write(f"the pads of {len(boards)} preview trees are Bose's, but for the recorded differences\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
