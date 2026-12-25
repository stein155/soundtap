# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""soundtapd runs as its own user (ADR 0066): what init hands it, and how it starts.

grant_soundtapd gives the user soundtapd its device nodes, the shared runtime directories and,
through migrate_nv_owner, the state on /mnt/nv that every earlier build left root's. The test
runs as an ordinary user, so chgrp, chmod and chown are recorded stubs; find is the real one,
which is what decides which files a boot hands over. SOUNDTAPD_USER stands in for the user:
the test's own name where the files are already that user's (every boot after the first), root
where none are (the first boot after the update).
"""
import os
import socket
import tempfile
import unittest
from pathlib import Path

from boot.init_script import InitScript


def owner_calls(init: InitScript) -> list[str]:
    """Return the recorded chown, chgrp and chmod calls."""
    return [c for c in init.calls() if c.split()[0] in ("chown", "chgrp", "chmod")]


class GrantSoundtapd(unittest.TestCase):
    """grant_soundtapd and soundtapd_user."""

    def setUp(self) -> None:
        """Make an init script root with chown, chgrp and chmod stubbed."""
        self.dir = tempfile.TemporaryDirectory()
        self.init = InitScript(self.dir.name)
        for cmd in ("chown", "chgrp", "chmod"):
            self.init.stub(cmd)

    def tearDown(self) -> None:
        """Remove the temp root."""
        self.dir.cleanup()

    def node(self, path: Path) -> Path:
        """Create an empty file at path, with its parents."""
        p = Path(path)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text("")
        return p

    def test_without_the_user_nothing_changes(self) -> None:
        """Without the soundtapd user nothing changes owner and soundtapd runs as root."""
        self.init.stub("id", "exit 1")
        r = self.init.run('soundtapd_user\ngrant_soundtapd\necho "user=[$SOUNDTAPD_USER]"')
        self.assertIn("user=[]", r.stdout)
        self.assertEqual(owner_calls(self.init), [])
        self.assertIn("soundtapd runs as root", self.init.log.read_text())

    def test_devices_and_directories(self) -> None:
        """Init hands soundtapd its device nodes, sysfs files and shared runtime directories, and root keeps the FIFOs."""
        init = self.init
        dev, sysfs = init.dev, init.sys
        for n in ("watchdog", "lirc0", "input/event0", "spidev1.0", "ttyS0", "snd/pcmC0D0p", "mtd0", "mtd8"):
            self.node(dev / n)
        (dev / "snd/by-path").mkdir()
        self.node(sysfs / "class/leds/st10:white/brightness")
        self.node(sysfs / "class/gpio/export")
        self.node(sysfs / "class/gpio/gpio72/value")
        self.node(sysfs / "class/gpio/gpio72/direction")
        os.mkfifo(init.run_dir / "snapcast.pcm")
        os.mkfifo(init.run_dir / "log.fifo")
        init.stub("find")  # migrate_nv_owner's: this host has no user soundtapd to look for
        init.run("SOUNDTAPD_USER=soundtapd\ngrant_soundtapd")
        calls = owner_calls(init)
        for n in ("watchdog", "lirc0", "input/event0", "spidev1.0", "ttyS0", "snd/pcmC0D0p"):
            self.assertIn(f"chgrp soundtapd {dev / n}", calls)
            self.assertIn(f"chmod 0660 {dev / n}", calls)
        for n in ("mtd0", "mtd8"):  # NAND is read-only for soundtapd: writes go to soundtap-root
            self.assertIn(f"chmod 0640 {dev / n}", calls)
        self.assertFalse(any(str(dev / "snd/by-path") in c for c in calls), "a directory got a device's mode")
        self.assertIn(f"chmod 0664 {sysfs}/class/leds/st10:white/brightness", calls)
        self.assertIn(f"chmod 0220 {sysfs}/class/gpio/export", calls)
        self.assertIn(f"chown soundtapd:soundtapd {sysfs}/class/gpio/gpio72/value", calls)
        # Shared and sticky: soundtapd adds its own entries, root's stay root's.
        self.assertIn(f"chmod 1775 {init.var_run}", calls)
        self.assertIn(f"chmod 1775 {init.run_dir}", calls)
        self.assertIn(f"chmod 0750 {init.root_run}", calls)
        for f in ("ntp-servers", "lan-net.wlan0"):
            self.assertTrue((init.run_dir / f).is_file())
            self.assertIn(f"chmod 0664 {init.run_dir / f}", calls)
        self.assertIn(f"chmod 0664 {init.tmp}/resolv.conf", calls)
        # The tmpfs copy soundtapd runs from stays root's: nothing replaces it at runtime.
        self.assertNotIn(f"chown -R soundtapd:soundtapd {init.app}", calls)
        # The tap stays root's: soundtapd writes it through its group (protected_fifos=2).
        self.assertIn(f"chgrp soundtapd {init.run_dir}/snapcast.pcm", calls)
        self.assertIn(f"chmod 0664 {init.run_dir}/snapcast.pcm", calls)
        # udhcpc's script logs into the FIFO as soundtapd; it stays root's for the same reason.
        self.assertIn(f"chgrp soundtapd {init.run_dir}/log.fifo", calls)
        self.assertIn(f"chmod 0620 {init.run_dir}/log.fifo", calls)
        self.assertFalse(any(c.startswith("chown") and c.endswith("snapcast.pcm") for c in calls),
                         "the tap went to soundtapd: init's exec 6<> of it then fails and ends the boot")
        self.assertIn(f"chown spotify:audio {init.run_dir}/spotify", calls)
        self.assertIn(f"chmod 2770 {init.run_dir}/snapserver", calls)
        self.assertFalse(init.log.exists() and "ERROR" in init.log.read_text(), init.log.exists() and init.log.read_text())

    def test_a_link_in_place_of_a_shared_file_is_not_followed(self) -> None:
        """A symlink in place of a shared file is replaced, not followed."""
        init = self.init
        target = Path(self.dir.name) / "elsewhere"
        target.write_text("root's\n")
        (init.run_dir / "ntp-servers").symlink_to(target)
        init.run('SOUNDTAPD_USER=soundtapd\nshared_file "$RUN_DIR/ntp-servers"')
        self.assertFalse((init.run_dir / "ntp-servers").is_symlink())
        self.assertEqual(target.read_text(), "root's\n")
        self.assertNotIn(f"chown root:soundtapd {target}", owner_calls(init))


class MigrateNVOwner(unittest.TestCase):
    """The first boot after the update hands soundtapd its state; later boots write nothing."""

    def migrate(self, user: str) -> tuple[list[str], str]:
        """Run migrate_nv_owner with SOUNDTAPD_USER=user over a sample /mnt/nv; return (owner calls, log)."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            for cmd in ("chown", "chgrp", "chmod"):
                init.stub(cmd)
            (init.run_dir / "persistent-storage").touch()
            home = init.nv / "soundtap"
            (home / "codec").mkdir(parents=True)
            for f in ("presets.json", "presets.json.settings", "codec/rhino_sm2_normal.cfg", "current-boot.log", "previous-boot.1.log"):
                (home / f).write_text("{}")
            for f in ("wifi.conf", "wifi.conf.known", "soundtap-clock"):
                (init.nv / f).write_text("x\n")
            init.run(f"SOUNDTAPD_USER={user}\nmigrate_nv_owner")
            log = init.log.read_text() if init.log.exists() else ""
            return [c.replace(d, "") for c in owner_calls(init)], log

    def test_a_link_in_librespots_tree_is_not_followed(self) -> None:
        """A link librespot left in place of its system directory is replaced, and root's chmod stays off its target."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            for cmd in ("chown", "chgrp", "chmod"):
                init.stub(cmd)
            (init.run_dir / "persistent-storage").touch()
            target = Path(d) / "elsewhere"
            target.mkdir()
            (init.nv / "spotify").mkdir(parents=True)
            (init.nv / "spotify" / "system").symlink_to(target)
            init.run("SOUNDTAPD_USER=soundtapd\nmigrate_nv_owner")
            system = init.nv / "spotify" / "system"
            self.assertFalse(system.is_symlink(), "root's chmod 0700 follows the link")
            self.assertTrue(system.is_dir())

    def test_a_link_that_cannot_be_removed_is_not_chmodded(self) -> None:
        """When the link stays (flash went read-only), root's chmod is not run on it."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            for cmd in ("chown", "chgrp", "chmod", "rm"):
                init.stub(cmd)
            (init.run_dir / "persistent-storage").touch()
            (init.nv / "spotify").mkdir(parents=True)
            (init.nv / "spotify" / "system").symlink_to(Path(d))
            init.run("SOUNDTAPD_USER=soundtapd\nmigrate_nv_owner\necho went-on")
            self.assertFalse(any("spotify" in c for c in owner_calls(init) if c.startswith("chmod")))
            self.assertIn("not a directory tree", init.log.read_text())

    def test_first_boot_hands_everything_over(self) -> None:
        """The first boot hands soundtapd its state, but not root's clock file or init's boot logs."""
        calls, log = self.migrate("root")  # none of the test's files is root's: an old build's
        chowned = " ".join(c for c in calls if c.startswith("chown -h root:root"))
        for f in ("soundtap", "soundtap/presets.json", "soundtap/presets.json.settings", "soundtap/codec/rhino_sm2_normal.cfg"):
            self.assertIn(f"/mnt/nv/{f}", chowned.split())
        self.assertIn("chown root:root /mnt/nv/wifi.conf", calls)
        self.assertIn("chown root:root /mnt/nv/wifi.conf.known", calls)
        self.assertFalse(any("soundtap-clock" in c for c in calls), "root's clock file handed over")
        self.assertFalse(any("/soundtap/" in c and "boot" in c for c in calls), "init's boot logs handed over")
        self.assertIn("chmod 1775 /mnt/nv", calls)
        self.assertNotIn("not all", log)  # the test machine has no spotify user: that tree is not checked here

    def test_soundtapd_may_add_to_the_boot_trace(self) -> None:
        """The boot trace stays root's, writable by group soundtapd, which notes a Wi-Fi join in it."""
        user = str(os.getuid())
        calls, log = self.migrate(user)
        # chown, not chgrp: a trace soundtapd created after a factory reset is root's again,
        # or protected_regular would refuse init's own lines.
        self.assertIn(f"chown root:{user} /mnt/nv/soundtap-boot.log", calls)
        self.assertIn("chmod 0664 /mnt/nv/soundtap-boot.log", calls)
        self.assertNotIn("soundtap-boot.log", log)

    def test_a_trace_flash_cannot_take_does_not_stop_the_boot(self) -> None:
        """With /mnt/nv full or read-only and no trace, the hand-over goes on past it."""
        if os.geteuid() == 0:
            self.skipTest("a read-only directory does not stop root")
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            for cmd in ("chown", "chgrp", "chmod"):
                init.stub(cmd)
            (init.run_dir / "persistent-storage").touch()
            (init.nv / "soundtap").mkdir()
            init.nv.chmod(0o555)  # the stubbed chmod leaves it so: the trace cannot be made
            try:
                done = init.run("SOUNDTAPD_USER=soundtapd\nmigrate_nv_owner\necho went-on", check=False)
            finally:
                init.nv.chmod(0o755)
            self.assertIn("went-on", done.stdout, done.stderr)

    def test_later_boots_write_nothing_in_its_home(self) -> None:
        """Later boots change no owner in soundtapd's home."""
        calls, _ = self.migrate(str(os.getuid()))  # every file already the user's (find takes a uid)
        self.assertFalse([c for c in calls if c.startswith("chown -h") and "/soundtap" in c], calls)

    def test_without_persistent_storage_soundtapd_gets_the_volatile_tree(self) -> None:
        """On the tmpfs that stands in for dead or read-only flash, soundtapd still gets /mnt/nv and its home.

        Without them it cannot save the network the setup page hands it, and the speaker never
        leaves its setup AP.
        """
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            for cmd in ("chown", "chgrp", "chmod"):
                init.stub(cmd)
            (init.nv / "soundtap").mkdir()  # rotate_boot_logs made it, as root
            init.run("SOUNDTAPD_USER=root\nmigrate_nv_owner")
            calls = [c.replace(d, "") for c in owner_calls(init)]
            self.assertIn("chgrp root /mnt/nv", calls)
            self.assertIn("chmod 1775 /mnt/nv", calls)
            self.assertIn("chown -h root:root /mnt/nv/soundtap", calls)


class StartsAsItsOwnUser(unittest.TestCase):
    """How init starts soundtapd as its own user."""

    def test_network_ready_is_soundtapds(self) -> None:
        """The network-ready marker is made and given to soundtapd."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            init.stub("chown")
            init.run(f'SOUNDTAPD_USER=soundtapd NETWORK_READY="{init.run_dir}/network-ready"\nmark_network_ready')
            self.assertTrue((init.run_dir / "network-ready").exists())
            self.assertIn(f"chown soundtapd {init.run_dir}/network-ready", init.calls())

    def test_network_ready_is_not_reopened_once_soundtapds(self) -> None:
        """An existing network-ready marker is left as it is.

        protected_regular=2 refuses root's O_CREAT open of soundtapd's marker in the sticky
        /run/soundtap, and a failed redirection on ":" ends the shell: init leaves it be.
        """
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            init.stub("chown")
            marker = init.run_dir / "network-ready"
            marker.write_text("soundtapd's\n")
            init.run(f'SOUNDTAPD_USER=soundtapd NETWORK_READY="{marker}"\nmark_network_ready')
            self.assertEqual(marker.read_text(), "soundtapd's\n")

    def test_soundtapd_starts_through_the_helper(self) -> None:
        """With the user, soundtapd starts through soundtap-root's exec-soundtapd once the helper serves."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            helper = init.bin / "soundtap-root"
            # The helper's serve loop ends the test's background job; the socket is a real one.
            sock = socket.socket(socket.AF_UNIX)
            sock.bind(str(init.root_run / "sock"))
            try:
                init.stub("soundtap-root", 'case "$1" in serve) kill $PPID;; exec-soundtapd) shift; echo "as soundtapd: $*"; kill $PPID;; esac')
                init.stub("sleep")
                init.stub("wget")
                init.stub("cut", "echo 0")
                r = init.run(f'SOUNDTAPD_USER=soundtapd ROOT_HELPER="{helper}" SOUNDTAPD_BIN=/run/audio-bin/app/soundtapd\n'
                             f'SOUNDTAPD_OVERRIDE="{d}/none" WATCHDOG_DISARM="{init.run_dir}/booted" CRASH_REBOOT=\n'
                             'start_root_helper\necho "exec=[$SOUNDTAPD_EXEC]"\nsoundtapd_loop -no-audio', check=False)
            finally:
                sock.close()
            self.assertIn(f"exec=[{helper} exec-soundtapd]", r.stdout)
            self.assertIn("soundtap-root serve", init.calls())
            self.assertIn("soundtap-root exec-soundtapd /run/audio-bin/app/soundtapd -home /mnt/nv/soundtap -no-audio", init.calls())

    def test_without_the_user_soundtapd_starts_directly(self) -> None:
        """Without the soundtapd user soundtapd starts directly, not through the helper."""
        with tempfile.TemporaryDirectory() as d:
            init = InitScript(d)
            r = init.run(f'SOUNDTAPD_USER= ROOT_HELPER="{init.bin}/soundtap-root"\nstart_root_helper\necho "exec=[$SOUNDTAPD_EXEC]"')
            self.assertIn("exec=[]", r.stdout)


if __name__ == "__main__":
    unittest.main()
