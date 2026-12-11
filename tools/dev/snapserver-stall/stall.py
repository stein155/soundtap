# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Stalls snapserver's pipe reader and times how fast the pipe drains again (check.sh).

A thread writes 20 ms of noise every 20 ms into a 256 KiB FIFO without blocking, dropping
what does not fit, as soundtapd's tap does (audio.TapPipeBytes). A second read end that is
never read measures the backlog with FIONREAD, as soundtapd's chain meter does. snapserver
reads the FIFO the way soundtap's snapserver.conf sets it up, at the speakers' 46875 Hz.
"""

import fcntl
import os
import signal
import struct
import subprocess
import sys
import termios
import threading
import time
from pathlib import Path

FIFO = "/tmp/tap.pcm"
CONF = Path("/tmp/snapserver.conf")
LOG = Path("/tmp/snapserver.log")
RATE, FRAME = 46875, 4
BLOCK = RATE * FRAME // 50  # 20 ms, under PIPE_BUF, so a write is whole or EAGAIN
PIPE_BYTES = 262144  # audio.TapPipeBytes
F_SETPIPE_SZ = 1031
DRAINED = 0.15  # s: a writer burst plus a chunk
LIMIT = 1.0  # s a stall may take to drain


def ms(b: int) -> float:
    """Bytes of audio as milliseconds."""
    return b * 1000 / (RATE * FRAME)


class Tap(threading.Thread):
    """soundtapd's tap: writes in real time without blocking and counts what did not fit."""

    def __init__(self) -> None:
        """Open the FIFO's write end at the tap's pipe size."""
        super().__init__(daemon=True)
        self.fd = os.open(FIFO, os.O_WRONLY | os.O_NONBLOCK)
        fcntl.fcntl(self.fd, F_SETPIPE_SZ, PIPE_BYTES)
        self.dropped = 0
        self.paused = threading.Event()
        self.block = os.urandom(BLOCK)

    def run(self) -> None:
        """Write a block every 20 ms unless paused."""
        due = time.monotonic()
        while True:
            due += 0.02
            time.sleep(max(0, due - time.monotonic()))
            if self.paused.is_set():
                continue
            try:
                os.write(self.fd, self.block)
            except BlockingIOError:
                self.dropped += BLOCK


def backlog(meter: int) -> float:
    """Seconds of audio queued in the FIFO."""
    return struct.unpack("i", fcntl.ioctl(meter, termios.FIONREAD, b"\0\0\0\0"))[0] / (RATE * FRAME)


def watch(meter: int, secs: float) -> list[tuple[float, float]]:
    """[(t, backlog s)] every 20 ms for secs."""
    out, t0 = [], time.monotonic()
    while time.monotonic() - t0 < secs:
        out.append((time.monotonic() - t0, backlog(meter)))
        time.sleep(0.02)
    return out


def main() -> int:
    """Run the stalls and the writer pause; 0 when every one passed."""
    os.mkfifo(FIFO)
    meter = os.open(FIFO, os.O_RDONLY | os.O_NONBLOCK)
    tap = Tap()
    CONF.write_text(
        "[server]\nthreads = 0\nmdns_enabled = false\n[http]\nenabled = false\n"
        f"[stream]\nsource = pipe://{FIFO}?name=T&mode=read&sampleformat={RATE}:16:2&codec=pcm&chunk_ms=20\n"
        "buffer = 1000\n[logging]\nfilter = *:info\nsink = stdout\n",
    )
    with LOG.open("w") as log:
        srv = subprocess.Popen(["snapserver", "-c", str(CONF)], stdout=log, stderr=subprocess.STDOUT)
    tap.start()
    time.sleep(4)
    ok = True

    def stall(label: str, secs: float) -> None:
        nonlocal ok
        dropped0 = tap.dropped
        srv.send_signal(signal.SIGSTOP)
        time.sleep(secs)
        peak = backlog(meter)
        srv.send_signal(signal.SIGCONT)
        trace = watch(meter, 4)
        drained = next((t for t, b in trace if b < DRAINED), None)
        after = max(b for t, b in trace if drained is not None and t >= drained + 0.5) if drained is not None else None
        good = drained is not None and drained <= LIMIT and after < DRAINED + 0.05
        ok &= good
        print(f"{label}: stalled {secs} s, backlog {peak * 1000:.0f} ms at the end of it, tap dropped "
              f"{ms(tap.dropped - dropped0):.0f} ms; drained after "
              f"{'never' if drained is None else f'{drained * 1000:.0f} ms'}, then at most "
              f"{'-' if after is None else f'{after * 1000:.0f} ms'}, end {trace[-1][1] * 1000:.0f} ms: "
              f"{'ok' if good else 'FAIL'}", flush=True)

    steady = max(b for _, b in watch(meter, 2))
    ok &= steady < DRAINED
    print(f"steady: backlog at most {steady * 1000:.0f} ms", flush=True)
    stall("short stall (caught up)", 0.8)
    stall("long stall (longer than the pipe)", 3.0)

    # A writer pause: the read after it is late with almost nothing queued, which is new
    # audio and must be read, not dropped.
    drops = LOG.read_text().count("too late for")
    tap.paused.set()
    time.sleep(1.5)
    tap.paused.clear()
    trace = watch(meter, 2)
    dropped_after_pause = LOG.read_text().count("too late for") - drops
    good = dropped_after_pause == 0 and max(b for _, b in trace) < DRAINED
    ok &= good
    print(f"writer pause 1.5 s: backlog at most {max(b for _, b in trace) * 1000:.0f} ms after it, "
          f"snapserver drops {dropped_after_pause}: {'ok' if good else 'FAIL'}", flush=True)

    srv.terminate()
    srv.wait(5)
    for line in LOG.read_text().splitlines():
        if "too late for" in line or "resync" in line.lower():
            print("  snapserver:", line.strip())
    print("PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
