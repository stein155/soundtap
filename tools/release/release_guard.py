#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Refuse a release that GitHub would refuse or that would meet a stranded draft (RELEASING.md).

    release_guard.py <tag>

Run in a checkout, with GH_TOKEN, GITHUB_REPOSITORY and GITHUB_SHA set, by release-all.yml's
preflight and again by release.yml right before it creates the draft. It refuses when:

- a draft release for <tag> exists, left by a run that stopped before its publish. It says
  which draft (ID, page, target, whether both signature files are on it) and deletes nothing:
  signed files may already be on a speaker, so whether to drop that draft or raise the version
  is the maintainer's call. Drafts are listed only to a token that can write contents.
- GITHUB_SHA's .github/workflows differ from main's: GitHub refuses a release on such a
  commit to the Actions token (HTTP 403), as it did on a rerun for v0.1.0-alpha.36.

On success it prints main's commit.
"""
import json
import os
import subprocess
import sys


class RefusedError(Exception):
    """The release must not go ahead, or the facts to decide it could not be read."""


def run(*args: str) -> str:
    """Run a command and return its output; raise RefusedError when it fails."""
    done = subprocess.run(args, check=False, capture_output=True, text=True)
    if done.returncode != 0:
        msg = f"{' '.join(args)}: {done.stderr.strip() or f'exit {done.returncode}'}"
        raise RefusedError(msg)
    return done.stdout


def releases(repo: str) -> list[dict]:
    """Return every release of repo, drafts included, from all pages of the API."""
    out = run("gh", "api", "--paginate", f"repos/{repo}/releases?per_page=100").strip()
    # --paginate prints one JSON array per page, back to back.
    found, decoder, at = [], json.JSONDecoder(), 0
    while at < len(out):
        page, at = decoder.raw_decode(out, at)
        found += page
        while out[at:at + 1].isspace():
            at += 1
    return found


def drafts(repo: str, tag: str) -> list[str]:
    """Return a line for each draft release of tag."""
    version = tag.removeprefix("v")
    sigs = {f"SoundTap-{version}.stu.sig", f"SoundTap-{version}-preview.stu.sig"}
    lines = []
    for rel in releases(repo):
        if rel.get("draft") and rel.get("tag_name") == tag:
            names = {asset["name"] for asset in rel.get("assets", [])}
            signed = "both present" if sigs <= names else "not both present"
            lines.append(f"draft {rel['id']} for {tag}: {rel['html_url']}, "
                         f"target {rel['target_commitish']}, signature files {signed}")
    return lines


def main_commit() -> str:
    """Fetch main and return its commit."""
    run("git", "fetch", "-q", "--no-tags", "origin", "main")
    return run("git", "rev-parse", "FETCH_HEAD").strip()


def workflows(rev: str) -> str:
    """Return the git tree of rev's .github/workflows."""
    return run("git", "rev-parse", f"{rev}:.github/workflows").strip()


def check(repo: str, sha: str, tag: str) -> str:
    """Return main's commit; raise RefusedError when the release must not go ahead."""
    found = drafts(repo, tag)
    if found:
        msg = ("\n".join(found) + f"\na draft for {tag} exists and this run deletes nothing. If its "
               "signed files may have reached a speaker, raise os/VERSION. Otherwise check that "
               f"draft is still the one you mean, delete it by its ID "
               f"(gh api -X DELETE repos/{repo}/releases/<id>), and dispatch Release all again")
        raise RefusedError(msg)
    main = main_commit()
    if workflows(sha) != workflows(main):
        msg = (f"the .github/workflows of {sha} differ from main's at {main}: GitHub refuses a "
               "release on that commit to the Actions token (HTTP 403). "
               "Dispatch Release all again on main")
        raise RefusedError(msg)
    return main


def main(argv: list[str]) -> int:
    """Check argv's tag and return the exit code."""
    if len(argv) != 1:
        print(__doc__, file=sys.stderr)
        return 2
    try:
        print(check(os.environ["GITHUB_REPOSITORY"], os.environ["GITHUB_SHA"], argv[0]))
    except (RefusedError, ValueError) as err:
        print(f"release_guard.py: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
