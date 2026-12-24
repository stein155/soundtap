# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The codec loader takes every model's whole script and refuses a truncated one.

The loader refuses a script with too few register writes, since a truncated copy would leave the
codec half set up. One limit of 9000 served every model until the SA-5: its script has 7740
writes (burns_sm2_normal.cfg in 27.0.6), so the loader refused it and the speaker stayed silent.
The test runs the loader's own main() with its device calls answered here and scripts of the
real lengths.
"""
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
LOADER = ROOT / "os/drivers/aic3256-loader.c"

# The register writes of each model's <variant>_<module>_normal.cfg in stock 27.0.6.
WRITES = {"rhino": 9976, "spotty": 10534, "spotty3": 10534, "mojo": 11104, "mojo3": 11104, "taigan": 10850, "burns": 7740}
SCRIPT = {"rhino": "rhino_sm2", "spotty": "spotty_scm", "spotty3": "spotty_sm2", "mojo": "mojo_scm",
          "mojo3": "mojo_sm2", "taigan": "taigan_scm", "burns": "burns_sm2"}

# The devices and /proc/cmdline are the test's: every SPI transfer and GPIO write succeeds.
HARNESS = """\
#include <stdarg.h>
#include <fcntl.h>
#include <stdio.h>
#include <string.h>
#include <sys/ioctl.h>
#include <unistd.h>
static const char *root(const char *path)
{
	static char full[4096];
	if (strncmp(path, "/dev/", 5) == 0)
		return "/dev/null";
	snprintf(full, sizeof(full), "%s%s", TEST_ROOT, path);
	return full;
}
static int test_open(const char *path, int flags) { return open(root(path), flags); }
static FILE *test_fopen(const char *path, const char *mode) { return fopen(root(path), mode); }
static int test_ioctl(int fd, unsigned long request, ...) { (void)fd; (void)request; return 0; }
static int test_usleep(unsigned int us) { (void)us; return 0; }
static ssize_t test_readlink(const char *path, char *link, size_t size) { return readlink(root(path), link, size); }
static int test_access(const char *path, int mode) { return access(root(path), mode); }
#define open test_open
#define readlink test_readlink
#define access test_access
#define fopen test_fopen
#define ioctl test_ioctl
#define usleep test_usleep
"""


@unittest.skipUnless(sys.platform == "linux" and shutil.which("cc"), "needs Linux's SPI headers and a C compiler")
class CodecLoaderMinWrites(unittest.TestCase):
    """aic3256-loader --blind over a script of a given length."""

    def setUp(self) -> None:
        """Compile the loader against the test's devices."""
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.root = Path(self.dir.name)
        for path in ("proc", "mnt/nv/soundtap/codec", "sys/class/gpio"):
            (self.root / path).mkdir(parents=True)
        gpio = self.root / "sys/class/gpio"
        for number, address in enumerate(("481ac000", "481ae000")):
            (gpio / f"gpiochip{number * 32}").symlink_to(f"../../devices/{address}.gpio")
        for line in range(64):
            (gpio / f"gpio{line}").mkdir()
            (gpio / f"gpio{line}/direction").touch()
        source = self.root / "loader.c"
        source.write_text(HARNESS + f'#include "{LOADER}"\n')
        self.binary = self.root / "loader"
        subprocess.run(["cc", "-D_GNU_SOURCE", f'-DTEST_ROOT="{self.root}"', "-o", self.binary, source], check=True)

    def load(self, variant: str, writes: int) -> str:
        """Run the loader for variant over a script of that many writes; its stdout."""
        (self.root / "proc/cmdline").write_text(f"console=ttyO0 variant={variant} quiet\n")
        script = self.root / f"mnt/nv/soundtap/codec/{SCRIPT[variant]}_normal.cfg"
        script.write_text("w 30 08 00\n" * writes)
        result = subprocess.run([self.binary, "--blind"], check=False, capture_output=True, text=True)
        return result.stdout + result.stderr

    def test_every_models_whole_script_loads(self) -> None:
        """Each script at its real length passes the length check."""
        for variant, writes in WRITES.items():
            with self.subTest(variant=variant):
                self.assertIn(f"AIC3256_CONFIG_WRITES={writes}\n", self.load(variant, writes))

    def test_the_amplifiers_standby_line_is_the_st10s_only(self) -> None:
        """Only on the ST10 the loader raises gpio2_11; init and soundtapd switch it on the Series III and the SA-5."""
        line = self.root / "sys/class/gpio/gpio11/direction"
        for variant in ("rhino", "spotty3", "mojo3", "burns"):
            with self.subTest(variant=variant):
                line.write_text("low")
                self.load(variant, WRITES[variant])
                self.assertEqual(line.read_text(), "high" if variant == "rhino" else "low")

    def test_a_truncated_script_is_refused(self) -> None:
        """Four fifths of a script is refused on every model."""
        for variant, writes in WRITES.items():
            with self.subTest(variant=variant):
                self.assertNotIn("AIC3256_CONFIG_WRITES", self.load(variant, writes * 4 // 5))


if __name__ == "__main__":
    unittest.main()
