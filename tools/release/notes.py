#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Write the release notes for one SoundTap release (ADR 0140).

    notes.py 0.1.0 SoundTap-0.1.0.stu  <sha256> [previous-tag]
                 [--preview SoundTap-0.1.0-preview.stu <sha256>]

The notes say what the release is, how to install it, its checksum, and what changed since
the previous release, grouped from the commit subjects. The untested models (ADR 0146) are named
from docs/installer/versions.json, and never as tested ones.
"""
import argparse
import json
import re
import subprocess
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

VERSIONS = Path(__file__).resolve().parents[2] / "docs/installer/versions.json"

GROUPS = [
    ("Fixes", re.compile(r"^(fix|fixes|fixed)\b|\bfix(es)?\b", re.IGNORECASE)),
    ("Build and CI", re.compile(r"^(build|ci|deps?|chore)\b", re.IGNORECASE)),
    ("Documentation", re.compile(r"^docs?\b", re.IGNORECASE)),
]
OTHER = "Changes"


@dataclass(frozen=True)
class Release:
    """One release to write notes for.

    preview: (asset, sha256) of the preview package (ADR 0133), on the os lane.
    """

    version: str
    asset: str
    sha256: str
    preview: Sequence[str] | None = None


def group(subject: str) -> str:
    """Return the notes group a commit subject belongs in."""
    for name, rx in GROUPS:
        if rx.search(subject):
            return name
    return OTHER


def untested_models() -> list[str]:
    """Return the models the package installs on that nobody has run SoundTap on (ADR 0146)."""
    return [rule["model"] for rule in json.loads(VERSIONS.read_text()).get("untested", [])]


def changes(previous: str, paths: list[str]) -> list[str]:
    """Return the commit subjects since previous that touch paths; none without a previous tag."""
    if not previous:
        return []
    out = subprocess.run(
        ["git", "log", "--no-merges", "--format=%s", f"{previous}..HEAD", "--", *paths],
        check=True, capture_output=True, text=True,
    ).stdout
    return [s.strip() for s in out.splitlines() if s.strip()]


def render(release: Release, previous: str, subjects: list[str]) -> str:
    """Return the Markdown notes for release, with the changes since previous."""
    version, asset, sha256, preview = release.version, release.asset, release.sha256, release.preview
    title = f"SoundTap {version}"
    intro = ("One update for every supported speaker: the Bose SoundTouch 10, the SoundTouch 20 "
             "and the SoundTouch Wireless Link Adapter. It replaces the whole system on the "
             "speaker and restarts it once.")
    install = [
        f"1. Download **{asset}** and **{asset}.sig** below. The speaker refuses a package "
        "without its signature.",
        "2. Open the speaker's SoundTap page in a browser (`http://<speaker>/`), go to "
        "**Settings → Updates** and choose both files together.",
        "3. The speaker installs, restarts and comes back on the new version. Your settings stay.",
        "",
        "Still on Bose firmware? Follow "
        "[installing the universal package](../../blob/main/docs/owners/install.md).",
    ]
    if "-alpha." in version:
        # ADR 0140: published before the hardware approval of a release, as a prerelease.
        intro += ("\n\n**This is an alpha**, a prerelease: it is signed like a release but has not "
                  "passed the release's hardware tests on every model. Speakers on an alpha are "
                  "offered newer alphas and releases; speakers on a release are never offered an alpha.")
    lines = [f"## {title}", "", intro, "", "### Install", "", *install, ""]
    lines += ["### What changed", ""]
    if not previous:
        lines.append("The first SoundTap release in this numbering.")
    elif not subjects:
        lines.append(f"Nothing since {previous}.")
    else:
        by = {}
        for s in subjects:
            by.setdefault(group(s), []).append(s)
        for name in [OTHER] + [g for g, _ in GROUPS]:
            if by.get(name):
                lines += [f"**{name}**", "", *[f"- {s}" for s in by[name]], ""]
        lines.append(f"Compared with {previous}.")
    untested = untested_models()
    if untested:
        lines += ["", "### Models not tested yet", "",
                  f"**{asset}** also installs on these models, but nobody has run SoundTap on one yet, and "
                  "this release was not tested on them:", "",
                  *[f"- {model}" for model in untested], "",
                  "The installers ask for an extra confirmation. After the installation, open the speaker's page "
                  "or the SoundTap app and answer whether sound and network work: SoundTap stays once you say "
                  "that they do. Without an answer within 24 hours, or without a network in the first hour after "
                  "switching on, the speaker goes back to the software it ran before."]
    if preview:
        lines += ["", "### Preview package", "",
                  f"**{preview[0]}** is the same release for the preview models (ADR 0133): models "
                  "whose SoundTap build is worked out from Bose's own software. Only it installs on them; the installers send a preview model to it after "
                  "their extra confirmation. On every other model it installs the same system as "
                  f"**{asset}**. It has its own **{preview[0]}.sig**."]
    lines += ["", "### Checksum", "", f"`{sha256}  {asset}`"]
    if preview:
        lines.append(f"`{preview[1]}  {preview[0]}`")
    lines.append("")
    return "\n".join(lines)


def main() -> None:
    """Print the notes for the release given on the command line."""
    p = argparse.ArgumentParser()
    p.add_argument("version")
    p.add_argument("asset")
    p.add_argument("sha256")
    p.add_argument("previous", nargs="?", default="")
    p.add_argument("--preview", nargs=2, metavar=("ASSET", "SHA256"))
    a = p.parse_args()
    release = Release(a.version, a.asset, a.sha256, preview=a.preview)
    print(render(release, a.previous, changes(a.previous, ["."])))


if __name__ == "__main__":
    main()
