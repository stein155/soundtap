# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Every code reference in an ADR, a hardware page, a contributor page or a root guide resolves to code in this tree.

An ADR cites the code that implements it (docs/decisions/README.md). This test checks the
references that can be checked cheaply and without false alarms. The rules apply to the
prose (fenced code blocks are skipped) of every tracked docs/decisions/NNNN-*.md and, except
rule 6, of every tracked page under docs/hardware/ and docs/contributors/ and of
CONTRIBUTING.md and RELEASING.md:

1. Path in backticks. `app/...`, `os/...`, `bco/...`, `recovery/...`, `tools/...` or
   `.github/...` names a tracked file, or a directory that holds one. Trailing `/`, `.`, `,`
   and `:` are ignored; a path holding a placeholder or glob character (`*`, `<`, `>`, `{`,
   `$`, `[`, `...`) is skipped. In a command line (`tools/x.sh --flag`) only the first word counts.
   `path/file.go:Symbol` is rule 3.
2. Link target. A relative link whose target, resolved from the page's directory, lies under one
   of those six roots names a tracked file or directory (a `#...` anchor is ignored).
   Links to other docs pages are test_doc_links.py's job.
3. `path/file.go:Symbol` in backticks. The file exists and declares Symbol at top level
   (func, type, var or const, also inside a grouped block) or as a method name.
   `path/file.go:Type.Member` checks Type, and that Member is a method of Type or a word in
   that file (a field).
4. Linked symbol. A link whose whole text is one backticked identifier, `Name` or
   `Name.member`, optionally followed by `()`, and whose target is a `.go` file: that file
   declares Name as rule 3 says, and member is a method of Name or a word in the file. When
   the target is a directory, the same holds for the Go package in that directory. A text
   `pkg.Name` whose pkg is the target's own package checks Name.
5. Package-qualified identifier in backticks: `pkg.Name`, `pkg.Name.Member`, optionally with
   a call `(...)` after it, where pkg is the package clause of non-test Go code in this
   module (outside app/vendor) and Name is exported (starts with an upper-case letter). Some
   directory of that package declares Name at top level; Member is a method of Name or a word
   in that package. A pkg that is not one of ours (`http`, `slog`, `os`) is not checked, nor
   is a lower-case Name (often a JSON field such as `audio.volume`).
6. Shell name after a shell file. In an ADR's list item (as the Code sections list them), each
   backticked lower-case identifier (`set_reboot_mode`) that follows a backticked shell file
   (a `.sh` file, or one whose first line is a `sh` shebang), up to the next backticked path,
   is a function that file defines, or a word in it (an event, a key, a step) that no tracked
   shell file defines as a function. So a function the file only calls or sources fails: the
   reference names the file that holds it.

Not checked: identifiers without a package or a link, struct fields beyond "the word
appears", and bare file names such as `bootconfirm.go`.

ADR bodies that predate this test may still hold broken references. Those exact failures are
listed in adr_code_refs_allowlist.txt, which may only shrink: an entry that resolves again
must be removed, and the list may not grow past ALLOWLIST_CEILING. A new reference resolves.
"""
import posixpath
import re
import subprocess
import tempfile
import unittest
from collections.abc import Iterable, Iterator
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
ADRS = "docs/decisions"
PAGES = ("docs/hardware/", "docs/contributors/")  # rules 1 to 5 only
GUIDES = ("CONTRIBUTING.md", "RELEASING.md")  # the same rules
ALLOWLIST = Path(__file__).with_name("adr_code_refs_allowlist.txt")
# The number of entries when the list was introduced. Lower it as entries go; never raise it.
ALLOWLIST_CEILING = 0

CODE_ROOTS = ("app/", "os/", "bco/", "recovery/", "tools/", ".github/")
SKIP_CHARS = "*<>{$[…"
TICK = re.compile(r"`([^`\n]+)`")
LINK = re.compile(r"\[([^\]\n]*)\]\(([^)\s]+)\)")
IDENT = r"[A-Za-z_]\w*"
GO_FILE_SYMBOL = re.compile(rf"^(\S+\.go):({IDENT})(?:\.({IDENT}))?(?:\(.*\))?$")
LINKED_SYMBOL = re.compile(rf"^`({IDENT})(?:\.({IDENT}))?(?:\(\))?`$")
PKG_SYMBOL = re.compile(rf"^([a-z][a-z0-9_]*)\.([A-Z]\w*)(?:\.({IDENT}))?(?:\(.*\))?$")

FUNC = re.compile(rf"^func\s+({IDENT})")
METHOD = re.compile(rf"^func\s+\(\s*(?:{IDENT}\s+)?\*?\s*({IDENT})(?:\[[^\]]*\])?\s*\)\s*({IDENT})")
SINGLE = re.compile(rf"^(?:type|var|const)\s+({IDENT}(?:\s*,\s*{IDENT})*)")
GROUP_OPEN = re.compile(r"^(?:type|var|const)\s*\(\s*$")
GROUP_MEMBER = re.compile(rf"^\t({IDENT}(?:\s*,\s*{IDENT})*)\b")
PACKAGE = re.compile(rf"^package\s+({IDENT})", re.MULTILINE)
SHELL_NAME = re.compile(r"^[a-z][a-z0-9_]*$")
SHEBANG = re.compile(r"^#!\S*/(?:ba)?sh\b")
SHELL_FUNCTION = re.compile(r"^\s*(\w+)\s*\(\)", re.MULTILINE)
ITEM = re.compile(r"^\s*(?:[-*+]|\d+\.)\s")


def prose_lines(text: str) -> Iterator[tuple[int, str]]:
    """Yield the lines outside fenced code blocks, numbered from 1."""
    fence = None
    for n, line in enumerate(text.splitlines(), 1):
        marker = re.match(r"^ {0,3}(`{3,}|~{3,})(.*)$", line)
        if marker:
            run, tail = marker.groups()
            if fence is None:
                fence = run
            elif run[0] == fence[0] and len(run) >= len(fence) and not tail.strip():
                fence = None
            continue
        if fence is None:
            yield n, line


class Decls:
    """Top-level names and methods declared in some Go source, plus every word in it."""

    def __init__(self, sources: Iterable[str] = ()) -> None:
        """Collect the declarations of every text in `sources`."""
        self.names, self.methods, self.words = set(), set(), set()
        for text in sources:
            self.add(text)

    def add(self, text: str) -> None:
        """Add the declarations and words of one Go source text."""
        group = False
        for line in text.splitlines():
            if group:
                if line.startswith(")"):
                    group = False
                elif m := GROUP_MEMBER.match(line):
                    self.names.update(re.split(r"\s*,\s*", m.group(1)))
                continue
            if GROUP_OPEN.match(line):
                group = True
            elif m := METHOD.match(line):
                self.methods.add((m.group(1), m.group(2)))
            elif m := FUNC.match(line):
                self.names.add(m.group(1))
            elif m := SINGLE.match(line):
                self.names.update(re.split(r"\s*,\s*", m.group(1)))
        self.words.update(re.findall(r"\b\w+\b", text))

    def has(self, name: str, member: str | None = None) -> bool:
        """Return whether name is declared (or is a method name) and member, if given, belongs to it."""
        if name not in self.names and name not in {m for _, m in self.methods}:
            return False
        return member is None or (name, member) in self.methods or member in self.words


class Tree:
    """The tracked files of a checkout and its Go packages, read on demand."""

    def __init__(self, root: Path, files: Iterable[str]) -> None:
        """Index the tracked `files` under `root` and the Go packages among them."""
        self.root = root
        self.files = set(files)
        self.known = self.files | {str(p) for f in self.files for p in Path(f).parents}
        self._decls = {}
        self._shell_functions = None
        self.packages = {}
        for name in sorted(self.files):
            if (name.endswith(".go") and not name.endswith("_test.go")
                    and not name.startswith("app/vendor/") and "/testdata/" not in name):
                m = PACKAGE.search(self.read(name))
                if m:
                    self.packages.setdefault(m.group(1), set()).add(posixpath.dirname(name))

    def read(self, name: str) -> str:
        """Return the text of the tracked file `name`."""
        return (self.root / name).read_text(errors="replace")

    def decls(self, *names: str) -> Decls:
        """Return the declarations of the files `names`, cached."""
        key = tuple(sorted(names))
        if key not in self._decls:
            self._decls[key] = Decls(self.read(n) for n in key)
        return self._decls[key]

    def shell_text(self, name: str) -> str | None:
        """Return the text of the tracked shell file `name`, or None when it is not one."""
        if name not in self.files or not (self.root / name).is_file():
            return None  # untracked, or a submodule
        text = self.read(name)
        return text if name.endswith(".sh") or SHEBANG.match(text) else None

    def shell_name_error(self, path: str, name: str) -> str | None:
        """Return what is wrong with `name` after the shell file `path` (rule 6), or None."""
        if self._shell_functions is None:
            self._shell_functions = set()
            for f in self.files:
                if f.endswith(".sh") or "/init.d/" in f:
                    text = self.shell_text(f) or ""
                    self._shell_functions.update(SHELL_FUNCTION.findall(text))
        text = self.shell_text(path) or ""
        if name in SHELL_FUNCTION.findall(text):
            return None
        if name not in self._shell_functions and re.search(rf"\b{name}\b", text):
            return None
        return f"missing shell function {name} in {path}"

    def package_decls(self, directory: str) -> Decls:
        """Return the declarations of the non-test Go files in `directory`."""
        return self.decls(*(f for f in self.files if posixpath.dirname(f) == directory
                            and f.endswith(".go") and not f.endswith("_test.go")))


def tick_error(tree: Tree, ref: str) -> str | None:
    """Return what is wrong with one backticked reference (rules 1, 3 and 5), or None."""
    if ref.startswith(CODE_ROOTS):
        ref = ref.split()[0]  # A command line: the script is the reference.
        if any(c in ref for c in SKIP_CHARS) or "..." in ref:
            return None
        sym = GO_FILE_SYMBOL.match(ref)
        path = sym.group(1) if sym else ref.rstrip("/.,:")
        if path not in tree.known:
            return f"missing path {path}"
        if sym and not tree.decls(path).has(sym.group(2), sym.group(3)):
            return f"missing symbol {ref}"
        return None
    sym = PKG_SYMBOL.match(ref)
    if sym and sym.group(1) in tree.packages:
        pkg, ident, member = sym.groups()
        if not any(tree.package_decls(d).has(ident, member) for d in tree.packages[pkg]):
            return f"missing symbol {ref}"
    return None


def link_error(tree: Tree, name: str, label: str, target: str) -> str | None:
    """Return what is wrong with one link from the ADR at name (rules 2 and 4), or None."""
    if re.match(r"^[a-z][a-z0-9+.-]*:", target) or target.startswith(("#", "/")):
        return None
    path = posixpath.normpath(posixpath.join(posixpath.dirname(name), target.partition("#")[0]))
    if not path.startswith(CODE_ROOTS):
        return None
    if path not in tree.known:
        return f"missing path {path}"
    label = label.strip()
    sym = LINKED_SYMBOL.match(label)
    if not sym or re.search(r"\.\w+$", label.strip("`()")):
        return None  # Not a symbol, or a file name such as `bootconfirm.go`.
    if path in tree.files and not path.endswith(".go"):
        return None  # A symbol linked to a shell script, C file or page is not checked.
    ident, member = sym.groups()
    directory = posixpath.dirname(path) if path in tree.files else path
    if member and directory in tree.packages.get(ident, ()):
        ident, member = member, None  # [`release.Verify`](.../release/verify.go)
    decls = tree.decls(path) if path in tree.files else tree.package_decls(path)
    return None if decls.has(ident, member) else f"missing symbol {label} in {path}"


def reference_errors(tree: Tree, name: str, text: str) -> list[str]:
    """Return the unresolved references in one page, as 'file: message' without line numbers."""
    errors = []
    adr = name.startswith(f"{ADRS}/")
    shell = None  # the shell file the current list item last named
    for _, line in prose_lines(text):
        item_start = ITEM.match(line) is not None
        in_item = item_start or line[:1].isspace()  # an item's first line or its continuation
        if item_start or not in_item:
            shell = None
        found = [tick_error(tree, m.group(1).strip()) for m in TICK.finditer(line)]
        for m in TICK.finditer(line):
            ref = m.group(1).strip()
            if ref.startswith(CODE_ROOTS):
                path = ref.split()[0].rstrip("/.,:")
                shell = path if adr and in_item and tree.shell_text(path) is not None else None
            elif shell and SHELL_NAME.match(ref):
                found.append(tree.shell_name_error(shell, ref))
        found += [link_error(tree, name, *m.groups()) for m in LINK.finditer(line)]
        for message in filter(None, found):
            entry = f"{name}: {message}"
            if entry not in errors:
                errors.append(entry)
    return errors


def read_allowlist(path: Path) -> list[str]:
    """Return the entries of the allow-list at `path`, without comments and blank lines."""
    if not path.exists():
        return []
    return [line.strip() for line in path.read_text().splitlines()
            if line.strip() and not line.lstrip().startswith("#")]


def tracked(root: Path) -> list[str]:
    """Return the files git tracks under `root`."""
    return subprocess.run(["git", "ls-files"], cwd=root, check=True, capture_output=True,
                          text=True).stdout.split()


def all_errors(root: Path) -> list[str]:
    """Return the unresolved code references of every ADR and checked page under `root`."""
    tree = Tree(root, tracked(root))
    errors = []
    for name in sorted(tree.files):
        if re.fullmatch(rf"{ADRS}/\d{{4}}-[^/]*\.md", name) or (name.startswith(PAGES) and name.endswith(".md")) or name in GUIDES:
            errors += reference_errors(tree, name, tree.read(name))
    return errors


class AdrCodeRefsTest(unittest.TestCase):
    """The ADRs and checked pages in this tree against the allow-list."""

    @classmethod
    def setUpClass(cls) -> None:
        """Collect the unresolved references and the allow-list once."""
        cls.errors = all_errors(ROOT)
        cls.allowed = read_allowlist(ALLOWLIST)

    def test_every_reference_not_on_the_allow_list_resolves(self) -> None:
        """Every code reference in a checked page resolves unless the allow-list names it."""
        self.assertEqual([e for e in self.errors if e not in self.allowed], [])

    def test_allow_list_only_shrinks(self) -> None:
        """The allow-list holds no resolved, duplicate or extra entries."""
        stale = [e for e in self.allowed if e not in self.errors]
        self.assertEqual(stale, [], "these references resolve now: remove them from the allow-list")
        self.assertEqual(len(self.allowed), len(set(self.allowed)), "duplicate allow-list entries")
        self.assertLessEqual(len(self.allowed), ALLOWLIST_CEILING,
                             "the allow-list may not grow: fix the new reference instead")


class AdrCodeRefRulesTest(unittest.TestCase):
    """The six reference rules on a small fake tree."""

    GO = """package release

import "errors"

type PublicKey [32]byte

type (
\tManager struct{ Repo string }
\tlevel int
)

const (
\tAPILevel, minLevel = 3, 1
)

var ErrClockNotSet = errors.New("clock")

func Verify() error { return nil }

func (m *Manager) Check() {}

func (k PublicKey[T]) String() string { return "" }
"""

    def tree(self, files: dict[str, str]) -> Tree:
        """Write `files` to a temporary checkout and return its Tree."""
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        for name, text in files.items():
            (root / name).parent.mkdir(parents=True, exist_ok=True)
            (root / name).write_text(text)
        return Tree(root, files)

    def test_declarations(self) -> None:
        """Top-level, grouped and method declarations are found; imports are not."""
        d = Decls([self.GO])
        for name in ("PublicKey", "Manager", "level", "APILevel", "minLevel", "ErrClockNotSet",
                     "Verify", "Check", "String"):
            with self.subTest(name=name):
                self.assertTrue(d.has(name))
        self.assertTrue(d.has("Manager", "Check"))
        self.assertTrue(d.has("Manager", "Repo"))
        self.assertTrue(d.has("PublicKey", "String"))
        self.assertFalse(d.has("Missing"))
        self.assertFalse(d.has("Manager", "Gone"))
        self.assertFalse(d.has("errors"))

    def test_rules(self) -> None:
        """Good references pass and each broken one is reported once, fenced code skipped."""
        tree = self.tree({"app/internal/release/release.go": self.GO,
                          "app/internal/release/release_test.go": "package release\nfunc Hidden() {}\n",
                          "os/board/init.sh": "#!/bin/sh\n"})
        adr = f"{ADRS}/0001-x.md"
        text = """# 0001. X
Fine: `app/internal/release/release.go`, `app/internal/release/`, `os/board/init.sh --now`,
`app/internal/release/release.go:Verify`, `app/internal/release/release.go:Manager.Check`,
`release.Verify`, `release.PublicKey`, `release.Manager.Repo`, `release.Verify(ctx, raw)`,
`http.Server`, `release.unexported`, `audio.volume`, `app/internal/*/x.go`, `os/<model>/x`,
[`Verify`](../../app/internal/release/release.go),
[`Manager.Check`](../../app/internal/release/release.go#L3),
[`release.go`](../../app/internal/release/release.go),
[`Verify()`](../../app/internal/release/), [`thing`](../../os/board/init.sh),
[`release.Verify`](../../app/internal/release/release.go),
[design](../DESIGN.md), [web](https://example.org/app/gone.go).
```sh
`app/gone.go` in a fence
```
Broken: `app/gone.go`, `app/internal/release/release.go:Gone`, `release.Gone`,
`release.Hidden`, `release.Manager.Nope`, [`Gone`](../../app/internal/release/release.go),
[`Verify`](../../app/internal/old/release.go), `app/gone.go`.
"""
        self.assertEqual(reference_errors(tree, adr, text), [
            f"{adr}: missing path app/gone.go",
            f"{adr}: missing symbol app/internal/release/release.go:Gone",
            f"{adr}: missing symbol release.Gone",
            f"{adr}: missing symbol release.Hidden",
            f"{adr}: missing symbol release.Manager.Nope",
            f"{adr}: missing symbol `Gone` in app/internal/release/release.go",
            f"{adr}: missing path app/internal/old/release.go",
        ])

    def test_shell_names(self) -> None:
        """A function named after a shell file is defined in that file, not only called or sourced there."""
        tree = self.tree({"os/overlay/etc/init.d/soundtap": "#!/bin/sh\nmain() {\n\t. /opt/x.sh\n\tstart_x\n}\n",
                          "os/overlay/opt/x.sh": "#!/bin/sh\nstart_x() {\n\tinner() { :; }\n\techo use_tempaddr\n}\n",
                          "os/board/post-build.sh": "set -e\n",
                          "app/internal/web/health.go": "package web\n"})
        adr = f"{ADRS}/0001-x.md"
        text = """# 0001. X
- `os/overlay/opt/x.sh`: `start_x`, `inner` (nested), `use_tempaddr`, `net/ipv6/conf/*/x`, `SOME_VAR`,
  `start_x` on a continuation line; `app/internal/web/health.go`: `lowerGo`, `plain`.
- `os/overlay/etc/init.d/soundtap`: `main` and `start_x`, which it only calls, and `gone`.
- `os/board/post-build.sh` (`set`), `os/overlay/opt/x.sh --flag`: `start_x`.

`os/overlay/opt/x.sh` in a paragraph: `gone` is not checked.

- A new item: `fresh` is not checked either.
"""
        self.assertEqual(reference_errors(tree, adr, text), [
            f"{adr}: missing shell function start_x in os/overlay/etc/init.d/soundtap",
            f"{adr}: missing shell function gone in os/overlay/etc/init.d/soundtap",
        ])
        page = f"{PAGES[0]}x/README.md"
        self.assertEqual(reference_errors(tree, page, text + "`os/gone.sh`\n"),
                         [f"{page}: missing path os/gone.sh"], "rule 6 is for ADRs only")

    def test_pages_checked(self) -> None:
        """The ADRs, the pages under docs/hardware and docs/contributors and the two root guides are read, links from the page's own directory; the ADR index and other root pages are not."""
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            names = (*GUIDES, f"{PAGES[1]}testing/x.md", f"{ADRS}/0001-x.md", f"{PAGES[0]}st10/x.md",
                     f"{ADRS}/README.md", "README.md")
            for name in names:
                (root / name).parent.mkdir(parents=True, exist_ok=True)
                (root / name).write_text(f"[x]({'../' * name.count('/')}os/gone.sh)\n")
            subprocess.run(["git", "init", "-q"], cwd=root, check=True)
            subprocess.run(["git", "add", "."], cwd=root, check=True)
            self.assertEqual(all_errors(root), [f"{n}: missing path os/gone.sh" for n in names[:5]])

    def test_allowlist_ignores_comments_and_blank_lines(self) -> None:
        """Comments and blank lines in the allow-list are not entries."""
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "allow.txt"
            path.write_text("# header\n\n0001-x.md: missing path app/gone.go\n")
            self.assertEqual(read_allowlist(path), ["0001-x.md: missing path app/gone.go"])


if __name__ == "__main__":
    unittest.main()
