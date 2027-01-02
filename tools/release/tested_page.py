#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Write docs/hardware/tested.md, the short overview of the release checklist with a tick per speaker.

The page is generated from the release checklist in docs/hardware/hardware-test.md, read with
release_approval.py's own parser and pass rules; never edit it by hand. Each checklist row gets
a plain title and a subject in TITLES below, keyed by the row's first column or its start. A row
without a title, or a title without a row, fails with the row named. A row that applies to no
speaker (every cell n/a) is left off the page. A cell the approval takes as passed but that says
its limit was not met and was accepted ("accepted on <date>" or "accepted by decision of <date>")
is not counted as passed; nor is a cell accepted for 1.0.0, release_approval.py's state "accepted".
The soak's memory row shows, for every speaker, the free memory it measured in hours 11 to 12 in
whole MiB, never a tick; with a cell accepted it gets a footnote under its table that names the
limits and the speakers that missed one. An accepted cell in any other row fails with the row
named, so that a limit is never hidden behind a mark.

    tested_page.py           write the page
    tested_page.py --check   exit 1 when the page is not what the checklist gives
"""

import math
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import release_approval as ra

ROOT = Path(__file__).resolve().parents[2]
PAGE = ROOT / "docs/hardware/tested.md"
RELEASE = "1.0.1"
MODELS = ("Wireless Link", "SoundTouch 10", "SoundTouch 20", "SoundTouch 300")  # the checklist's column order
MARK = {"passed": "✅", "open": "⬜", "not tested": "⬜", "n/a": "\N{EN DASH}"}
# Where a release's 12 hours ran on an earlier build, the memory footnote says so.
SOAK_BUILD = {"1.0.0": " The 12 hours ran on the last build before the group fix, not on this release's own package."}
MEMORY_KEY = "Release soak, memory..."  # the one row that may hold accepted cells; it shows its figures
ACCEPTED = re.compile(r"\baccepted (?:on|by (?:the )?decision of) \d{4}-\d{2}-\d{2}")

# Subject, then (the checklist row's first column, title) per row, in page order. A key that ends
# in "..." matches every row that starts with the rest of it; any other key matches one row exactly.
TITLES = (
    ("Installing and updating", (
        ("Install from stock (update feed)...", "Install over Bose's own software"),
        ("Install from stock with progress...", "Install progress moves during the download"),
        ("Back to Bose...", "Back to Bose's software and back, settings kept"),
        ("Update over the web UI...", "Update five times through the web page"),
        ("10 install+reboot cycles...", "Ten updates in a row, each confirmed after a good restart"),
        ("BCO flash...", "Front-panel processor gets SoundTap's firmware"),
    )),
    ("Recovery and start-up", (
        ("Rollback after 4 unconfirmed boots...", "Falls back to the old version after failed starts"),
        ("A new slot kept through 3 power cuts...", "New version survives three power cuts while on trial"),
        ("On a NAND boot with the watchdog armed...", "Safety timer against a hung start-up is on"),
        ("DDR data ratios...", "Memory settings match the chip; memory test passes"),
        ("U-Boot never waits at its console (...", "Start-up is set to skip the service console"),
        ("U-Boot never waits at its console, with the remote...", "A remote key held at restart: starts normally"),
    )),
    ("Carried over from Bose's software", (
        ("Wi-Fi take-over from stock...", "Keeps the Wi-Fi network set in Bose's software"),
        ("Radio Browser preset take-over...", "Keeps Bose's Radio Browser presets in their slots"),
        ("Presets taken over from stock...", "Kept TuneIn presets show their station logos"),
        ("Standby clock take-over...", "Keeps Bose's standby clock settings"),
    )),
    ("Wi-Fi and network", (
        ("Wi-Fi through soundtapd's manager...", "Joins Wi-Fi, falls back, opens setup network when needed"),
        ("Setup network", "Set up Wi-Fi through the speaker's own network"),
        ("Avahi boot and discovery...", "Speaker shows up on the network and in the app"),
        ("Speaker list through a late mDNS answer...", "Speakers list each other even when one answers late"),
        ("Rename through...", "Other apps see a new name without a restart"),
        ("ST20 static eth0...", "Wired network allowed after a firewall start-up error"),
    )),
    ("Privacy and security", (
        ("Production filter...", "Only home-network devices can reach the speaker"),
        ("Support bundle from a Wi-Fi speaker...", "Support file leaves out device hardware addresses"),
    )),
    ("Sound sources", (
        ("TuneIn", "TuneIn radio plays"),
        ("Spotify", "Spotify plays"),
        ("Spotify discovery evidence...", "Speaker announces itself to Spotify after install"),
        ("AirPlay (via Music Assistant)", "AirPlay plays, through Music Assistant"),
        ("AUX, picked by hand...", "AUX input plays when picked by hand"),
        ("DLNA", "Plays music from a home media server (DLNA)"),
        ("Browse an empty DLNA container...", "Browsing an empty media server folder works"),
        ("Play a DLNA folder...", "Media server tracks show their length; seeking works"),
        ("Play three DLNA tracks...", "Media server tracks play back to back without dropouts"),
        ("Play an MP3 podcast episode...", "Long podcast episode seeks quickly near its end"),
        ("Play the newest episode of a show hosted by Acast...", "Podcast episodes hosted by Acast play"),
        ("Play a Spotify podcast episode...", "Hour-long Spotify podcast plays and seeks without gaps"),
        ("A stream URL of the owner's own...", "A station from your own home server plays"),
        ("URL notifications during playback...", "Notification sounds play; a bad link fails safely"),
    )),
    ("Bluetooth", (
        ("Bluetooth", "Bluetooth plays"),
        ("Bluetooth to Spotify...", "Bluetooth to Spotify and back without pops"),
    )),
    ("Switching sources", (
        ("Switch to AirPlay, Spotify or Bluetooth...", "Switching sources from the app or phone, no click"),
        ("Source switch without an app (ADR 0138), by ear...", "Switching sources with the speaker's keys, no pops"),
        ("Source switch without an app (ADR 0138), log and phone...",
         "Phone takes over cleanly; its notification sounds stay out"),
        ("Rapid switches...", "Fast key presses end on the last one pressed"),
        ("Listening by ear: no click...", "No click between sources at low volume, by ear"),
    )),
    ("Multiroom", (
        ("Multiroom leader", "Leads a multiroom group"),
        ("Multiroom follower", "Follows another speaker in a group"),
        ("Follower moves on before the leader knows it...", "Old group drops a speaker that moved on"),
        ("Multiroom on the FLAC stream...", "Group playback stays steady on the lossless stream"),
        ("snapserver restarted...", "Follower plays again after ten group server restarts"),
    )),
    ("Approving a request on the speaker", (
        ("Confirmation on the speaker: volume held 5 s...", "Holding volume changes volume, does not approve"),
        ("Confirmation on the speaker: a short press...", "A short key press does not approve"),
        ("Confirmation on the speaker: a key held 2 s...", "Holding a key 2 seconds approves, nothing else"),
        ("Confirmation on the speaker: the IR remote...", "Remote cannot approve on speakers with keys"),
        ("Confirmation on the speaker: read the `producer`...", "Log names the source of a remote approval"),
        ("Confirmation on the speaker: a second request...", "A newer request replaces the waiting one"),
    )),
    ("Display", (
        ("ST20 display during an install from stock...", "Bose's update screen shows during the install"),
        ("ST20 panel during the BCO replacement...", "Display shows progress during the front-panel update"),
        ("ST20 boot frame...", "Start-up screen flows without going dark"),
        ("ST20 panel screens (...", "Display screens look smooth and correct"),
        ("ST20 panel screens, log...", "Display screens leave no errors in the log"),
    )),
    ("Reliability", (
        ("Standby and wake", "Goes to standby and wakes up again"),
        ("Reboot loop...", "Twenty restarts and five updates in a row"),
        ("20 warm reboots...", "Twenty restarts, each back within a minute"),
        ("Memory in the short tests...", "Memory holds in standby after the tests"),
        ("Radio stall...", "Radio shows buffering during a network cut, then resumes"),
        ("Listening by ear in daily use...", "Playback sounds fine in daily use"),
    )),
)


def match(text: str, titles: tuple = TITLES, cells: dict | None = None) -> dict[str, list[str]]:
    """Map each key in titles to the states of its one checklist row; raise ValueError on a gap.

    Given a dict as cells, also put each key's cells in it.
    """
    rows, texts = {}, {}
    for line in ra.checklist_rows(text):
        row, *values = ra.cells(line)
        if len(values) != len(MODELS) or row in rows:
            msg = f"checklist row '{row[:80]}' has {len(values)} model cells or appears twice"
            raise ValueError(msg)
        texts[row] = values
        rows[row] = ["accepted" if state == "passed" and ACCEPTED.search(cell) else state
                     for cell, state in zip(values, ra.row_states(values, row), strict=True)]
    keys = [key for _, entries in titles for key, _ in entries]
    names = [title for _, entries in titles for _, title in entries]
    errors = [f"title '{n}' is used twice" for n in sorted(set(names)) if names.count(n) > 1]
    errors += [f"key '{k}' is listed twice" for k in sorted(set(keys)) if keys.count(k) > 1]
    found = {}
    for row, states in rows.items():
        hits = [k for k in keys if row == k or (k.endswith("...") and row.startswith(k[:-3]))]
        if not hits:
            errors.append(f"checklist row '{row[:80]}' has no title in tools/release/tested_page.py")
        elif len(hits) > 1:
            errors.append(f"checklist row '{row[:80]}' matches the keys " + ", ".join(f"'{k}'" for k in hits))
        elif hits[0] in found:
            errors.append(f"key '{hits[0]}' matches more than one checklist row, '{row[:80]}' among them")
        else:
            found[hits[0]] = states
            if cells is not None:
                cells[hits[0]] = texts[row]
    errors += [f"title for '{k}' matches no checklist row" for k in dict.fromkeys(keys) if k not in found]
    if errors:
        raise ValueError("\n".join(errors))
    return found


def memory_row(title: str, states: list[str], cells: list[str]) -> tuple[str, list[str]]:
    """Return the memory row's line and its footnote lines; raise ValueError when a cell lacks its figures."""
    shown, late = [], []
    for model, state, cell in zip(MODELS, states, cells, strict=True):
        figures = ra.memory_figures(cell) if state in ("passed", "accepted") else None
        if state in ("passed", "accepted") and figures is None:
            msg = f"checklist row '{MEMORY_KEY}' has no 'MiB free in hours 11 to 12' figure for the {model}"
            raise ValueError(msg)
        shown.append(f"{math.floor(figures['free'] + 0.5)} MiB" if figures else MARK[state])
        if state == "accepted":
            if figures["below"] > ra.BELOW_LIMIT or figures["fall"] <= ra.FALL_LIMIT:
                msg = f"checklist row '{MEMORY_KEY}' is accepted for the {model} for a limit the footnote does not name"
                raise ValueError(msg)
            late.append(f"{model} ({figures['fall']:.1f} MiB)")
    if not late:
        return f"| {title} | " + " | ".join(shown) + " |", []
    who = late[0] if len(late) == 1 else ", ".join(late[:-1]) + " and " + late[-1]
    note = (f"¹ Our limits: at least {ra.FREE_FLOOR:g} MiB free, a fall of at most {ra.FALL_LIMIT:g} MiB over the "
            f"last six hours, and at most {ra.BELOW_LIMIT:g} MiB less than in the first hours. {who} fell slightly "
            "more over the last six hours, so they are not counted as passed; we accepted that for this release. We "
            f"found no leak.{SOAK_BUILD.get(RELEASE, '')}")
    return f"| {title} ¹ | " + " | ".join(shown) + " |", ["", note]


def page(text: str, titles: tuple = TITLES) -> str:
    """Return the overview page for the checklist text; raise ValueError for an accepted cell it cannot show."""
    cells: dict[str, list[str]] = {}
    states = match(text, titles, cells)
    shown = [(subject, [(key, title) for key, title in entries if set(states[key]) != {"n/a"}])
             for subject, entries in titles]  # a row for no speaker shows nothing
    hidden = [key for _, entries in shown for key, _ in entries if "accepted" in states[key] and key != MEMORY_KEY]
    if hidden:
        raise ValueError("\n".join(f"checklist row '{key}' has an accepted cell, which the overview cannot show"
                                    for key in hidden))
    still_open = any(s in ("open", "not tested") for _, entries in shown for key, _ in entries for s in states[key])
    passed = [sum(s[i] == "passed" for s in states.values()) for i in range(len(MODELS))]
    accepted = [sum(s[i] == "accepted" for s in states.values()) for i in range(len(MODELS))]
    total = [sum(s[i] != "n/a" for s in states.values()) for i in range(len(MODELS))]
    counts = " · ".join(f"{m} {p} of {t}" + (f" ({a} accepted)" if a else "")
                        for m, p, a, t in zip(MODELS, passed, accepted, total, strict=True))
    legend = [f"{MARK['passed']} passed"] + ([f"{MARK['open']} still open"] if still_open else [])
    legend += [f"{MARK['n/a']} not tested on this speaker: it lacks the part, does not need the test, or the same "
               "software was tested on another speaker"]
    out = [
        f"# What we tested for {RELEASE}",
        "",
        "<!-- Generated by tools/release/tested_page.py from the release checklist. Do not edit. -->",
        "",
        "Every SoundTap release is tried on each speaker before it goes out. A tick means the test passed",
        f"on {RELEASE}, or on an earlier build whose code for that test has not changed since. How each",
        "test is done, with its evidence, is in the",
        "[release checklist](hardware-test.md#release-checklist-per-model).",
        "",
        " · ".join(legend),
        "",
        f"{'Passed so far' if still_open else 'Passed'}: {counts}.",
    ]
    for subject, entries in shown:
        # A section that applies to one speaker alone shows only that speaker's column.
        cols = [i for i in range(len(MODELS)) if any(states[key][i] != "n/a" for key, _ in entries)]
        cols = cols if len(cols) == 1 else list(range(len(MODELS)))
        heading = f"{subject} ({MODELS[cols[0]]} only)" if len(cols) == 1 else subject
        out += ["", f"## {heading}", "", "| Test | " + " | ".join(MODELS[i] for i in cols) + " |",
                "| --- |" + " :---: |" * len(cols)]
        notes = []
        for key, title in entries:
            if key == MEMORY_KEY:
                line, notes = memory_row(title, states[key], cells[key])
                out.append(line)
            else:
                out.append(f"| {title} | " + " | ".join(MARK[states[key][i]] for i in cols) + " |")
        out += notes
    return "\n".join(out) + "\n"


def main(argv: list[str]) -> int:
    """Write or check the page and return the exit code."""
    try:
        want = page(ra.CHECKLIST.read_text(encoding="utf-8"))
    except ValueError as error:
        print(f"tested_page.py: {error}", file=sys.stderr)
        return 1
    if argv[1:] == ["--check"]:
        if not PAGE.exists() or PAGE.read_text(encoding="utf-8") != want:
            print(f"{PAGE.relative_to(ROOT)} is out of date: run python3 tools/release/tested_page.py",
                  file=sys.stderr)
            return 1
        return 0
    if argv[1:]:
        print(__doc__, file=sys.stderr)
        return 2
    PAGE.write_text(want, encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
