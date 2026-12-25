#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Write the release notes for one SoundTap release (ADR 0140).

    notes.py 0.1.0 SoundTap-0.1.0.stu <sha256>
                 [--preview SoundTap-0.1.0-preview.stu <sha256>]

The notes say what the release is, which speakers it is for, how to update, its checksum, and
what changed: the release's own section of CHANGELOG.md, as written for owners, never the
commit subjects. The supported and the untested models (ADR 0146) are named from
docs/installer/versions.json, the one table of the models SoundTap installs on.
"""
import argparse
import json
import re
import sys
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import changelog

ROOT = Path(__file__).resolve().parents[2]
VERSIONS = ROOT / "docs/installer/versions.json"
# soundtapd and the installers skip a release whose notes have a line starting with this
# (RELEASING.md, Withdrawing a release); app/internal/update keeps the same marker.
WITHDRAWN = "Withdrawn:"


@dataclass(frozen=True)
class Release:
    """One release to write notes for.

    preview: (asset, sha256) of the preview package (ADR 0133), on the os lane.
    """

    version: str
    asset: str
    sha256: str
    preview: Sequence[str] | None = None


def models(kind: str) -> list[str]:
    """Return the models of one list of versions.json: supported, untested or preview."""
    return [rule["model"] for rule in json.loads(VERSIONS.read_text()).get(kind, [])]


def changes(version: str, text: str) -> str:
    """Return the CHANGELOG.md section of the version, its headings one level under the notes'.

    Raise ValueError when the section is missing or empty (changelog.py), or when one of its lines
    would withdraw the release it describes.
    """
    body = changelog.section(text, f"v{version}")
    if any(line.startswith(WITHDRAWN) for line in body.splitlines()):
        msg = f"a line of the v{version} section starts with {WITHDRAWN!r}, which withdraws the release"
        raise ValueError(msg)
    return re.sub(r"^### ", "#### ", body, flags=re.MULTILINE).strip()


def render(release: Release, changed: str) -> str:
    """Return the Markdown notes for release, with changed, its CHANGELOG.md section, as what changed."""
    version, asset, sha256, preview = release.version, release.asset, release.sha256, release.preview
    intro = ("One update for every supported speaker. It replaces the whole system on the speaker "
             "and restarts it once. Your settings stay.")
    if "-alpha." in version:
        # ADR 0140: published before the hardware approval of a release, as a prerelease.
        intro += ("\n\n**This is an alpha**, a prerelease: it is signed like a release but has not "
                  "passed the release's hardware tests on every model. Speakers on an alpha are "
                  "offered newer alphas and releases; speakers on a release are never offered an alpha.")
    update = [
        "Open the SoundTap app, or the speaker's own page in a browser (`http://<speaker>/`), and go "
        "to the speaker's **Settings → Connection and maintenance → Updates**. When this release is offered, tap "
        "**Update** and confirm once. The speaker downloads it, installs it and restarts by itself. "
        "This takes several minutes; keep the speaker plugged in.",
        "",
        "No update offered, or no internet on the speaker? Install the file yourself:",
        "",
        f"1. Download **{asset}** and **{asset}.sig** below. The speaker checks the file "
        "against its signature.",
        "2. On the Updates page choose **Other ways → Upload a file** and select both files together. "
        "The Android app sends you to the speaker's web page for this.",
        "3. Hold a button on the speaker when the page asks, then choose **Reboot into the new "
        "firmware** and hold it once more. The speaker comes back on the new version.",
        "",
        "Still on Bose firmware? Follow "
        "[installing the universal package](../../blob/main/docs/owners/install.md).",
    ]
    lines = [f"## SoundTap {version}", "", intro, "",
             "### Supported speakers", "", *[f"- Bose {model}" for model in models("supported")], "",
             "### How to update", "", *update, "",
             "### What changed", "", changed]
    untested = models("untested")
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
                  "whose SoundTap build is worked out from Bose's own software. Only it installs on them; the "
                  "installers send a preview model to it after their extra confirmation. On every other model it "
                  f"installs the same system as **{asset}**. It has its own **{preview[0]}.sig**."]
    lines += ["", "### Checksum", "", f"`{sha256}  {asset}`"]
    if preview:
        lines.append(f"`{preview[1]}  {preview[0]}`")
    lines.append("")
    return "\n".join(lines)


def main() -> int:
    """Print the notes for the release given on the command line."""
    p = argparse.ArgumentParser()
    p.add_argument("version")
    p.add_argument("asset")
    p.add_argument("sha256")
    p.add_argument("--preview", nargs=2, metavar=("ASSET", "SHA256"))
    a = p.parse_args()
    try:
        changed = changes(a.version, (ROOT / "CHANGELOG.md").read_text())
    except (OSError, ValueError) as error:
        print(f"notes.py: {error}", file=sys.stderr)
        return 1
    print(render(Release(a.version, a.asset, a.sha256, preview=a.preview), changed))
    return 0


if __name__ == "__main__":
    sys.exit(main())
