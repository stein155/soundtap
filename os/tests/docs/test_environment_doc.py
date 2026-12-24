# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Every environment variable soundtapd reads is listed in docs/contributors/environment.md."""
import pathlib
import re
import unittest

from boot.init_script import init_text

ROOT = pathlib.Path(__file__).resolve().parents[3]
READ = re.compile(r'(?:Getenv|LookupEnv|envDefault)\("([A-Z][A-Z0-9_]*)"')
EXPORT = re.compile(r"^\s*export\s+([A-Z][A-Z0-9_ ]*)$", re.MULTILINE)
# Exported for the init script's other children, not for soundtapd.
NOT_FOR_SOUNDTAPD = {"PATH", "SNAPCLIENT_SAMPLEFORMAT"}


def go_sources() -> dict:
    """Return soundtapd's own Go files (no tests, no vendored modules) by path under app/."""
    sources = {}
    for path in (ROOT / "app").rglob("*.go"):
        if path.name.endswith("_test.go") or "vendor" in path.relative_to(ROOT / "app").parts[:1]:
            continue
        sources[path.relative_to(ROOT / "app").as_posix()] = path.read_text(errors="replace")
    return sources


def read_by_go() -> set:
    """Return the environment variables soundtapd's Go code reads.

    Vendored modules read variables of their own (godbus's DBUS_*_BUS_ADDRESS) in
    functions soundtapd does not call: it passes the bus address itself.
    """
    names = set()
    for text in go_sources().values():
        names |= set(READ.findall(text))
    return names - {"PATH", "HOME"}


def exported_by_init() -> set:
    """Return the variables the init script exports for soundtapd."""
    script = init_text()
    return {name for m in EXPORT.findall(script) for name in m.split()} - NOT_FOR_SOUNDTAPD


def read_in() -> dict:
    """Return the Go files each row's "read in" column names, by variable."""
    doc = (ROOT / "docs/contributors/environment.md").read_text()
    rows = re.findall(r"^\| `([A-Z][A-Z0-9_]*)` \| ([^|]*) \|", doc, re.MULTILINE)
    return {name: set(re.findall(r"`([^`]+\.go)`", cell)) for name, cell in rows}


def listed() -> set:
    """Return the variables the environment page lists."""
    doc = (ROOT / "docs/contributors/environment.md").read_text()
    return set(re.findall(r"^\| `([A-Z][A-Z0-9_]*)` \|", doc, re.MULTILINE))


class EnvironmentDoc(unittest.TestCase):
    """The environment page against the code and the init script."""

    def test_every_variable_is_documented(self) -> None:
        """Every variable soundtapd reads is on the page."""
        self.assertEqual(sorted(read_by_go() - listed()), [], "add these to docs/contributors/environment.md")

    def test_read_in_names_every_reader(self) -> None:
        """Each row's "read in" column names exactly the Go files that use the variable.

        A file that reads it is listed, and a listed file names it (reads it, or sets it for
        a helper process).
        """
        sources = go_sources()
        rows = read_in()
        self.assertEqual(set(rows), listed(), "the read in parser missed rows")
        wrong = []
        for name, files in sorted(rows.items()):
            token = re.compile(rf"(?<![A-Z0-9_]){name}(?![A-Z0-9_])")
            readers = {path for path, text in sources.items() if name in READ.findall(text)}
            missing = sorted(readers - files)
            stale = sorted(path for path in files if not token.search(sources.get(path, "")))
            if missing or stale:
                wrong.append(f"{name}: not listed {missing}, listed but not using it {stale}")
        self.assertEqual(wrong, [], "fix the read in column of docs/contributors/environment.md")

    def test_init_exports_only_documented_names(self) -> None:
        """The init script exports only documented names.

        A misspelt export in the init script is silently ignored by soundtapd, which
        then runs on its default; the doc is the list both sides must agree on.
        """
        self.assertEqual(sorted(exported_by_init() - listed()), [], "typo, or add to docs/contributors/environment.md")

    def test_the_export_check_sees_the_script(self) -> None:
        """The export check reads the init script's exports."""
        self.assertIn("MODEL", exported_by_init())


if __name__ == "__main__":
    unittest.main()
