#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The Python tests in os/tests and recovery/tests, one unittest process per test class, one per CPU at a time.

    python_tests.py [jobs]   (from the repository root)

Each class runs as `python3 -B -m unittest discover -s <os/tests or recovery/tests> -p <file> -k <class>.*`, the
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
NO_TESTS_RAN = 5  # unittest's exit status for an empty discovery, Python 3.12 and later


def ids(suite: unittest.TestSuite) -> list[str]:
    """Every test id in a suite."""
    return [i for t in suite for i in (ids(t) if isinstance(t, unittest.TestSuite) else [t.id()])]


def units(path: Path, top: str) -> list[tuple[Path, str, str | None]]:
    """Return the test classes of one file under top as -k patterns, or the whole file (None) when it does not load."""
    found = ids(unittest.TestLoader().discover(top, pattern=path.name, top_level_dir=top))
    if not found or any(i.startswith("unittest.") for i in found):
        return [(path, top, None)]
    return [(path, top, c + ".*") for c in sorted({i.rsplit(".", 1)[0] for i in found})]


def run(path: Path, top: str, cls: str | None) -> tuple[str, int, float, str]:
    """Run one test class (or file); return its name with its exit status, seconds and output."""
    start = time.monotonic()
    p = subprocess.run([sys.executable, "-B", "-m", "unittest", "discover", "-s", top, "-p", path.name, *(["-k", cls] if cls else [])],
                       cwd=ROOT, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, check=False)
    name = str(path.relative_to(ROOT / top)) + (f" {cls[:-2].rsplit('.', 1)[1]}" if cls else "")
    return name, p.returncode, time.monotonic() - start, p.stdout


def main() -> int:
    """Run every test file, print each result as it comes and a summary; return 1 on a failure."""
    jobs = int(sys.argv[1]) if len(sys.argv) > 1 else os.cpu_count()
    tops = ("os/tests", "recovery/tests")
    by_top = {top: list((ROOT / top).rglob("test_*.py")) for top in tops}
    missing = [top for top, paths in by_top.items() if not paths]
    if missing:
        print(f"No test files found in: {', '.join(missing)}")
        return 1
    files = sorted((f for paths in by_top.values() for f in paths), key=lambda f: f.stat().st_size, reverse=True)
    sys.path.insert(0, str(ROOT / "os/tests"))
    patterns = {}
    for f in files:
        top = next(top for top in tops if f.is_relative_to(ROOT / top))
        patterns.setdefault((top, f.name), f)
    todo = [u for (top, _), f in patterns.items() for u in units(f, top)]
    failed, ran = [], 0
    with ThreadPoolExecutor(jobs) as pool:
        for done in as_completed([pool.submit(run, *u) for u in todo]):
            name, rc, secs, out = done.result()
            m = re.search(r"^Ran (\d+) tests?", out, re.MULTILINE)
            ran += int(m.group(1)) if m else 0
            # Python 3.12 and later exit 5 when a file has no tests, earlier ones exit 0 with "Ran 0 tests".
            if m and (rc == 0 or (rc == NO_TESTS_RAN and int(m.group(1)) == 0)):
                count_note = " (zero tests)" if int(m.group(1)) == 0 else ""
                print(f"ok   {name} {secs:.0f}s{count_note}", flush=True)
            else:
                failed.append(name)
                print(f"FAIL {name} {secs:.0f}s\n{out}", flush=True)
    summary = f"Ran {ran} tests in {len(files)} files, {len(todo)} processes"
    print(f"{summary}; {len(failed)} failed: {', '.join(failed)}" if failed else f"{summary}: OK")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
