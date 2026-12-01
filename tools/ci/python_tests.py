#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The Python tests in os/tests, one unittest process per test class, one per CPU at a time.

    python_tests.py [jobs]   (from the repository root)

Each class runs as `python3 -B -m unittest discover -s os/tests -p <file> -k <class>.*`, the
same discovery and import path as one run over the whole tree; a file that does not load runs
whole, so its error shows. The classes of the largest files start first. A passing class prints
one line; a failing one prints its whole output. Exits 1 when one fails (make test-python).
"""

import os
import re
import subprocess
import sys
import time
import unittest
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

ROOT = Path.cwd()


def ids(suite: unittest.TestSuite) -> list[str]:
    """Every test id in a suite."""
    return [i for t in suite for i in (ids(t) if isinstance(t, unittest.TestSuite) else [t.id()])]


def units(path: Path) -> list[tuple[Path, str | None]]:
    """Return the test classes of one file as -k patterns, or the whole file (None) when it does not load."""
    found = ids(unittest.TestLoader().discover("os/tests", pattern=path.name, top_level_dir="os/tests"))
    if not found or any(i.startswith("unittest.") for i in found):
        return [(path, None)]
    return [(path, c + ".*") for c in sorted({i.rsplit(".", 1)[0] for i in found})]


def run(path: Path, cls: str | None) -> tuple[str, int, float, str]:
    """Run one test class (or file); return its name with its exit status, seconds and output."""
    start = time.monotonic()
    p = subprocess.run([sys.executable, "-B", "-m", "unittest", "discover", "-s", "os/tests", "-p", path.name, *(["-k", cls] if cls else [])],
                       cwd=ROOT, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, check=False)
    name = str(path.relative_to(ROOT / "os/tests")) + (f" {cls[:-2].rsplit('.', 1)[1]}" if cls else "")
    return name, p.returncode, time.monotonic() - start, p.stdout


def main() -> int:
    """Run every test file, print each result as it comes and a summary; return 1 on a failure."""
    jobs = int(sys.argv[1]) if len(sys.argv) > 1 else os.cpu_count()
    files = sorted((ROOT / "os/tests").rglob("test_*.py"), key=lambda f: f.stat().st_size, reverse=True)
    sys.path.insert(0, str(ROOT / "os/tests"))
    todo = [u for f in files for u in units(f)]
    failed, ran = [], 0
    with ThreadPoolExecutor(jobs) as pool:
        for done in as_completed([pool.submit(run, *u) for u in todo]):
            name, rc, secs, out = done.result()
            m = re.search(r"^Ran (\d+) tests?", out, re.MULTILINE)
            ran += int(m.group(1)) if m else 0
            if rc == 0:
                print(f"ok   {name} {secs:.0f}s", flush=True)
            else:
                failed.append(name)
                print(f"FAIL {name} {secs:.0f}s\n{out}", flush=True)
    summary = f"Ran {ran} tests in {len(files)} files, {len(todo)} processes"
    print(f"{summary}; {len(failed)} failed: {', '.join(failed)}" if failed else f"{summary}: OK")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
