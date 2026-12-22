#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Every CVE os/ignore-cves.mk ignores carries a reason, and the reason holds where it can be checked offline.

    ignore_cves.py [--kernel-config output/os/images/kernel.config]

One CVE per `<PKG>_IGNORE_CVES +=` line, ending in `# <reason>` in one of the forms the
file's header lists. What is checked:

- fixed in 6.12.N: N is at or below the kernel soundtap_defconfig pins, and that is 6.12;
- bug came in X.Y: X.Y is after the pinned kernel's 6.12;
- CONFIG_X off: linux.fragment does not turn X on (=y or =m); with --kernel-config, the
  built configuration has it off or does not have it at all;
- CONFIG_X=m: linux.fragment does not build X in; with --kernel-config, X is =m or off;
- fixed by our patch: a patch of ours for that package names the CVE (for the kernel,
  os/board/rootfs/linux-patches);
- mitigated by sysctl K=V [and K=V]: the init script's set_kernel_params writes each key
  (a path below /proc/sys) with that value;
- not built for Linux: only for a package other than the kernel, which names a CONFIG_ symbol.
- ffmpeg <kind> X not built: only for soundtap-ffmpeg, and X is not in the list of that kind
  (filter, muxer, demuxer, protocol, encoder or decoder) soundtap-ffmpeg.mk enables,
  SOUNDTAP_FFMPEG_FILTERS, _MUXERS, _DEMUXERS, _PROTOCOLS, _ENCODERS or _DECODERS (its build is
  --disable-everything).

"fixed in/before V" (for the kernel a mainline release before 6.12), "not built for Linux" (the
file and the build condition it names), "not in 6.12" (the CNA lists 6.12 as affected,
the code of 6.12.N lacks the bug), "not a kernel flaw" (NVD's CPE for an old record names the
kernel, the text names a program the image does not carry) and "maintainer accepted" are records,
not checked further.
Without --kernel-config a symbol only the omap2plus defconfig or a Kconfig dependency turns
off is taken on trust; `make image-check` passes the real one.
"""

import argparse
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import init_source

ROOT = Path(__file__).resolve().parents[2]
ENTRY = re.compile(r"^(\w+)_IGNORE_CVES\s*\+=\s*(.*?)\s*$")
CVE = re.compile(r"CVE-\d{4}-\d{4,}")
FIX_612 = re.compile(r"\bfixed in 6\.12\.(\d+)\b")
CAME_IN = re.compile(r"\bbug came in (\d+)\.(\d+)\b")
OFF = re.compile(r"\b(CONFIG_\w+) off\b")
MODULE = re.compile(r"\b(CONFIG_\w+)=m\b")
PATCH = re.compile(r"\bfixed by our patch\b")
NOT_BUILT = re.compile(r"\bnot built for Linux\b")
MITIGATED = re.compile(r"\bmitigated by sysctl ([\w/]+=\d+(?: and [\w/]+=\d+)*)")
INIT_SCRIPT = "os/overlay/etc/init.d/soundtap"
FFMPEG_PART = re.compile(r"\bffmpeg (filter|muxer|demuxer|protocol|encoder|decoder)s? ([\w ,]+?) not built\b")
FFMPEG_MK = "os/package/soundtap-ffmpeg/soundtap-ffmpeg.mk"
OTHER = re.compile(r"\bfixed (?:in|before) \d[\w.]*|\bmaintainer accepted\b|\bnot a kernel flaw\b|\bnot in 6\.12\b")


def kernel_version(defconfig: str) -> tuple[int, ...]:
    """Return the kernel version the defconfig pins, or () when it pins none."""
    m = re.search(r'^BR2_LINUX_KERNEL_CUSTOM_VERSION_VALUE="([\d.]+)"', defconfig, re.MULTILINE)
    return tuple(int(x) for x in m[1].split(".")) if m else ()


def config_values(text: str) -> dict[str, str]:
    """Return each CONFIG_ symbol's value, "n" for the ones set off."""
    values = {}
    for line in text.splitlines():
        if m := re.match(r"(CONFIG_\w+)=(.*)", line):
            values[m[1]] = m[2]
        elif m := re.match(r"# (CONFIG_\w+) is not set", line):
            values[m[1]] = "n"
    return values


def patches_naming(root: Path, package: str, cve: str) -> list[Path]:
    """Return our patches for the package that name the CVE."""
    name = package.lower().replace("_", "-")
    dirs = [root / "os/package" / name, root / "os/board/common/patches" / name]
    if name == "linux":
        dirs.append(root / "os/board/rootfs/linux-patches")
    return [p for d in dirs if d.is_dir() for p in sorted(d.glob("*.patch")) if cve in p.read_text(errors="replace")]


class Context:
    """What a reason is checked against."""

    def __init__(self, root: Path, kernel_config: str | None) -> None:
        """Read the pinned kernel, linux.fragment and, when given, the built configuration."""
        self.root = root
        self.version = kernel_version((root / "os/configs/soundtap_defconfig").read_text())
        self.fragment = config_values((root / "os/board/image/linux.fragment").read_text())
        self.built = config_values(kernel_config) if kernel_config is not None else None

    def pinned(self) -> str:
        """Return the pinned kernel version for messages."""
        return ".".join(map(str, self.version)) or "not pinned"


def kernel_reasons(ctx: Context, package: str, cve: str, reason: str) -> tuple[int, list[str]]:
    """Count the kernel forms in reason and return that count with what does not hold."""
    forms, out = 0, []
    for fix in FIX_612.findall(reason):
        forms += 1
        if package != "LINUX":
            out.append(f"{cve}: 'fixed in 6.12.N' is for the kernel")
        elif ctx.version[:2] == (6, 12) and int(fix) > ctx.version[2]:
            out.append(f"{cve} is fixed in 6.12.{fix}, after the pinned {ctx.pinned()}")
    for major, minor in CAME_IN.findall(reason):
        forms += 1
        if (int(major), int(minor)) <= ctx.version[:2]:
            out.append(f"{cve} came in {major}.{minor}, which the pinned kernel includes")
    for symbol in OFF.findall(reason):
        forms += 1
        if ctx.fragment.get(symbol, "n") in ("y", "m"):
            out.append(f"{cve}: linux.fragment sets {symbol}={ctx.fragment[symbol]}")
        if ctx.built is not None and ctx.built.get(symbol, "n") in ("y", "m"):
            out.append(f"{cve}: the built kernel has {symbol}={ctx.built[symbol]}")
    for symbol in MODULE.findall(reason):
        forms += 1
        if ctx.fragment.get(symbol) == "y":
            out.append(f"{cve}: linux.fragment builds {symbol} in")
        if ctx.built is not None and ctx.built.get(symbol, "n") == "y":
            out.append(f"{cve}: the built kernel has {symbol}=y")
    return forms, out


def entry_problems(ctx: Context, package: str, cve: str, reason: str) -> list[str]:
    """Return what does not hold in one entry's reason, or that it has none of the forms."""
    if not reason:
        return [f"{cve} has no reason"]
    forms, out = kernel_reasons(ctx, package, cve, reason)
    if PATCH.search(reason):
        forms += 1
        if not patches_naming(ctx.root, package, cve):
            out.append(f"{cve}: no patch of ours for {package.lower()} names it")
    if m := MITIGATED.search(reason):
        forms += 1
        out += sysctl_problems(ctx.root, cve, m.group(1).split(" and "))
    if NOT_BUILT.search(reason):
        forms += 1
        if package == "LINUX":
            out.append(f"{cve}: code the kernel does not build names its symbol, 'CONFIG_X off'")
    if m := FFMPEG_PART.search(reason):
        forms += 1
        out += ffmpeg_part_problems(ctx.root, package, cve, m.group(1), m.group(2))
    forms += len(OTHER.findall(reason))
    if forms == 0:
        out.append(f"{cve}: the reason {reason!r} is none of the forms the header lists")
    return out


def sysctl_problems(root: Path, cve: str, settings: list[str]) -> list[str]:
    """Check that the init script's set_kernel_params writes each key=value a reason names."""
    init = init_source.read(root / "os/overlay") if (root / INIT_SCRIPT).exists() else ""
    body = re.search(r"^set_kernel_params\(\) \{\n(.*?)^\}", init, re.MULTILINE | re.DOTALL)
    words = {w.rstrip(";") for w in body.group(1).split()} if body else set()
    return [f"{cve}: set_kernel_params in {INIT_SCRIPT} or its modules does not write {kv}" for kv in settings if kv not in words]


def ffmpeg_part_problems(root: Path, package: str, cve: str, kind: str, names: str) -> list[str]:
    """Check that the ffmpeg parts of one kind a reason names are ones our ffmpeg leaves out."""
    if package != "SOUNDTAP_FFMPEG":
        return [f"{cve}: 'ffmpeg {kind} ... not built' is for soundtap-ffmpeg only"]
    mk = (root / FFMPEG_MK).read_text() if (root / FFMPEG_MK).exists() else ""
    m = re.search(rf"^SOUNDTAP_FFMPEG_{kind.upper()}S\s*=\s*(.*)$", mk, re.MULTILINE)
    if not m or "--disable-everything" not in mk:
        return [f"{cve}: {FFMPEG_MK} lists no {kind}s or does not build --disable-everything"]
    built = set(m.group(1).split())
    named = {n for n in re.split(r"[\s,]+", names) if n and n != "and"}
    return [f"{cve}: our ffmpeg builds the {n} {kind}" for n in sorted(named & built)]


def problems(root: Path, kernel_config: str | None = None) -> list[str]:
    """Return every problem with os/ignore-cves.mk under root."""
    ctx = Context(root, kernel_config)
    mk = (root / "os/ignore-cves.mk").read_text()
    out, seen = [], set()
    if ctx.version[:2] != (6, 12):
        out.append(f"the kernel is {ctx.pinned()}, not 6.12: every LINUX entry needs checking again")
    header = re.search(r"^# Linux ([\d.]+) ", mk, re.MULTILINE)
    if header and tuple(int(x) for x in header[1].split(".")) != ctx.version:
        out.append(f"the header names Linux {header[1]}, the defconfig pins {ctx.pinned()}")
    for n, line in enumerate(mk.splitlines(), 1):
        if not (m := ENTRY.match(line)):
            continue
        value, _, reason = m[2].partition("#")
        cves = value.split()
        where = f"os/ignore-cves.mk:{n}"
        if len(cves) != 1 or not CVE.fullmatch(cves[0]):
            out.append(f"{where}: one CVE per line, not {value.strip()!r}")
            continue
        if cves[0] in seen:
            out.append(f"{where}: {cves[0]} is listed twice")
        seen.add(cves[0])
        out.extend(f"{where}: {p}" for p in entry_problems(ctx, m[1], cves[0], reason.strip()))
    return out


def main(argv: list[str]) -> int:
    """Check os/ignore-cves.mk, print its problems and return the exit code."""
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--kernel-config", type=Path, help="the built kernel's .config")
    parser.add_argument("--root", type=Path, default=ROOT)
    args = parser.parse_args(argv[1:])
    config = args.kernel_config.read_text() if args.kernel_config else None
    found = problems(args.root, config)
    for p in found:
        print(p, file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
