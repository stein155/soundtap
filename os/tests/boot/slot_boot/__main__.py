# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Boot every untested board from the NAND its simulated install left, and judge each start.

    python3 -m boot.slot_boot PACKAGE.stu EXPORTS [--must-fail old-recipe|kernel]

EXPORTS is the directory nandsim-install-test.sh filled (NANDSIM_EXPORT). Exits 1 when a board
does not do what ADR 0146 asks, or when a board or slot has no export to boot. --must-fail puts a known
fault on every chip and exits 0 only when each is found: the test tested.
"""
import argparse
import hashlib
import os
import shutil
import sys
import tempfile
import time
from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import NamedTuple

from . import machine, nand, slots, verdict

SLOTS = ("PING", "PONG")
ROOTFS_MTD = {"PING": "8", "PONG": "9"}
# Only a start that hangs takes this long: every wait ends at the line it is for, or at the first
# sign that the line will not come.
BOOT_SECONDS = 120
LINUX_SECONDS = 60


class Speaker(NamedTuple):
    """A board and the chip an install left on it, ready for its power."""

    board: slots.Board
    export: nand.Export
    uboot: Path
    chip: Path

    @property
    def installed(self) -> str:
        """The slot SoundTap was installed in."""
        return self.export.facts["installed"]

    @property
    def other(self) -> str:
        """The slot that ran before."""
        return self.export.facts["running"]

    @property
    def limit(self) -> int:
        """How many unconfirmed starts U-Boot allows, as the install set it."""
        entries, _flag, _at = slots.environment(self.export)
        return int(dict(entry.split(b"=", 1) for entry in entries)[b"bootlimit"])

    def power(self) -> machine.Machine:
        """Switch the speaker on."""
        return machine.Machine(self.uboot, self.chip, self.board.module, self.board.adc)

    def copy(self, work: Path, change: Callable[[nand.Export], None]) -> "Speaker":
        """Return this speaker with a chip of its own, changed."""
        chip = Path(shutil.copyfile(self.chip, work / "nand"))
        export = nand.Export(bytearray(self.export.data), self.export.facts)
        change(export)
        nand.update_image(self.export, export, chip)
        return self._replace(export=export, chip=chip)


def go(on: machine.Machine, starts: int = 1) -> str:
    """Wait until a kernel runs and return the console; stop at once when U-Boot starts more often than it should.

    That start is cut off the console, so what is judged is the one before it, which failed.
    """
    on.wait(lambda: verdict.STARTED in on.console() or on.console().count(verdict.BANNER) > starts, BOOT_SECONDS * starts)
    if (console := on.console()).count(verdict.BANNER) > starts:
        return console[:console.rfind(verdict.BANNER)].rstrip() + verdict.RESET
    if verdict.last_boot(on.console()).image == slots.STAND_IN_NAME:
        on.wait(lambda: verdict.STAND_IN_END in on.console(), LINUX_SECONDS)
    return on.console()


def named(what: str, problems: list[str], console: str, starts: int = 1) -> list[str]:
    """Return the problems with what was being done, and the end of the console once."""
    if verdict.RESET in console:
        problems = ["U-Boot started no kernel and reset itself", *problems]
    elif (count := console.count(verdict.BANNER)) != starts:
        problems = [*problems, f"U-Boot started {count} times, not {starts}"]
    if not problems:
        return []
    return [f"{what}: {problem}" for problem in problems] + ["console:\n" + "\n".join(console.splitlines()[-45:])]


def went_back(speaker: Speaker, console: str) -> list[str]:
    """Return what is wrong with the last start, which must have been the other slot's."""
    return verdict.want_other_slot(speaker.board, speaker.other, ROOTFS_MTD[speaker.other], verdict.last_boot(console))


def unconfirmed(speaker: Speaker) -> list[str]:
    """Start SoundTap until U-Boot gives up on it: a power cut ends every start, nobody confirms one."""
    board = speaker.board
    for n in range(1, speaker.limit + 3):
        with speaker.power() as on:
            console = go(on)
            problems = went_back(speaker, console) if n > speaker.limit else \
                verdict.want_installed(board, speaker.installed, verdict.last_boot(console))
            if n == 1 and not problems:
                on.wait(lambda on=on: len(verdict.linux_log(on.memory())) == len(verdict.LINUX_LINES), LINUX_SECONDS)
                problems = verdict.want_linux(board, ROOTFS_MTD[speaker.installed], verdict.linux_log(on.memory()))
            if problems := named(f"start {n} without a confirmation", problems, console):
                return problems
    return []


def sent_back(speaker: Speaker) -> list[str]:
    """Start once with the count at the limit, which is how soundtapd ends a trial (ADR 0146)."""
    with speaker.power() as on:
        console = go(on)
    return named("one start with the count at the limit", went_back(speaker, console), console)


def dead_kernel(speaker: Speaker) -> list[str]:
    """Start with the installed kernel damaged: U-Boot resets itself, warm, until it gives up."""
    starts = speaker.limit + 1
    with speaker.power() as on:
        console = go(on, starts)
    return named("a damaged kernel", went_back(speaker, console), console, starts)


class Case(NamedTuple):
    """One way to use a speaker: what is done to its chip first, and the starts with their judgement."""

    change: Callable[[Speaker, nand.Export], None]
    starts: Callable[[Speaker], list[str]]


CASES = {
    "unconfirmed": Case(lambda _speaker, _chip: None, unconfirmed),
    "sent-back": Case(lambda speaker, chip: slots.set_environment(chip, {"bootcount": str(speaker.limit)}), sent_back),
    "dead-kernel": Case(lambda speaker, chip: slots.damage_kernel(chip, speaker.board), dead_kernel),
}


def old_recipe(speaker: Speaker, chip: nand.Export) -> None:
    """Put the recipe of before 2026-12-24 back, which asks for our tree alone."""
    entries, _flag, _at = slots.environment(chip)
    slots.set_environment(chip, {"slot_boot": slots.our_tree_only(entries, speaker.board)})


# What --must-fail breaks, and the case that has to find it.
FAULTS = {"old-recipe": (old_recipe, "sent-back"), "kernel": (CASES["dead-kernel"].change, "unconfirmed")}


def prepare(path: Path, package: Path, board: slots.Board, work: Path) -> tuple[Speaker, list[str]]:
    """Return the speaker of an export, its chip still to write, and what the installer gets wrong.

    The other slot gets the stand-in.

    The gate installs through soundtapd. A first install goes through the package's own
    installer, on Bose's software, and has to write the same boot entries; where it does not,
    its entries are the ones to boot, since they are what a new owner gets.
    """
    export = nand.read_export(path)
    if export.facts["package"] != hashlib.sha256(package.read_bytes()).hexdigest():
        msg = f"{path}: the install of another package; run the install gate on this one first"
        raise SystemExit(msg)
    other = export.facts["running"].title()
    kernel, rootfs = slots.other_slot(board)
    nand.write_partition(export, f"NAND.Kernel-{other}", kernel)
    nand.write_partition(export, f"NAND.File-System-{other}", rootfs)
    nand.write_partition(export, "NAND.Manufacturing-Data", slots.manufacturing_data(board))
    entries, _flag, _at = slots.environment(export)
    now = dict(entry.decode().split("=", 1) for entry in entries)
    recipes = slots.installer_recipes(package, board)
    differs = sorted(key for key, value in recipes.items() if now.get(key) != value)
    if differs:
        slots.set_environment(export, recipes)
    speaker = Speaker(board, export, work / f"{path.stem}.u-boot", work / f"{path.stem}.nand")
    speaker.uboot.write_bytes(slots.installed_uboot(export))
    return speaker, [f"the package's installer writes another {', '.join(differs)} than soundtapd"] if differs else []


def run(name: str, speaker: Speaker, case: str, fault: str | None) -> list[str]:
    """Run one case on a copy of the speaker and return its problems."""
    begin = time.monotonic()

    def change(chip: nand.Export) -> None:
        if fault:
            FAULTS[fault][0](speaker, chip)
        CASES[case].change(speaker, chip)

    with tempfile.TemporaryDirectory(prefix="chip.") as tmp:
        problems = CASES[case].starts(speaker.copy(Path(tmp), change))
    print(f"{'FAIL' if problems else 'ok'}  {name} {case} ({time.monotonic() - begin:.0f} s)", flush=True)
    return problems


def exports(directory: Path, boards: list[slots.Board]) -> tuple[list[tuple[Path, slots.Board]], list[str]]:
    """Return each untested board's exports and what is missing: every board boots from both slots."""
    found, missing = [], []
    for board in boards:
        mine = sorted(directory.glob(f"{board.name}-*.nand"))
        found += [(path, board) for path in mine]
        have = {nand.read_export(path).facts["installed"] for path in mine}
        missing += [f"{board.name}: no simulated install into {slot} in {directory}" for slot in SLOTS if slot not in have]
    return found, missing


def main() -> int:
    """Run every case on every export and return the exit code."""
    parser = argparse.ArgumentParser(prog="boot.slot_boot")
    parser.add_argument("package", type=Path)
    parser.add_argument("exports", type=Path)
    parser.add_argument("--must-fail", choices=sorted(FAULTS))
    args = parser.parse_args()
    boards = slots.boards()
    chips, missing = exports(args.exports, boards)
    if missing or not chips:
        print("\n".join(missing or ["no board is marked untested in os/models.json: nothing to boot"]), file=sys.stderr)
        return 1 if missing else 0
    cases = [FAULTS[args.must_fail][1]] if args.must_fail else list(CASES)
    results = []
    with tempfile.TemporaryDirectory(prefix="chips.") as tmp, ThreadPoolExecutor(len(os.sched_getaffinity(0))) as pool:
        speakers = [(path.stem, *prepare(path, args.package, board, Path(tmp))) for path, board in chips]
        nand.learn([speaker.export for _name, speaker, _problems in speakers])
        for _name, speaker, _problems in speakers:
            nand.to_image(speaker.export, speaker.chip)
        if not args.must_fail:
            results += [(f"{name} installer", problems) for name, _speaker, problems in speakers]
        jobs = [(f"{name} {case}", pool.submit(run, name, speaker, case, args.must_fail))
                for case in cases for name, speaker, _problems in speakers]
        results += [(name, job.result()) for name, job in jobs]
    for name, problems in results:
        for problem in problems:
            print(f"{name}: {problem}", file=sys.stderr)
    failed = [name for name, problems in results if problems]
    if args.must_fail:
        passed = [name for name, problems in results if not problems]
        print(f"SLOT BOOT SELF-CHECK {'FAILED: not found in ' + ', '.join(passed) if passed else 'PASSED: ' + args.must_fail + ' found on every chip'}")
        return 1 if passed else 0
    print(f"SLOT BOOT TEST {'FAILED in ' + ', '.join(failed) if failed else 'PASSED'}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
