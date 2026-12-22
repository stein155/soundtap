# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Changes a snapclient's latency and looks for clicks in what it plays (check.sh).

A thread writes a 440 Hz sine at half scale into snapserver's pipe in real time, at the
speakers' 46875 Hz. snapclient plays it into a file at 48 kHz, as a follower plays into its
source bus (snapclientArgs). Each Client.SetLatency moves the client's buffer, and the hard
sync that follows drops or inserts audio. A step between two output frames larger than the
sine's own steepest step, with margin for snapclient's resampler and its one-frame soft
corrections, is a click.

Then the latency walks 10 ms up and back down 1 ms per 3 s tick, as a leader follows a
follower's drifting DAC (multiroom.NextLatency): snapclient must take each step by
resampling, without a hard sync. Before all that, /fadein (fadein.cpp) checks that a fade-in
the sync's buffer was too short for goes on into the next buffer.
"""

import json
import math
import os
import socket
import struct
import subprocess
import sys
import threading
import time
from pathlib import Path

FIFO = "/tmp/src.pcm"
OUT = Path("/tmp/out.pcm")
CONF = Path("/tmp/snapserver.conf")
CLIENT_LOG = Path("/tmp/snapclient.log")
RATE, OUT_RATE, HZ, AMP = 46875, 48000, 440, 0.5
BLOCK_FRAMES = RATE // 50  # 20 ms
STEEPEST = AMP * 32767 * 2 * math.pi * HZ / OUT_RATE  # the sine's largest step at 48 kHz
CLICK = 4 * STEEPEST
SETTLE = 8.0  # s from a change until the next: the short buffer fills, the sync is done
LATENCIES = (40, 0, 40, 0)  # ms, as a leader sends them
WALK = (*range(1, 11), *range(9, -1, -1))  # ms, one step per tick
WALK_TICK = 3.0  # s, the leader's WatchMultiroom tick
FULL_MEDIAN = 26.0  # s: a hard sync empties snapclient's 25 s median, which a walk must keep under 2 ms


def writer() -> None:
    """Write the sine into the pipe, 20 ms at a time, in real time."""
    fd = os.open(FIFO, os.O_WRONLY)
    n, due = 0, time.monotonic()
    while True:
        frames = bytearray()
        for i in range(n, n + BLOCK_FRAMES):
            v = int(AMP * 32767 * math.sin(2 * math.pi * HZ * i / RATE))
            frames += struct.pack("<hh", v, v)
        n += BLOCK_FRAMES
        try:
            os.write(fd, frames)
        except BrokenPipeError:
            return  # snapserver has stopped
        due += 0.02
        time.sleep(max(0, due - time.monotonic()))


def set_latency(latency: int) -> None:
    """Client.SetLatency over snapserver's control port, as SyncLatencies does."""
    req = {"id": 1, "jsonrpc": "2.0", "method": "Client.SetLatency", "params": {"id": "resync", "latency": latency}}
    with socket.create_connection(("127.0.0.1", 1705), timeout=5) as s:
        s.sendall((json.dumps(req) + "\r\n").encode())
        reply = s.makefile().readline()
    if '"result"' not in reply:
        msg = f"SetLatency {latency}: {reply.strip()}"
        raise RuntimeError(msg)


def hard_syncs() -> int:
    """How many hard syncs snapclient has logged so far."""
    return sum(1 for line in CLIENT_LOG.read_text().splitlines()
               if "pShortBuffer" in line or "pMiniBuffer" in line or "pBuffer" in line or "abs(age" in line)


def clicks(start_s: float) -> list[tuple[float, int]]:
    """[(t s, step)] of the left channel's steps above CLICK from start_s on."""
    data = OUT.read_bytes()
    left = struct.unpack(f"<{len(data) // 4 * 2}h", data[: len(data) // 4 * 4])[::2]
    found, last = [], None
    for i in range(int(start_s * OUT_RATE) + 1, len(left)):
        step = abs(left[i] - left[i - 1])
        if step > CLICK and (last is None or i - last > OUT_RATE // 10):
            found.append((i / OUT_RATE, step))
            last = i
    return found


def main() -> int:
    """Run the changes; 0 when every one synced and none clicked."""
    fade_in = subprocess.run(["/fadein"], check=False).returncode == 0
    os.mkfifo(FIFO)
    CONF.write_text(
        "[server]\nthreads = 0\nmdns_enabled = false\n[http]\nenabled = false\n"
        "[tcp]\nenabled = true\nport = 1705\n"
        f"[stream]\nsource = pipe://{FIFO}?name=T&mode=read&sampleformat={RATE}:16:2&codec=pcm&chunk_ms=20\n"
        "buffer = 1000\n[logging]\nfilter = *:info\nsink = stdout\n",
    )
    srv = subprocess.Popen(["snapserver", "-c", str(CONF)], stdout=subprocess.DEVNULL, stderr=subprocess.STDOUT)
    threading.Thread(target=writer, daemon=True).start()
    time.sleep(2)
    with CLIENT_LOG.open("w") as log:
        cli = subprocess.Popen(
            ["snapclient", "--player", f"file:filename={OUT}", "--sampleformat", f"{OUT_RATE}:16:*",
             "--hostID", "resync", "--mixer", "none", "--logsink", "stderr", "--logfilter", "*:info",
             "tcp://127.0.0.1:1704"],
            stdout=log, stderr=subprocess.STDOUT,
        )
    time.sleep(SETTLE)
    start = OUT.stat().st_size / (4 * OUT_RATE)  # s of output before the first change
    for latency in LATENCIES:
        set_latency(latency)
        time.sleep(SETTLE)
    syncs = hard_syncs()
    time.sleep(FULL_MEDIAN)  # the whole walk runs against the full 25 s median, as in service
    for latency in WALK:
        set_latency(latency)
        time.sleep(WALK_TICK)
    time.sleep(SETTLE)
    walk_syncs = hard_syncs() - syncs
    cli.terminate()
    srv.terminate()
    cli.wait(5)
    srv.wait(5)

    found = clicks(start)
    for t, step in found:
        print(f"click at {t:.3f} s: step {step} (the sine steps at most {STEEPEST:.0f})")
    ok = fade_in and syncs >= len(LATENCIES) and walk_syncs == 0 and not found
    print(f"{len(LATENCIES)} latency changes, {syncs} hard syncs; {len(WALK)} walk steps, {walk_syncs} hard syncs;"
          f" {len(found)} clicks: {'PASS' if ok else 'FAIL'}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
