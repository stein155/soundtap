#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

r"""Write a release's hardware report for one model, as release_approval.py checks it.

The tester fills one results file per model, every check of that model with its verdict, the
date it passed and a note, against the exact candidate package. A check that ran and showed a
known limit the release accepted is never a pass: its verdict is "accepted", with the release it
was accepted for, the date, the reason and the risk ("release", "date", "reason", "risk"), and the
report keeps it as "accepted for <release>, <date>: <reason>. Risk: <risk>", which
release_approval.py lists apart. The checks in its NEVER_ACCEPTED only pass (1.0.0 may carry the
soak of the candidate before it as accepted, as release_approval.py says). This writes
releases/vX.Y.Z/hardware-<model>.json and its evidence files from that file, the
candidate, the speaker's support archive (GET /api/debug?download=1, one press on the
speaker) and its serial log, redacted before anything is hashed, and checks the result
with release_approval.py's own checks before anything lands in the directory
(RELEASING.md, "Hardware approval").

A production candidate in a closed speaker has no console anyone can capture, so its serial
log is the candidate's own previous-boot kernel console as ramoops kept it
(--serial-log-from-bundle: last-boot/console-ramoops-* of an archive taken after a warm reboot
of the candidate). Someone with a console passes its capture with --serial-log instead.

The mounts evidence is the archive's system/mounts. An archive without it (the speaker leaves
/proc/mounts out, a link) gives the kernel's still-standing read-write UBIFS mount of ubi1:persistent_volume
from kernel.log and health.json's disk on /mnt/nv instead; either must show the flash, not the
volatile fallback. With --commit, the archive's build commit (version.json, else debug.txt's
core line) must be the candidate's.

    hardware_report.py template --model st10 --stu SoundTap-X.Y.Z.stu -o results-st10.json
    hardware_report.py build --model st10 --stu SoundTap-X.Y.Z.stu --results results-st10.json \
        --bundle soundtap-support-st10.zip --serial-log-from-bundle \
        --out releases/vX.Y.Z [--redact Kitchen] [--commit <the candidate's commit>]
    hardware_report.py check --stu SoundTap-X.Y.Z.stu --reports releases/vX.Y.Z

A report records what was tested; it never authorises a hardware action.
"""

import argparse
import datetime
import ipaddress
import json
import re
import shutil
import sys
import tempfile
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(Path(__file__).resolve().parent))
import hardware_evidence as hw  # noqa: E402
import release_approval as ra  # noqa: E402
import release_gate  # noqa: E402

# The image's pinned WiLink board configuration digests (ADR 0047).
WL18XX_PINNED = ROOT / "os/package/soundtap-wl18xx-conf/wl18xx-conf.sha256"

# What each check asks for, from docs/hardware/hardware-test.md; the template carries it.
CHECK_HINTS = {
    "read-only-preflight": "Read-only preflight: model, variant, firmware, running slot and partition labels recorded before any write; "
                           "the candidate checked with stu_check.py accept and its SHA-256 recorded.",
    "inactive-slot-install": "A.1: the candidate installed through the chosen route into the slot that was not running.",
    "boot-contract": "A.2: U-Boot loads the model's device tree from /boot and Linux runs /init without a panic.",
    "persistent-storage": "A.3: mtd10 mounted as ubi1:persistent_volume on /mnt/nv; a volatile fallback fails. The mounts evidence shows it.",
    "kernel-log": "A.4: no vermagic, unknown symbol, firmware-load, UBI or UBIFS errors in dmesg; 'module loading closed' logged.",
    "cold-boots-3": "A.5: three cold boots (power off, power on), each back on the candidate and its boot confirmed.",
    "warm-reboots-3": "A.5: three warm reboots, each back on the candidate and its boot confirmed.",
    "slot-persistence": "A.6: presets, settings and Wi-Fi identical after booting each A/B slot.",
    "audio-arbiter": "B: the audio arbiter, at the agreed volume.",
    "source-lifecycle": "C: every source starts, stops and hands over.",
    "snapcast": "D: Snapcast multiroom, leading and following.",
    "buttons": "E: every key acts once, the 1750 ms preset hold stores, volume ramps and stops on release.",
    "infrared": "E: the IR remote, capture and behaviour.",
    "leds": "E: every lamp state.",
    "oled": "ST20 candidate validation: the display's screens (release checklist panel rows).",
    "bluetooth": "Bluetooth pairing and streaming (release checklist row Bluetooth).",
    "airplay": "AirPlay plays, pauses and resumes (release checklist row AirPlay).",
    "apple-home": "The speaker in Apple Home through AirPlay 2 (ADR 0139).",
    "spotify": "Spotify Connect plays (release checklist row Spotify).",
    "wifi": "Wi-Fi through soundtapd's manager: join, a wrong password back to the last network, setup network, reconnect (release checklist rows).",
    "security": "The production image: no SSH and no port 22 (ADR 0119), soundtapd as its own user (ADR 0066), the production filter.",
    "memory-short": "Memory in standby before the install and twice after the short tests, by the release checklist's memory row "
                    "(RELEASING.md, Route to public).",
    "soak-12h": "1.0.0 only: 12 hours on the bench speaker without a restart or a failed check, with enough memory readings and "
                "at least 36 MiB free in hours 11 to 12; the memory figures themselves are the release checklist's memory row "
                "(RELEASING.md, Route to public).",
    "usb-recovery": "A.7: the model's USB-stick gesture at power-on (Volume Down + Preset 4 on the ST10 and ST20, remote combo on the ST300; the WLA has no stick route and no such check) "
                    "with a SoundTap Update.stu: it installs and boots the other slot; the bundle's 'usb stick at power-on' says "
                    "what U-Boot saw (ADR 0130).",
    "bootcount-rollback": "A.8: rollback after 4 unconfirmed boots (bootlimit=4, ADR 0010): tools/hil/rollback-check.sh over HTTP "
                          "ends on the other slot, selected and kept across the next reboot.",
    "bco-network": "ST20: wlan0, eth0 and the setup network through SoundTap's BCO app (ADR 0031).",
    "bco-stock-payloads": "ST20: the candidate leaves the stock BCO loaders alone (ADR 0031): BFL and BSL stay stock, "
                          "the only BCO write is SoundTap's own app through the loaders' app path, /api/firmware flashes no BCO "
                          "payload, and going back to Bose puts Bose's BCO app back (Bose's own update does that).",
    "rf-config": "WLA: the WiLink loads the region's board configuration; every image file matches its pinned digest (ADR 0047). "
                 "This tool checks the digests.",
    "soundbar-link": "ST300: the bar answers on UART0, takes the volume and follows SoundTap's power (ADR 0109).",
    "tv-input": "ST300: the TV input plays and the bar follows it.",
    "bass-module": "ST300: the bass module plays with the bar.",
}

VERDICTS = ("pass", "accepted", "fail", "")
ENTRY_KEYS = {"result", "date", "note", "hint", "release", "reason", "risk"}
DATE = re.compile(r"\d{4}-\d{2}-\d{2}")
RELEASE_DIR = re.compile(r"v(\d+\.\d+\.\d+)")

# What release_approval.py calls each evidence, and the file this writes it to.
EVIDENCE_FILES = {
    "serial_log": "serial-log.txt",
    "dmesg": "dmesg.txt",
    "soundtap_log": "soundtap-log.txt",
    "network": "network.txt",
    "mounts": "mounts.txt",
    "rf_config": "rf-config.txt",
}


# The init's volatile fallback is an 8 MiB tmpfs over /mnt/nv (os/overlay/opt/soundtap/init/storage.sh);
# real archives show the flash's persistent_volume at 31.5 MiB and 26.0 MiB totalBytes. 16 MiB lies clear of both.
MIN_PERSISTENT_BYTES = 16 * 1024 * 1024
UBIFS_MOUNTED = 'UBIFS (ubi1:0): UBIFS: mounted UBI device 1, volume 0, name "persistent_volume"'
UBIFS_UNMOUNTED = "UBIFS (ubi1:0): un-mount UBI device 1"
# After an error the kernel logs "UBIFS warning (ubi1:0 pid N): ubifs_ro_mode: switched to read-only mode, error E".
UBIFS_READ_ONLY = "switched to read-only mode"
COMMIT = re.compile(r"[0-9a-f]{7,40}")


class ReportError(ValueError):
    """The inputs cannot make a report release_approval.py accepts."""


# --- redaction ----------------------------------------------------------------------------

MAC = re.compile(r"(?<![0-9A-Fa-f:-])(?:[0-9A-Fa-f]{2}([:-]))(?:[0-9A-Fa-f]{2}\1){4}[0-9A-Fa-f]{2}(?![0-9A-Fa-f:-])")
SERIAL = re.compile(r"(?<![A-Za-z0-9])(?=[A-Z0-9]*[0-9])(?=[A-Z0-9]*[A-Z])[A-Z0-9]{17}(?![A-Za-z0-9])")
IPV4 = re.compile(r"(?<![\d.])(?:\d{1,3}\.){3}\d{1,3}(?!\.?\d)")
IPV6 = re.compile(r"(?<![0-9A-Za-z_:])(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4}(?![0-9A-Za-z_:])")
DEVICE_ID = re.compile(r"^device id\s*:\s*(\S+)", re.MULTILINE)
KEPT_V4 = tuple(ipaddress.ip_network(n) for n in (
    "0.0.0.0/32", "127.0.0.0/8", "169.254.0.0/16", "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
))
PLACEHOLDER_MAC = "02:00:00:00:00:"
PLACEHOLDER_SERIAL = "SERIAL0000000000A"
# The placeholder MACs number one byte; the documentation range has 254 host addresses.
MAX_MACS = 0xFF
MAX_V4 = 254


class Redactor:
    """Rewrites what identifies a speaker or its network into the placeholders recorded evidence uses.

    MACs become 02:00:00:00:00:NN, their bare twelve-digit and six-digit-suffix forms with them;
    serials SERIAL0000000000A; IPv4 addresses outside loopback, link-local, multicast and the
    documentation ranges 192.0.2.N; IPv6 addresses fe80::N or 2001:db8::N; each literal given
    <redacted>. One value keeps one placeholder across every file of a model, so the evidence
    still says which lines speak of the same interface. The speaker's own redactor has already
    taken credentials, network names and public addresses out of the support archive.
    """

    def __init__(self, literals: list[str] | None = None) -> None:
        """Start with the literals to replace (a speaker name, an owner's name)."""
        self.literals = sorted((v for v in literals or [] if v), key=len, reverse=True)
        self.macs: dict[str, str] = {}
        self.bare: dict[str, str] = {}
        self.serials: dict[str, str] = {}
        self.v4: dict[str, str] = {}
        self.v6: dict[str, str] = {}

    def learn(self, text: str) -> None:
        """Note every MAC and device id in text, so their bare forms go wherever they turn up."""
        for match in MAC.finditer(text):
            self._mac(match.group(0))
        for device in DEVICE_ID.findall(text):
            if re.fullmatch(r"[0-9A-Fa-f]{12}", device):
                self._mac(":".join(device[i:i + 2] for i in range(0, 12, 2)))
            else:
                self.literals = sorted({*self.literals, device}, key=len, reverse=True)

    def _mac(self, mac: str) -> str:
        key = re.sub(r"[:-]", "", mac).lower()
        if key not in self.macs:
            number = len(self.macs) + 1
            if number > MAX_MACS:
                msg = "more than 255 MAC addresses to redact"
                raise ReportError(msg)
            self.macs[key] = f"{PLACEHOLDER_MAC}{number:02x}"
            self.bare[key] = f"0200000000{number:02x}"
            self.bare[key[6:]] = f"0000{number:02x}"
        return self.macs[key]

    def scrub(self, text: str) -> str:
        """Return text with every identifier replaced."""
        for literal in self.literals:
            text = text.replace(literal, "<redacted>")
        text = MAC.sub(lambda m: self._mac(m.group(0)), text)
        if self.bare:
            bare = re.compile(r"(?<![0-9A-Fa-f])(" + "|".join(sorted(self.bare, key=len, reverse=True)) + r")(?![0-9A-Fa-f])", re.IGNORECASE)
            text = bare.sub(lambda m: self.bare[m.group(1).lower()], text)
        text = SERIAL.sub(self._serial, text)
        text = IPV4.sub(self._ipv4, text)
        return IPV6.sub(self._ipv6, text)

    def _serial(self, match: re.Match) -> str:
        value = match.group(0)
        if value == PLACEHOLDER_SERIAL:
            return value
        if value not in self.serials:
            self.serials[value] = f"SERIAL{len(self.serials):010d}A"
        return self.serials[value]

    def _ipv4(self, match: re.Match) -> str:
        value = match.group(0)
        try:
            address = ipaddress.IPv4Address(value)
        except ValueError:
            return value  # a version number or a time, not an address
        if any(address in net for net in KEPT_V4):
            return value  # loopback, link-local, a documentation address, multicast, broadcast or a netmask
        if value not in self.v4:
            number = len(self.v4) + 1
            if number > MAX_V4:
                msg = "more than 254 IPv4 addresses to redact"
                raise ReportError(msg)
            self.v4[value] = f"192.0.2.{number}"
        return self.v4[value]

    def _ipv6(self, match: re.Match) -> str:
        value = match.group(0)
        try:
            address = ipaddress.IPv6Address(value)
        except ValueError:
            return value  # a time, a log field, not an address
        if address.is_loopback or address.is_unspecified or address in ipaddress.ip_network("2001:db8::/32") or value.lower() == "fe80::":
            return value
        key = address.compressed
        if key not in self.v6:
            prefix = "fe80::" if address.is_link_local else "2001:db8::"
            self.v6[key] = f"{prefix}{len(self.v6) + 1:x}"
        return self.v6[key]


# --- the support archive ------------------------------------------------------------------


def read_bundle(path: Path) -> dict[str, str]:
    """Return the files of a support archive (the zip, or a directory it was unpacked into) by name."""
    files = {}
    if path.is_dir():
        for item in sorted(path.rglob("*")):
            if item.is_file():
                files[item.relative_to(path).as_posix()] = item.read_text(errors="replace")
    else:
        with zipfile.ZipFile(path) as archive:
            for info in archive.infolist():
                if not info.is_dir():
                    files[info.filename] = archive.read(info).decode(errors="replace")
    if "debug.txt" not in files:
        msg = f"{path} is not a support archive (GET /api/debug?download=1): no debug.txt"
        raise ReportError(msg)
    return files


def debug_section(debug: str, title: str) -> str:
    """Return the body of one '== title ==' section of the plain-text bundle, or ''."""
    match = re.search(rf"^== {re.escape(title)} ==\n(.*?)(?=^== |\Z)", debug, re.MULTILINE | re.DOTALL)
    return match.group(1).rstrip() + "\n" if match else ""


def debug_field(debug: str, name: str) -> str:
    """Return the value of one 'name : value' line of the bundle's header, or ''."""
    match = re.search(rf"^{re.escape(name)}\s*:\s*(.*)$", debug, re.MULTILINE)
    return match.group(1).strip() if match else ""


def require(files: dict[str, str], name: str, what: str) -> str:
    """Return the archive's file name, or explain that the archive lacks what the report needs."""
    body = files.get(name, "")
    if not body.strip():
        msg = f"the support archive has no {name} for the {what} evidence; take it from the candidate itself"
        raise ReportError(msg)
    return body


def joined(parts: list[tuple[str, str]]) -> str:
    """Return each present part under a '--- name' line."""
    return "".join(f"--- {name}\n{body.rstrip()}\n" for name, body in parts if body.strip())


def pinned_wl18xx() -> dict[str, str]:
    """Return the image's pinned WiLink board configuration digests by file name."""
    pinned = {}
    for line in WL18XX_PINNED.read_text().splitlines():
        digest, name = line.split()
        pinned[name] = digest
    return pinned


def check_rf_config(conf: str) -> None:
    """Raise ReportError unless the WiLink loads a pinned board configuration and every image file is the pinned one."""
    pinned = pinned_wl18xx()
    loaded = re.search(r"^loaded\s*:\s*([0-9a-f]{64})$", conf, re.MULTILINE)
    if not loaded or loaded.group(1) not in pinned.values():
        msg = "the WiLink's loaded board configuration is not one of the pinned files (ADR 0047)"
        raise ReportError(msg)
    seen = {name: digest for digest, name in re.findall(r"^([0-9a-f]{64})  (wl18xx-conf\.bin\S+)$", conf, re.MULTILINE)}
    for name, digest in pinned.items():
        if seen.get(name) != digest:
            msg = f"the image's {name} is not the pinned board configuration (ADR 0047)"
            raise ReportError(msg)


def bundle_console(files: dict[str, str]) -> tuple[str, str]:
    """Return (source, text) of the previous boot's kernel console that ramoops kept, from the support archive."""
    names = sorted(name for name in files if name.startswith("last-boot/console-ramoops-") and files[name].strip())
    if not names:
        msg = ("the support archive has no previous-boot console (last-boot/console-ramoops-*): "
               "reboot the candidate warm (POST /api/reboot), then take the archive again")
        raise ReportError(msg)
    how = files.get("last-boot/how", "").strip() or "not recorded"
    source = (f"the candidate's previous-boot kernel console as ramoops kept it, support archive {', '.join(names)}; "
              f"that boot ended: {how}")
    return source, joined([(name, files[name]) for name in names])


def mounts_evidence(files: dict[str, str]) -> tuple[str, str]:
    """Return the mounts evidence as (source, text), or raise ReportError unless it shows the flash on /mnt/nv."""
    mounts = files.get("system/mounts", "")
    if mounts.strip():
        if not re.search(r"^ubi1:persistent_volume /mnt/nv ubifs ", mounts, re.MULTILINE):
            msg = "the mounts evidence does not show ubi1:persistent_volume on /mnt/nv, which persistent-storage passes on"
            raise ReportError(msg)
        return "support archive system/mounts, /proc/mounts", mounts
    # The last read-write mount of the volume, not un-mounted after it; the fallback's read-only
    # attempt logs ", R/O mode" and is un-mounted before the tmpfs goes over it.
    lines = [line.rstrip() for line in files.get("kernel.log", "").splitlines() if "(ubi1:0" in line]
    last = max((i for i, line in enumerate(lines) if line.endswith(UBIFS_MOUNTED)), default=None)
    if last is None:
        msg = ("the support archive has no system/mounts and its kernel.log shows no standing mount of "
               "ubi1:persistent_volume, which persistent-storage passes on; if the mount line has left the "
               "kernel ring buffer, reboot the candidate warm (POST /api/reboot), then take the archive again")
        raise ReportError(msg)
    if any(line.endswith(UBIFS_UNMOUNTED) for line in lines[last:]):
        msg = ("the support archive has no system/mounts and its kernel.log shows no standing mount of "
               "ubi1:persistent_volume, which persistent-storage passes on")
        raise ReportError(msg)
    if any(UBIFS_READ_ONLY in line for line in lines[last:]):
        msg = ("the support archive's kernel.log shows ubi1:persistent_volume switched to read-only mode after its "
               "mount, which persistent-storage does not pass on")
        raise ReportError(msg)
    try:
        disk = json.loads(files.get("health.json") or "{}")["disk"]
        path, total = disk["path"], disk["totalBytes"]
    except (ValueError, LookupError, TypeError):
        disk, path, total = {}, "", 0
    if not (isinstance(path, str) and (path == "/mnt/nv" or path.startswith("/mnt/nv/"))
            and isinstance(total, int) and total >= MIN_PERSISTENT_BYTES):
        msg = (f"the support archive has no system/mounts and its health.json disk ({path or 'none'}, {total} bytes) "
               "is not the flash on /mnt/nv; the volatile fallback is an 8 MiB tmpfs")
        raise ReportError(msg)
    return "support archive kernel.log and health.json; the archive has no system/mounts", joined([
        ("kernel.log UBIFS (ubi1:0)", "\n".join(lines)), ("health.json disk", json.dumps(disk, indent=2)),
    ])


def evidence_texts(model: str, files: dict[str, str], serial: tuple[str, str], version: str | None,
                   commit: str | None = None) -> dict[str, tuple[str, str]]:
    """Return each evidence of model as (source, text) from the support archive and the serial log's (source, text)."""
    debug = files["debug.txt"]
    variant = debug_field(debug, "variant")
    want = ra.MODELS[model]["device"]["variant"]
    if variant != want:
        msg = f"the support archive is from variant {variant or 'unknown'}, not the {model}'s {want}"
        raise ReportError(msg)
    core = debug_field(debug, "core").split()
    if version is not None and (not core or core[0] != version):
        msg = f"the support archive's speaker runs SoundTap {core[0] if core else 'unknown'}, not the candidate {version}"
        raise ReportError(msg)
    if commit is not None:
        if not COMMIT.fullmatch(commit):
            msg = f"--commit '{commit}' is not a commit id (7 to 40 lower-case hex digits)"
            raise ReportError(msg)
        try:
            built = str(json.loads(files.get("version.json") or "{}").get("commit") or "")
        except (ValueError, AttributeError):
            built = ""
        built = built or (core[1] if len(core) > 1 else "")
        if not COMMIT.fullmatch(built) or not (built.startswith(commit) or commit.startswith(built)):
            msg = f"the support archive's speaker runs commit {built or 'unknown'}, not the candidate's {commit}"
            raise ReportError(msg)
    texts = {
        "serial_log": serial,
        "dmesg": ("support archive kernel.log, the kernel ring buffer", require(files, "kernel.log", "dmesg")),
        "soundtap_log": ("support archive logs/tmp/soundtap.log.0 and logs/tmp/soundtap.log", joined([
            ("logs/tmp/soundtap.log.0", files.get("logs/tmp/soundtap.log.0", "")),
            ("logs/tmp/soundtap.log", require(files, "logs/tmp/soundtap.log", "soundtap_log")),
        ])),
        "network": ("support archive debug.txt '== network ==' and system/net-*", joined([
            ("debug.txt network", debug_section(debug, "network")),
            ("/proc/net/dev", require(files, "system/net-dev", "network")),
            ("/proc/net/fib_trie", files.get("system/net-fib_trie", "")),
            ("/proc/net/wireless", files.get("system/net-wireless", "")),
        ])),
        "mounts": mounts_evidence(files),
    }
    if "rf_config" in ra.MODELS[model]["evidence"]:
        conf = require(files, "system/wl18xx-conf.txt", "rf_config")
        check_rf_config(conf)
        wilink = "\n".join(line for line in files["kernel.log"].splitlines() if "wlcore" in line or "wl18xx" in line)
        texts["rf_config"] = ("support archive system/wl18xx-conf.txt and the kernel's wlcore lines", joined([
            ("board configuration", conf), ("kernel.log wlcore", wilink),
        ]))
    return texts


# --- the results file ---------------------------------------------------------------------


def template(model: str, stu: Path) -> dict:
    """Return an empty results file for model against the candidate stu: every check, no verdicts."""
    found = ra.ASSET_VERSION.fullmatch(stu.name)
    names = ra.report_checks(model, found[1] if found else None)
    return {
        "model": model,
        "artifact": {"name": stu.name, "sha256": hw.sha256(stu)},
        "checks": {name: {"result": "", "date": "", "note": "", "hint": CHECK_HINTS[name]} for name in names},
    }


def passed_checks(results: dict, model: str, stu: Path, stu_sha: str) -> dict[str, str]:
    """Return the report's checks from a filled results file, or raise ReportError naming every check that did not pass.

    A check accepted with a known limit comes back in the form release_approval.py reads, never as "pass".
    """
    hw.require_exact_keys(results, {"model", "artifact", "checks"}, "results")
    if results["model"] != model:
        msg = f"the results file is for {results['model']}, not {model}"
        raise ReportError(msg)
    if results["artifact"] != {"name": stu.name, "sha256": stu_sha}:
        msg = f"the results file was filled for other bytes than {stu.name}"
        raise ReportError(msg)
    checks = results["checks"]
    found = ra.ASSET_VERSION.fullmatch(stu.name)
    names = ra.report_checks(model, found[1] if found else None)
    hw.require_exact_keys(checks, set(names), f"{model} results checks")
    problems, verdicts = [], {}
    for name in names:
        try:
            verdicts[name] = verdict(checks[name], model, name, found[1] if found else None)
        except ValueError as error:
            problems.append(str(error))
    if problems:
        raise ReportError(f"{model}: not every check passed:\n  " + "\n  ".join(problems))
    return verdicts


def verdict(entry: object, model: str, name: str, version: str | None) -> str:
    """Return what the report says of one filled check, or raise ValueError saying why it is no pass and no accepted limit."""
    if not isinstance(entry, dict) or not set(entry) <= ENTRY_KEYS or "result" not in entry:
        msg = f"{name}: needs result, date and note"
        raise ReportError(msg)
    result, date = entry["result"], entry.get("date", "")
    if result not in VERDICTS:
        msg = f"{name}: result {result!r} is not pass, accepted, fail or empty"
        raise ReportError(msg)
    if result not in {"pass", "accepted"}:
        msg = f"{name}: {result or 'not run'}"
        raise ReportError(msg)
    if not isinstance(date, str) or not DATE.fullmatch(date):
        when = "a pass needs the date it passed" if result == "pass" else "an accepted check needs the date it was accepted"
        msg = f"{name}: {when}, YYYY-MM-DD"
        raise ReportError(msg)
    ra.past_day(date, f"{name}: {'passed' if result == 'pass' else 'accepted'}")
    release, reason, risk = (entry.get(key) for key in ("release", "reason", "risk"))
    if result == "pass":
        if release or reason or risk:
            msg = f"{name}: a pass carries no release, reason or risk; a known limit is result accepted"
            raise ReportError(msg)
        return "pass"
    if not isinstance(release, str) or not release.strip():
        msg = f"{name}: an accepted check needs the release it was accepted for"
        raise ReportError(msg)
    problem = ra.limit_problem(reason, risk)
    if problem:
        msg = f"{name}: an accepted check: {problem}"
        raise ReportError(msg)
    accepted = f"accepted for {release.strip()}, {date}: {reason.strip().rstrip('.')}. Risk: {risk.strip()}"
    ra.accepted_check(accepted, model, name, version)
    return accepted


# --- build and check ----------------------------------------------------------------------


def build(args: argparse.Namespace) -> Path:
    """Write the model's report and evidence into args.out, validated as release_approval.py validates it."""
    model, stu, out = args.model, args.stu, args.out
    stu_sha = hw.sha256(stu)
    checks = passed_checks(hw.load_report(args.results), model, stu, stu_sha)
    match = RELEASE_DIR.fullmatch(out.resolve().name)
    version = match.group(1) if match else None
    files = read_bundle(args.bundle)
    if args.serial_log_from_bundle:
        serial = bundle_console(files)
    else:
        if not args.serial_log_source:
            msg = "--serial-log needs --serial-log-source, what the capture is"
            raise ReportError(msg)
        serial = (f"console capture: {args.serial_log_source}", args.serial_log.read_text(errors="replace"))
        if not serial[1].strip():
            msg = f"{args.serial_log} is empty"
            raise ReportError(msg)
    texts = evidence_texts(model, files, serial, version, args.commit)

    redactor = Redactor(args.redact)
    for text in (files["debug.txt"], files.get("version.json", ""), *(text for _source, text in texts.values())):
        redactor.learn(text)
    names = {what: f"hardware-{model}-{EVIDENCE_FILES[what]}" for what in texts}
    stamp = args.completed_at or datetime.datetime.now(datetime.UTC).strftime("%Y-%m-%dT%H:%M:%SZ")
    report_name = f"hardware-{model}.json"
    results_name = f"hardware-{model}-results.json"
    written = [report_name, results_name, *names.values()]
    out.mkdir(parents=True, exist_ok=True)
    existing = [name for name in written if (out / name).exists()]
    if existing and not args.replace:
        msg = f"{out} already holds {', '.join(existing)}; --replace overwrites them (never after the release is signed)"
        raise ReportError(msg)

    with tempfile.TemporaryDirectory() as temporary:
        stage = Path(temporary)
        evidence = {}
        for what, (source, text) in texts.items():
            path = stage / names[what]
            path.write_text(f"# {names[what]}: {source}\n" + redactor.scrub(text))
            evidence[what] = {"path": path.name, "sha256": hw.sha256(path)}
        report = {
            "schema_version": ra.SCHEMA_VERSION,
            "target": model,
            "completed_at": stamp,
            "artifact": {"name": stu.name, "sha256": stu_sha},
            "device": ra.MODELS[model]["device"],
            "checks": checks,
            "evidence": evidence,
        }
        (stage / report_name).write_text(json.dumps(report, indent=2) + "\n")
        notes = hw.load_report(args.results)
        for entry in notes["checks"].values():
            entry.pop("hint", None)
        (stage / results_name).write_text(redactor.scrub(json.dumps(notes, indent=2, ensure_ascii=False)) + "\n")
        ra.validate_report(stage / report_name, stu, stu_sha, model)
        release_gate.validate(model, "stu", "production", "promotion",
                              release_gate.Evidence(hardware=True, wla_rf_config="rf_config" in evidence))
        for name in written:
            shutil.copyfile(stage / name, out / name)
    return out / report_name


def check(stu: Path, reports: Path) -> tuple[list[str], list[ra.NotTested]]:
    """Return what keeps reports from the release approval for stu (each missing or failing model), and the checks accepted."""
    stu_sha = hw.sha256(stu)
    problems, limits = [], []
    for model in ra.MODELS:
        path = reports / f"hardware-{model}.json"
        if not path.is_file():
            problems.append(f"{model}: no {path.name}")
            continue
        try:
            limits += ra.validate_report(path, stu, stu_sha, model)
        except (OSError, ValueError) as error:
            problems.append(f"{model}: {error}")
    return problems, limits


def main() -> None:
    """Run the subcommand given on the command line."""
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    tpl = sub.add_parser("template", help="an empty results file for one model, every check listed")
    tpl.add_argument("--model", required=True, choices=sorted(ra.MODELS))
    tpl.add_argument("--stu", required=True, type=Path)
    tpl.add_argument("-o", "--output", type=Path)
    bld = sub.add_parser("build", help="write hardware-<model>.json and its evidence")
    bld.add_argument("--model", required=True, choices=sorted(ra.MODELS))
    bld.add_argument("--stu", required=True, type=Path)
    bld.add_argument("--results", required=True, type=Path)
    bld.add_argument("--bundle", required=True, type=Path, help="GET /api/debug?download=1 as saved, zip or unpacked")
    serial = bld.add_mutually_exclusive_group(required=True)
    serial.add_argument("--serial-log-from-bundle", action="store_true",
                        help="the serial log is the bundle's previous-boot kernel console (ramoops); take the bundle after a warm reboot")
    serial.add_argument("--serial-log", type=Path, help="a console capture, for whoever has a console")
    bld.add_argument("--serial-log-source", help="with --serial-log: where the capture comes from, written into its file")
    bld.add_argument("--out", required=True, type=Path, help="releases/vX.Y.Z")
    bld.add_argument("--redact", action="append", default=[], help="a literal to replace, such as the speaker's name; repeatable")
    bld.add_argument("--commit", help="the candidate's commit; the archive's speaker must run it")
    bld.add_argument("--completed-at", help="YYYY-MM-DDTHH:MM:SSZ, default now")
    bld.add_argument("--replace", action="store_true", help="overwrite this model's files in --out")
    chk = sub.add_parser("check", help="which models still keep the release approval back")
    chk.add_argument("--stu", required=True, type=Path)
    chk.add_argument("--reports", required=True, type=Path)
    args = parser.parse_args()
    try:
        if args.command == "template":
            text = json.dumps(template(args.model, args.stu), indent=2) + "\n"
            if args.output:
                args.output.write_text(text)
            else:
                sys.stdout.write(text)
        elif args.command == "build":
            print(f"HARDWARE REPORT OK: {build(args)}")
        else:
            problems, limits = check(args.stu, args.reports)
            if problems:
                raise SystemExit("HARDWARE REPORTS INCOMPLETE:\n  " + "\n  ".join(problems))
            if not limits:
                print(f"HARDWARE REPORTS OK: all four models pass on {args.stu.name}")
            else:
                print(f"HARDWARE REPORTS OK: all four models on {args.stu.name}, every check passed except "
                      f"{len(limits)} ACCEPTED with a known limit:")
                for limit in limits:
                    print(f"  ACCEPTED {limit.model} {limit.row}, accepted {limit.date}: {limit.reason} Risk: {limit.risk}")
    except (OSError, ValueError, json.JSONDecodeError, zipfile.BadZipFile) as error:
        msg = f"HARDWARE REPORT REJECT: {error}"
        raise SystemExit(msg) from error


if __name__ == "__main__":
    main()
