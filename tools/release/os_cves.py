#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""List the known CVEs of the packages in SoundTap.

    os_cves.py output/os/sbom.cdx.json

Reads the CycloneDX SBOM `make legal-info` writes and asks the NVD API 2.0 for the CVEs of
each shipped package's CPE: every target package, plus the host packages in SHIPPED_HOST,
whose output goes onto the speaker, and the C library LIBC, which must be there. Other host packages only build the image. Shipped
packages without a CPE are listed as not checked. CVEs Buildroot marks as ignored for a
package (<PKG>_IGNORE_CVES, listed in the SBOM's `vulnerabilities`) are cleared and printed
apart.

NVD gives a CVE its CPEs only once it has analysed it, so a CVE it has not analysed yet never
matches a CPE, whatever its score. Each package is therefore also looked up by its name (the
CPE's product, or each name in KEYWORDS), and the CVEs found that NVD has not analysed yet, or
has deferred and will not analyse, count like the others: open at MIN_SCORE or more, by the score their CNA gave, or without a score, unless
cleared. A name also matches other products that mention it; those are cleared with a reason
too, except the kernel CNA's records, which are the kernel's. The kernel's are only counted: it
has thousands, judged by the kernel CNA's fix releases. Exits 1 when an open CVE scores
MIN_SCORE or more, 2 when the SBOM is empty or malformed or NVD cannot be read. Set
NVD_API_KEY for the faster rate limit.

NVD has outages: each lookup is retried for 7.5 minutes before NVD counts as unreadable.
With NVD_OUTAGE_WARNS=1 (the Build's alpha runs) an unreadable NVD prints a warning and exits
0 instead of 2, unless a CVE found before the outage already fails the check; the package
whose lookup failed and all packages after it are then not checked. Release builds leave it
unset and fail closed. Only the HTTP codes in RETRIED and network errors count as an outage:
any other HTTP error (a 400 for a malformed CPE, say) exits 2 either way.
"""
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from collections.abc import Callable
from pathlib import Path
from typing import TextIO

NVD = "https://services.nvd.nist.gov/rest/json/cves/2.0"
MIN_SCORE = 7.0
PAGE = 2000
# NVD allows 5 requests per 30 s without a key and 50 with one.
PAUSE = (0.7, 6.5)
METRICS = ("cvssMetricV40", "cvssMetricV31", "cvssMetricV30", "cvssMetricV2")
# Waits of 30, 60, 120 and 240 s: 7.5 minutes of outage per lookup. NVD's 503 spells run
# past the 2 minutes the old fixed 30 s waits covered.
ATTEMPTS = 5
BACKOFF = 30
# 520 to 524 are Cloudflare's, in front of NVD, when NVD behind it does not answer (522 most).
RETRIED = (403, 429, 500, 502, 503, 504, 520, 521, 522, 523, 524)
HTTP_NOT_FOUND = 404
ARGV_LENGTH = 2  # the program and the SBOM
# NVD's states for a CVE it has not analysed yet, or has deferred (it will not analyse it): such
# a CVE has no CPE configuration.
UNANALYSED = ("Received", "Awaiting Analysis", "Undergoing Analysis", "Deferred")
# The names NVD's CVE texts use where the CPE's product is not, or not the only, one.
KEYWORDS = {"linux_kernel": ("Linux kernel",), "dropbear_ssh": ("Dropbear",), "dbus": ("dbus", "D-Bus"),
            "libexpat": ("libexpat", "Expat")}
KERNEL = "linux_kernel"
# NVD's source id for the kernel CNA (cve@kernel.org). Its records are the kernel's alone; a
# name like "iw" or "bluez" still finds them, and the kernel line counts them already.
KERNEL_CNA = "416baaa9-dc9f-4396-8d5f-8c081fb06d67"


# Host packages whose output the STU installs: SPL and U-Boot, and the ST20's BCO image.
SHIPPED_HOST = ("soundtap-bootloaders", "soundtap-bco-app")
# The C library every program on the speaker links. It comes with the external toolchain, whose
# package names none, so `make sbom` adds it from the toolchain's own configuration.
LIBC = "musl"

# A JSON object as json.load returns it, and an NVD lookup: one page for a CPE from an index.
Json = dict[str, object]
Lookup = Callable[[str, int], Json | None]


class MalformedSbomError(ValueError):
    """The SBOM cannot be a real build's."""


class NvdUnreadableError(Exception):
    """NVD could not be read after the retries; count is the open serious CVEs found before."""

    def __init__(self, count: int) -> None:
        """Keep the count of serious CVEs found before NVD went away."""
        super().__init__(f"{count} open CVE(s) found before NVD went away")
        self.count = count


def shipped(sbom: object) -> list[Json]:
    """Return the components that end up on the speaker; raise ValueError when the SBOM cannot be a real build's."""
    comps = sbom.get("components") if isinstance(sbom, dict) else None
    if not isinstance(comps, list):
        msg = "SBOM has no components list"
        raise MalformedSbomError(msg)
    targets, hosts = [], {}
    for comp in comps:
        props = {p["name"]: p["value"] for p in comp.get("properties", [])}
        if props.get("BR_TYPE") == "target":
            targets.append(comp)
        elif props.get("BR_TYPE") == "host" and comp.get("name") in SHIPPED_HOST:
            hosts[comp["name"]] = comp
    if not targets:
        msg = "SBOM has no target packages"
        raise MalformedSbomError(msg)
    missing = [name for name in SHIPPED_HOST if name not in hosts]
    if missing:
        msg = f"SBOM lacks the shipped host packages {', '.join(missing)}"
        raise MalformedSbomError(msg)
    if not any(comp.get("name") == LIBC and comp.get("cpe") for comp in targets):
        msg = f"SBOM lacks the C library {LIBC} with a CPE"
        raise MalformedSbomError(msg)
    return targets + list(hosts.values())


def packages(sbom: Json) -> dict[str, tuple[str, str, str]]:
    """Return the shipped packages with a CPE, one per CPE: {cpe: (name, version, bom-ref)}."""
    found = {}
    for comp in shipped(sbom):
        if comp.get("cpe"):
            found.setdefault(comp["cpe"], (comp["name"], comp.get("version", ""), comp.get("bom-ref", comp["name"])))
    return found


def uncovered(sbom: Json) -> list[str]:
    """Return the shipped packages NVD cannot be asked about, because they have no CPE."""
    return sorted({comp["name"] for comp in shipped(sbom) if not comp.get("cpe")})


def cleared(sbom: Json) -> dict[str, set[str]]:
    """Return {package bom-ref: set of CVE ids} that Buildroot ignores for it."""
    out = {}
    for vuln in sbom.get("vulnerabilities", []):
        for ref in vuln.get("affects", []):
            out.setdefault(ref["ref"], set()).add(vuln["id"])
    return out


def score(cve: Json) -> float | None:
    """Return the CVE's base score, newest CVSS version first; None when NVD has not scored it yet."""
    metrics = cve.get("metrics", {})
    for key in METRICS:
        for metric in metrics.get(key, []):
            return float(metric["cvssData"]["baseScore"])
    return None


def serious(cve: Json) -> bool:
    """Return whether the CVE counts: an unscored CVE is undecided, so it counts until it is scored or waived."""
    s = score(cve)
    return s is None or s >= MIN_SCORE


def keywords(cpe: str) -> tuple[str, ...]:
    """Return the names to look the CPE's package up by in NVD's CVE texts."""
    product = cpe.split(":")[4]
    return KEYWORDS.get(product, (product,))


def unanalysed(cve: Json) -> bool:
    """Return whether NVD has not analysed the CVE (yet), so that no CPE of it is known."""
    return cve.get("vulnStatus") in UNANALYSED and not cve.get("configurations")


def fetch(query: str, start: int) -> Json | None:
    """Return one page of NVD's CVEs from start for a CPE, or for a name when query is no CPE; None when NVD does not know the CPE."""
    if query.startswith("cpe:"):
        params = urllib.parse.urlencode({"cpeName": query, "startIndex": start, "resultsPerPage": PAGE})
        # isVulnerable takes no value: only CVEs that make this CPE vulnerable, not ones it merely runs beside.
        params += "&isVulnerable"
    else:
        params = urllib.parse.urlencode({"keywordSearch": query, "startIndex": start, "resultsPerPage": PAGE})
        params += "&keywordExactMatch&noRejected"
    req = urllib.request.Request(f"{NVD}?{params}", headers={"User-Agent": "soundtap-os-cves"})
    key = os.environ.get("NVD_API_KEY")
    if key:
        req.add_header("apiKey", key)
    for attempt in range(ATTEMPTS):
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                return json.load(resp)
        except urllib.error.HTTPError as err:
            # NVD answers 404 for a CPE name it has never seen. That is not "no CVEs": a
            # CVE with a version range can still cover it, so the package is not checked.
            if err.code == HTTP_NOT_FOUND:
                return None
            if attempt == ATTEMPTS - 1 or err.code not in RETRIED:
                raise
        except (urllib.error.URLError, TimeoutError):
            if attempt == ATTEMPTS - 1:
                raise
        time.sleep(BACKOFF * 2**attempt)
    msg = "unreachable"
    raise AssertionError(msg)


def cves(cpe: str, get: Lookup = fetch, pause: float = 0.0) -> list[Json] | None:
    """Return every non-rejected CVE NVD lists for the CPE, paged; None when NVD does not know the CPE."""
    found, start = [], 0
    while True:
        page = get(cpe, start)
        if page is None:
            return None
        found += [v["cve"] for v in page.get("vulnerabilities", []) if v["cve"].get("vulnStatus") != "Rejected"]
        start += PAGE
        if start >= page.get("totalResults", 0):
            return found
        time.sleep(pause)


def check(sbom: Json, get: Lookup = fetch, pause: float = 0.0, out: TextIO = sys.stdout) -> int:
    """Print open and cleared CVEs per package; return the number of open ones at MIN_SCORE or above."""
    checked = packages(sbom)  # first: it refuses an SBOM that cannot be a real build's
    ignored = cleared(sbom)
    count = 0
    done, unknown = [], []
    print(f"{len(checked)} package(s) checked: {', '.join(sorted(n for n, _, _ in checked.values()))}", file=out)
    print(f"No CPE, not checked: {', '.join(uncovered(sbom)) or 'none'}", file=out)
    order = sorted(checked.items(), key=lambda kv: kv[1])
    for i, (cpe, (name, version, ref)) in enumerate(order):
        try:
            listed = cves(cpe, get, pause)
            named = {}
            for spelling in keywords(cpe):
                time.sleep(pause)
                named |= {c["id"]: c for c in cves(spelling, get, pause) or []}
        except (urllib.error.URLError, OSError) as err:
            if isinstance(err, urllib.error.HTTPError) and err.code not in RETRIED:
                raise
            print(f"NVD unreadable ({err}), not checked: {', '.join(f'{n} {v}' for _, (n, v, _) in order[i:])}", file=out)
            print(f"{count} open CVE(s) scoring {MIN_SCORE} or more, or not scored yet, before that", file=out)
            raise NvdUnreadableError(count) from err
        time.sleep(pause)
        known = {c["id"] for c in listed or []}
        waiting = [c for c in named.values() if unanalysed(c) and c["id"] not in known]
        if cpe.split(":")[4] != KERNEL:
            waiting = [c for c in waiting if c.get("sourceIdentifier") != KERNEL_CNA]
        else:
            print(f"{name} {version}: {len(waiting)} CVE(s) NVD has not analysed yet, judged by the kernel CNA's"
                  " fix releases, not counted", file=out)
            waiting = []
        if listed is None:
            unknown.append(f"{name} {version}")
            listed = []
        found = sorted(listed + waiting, key=lambda c: (-(score(c) if score(c) is not None else 99.0), c["id"]))
        mine = ignored.get(ref, set())
        open_ = [c for c in found if c["id"] not in mine]
        done += [(name, c["id"]) for c in found if c["id"] in mine]
        if not open_:
            continue
        print(f"{name} {version}: {len(open_)} open", file=out)
        for c in open_:
            s = score(c)
            note = "  not analysed by NVD yet" if unanalysed(c) else ""
            print(f"  {c['id']}  {'unscored' if s is None else f'{s:4.1f}'}{note}", file=out)
        count += sum(1 for c in open_ if serious(c))
    if done:
        print("Cleared by Buildroot:", file=out)
        for name, cve in done:
            print(f"  {name} {cve}", file=out)
    print(f"CPE unknown to NVD, not checked: {', '.join(unknown) or 'none'}", file=out)
    print(f"{count} open CVE(s) scoring {MIN_SCORE} or more, or not scored yet", file=out)
    return count


def main(argv: list[str]) -> int:
    """Check the SBOM named in argv and return the exit code."""
    if len(argv) != ARGV_LENGTH:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    with Path(argv[1]).open() as f:
        try:
            sbom = json.load(f)
            shipped(sbom)
        except ValueError as err:  # JSONDecodeError is one too
            print(f"SBOM: {err}", file=sys.stderr)
            return 2
    pause = PAUSE[0] if os.environ.get("NVD_API_KEY") else PAUSE[1]
    try:
        return 1 if check(sbom, pause=pause) else 0
    except NvdUnreadableError as outage:
        if outage.count:
            return 1
        err = outage.__cause__
        if os.environ.get("NVD_OUTAGE_WARNS") == "1":
            # A workflow command: GitHub shows it as an annotation on the run.
            print(f"::warning title=CVE check incomplete::NVD unreadable ({err}); not a release build, so the check passes unfinished")
            return 0
    except (urllib.error.URLError, OSError) as other:  # an HTTP error that is no outage
        err = other
    print(f"NVD: {err}", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
