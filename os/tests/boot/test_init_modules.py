# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The init script's modules: each is sourced once, only defines, and holds what main runs.

The boot's steps live in os/overlay/opt/soundtap/init, which etc/init.d/soundtap sources before
main. A module that is missing or runs something as it is sourced would end or change the boot
before there is a log, so these hold the shape the boot relies on.
"""
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from boot.init_script import INIT, LIB, InitScript, init_source

DEFINES = re.compile(r"^(\w+)\(\) \{", re.MULTILINE)
# The globals a module sets as it is sourced; every other one is set by the step that needs it.
SOURCE_GLOBALS = {"supervise.sh": {"LPM_ALIVE"}, "user.sh": {"SOUNDTAPD_USER", "SOUNDTAPD_EXEC"}}


def sourced() -> list[str]:
    """Return the modules the script sources, in order."""
    return [m[1] for line in INIT.read_text().splitlines() if (m := init_source.SOURCE.match(line))]


def main_steps() -> list[str]:
    """Return the commands main runs, one a line, in order."""
    body = re.search(r"^main\(\) \{\n(.*?)^\}", INIT.read_text(), re.MULTILINE | re.DOTALL)[1]
    return re.findall(r"^\t(\w+)", body, re.MULTILINE)


class Modules(unittest.TestCase):
    """What the init script sources, and what the modules hold."""

    def test_every_module_is_sourced_once(self) -> None:
        """The script sources each module of the directory exactly once, and no other file."""
        names = sourced()
        self.assertEqual(len(names), len(set(names)), names)
        self.assertEqual(sorted(names), sorted(p.name for p in LIB.glob("*.sh")))

    def test_every_function_is_defined_once(self) -> None:
        """No function is defined in two files: the later one would silently replace the first."""
        seen: dict[str, str] = {}
        for path in [INIT, *sorted(LIB.glob("*.sh"))]:
            for name in DEFINES.findall(path.read_text()):
                self.assertNotIn(name, seen, f"{name} in {path.name} and {seen.get(name)}")
                seen[name] = path.name

    def test_every_step_main_runs_is_a_function_after_sourcing(self) -> None:
        """Each step of main is a shell function once the modules are sourced (rm aside)."""
        steps = [s for s in main_steps() if s != "rm"]
        self.assertIn("mount_filesystems", steps)
        with tempfile.TemporaryDirectory() as tmp:
            out = InitScript(tmp).run("".join(f"command -v {s}\n" for s in steps)).stdout
        self.assertEqual(out.splitlines(), steps)  # a command on PATH would print its path

    def test_function_bodies_are_indented(self) -> None:
        """Every line inside a module's function body is indented with a tab, as main's is."""
        for path in sorted(LIB.glob("*.sh")):
            for name, body in re.findall(r"^(\w+)\(\) \{\n(.*?)^\}$", path.read_text(), re.MULTILINE | re.DOTALL):
                with self.subTest(f"{path.name}: {name}"):
                    self.assertEqual([line for line in body.splitlines() if line and not line.startswith("\t")], [])

    def test_sourcing_runs_nothing(self) -> None:
        """Sourcing the script and its modules runs no command: no output, no error, no stub called."""
        with tempfile.TemporaryDirectory() as tmp:
            empty = Path(tmp) / "empty"
            empty.mkdir()
            script = f'SOUNDTAP_INIT_LIB=1 SOUNDTAP_INIT_LIB_DIR="{LIB}"\n. "{INIT}"\necho sourced\n'
            done = subprocess.run(["/bin/sh", "-c", script], env={"PATH": str(empty)}, check=False,
                                  capture_output=True, text=True, timeout=30)
        self.assertEqual((done.returncode, done.stdout, done.stderr), (0, "sourced\n", ""))

    def test_each_module_sets_only_its_known_globals(self) -> None:
        """Sourced in order after the script's own globals, a module sets only the globals it is known to."""
        prelude = INIT.read_text().split("\nINIT_LIB_DIR=", 1)[0]
        snapshot = 'snap() { set | sed -n "s/^\\([A-Za-z_][A-Za-z0-9_]*\\)=.*/\\1/p" | sort >"$1"; }'
        names = sourced()
        with tempfile.TemporaryDirectory() as tmp:
            script = [prelude, snapshot]
            for name in names:
                script += [f'snap "{tmp}/{name}.before"', f'. "{LIB / name}"', f'snap "{tmp}/{name}.after"']
            subprocess.run(["/bin/sh", "-c", "\n".join(script)], check=True, capture_output=True, text=True,
                           timeout=30)
            for name in names:
                before = set(Path(tmp, f"{name}.before").read_text().split())
                after = set(Path(tmp, f"{name}.after").read_text().split())
                with self.subTest(name):
                    self.assertEqual(after - before, SOURCE_GLOBALS.get(name, set()))

    def test_a_missing_module_ends_the_script(self) -> None:
        """A module the image lacks ends the script at its line (rootfs_check.py refuses such an image)."""
        with tempfile.TemporaryDirectory() as tmp:
            lib = Path(tmp) / "lib"
            shutil.copytree(LIB, lib)
            (lib / "network.sh").unlink()
            script = f'SOUNDTAP_INIT_LIB=1 SOUNDTAP_INIT_LIB_DIR="{lib}"\n. "{INIT}"\necho went-on\n'
            done = subprocess.run(["/bin/sh", "-c", script], check=False, capture_output=True, text=True,
                                  timeout=30)
        self.assertNotEqual(done.returncode, 0)
        self.assertNotIn("went-on", done.stdout)

    def test_the_tree_override_needs_the_test_switch(self) -> None:
        """Without SOUNDTAP_INIT_LIB=1 the script sources /opt/soundtap/init, whatever SOUNDTAP_INIT_LIB_DIR says."""
        if Path("/opt/soundtap/init").exists():
            self.skipTest("this host has the speaker's modules: the script would boot")
        with tempfile.TemporaryDirectory() as tmp:
            planted = Path(tmp) / "planted"
            shutil.copytree(LIB, planted)
            marker = Path(tmp) / "ran"
            (planted / "subcommands.sh").write_text(f': >"{marker}"\n')
            env = {"PATH": os.environ["PATH"], "SOUNDTAP_INIT_LIB_DIR": str(planted)}
            done = subprocess.run(["/bin/sh", str(INIT)], env=env, check=False, capture_output=True,
                                  text=True, timeout=30)
            self.assertFalse(marker.exists())
        self.assertNotEqual(done.returncode, 0)
        self.assertIn("/opt/soundtap/init/subcommands.sh", done.stderr)


class Expansion(unittest.TestCase):
    """os/support/init_source.py: the one text the checks and shellcheck read."""

    def test_the_expanded_script_holds_every_module_in_order(self) -> None:
        """Each module's text sits where the script sources it, and no source line is left."""
        text = init_source.read(INIT.parents[2])
        self.assertNotIn('. "${INIT_LIB_DIR}/', text)
        at = [text.index(path.read_text().split("\n", 1)[1]) for path in
              (LIB / name for name in sourced())]
        self.assertEqual(at, sorted(at))
        self.assertLess(at[-1], text.index("\nmain() {"))

    def test_shellcheck_findings_are_named_by_their_file(self) -> None:
        """--where maps a finding on the expanded text back to the module's own file and line, and fails."""
        overlay = INIT.parents[2]
        where = init_source.lines(overlay)
        n = next(i for i, (path, _, _) in enumerate(where, 1) if path.endswith("/st20.sh"))
        done = subprocess.run(["python3", "-I", str(overlay.parent / "support/init_source.py"), "--where",
                               str(overlay)], input=f"-:{n}:3: warning: x [SC2154]\n", check=False,
                              capture_output=True, text=True, timeout=30)
        self.assertEqual(done.returncode, 1)
        self.assertEqual(done.stdout, f"{overlay}/opt/soundtap/init/st20.sh:2:3: warning: x [SC2154]\n")


if __name__ == "__main__":
    unittest.main()
