# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Holds time sync replies back and looks at snapclient's connections and clock (check.sh).

A stand-in for snapserver answers snapclient's Hello and its time requests as snapserver
does, stamping a reply when it takes the request, and holds replies back as a leader's
Wi-Fi uplink that falls behind holds up everything in the stream (patch 0006): 30 of the
first quick syncs 0.8 s each, which would put the clock 400 ms off, and one later reply
4 s. Then, with a new snapclient, every reply 0.8 s. PASS when snapclient keeps its one
connection, goes on syncing after the late reply, and ends its quick syncs with its clock
within 50 ms of the stand-in's; and when all replies are slow, still takes the first into
its empty clock.
"""

import json
import re
import socket
import struct
import subprocess
import sys
import threading
import time
from collections.abc import Callable, Iterable

HEADER = struct.Struct("<HHHiiiiI")  # type, id, refersTo, sent, received, payload size
SERVER_SETTINGS, TIME, HELLO = 3, 4, 5
SLOW, SLOW_HOLD = 30, 0.8  # the first quick syncs held back, and how long (s): over 500 ms
HOLD_AT = 90  # the quick syncs (50 in the clock, the 30 slow ones left out), then ten at 1 s
HOLD = 4.0  # s: past upstream's 2 s timeout, under the patch's 6 s
RUN = 48.0  # s
ALL_SLOW_RUN = 12.0  # s
ALL_SLOW_SYNCS = 5  # time requests at least, one per slow reply: syncing goes on
DIFF_MAX = 50.0  # ms the clock may be off after the quick syncs


class Counts:
    """What the stand-in saw: connections accepted and time requests answered."""

    connections = 0
    time_requests = 0
    diff_ms: float | None = None  # the clock's offset after the quick syncs, from the log
    taken_empty = 0  # slow replies taken because the clock had none, from the log


def message(kind: int, refers: int, payload: bytes, stamp: float | None = None) -> bytes:
    """Return a message as snapserver frames it, sent at stamp (now when None)."""
    sent = time.monotonic() if stamp is None else stamp
    return HEADER.pack(kind, 0, refers, int(sent), int(sent % 1 * 1e6), 0, 0, len(payload)) + payload


def read_exact(conn: socket.socket, n: int) -> bytes:
    """Read n bytes, or raise EOFError when the client hangs up."""
    data = b""
    while len(data) < n:
        chunk = conn.recv(n - len(data))
        if not chunk:
            raise EOFError
        data += chunk
    return data


def late_holds(n: int) -> float:
    """Hold the first quick syncs back and, later, one reply past upstream's timeout."""
    if n <= SLOW:
        return SLOW_HOLD
    return HOLD if n == HOLD_AT else 0.0


def all_slow_holds(_: int) -> float:
    """Hold every reply back."""
    return SLOW_HOLD


def serve(conn: socket.socket, counts: Counts, hold: Callable[[int], float]) -> None:
    """Answer one connection until the client hangs up."""
    settings = json.dumps({"bufferMs": 1000, "latency": 0, "muted": False, "volume": 100}).encode()
    try:
        while True:
            kind, msg_id, _, sec, usec, _, _, size = HEADER.unpack(read_exact(conn, HEADER.size))
            read_exact(conn, size)
            if kind == HELLO:
                conn.sendall(message(SERVER_SETTINGS, msg_id, struct.pack("<I", len(settings)) + settings))
            elif kind == TIME:
                # As snapserver: the reply's latency is client to server, and it is stamped
                # sent when it is queued, so a reply held back shows the hold one way.
                took = time.monotonic()
                c2s = took - (sec + usec / 1e6)
                counts.time_requests += 1
                time.sleep(hold(counts.time_requests))
                latency = struct.pack("<ii", int(c2s // 1), int(c2s % 1 * 1e6))
                conn.sendall(message(TIME, msg_id, latency, stamp=took))
    except (EOFError, OSError):
        pass
    finally:
        conn.close()


def watch_log(stream: Iterable[str], counts: Counts) -> None:
    """Take the clock's offset from snapclient's "diff to server" line."""
    for line in stream:
        found = re.search(r"diff to server \[ms\]: (-?[0-9.]+)", line)
        if found and counts.diff_ms is None:
            counts.diff_ms = float(found.group(1))
        if "the clock has none yet" in line:
            counts.taken_empty += 1


def run(hold: Callable[[int], float], seconds: float) -> Counts:
    """Run a new snapclient against the stand-in for the given seconds."""
    counts = Counts()
    listener = socket.create_server(("127.0.0.1", 1704))
    listener.settimeout(0.5)
    cli = subprocess.Popen(
        ["snapclient", "--player", "file:filename=/dev/null", "--hostID", "timesync", "--mixer", "none",
         "--logsink", "stderr", "--logfilter", "*:info", "tcp://127.0.0.1:1704"],
        stderr=subprocess.PIPE, text=True,
    )
    threading.Thread(target=watch_log, args=(cli.stderr, counts), daemon=True).start()
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        try:
            conn, _ = listener.accept()
        except TimeoutError:
            continue
        counts.connections += 1
        threading.Thread(target=serve, args=(conn, counts, hold), daemon=True).start()
    cli.terminate()
    cli.wait(5)
    listener.close()
    return counts


def main() -> int:
    """Run both cases; 0 when snapclient keeps its connection and gets a good clock."""
    late = run(late_holds, RUN)
    slow = run(all_slow_holds, ALL_SLOW_RUN)
    checks = [
        (late.connections == 1, f"{late.connections} connection(s), 1 expected"),
        (late.time_requests > HOLD_AT + 5, f"{late.time_requests} time requests, syncing went on after the late reply"),
        (late.diff_ms is not None and abs(late.diff_ms) <= DIFF_MAX,
         f"clock {late.diff_ms} ms off after the quick syncs, at most {DIFF_MAX}"),
        (slow.connections == 1, f"all replies slow: {slow.connections} connection(s), 1 expected"),
        (slow.taken_empty == 1, f"all replies slow: {slow.taken_empty} taken into the empty clock, 1 expected"),
        (slow.time_requests > ALL_SLOW_SYNCS, f"all replies slow: {slow.time_requests} time requests, syncing went on"),
    ]
    for good, what in checks:
        print(f"{what}: {'ok' if good else 'FAIL'}", flush=True)
    ok = all(good for good, _ in checks)
    print("PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
