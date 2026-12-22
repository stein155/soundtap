#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The init script as one text: etc/init.d/soundtap with every module it sources in place.

    init_source.py OVERLAY            print the text (make lint-shell checks it as one script)
    init_source.py --where OVERLAY    read shellcheck's gcc lines for that text on stdin, print
                                      them with the file and line each came from, and fail
                                      when there was any

The boot's steps live in opt/soundtap/init/*.sh, which the script sources with
`. "${INIT_LIB_DIR}/<name>.sh"`. A check that reads what the boot does reads this text, so it
sees the steps wherever they are kept, in the order the script sources them. shellcheck reads
it too: on its own a module uses globals that only the script assigns.
"""

import re
import sys
from pathlib import Path

SCRIPT = "etc/init.d/soundtap"
LIB = "opt/soundtap/init"
SOURCE = re.compile(r'^\. "\$\{INIT_LIB_DIR\}/([a-z0-9-]+\.sh)"$')
GCC = re.compile(r"^-:(\d+):(.*)$")


def lines(root: str | Path) -> list[tuple[str, int, str]]:
    """Return (file, line number, text) for each line of the expanded script under root.

    A module that is missing raises FileNotFoundError: the boot would end at its line.
    """
    root = Path(root)
    out = []
    for n, line in enumerate((root / SCRIPT).read_text().splitlines(), 1):
        m = SOURCE.match(line)
        if not m:
            out.append((SCRIPT, n, line))
            continue
        module = f"{LIB}/{m[1]}"
        # A module's shebang is for tools that read it alone; in place it would be a misplaced one.
        out += [(module, k, text) for k, text in enumerate((root / module).read_text().splitlines(), 1)
                if not (k == 1 and text.startswith("#!"))]
    return out


def read(root: str | Path) -> str:
    """Return the expanded init script of a tree laid out like / (an image, or os/overlay)."""
    return "".join(f"{text}\n" for _, _, text in lines(root))


def main(argv: list[str]) -> int:
    """Print the expanded script, or with --where map shellcheck's lines on stdin back to their files."""
    if argv[1:2] == ["--where"]:
        where = lines(argv[2])
        found = 0
        for report in sys.stdin:
            found = 1
            m = GCC.match(report)
            if m and 0 < int(m[1]) <= len(where):
                path, n, _ = where[int(m[1]) - 1]
                sys.stdout.write(f"{Path(argv[2]) / path}:{n}:{m[2]}\n")
            else:
                sys.stdout.write(report)
        return found  # any finding fails, whatever shellcheck's own status (lint-shell has pipefail too)
    sys.stdout.write(read(argv[1]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
