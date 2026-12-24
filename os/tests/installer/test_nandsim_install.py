# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Layer 1 of the install gate: what it expects and how its guest is set up."""
import hashlib
import importlib.util
import json
import re
import struct
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SPEC = importlib.util.spec_from_file_location("build_stu", ROOT / "os/installer/build-stu.py")
build = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(build)
sys.path.insert(0, str(ROOT / "os/support"))
import gate_cells  # noqa: E402
import models_gen  # noqa: E402

PEB = build.UBI_PEB
LAYOUT_VOL = 0x7FFFEFFF
VID_OFF, DATA_OFF = 2048, 4096


def peb(vol: int, lnum: int, sqnum: int, data: bytes) -> bytes:
    """Return one physical eraseblock as ubinize writes it: EC header, VID header, data."""
    raw = bytearray(b"\xff" * PEB)
    raw[:4] = b"UBI#"
    struct.pack_into(">II", raw, 16, VID_OFF, DATA_OFF)
    raw[VID_OFF:VID_OFF + 4] = b"UBI!"
    struct.pack_into(">II", raw, VID_OFF + 8, vol, lnum)
    struct.pack_into(">Q", raw, VID_OFF + 40, sqnum)
    raw[DATA_OFF:DATA_OFF + len(data)] = data
    return bytes(raw)


class StuExpectation(unittest.TestCase):
    """os/support/stu_expect.py derives what the guest compares NAND with, from the package alone.

    Run here on a package whose answer is known.
    """

    def test_expectation_comes_from_the_package(self) -> None:
        """The kernel and rootfs volume hashes the guest expects come from the package alone."""
        leb = PEB - DATA_OFF
        reserved = 4
        table = struct.pack(">I", reserved) + b"\0" * 168
        rootfs = b"".join((
            peb(LAYOUT_VOL, 0, 0, table),
            peb(0, 1, 1, b"stale copy of LEB 1"),
            peb(0, 0, 2, b"LEB 0"),
            peb(0, 1, 5, b"LEB 1 rewritten"),  # the higher sequence number wins
        ))
        volume = bytearray(b"\xff" * (reserved * leb))
        volume[:5] = b"LEB 0"
        volume[leb:leb + 15] = b"LEB 1 rewritten"
        payloads = {name: f"payload of {name}".encode() * 3 for name in build.SOUNDTAP_TRI_MODULES}
        payloads["soundtap-rootfs"] = rootfs
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "Update.stu"
            build.assemble_self_contained_stu(payloads, package, "soundtap-tri")
            out = subprocess.run([sys.executable, "-B", str(ROOT / "os/support/stu_expect.py"),
                                  str(package), "rhino", "binky", "spotty", "ginger", "mojo", "spotty3", "mojo3"],
                                 check=True, capture_output=True, text=True).stdout
            data = package.read_bytes()
        got = dict(line.split("=", 1) for line in out.splitlines())
        for variant, module in (("rhino", "rhino"), ("binky", "binky"), ("spotty", "spotty"),
                                ("ginger", "binky"),  # the ST300 takes the WLA's kernel
                                ("mojo", "spotty"), ("spotty3", "rhino"), ("mojo3", "rhino")):
            kernel = payloads[f"soundtap-kernel.{module}"]
            self.assertEqual(got[f"EXP_KERNEL_SHA_{variant}"], hashlib.sha256(kernel).hexdigest())
            self.assertEqual(got[f"EXP_KERNEL_LEN_{variant}"], str(len(kernel)))
        self.assertEqual(got["EXP_VOL_SHA"], hashlib.sha256(volume).hexdigest())
        self.assertEqual(got["EXP_VOL_LEN"], str(len(volume)))
        start, length = int(got["EXP_ROOTFS_OFF"]), int(got["EXP_ROOTFS_LEN"])
        self.assertEqual(data[start:start + length], rootfs)


class GateCells(unittest.TestCase):
    """os/support/gate_cells.py: the gate's models and cells come from the model table."""

    def test_every_model_gets_a_cell_and_every_family_the_full_cells(self) -> None:
        """Each model has its table row and a cell; the first model of each module family has the full cells."""
        table = models_gen.load()
        env = dict(line.split("=", 1) for line in gate_cells.lines(table))
        cells = env.pop("CELLS").strip('"').split()
        variants = env.pop("VARIANTS").strip('"').split()
        families: dict[str, list[str]] = {}
        for name, model in table["models"].items():
            variant = table["variants"][model["variant"]]
            row = env.pop(f"M_{name}").strip('"').split()
            self.assertEqual(row[:4], [model["variant"], variant["module_type"], variant["dtb"], variant["kernel"]])
            self.assertEqual(len(row), 8)  # and four chip ID bytes
            self.assertIn(model["variant"], variants)
            own = [c for c in cells if c.split("/")[0] == name]
            self.assertTrue(own, name)
            families.setdefault(variant["module_type"], []).extend(own)
        untested = [name for name, row in table["variants"].items() if row.get("untested")]
        trials = env.pop("UNTESTED_CELLS").strip('"').split()
        self.assertEqual(list(dict.fromkeys(c.split("/")[0] for c in trials)), untested)
        for name in untested:
            variant = table["variants"][name]
            row = env.pop(f"M_{name}").strip('"').split()
            self.assertEqual(row, [name, variant["module_type"], variant["dtb"], variant["kernel"],
                                   *gate_cells.DEFAULT_CHIP_ID.split()])
            self.assertIn(name, variants)
            self.assertEqual([c for c in trials if c.split("/")[0] == name], [f"{name}/8/none", f"{name}/9/some/cut"])
        self.assertEqual(env, {})
        own_types = {table["variants"][m["variant"]]["module_type"] for m in table["models"].values()}
        self.assertEqual(sorted(families), sorted(own_types))
        # A misspelt CHIP_ID key would silently give that model the 3.3 V part.
        self.assertLessEqual(set(gate_cells.CHIP_ID), set(table["models"]))
        for family, own in families.items():
            slots = {c.split("/")[1] for c in own}
            self.assertEqual(slots, {"8", "9"}, family)
            self.assertTrue(any(c.split("/")[2] == "none" for c in own), family)
            self.assertTrue(any(c.split("/")[2] == "some" for c in own), family)
            self.assertEqual(len([c for c in own if c.endswith("/cut")]), 1, family)

    def test_a_board_marked_untested_gets_the_full_cells(self) -> None:
        """The mark alone decides: a board that gets it is gated and booted, one that loses it is not."""
        table = json.loads((ROOT / "os/models.json").read_text())
        for row in table["variants"].values():
            row.pop("untested", None)
        name = next(name for name in table["variants"] if name not in table["models"])
        self.assertIn('UNTESTED_CELLS=""', gate_cells.lines(table))
        table["variants"][name]["untested"] = True
        self.assertIn(f'UNTESTED_CELLS="{name}/8/none {name}/9/some/cut"', gate_cells.lines(table))

    def test_the_guest_names_no_model(self) -> None:
        """No model is spelled in the gate script: a model added to the table needs no edit there."""
        script = (ROOT / "os/tests/installer/nandsim-install-test.sh").read_text()
        for name in json.loads((ROOT / "os/models.json").read_text())["models"]:
            self.assertNotRegex(script, rf"\b{name}\)", name)
        self.assertNotIn("rhino binky spotty ginger", script)


class GuestSetup(unittest.TestCase):
    """The install gate's guest setup is pinned and hermetic.

    nandsim-install-test.sh needs Docker, QEMU and a built package, so it runs in every
    Build rather than here. These check its pins and its hermetic setup as text: a pinned
    image digest or archive date is a fact in the file, and no run on a checkout could show
    what a run on a differently configured runner would fetch.
    """

    script = (ROOT / "os/tests/installer/nandsim-install-test.sh").read_text()

    def test_guest_kernel_ships_nandsim_on_both_arches(self) -> None:
        """The guest runs Ubuntu, whose modules-extra has nandsim; Debian's arm64 kernel has none."""
        self.assertIn("RUNNER_IMAGE=ubuntu:24.04@sha256:", self.script)
        container = self.script[self.script.index("container.sh"):]
        self.assertIn('"linux-modules-extra-$KVER"', container)
        self.assertIn("aarch64|arm64) GUEST_ARCH=arm64", self.script)
        self.assertNotIn("--platform", self.script)

    def test_qemu_needs_no_network_rom_and_docker_output_is_removable(self) -> None:
        """QEMU runs without a network ROM and the Docker output belongs to the caller."""
        self.assertEqual(self.script.count("-nic none"), 2)
        self.assertIn('chown -R "$HOST_UID:$HOST_GID" /work', self.script)
        self.assertIn("npm ci --silent && SOUNDTAP_WEB_OUT_DIR=/out/web npm run build", self.script)
        # The work directory is in the checkout, where any docker daemon can mount it.
        self.assertIn('WORK=$(mktemp -d "${REPO}/output/nandsim.XXXXXX")', self.script)

    def test_a_hanging_archive_fits_the_job(self) -> None:
        """The guest's apt-get tries share one deadline that leaves the gate job 15 minutes for the rest."""
        setup = self.script[self.script.index("<<'SETUP'"):self.script.index("\nSETUP\n")]
        budget = int(re.search(r"^DEADLINE=\$\(\(\$\(date \+%s\) \+ (\d+) \* 60\)\)$", setup, re.MULTILINE).group(1))
        self.assertIn('timeout "$left" apt-get', setup)
        build = (ROOT / ".github/workflows/build.yml").read_text()
        gate = build.split("\n  install-gate:\n", 1)[1].split("\n\n", 1)[0]
        limit = int(re.search(r"timeout-minutes: (\d+)", gate).group(1))
        self.assertLessEqual(budget + 15, limit)
        # The boot test's job runs the same setup when the cache has no image for it.
        boot = build.split("\n  boot-test:\n", 1)[1]
        self.assertLessEqual(budget + 15, int(re.search(r"timeout-minutes: (\d+)", boot).group(1)))
        # The base image's own sources (the live archive), not the slow dated snapshot.
        self.assertNotIn("snapshot.ubuntu.com/ubuntu/", setup)
        self.assertNotIn("sources", setup)
        # The same kernel as linux-image-generic, without the firmware the guest never loads.
        self.assertIn("linux-image-virtual busybox-static", setup)
        self.assertNotIn("recommends linux-image-generic", self.script)
        # The newest kernel when more than one is installed, in the setup and in the guest.
        self.assertEqual(self.script.count("KVER=$(ls /lib/modules | sort -V | tail -1)"), 2)
        self.assertNotIn("/lib/modules | head", self.script)

    def test_guest_packages_are_fetched_once_per_setup(self) -> None:
        """Guest packages are fetched once into a cached image, never inside the container script."""
        self.assertIn('GUEST_IMAGE=soundtap-nandsim-guest:${GUEST_ARCH}-$({ echo "${RUNNER_IMAGE}"; cat "${WORK}/setup.sh"; } | sha256sum',
                      self.script)
        self.assertIn('if ! docker image inspect "${GUEST_IMAGE}" >/dev/null 2>&1; then', self.script)
        self.assertIn('"${GUEST_IMAGE}" sh /work/container.sh', self.script)
        container = self.script[self.script.index('cat >"${WORK}/container.sh"'):
                                self.script.index("\nCONTAINER\n")]
        self.assertNotIn("apt-get", container)


if __name__ == "__main__":
    unittest.main()
