# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""A release's `.sig` (ADR 0048), checked the way soundtapd's release.Verify checks it.

    soundtap-package v1 kind=core profile=production version=0.1.0 sha256=<64 hex> sig=<base64>

The ed25519 check is RFC 8032's verification (section 5.1.7) in plain Python, so the tool
needs no crypto package and no OpenSSL with ed25519 (macOS ships LibreSSL). It only verifies:
nothing here holds or uses a private key.
"""

import base64
import hashlib
import re

# release.PublicKey and release.ReservePublicKey (app/internal/release/release.go); an empty
# one signs nothing. recovery/tests/test_install.py holds this copy to that file.
KEYS = ("3LMtYUZyymdQTtzj+5wUD8iFy8LioqDM2dHTUE25dUA=", "itqYsjU53D0jPcyKvjYTiF5gbc+8BKlcBBCGKgGHGXU=")
SIG_MAX = 1024  # release.SigMax
STATEMENT = re.compile(
    r"soundtap-package v1 kind=(?P<kind>core|app) profile=(?P<profile>production|alpha) "
    r"version=(?P<version>stock|\d{1,9}\.\d{1,9}\.\d{1,9}(?:-alpha\.[1-9]\d{0,8})?) "
    r"sha256=(?P<sha256>[0-9a-f]{64}) sig=(?P<sig>[A-Za-z0-9+/]{86}==)")

P = 2**255 - 19
L = 2**252 + 27742317777372353535851937790883648493
D = -121665 * pow(121666, -1, P) % P
SQRT_M1 = pow(2, (P - 1) // 4, P)


def _add(a: tuple, b: tuple) -> tuple:
    """Return a + b on the curve, in extended coordinates (X, Y, Z, T)."""
    x1, y1, z1, t1 = a
    x2, y2, z2, t2 = b
    pa, pb = (y1 - x1) * (y2 - x2) % P, (y1 + x1) * (y2 + x2) % P
    pc, pd = 2 * t1 * t2 * D % P, 2 * z1 * z2 % P
    e, f, g, h = pb - pa, pd - pc, pd + pc, pb + pa
    return (e * f % P, g * h % P, f * g % P, e * h % P)


def _mul(s: int, point: tuple) -> tuple:
    """Return s * point."""
    out = (0, 1, 1, 0)
    while s:
        if s & 1:
            out = _add(out, point)
        point = _add(point, point)
        s >>= 1
    return out


def _same(a: tuple, b: tuple) -> bool:
    """Return whether two points in extended coordinates are the same point."""
    return (a[0] * b[2] - b[0] * a[2]) % P == 0 and (a[1] * b[2] - b[1] * a[2]) % P == 0


def _point(raw: bytes) -> tuple | None:
    """Return the point a 32-byte encoding names, or None when it names none."""
    if len(raw) != 32:  # noqa: PLR2004
        return None
    y = int.from_bytes(raw, "little")
    sign, y = y >> 255, y & ((1 << 255) - 1)
    if y >= P:
        return None
    x2 = (y * y - 1) * pow(D * y * y + 1, -1, P) % P
    x = pow(x2, (P + 3) // 8, P)
    if (x * x - x2) % P:
        x = x * SQRT_M1 % P
    if (x * x - x2) % P or (x == 0 and sign):
        return None
    if x & 1 != sign:
        x = P - x
    return (x, y, 1, x * y % P)


BASE = _point((4 * pow(5, -1, P) % P).to_bytes(32, "little"))


def ed25519_ok(public: bytes, message: bytes, signature: bytes) -> bool:
    """Return whether signature is public's ed25519 signature of message."""
    if len(signature) != 64:  # noqa: PLR2004
        return False
    a, r = _point(public), _point(signature[:32])
    s = int.from_bytes(signature[32:], "little")
    if a is None or r is None or s >= L:
        return False
    h = int.from_bytes(hashlib.sha512(signature[:32] + public + message).digest(), "little") % L
    return _same(_mul(s, BASE), _add(r, _mul(h, a)))


def check(text: str, digest: str, keys: tuple[str, ...] | None = None) -> dict:
    """Return the statement's fields when text is a Core statement over digest signed by a key; raise ValueError otherwise."""
    line = text.removesuffix("\n").removesuffix("\r")
    found = STATEMENT.fullmatch(line) if len(text) <= SIG_MAX else None
    if found is None:
        msg = "the .sig is not a SoundTap package statement"
        raise ValueError(msg)
    if found["kind"] != "core":
        msg = f"the .sig is for a package of kind {found['kind']}, not a SoundTap .stu"
        raise ValueError(msg)
    if found["sha256"] != digest:
        msg = "the .sig names another file: its sha256 is not this .stu's"
        raise ValueError(msg)
    signed = line.split(" sig=", 1)[0].encode()
    signature = base64.b64decode(found["sig"])
    if not any(ed25519_ok(base64.b64decode(key), signed, signature) for key in (KEYS if keys is None else keys) if key):
        msg = "the .sig does not verify with SoundTap's release keys"
        raise ValueError(msg)
    return {k: found[k] for k in ("kind", "profile", "version", "sha256")}
