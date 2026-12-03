# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""todo_lint.py fails on an open marker in our own code and leaves what is not ours alone."""

import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools/ci"))
import todo_lint  # noqa: E402

# Spelled in two parts so this file is not itself a finding.
W_A = "TO" + "DO"
W_B = "FIX" + "ME"
W_C = "X" + "XX"


class TodoLintTest(unittest.TestCase):
    """The tree carries no marker, and a marker is found wherever it is ours."""

    def tree(self, files: dict[str, str | bytes], tracked: list[str] | None = None) -> list[str]:
        """Write files into a temporary tree and return what todo_lint finds in the tracked ones.

        Every file is tracked unless `tracked` names the ones git would list.
        """
        tmp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        for name, data in files.items():
            (tmp / name).parent.mkdir(parents=True, exist_ok=True)
            (tmp / name).write_bytes(data if isinstance(data, bytes) else data.encode())
        return todo_lint.findings(tmp, files if tracked is None else tracked)

    def test_the_repository_has_no_open_marker(self) -> None:
        """Our own code carries none of the three markers."""
        if not shutil.which("git") or not (ROOT / ".git").exists():
            self.skipTest("needs a git checkout")
        names = subprocess.run(["git", "ls-files", "-z"], cwd=ROOT, capture_output=True, check=True).stdout
        self.assertEqual(todo_lint.findings(ROOT, filter(None, names.decode().split("\0"))), [])

    def test_each_marker_is_reported_with_its_place(self) -> None:
        """All three words are findings, named by file and line."""
        found = self.tree({"app/a.go": f"x := 1\n// {W_A}: later\n",
                           "os/b.sh": f"# {W_B} soon\n",
                           "info/c.md": f"see {W_C}\n"})
        self.assertEqual(sorted(f.split(":")[0] + ":" + f.split(":")[1] for f in found),
                         ["app/a.go:2", "info/c.md:1", "os/b.sh:1"])

    def test_what_is_not_ours_is_left_alone(self) -> None:
        """Vendored modules, patches, lock files and binaries are not read."""
        self.assertEqual(self.tree({"app/vendor/x/y.go": f"// {W_A}\n",
                                    "os/p/0001.patch": f" // {W_A}: upstream\n",
                                    "app/frontend/package-lock.json": f'"{W_C}"\n',
                                    "img.png": b"\0" + W_A.encode()}), [])

    def test_a_file_git_does_not_track_is_not_read(self) -> None:
        """An ignored build folder or an untracked file is never looked at, whatever it holds."""
        files = {"app/a.go": "x := 1\n", "os/bootloader/build/u-boot.c": f"/* {W_A} */\n",
                 ".gocache/x.go": f"// {W_B}\n"}
        self.assertEqual(self.tree(files, tracked=["app/a.go"]), [])
        self.assertEqual(len(self.tree(files)), 2)

    def test_no_file_names_is_an_error_not_a_pass(self) -> None:
        """A failed `git ls-files` leaves stdin empty, and reading nothing must not pass."""
        done = subprocess.run([sys.executable, "-I", str(ROOT / "tools/ci/todo_lint.py"), str(ROOT)],
                              input=b"", capture_output=True, check=False)
        self.assertEqual(done.returncode, 2, done.stderr)

    def test_a_word_inside_another_is_not_a_marker(self) -> None:
        """Mktemp templates, lower case words and longer words pass."""
        self.assertEqual(self.tree({"a.sh": f"mktemp x.{W_C}{W_C}\ntodo := 1\n{W_A}LIST\nMPC8{W_C}\n"}), [])


if __name__ == "__main__":
    unittest.main()
