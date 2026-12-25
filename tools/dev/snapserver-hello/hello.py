# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Connects misbehaving clients to snapserver and reads its status as soundtapd does (check.sh).

A device that plays along connects first, then two clients with a 600 kB host name and a
burst of made-up ids, each gone again at once. soundtapd reads Server.GetStatus every few
seconds and stops at 1 MiB (internal/snapcast maxResponseSize): a larger status leaves it
blind to the group.
"""

import json
import socket
import struct
import subprocess
import sys
import time
from pathlib import Path

CONF = Path("/tmp/snapserver.conf")
LOG = Path("/tmp/snapserver.log")
STATUS_MAX = 1 << 20  # internal/snapcast maxResponseSize
CLIENTS_MAX = 64
HELLO = 5  # message_type::kHello


def hello(client_id: str, host: str = "phone") -> bytes:
    """Return a Hello message as snapclient sends it: the base header, then the JSON as a string."""
    body = json.dumps({
        "Arch": "aarch64", "ClientName": "Snapclient", "HostName": host, "ID": client_id, "Instance": 1,
        "MAC": "00:00:00:00:00:00", "OS": "Linux", "SnapStreamProtocolVersion": 2, "Version": "0.35.0",
    }).encode()
    body = struct.pack("<I", len(body)) + body
    return struct.pack("<HHHiiiiI", HELLO, 0, 0, 0, 0, 0, 0, len(body)) + body


def connect(message: bytes) -> bool:
    """Send message from a new connection and hang up; True when the server kept the line open."""
    try:
        with socket.create_connection(("127.0.0.1", 1704), timeout=5) as conn:
            conn.sendall(message)
            conn.settimeout(1)
            try:
                kept = conn.recv(1) != b""  # the server settings, or the end of a refused line
            except TimeoutError:
                kept = True
    except OSError:  # reset, or a Hello the server stopped reading
        kept = False
    time.sleep(0.05)
    return kept


def status() -> bytes:
    """Server.GetStatus from the control port, one line."""
    with socket.create_connection(("127.0.0.1", 1705), timeout=30) as conn:
        conn.sendall(b'{"id":1,"jsonrpc":"2.0","method":"Server.GetStatus"}\r\n')
        line = b""
        while not line.endswith(b"\n"):
            chunk = conn.recv(1 << 16)
            if not chunk:
                break
            line += chunk
    return line


def main() -> int:
    """Run the clients; 0 when the status stays readable."""
    CONF.write_text(
        "[server]\nthreads = 0\nmdns_enabled = false\n[http]\nenabled = false\n"
        "[tcp-control]\nenabled = true\nbind_to_address = 127.0.0.1\nport = 1705\n"
        "[tcp-streaming]\nenabled = true\nbind_to_address = 127.0.0.1\nport = 1704\n"
        "[stream]\nsource = pipe:///tmp/snap.pcm?name=SoundTap&mode=create&sampleformat=46875:16:2&codec=pcm\n"
        "[logging]\nfilter = *:warning\nsink = stdout\n",
    )
    with LOG.open("w") as log:
        srv = subprocess.Popen(["snapserver", "-c", str(CONF)], stdout=log, stderr=subprocess.STDOUT)
    for _ in range(100):  # until the stream port listens
        try:
            socket.create_connection(("127.0.0.1", 1704), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)

    connect(hello("phone"))
    for i in range(2):
        connect(hello(f"big-{i}", "x" * 600_000))
    for i in range(100):
        connect(hello(f"burst-{i}"))
    again = connect(hello("phone"))

    line = status()
    try:
        groups = json.loads(line)["result"]["server"]["groups"]
        clients = [c["id"] for g in groups for c in g["clients"]]
    except (ValueError, KeyError) as err:
        print(f"status not read: {err}")
        clients = []
    srv.terminate()
    srv.wait(5)

    checks = [
        (len(line) <= STATUS_MAX, f"status {len(line)} bytes, at most {STATUS_MAX}"),
        (len(clients) <= CLIENTS_MAX, f"{len(clients)} clients, at most {CLIENTS_MAX}"),
        ("phone" in clients, "the device that plays along is still known"),
        (again, "the device connects again once the server is full"),
        (not any(c.startswith("big-") for c in clients), "no client with a 600 kB host name"),
    ]
    for good, what in checks:
        print(f"{what}: {'ok' if good else 'FAIL'}", flush=True)
    ok = all(good for good, _ in checks)
    print("PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
