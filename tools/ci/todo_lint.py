#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Our own code carries no open to-do marker: the three upper-case words for work left undone.

    git ls-files -z | todo_lint.py [repo root]

Looks at the files git tracks, named NUL-separated on stdin, so a checkout's ignored folders (a
U-Boot or rootfs build, a Go cache) are never read. Of those it skips what is not ours: vendored
Go modules (app/vendor), patches (their context lines are upstream's), lock files and binaries.
A marker is one of those words as a whole. Write the open question down as an issue or a
hardware row instead, or settle it before the change lands.
"""

import re
import sys
from collections.abc import Iterable
from pathlib import Path

MARKER = re.compile(r"\b(?:TO" + r"DO|FIX" + r"ME|X" + r"XX)\b")
NOT_OURS = re.compile(r"^(?:app/vendor/|.*\.patch$|.*package-lock\.json$|.*\.lock$)")


def findings(root: Path, names: Iterable[str]) -> list[str]:
    """Return one `file:line: text` entry for every marker in the named files under root."""
    found = []
    for name in sorted(names):
        path = root / name
        if NOT_OURS.match(name) or not path.is_file():
            continue
        data = path.read_bytes()
        if b"\0" in data:
            continue
        for number, line in enumerate(data.decode("utf-8", "replace").splitlines(), 1):
            if MARKER.search(line):
                found.append(f"{name}:{number}: {line.strip()[:100]}")
    return found


def main() -> int:
    """Print the findings and return 1 when there are any."""
    root = Path(sys.argv[1] if len(sys.argv) > 1 else Path(__file__).resolve().parents[2])
    names = list(filter(None, sys.stdin.buffer.read().decode().split("\0")))
    if not names:
        sys.stderr.write("no file names on stdin: pipe `git ls-files -z` in\n")
        return 2
    found = findings(root, names)
    for line in found:
        sys.stdout.write(line + "\n")
    if found:
        sys.stderr.write(f"{len(found)} open marker(s) in our own code\n")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main())
