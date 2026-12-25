# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Exercise the Python test runner's discovery diagnostics."""

import contextlib
import importlib.util
import io
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location("python_tests_runner", ROOT / "tools/ci/python_tests.py")
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class PythonTestsRunnerTest(unittest.TestCase):
    """Run small fixture suites through the real runner."""

    def run_fixture(self, source: str, fake: tuple[int, str] | None = None, missing: str | None = None) -> tuple[int, str]:
        """Run a fixture in a temporary test tree and capture its summary."""
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for top in ("os/tests", "recovery/tests"):
                (root / top).mkdir(parents=True)
            (root / "os/tests/test_fixture.py").write_text(source)
            if missing != "recovery/tests":
                (root / "recovery/tests/test_other.py").write_text("import unittest\nclass Other(unittest.TestCase):\n def test_ok(self): pass\n")
            if missing == "os/tests":
                (root / "os/tests/test_fixture.py").unlink()
            output = io.StringIO()
            previous = Path.cwd()
            try:
                os.chdir(root)
                with patch.object(runner, "ROOT", root), patch.object(sys, "argv", ["python_tests.py", "1"]), \
                        patch.object(runner, "run", **({"return_value": ("test_fixture.py", *fake[:1], 0.0, fake[1])} if fake else {"wraps": runner.run})), contextlib.redirect_stdout(output):
                    result = runner.main()
            finally:
                os.chdir(previous)
            if str(root / "os/tests") in sys.path:
                sys.path.remove(str(root / "os/tests"))
            sys.modules.pop("test_fixture", None)
            sys.modules.pop("test_other", None)
            return result, output.getvalue()

    def test_duplicate_basename_runs_each_class_once(self) -> None:
        """Two files sharing a name under one root each run once, under their own path."""
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for sub, cls in (("one", "First"), ("two", "Second")):
                directory = root / "os/tests" / sub
                directory.mkdir(parents=True)
                (directory / "__init__.py").touch()
                (directory / "test_shared.py").write_text(
                    f"import unittest\nclass {cls}(unittest.TestCase):\n def test_ok(self): pass\n",
                )
            (root / "recovery/tests").mkdir(parents=True)
            (root / "recovery/tests/test_other.py").write_text("import unittest\nclass Other(unittest.TestCase):\n def test_ok(self): pass\n")
            output = io.StringIO()
            previous = Path.cwd()
            try:
                os.chdir(root)
                with patch.object(runner, "ROOT", root), patch.object(sys, "argv", ["runner", "1"]), contextlib.redirect_stdout(output):
                    result = runner.main()
            finally:
                os.chdir(previous)
                if str(root / "os/tests") in sys.path:
                    sys.path.remove(str(root / "os/tests"))
                for name in ("one", "one.test_shared", "two", "two.test_shared", "test_other"):
                    sys.modules.pop(name, None)
            self.assertEqual(result, 0, output.getvalue())
            self.assertIn("Ran 3 tests in 3 files, 3 processes", output.getvalue())
            self.assertIn("ok   one/test_shared.py First", output.getvalue())
            self.assertIn("ok   two/test_shared.py Second", output.getvalue())

    def test_missing_root_files_fail(self) -> None:
        """Both expected roots must contain test files."""
        for top in ("os/tests", "recovery/tests"):
            with self.subTest(top=top):
                result, output = self.run_fixture("import unittest\n", missing=top)
                self.assertEqual(result, 1)
                self.assertIn(top, output)

    def test_empty_discovery_is_reported(self) -> None:
        """A file with no tests is distinguished from a passing suite."""
        result, output = self.run_fixture("import unittest\n")
        self.assertEqual(result, 0)
        self.assertIn("(zero tests)", output)

    def test_skipped_test_is_counted(self) -> None:
        """A legitimate skip counts as a discovered test, and shows on its line and in the summary."""
        result, output = self.run_fixture('import unittest\nclass Fixture(unittest.TestCase):\n @unittest.skip("reason")\n def test_skip(self): pass\n')
        self.assertEqual(result, 0)
        self.assertIn("Ran 2 tests", output)
        self.assertRegex(output, r"(?m)^ok   test_fixture\.py Fixture \d+s \(1 skipped\)$")
        self.assertRegex(output, r"(?m)^Ran 2 tests in 2 files, 2 processes, 1 skipped: OK$")
        self.assertNotIn("(zero tests)", output)
        self.assertNotIn("(missing test count)", output)

    def test_empty_file_exit_status_on_every_python(self) -> None:
        """An empty file is "zero tests" both when unittest exits 0 (before 3.12) and 5 (3.12 and later)."""
        for status in (0, 5):
            with self.subTest(status=status):
                result, output = self.run_fixture("import unittest\n", (status, "Ran 0 tests in 0.000s\n\nNO TESTS RAN\n"))
                self.assertEqual(result, 0)
                self.assertIn("(zero tests)", output)

    def test_exit_5_with_tests_is_a_failure(self) -> None:
        """Exit 5 is forgiven only when nothing ran."""
        result, _ = self.run_fixture("import unittest\n", (5, "Ran 3 tests in 0.1s\n"))
        self.assertEqual(result, 1)

    def test_success_without_summary_fails(self) -> None:
        """A successful process without a unittest count is unexplained."""
        result, output = self.run_fixture("import unittest\n", (0, "unexpected output\n"))
        self.assertEqual(result, 1)
        self.assertIn("FAIL", output)
