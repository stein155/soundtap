# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Stops reading the stream for 3 s and looks at what snapserver sends after it (check.sh).

A thread writes 20 ms of PCM into snapserver's pipe every 20 ms. A client with a small
receive buffer, as a follower behind a Wi-Fi uplink that falls behind, connects at a
latency of 400 ms and reads nothing for 3 s, asking the time halfway (patch 0007). At
buffer 1000 ms it plays a chunk at its stamp + 600 ms and drops one that comes later: every such
chunk it still gets only holds up the ones behind it. PASS when after the stall at most
300 ms of such chunks arrive, and the time reply comes before at most 64 KiB of audio.
"""

import json
import os
import socket
import struct
import subprocess
import sys
import threading
import time
from pathlib import Path

FIFO = "/tmp/src.pcm"
CONF = Path("/tmp/snapserver.conf")
HEADER = struct.Struct("<HHHiiiiI")  # type, id, refersTo, sent, received, payload size
WIRE_CHUNK, TIME, HELLO = 2, 4, 5
BUFFER_MS, LATENCY_MS = 1000, 400
PLAYABLE = (BUFFER_MS - LATENCY_MS) / 1000  # s a chunk may be old when it arrives
BLOCK = 46875 // 50 * 4  # 20 ms of 46875 Hz 16-bit stereo
STALL = 3.0  # s
STALE_MAX = 15  # chunks: 300 ms
BEFORE_REPLY_MAX = 64 * 1024  # bytes of audio ahead of the time reply
TIME_ID = 77


def writer() -> None:
    """Write silence into the pipe, 20 ms at a time, in real time."""
    fd = os.open(FIFO, os.O_WRONLY)
    due = time.monotonic()
    while True:
        try:
            os.write(fd, bytes(BLOCK))
        except BrokenPipeError:
            return
        due += 0.02
        time.sleep(max(0, due - time.monotonic()))


def message(kind: int, msg_id: int, payload: bytes) -> bytes:
    """Return a message as snapclient frames it."""
    now = time.monotonic()
    return HEADER.pack(kind, msg_id, 0, int(now), int(now % 1 * 1e6), 0, 0, len(payload)) + payload


def hello() -> bytes:
    """Return snapclient's Hello for the client id slow."""
    body = json.dumps({
        "Arch": "x86_64", "ClientName": "Snapclient", "HostName": "slow", "ID": "slow", "Instance": 1,
        "MAC": "00:00:00:00:00:00", "OS": "Linux", "SnapStreamProtocolVersion": 2, "Version": "0.35.0",
    }).encode()
    return message(HELLO, 1, struct.pack("<I", len(body)) + body)


def read_exact(conn: socket.socket, n: int) -> bytes:
    """Read n bytes."""
    data = b""
    while len(data) < n:
        chunk = conn.recv(n - len(data))
        if not chunk:
            raise EOFError
        data += chunk
    return data


def read_message(conn: socket.socket) -> tuple[int, int, bytes, float]:
    """Return the next message's type, refersTo, payload and when it arrived."""
    kind, _, refers, _, _, _, _, size = HEADER.unpack(read_exact(conn, HEADER.size))
    return kind, refers, read_exact(conn, size), time.monotonic()


def set_latency(ms: int) -> None:
    """Client.SetLatency on the control port, as soundtapd sends it."""
    with socket.create_connection(("127.0.0.1", 1705), timeout=5) as ctl:
        req = {"id": 1, "jsonrpc": "2.0", "method": "Client.SetLatency", "params": {"id": "slow", "latency": ms}}
        ctl.sendall(json.dumps(req).encode() + b"\r\n")
        ctl.recv(4096)


def read_for(conn: socket.socket, seconds: float) -> list[tuple[int, int, bytes, float]]:
    """Read every message that comes within seconds."""
    got, end = [], time.monotonic() + seconds
    while time.monotonic() < end:
        got.append(read_message(conn))
    return got


def main() -> int:
    """Run the stall; 0 when snapserver skips what the client can no longer play."""
    CONF.write_text(
        "[server]\nthreads = 0\nmdns_enabled = false\n[http]\nenabled = false\n"
        "[tcp-control]\nenabled = true\nbind_to_address = 127.0.0.1\nport = 1705\n"
        "[tcp-streaming]\nenabled = true\nbind_to_address = 127.0.0.1\nport = 1704\n"
        f"[stream]\nsource = pipe://{FIFO}?name=SoundTap&mode=create&sampleformat=46875:16:2&codec=pcm&chunk_ms=20\n"
        f"buffer = {BUFFER_MS}\n[logging]\nfilter = *:warning\nsink = stdout\n",
    )
    srv = subprocess.Popen(["snapserver", "-c", str(CONF)])
    for _ in range(100):  # until the stream port listens
        try:
            socket.create_connection(("127.0.0.1", 1704), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)
    threading.Thread(target=writer, daemon=True).start()

    conn = socket.socket()
    conn.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 4096)
    conn.connect(("127.0.0.1", 1704))
    conn.sendall(hello())
    read_for(conn, 2)
    set_latency(LATENCY_MS)
    read_for(conn, 1)
    time.sleep(STALL / 2)  # the backlog builds up, and then the client asks the time
    conn.sendall(message(TIME, TIME_ID, struct.pack("<ii", 0, 0)))
    time.sleep(STALL / 2)
    after = read_for(conn, 2)
    conn.close()
    srv.terminate()
    srv.wait(5)

    stale, audio, before_reply, fresh = 0, 0, None, 0
    for kind, refers, payload, arrived in after:
        if kind == WIRE_CHUNK:
            sec, usec = struct.unpack_from("<ii", payload)
            age = arrived - (sec + usec / 1e6)
            stale += age > PLAYABLE
            fresh += age <= PLAYABLE
            audio += len(payload)
        elif kind == TIME and refers == TIME_ID and before_reply is None:
            before_reply = audio
    checks = [
        (stale <= STALE_MAX, f"{stale} chunks too late to play after the stall, at most {STALE_MAX}"),
        (before_reply is not None and before_reply <= BEFORE_REPLY_MAX,
         f"time reply after {before_reply} bytes of audio, at most {BEFORE_REPLY_MAX}"),
        (fresh > 0, f"{fresh} chunks in time: the stream goes on"),
    ]
    for good, what in checks:
        print(f"{what}: {'ok' if good else 'FAIL'}", flush=True)
    ok = all(good for good, _ in checks)
    print("PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
