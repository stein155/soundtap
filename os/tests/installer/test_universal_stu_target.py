# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""`make stu` asks for all three models: a missing ST20 kernel stops it.

Beside the universal package it builds the preview package (ADR 0133) from the same inputs.
"""
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SCRIPT = ROOT / "os/installer/build-universal-stu.sh"


class UniversalTarget(unittest.TestCase):
    """build-universal-stu.sh and `make stu` build the three-model package and its preview."""

    def test_tri_target_refuses_a_missing_st20_kernel(self) -> None:
        """The tri-model target stops when the ST20 kernel is missing."""
        env = dict(os.environ, SOUNDTAP_SPOTTY_KERNEL="/nonexistent/uImage-st20")
        done = subprocess.run(["sh", str(SCRIPT)], env=env, capture_output=True, text=True,
                              check=False)
        self.assertEqual(done.returncode, 2, done.stderr)
        self.assertIn("missing soundtap-tri input: /nonexistent/uImage-st20", done.stderr)

    def test_the_boot_image_inputs_still_take_their_old_names(self) -> None:
        """SOUNDTAP_BINKY_MLO, the name before alpha.13, still names the SPL when the new one is unset."""
        with tempfile.TemporaryDirectory() as tmp:
            env = {k: v for k, v in os.environ.items() if not k.startswith("SOUNDTAP_")}
            for name in ("RHINO_KERNEL", "RHINO_ROOTFS", "BINKY_UBOOT", "SPOTTY_KERNEL"):
                (Path(tmp) / name).write_text(name)
                env[f"SOUNDTAP_{name}"] = str(Path(tmp) / name)
            env["SOUNDTAP_BINKY_MLO"] = "/nonexistent/old-mlo"
            done = subprocess.run(["sh", str(SCRIPT)], env=env, capture_output=True, text=True,
                                  check=False)
        self.assertEqual(done.returncode, 2, done.stderr)
        self.assertIn("/nonexistent/old-mlo", done.stderr)

    def test_make_stu_asks_for_tri(self) -> None:
        """`make stu` runs the builder for all three models, with each model's boot payloads."""
        with tempfile.TemporaryDirectory() as tmp:
            seen = Path(tmp) / "seen"
            stub = Path(tmp) / "sh"
            stub.write_text(f'#!/bin/sh\n{{ echo "$*"; env; }} >"{seen}"\n')
            stub.chmod(0o755)
            env = dict(os.environ, PATH=f"{tmp}:{os.environ['PATH']}")
            subprocess.run(["make", "-s", "stu", "OUTPUT=/out"], cwd=ROOT, env=env,
                           check=True, capture_output=True)
            lines = seen.read_text().splitlines()
        self.assertEqual(lines[0], str(SCRIPT))
        for name, path in (("RHINO_KERNEL", "uImage-st10"), ("SPOTTY_KERNEL", "uImage-st20"),
                           ("BOOT_MLO", "spl/MLO"),
                           ("BOOT_UBOOT", "uboot/u-boot.img")):
            self.assertIn(f"SOUNDTAP_{name}=/out/images/{path}", lines)

    def test_the_preview_package_is_the_same_build_with_the_preview_installer(self) -> None:
        """The preview installer goes into <name>-preview.stu only, and both packages are checked.

        The script itself, with the toolchain and Python stubbed: the preview installer
        (SOUNDTAP_PREVIEW=1) goes into <name>-preview.stu only, both packages are checked, the pair
        is compared, and each gets its own .sha256.
        """
        with tempfile.TemporaryDirectory() as tmp_name:
            tmp = Path(tmp_name)
            log = tmp / "log"
            bin_ = tmp / "bin"
            bin_.mkdir()
            # build.sh run through sh: write the installer it would name, as build.sh names it.
            (bin_ / "sh").write_text(f"""#!/bin/sh
case "$1" in
*/module/build.sh)
	name=soundtap-installer-full
	[ "${{SOUNDTAP_PREVIEW:-0}}" = 1 ] && name=$name-preview
	echo "build.sh $name" >>"{log}"
	mkdir -p "$2" && echo "$name" >"$2/$name" ;;
*) exec /bin/sh "$@" ;;
esac
""")
            # Every python3 call is logged; build-stu.py writes its installer's name to --out.
            (bin_ / "python3").write_text(f"""#!/bin/sh
echo "python3 $*" >>"{log}"
case "$*" in *build-stu.py*)
	while [ $# -gt 0 ]; do
		case "$1" in --installer) installer=$2 ;; --out) out=$2 ;; esac
		shift
	done
	cat "$installer" >"$out" ;;
esac
""")
            for stub in bin_.iterdir():
                stub.chmod(0o755)
            inputs = {}
            for name in ("RHINO_KERNEL", "RHINO_ROOTFS", "SPOTTY_KERNEL",
                         "BOOT_MLO", "BOOT_UBOOT"):
                inputs[f"SOUNDTAP_{name}"] = str(tmp / name)
                (tmp / name).write_text(name)
            out = tmp / "dist/Update-soundtap-buildroot.stu"
            env = dict(os.environ, PATH=f"{bin_}:{os.environ['PATH']}", SOUNDTAP_STU_OUT=str(out),
                       GITHUB_ACTIONS="true", GITHUB_STEP_SUMMARY=str(tmp / "summary"), **inputs)
            done = subprocess.run(["/bin/sh", str(SCRIPT)], env=env, capture_output=True,
                                  text=True, check=False)
            self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
            summary = (tmp / "summary").read_text().strip()
            self.assertIn(summary, done.stdout)
            table = json.loads((ROOT / "os/models.json").read_text())
            for variant, label in {"rhino": "ST10", "spotty": "ST20 Gen 1\N{EN DASH}2", "mojo": "ST30 Gen 1\N{EN DASH}2",
                                   "spotty3": "ST20 Gen 3", "mojo3": "ST30 Gen 3",
                                   "binky": "WLA (Wireless Link, binky)", "ginger": "ST300"}.items():
                board = table["variants"][variant]
                suffix = table["models"][board["model"]]["module_suffix"]
                row, = (line for line in summary.splitlines() if f"soundtap-kernel.{suffix}" in line)
                self.assertIn(board["module_type"].upper(), row)
                self.assertIn(label if variant == "binky" else f"{label} ({variant})", row)
            self.assertIn("identical in `soundtap-spl.binky` and `soundtap-spl.spotty`", summary)
            self.assertIn("`soundtap-uboot.binky` for both SM2 and SCM", summary)
            self.assertIn("ST20 Gen 3 and all ST30 generations remain untested on hardware", summary)
            preview = tmp / "dist/Update-soundtap-buildroot-preview.stu"
            self.assertEqual(out.read_text(), "soundtap-installer-full\n")
            self.assertEqual(preview.read_text(), "soundtap-installer-full-preview\n")
            calls = log.read_text().splitlines()
            for package in (out, preview):
                self.assertIn(f"python3 {ROOT}/os/support/stu_check.py accept {package} soundtap-tri", calls)
                digest = (tmp / "dist" / (package.name + ".sha256")).read_text().split()
                self.assertEqual(digest[1], package.name)
            self.assertIn(f"python3 {ROOT}/os/support/stu_check.py same-payloads {out} {preview} soundtap-tri",
                          calls)
            self.assertIn(f"python3 -B {ROOT}/os/support/installer_dryrun.py --bootloaders --preview "
                          f"--variant binky {preview}", calls)
            # ADR 0146: the main package is run on every untested board too.
            variants = table["variants"]
            untested = [name for name, v in variants.items() if v.get("untested")]
            self.assertEqual(len(untested), 3)
            for name in ("binky", "spotty", *untested):
                self.assertIn(f"python3 -B {ROOT}/os/support/installer_dryrun.py --bootloaders "
                              f"--variant {name} {out}", calls)


if __name__ == "__main__":
    unittest.main()
