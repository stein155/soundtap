# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""user.sh's helpers, one at a time: what they hand soundtapd and what they refuse.

grant_soundtapd's own tests (test_soundtapd_user.py) run them together; these pin each one.
chgrp, chmod and chown are recorded stubs, since the test runs as an ordinary user.
"""
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript


class UserHelpers(unittest.TestCase):
    """shared_dir, shared_file, grant and mark_network_ready."""

    def setUp(self) -> None:
        """Make an init script root with chown, chgrp and chmod stubbed."""
        self.dir = tempfile.TemporaryDirectory()
        self.init = InitScript(self.dir.name)
        for cmd in ("chown", "chgrp", "chmod"):
            self.init.stub(cmd)
        self.root = Path(self.dir.name)

    def tearDown(self) -> None:
        """Remove the temp root."""
        self.dir.cleanup()

    def log(self) -> str:
        """Return the init log, empty when nothing was logged."""
        return self.init.log.read_text() if self.init.log.exists() else ""

    def test_shared_dir_is_made_group_soundtapd_and_sticky(self) -> None:
        """shared_dir makes the directory and gives it to group soundtapd as 1775."""
        d = self.root / "a/b"
        self.init.run(f'SOUNDTAPD_USER=soundtapd\nshared_dir "{d}"')
        self.assertTrue(d.is_dir())
        self.assertEqual(self.init.calls(), [f"chgrp soundtapd {d}", f"chmod 1775 {d}"])
        self.assertEqual(self.log(), "")

    def test_shared_dir_failure_is_logged(self) -> None:
        """A directory that cannot be handed over is logged, and the boot goes on."""
        self.init.stub("chgrp", "exit 1")
        d = self.root / "d"
        done = self.init.run(f'SOUNDTAPD_USER=soundtapd\nshared_dir "{d}"; echo "rc=$?"')
        self.assertIn(f"ERROR: {d} not shared with soundtapd", self.log())
        self.assertEqual(self.init.calls(), [f"chgrp soundtapd {d}"])
        self.assertIn("rc=0", done.stdout)

    def test_shared_file_replaces_a_link_with_a_file_of_its_own(self) -> None:
        """A link planted where a shared file belongs is removed, so root never writes through it."""
        target = self.root / "elsewhere"
        target.write_text("keep\n")
        f = self.root / "resolv.conf"
        f.symlink_to(target)
        self.init.run(f'SOUNDTAPD_USER=soundtapd\nshared_file "{f}"')
        self.assertFalse(f.is_symlink())
        self.assertEqual((f.read_text(), target.read_text()), ("", "keep\n"))
        self.assertEqual(self.init.calls(), [f"chown root:soundtapd {f}", f"chmod 0664 {f}"])

    def test_shared_file_keeps_what_is_there(self) -> None:
        """A shared file that exists keeps its content."""
        f = self.root / "ntp-servers"
        f.write_text("pool\n")
        self.init.run(f'SOUNDTAPD_USER=soundtapd\nshared_file "{f}"')
        self.assertEqual(f.read_text(), "pool\n")

    def test_grant_takes_nodes_only(self) -> None:
        """A grant hands over the nodes that exist and skips a missing node and a directory."""
        node, missing, folder = self.root / "ttyS0", self.root / "ttyS9", self.root / "by-path"
        node.write_text("")
        folder.mkdir()
        self.init.run(f'SOUNDTAPD_USER=soundtapd\ngrant 0660 "{node}" "{missing}" "{folder}"')
        self.assertEqual(self.init.calls(), [f"chgrp soundtapd {node}", f"chmod 0660 {node}"])

    def test_grant_failure_is_logged_and_the_rest_go_on(self) -> None:
        """A node that cannot be handed over is logged and the next one is still handed over."""
        a, b = self.root / "a", self.root / "b"
        for p in (a, b):
            p.write_text("")
        self.init.stub("chmod", f'[ "$2" != "{a}" ]')
        self.init.run(f'SOUNDTAPD_USER=soundtapd\ngrant 0660 "{a}" "{b}"')
        self.assertIn(f"ERROR: {a} not granted to soundtapd", self.log())
        self.assertEqual(self.init.calls()[-2:], [f"chgrp soundtapd {b}", f"chmod 0660 {b}"])

    def test_mark_network_ready_hands_the_marker_to_soundtapd(self) -> None:
        """The network-ready marker is made once and given to soundtapd, which removes it later."""
        ready = self.root / "network-ready"
        self.init.run(f'NETWORK_READY="{ready}" SOUNDTAPD_USER=soundtapd\nmark_network_ready')
        self.assertTrue(ready.exists())
        self.assertEqual(self.init.calls(), [f"chown soundtapd {ready}"])

    def test_mark_network_ready_without_the_user(self) -> None:
        """Without the soundtapd user the marker is root's, and an existing one is left as it is."""
        ready = self.root / "network-ready"
        ready.write_text("x")
        self.init.run(f'NETWORK_READY="{ready}" SOUNDTAPD_USER=\nmark_network_ready')
        self.assertEqual((ready.read_text(), self.init.calls()), ("x", []))


if __name__ == "__main__":
    unittest.main()
