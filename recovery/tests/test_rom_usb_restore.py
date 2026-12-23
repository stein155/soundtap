# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Test recovery/scripts/rom-usb-restore.py: its plan, its refusals and the script it puts on the board.

The plan in dry run per model, its refusals, and the script it puts on the board, run against a
fake NAND by a small model of U-Boot's hush.
"""
import hashlib
import importlib.util
import itertools
import json
import os
import re
import struct
import subprocess
import sys
import tempfile
import unittest
import zlib
from collections.abc import Iterable, Mapping
from pathlib import Path
from typing import Never

from release_images import UIMAGE_MAGIC, crc, make_mlo, make_uboot, write_images
from release_images import make_stu as crc_stu

ROOT = Path(__file__).resolve().parents[2]
TOOL = ROOT / "recovery/scripts/rom-usb-restore.py"
_spec = importlib.util.spec_from_file_location("rom_usb_restore", TOOL)
R = importlib.util.module_from_spec(_spec)
sys.modules["rom_usb_restore"] = R   # dataclasses look their module up there
_spec.loader.exec_module(R)

BLOCK = 0x20000
MODELS = ("st10", "st20", "wla", "st300")
IH_TYPE_SCRIPT = 6
CRC_HEX_DIGITS = 8
ITEST_UNSET_WORDS = 3            # `itest == 1` once an unset ${ok} expands to nothing
ENV_REDUNDANT_START = 0x240000   # NAND.U-Boot block 14, the redundant environment
PONG_BAD_BLOCK = 4               # the padded bad block of the Kernel-Pong backup


def make_stu(modules: list[tuple[str, bytes]]) -> bytes:
    """Build the universal STU's module chain, every CRC set (release_images)."""
    return crc_stu([(name, payload, "") for name, payload in modules])


def oob_dump(data: bytes) -> bytes:
    """Return data in nand-backup-ssh.sh's form: every 2 KiB page followed by 64 OOB bytes."""
    return b"".join(data[i:i + 0x800] + b"\xff" * 0x40 for i in range(0, len(data), 0x800))


# --- a small model of the U-Boot the script runs on ------------------------------------------

def c_number(text: str) -> int:
    """Read a number the way strtol with base 0 does: 0x is hex, a leading 0 is octal, anything else decimal."""
    if text.lower().startswith("0x"):
        return int(text, 16)
    return int(text, 8) if text.startswith("0") and len(text) > 1 else int(text)


class BoardResetError(Exception):
    """The script ran `reset`: the board stops running it."""


class Board:
    """RAM, a NAND of 2 KiB pages with bad blocks, and the hush subset the script uses."""

    def __init__(self, nand: Mapping[int, bytearray] | None = None, bad: Iterable[int] = (),
                 fail_write: int | None = None) -> None:
        """Start with nand's blocks (absent ones erased), bad blocks, and an optional failing write."""
        self.ram = {}
        self.nand = dict(nand or {})        # block number -> bytearray(BLOCK); absent = erased
        self.bad = set(bad)
        self.fail_write = fail_write        # a flash offset whose program silently fails
        self.env = {}
        self.files = {}                     # what the loader serves over tftp, by name
        self.log = []
        self.echo = []

    PAGE = 0x10000

    def load(self, addr: int, data: bytes) -> None:
        """Put data into RAM at addr."""
        while data:
            base, off = addr - addr % self.PAGE, addr % self.PAGE
            page = self.ram.setdefault(base, bytearray(self.PAGE))
            n = min(len(data), self.PAGE - off)
            page[off:off + n] = data[:n]
            addr, data = addr + n, data[n:]

    def read(self, addr: int, n: int) -> bytes:
        """Return n bytes of RAM from addr; unwritten RAM reads as zero."""
        out = bytearray()
        while n:
            base, off = addr - addr % self.PAGE, addr % self.PAGE
            page = self.ram.get(base, bytes(self.PAGE))
            k = min(n, self.PAGE - off)
            out += page[off:off + k]
            addr, n = addr + k, n - k
        return bytes(out)

    def block(self, n: int) -> bytearray:
        """Return NAND block n; an erased block reads as 0xff."""
        return self.nand.get(n, bytearray(b"\xff" * BLOCK))

    def good_from(self, flash: int) -> int:
        """Return the first good block at or after flash, where a skipping write lands."""
        n = flash // BLOCK
        while n in self.bad:
            n += 1
        return n

    def cmd(self, text: str) -> bool:
        """Expand ${vars} in one command and run it; return whether it succeeded."""
        text = re.sub(r"\$\{(\w+)\}", lambda m: self.env.get(m.group(1), ""), text)
        w = text.split()
        key = " ".join(w[:2]) if w[0] == "nand" else w[0]
        handler = getattr(self, "do_" + key.replace(" ", "_").replace(".", "_"), None)
        if handler is None:
            msg = f"command the model does not know: {text}"
            raise AssertionError(msg)
        return handler(text, w)

    def do_setenv(self, _text: str, w: list[str]) -> bool:
        """Set a variable."""
        self.env[w[1]] = " ".join(w[2:])
        return True

    def do_echo(self, _text: str, w: list[str]) -> bool:
        """Record what the script echoes."""
        self.echo.append(" ".join(w[1:]))
        return True

    def do_reset(self, _text: str, _w: list[str]) -> Never:
        """Stop the script, as a reset does."""
        raise BoardResetError

    def do_itest(self, text: str, w: list[str]) -> bool:
        """Compare two numbers: `==` reads hex, the -eq and -le of the generic bootcmd read them the way U-Boot's itest does."""
        if len(w) == ITEST_UNSET_WORDS:          # an unset variable expands to nothing
            return False
        if w[2] in ("-eq", "-le"):
            a, b = c_number(w[1]), c_number(w[3])
            return a == b if w[2] == "-eq" else a <= b
        if w[2] != "==":
            raise AssertionError(text)
        return int(w[1], 16) == int(w[3], 16)

    def do_itest_s(self, text: str, w: list[str]) -> bool:
        """Compare two strings, as itest.s does."""
        if len(w) != 4 or w[2] != "==":  # noqa: PLR2004
            raise AssertionError(text)
        return w[1] == w[3]

    def do_sleep(self, _text: str, _w: list[str]) -> bool:
        """Sleep: nothing to wait for here."""
        return True

    def do_tftpboot(self, _text: str, w: list[str]) -> bool:
        """Load the file the loader serves at an address and set ${filesize}, in hex without 0x as U-Boot does; fail if none is served."""
        if w[2] not in self.files:
            return False
        blob = self.files[w[2]]
        self.load(int(w[1], 16), blob)
        self.env["filesize"] = f"{len(blob):x}"
        return True

    def do_setexpr_l(self, _text: str, w: list[str]) -> bool:
        """Read a little-endian word from RAM into a variable, as hex without 0x."""
        self.env[w[1]] = f"{int.from_bytes(self.read(int(w[2][1:], 16), 4), 'little'):x}"
        return True

    def do_setexpr_s(self, _text: str, w: list[str]) -> bool:
        """Read the string at an address (up to its NUL) into a variable."""
        raw = bytearray()
        addr = int(w[2][1:], 16)
        while (byte := self.read(addr + len(raw), 1)[0]) != 0:
            raw.append(byte)
        self.env[w[1]] = raw.decode("ascii")
        return True

    def do_setexpr(self, _text: str, w: list[str]) -> bool:
        """Add two hex numbers into a variable, as hex without 0x."""
        if w[3] != "+":
            raise AssertionError(w)
        self.env[w[1]] = f"{int(w[2], 16) + int(w[4], 16):x}"
        return True

    def do_source(self, _text: str, w: list[str]) -> bool:
        """Run the script image at an address."""
        addr = int(w[1], 16)
        size = struct.unpack(">7I", self.read(addr, 28))[3]
        length, end = struct.unpack(">II", self.read(addr + 64, 8))
        if not (end == 0 and length == size - 8):
            raise AssertionError
        self.run(self.read(addr + 72, length).decode("ascii"))
        return True

    def do_itest_b(self, text: str, w: list[str]) -> bool:
        """Compare a byte of RAM with a hex number for inequality."""
        if not (w[1].startswith("*") and w[2] == "!="):
            raise AssertionError(text)
        return self.read(int(w[1][1:], 16), 1)[0] != int(w[3], 16)

    def do_crc32(self, text: str, w: list[str]) -> bool:
        """Verify the crc32 of a RAM range against eight hex digits, or against the variable the last word names."""
        if w[1] != "-v":
            raise AssertionError(text)
        want = w[4] if len(w[4]) == CRC_HEX_DIGITS else self.env.get(w[4], "")
        if len(want) != CRC_HEX_DIGITS:
            raise AssertionError(text)
        try:
            expected = int(want, 16)
        except ValueError:      # U-Boot's parser gives 0 for what is not hex, which is no sum this blob has
            expected = -1
        return crc(self.read(int(w[2], 16), int(w[3], 16))) == expected

    def do_nand_read_raw(self, _text: str, w: list[str]) -> bool:
        """Read pages with their OOB, the bad-block marker in its first byte, skipping nothing."""
        addr, flash, pages = int(w[2], 16), int(w[3], 16), int(w[4])
        n, data = flash // BLOCK, self.block(flash // BLOCK)
        for p in range(pages):
            off = flash % BLOCK + p * 0x800
            oob = (b"\x00" if n in self.bad else b"\xff") + b"\xff" * 0x3F
            self.load(addr + p * 0x840, bytes(data[off:off + 0x800]) + oob)
        return True

    def do_nand_erase(self, text: str, w: list[str]) -> bool:
        """Erase whole blocks, skipping bad ones."""
        flash, length = int(w[2], 16), int(w[3], 16)
        if not (flash % BLOCK == 0 and length % BLOCK == 0):
            raise AssertionError(text)
        self.log.append(("erase", flash, flash + length))
        for n in range(flash // BLOCK, (flash + length) // BLOCK):
            if n not in self.bad:        # skipped, and counted: an erase never spreads
                self.nand.pop(n, None)
        return True

    def do_nand_write_trimffs(self, text: str, w: list[str]) -> bool:
        """Program one block, moving past bad blocks as U-Boot does."""
        src, flash, length = (int(x, 16) for x in w[2:5])
        if not (length == BLOCK and flash % BLOCK == 0):
            raise AssertionError(text)
        n = self.good_from(flash)        # a write skips bad blocks and spreads
        self.log.append(("write", n * BLOCK))
        if self.fail_write == flash:
            return True
        new, old = self.read(src, BLOCK), self.block(n)
        self.nand[n] = bytearray(a & b for a, b in zip(old, new, strict=False))   # NAND only clears bits
        return True

    def do_nand_read(self, text: str, w: list[str]) -> bool:
        """Read one block into RAM, skipping bad blocks."""
        addr, flash, length = (int(x, 16) for x in w[2:5])
        if length != BLOCK:
            raise AssertionError(text)
        self.load(addr, bytes(self.block(self.good_from(flash))))
        return True

    def run(self, script: str) -> None:
        """Parse and run a hush script until it ends or resets."""
        stmts = [s.strip() for line in script.splitlines() for s in line.split(";") if s.strip()]
        nodes, i = self.parse(stmts, 0, ())
        if i != len(stmts):
            raise AssertionError
        try:
            self.exec(nodes)
        except BoardResetError:
            self.log.append(("reset",))

    def parse(self, stmts: list[str], i: int, stop: tuple[str, ...]) -> tuple[list[tuple], int]:
        """Parse statements from i up to one of stop into if/cmd nodes; return them and the index."""
        nodes = []
        while i < len(stmts):
            s = stmts[i]
            if s.split()[0] in stop:
                return nodes, i
            if s.startswith("if "):
                cond = s[3:]
                if not stmts[i + 1].startswith("then "):
                    raise AssertionError(stmts[i + 1])
                stmts[i + 1] = stmts[i + 1][5:]
                body, i = self.parse(stmts, i + 1, ("else", "fi"))
                other = []
                if stmts[i].startswith("else"):
                    rest = stmts[i][4:].strip()
                    if rest:
                        stmts[i] = rest
                    else:
                        i += 1
                    other, i = self.parse(stmts, i, ("fi",))
                if stmts[i] != "fi":
                    raise AssertionError(stmts[i])
                nodes.append(("if", cond, body, other))
                i += 1
            else:
                nodes.append(("cmd", s))
                i += 1
        return nodes, i

    def exec(self, nodes: list[tuple]) -> None:
        """Run parsed nodes."""
        for node in nodes:
            if node[0] == "cmd":
                self.cmd(node[1])
            else:
                self.exec(node[2] if self.cmd(node[1]) else node[3])

    def boot(self, blob: bytes) -> None:
        """Do what the RAM U-Boot's bootcmd does with the blob: check, then `source` the script."""
        self.load(R.LOAD, blob)
        magic, hcrc, _t, size, _l, _e, dcrc, _os, _arch, kind, _c = struct.unpack(">7I4B", blob[:32])
        header = bytearray(blob[:64])
        header[4:8] = b"\0\0\0\0"
        if not (magic == UIMAGE_MAGIC and kind == IH_TYPE_SCRIPT and crc(bytes(header)) == hcrc):
            raise AssertionError
        data = blob[64:64 + size]
        if crc(data) != dcrc:
            raise AssertionError
        length, end = struct.unpack(">II", data[:8])
        if not (end == 0 and length == size - 8):
            raise AssertionError
        self.run(data[8:].decode("ascii"))


# --- the tests -------------------------------------------------------------------------------

class RomUsbRestoreTest(unittest.TestCase):
    """The tool's plan, refusals and board script, with a docker that only records it ran."""

    def setUp(self) -> None:
        """Write release images and put a recording docker, sudo and make on PATH."""
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.images = self.tmp / "images"
        self.mlo, self.uboot = make_mlo(1), make_uboot()
        self.wla_mlo = self.mlo  # the binky SPL the Wireless Link takes
        write_images(self.images, self.mlo, self.uboot)
        # A docker that records it ran: a dry run must never start one.
        self.bin = self.tmp / "bin"
        self.bin.mkdir()
        for name in ("docker", "sudo", "make"):
            (self.bin / name).write_text(f"#!/bin/sh\necho {name} >> {self.tmp}/ran\nexit 1\n")
            (self.bin / name).chmod(0o755)

    def tool(self, *args: str) -> subprocess.CompletedProcess[str]:
        """Run the tool with args and the recording PATH."""
        env = {**os.environ, "PATH": f"{self.bin}:{os.environ['PATH']}"}
        return subprocess.run([sys.executable, str(TOOL), *args], check=False, capture_output=True, text=True,
                              env=env, timeout=120)

    def plan(self, *args: str) -> dict:
        """Return the tool's --json plan for args, which must succeed."""
        r = self.tool(*args, "--json")
        self.assertEqual(r.returncode, 0, r.stderr)
        return json.loads(r.stdout)

    def test_boot_chain_plan_per_model(self) -> None:
        """Each model's plan writes the spare U-Boot, the SPL copies, then the first U-Boot."""
        u_blocks = [0x180000 + i * BLOCK for i in range(5)]
        for model in MODELS:
            with self.subTest(model):
                info = self.plan("--model", model, "--images", str(self.images))
                self.assertEqual(len(info["sessions"]), 1)
                steps = info["sessions"][0]["steps"]
                erases = [(s["step"], s["start"], s["end"]) for s in steps if s["op"] == "erase"]
                self.assertEqual(erases, [
                    ("1-spare-uboot", 0x180000, 0x240000),
                    ("2-spl.backup1", 0x20000, 0x40000), ("3-spl.backup2", 0x40000, 0x60000),
                    ("4-spl.backup3", 0x60000, 0x80000), ("5-spl", 0x0, 0x20000),
                    ("6-first-uboot", 0x80000, 0x180000)])
                writes = [(s["step"], s["start"], s["end"]) for s in steps if s["op"] == "write"]
                # The U-Boot is 0x81234 bytes: five blocks, in each half.
                self.assertEqual([w[1] for w in writes],
                                 u_blocks + [0x20000, 0x40000, 0x60000, 0x0]
                                 + [0x80000 + i * BLOCK for i in range(5)])
                self.assertTrue(all(end - start == BLOCK for _, start, end in writes))
                # The ordering of the ops themselves: each range erased before its writes,
                # the spare first, the first U-Boot copy last.
                ops = [(s["op"], s.get("step")) for s in steps]
                self.assertEqual(ops[0][0], "check-bad-blocks")
                self.assertEqual(ops[-1][0], "verify")
                self.assertEqual(ops[1], ("erase", "1-spare-uboot"))
                self.assertEqual(ops[-2][1], "6-first-uboot")
                spl = self.mlo.ljust(BLOCK, b"\xff")
                for w in steps:
                    if w["op"] == "write" and "spl" in w["step"]:
                        self.assertEqual(w["crc32"], f"{crc(spl):08x}")
                # Nothing at or past the redundant environment (NAND.U-Boot block 14).
                self.assertTrue(all(s["end"] <= ENV_REDUNDANT_START for s in steps if "end" in s))
                self.assertEqual(info["rom_stage"], "RAM SPL of the session's U-Boot build")

    def test_dry_run_prints_ranges_and_touches_nothing(self) -> None:
        """A dry run prints every range and starts no command."""
        for model in MODELS:
            with self.subTest(model):
                r = self.tool("--model", model, "--images", str(self.images), "--dry-run")
                self.assertEqual(r.returncode, 0, r.stderr)
                self.assertIn("dry run, nothing is built, written or sent over USB", r.stdout)
                self.assertIn("erase   0x180000..0x240000     spare U-Boot (NAND.U-Boot+0x100000)", r.stdout)
                self.assertIn("write   0x0..0x20000           SPL, read back", r.stdout)
                self.assertIn("erase   0x80000..0x180000      first U-Boot (NAND.U-Boot+0x0)", r.stdout)
                self.assertIn("untouched: 0x240000..0x260000 (redundant environment", r.stdout)
                self.assertIn("untouched: 0x260000..0x280000 (NAND.U-Boot-Env)", r.stdout)
                self.assertRegex(r.stdout, r"SOUNDTAP_UBOOT_NAND_SCRIPT=0x[0-9a-f]+:[0-9a-f]{8} ")
        self.assertFalse((self.tmp / "ran").exists(), "a dry run started a command")
        self.assertEqual(sorted(p.name for p in self.tmp.iterdir()), ["bin", "images"])

    def test_stu_gives_the_same_plan_as_the_images(self) -> None:
        """The release STU gives the same sessions as the images directory."""
        def spl(mlo: bytes) -> bytes:
            return mlo + b"\xff" * 0x14  # build-stu.py's native_spl_payload
        stu = self.tmp / "Update.stu"
        stu.write_bytes(make_stu([
            ("soundtap-installer", b"installer" * 10), ("soundtap-kernel.rhino", b"k" * 100),
            ("soundtap-rootfs", b"r" * 300), ("soundtap-spl.binky", spl(self.mlo)),
            ("soundtap-uboot.binky", self.uboot), ("soundtap-spl.spotty", spl(self.mlo))]))
        for model in MODELS:
            with self.subTest(model):
                a = self.plan("--model", model, "--images", str(self.images))
                b = self.plan("--model", model, "--stu", str(stu))
                self.assertEqual(a["sessions"], b["sessions"])
        # A release up to 0.1.0-alpha.14 carries the ST20's own SPL under that module: the
        # ST20 takes it, the others the binky one.
        st20_mlo = make_mlo(99, 0x6100)
        old = self.tmp / "old.stu"
        old.write_bytes(make_stu([
            ("soundtap-installer", b"installer" * 10), ("soundtap-kernel.rhino", b"k" * 100),
            ("soundtap-rootfs", b"r" * 300), ("soundtap-spl.binky", spl(self.mlo)),
            ("soundtap-uboot.binky", self.uboot), ("soundtap-spl.spotty", spl(st20_mlo))]))
        for model in MODELS:
            with self.subTest(model):
                want = st20_mlo if model == "st20" else self.mlo
                got = self.plan("--model", model, "--stu", str(old))["spl"]["sha256"]
                self.assertEqual(got, hashlib.sha256(want).hexdigest())

    def test_stu_with_the_bare_boot_module_names(self) -> None:
        """A later release may name the shared SPL and U-Boot without a suffix; the sm2 models take them."""
        stu = self.tmp / "Update.stu"
        stu.write_bytes(make_stu([
            ("soundtap-installer", b"installer" * 10), ("soundtap-kernel.rhino", b"k" * 100),
            ("soundtap-rootfs", b"r" * 300), ("soundtap-spl", self.mlo + b"\xff" * 0x14),
            ("soundtap-uboot", self.uboot)]))
        a = self.plan("--model", "wla", "--images", str(self.images))
        b = self.plan("--model", "wla", "--stu", str(stu))
        self.assertEqual(a["sessions"], b["sessions"])

    def test_a_damaged_or_cut_stu_is_refused(self) -> None:
        """A flipped bit in the SPL, or a file cut short, is refused before any plan: the STU's CRCs decide."""
        data = make_stu([
            ("soundtap-installer", b"installer" * 10), ("soundtap-kernel.rhino", b"k" * 100),
            ("soundtap-rootfs", b"r" * 300), ("soundtap-spl.binky", self.mlo + b"\xff" * 0x14),
            ("soundtap-uboot.binky", self.uboot)])
        stu = self.tmp / "Update.stu"
        stu.write_bytes(data)
        self.assertEqual(self.tool("--model", "wla", "--stu", str(stu), "--dry-run").returncode, 0)
        broken = bytearray(data)
        broken[data.index(b"soundtap-spl.binky") - 0x18 + 0x138 + 0x100] ^= 1
        for what, damaged in (("flipped", bytes(broken)), ("cut", data[:-0x100])):
            with self.subTest(what):
                stu.write_bytes(damaged)
                r = self.tool("--model", "wla", "--stu", str(stu), "--dry-run")
                self.assertEqual(r.returncode, 1, r.stdout)
                self.assertIn("damaged", r.stderr)

    def test_refusals(self) -> None:
        """Oversized, missing, unsummed or malformed images are refused before anything runs."""
        big = self.tmp / "big"
        write_images(big, self.mlo, make_uboot(0xC0001))
        exact = self.tmp / "exact"
        write_images(exact, self.mlo, make_uboot(0xC0000))
        self.assertEqual(self.tool("--model", "wla", "--images", str(exact), "--dry-run").returncode, 0)
        r = self.tool("--model", "wla", "--images", str(big), "--dry-run")
        self.assertEqual(r.returncode, 1)
        self.assertIn("over the 0xc0000", r.stderr)

        missing = self.tmp / "missing"
        write_images(missing, self.mlo, self.uboot)
        (missing / "uboot/u-boot.img").unlink()
        r = self.tool("--model", "st10", "--images", str(missing), "--dry-run")
        self.assertEqual(r.returncode, 1)
        self.assertIn("u-boot.img is missing", r.stderr)
        r = self.tool("--model", "st20", "--dry-run")
        self.assertEqual(r.returncode, 1)
        self.assertIn("--images DIR or --stu FILE", r.stderr)

        nosums = self.tmp / "nosums"
        write_images(nosums, self.mlo, self.uboot, sums=False)
        self.assertIn("SHA256SUMS is missing",
                      self.tool("--model", "wla", "--images", str(nosums), "--dry-run").stderr)
        (self.images / "spl/MLO").write_bytes(make_mlo(5))
        r = self.tool("--model", "st20", "--images", str(self.images), "--dry-run")
        self.assertIn("does not match", r.stderr)

        short = self.tmp / "short"
        write_images(short, self.mlo[:-1], self.uboot)
        self.assertIn("declares 20488 bytes but holds 20487",
                      self.tool("--model", "wla", "--images", str(short), "--dry-run").stderr)

        badmlo = self.tmp / "badmlo"
        write_images(badmlo, b"\0" * 0x300, self.uboot)
        self.assertIn("no TI configuration header",
                      self.tool("--model", "wla", "--images", str(badmlo), "--dry-run").stderr)

        r = self.tool("--model", "st30", "--images", str(self.images), "--dry-run")
        self.assertEqual(r.returncode, 2)
        self.assertIn("invalid choice: 'st30'", r.stderr)
        self.assertFalse((self.tmp / "ran").exists())

    def board_for(self, bad: Iterable[int] = (), fail_write: int | None = None) -> tuple[Board, bytes]:
        """Run the boot-chain script every model gets on a fake board with an old chain; return it and the SPL."""
        mlo = self.mlo
        sessions = R.plan(R.Request(mlo=mlo, uboot=self.uboot))
        _script, blob = R.script_and_blob(sessions[0])
        # Whatever was there before: an old chain, and both environment copies.
        nand = {n: bytearray(bytes([0x5A]) * BLOCK) for n in range(0x280000 // BLOCK)}
        board = Board(nand, bad=bad, fail_write=fail_write)
        board.boot(blob)
        return board, mlo

    def test_script_writes_the_chain_in_order_on_a_fake_nand(self) -> None:
        """The board script writes the whole chain in order and leaves both environments alone."""
        board, mlo = self.board_for()
        self.assertEqual(board.log[-1], ("reset",))
        self.assertIn("RU-complete", board.echo)
        def flash(off: int, n: int, board: Board = board) -> bytes:
            return b"".join(bytes(board.block(blk))
                            for blk in range(off // BLOCK, (off + n) // BLOCK))
        uboot = self.uboot.ljust(0xC0000, b"\xff")
        self.assertEqual(flash(0x180000, 0xC0000), uboot)
        self.assertEqual(flash(0x80000, 0x100000), uboot.ljust(0x100000, b"\xff"))
        for off in (0x0, 0x20000, 0x40000, 0x60000):
            self.assertEqual(flash(off, BLOCK), mlo.ljust(BLOCK, b"\xff"))
        # Both environment copies are as they were.
        self.assertEqual(flash(0x240000, 0x40000), bytes([0x5A]) * 0x40000)
        order = [e[1] for e in board.log if e[0] == "erase"]
        self.assertEqual(order, [0x180000, 0x20000, 0x40000, 0x60000, 0x0, 0x80000])
        writes = [e[1] for e in board.log if e[0] == "write"]
        self.assertEqual(writes[:5], [0x180000 + i * BLOCK for i in range(5)])
        self.assertEqual(writes[-5:], [0x80000 + i * BLOCK for i in range(5)])

    def test_a_bad_block_under_data_stops_before_the_first_erase(self) -> None:
        """A bad block under data stops the run before the first erase.

        Block 2 of the first U-Boot copy: a write there would spread into block 8, the spare.
        """
        board, _ = self.board_for(bad={(0x80000 + 2 * BLOCK) // BLOCK})
        self.assertEqual([e for e in board.log if e[0] in ("erase", "write")], [])
        self.assertIn("RU-failed-bad-blocks", board.echo)
        self.assertNotIn(("reset",), board.log)

    def test_a_bad_block_under_padding_is_fine(self) -> None:
        """A bad block under padding only is erased (skipped), never written, and the run completes."""
        board, _ = self.board_for(bad={(0x80000 + 7 * BLOCK) // BLOCK})
        self.assertIn("RU-complete", board.echo)

    def test_a_failed_readback_stops_every_later_step(self) -> None:
        """A failed read-back stops every later step and names the step that failed."""
        board, _ = self.board_for(fail_write=0x40000)
        self.assertIn("RU-failed-3-spl.backup2", board.echo)
        erased = [e[1] for e in board.log if e[0] == "erase"]
        self.assertEqual(erased, [0x180000, 0x20000, 0x40000])
        self.assertNotIn(("reset",), board.log)
        # NAND.SPL and the first U-Boot copy were never touched.
        self.assertEqual(bytes(board.block(0)), bytes([0x5A]) * BLOCK)
        self.assertEqual(bytes(board.block(4)), bytes([0x5A]) * BLOCK)

    def test_a_blob_with_another_crc_is_not_what_the_build_accepts(self) -> None:
        """The knob is the blob's length and crc32, so another blob gets another knob."""
        sessions = R.plan(R.Request(mlo=self.mlo, uboot=self.uboot))
        _script, blob = R.script_and_blob(sessions[0])
        self.assertEqual(R.uboot_knob(blob), f"{len(blob):#x}:{crc(blob):08x}")
        self.assertNotEqual(R.uboot_knob(blob[:-1] + b"\x01"), R.uboot_knob(blob))

    def test_a_generic_blob_carries_its_own_length_and_crc32(self) -> None:
        """The header names the blob's length, the body's length and the body's crc32 as the RAM U-Boot reads them."""
        sessions = R.plan(R.Request(mlo=self.wla_mlo, uboot=self.uboot))
        script, plain = R.script_and_blob(sessions[0])
        script_generic, blob = R.script_and_blob(sessions[0], generic=True)
        body = blob[R.HEADER_LEN:]
        self.assertEqual(blob[:4], b"SRB1")
        self.assertEqual(struct.unpack("<III", blob[4:16]), (len(blob), len(body), 0))
        self.assertEqual(blob[16:24], f"{crc(body):08x}".encode())
        self.assertEqual(blob[24:R.HEADER_LEN], bytes(R.HEADER_LEN - 24))
        # The body is the plain blob, but its data sits HEADER_LEN further on, so the script says so.
        self.assertEqual(len(body), len(plain))
        self.assertNotEqual(script_generic, script)
        self.assertIn(f"{R.DATA + R.HEADER_LEN:#x}", script_generic)
        self.assertNotIn(f"{R.DATA:#x} ", script_generic)

    def generic_bootcmd(self) -> str:
        """Return the bootcmd the builder bakes into the generic RAM U-Boot, as written in build-uboot.sh."""
        script = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        found = re.search(r"^  BOOTCOMMAND='(setenv ethact[^']*soundtap-rom-usb; then setexpr[^']*)'$", script, re.MULTILINE)
        self.assertIsNotNone(found)
        return found.group(1)

    def generic_board(self, blob: bytes) -> Board:
        """Boot the generic bootcmd on a fake board with an old chain, the loader serving blob."""
        board = Board({n: bytearray(bytes([0x5A]) * BLOCK) for n in range(0x280000 // BLOCK)})
        board.files = {R.TFTP_NAME: blob}
        board.run(self.generic_bootcmd())
        return board

    def test_the_generic_bootcmd_sources_a_blob_that_holds_and_writes_what_the_plain_one_writes(self) -> None:
        """The same plan, as a generic blob through the built bootcmd and as a plain one through the checks in Python: the same NAND."""
        sessions = R.plan(R.Request(mlo=self.wla_mlo, uboot=self.uboot))
        plain = Board({n: bytearray(bytes([0x5A]) * BLOCK) for n in range(0x280000 // BLOCK)})
        plain.boot(R.script_and_blob(sessions[0])[1])
        generic = self.generic_board(R.script_and_blob(sessions[0], generic=True)[1])
        self.assertIn("RU-complete", generic.echo)
        self.assertNotIn("RU-blob-refused", generic.echo)
        self.assertEqual(generic.nand, plain.nand)

    def test_a_blob_for_one_board_writes_nothing_on_another(self) -> None:
        """With a board code the script checks ${rt_b} first: the same board writes what the blob without it writes, another or none writes nothing."""
        sessions = R.plan(R.Request(mlo=self.wla_mlo, uboot=self.uboot))
        old = {n: bytearray(bytes([0x5A]) * BLOCK) for n in range(0x280000 // BLOCK)}
        plain = self.generic_board(R.script_and_blob(sessions[0], generic=True)[1])
        blob = R.script_and_blob(sessions[0], generic=True, board="binky")[1]
        for rt_b, done in (("binky", True), ("rhino", False), (None, False)):
            board = Board({n: bytearray(b) for n, b in old.items()})
            board.files = {R.TFTP_NAME: blob}
            if rt_b:
                board.env["rt_b"] = rt_b
            board.run(self.generic_bootcmd())
            with self.subTest(rt_b=rt_b):
                if done:
                    self.assertIn("RU-complete", board.echo)
                    self.assertEqual(board.nand, plain.nand)
                else:
                    self.assertIn("RU-failed-board", board.echo)
                    self.assertEqual(board.nand, old)
        with self.assertRaises(R.RefusedError):
            R.script_and_blob(sessions[0], generic=True, board="bin ky; reset")

    def test_the_generic_bootcmd_refuses_every_blob_that_does_not_hold(self) -> None:
        """A wrong magic, a total that is not the transfer, a body length that is not the total, a changed body or a changed sum: nothing is written."""
        sessions = R.plan(R.Request(mlo=self.wla_mlo, uboot=self.uboot))
        good = R.script_and_blob(sessions[0], generic=True)[1]

        def patched(at: int, data: bytes) -> bytes:
            return good[:at] + data + good[at + len(data):]
        flipped = bytearray(good)
        flipped[-1] ^= 1
        bad = {
            "magic": patched(0, b"SRB2"),
            "total longer than the transfer": patched(4, struct.pack("<I", len(good) + 1)),
            "total shorter than the transfer": patched(4, struct.pack("<I", len(good) - 1)),
            "body length not the total minus the header": patched(8, struct.pack("<I", len(good) - R.HEADER_LEN - 1)),
            "a body byte changed": bytes(flipped),
            "the sum changed": patched(16, b"0" * 8),
            "the sum not hex": patched(16, b"zzzzzzzz"),
            "a transfer cut short": good[:-1],
            "the header only": good[:R.HEADER_LEN],
        }
        for name, blob in bad.items():
            with self.subTest(name):
                board = self.generic_board(blob)
                self.assertIn("RU-blob-refused", board.echo)
                self.assertNotIn("RU-complete", board.echo)
                self.assertEqual(board.log, [])
                self.assertEqual(board.nand, {n: bytearray(bytes([0x5A]) * BLOCK) for n in range(0x280000 // BLOCK)})

    def test_the_generic_bootcmd_never_sources_a_blob_an_earlier_boot_left_in_ram(self) -> None:
        """A failed transfer says RU-fetch-failed, writes nothing and resets for the next try, even with a good blob still in RAM from before a warm reset."""
        sessions = R.plan(R.Request(mlo=self.wla_mlo, uboot=self.uboot))
        old = {n: bytearray(bytes([0x5A]) * BLOCK) for n in range(0x280000 // BLOCK)}
        board = Board({n: bytearray(b) for n, b in old.items()})
        board.load(0x81000000, R.script_and_blob(sessions[0], generic=True)[1])
        board.run(self.generic_bootcmd())
        self.assertEqual(board.echo, ["RU-start", "RU-fetch-failed"])
        self.assertEqual((board.log, board.nand), ([("reset",)], old))

    def test_the_generic_bootcmd_reads_numbers_the_way_itest_does(self) -> None:
        """Bare hex from setexpr and ${filesize} is decimal to itest, so every operand of the built bootcmd carries its 0x."""
        found = [pair for pair in re.findall(r"itest (\S+) -(?:eq|le) (\S+)", self.generic_bootcmd()) if "${bl_ok}" not in pair]
        self.assertEqual(len(found), 4)
        for pair in found:
            for word in pair:
                self.assertTrue(word.startswith("0x"), word)
        self.assertEqual((c_number("31425253"), c_number("0x31425253")), (31425253, 0x31425253))

    def test_a_generic_blob_over_16_mib_is_refused(self) -> None:
        """The header counts against the 16 MiB the RAM U-Boot takes."""
        self.assertLessEqual(len(R.with_header(bytes(R.BLOB_MAX - R.HEADER_LEN))), R.BLOB_MAX)
        self.assertGreater(len(R.with_header(bytes(R.BLOB_MAX - R.HEADER_LEN + 1))), R.BLOB_MAX)

    def backup(self, parts: Mapping[int, bytes]) -> Path:
        """Write a nand-backup-ssh.sh directory holding parts (mtd index -> data)."""
        directory = self.tmp / "backup"
        directory.mkdir(exist_ok=True)
        sums = []
        for index, data in parts.items():
            label = R.PARTITIONS[index][0]
            name = f"mtd{index}-{label.removeprefix('NAND.')}.oob"
            raw = oob_dump(data)
            (directory / name).write_bytes(raw)
            sums.append(f"{hashlib.sha256(raw).hexdigest()}  ./{name}\n")
        (directory / "SHA256SUMS").write_text("".join(sums))
        return directory

    def test_backup_restore_in_place(self) -> None:
        """A backup goes back in place, its padded bad block erased and not written.

        Kernel-Pong: data in blocks 0-3, a padded bad block (all 0xff) at 4, data at 5.
        """
        pong = bytearray(b"\xff" * 0x500000)
        for n in (0, 1, 2, 3, 5):
            pong[n * BLOCK:(n + 1) * BLOCK] = bytes([n + 1]) * BLOCK
        env = bytes([0xE7]) * 0x8000 + b"\xff" * (BLOCK - 0x8000)
        backup = self.backup({7: bytes(pong), 5: env})
        info = self.plan("--model", "wla", "--backup-only", "--backup", str(backup),
                         "--partition", "mtd7", "--partition", "NAND.U-Boot-Env")
        self.assertNotIn("uboot", info)
        steps = info["sessions"][0]["steps"]
        erases = [(s["start"], s["end"]) for s in steps if s["op"] == "erase"]
        # The redundant copy first, so the restored primary is the environment that counts.
        self.assertEqual(erases, [(0x240000, 0x260000), (0x260000, 0x280000), (0x780000, 0xC80000)])
        writes = [s["start"] for s in steps if s["op"] == "write"]
        self.assertEqual(writes, [0x260000] + [0x780000 + n * BLOCK for n in (0, 1, 2, 3, 5)])

        sessions = R.plan(R.Request(backup=backup, labels=["NAND.Kernel-Pong"], backup_only=True))
        _script, blob = R.script_and_blob(sessions[0])
        # The board went bad at block 4 too; a write there would have moved block 5 into 6.
        board = Board({n: bytearray(b"\x11" * BLOCK) for n in range(0x780000 // BLOCK, 0xC80000 // BLOCK)},
                      bad={(0x780000 + PONG_BAD_BLOCK * BLOCK) // BLOCK})
        board.boot(blob)
        self.assertIn("RU-complete", board.echo)
        for n in range(40):
            got = bytes(board.block(0x780000 // BLOCK + n))
            want = bytes(pong[n * BLOCK:(n + 1) * BLOCK]) if n != PONG_BAD_BLOCK else b"\x11" * BLOCK
            self.assertEqual(got, want, f"block {n}")

    def test_backup_split_into_sessions_of_16_mib(self) -> None:
        """A large backup splits into contiguous sessions of 16 MiB: 304 distinct blocks are 125 + 125 + 54: the generic blob's 32-byte header takes the room of one block."""
        nv = b"".join(n.to_bytes(2, "big") * (BLOCK // 2) for n in range(0x2600000 // BLOCK))
        backup = self.backup({10: nv})
        sessions = R.plan(R.Request(backup=backup, labels=["NAND.Persistent-Storage"], backup_only=True))
        self.assertEqual([len(s.data_blocks()) for s in sessions], [125, 125, 54])
        covered = []
        for session in sessions:
            for generic in (False, True):
                _script, blob = R.script_and_blob(session, generic=generic)
                self.assertLessEqual(len(blob), 0x1000000)
            covered.extend((unit.start, unit.end) for unit in session.units)
        # Contiguous, cut at block edges, the whole partition and nothing else.
        self.assertEqual(covered[0][0], 0xCC80000)
        self.assertEqual(covered[-1][1], 0xF280000)
        self.assertTrue(all(a[1] == b[0] for a, b in itertools.pairwise(covered)))

    def test_backup_sessions_keep_their_script_in_the_script_area(self) -> None:
        """A partition of many equal blocks still splits so each session's script fits the script area."""
        backup = self.backup({8: b"\x5a" * 0x6000000})
        sessions = R.plan(R.Request(backup=backup, labels=["NAND.File-System-Ping"], backup_only=True))
        self.assertGreater(len(sessions), 1)
        for session in sessions:
            for generic in (False, True):
                R.script_and_blob(session, generic=generic)

    def test_no_unit_but_the_manufacturing_data_itself_reaches_it(self) -> None:
        """Whatever planned it, a session whose erase range touches the manufacturing data is refused; its own restore is not."""
        mfg_start, mfg_size = R.PART["NAND.Manufacturing-Data"]
        for start, end in ((mfg_start - R.BLOCK, mfg_start + R.BLOCK), (mfg_start, mfg_start + mfg_size), (mfg_start + R.BLOCK, mfg_start + 2 * R.BLOCK)):
            unit = R.Unit("x", "x", "NAND.Persistent-Storage", start, end)
            with self.assertRaisesRegex(R.RefusedError, "Manufacturing-Data"):
                R.script_and_blob(R.Session(1, "t", [unit]))
        own = R.Unit("m", "m", "NAND.Manufacturing-Data", mfg_start, mfg_start + mfg_size)
        R.script_and_blob(R.Session(1, "t", [own]))
        before = R.Unit("p", "p", "NAND.Update-Staging", mfg_start - R.BLOCK, mfg_start)
        R.script_and_blob(R.Session(1, "t", [before]))

    def test_backup_refusals(self) -> None:
        """A backup's boot chain needs --backup-only, and bad sums or options are refused."""
        backup = self.backup({0: self.mlo.ljust(BLOCK, b"\xff")})
        r = self.tool("--model", "wla", "--images", str(self.images), "--backup", str(backup),
                      "--partition", "mtd0", "--dry-run")
        self.assertEqual(r.returncode, 1)
        self.assertIn("restore a backup's boot chain with --backup-only", r.stderr)
        # With --backup-only the board's own chain may go back, U-Boot first.
        backup = self.backup({0: self.mlo.ljust(BLOCK, b"\xff"),
                              4: self.uboot.ljust(0x1E0000, b"\xff")})
        info = self.plan("--model", "wla", "--backup-only", "--backup", str(backup),
                         "--partition", "mtd0", "--partition", "mtd4")
        erases = [s["start"] for s in info["sessions"][0]["steps"] if s["op"] == "erase"]
        self.assertEqual(erases, [0x80000, 0x0])
        (backup / "mtd0-SPL.oob").write_bytes(b"\0" * len(oob_dump(b"\0" * BLOCK)))
        r = self.tool("--model", "wla", "--backup-only", "--backup", str(backup),
                      "--partition", "mtd0", "--dry-run")
        self.assertIn("does not match", r.stderr)
        r = self.tool("--model", "wla", "--images", str(self.images), "--backup", str(backup),
                      "--dry-run")
        self.assertIn("--backup needs at least one --partition", r.stderr)
        r = self.tool("--model", "wla", "--images", str(self.images), "--partition", "mtd9",
                      "--dry-run")
        self.assertIn("--partition needs --backup", r.stderr)
        r = self.tool("--model", "wla", "--backup-only", "--backup", str(backup),
                      "--partition", "mtd13", "--dry-run")
        self.assertIn("unknown partition mtd13", r.stderr)
        # Every model's ROM takes the RAM SPL, so a backup-only ST20 run needs no images either:
        # it gets as far as the WLA's, to the damaged backup.
        r = self.tool("--model", "st20", "--backup-only", "--backup", str(backup),
                      "--partition", "mtd0", "--dry-run")
        self.assertIn("does not match", r.stderr)

    def test_erase_env(self) -> None:
        """--erase-env erases both environment copies last."""
        info = self.plan("--model", "st10", "--images", str(self.images), "--erase-env")
        erases = [(s["start"], s["end"]) for s in info["sessions"][0]["steps"] if s["op"] == "erase"]
        self.assertEqual(erases[-2:], [(0x240000, 0x260000), (0x260000, 0x280000)])


class BuildKnobTest(unittest.TestCase):
    """build-uboot.sh, run up to its docker call, bakes the bootcmd the checker expects."""

    def build_env(self, knob: str, name: str = "SOUNDTAP_UBOOT_NAND_SCRIPT", extra: dict[str, str] | None = None) -> tuple[subprocess.CompletedProcess[str], str | None, str | None]:
        """Run the builder with the knob name=knob up to its docker run; return it and the bootcmd and config it passed."""
        with tempfile.TemporaryDirectory() as tmp:
            # A copy, as test_uboot_ram.py does: the builder makes its cache beside itself.
            builder = Path(tmp) / "archive/os/bootloader/build-uboot.sh"
            builder.parent.mkdir(parents=True)
            builder.write_text((ROOT / "os/bootloader/build-uboot.sh").read_text())
            fake = Path(tmp) / "docker"
            fake.write_text('#!/bin/sh\ncase "$1" in build) exit 0;; image) printf fake;; '
                            "run) printf '%s' \"$BOOTCOMMAND\" > \"$OUT_CMD\"; "
                            "printf '%s' \"$MINIMAL_INIT_CONFIG\" > \"$OUT_CFG\"; exit 47;; esac\n")
            fake.chmod(0o755)
            env = {**os.environ, "PATH": f"{tmp}:{os.environ['PATH']}",
                   "SOUNDTAP_REPO_REVISION": "a" * 40, "SOURCE_DATE_EPOCH": "1784143890",
                   "SOUNDTAP_UBOOT_OUT": f"{tmp}/out",
                   name: knob, "OUT_CMD": f"{tmp}/cmd", "OUT_CFG": f"{tmp}/cfg", **(extra or {})}
            r = subprocess.run(["sh", str(builder)], check=False, env=env,
                               capture_output=True, text=True, timeout=60)
            cmd = Path(tmp, "cmd").read_text() if Path(tmp, "cmd").exists() else None
            cfg = Path(tmp, "cfg").read_text() if Path(tmp, "cfg").exists() else None
            return r, cmd, cfg

    def test_bootcmd_matches_checker_and_tool(self) -> None:
        """The built bootcmd matches the checker's and fetches and checks the tool's blob."""
        sessions = R.plan(R.Request(mlo=make_mlo(1), uboot=make_uboot()))
        _script, blob = R.script_and_blob(sessions[0])
        knob = R.uboot_knob(blob)
        r, cmd, cfg = self.build_env(knob)
        self.assertEqual(r.returncode, 47, r.stderr)
        env = {**os.environ, "SOUNDTAP_UBOOT_NAND_SCRIPT": knob}
        checker = subprocess.run([sys.executable, "-c", "import runpy,sys; "
                                  "print(runpy.run_path(sys.argv[1])['BOOTCOMMAND'], end='')",
                                  str(ROOT / "os/support/check_uboot_ram.py")],
                                 env=env, capture_output=True, text=True, check=True).stdout
        self.assertEqual(cmd, checker)
        # Only a transfer that worked is checked: RAM can still hold an earlier boot's blob.
        self.assertIn(f"if tftpboot 0x81000000 {R.TFTP_NAME}; then if crc32 -v 0x81000000 "
                      f"{len(blob):#x} {zlib.crc32(blob) & 0xffffffff:08x}; then source 0x81000000;", cmd)
        for opt in ("CMD_SOURCE", "LEGACY_IMAGE_FORMAT", "CMD_NAND_TRIMFFS", "CMD_ITEST",
                    "CRC32_VERIFY", "NETCONSOLE", "SYS_DEVICE_NULLDEV"):
            self.assertIn(f"--enable {opt}", cfg)

    def test_the_generic_build_bakes_the_checkers_bootcmd(self) -> None:
        """SOUNDTAP_UBOOT_NAND_BLOB=1 builds the bootcmd the checker expects, with the tools its header checks need."""
        r, cmd, cfg = self.build_env("1", "SOUNDTAP_UBOOT_NAND_BLOB")
        self.assertEqual(r.returncode, 47, r.stderr)
        checker = subprocess.run([sys.executable, "-c", "import runpy,sys; "
                                  "print(runpy.run_path(sys.argv[1])['BOOTCOMMAND'], end='')",
                                  str(ROOT / "os/support/check_uboot_ram.py")],
                                 env={**os.environ, "SOUNDTAP_UBOOT_NAND_BLOB": "1"}, capture_output=True, text=True, check=True).stdout
        self.assertEqual(cmd, checker)
        for opt in ("CMD_SOURCE", "LEGACY_IMAGE_FORMAT", "CMD_NAND_TRIMFFS", "CMD_ITEST", "CMD_SETEXPR",
                    "CMD_CRC32", "CRC32_VERIFY", "NETCONSOLE", "SYS_DEVICE_NULLDEV"):
            self.assertIn(f"--enable {opt}", cfg)

    def test_the_generic_knob_is_one_and_excludes_the_one_blob_build(self) -> None:
        """The builder refuses a value but 1, and both restore knobs at once, before docker runs."""
        r, cmd, _ = self.build_env("2", "SOUNDTAP_UBOOT_NAND_BLOB")
        self.assertEqual((r.returncode, cmd), (2, None), r.stderr)
        self.assertIn("SOUNDTAP_UBOOT_NAND_BLOB must be 1", r.stderr)
        r, cmd, _ = self.build_env("1", "SOUNDTAP_UBOOT_NAND_BLOB", {"SOUNDTAP_UBOOT_NAND_SCRIPT": "0x1000:deadbeef"})
        self.assertEqual((r.returncode, cmd), (2, None), r.stderr)
        self.assertIn("exclude each other", r.stderr)

    def test_knob_refuses_a_malformed_value(self) -> None:
        """The builder refuses a malformed knob before docker runs."""
        for knob in ("1234:deadbeef", "0x1000:dead", "0x1000:DEADBEEF", "0x:deadbeef", "0x10"):
            with self.subTest(knob):
                r, cmd, _ = self.build_env(knob)
                self.assertEqual(r.returncode, 2, r.stderr)
                self.assertIn("SOUNDTAP_UBOOT_NAND_SCRIPT must be", r.stderr)
                self.assertIsNone(cmd)


class ST300GuidanceTest(unittest.TestCase):
    """What the ST300 entry tells an owner about ROM USB recovery."""

    def test_rom_usb_guidance(self) -> None:
        """The cable, the power order and the backup to make first are all named."""
        entry = R.MODELS["st300"].entry
        self.assertIn("connect the micro-USB port to this host", entry)
        self.assertIn("power the bar on", entry)
        self.assertIn("2026-11-16", entry)
        self.assertIn("NAND backup first", entry)
        self.assertNotIn("has not run", entry)
        self.assertIn("Disconnect micro-USB", entry)


if __name__ == "__main__":
    unittest.main()
