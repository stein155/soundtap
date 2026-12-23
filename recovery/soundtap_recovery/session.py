# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""One ROM session (after the first, the board's own reset gets it back to the ROM, no power cycle): wait for the ROM, boot the RAM U-Boot over it with rom-usb-loader, collect what it sends.

The loader (recovery/loader) does the USB work: it serves the SPL to the ROM and the RAM
U-Boot to the SPL, and receives the files U-Boot uploads into one directory. It writes
nothing to the board's NAND, and neither does the U-Boot of this tool's bundle, except the
generic restore U-Boot, which writes only what the blob it is handed says (write.py).
"""

import shlex
import subprocess
import sys
import time
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path

from . import usb
from ._restore import R
from .bundle import Bundle, RecoveryError

END = "DP-end"
# A restore U-Boot that lost its blob says so and resets into the ROM (build-uboot.sh): that session is over.
FETCH_FAILED = "RU-fetch-failed"
LOG = "loader.log"
GRACE = 3.0
POLL = 0.5
ROM_WAIT = 60
RESET_WAIT = 150  # how long a board still in the last session's U-Boot gets to reset itself back into the ROM: read sessions end in reset
WATCH = 240  # the loader's wait after the SPL's gadget shows up (45 s after the ROM): the slowest read session took 96 s of it, before the 5 s pause after each of its 11 pieces
# A RAM U-Boot that hears no loader in 60 s resets into the ROM, and so does a read whose upload fails; while its marker
# (DP-end or RU-complete) is missing, and never once a restore has its blob, the loader then boots the board again from
# the MLO, up to this many boots in one run (BOOT_ATTEMPTS in recovery/loader/rom-usb-loader.c), each with its own watch.
# An ST20 boots its NAND instead of the ROM unless its pad is held, so for it the run just fails as before.
BOOTS = 3
RESTARTED = "board is back in the ROM; serving the MLO again"

# Said when a run fails: what the log or the bus shows, and what the owner should try.
# A needle counts only when the log lacks its "unless": the loader polls for U-Boot's gadget about ten times in every
# session before U-Boot is up, so those lines say nothing once U-Boot has spoken.
HINTS = (
    ("LIBUSB_ERROR_ACCESS", "", "no permission to open the USB device: run this with sudo"),
    ("more than one", "", "more than one speaker is in ROM USB mode: connect one at a time"),
    ("did not reach U-Boot", "uboot: ", "the SPL ran but U-Boot did not come up: power-cycle the speaker and run it again"),
)


@dataclass(frozen=True)
class Entry:
    """How one model gets into ROM USB mode."""

    title: str
    steps: str


ENTRY = {
    "st10": Entry("SoundTouch 10", "Plug a plain micro-USB cable (no OTG adapter) into the micro-B service port and into this computer, then power the speaker on. Its ROM tries USB before NAND."),
    "wla": Entry("SoundTouch Wireless Link", "Plug a plain micro-USB cable (no OTG adapter) into its USB port and into this computer, then power it on. Its ROM tries USB before NAND."),
    "st300": Entry("SoundTouch 300", "Plug a plain micro-USB cable into the micro-USB port and into this computer, then power the bar on. "
        "Unplug the cable for a normal restart, or the bar stays in ROM USB mode."),
    "st20": Entry("SoundTouch 20", (
        "Its ROM tries NAND before USB, so the BUSY pad has to be held. This means opening the speaker: it is not an everyday job.\n"
        "  1. Open the speaker. Keep the flat cable J607 to the amplifier board connected: without it the Wi-Fi module gets no power.\n"
        "  2. On the back of the Wi-Fi module (412568), behind the NAND chip U402, find the round test pads. Pad 9 is the BUSY line (R/B#).\n"
        "  3. Set a multimeter to its 2000 uA range. Black lead on the shield frame, red lead on pad 9: the meter limits the current if the probe slips.\n"
        "  4. Plug a plain micro-USB cable into this computer, power the speaker on and keep the probe on pad 9 for about 3 seconds.\n"
        "  NEVER connect pad 4 to ground: it is the NAND's 1.8 V supply.")),
}
GENERIC = "No 0451:6141 within {s} s. Use a plain micro-USB cable (no OTG adapter) straight into this computer, not a hub if you can, and power the speaker on after plugging it in."


def entry_text(model: str | None) -> str:
    """Return the ROM-USB entry steps of one model, or of all four."""
    models = [model] if model else list(ENTRY)
    return "\n\n".join(f"{ENTRY[m].title} ({m}):\n{ENTRY[m].steps}" for m in models)


def hint_for(log: str) -> str:
    """Return the first hint that fits a loader log, or an empty string."""
    return next((hint for needle, unless, hint in HINTS if needle in log and not (unless and unless in log)), "")


def say_on_stderr(message: str) -> None:
    """Print progress on stderr, so stdout stays the command's answer."""
    print(message, file=sys.stderr, flush=True)


@dataclass
class Rig:
    """What a session needs from the host: the bundle, the loader, and the clock and power the tests replace."""

    bundle: Bundle
    loader: Path
    power_cycle: str = ""
    rom_wait: int = ROM_WAIT
    watch: int = WATCH
    lister: Callable[[], list[tuple[int, int]]] = usb.list_ids
    sleep: Callable[[float], None] = time.sleep
    say: Callable[[str], None] = say_on_stderr
    ask: Callable[[str], str] = input
    reset_wait: int = RESET_WAIT
    first_session: int = 1


def loader_command(rig: Rig, name: str, upload: Path, *, check: bool, blob: Path | None = None) -> list[str]:
    """Return the rom-usb-loader command line for one session image; --check reads the inputs and stops before USB.

    With a blob the loader serves that file to the U-Boot and waits for its RU-complete; without one it receives uploads
    until DP-end. Either marker lets the loader start a board over that reset before it was seen (BOOTS).
    """
    mlo, uboot = f"{name}/MLO", f"{name}/u-boot.img"
    cmd = [str(rig.loader), "--usb-spl", "--mlo-sha256", rig.bundle.digest(mlo), "--uboot-sha256", rig.bundle.digest(uboot),
           str(rig.bundle.file(mlo)), str(rig.bundle.file(uboot)), "--watch", str(rig.watch)]
    # The loader takes --upload-dir only as its last pair, as rom-usb-read.sh passes it.
    cmd += ["--watch-marker", END, "--upload-dir", str(upload)] if blob is None else [
        "--watch-file", R.TFTP_NAME, R.sha256(blob.read_bytes()), str(blob), "--watch-marker", R.MARK_DONE]
    return [*cmd, "--check"] if check else cmd


def power(rig: Rig, state: str) -> None:
    """Run the power-cycle command with `off` or `on`."""
    subprocess.run([*shlex.split(rig.power_cycle), state], check=True, capture_output=True, timeout=120)


def run(rig: Rig, name: str, work: Path, entry: str, *, blob: Path | None = None) -> str:
    """Boot session image name over ROM USB; return the loader log. Files the board uploads land in work.

    With a blob the run ends when the board says RU-complete, and not at DP-end.
    """
    work.mkdir(parents=True, exist_ok=True)
    check = subprocess.run(loader_command(rig, name, work, check=True, blob=blob), capture_output=True, text=True, check=False, timeout=300)
    if check.returncode != 0:
        msg = f"the loader refused its inputs: {(check.stdout + check.stderr).strip()[-300:]}"
        raise RecoveryError(msg)
    if rig.power_cycle:
        power(rig, "off")
        rig.sleep(6)
        power(rig, "on")
    elif usb.SPL_ID in rig.lister():
        # The previous session's U-Boot is still up: it resets the board when it is done (a dump session and a write that
        # completed or lost its transfer end in `reset`, and a U-Boot that never heard its host resets after 60 s), and the ROM
        # then takes the next session with no power cycle. A write that failed once its blob was in stays in its U-Boot until
        # the power is cut.
        # An SM2 board comes back into the ROM by itself; an ST20 boots its NAND instead unless its pad is held.
        rig.say(f"The board is still in the last session's U-Boot: waiting up to {rig.reset_wait} s for it to reset itself back into the ROM. "
                f"If it does not come back by itself (an ST20 needs its pad held), put it into ROM USB mode:\n{entry}")
        if usb.wait_for({usb.ROM_ID}, rig.reset_wait, rig.lister, rig.sleep) is None:
            msg = f"the board did not reset itself within {rig.reset_wait} s (still 0451:d022): power-cycle the speaker (pull its power, put it back) and run this again"
            raise RecoveryError(msg)
    else:
        # A board a lost transfer reset is back in its ROM already: then there is nothing to do at the speaker.
        rig.say("The speaker is in ROM USB mode (0451:6141)." if usb.ROM_ID in rig.lister()
                else f"Put the speaker into ROM USB mode now (waiting {rig.rom_wait} s for 0451:6141).\n{entry}")
    device = usb.wait_for({usb.ROM_ID, usb.SPL_ID}, rig.rom_wait, rig.lister, rig.sleep)
    if device is None:
        msg = GENERIC.format(s=rig.rom_wait)
        raise RecoveryError(msg)
    if device == usb.SPL_ID:
        msg = "the speaker is already running an SPL from an earlier run (0451:d022): power-cycle it and run this again"
        raise RecoveryError(msg)
    log_path = work / LOG
    with log_path.open("wb") as out:
        loader = subprocess.Popen(loader_command(rig, name, work, check=False, blob=blob), stdout=out, stderr=subprocess.STDOUT)
        try:
            # Per boot the loader may spend up to 80 s on the ROM's departure and the SPL's arrival before its watch,
            # plus up to 10 s per gadget open while udev applies the rule (two before the watch, one past its end),
            # and the MLO and u-boot.img transfers.
            deadline = time.monotonic() + (rig.watch + 140) * BOOTS
            while loader.poll() is None and time.monotonic() < deadline:
                text = log_path.read_text(errors="replace")
                if (R.MARK_DONE in text or FETCH_FAILED in text) if blob else END in text:
                    rig.sleep(GRACE)
                    break
                rig.sleep(POLL)
        finally:
            if loader.poll() is None:
                loader.terminate()  # by this process's own handle, never by name
                try:
                    loader.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    loader.kill()
    # The loader logs every exit of its own; a log that just stops was cut off from outside (a signal, a dead pipe).
    with log_path.open("a") as out:
        out.write(f"[host] loader exit status {loader.poll()}\n")
    # A run the loader started over holds every boot's lines: only the last boot's say what the board did.
    return log_path.read_text(errors="replace").rpartition(RESTARTED)[2]
