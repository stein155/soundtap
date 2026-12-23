# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Test install FILE.stu and rescue BACKUP against the fake board, and the pieces they are made of.

install takes a SoundTap package or Bose's own update, checks every CRC of the container (and a
.sig next to it), takes the SPL, U-Boot, kernel and root filesystem for the model the board
reports, and plans them around the board's bad blocks. rescue writes a whole backup back,
boot chain included, never the manufacturing data. The copies of facts kept elsewhere in the
repository (the release keys, the kernel suffixes, Bose's environment) are held to their source.
"""

import base64
import contextlib
import hashlib
import io
import json
import re
import struct
import sys
import zlib
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "recovery"))

from release_images import make_kernel, make_mlo, make_stu, make_ubi, make_uboot  # noqa: E402
from soundtap_recovery import bundle, cli, commands, sig, stu, write  # noqa: E402
from soundtap_recovery._restore import R  # noqa: E402
from test_soundtap_recovery import FAKE_LOADER, MINI, ROM, Fixture  # noqa: E402

BOSE_HEAD = ("SoftwareUpdateInstaller", "ARMUpdate", "UbootUpdate", "SCMReset_Update")
SEED = bytes(range(32))


def public_of(seed: bytes) -> tuple[int, bytes, bytes]:
    """Return the ed25519 secret scalar, its prefix and the public key of a seed (RFC 8032 5.1.5)."""
    h = hashlib.sha512(seed).digest()
    a = (int.from_bytes(h[:32], "little") & ((1 << 254) - 8)) | (1 << 254)
    return a, h[32:], encode(sig._mul(a, sig.BASE))  # noqa: SLF001


def encode(point: tuple) -> bytes:
    """Return the 32-byte encoding of a point."""
    zi = pow(point[2], -1, sig.P)
    x, y = point[0] * zi % sig.P, point[1] * zi % sig.P
    return (y | (x & 1) << 255).to_bytes(32, "little")


def sign(seed: bytes, message: bytes) -> bytes:
    """Return the ed25519 signature of message (RFC 8032 5.1.6); only the tests sign."""
    a, prefix, public = public_of(seed)
    r = int.from_bytes(hashlib.sha512(prefix + message).digest(), "little") % sig.L
    big_r = encode(sig._mul(r, sig.BASE))  # noqa: SLF001
    k = int.from_bytes(hashlib.sha512(big_r + public + message).digest(), "little") % sig.L
    return big_r + ((r + k * a) % sig.L).to_bytes(32, "little")


def statement(data: bytes, seed: bytes = SEED, kind: str = "core") -> str:
    """Return a .sig line over data, signed with seed."""
    line = f"soundtap-package v1 kind={kind} profile=alpha version=0.1.0 sha256={hashlib.sha256(data).hexdigest()}"
    return f"{line} sig={base64.b64encode(sign(seed, line.encode())).decode()}\n"


def soundtap_stu(kernels: tuple[str, ...] = ("binky", "rhino", "spotty"), rootfs_blocks: int = 2) -> bytes:
    """Return a SoundTap package as build-stu.py lays it out."""
    mods = [("soundtap-installer", b"#!/bin/sh\n" * 8, "")]
    mods += [(f"soundtap-kernel.{k}", make_kernel(f"SoundTap {k}".encode()), "") for k in kernels]
    mods += [("soundtap-rootfs", make_ubi(rootfs_blocks), "0.1.0"), ("soundtap-spl.binky", make_mlo(1) + b"\xff" * 0x14, ""),
             ("soundtap-uboot.binky", make_uboot(), ""), ("soundtap-spl.spotty", make_mlo(2), "")]
    return make_stu(mods)


def bose_stu(tag: str = "27.0.6.46330.5043500@sm2/binky+rhino", kernel: bytes | None = None) -> bytes:
    """Return Bose's update for the ST10 and the Wireless Link, in their module chain."""
    mods = [(name, b"\x7fELF" + bytes(60), "") for name in BOSE_HEAD]
    mods += [("linuxPatched", kernel or make_kernel(b"Linux-3.14.43", linub=True), ""), ("ubi.img", make_ubi(3, 7), tag),
             ("MLO", make_mlo(3), ""), ("u-boot.img", make_uboot(0x41234), "")]
    return make_stu(mods)


def taken(path: Path, model: str, board: str, module: str) -> stu.Images:
    """Return what install takes from the .stu at path for a board."""
    return stu.images(stu.read(path), path.name, model, board, module)


class Container(Fixture):
    """The .stu checks: every CRC, the kind, the model."""

    def test_both_kinds_are_read_for_the_model(self) -> None:
        """A SoundTap package gives the model's kernel; Bose's gives its own four images, the kernel cut to its uImage."""
        path = self.dir / "a.stu"
        path.write_bytes(soundtap_stu())
        for model, board, module, suffix in (("wla", "binky", "sm2", "binky"), ("st10", "rhino", "sm2", "rhino"),
                                             ("st20", "spotty", "scm", "spotty"), ("st300", "ginger", "sm2", "binky")):
            got = taken(path, model, board, module)
            self.assertEqual((got.kind, got.names["kernel"]), ("soundtap", f"soundtap-kernel.{suffix}"))
            self.assertEqual(got.mlo, make_mlo(2 if model == "st20" else 1))
            self.assertEqual(got.rootfs, make_ubi(2))
        path.write_bytes(bose_stu())
        got = taken(path, "wla", "binky", "sm2")
        self.assertEqual((got.kind, got.rootfs, got.uboot, got.mlo[:len(make_mlo(3))]), ("bose", make_ubi(3, 7), make_uboot(0x41234), make_mlo(3)))
        self.assertTrue(got.kernel.endswith(make_kernel(b"Linux-3.14.43")[64:]))

    def test_every_crc_and_the_end_of_the_chain_are_checked(self) -> None:
        """One flipped byte anywhere, or a cut file, refuses the package."""
        good = bose_stu()
        stu.modules(good)
        chain = stu.modules(good)
        for at, text in ((0x09, "own header"), (chain[4].header + 0x20, "header CRC"), (chain[5].image + 0x30000, "image CRC"),
                         (chain[7].image + 0x100, "image CRC")):
            bad = bytearray(good)
            bad[at] ^= 1
            with self.subTest(at=at), self.assertRaises(bundle.RecoveryError) as caught:
                stu.modules(bytes(bad))
            self.assertIn(text, str(caught.exception))
        with self.assertRaises(bundle.RecoveryError):
            stu.modules(b"\0" * 0x200)
        cut = bytearray(good[:-0x100])
        struct.pack_into(">I", cut, 0x08, len(cut))
        struct.pack_into(">I", cut, 0x10, zlib.crc32(bytes(cut[:0x10])) & 0xFFFFFFFF)
        with self.assertRaises(bundle.RecoveryError):
            stu.modules(bytes(cut))

    def test_bose_firmware_for_another_model_or_with_a_foreign_kernel_is_refused(self) -> None:
        """The ubi.img tag names the boards it is for; an ST20, an ST300 or a Wireless Link given the ST10's own package is refused."""
        path = self.dir / "b.stu"
        path.write_bytes(bose_stu())
        for model, board, module in (("st20", "spotty", "scm"), ("st300", "ginger", "sm2")):
            with self.subTest(model=model), self.assertRaises(bundle.RecoveryError) as caught:
                taken(path, model, board, module)
            self.assertIn("another speaker", str(caught.exception))
        path.write_bytes(bose_stu("27.0.6.1.2@sm2/rhino"))
        taken(path, "st10", "rhino", "sm2")
        with self.assertRaises(bundle.RecoveryError):
            taken(path, "wla", "binky", "sm2")
        path.write_bytes(bose_stu(kernel=make_kernel(b"SoundTap binky")))
        with self.assertRaises(bundle.RecoveryError) as caught:
            taken(path, "wla", "binky", "sm2")
        self.assertIn("SoundTap kernel", str(caught.exception))
        path.write_bytes(make_stu([("something", b"x" * 64, ""), ("else", b"y" * 64, "")]))
        with self.assertRaises(bundle.RecoveryError) as caught:
            taken(path, "wla", "binky", "sm2")
        self.assertIn("neither", str(caught.exception))

    def test_a_kernel_or_rootfs_that_does_not_check_out_is_refused(self) -> None:
        """A uImage with a wrong data CRC, and a rootfs that is not whole UBI blocks, are not taken."""
        kernel = bytearray(make_kernel(b"Linux-3.14.43", linub=True))
        kernel[100] ^= 1
        path = self.dir / "b.stu"
        path.write_bytes(bose_stu(kernel=bytes(kernel)))
        with self.assertRaises(bundle.RecoveryError) as caught:
            taken(path, "wla", "binky", "sm2")
        self.assertIn("CRC is wrong", str(caught.exception))
        mods = [("soundtap-installer", b"x" * 64, ""), ("soundtap-kernel.binky", make_kernel(b"SoundTap"), ""),
                ("soundtap-rootfs", b"UBI#" + bytes(1000), ""), ("soundtap-spl.binky", make_mlo(1), ""), ("soundtap-uboot.binky", make_uboot(), "")]
        path.write_bytes(make_stu(mods))
        with self.assertRaises(bundle.RecoveryError) as caught:
            taken(path, "wla", "binky", "sm2")
        self.assertIn("whole 128 KiB blocks", str(caught.exception))


class Signature(Fixture):
    """The .sig check: RFC 8032 itself, and the release statement soundtapd checks."""

    def test_rfc_8032_vectors(self) -> None:
        """Test 1 and test 2 of RFC 8032 section 7.1 verify, and fail with one bit changed."""
        for pub, msg, signature in (
            ("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a", "",
             "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b"),
            ("3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c", "72",
             "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00"),
        ):
            pub_b, msg_b, sig_b = bytes.fromhex(pub), bytes.fromhex(msg), bytes.fromhex(signature)
            self.assertTrue(sig.ed25519_ok(pub_b, msg_b, sig_b))
            self.assertFalse(sig.ed25519_ok(pub_b, msg_b + b"x", sig_b))
            self.assertFalse(sig.ed25519_ok(pub_b, msg_b, sig_b[:5] + bytes([sig_b[5] ^ 1]) + sig_b[6:]))
        self.assertEqual(public_of(bytes.fromhex("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60"))[2].hex(),
                         "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")

    def test_a_statement_verifies_only_for_its_file_kind_and_key(self) -> None:
        """The digest, the kind and the key must all hold."""
        key = (base64.b64encode(public_of(SEED)[2]).decode(),)
        data = b"package"
        self.assertEqual(sig.check(statement(data), hashlib.sha256(data).hexdigest(), key)["version"], "0.1.0")
        for text, digest, why in ((statement(b"other"), hashlib.sha256(data).hexdigest(), "names another file"),
                                  (statement(data, kind="app"), hashlib.sha256(data).hexdigest(), "kind app"),
                                  (statement(data, seed=bytes(32)), hashlib.sha256(data).hexdigest(), "does not verify"),
                                  ("soundtap-package v0 nonsense", "", "not a SoundTap package statement")):
            with self.subTest(why=why), self.assertRaises(ValueError) as caught:
                sig.check(text, digest, key)
            self.assertIn(why, str(caught.exception))

    def test_the_statement_sign_sh_wrote_verifies(self) -> None:
        """The openssl statement soundtapd's tests verify (app/internal/release/testdata) verifies here too, and not for another file."""
        fixture = json.loads((ROOT / "app/internal/release/testdata/sign-sh-statement.json").read_text())
        digest = hashlib.sha256(fixture["asset"].encode()).hexdigest()
        self.assertEqual(sig.check(fixture["statement"], digest, (fixture["key"],))["version"], "0.3.0")
        with self.assertRaises(ValueError):
            sig.check(fixture["statement"], hashlib.sha256(b"other").hexdigest(), (fixture["key"],))

    def test_the_keys_are_soundtapds(self) -> None:
        """sig.KEYS is release.PublicKey and release.ReservePublicKey, in that order."""
        go = (ROOT / "app/internal/release/release.go").read_text()
        found = tuple(re.search(rf'^const {name} = "([^"]*)"$', go, re.MULTILINE).group(1) for name in ("PublicKey", "ReservePublicKey"))
        self.assertEqual(sig.KEYS, found)

    def test_the_kernel_suffixes_and_bose_env_are_the_repositorys(self) -> None:
        """KERNEL_SUFFIX is os/models.json's module_suffix; BOSE_ENV carries the stick's rt_stock_defaults and rt_stock_recipes."""
        models = json.loads((ROOT / "os/models.json").read_text())["models"]
        self.assertEqual(stu.KERNEL_SUFFIX, {m: v["module_suffix"] for m, v in models.items()})
        patch = (ROOT / "os/bootloader/uboot/uboot-2026.07-usb-recovery.patch").read_text()
        for array in ("rt_stock_defaults", "rt_stock_layout", "rt_stock_recipes"):
            body = re.search(rf"static const char \*const {array}\[\] = {{\n(.*?)\n\+}};", patch, re.DOTALL).group(1)
            entries = [re.sub(r'"\s*\n\+\s*"', "", e) for e in re.findall(r'"(?:[^"]|"\s*\n\+\s*")*"', body)]
            entries = [e[1:-1] for e in entries]
            self.assertTrue(entries)
            for entry in entries:
                self.assertIn(entry, write.BOSE_ENV, array)


def stock_env(name: str) -> dict[str, str]:
    """Return the entries of a pristine stock environment of the repository's test data (os/tests/boot/testdata/stock-env)."""
    lines = (ROOT / "os/tests/boot/testdata/stock-env" / f"{name}.env").read_text().splitlines()
    return dict(line.split("=", 1) for line in lines if "=" in line)


def bare_env() -> bytes:
    """Return the environment SoundTap's way back leaves: Bose's, with none of the NAND places (14 entries)."""
    return write.legacy_env(tuple(e for e in write.BOSE_ENV if e not in write.LAYOUT))


class Stock(Fixture):
    """What the tool writes for Bose's U-Boot, held to what stock itself has."""

    def test_the_bose_environment_agrees_with_every_stock_environment(self) -> None:
        """Every entry install writes is, value for value, the one all four pristine stock environments hold; the WLA's and ST300's save no variant or module_type."""
        entries = dict(e.split("=", 1) for e in write.BOSE_ENV)
        for model in ("wla", "st10", "st20", "st300"):
            stock = stock_env(model)
            if model in ("wla", "st300"):  # no saved variant or module_type: Bose's U-Boot works them out from the board and the manufacturing data
                self.assertNotIn("variant", stock, model)
                self.assertNotIn("module_type", stock, model)
            for key, value in entries.items():
                if key in ("bootcmd", "bootdelay", "baudrate") or key.startswith(("nand_boot", "nand_args")):
                    continue
                self.assertEqual(stock.get(key), value, f"{model}: {key}")
            self.assertEqual(stock["nand_boot"], entries["nand_boot"], model)
            self.assertEqual(stock["nand_boot2"], entries["nand_boot2"], model)
        self.assertIn("fs_manufacturing_address", entries)

    def test_the_way_backs_bare_environment_gets_the_layout_and_nothing_else(self) -> None:
        """14 entries become 29, the old ones as they were; a second pass changes nothing."""
        bare = bare_env()
        fixed, added = write.with_layout(bare)
        self.assertEqual(added, [e.split("=")[0] for e in write.LAYOUT])
        self.assertEqual(len(fixed), len(bare))
        self.assertEqual(struct.unpack("<I", fixed[:4])[0], zlib.crc32(fixed[4:]) & 0xFFFFFFFF)
        got = fixed[4:].split(b"\0\0", 1)[0].decode().split("\0")
        self.assertEqual(set(got), set(write.BOSE_ENV))
        self.assertEqual(got[:len(bare[4:].split(b"\0\0", 1)[0].split(b"\0"))], bare[4:].split(b"\0\0", 1)[0].decode().split("\0"))
        self.assertEqual(write.with_layout(fixed), (fixed, []))

    def test_an_own_value_a_stock_environment_and_a_foreign_one_are_left_alone(self) -> None:
        """A key already there keeps its value; a whole stock environment and a SoundTap one come back unchanged."""
        kept = tuple(e for e in write.BOSE_ENV if not e.startswith(("fs_swupdate", "fs_manufacturing_address")))
        odd = write.legacy_env((*kept, "fs_manufacturing_address=0x1"))
        fixed, added = write.with_layout(odd)
        self.assertEqual(added, ["fs_swupdate_address", "fs_swupdate_size"])
        self.assertIn(b"fs_manufacturing_address=0x1\0", fixed)
        self.assertNotIn(b"fs_manufacturing_address=0xfe00000", fixed)
        whole = write.legacy_env(write.BOSE_ENV)
        self.assertEqual(write.with_layout(whole), (whole, []))
        no_recipe = write.legacy_env(("bootcmd=run x", "a=b"))
        self.assertEqual(write.with_layout(no_recipe), (no_recipe, []))
        torn = bytearray(bare_env())
        torn[100] ^= 1
        self.assertEqual(write.with_layout(bytes(torn)), (bytes(torn), []))
        self.assertEqual(write.with_layout(b"\xff" * 0x20000), (b"\xff" * 0x20000, []))

    def test_rescue_writes_the_bare_environment_back_with_the_layout(self) -> None:
        """The env block of a backup is planned with the entries Bose's U-Boot needs, the rest of the block as it was."""
        block = bare_env() + b"\xff" * (R.BLOCK - 0x2000)
        start = R.PART["NAND.U-Boot-Env"][0]
        with mock.patch.object(R, "backup_data", return_value=block):
            sessions = write.backup_sessions(self.dir, ["NAND.U-Boot-Env"], {})
        sent = [data for s in sessions for flash, data in s.data_blocks() if flash == start]
        self.assertEqual(len(sent), 1)
        self.assertIn(b"fs_manufacturing_address=0xfe00000\0", sent[0])
        self.assertEqual(sent[0][0x2000:], block[0x2000:])


class Plan(Fixture):
    """What install writes where, around which blocks."""

    def test_place_good_skips_bad_blocks_and_refuses_overflow(self) -> None:
        """Blocks go into the good ones in order, an all-0xff block is only erased, and an image past the end is refused."""
        image = b"A" * R.BLOCK + b"\xff" * R.BLOCK + b"C" * 10
        blocks = write.place_good(image, 0x100000, 0x200000, {0x120000})
        self.assertEqual([b[0] for b in blocks], [0x100000, 0x160000])
        self.assertEqual(blocks[1][1], b"C" * 10 + b"\xff" * (R.BLOCK - 10))
        with self.assertRaises(bundle.RecoveryError):
            write.place_good(image, 0x100000, 0x160000, {0x120000})

    def test_legacy_env_is_one_crc_checked_8k_copy(self) -> None:
        """crc32 over the rest, sorted entries, and the bootcmd that boots Ping."""
        env = write.legacy_env(write.BOSE_ENV)
        self.assertEqual(len(env), 0x2000)
        self.assertEqual(struct.unpack("<I", env[:4])[0], zlib.crc32(env[4:]) & 0xFFFFFFFF)
        entries = env[4:].split(b"\0\0", 1)[0].decode().split("\0")
        self.assertEqual(entries, sorted(entries))
        self.assertIn("bootcmd=run nand_boot", entries)

    def test_install_units_put_each_kind_in_its_slot_and_the_boot_chain_last(self) -> None:
        """SoundTap goes to Pong with both environments erased; Bose to Ping with its own environment; the boot chain always last."""
        path = self.dir / "a.stu"
        for data, slot, kernel_at, rootfs_at in ((soundtap_stu(), "pong", 0x780000, 0x6C80000), (bose_stu(), "ping", 0x280000, 0xC80000)):
            path.write_bytes(data)
            units = write.install_units(taken(path, "wla", "binky", "sm2"), {rootfs_at + R.BLOCK})
            steps = [u.step for u in units]
            self.assertEqual(steps[:4], [f"kernel-{slot}", f"rootfs-{slot}", "env-redundant", "env"])
            self.assertEqual(steps[4:], [u.step for u in R.boot_chain_units(make_mlo(1), make_uboot())])
            self.assertEqual(units[0].blocks[0][0], kernel_at)
            self.assertEqual([b[0] for b in units[1].blocks][:2], [rootfs_at, rootfs_at + 2 * R.BLOCK])  # around the bad block
            self.assertEqual(bool(units[3].blocks), slot == "ping")
            labels = {u.partition for u in units}
            self.assertFalse(labels & {"NAND.Manufacturing-Data", "NAND.Persistent-Storage", "NAND.Update-Staging"})


class Board(Fixture):
    """The fake board with a typed word and a folder that keeps the blobs it is given."""

    def setUp(self) -> None:
        """Make a folder that keeps the blobs, and set the typed word."""
        super().setUp()
        self.saved = self.dir / "saved"
        self.saved.mkdir()
        self.words = ["write"]
        self.stu = self.dir / "Update.stu"

    def rig(self, lister: object = None) -> object:
        """Return a rig whose typed confirmation is self.words."""
        kit = super().rig(lister)
        kit.ask = lambda _prompt: self.words.pop(0) if self.words else ""
        return kit

    def go(self, board: dict, call: object) -> object:
        """Call with the board, the call log and the blob folder."""
        with mock.patch.dict("os.environ", {"FAKE_SAVE": str(self.saved)}):
            return self.run_with(board, call)

    def served(self) -> list[bytes]:
        """Return the blobs the board was given, in order."""
        return [(self.saved / f"blob{n}").read_bytes() for n in range(len(list(self.saved.iterdir())))]


class Install(Board):
    """install FILE.stu through the fake board."""

    def test_a_soundtap_package_is_written_whole_on_every_model(self) -> None:
        """Each model gets its own kernel and SPL, in sessions whose blobs are exactly the plan's."""
        self.stu.write_bytes(soundtap_stu())
        for model in ("wla", "st10", "st300", "st20"):
            for f in self.saved.iterdir():
                f.unlink()
            self.words = ["write"]
            with self.subTest(model=model):
                done = self.go(self.board(model), lambda: write.install(self.rig(), self.stu))
                self.assertEqual((done["kind"], done["slot"]), ("soundtap", "Pong"))
                board = {"wla": "binky", "st10": "rhino", "st300": "ginger", "st20": "spotty"}[model]
                module = "scm" if model == "st20" else "sm2"
                sessions = write.numbered(R.split(write.install_units(taken(self.stu, model, board, module), set())), "x")
                self.assertEqual(self.served(), write.blobs_of(sessions, board))
        self.assertTrue(any("unsigned" in s for s in self.said))

    def test_bose_firmware_is_written_and_another_models_refused_before_the_word(self) -> None:
        """Bose's update goes on the Wireless Link; on an ST20 it is refused after the board is read, with nothing asked or written."""
        self.stu.write_bytes(bose_stu())
        done = self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertEqual((done["kind"], done["slot"]), ("bose", "Ping"))
        self.assertTrue(any("Bose firmware" in s for s in self.said))
        # The person is told, before the word, where Bose's boot from what this writes was proven.
        said = [i for i, s in enumerate(self.said) if s == write.BOSE_WARNING]
        self.assertEqual(len(said), 1)
        self.assertTrue(any("erases and writes" in s for s in self.said[said[0] + 1:]))
        self.stu.write_bytes(soundtap_stu())
        self.said.clear()
        self.words = ["write"]
        self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertNotIn(write.BOSE_WARNING, self.said)
        self.stu.write_bytes(bose_stu())
        count = len(self.served())
        self.words = ["write"]
        with self.assertRaises(bundle.RecoveryError):
            self.go(self.board("st20"), lambda: write.install(self.rig(), self.stu))
        self.assertEqual((len(self.served()), self.words), (count, ["write"]))

    def test_a_sig_must_verify_and_a_damaged_file_never_reaches_the_board(self) -> None:
        """A .sig that does not verify, or a container CRC that fails, stops before the board is read."""
        data = soundtap_stu()
        self.stu.write_bytes(data)
        sig_path = self.dir / "Update.stu.sig"
        sig_path.write_text(statement(data, seed=bytes(32)))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertIn("does not verify", str(caught.exception))
        self.assertFalse(self.calls.exists())
        sig_path.write_text(statement(data))
        with mock.patch.object(sig, "KEYS", (base64.b64encode(public_of(SEED)[2]).decode(),)):
            self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertTrue(any("signed by SoundTap's release key" in s for s in self.said))
        sig_path.unlink()
        broken = bytearray(data)
        broken[-5] ^= 1
        self.stu.write_bytes(bytes(broken))
        self.calls.unlink()
        with self.assertRaises(bundle.RecoveryError):
            self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertFalse(self.calls.exists())

    def test_the_boot_chain_alone_checks_the_sig_and_every_crc_too(self) -> None:
        """--boot-chain-only takes its SPL and U-Boot from a .stu checked as a whole install checks it, before the board is read."""
        data = soundtap_stu()
        self.stu.write_bytes(data)
        sig_path = self.dir / "Update.stu.sig"
        sig_path.write_text(statement(data, seed=bytes(32)))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu, boot_chain_only=True))
        self.assertIn("does not verify", str(caught.exception))
        self.assertFalse(self.calls.exists())
        sig_path.unlink()
        broken = bytearray(data)
        spl = data.index(b"soundtap-spl.binky") - 0x18 + 0x138  # the SPL's image, after its header
        broken[spl + 0x100] ^= 1
        self.stu.write_bytes(bytes(broken))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu, boot_chain_only=True))
        self.assertIn("CRC", str(caught.exception))
        self.assertFalse(self.calls.exists())
        self.stu.write_bytes(data)
        self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu, boot_chain_only=True))
        self.assertTrue(any("unsigned" in s for s in self.said))

    def test_a_bad_block_in_the_boot_chain_refuses_one_in_the_slot_is_skipped(self) -> None:
        """The SPL and U-Boot cannot move around a bad block, so it refuses before the word; a rootfs block is placed past it."""
        self.stu.write_bytes(soundtap_stu())
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", bad=[0x20000]), lambda: write.install(self.rig(), self.stu))
        self.assertIn("is bad on this speaker", str(caught.exception))
        self.assertEqual((self.served(), self.words), ([], ["write"]))
        self.go(self.board("wla", bad=[0x6C80000]), lambda: write.install(self.rig(), self.stu))
        written = re.findall(rb"write\.trimffs 0x[0-9a-f]+ (0x[0-9a-f]+) ", b"".join(self.served()))
        self.assertNotIn(b"0x6c80000", written)
        self.assertIn(b"0x6ca0000", written)

    def test_the_stu_is_read_once_and_the_st20_is_warned(self) -> None:
        """The checks and the images come from one read of the file; an ST20 is told to hold its R/B# pad before the plan."""
        self.stu.write_bytes(soundtap_stu())
        with mock.patch.object(write.stu, "read", wraps=stu.read) as reads, mock.patch.object(R, "images_from_stu", side_effect=AssertionError):
            self.go(self.board("st20"), lambda: write.install(self.rig(), self.stu))
        self.assertEqual(reads.call_count, 1)
        warned = [n for n, s in enumerate(self.said) if s == write.ST20_WARNING]
        self.assertIn("R/B# pad", write.ST20_WARNING)
        self.assertNotIn("has not run", write.ST20_WARNING)
        planned = [n for n, s in enumerate(self.said) if s.startswith("This erases")]
        self.assertTrue(warned and planned and warned[0] < planned[0])
        self.said.clear()
        self.words = ["write"]
        self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertNotIn(write.ST20_WARNING, self.said)

    def test_a_later_session_on_another_board_stops_before_it_erases(self) -> None:
        """Every blob names the board the run read; one that comes up as another board stops at step board."""
        self.stu.write_bytes(soundtap_stu())
        self.go(self.board("wla"), lambda: write.install(self.rig(), self.stu))
        self.assertTrue(all(b"if itest.s x${rt_b} == xbinky; then setenv ok 1; fi" in blob for blob in self.served()))
        self.words = ["write"]
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", blob_board="rhino"), lambda: write.install(self.rig(), self.stu))
        self.assertIn("not the one this run read", str(caught.exception))

    def test_a_stu_is_not_installed_on_a_preview_board(self) -> None:
        """Install of a .stu refuses a preview board before the word is asked, and has no switch for it."""
        self.stu.write_bytes(bose_stu())
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("burns"), lambda: write.install(self.rig(), self.stu))
        self.assertIn("a preview board", str(caught.exception))
        self.assertEqual(self.served(), [])
        self.assertEqual(self.words, ["write"])  # never asked
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
            cli.main(["install", str(self.stu), "--preview-board"])

    def test_the_command_line_installs_a_stu(self) -> None:
        """Run install FILE.stu as the whole install; --erase-env goes only with the boot chain."""
        self.stu.write_bytes(bose_stu())
        common = ["--bundle", str(self.dir / "bundle"), "--loader", str(FAKE_LOADER), "--wait", "1"]
        quiet = {"lister": lambda: ROM, "sleep": lambda _s: None}
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = self.go(self.board("wla"), lambda: cli.main(["install", str(self.stu), *common], ask=lambda _p: "write", **quiet))
            self.assertEqual(code, 0, err.getvalue())
            code = self.go(self.board("wla"), lambda: cli.main(["install", str(self.stu), "--erase-env", *common], ask=lambda _p: "write", **quiet))
        self.assertEqual(code, 1)
        self.assertIn("Bose firmware into the Ping slot", out.getvalue())
        self.assertIn("Unplug the USB cable to boot it", out.getvalue())
        self.assertIn("--erase-env goes with --boot-chain-only", err.getvalue())


class Rescue(Board):
    """rescue BACKUP: the whole backup back, never the manufacturing data."""

    def setUp(self) -> None:
        """Cut the table down everywhere and back up a fake Wireless Link."""
        super().setUp()
        patcher = mock.patch.object(R, "PART", {label: (o, s) for label, o, s in MINI})
        patcher.start()
        self.addCleanup(patcher.stop)
        self.backup = self.dir / "backup"
        self.run_with(self.board("wla"), lambda: commands.backup(self.rig(), self.backup))
        self.calls.unlink()

    def labels(self) -> set[str]:
        """Return the partitions the served blobs' scripts erase."""
        text = b"".join(self.served())
        return {label for label, start, size in MINI if f"nand erase {start:#x} ".encode() in text}

    def test_rescue_writes_everything_but_the_manufacturing_data(self) -> None:
        """Boot chain and kernel go back; the manufacturing data never does, from its own backup or another's."""
        done = self.go(self.board("wla"), lambda: write.rescue(self.rig(), self.backup))
        self.assertEqual(done["partitions"], ["NAND.SPL", "NAND.U-Boot", "NAND.Kernel-Ping"])
        self.assertEqual(self.labels(), {"NAND.SPL", "NAND.U-Boot", "NAND.Kernel-Ping"})

    def test_a_preview_board_is_rescued_only_from_its_own_backup_with_the_flag(self) -> None:
        """Rescue of a preview board needs --preview-board, and refuses another unit's backup and the other module's straps."""
        own = self.dir / "own"
        self.run_with(self.board("burns"), lambda: commands.backup(self.rig(), own))
        self.calls.unlink()
        for board, kwargs, text in ((self.board("burns"), {}, "a preview board"),
                                    (self.board("burns", salt=1), {"preview_board": True, "other_board": True}, "--other-board is refused"),
                                    (self.board("burns", sysboot=0x00400312), {"preview_board": True}, "the other module's")):
            with self.assertRaises(bundle.RecoveryError) as caught:
                self.go(board, lambda kwargs=kwargs: write.rescue(self.rig(), own, **kwargs))
            self.assertIn(text, str(caught.exception))
            self.assertIn("Nothing was written", str(caught.exception))
        self.assertEqual(self.served(), [])
        self.assertEqual(self.words, ["write"])  # never asked
        done = self.go(self.board("burns"), lambda: write.rescue(self.rig(), own, preview_board=True))
        self.assertEqual(done["partitions"], ["NAND.SPL", "NAND.U-Boot", "NAND.Kernel-Ping"])
        self.assertTrue(any("preview board" in line for line in self.said))

    def test_the_command_line_writes_a_preview_board_only_with_its_switch(self) -> None:
        """Rescue and restore through main: refused without --preview-board, done with it."""
        own = self.dir / "own"
        self.run_with(self.board("burns"), lambda: commands.backup(self.rig(), own))
        common = ["--bundle", str(self.dir / "bundle"), "--loader", str(FAKE_LOADER), "--wait", "1"]
        quiet = {"lister": lambda: ROM, "sleep": lambda _s: None, "ask": lambda _p: "write"}
        for argv in (["rescue", str(own)], ["restore", str(own), "--partition", "mtd2"]):
            err = io.StringIO()
            with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(err):
                code = self.go(self.board("burns"), lambda argv=argv: cli.main([*argv, *common], **quiet))
            self.assertEqual(code, 1)
            self.assertIn("--preview-board", err.getvalue())
            with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(err):
                code = self.go(self.board("burns"), lambda argv=argv: cli.main([*argv, "--preview-board", *common], **quiet))
            self.assertEqual(code, 0, err.getvalue())

    def test_rescue_keeps_the_same_unit_gate_and_the_bad_block_stop(self) -> None:
        """Another unit's backup needs --other-board; a block that went bad since the backup refuses before the word."""
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", salt=1), lambda: write.rescue(self.rig(), self.backup))
        self.assertIn("--other-board", str(caught.exception))
        with self.assertRaises(bundle.RecoveryError) as caught:
            self.go(self.board("wla", bad=[0x80000]), lambda: write.rescue(self.rig(), self.backup))
        self.assertIn("is bad on this speaker", str(caught.exception))
        self.assertEqual((self.served(), self.words), ([], ["write"]))
        done = self.go(self.board("wla", salt=1), lambda: write.rescue(self.rig(), self.backup, other_board=True))
        self.assertNotIn("NAND.Manufacturing-Data", done["partitions"])

    def test_a_block_bad_when_backed_up_is_not_written(self) -> None:
        """The backup's own bad blocks (in its manifest) are left alone."""
        manifest = json.loads((self.backup / commands.MANIFEST).read_text())
        sessions = write.backup_sessions(self.backup, ["NAND.Kernel-Ping"], {**manifest, "bad_blocks": ["0xa0000"]})
        self.assertNotIn(0xA0000, [flash for s in sessions for flash, _ in s.data_blocks()])
        self.assertIn(0xC0000, [flash for s in sessions for flash, _ in s.data_blocks()])
