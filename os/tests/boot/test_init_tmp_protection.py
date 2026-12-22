# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Root must not follow or write into what another user planted in /tmp.

soundtapd's Wi-Fi manager writes the hostapd, udhcpd and wpa_supplicant configs into /tmp as
root, and the media daemons' users can write there too. Runs the init script's set_kernel_params against a
temp /proc/sys.
"""
import tempfile
import unittest

from boot.init_script import InitScript

WANT = {"fs/protected_symlinks": "1", "fs/protected_hardlinks": "1",
        "fs/protected_regular": "2", "fs/protected_fifos": "2",
        "kernel/panic": "5", "vm/panic_on_oom": "2"}


class TmpProtection(unittest.TestCase):
    """set_kernel_params against a temp /proc/sys."""

    def test_init_sets_the_fs_protections(self) -> None:
        """Init sets the /tmp protections and the panic settings."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            for d in ("kernel", "vm", "fs"):
                (init.proc / "sys" / d).mkdir(parents=True)
            init.run("set_kernel_params")
            got = {k: (init.proc / "sys" / k).read_text().strip() for k in WANT}
        self.assertEqual(got, WANT)

    def test_a_key_the_kernel_lacks_does_not_stop_the_rest(self) -> None:
        """A key the kernel lacks does not stop the other writes."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            (init.proc / "sys/fs").mkdir(parents=True)  # no kernel/ or vm/: those writes fail
            done = init.run("set_kernel_params; echo done")
            self.assertEqual(done.stdout, "done\n")
            self.assertEqual((init.proc / "sys/fs/protected_fifos").read_text(), "2\n")


class TmpMount(unittest.TestCase):
    """mount_tmp caps a /tmp the kernel already mounted and tells storage that is missing."""

    def run_mount_tmp(self, mounts: str, mount_rc: int, remount_rc: int = 1) -> tuple[str, str]:
        """Run mount_tmp with /proc/mounts holding mounts and a mount that exits mount_rc, remount_rc for a remount.

        The recorded mount calls are left in self.calls.
        """
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            init.stub("mount", f'case "$*" in *remount*) exit {remount_rc} ;; esac; exit {mount_rc}')
            (init.proc / "mounts").write_text(mounts)
            done = init.run('TMP_DIR=/tmp; mount_tmp; echo "rc=$?"')
            self.calls = init.calls()
            return done.stdout, init.log.read_text() if init.log.exists() else ""

    def test_a_tmp_the_kernel_mounted_gets_the_cap(self) -> None:
        """A failed mount with /tmp already a tmpfs remounts it with the size cap and logs nothing."""
        out, log = self.run_mount_tmp("tmpfs /tmp tmpfs rw 0 0\n", 1, 0)
        self.assertEqual((out, log), ("rc=0\n", ""))
        self.assertEqual(self.calls[-1], "mount -o remount,mode=1777,size=32m /tmp")

    def test_a_failed_remount_is_logged_and_boot_goes_on(self) -> None:
        """When the remount fails too, the uncapped tmpfs is logged and mount_tmp still returns 0."""
        out, log = self.run_mount_tmp("tmpfs /tmp tmpfs rw 0 0\n", 1, 1)
        self.assertIn("rc=0", out)
        self.assertIn("WARNING: /tmp stays the tmpfs already there, without mode=1777,size=32m", log)

    def test_missing_storage_is_logged_and_boot_goes_on(self) -> None:
        """A failed mount with nothing on /tmp logs a warning and still returns 0."""
        out, log = self.run_mount_tmp("proc /proc proc rw 0 0\n", 1)
        self.assertIn("rc=0", out)
        self.assertIn("WARNING: /tmp tmpfs mount failed", log)

    def test_wrong_type_and_non_mountpoint_are_reported(self) -> None:
        """Warn for a wrong filesystem or a path appearing outside the mountpoint field."""
        for mounts, warning in (("dev /tmp ext4 rw 0 0\n", "unexpected filesystem ext4"),
                                ("/tmp /else tmpfs rw 0 0\n", "nothing is mounted")):  # noqa: S108 - a mount table line, not a file
            with self.subTest(mounts=mounts):
                out, log = self.run_mount_tmp(mounts, 1)
                self.assertIn("rc=0", out)
                self.assertIn(warning, log)

    def test_a_working_mount_is_silent(self) -> None:
        """A successful mount logs nothing."""
        out, log = self.run_mount_tmp("", 0)
        self.assertEqual((out, log), ("rc=0\n", ""))

    def test_a_missing_proc_mounts_still_returns_zero(self) -> None:
        """Without /proc/mounts the failure is logged and boot goes on."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            init.stub("mount", "exit 1")
            done = init.run('TMP_DIR=/tmp; mount_tmp; echo "rc=$?"')
            self.assertIn("rc=0", done.stdout)
            self.assertIn("WARNING", init.log.read_text())


class Ipv6TemporaryAddresses(unittest.TestCase):
    """set_kernel_params prefers temporary IPv6 addresses for connections out (ADR 0134)."""

    def test_every_interface_and_the_default_prefer_temporary_addresses(self) -> None:
        """all, default and every interface already there get use_tempaddr 2."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            conf = init.proc / "sys/net/ipv6/conf"
            for name in ("all", "default", "lo", "wlan0"):
                (conf / name).mkdir(parents=True)
                (conf / name / "use_tempaddr").write_text("0\n")
            init.run("set_kernel_params")
            got = {name: (conf / name / "use_tempaddr").read_text().strip() for name in ("all", "default", "lo", "wlan0")}
        self.assertEqual(got, dict.fromkeys(("all", "default", "lo", "wlan0"), "2"))

    def test_a_kernel_without_ipv6_is_left_alone(self) -> None:
        """Without /proc/sys/net/ipv6 (a stock kernel) nothing is written and the rest goes on."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            (init.proc / "sys/fs").mkdir(parents=True)
            done = init.run("set_kernel_params; echo done")
            self.assertEqual(done.stdout, "done\n")
            self.assertFalse((init.proc / "sys/net").exists())


class Icmpv6EchoToGroups(unittest.TestCase):
    """set_kernel_params leaves ICMPv6 echo requests to multicast and anycast addresses unanswered (CVE-2010-4563)."""

    KEYS = ("echo_ignore_multicast", "echo_ignore_anycast")

    def test_the_speaker_ignores_echo_to_multicast_and_anycast(self) -> None:
        """Both echo_ignore keys are 1 after set_kernel_params."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            icmp = init.proc / "sys/net/ipv6/icmp"
            icmp.mkdir(parents=True)
            for key in self.KEYS:
                (icmp / key).write_text("0\n")
            init.run("set_kernel_params")
            got = {key: (icmp / key).read_text().strip() for key in self.KEYS}
        self.assertEqual(got, dict.fromkeys(self.KEYS, "1"))

    def test_unicast_echo_and_the_other_ipv6_keys_are_left_alone(self) -> None:
        """Only the two echo keys change under net/ipv6/icmp; neighbour discovery's keys are not written."""
        with tempfile.TemporaryDirectory() as tmp:
            init = InitScript(tmp)
            icmp = init.proc / "sys/net/ipv6/icmp"
            icmp.mkdir(parents=True)
            for key in (*self.KEYS, "ratelimit"):
                (icmp / key).write_text("0\n")
            init.run("set_kernel_params")
            written = {p.name for p in icmp.iterdir() if p.read_text() != "0\n"}
        self.assertEqual(written, set(self.KEYS))


if __name__ == "__main__":
    unittest.main()
