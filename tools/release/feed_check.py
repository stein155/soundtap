#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The first-install feeds name a published, signed SoundTap release.

A speaker still on Bose's software installs whatever `updates/soundtouch` on main names, and
Bose's updater checks only the length and the CRC32 the index states (ADR 0048: the first
install is unchanged). Whoever changes the index chooses the software. This check holds the
index to one release:

- every DEVICE of the supported and the untested models (ADR 0146) offers the same image;
- its URL is `https://github.com/<Repo>/releases/download/vX.Y.Z/SoundTap-X.Y.Z.stu`, or
  `os-vX.Y.Z/SoundTap-Core-X.Y.Z.stu` up to 0.1.0-alpha.22, with `Repo` from `internal/update`;
- LENGTH and CRC are those of the asset;
- `<asset>.sig` states kind core, profile production, version X.Y.Z and the asset's SHA-256,
  and its signature verifies with a key compiled into soundtapd (`release.PublicKey` or
  `release.ReservePublicKey`; the empty placeholder is skipped).

X.Y.Z may be an alpha, X.Y.Z-alpha.N (ADR 0140): a published GitHub prerelease is a release
the feed may name, signed like any other.

With --preview it checks the preview feed, `updates/soundtouch-preview` (ADR 0133), the same
way: its devices are the preview models, and its image is that release's preview package,
`SoundTap-X.Y.Z-preview.stu` (`SoundTap-Core-X.Y.Z-preview.stu` up to 0.1.0-alpha.22), the
only one a Preview board installs from, with a .sig of its own. Neither feed may list a device
of the other: the installer in the main package refuses a Preview board, and a supported or
untested model has no business in the preview feed. Up to LAST_WITHOUT_UNTESTED the untested
models were previews, and the feeds of those releases, the two files on main among them, are
held to that.

    feed_check.py <index> [--preview] [--assets DIR]

Without --assets it downloads the asset and its .sig from the URL the index names, which
works only for a published release, and asks GitHub that the release is not a draft and not
withdrawn (RELEASING.md); CI runs it so. With --assets it reads `<FILENAME>` and
`<FILENAME>.sig` from DIR and touches no network (dry-run.sh, the tests). Needs openssl with
ed25519. Exit 0 when the index passes, 1 with the reasons otherwise.
"""
import argparse
import base64
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
import urllib.request
import xml.etree.ElementTree as ET
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "tools/release"))
from mock_update_server import MODELS, PREVIEW_MODELS, UNTESTED_MODELS  # noqa: E402

HOST = "https://github.com"
VERSION = r"\d{1,9}\.\d{1,9}\.\d{1,9}(?:-alpha\.[1-9]\d{0,8})?"  # release.Version
# The last release whose package refuses the untested models (ADR 0146). Raise it, with "after" in
# docs/installer/versions.json, when a release goes out without them before this lands.
LAST_WITHOUT_UNTESTED = "0.1.0-alpha.46"
SIG_MAX = 1024  # release.SigMax
# An ed25519 public key in DER: this fixed prefix and the 32 raw bytes.
DER_PREFIX = bytes.fromhex("302a300506032b6570032100")
WITHDRAWN = "Withdrawn:"  # update.WithdrawnMarker
ED25519_KEY_SIZE = 32


class FeedError(Exception):
    """The index names no release the speakers can trust."""


def go_const(path: str | Path, name: str) -> str:
    """Return the value of the string constant name in the Go file at path."""
    m = re.search(rf'^const {name} = "(.*)"$', Path(path).read_text(), re.MULTILINE)
    if not m:
        msg = f"{path} has no const {name}"
        raise FeedError(msg)
    return m.group(1)


def release_keys(root: Path = ROOT) -> list[str]:
    """Return the keys soundtapd verifies with, without the empty placeholder."""
    go = root / "app/internal/release/release.go"
    keys = [go_const(go, "PublicKey"), go_const(go, "ReservePublicKey")]
    keys = [k for k in keys if k.strip()]
    for k in keys:
        try:
            raw = base64.b64decode(k, validate=True)
        except ValueError:
            raw = b""
        if len(raw) != ED25519_KEY_SIZE:
            msg = f"release.go holds a key that is not an ed25519 key: {k!r}"
            raise FeedError(msg)
    return keys


def version_key(version: str) -> tuple[float, ...]:
    """Return what sorts VERSION strings: X.Y.Z-alpha.N comes before X.Y.Z."""
    core, _, alpha = version.partition("-alpha.")
    return (*map(int, core.split(".")), int(alpha) if alpha else float("inf"))


def feed_devices(version: str) -> tuple[set[str], set[str]]:
    """Return the device ids release version lists in its ordinary feed and in its preview feed."""
    ordinary, previews = {i for i, _ in MODELS}, {i for i, _ in PREVIEW_MODELS}
    if version_key(version) <= version_key(LAST_WITHOUT_UNTESTED):
        untested = {i for i, _ in UNTESTED_MODELS}
        return ordinary - untested, previews | untested
    return ordinary, previews


def read_index(path: str | Path, repo: str, *, preview: bool = False) -> tuple[str, str, str, int, int]:
    """Return the one image the index offers: (url, version, filename, length, crc).

    preview: the preview feed, for the preview models and the preview package.
    """
    try:
        root = ET.parse(path).getroot()
    except ET.ParseError as e:
        msg = f"{path} does not parse: {e}"
        raise FeedError(msg) from e
    if root.tag != "INDEX":
        msg = f"{path} is not an INDEX"
        raise FeedError(msg)
    offers, ids = set(), set()
    for device in root.findall("DEVICE"):
        ids.add(device.get("ID"))
        releases = device.findall("HARDWARE/RELEASE")
        images = device.findall("HARDWARE/RELEASE/IMAGE")
        if len(releases) != 1 or len(images) != 1:
            msg = f"DEVICE {device.get('ID')} offers {len(images)} images, not one"
            raise FeedError(msg)
        rel, img = releases[0], images[0]
        offers.add((rel.get("HTTPHOST"), rel.get("URLPATH"), img.get("FILENAME"),
                    img.get("LENGTH"), img.get("CRC")))
    if len(offers) != 1:
        msg = "the devices do not all offer the same image"
        raise FeedError(msg)
    host, urlpath, name, length, crc = offers.pop()
    m = re.fullmatch(rf"{re.escape(repo)}/releases/download/(os-)?v({VERSION})", urlpath or "")
    if host != HOST or not m:
        msg = f"the index points at {host}/{urlpath}, not a release of {repo} on {HOST}"
        raise FeedError(msg)
    version = m.group(2)
    supported, previews = feed_devices(version)
    if supported & previews:
        msg = f"devices {sorted(supported & previews)} are both supported and previews"
        raise FeedError(msg)
    want_ids, other, kind = (previews, supported, "preview") if preview else (supported, previews, "supported")
    if ids & other:
        msg = (
            f"the {kind} feed lists {'supported' if preview else 'preview'} devices "
                        f"{sorted(ids & other)}; each model is in one feed only"
        )
        raise FeedError(msg)
    if ids != want_ids:
        msg = f"the index of {version} lists devices {sorted(ids)}, not the {kind} {sorted(want_ids)}"
        raise FeedError(msg)
    # Old os-v feeds require the original filename for compatibility.
    want_name = f"SoundTap-{'Core-' if m.group(1) else ''}{version}{'-preview' if preview else ''}.stu"
    if name != want_name:
        msg = f"the index names {name}, not {want_name}"
        raise FeedError(msg)
    try:
        length = int(length)
        crc = int(crc, 16)
    except (TypeError, ValueError):
        msg = "the index has no numeric LENGTH and CRC"
        raise FeedError(msg) from None
    return f"{host}/{urlpath}/{name}", version, name, length, crc


def verify_ed25519(keys: list[str], message: bytes, signature: bytes) -> bool:
    """Return whether one of keys (base64 raw ed25519) signed message, checked by openssl."""
    with tempfile.TemporaryDirectory() as tmp_name:
        tmp = Path(tmp_name)
        (tmp / "message").write_bytes(message)
        (tmp / "signature").write_bytes(signature)
        for key in keys:
            der = base64.b64encode(DER_PREFIX + base64.b64decode(key)).decode()
            (tmp / "pub.pem").write_text(f"-----BEGIN PUBLIC KEY-----\n{der}\n-----END PUBLIC KEY-----\n")
            done = subprocess.run(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", str(tmp / "pub.pem"),
                                   "-rawin", "-in", str(tmp / "message"),
                                   "-sigfile", str(tmp / "signature")], check=False, capture_output=True)
            if done.returncode == 0:
                return True
    return False


def check_signature(sig_text: str, version: str, data: bytes, keys: list[str]) -> None:
    """Check that the .sig is the production statement (kind=core) for version over data, signed by a key."""
    if len(sig_text) > SIG_MAX:
        msg = "the .sig is too long to be a statement"
        raise FeedError(msg)
    line = sig_text.removesuffix("\n").removesuffix("\r")
    statement = (f"soundtap-package v1 kind=core profile=production version={version} "
                 f"sha256={hashlib.sha256(data).hexdigest()}")
    m = re.fullmatch(re.escape(statement) + r" sig=([A-Za-z0-9+/]{86}==)", line)
    if not m:
        stated = line.split(" sig=", 1)[0]
        msg = f"the .sig states '{stated}'; the feed's asset needs '{statement}'"
        raise FeedError(msg)
    if not keys:
        msg = "release.go holds no release key"
        raise FeedError(msg)
    if not verify_ed25519(keys, statement.encode(), base64.b64decode(m.group(1))):
        msg = "the .sig does not verify with the release keys compiled into soundtapd"
        raise FeedError(msg)


def fetch(url: str, limit: int) -> bytes:
    """GET url, at most limit bytes."""
    req = urllib.request.Request(url, headers={"User-Agent": "soundtap-feed-check"})
    # Anonymous API calls share a rate limit per runner address and fail with 403 there.
    if url.startswith("https://api.github.com/") and os.environ.get("GITHUB_TOKEN"):
        req.add_header("Authorization", f"Bearer {os.environ['GITHUB_TOKEN']}")
    with urllib.request.urlopen(req, timeout=120) as r:
        body = r.read(limit + 1)
    if len(body) > limit:
        msg = f"{url} is larger than {limit} bytes"
        raise FeedError(msg)
    return body


def check_published(repo: str, tag: str) -> None:
    """Check that GitHub has tag as a published release that is not withdrawn."""
    rel = json.loads(fetch(f"https://api.github.com/repos/{repo}/releases/tags/{tag}", 1 << 20))
    if rel.get("draft"):
        msg = f"{tag} is a draft"
        raise FeedError(msg)
    if any(line.startswith(WITHDRAWN) for line in (rel.get("body") or "").split("\n")):
        msg = f"{tag} is withdrawn"
        raise FeedError(msg)


def check(index: str | Path, assets: str | Path | None = None, root: Path = ROOT, *,
          preview: bool = False) -> tuple[str, str]:
    """Raise FeedError unless the index names a release the speakers can trust."""
    repo = go_const(root / "app/internal/update/update.go", "Repo")
    keys = release_keys(root)
    url, version, name, length, crc = read_index(index, repo, preview=preview)
    if assets is None:
        check_published(repo, url.split("/")[-2])
        data = fetch(url, length)
        sig = fetch(url + ".sig", SIG_MAX).decode("utf-8", "replace")
    else:
        asset = Path(assets) / name
        if not asset.is_file():
            msg = f"no {name} in {assets}"
            raise FeedError(msg)
        data = asset.read_bytes()
        sig_path = Path(assets) / f"{name}.sig"
        if not sig_path.is_file():
            msg = f"no {name}.sig in {assets}"
            raise FeedError(msg)
        sig = sig_path.read_bytes()[:SIG_MAX + 1].decode("utf-8", "replace")
    if len(data) != length:
        msg = f"the index says {length} bytes; {name} has {len(data)}"
        raise FeedError(msg)
    if zlib.crc32(data) != crc:
        msg = f"the index's CRC 0x{crc:08x} is not {name}'s 0x{zlib.crc32(data):08x}"
        raise FeedError(msg)
    check_signature(sig, version, data, keys)
    return url, version


def main(argv: list[str]) -> int:
    """Check the index given in argv and return the exit code."""
    ap = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    ap.add_argument("index")
    ap.add_argument("--assets", help="read the asset and its .sig from here instead of downloading")
    ap.add_argument("--preview", action="store_true",
                    help="the preview feed: the preview models and the preview package (ADR 0133)")
    args = ap.parse_args(argv)
    try:
        url, version = check(args.index, args.assets, preview=args.preview)
    except (FeedError, OSError, ValueError) as e:
        print(f"feed_check.py: {e}", file=sys.stderr)
        return 1
    what = "preview package" if args.preview else "feed"
    print(f"{what} OK: SoundTap {version}, {url}, signed with a compiled release key")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
