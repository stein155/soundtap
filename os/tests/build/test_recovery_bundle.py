# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""tools/release/recovery_bundle.py: the release's rescue assets, made from real sealed bundle folders and refused when wrong."""

import hashlib
import io
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "tools/release"))
import recovery_bundle as rb  # noqa: E402

VERSION = "1.0.0"
UBOOT = b"fixture U-Boot release archive; not U-Boot"
GIT_ENV = {**os.environ, "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
           "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
           "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1"}


def elf(machine: int) -> bytes:
    """Return a 64-bit little-endian ELF header for machine, and nothing else."""
    return b"\x7fELF\x02\x01" + bytes(12) + machine.to_bytes(2, "little") + bytes(44)


class RecoveryBundleTest(unittest.TestCase):
    """assemble and check on a throwaway repository and bundle folders sealed by the real tool."""

    def setUp(self) -> None:
        """Make a repository with the paths the sources tar takes, and the release's legal-info tar."""
        self.base = Path(self.enterContext(tempfile.TemporaryDirectory()))
        repo = self.repo = self.base / "repo"
        shutil.copytree(ROOT / "recovery", repo / "recovery",
                        ignore=shutil.ignore_patterns("__pycache__", "tests", "bundle", "rom-usb-loader"))
        (repo / "os/bootloader").mkdir(parents=True)
        (repo / "os/support").mkdir(parents=True)
        for name in ("dts", "ram", "nand"):
            shutil.copy(ROOT / f"os/support/check_uboot_{name}.py", repo / "os/support")
        (repo / "os/bootloader/build-uboot.sh").write_text(
            f"VERSION=2026.07\nSHA256={hashlib.sha256(UBOOT).hexdigest()}\n")
        shutil.copytree(ROOT / "LICENSES", repo / "LICENSES")
        for name in ("LICENSE", "NOTICE.md"):
            shutil.copy(ROOT / name, repo / name)
        for args in (["init", "-q"], ["add", "-A"], ["commit", "-q", "-m", "fixture"]):
            subprocess.run(["git", *args], cwd=repo, env=GIT_ENV, check=True)
        self.commit = subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo, env=GIT_ENV, check=True,
                                     capture_output=True, text=True).stdout.strip()
        self.legal = self.base / f"SoundTap-{VERSION}-sources.tar"
        # Two packages that download the same U-Boot archive: legal-info hard-links it, tar keeps a link.
        with tarfile.open(self.legal, "w") as tar:
            info = tarfile.TarInfo("legal-info/host-sources/uboot-tools-2026.07/u-boot-2026.07.tar.bz2")
            info.size = len(UBOOT)
            tar.addfile(info, io.BytesIO(UBOOT))
            link = tarfile.TarInfo("legal-info/host-sources/soundtap-bootloaders-1/u-boot-2026.07.tar.bz2")
            link.type, link.linkname = tarfile.LNKTYPE, info.name
            tar.addfile(link)
        self.built = self.base / "built"
        self.built.mkdir()
        self.out = self.base / "out"
        self.out.mkdir()
        for arch in rb.ARCHES:
            self.folder(arch)

    def folder(self, arch: str, *, commit: str = "", glibc: str = "2.34", machine: int = 0,
               change: str = "") -> None:
        """Write the workflow's tar and per-file sums of a sealed folder for arch into built.

        change: "image" alters an image after the seal, "version" names another tool version in
        bundle.json, "mode" leaves the loader not executable.
        """
        commit = commit or self.commit
        tmp = Path(tempfile.mkdtemp(dir=self.base))
        out = tmp / rb.FOLDER
        out.mkdir()
        tool = ROOT / "recovery"
        sessions = subprocess.run([sys.executable, str(tool / "soundtap-recovery"), "bundle-spec"],
                                  check=True, capture_output=True, text=True).stdout
        for name in [line.split("\t")[0] for line in sessions.splitlines() if line] + ["restore"]:
            (out / name).mkdir()
            for part in ("u-boot.img", "MLO"):
                (out / name / part).write_bytes(f"{name}/{part}".encode())
        subprocess.run([sys.executable, str(tool / "soundtap-recovery"), "bundle-seal", str(out)], check=True)
        if change == "image":
            (out / "restore/MLO").write_bytes(b"altered")
        if change == "version":
            meta = json.loads((out / "bundle.json").read_text())
            (out / "bundle.json").write_text(json.dumps({**meta, "version": "0.0.0"}))
        shutil.copytree(tool / "soundtap_recovery", out / "soundtap_recovery",
                        ignore=shutil.ignore_patterns("__pycache__"))
        shutil.copy(tool / "soundtap-recovery", out)
        shutil.copy(tool / "loader/70-soundtap-rom-usb.rules", out)
        (out / "scripts").mkdir()
        shutil.copy(tool / "scripts/rom-usb-restore.py", out / "scripts")
        (out / "rom-usb-loader").write_bytes(elf(machine or rb.ARCHES[arch]))
        (out / "rom-usb-loader").chmod(0o644 if change == "mode" else 0o755)
        (out / "LICENSES").mkdir()
        for name in rb.LICENCES:
            shutil.copy(ROOT / f"LICENSES/{name}.txt", out / "LICENSES")
        (out / "NOTICE").write_text("fixture notice\n")
        (out / "SOURCE").write_text(f"commit {commit}\nref main\narch {arch}\nrun r\n"
                                    f"libusb 2:1.0.27-1\nopenssl 3.0.13-0ubuntu3.6\nglibc {glibc}\n")
        stem = f"{rb.FOLDER}-{self.commit}-{arch}"
        files = sorted(p for p in out.rglob("*") if p.is_file())
        (self.built / f"{stem}.SHA256SUMS").write_text("".join(
            f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.relative_to(tmp)}\n" for p in files))
        with tarfile.open(self.built / f"{stem}.tar", "w") as tar:
            tar.add(out, rb.FOLDER)

    def assemble(self) -> subprocess.CompletedProcess[str]:
        """Run assemble in the repository, as draft.sh does."""
        return subprocess.run([sys.executable, str(ROOT / "tools/release/recovery_bundle.py"), "assemble",
                               "--version", VERSION, "--commit", self.commit, "--built", str(self.built),
                               "--sources", str(self.legal), "--out", str(self.out)],
                              cwd=self.repo, capture_output=True, text=True, check=False)

    def test_the_five_assets_are_made_and_pass_the_check(self) -> None:
        """Both architectures, the sources with the pinned U-Boot archive, the SBOM and the sums over the four."""
        done = self.assemble()
        self.assertEqual(done.returncode, 0, done.stderr)
        names = rb.names(VERSION)
        self.assertEqual(sorted(p.name for p in self.out.iterdir()), sorted(names.values()))
        sums = subprocess.run(["sha256sum", "-c", "--strict", names["sums"]], cwd=self.out,
                              capture_output=True, text=True, check=False)
        self.assertEqual(sums.returncode, 0, sums.stdout + sums.stderr)
        self.assertEqual(len(sums.stdout.splitlines()), 4)
        with tarfile.open(self.out / names["sources"]) as tar:
            listed = tar.getnames()
        prefix = f"SoundTap-{VERSION}-recovery-sources/"
        # What build-uboot.sh reads, so the U-Boot images can be built from it.
        for rel in ("u-boot-2026.07.tar.bz2", "recovery/loader/rom-usb-loader.c", "os/bootloader/build-uboot.sh",
                    "os/support/check_uboot_dts.py", "os/support/check_uboot_ram.py", "os/support/check_uboot_nand.py",
                    "LICENSES/GPL-2.0-or-later.txt"):
            self.assertIn(prefix + rel, listed)
        with tarfile.open(self.out / names["x64"]) as tar:
            self.assertIn(f"{rb.FOLDER}/70-soundtap-rom-usb.rules", tar.getnames())
        sbom = json.loads((self.out / names["sbom"]).read_text())
        parts = {c["name"]: c for c in sbom["components"]}
        self.assertEqual(parts["u-boot"]["version"], "2026.07")
        self.assertEqual(parts["libusb-1.0"]["scope"], "excluded")
        rb.check(VERSION, self.commit, self.out)

    def test_a_missing_or_altered_asset_is_refused(self) -> None:
        """No sums, a missing tar, other bytes or another release's sums: the check refuses."""
        self.assertEqual(self.assemble().returncode, 0)
        names = rb.names(VERSION)
        with self.assertRaisesRegex(rb.AssetError, "lacks its rescue bundle"):
            rb.check(VERSION, self.commit, self.base)
        shutil.copy(self.out / names["sums"], self.out / rb.names("1.0.1")["sums"])
        with self.assertRaisesRegex(rb.AssetError, "lists"):
            rb.check("1.0.1", self.commit, self.out)
        with self.assertRaisesRegex(rb.AssetError, "was built from"):
            rb.check(VERSION, "0" * 40, self.out)
        data = (self.out / names["x64"]).read_bytes()
        (self.out / names["x64"]).write_bytes(data + bytes(512))
        with self.assertRaisesRegex(rb.AssetError, "does not match"):
            rb.check(VERSION, self.commit, self.out)
        (self.out / names["x64"]).unlink()
        with self.assertRaisesRegex(rb.AssetError, "is missing"):
            rb.check(VERSION, self.commit, self.out)

    def test_a_bundle_the_release_must_not_carry_is_refused(self) -> None:
        """Another commit, too new a glibc, the wrong loader, a lost executable bit, altered images or a bundle the tool refuses."""
        for kwargs, error in (({"commit": "0" * 40}, "was built from"),
                              ({"glibc": "2.39"}, "needs glibc 2.39"),
                              ({"machine": 40}, "no 64-bit Linux program for arm64"),
                              ({"change": "mode"}, "rom-usb-loader is not executable"),
                              ({"change": "image"}, "restore/MLO does not match the bundle's SHA256SUMS"),
                              ({"change": "version"}, "the tool refuses its own bundle")):
            with self.subTest(**kwargs):
                self.folder("arm64", **kwargs)
                done = self.assemble()
                self.assertNotEqual(done.returncode, 0)
                self.assertIn(error, done.stderr)
                self.assertEqual(list(self.out.iterdir()), [])
        self.folder("arm64")
        (self.built / f"{rb.FOLDER}-{self.commit}-x64.tar").unlink()
        done = self.assemble()
        self.assertIn(f"no rescue bundle of {self.commit} for x64", done.stderr)

    def replace_in_tar(self, arch: str, rel: str, body: bytes) -> None:
        """Put body at rel in the assembled tar of arch and make the release's sums match again."""
        names = rb.names(VERSION)
        path = self.out / names[arch]
        out = io.BytesIO()
        with tarfile.open(path) as old, tarfile.open(fileobj=out, mode="w") as new:
            for member in old.getmembers():
                data = old.extractfile(member).read() if member.isfile() else None
                if member.name == f"{rb.FOLDER}/{rel}":
                    data, member.size = body, len(body)
                new.addfile(member, io.BytesIO(data) if data is not None else None)
        path.write_bytes(out.getvalue())
        sums = self.out / names["sums"]
        sums.write_text("".join(f"{hashlib.sha256((self.out / n).read_bytes()).hexdigest()}  {n}\n"
                                for n in sorted(rb.read_sums(sums.read_text()))))

    def test_sources_that_cannot_build_the_u_boots_are_refused(self) -> None:
        """A sources tar without one of the U-Boot checks build-uboot.sh runs is no complete source."""
        self.assertEqual(self.assemble().returncode, 0)
        names = rb.names(VERSION)
        out = io.BytesIO()
        with tarfile.open(self.out / names["sources"]) as old, tarfile.open(fileobj=out, mode="w") as new:
            for member in old.getmembers():
                if not member.name.endswith("os/support/check_uboot_ram.py"):
                    new.addfile(member, old.extractfile(member) if member.isfile() else None)
        with self.assertRaisesRegex(rb.AssetError, "lacks os/support/check_uboot_ram.py"):
            rb.check_sources(out.getvalue(), VERSION, names["sources"])

    def test_check_runs_none_of_the_bundles_code(self) -> None:
        """sign.yml checks next to the release key: a bundled tool that would run code is only read."""
        self.assertEqual(self.assemble().returncode, 0)
        marker = self.base / "ran"
        self.replace_in_tar("x64", "soundtap_recovery/__init__.py",
                            f"open({str(marker)!r}, 'w').close()\n__version__ = 'x'\n".encode())
        rb.check(VERSION, self.commit, self.out)
        self.assertFalse(marker.exists())
        self.replace_in_tar("arm64", "restore/MLO", b"another MLO")
        with self.assertRaisesRegex(rb.AssetError, "restore/MLO does not match the bundle's SHA256SUMS"):
            rb.check(VERSION, self.commit, self.out)
        self.assertFalse(marker.exists())

    def test_the_folder_must_match_its_workflow_sums(self) -> None:
        """A tar that is not what the workflow summed is refused before anything is written."""
        sums = self.built / f"{rb.FOLDER}-{self.commit}-x64.SHA256SUMS"
        sums.write_text(sums.read_text().replace("  soundtap-recovery/NOTICE\n", "  soundtap-recovery/NOTICE2\n"))
        done = self.assemble()
        self.assertIn("does not match", done.stderr)
        self.assertEqual(list(self.out.iterdir()), [])


if __name__ == "__main__":
    unittest.main()
