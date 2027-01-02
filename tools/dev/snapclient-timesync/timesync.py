# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Holds one time sync reply back 4 s and counts snapclient's connections (check.sh).

A stand-in for snapserver answers snapclient's Hello and its time requests as snapserver
does, and holds one reply back 4 s, as a leader's Wi-Fi uplink that falls behind holds up
everything in the stream (patch 0006). PASS when snapclient keeps its one connection and
goes on syncing after the late reply.
"""

import json
import socket
import struct
import subprocess
import sys
import threading
import time

HEADER = struct.Struct("<HHHiiiiI")  # type, id, refersTo, sent, received, payload size
SERVER_SETTINGS, TIME, HELLO = 3, 4, 5
HOLD_AT = 60  # the 50 quick syncs of a connection, then ten at 1 s
HOLD = 4.0  # s: past upstream's 2 s timeout, under the patch's 6 s
RUN = 24.0  # s



class Counts:
    """What the stand-in saw: connections accepted and time requests answered."""

    connections = 0
    time_requests = 0


def message(kind: int, refers: int, payload: bytes) -> bytes:
    """Return a message as snapserver frames it."""
    now = time.monotonic()
    return HEADER.pack(kind, 0, refers, int(now), int(now % 1 * 1e6), 0, 0, len(payload)) + payload


def read_exact(conn: socket.socket, n: int) -> bytes:
    """Read n bytes, or raise EOFError when the client hangs up."""
    data = b""
    while len(data) < n:
        chunk = conn.recv(n - len(data))
        if not chunk:
            raise EOFError
        data += chunk
    return data


def serve(conn: socket.socket, counts: Counts) -> None:
    """Answer one connection until the client hangs up."""
    settings = json.dumps({"bufferMs": 1000, "latency": 0, "muted": False, "volume": 100}).encode()
    try:
        while True:
            kind, msg_id, _, _, _, _, _, size = HEADER.unpack(read_exact(conn, HEADER.size))
            read_exact(conn, size)
            if kind == HELLO:
                conn.sendall(message(SERVER_SETTINGS, msg_id, struct.pack("<I", len(settings)) + settings))
            elif kind == TIME:
                counts.time_requests += 1
                if counts.time_requests == HOLD_AT:
                    time.sleep(HOLD)
                conn.sendall(message(TIME, msg_id, struct.pack("<ii", 0, 0)))
    except (EOFError, OSError):
        pass
    finally:
        conn.close()


def main() -> int:
    """Run snapclient against the stand-in; 0 when it keeps its connection."""
    counts = Counts()
    listener = socket.create_server(("127.0.0.1", 1704))
    listener.settimeout(0.5)
    cli = subprocess.Popen(
        ["snapclient", "--player", "file:filename=/dev/null", "--hostID", "timesync", "--mixer", "none",
         "--logsink", "stderr", "--logfilter", "*:error", "tcp://127.0.0.1:1704"],
    )
    end = time.monotonic() + RUN
    while time.monotonic() < end:
        try:
            conn, _ = listener.accept()
        except TimeoutError:
            continue
        counts.connections += 1
        threading.Thread(target=serve, args=(conn, counts), daemon=True).start()
    cli.terminate()
    cli.wait(5)

    checks = [
        (counts.connections == 1, f"{counts.connections} connection(s), 1 expected"),
        (counts.time_requests > HOLD_AT + 5, f"{counts.time_requests} time requests, syncing went on after the late reply"),
    ]
    for good, what in checks:
        print(f"{what}: {'ok' if good else 'FAIL'}", flush=True)
    ok = all(good for good, _ in checks)
    print("PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
