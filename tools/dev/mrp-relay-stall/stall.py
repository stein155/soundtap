# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""A Home tile relay client that stops answering must not stall AirPlay for other senders.

MODE=stall (the default):

Sets up a relay stream as the iPhone does (transient pairing, remote-control SETUP, event
channel, type-130 SETUP without a seed), then stops reading its event channel, with a small
receive buffer so the receiver's writes fill it quickly. It feeds 'M' frames of 256 KiB into
/tmp/shairport-sync-mrp as soundtapd does, and meanwhile times OPTIONS requests from a second
sender on fresh connections. Exits 0 when every OPTIONS is answered within LIMIT seconds.

MODE=race: a second relay client disconnects while the post is still stuck on the silent
first one, so its connection's cleanup runs while the post holds a reference on it. Exits 0
when shairport-sync (an ASan build) reports no memory error and still answers OPTIONS.
"""
import asyncio
import os
import plistlib
import socket
import struct
import sys
import threading
import time
import uuid
from pathlib import Path

from pyatv.auth.hap_pairing import TRANSIENT_CREDENTIALS
from pyatv.protocols.airplay.auth import verify_connection
from pyatv.support.http import HttpConnection, HttpResponse, http_connect

HOST, PORT, PIPE, LOG = "127.0.0.1", 7000, "/tmp/shairport-sync-mrp", Path("/tmp/sps.log")
LIMIT, SECONDS, FRAME = 1.0, 25, 256 * 1024
BP = {"Content-Type": "application/x-apple-binary-plist"}


async def relay() -> tuple[HttpConnection, socket.socket]:
    """Set up a relay stream as the iPhone does; return the RTSP connection and the event socket."""
    conn = await http_connect(HOST, PORT)
    post = conn.post

    async def no_pin(path: str, *args: object, **kwargs: object) -> HttpResponse | None:
        # Transient pairing asks for no PIN; skip the request that would show one.
        return None if path == "/pair-pin-start" else await post(path, *args, **kwargs)

    conn.post = no_pin
    await verify_connection(TRANSIENT_CREDENTIALS, conn)
    body = {"isRemoteControlOnly": True, "timingProtocol": "None"}
    r = await conn.send_and_receive("SETUP", "rtsp://x/1", protocol="RTSP/1.0", headers=BP,
                                    body=plistlib.dumps(body, fmt=plistlib.FMT_BINARY))
    port = plistlib.loads(r.body)["eventPort"]
    ev = socket.socket()
    ev.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 4096)  # never read: fills at once
    ev.connect((HOST, port))
    await conn.send_and_receive("RECORD", "rtsp://x/1", protocol="RTSP/1.0")
    stream = {"channelID": str(uuid.uuid4()).upper(), "controlType": 1, "type": 130,
              "clientTypeUUID": "1910A70F-DBC0-4242-AF95-115DB30604E1",
              "clientUUID": str(uuid.uuid4()).upper()}
    r = await conn.send_and_receive("SETUP", "rtsp://x/1", protocol="RTSP/1.0", headers=BP,
                                    body=plistlib.dumps({"streams": [stream]}, fmt=plistlib.FMT_BINARY))
    print("relay stream set up:", plistlib.loads(r.body)["streams"][0], flush=True)
    return conn, ev


def feed(stop: threading.Event) -> None:
    """Write 'M' frames into shairport-sync's MediaRemote FIFO, as soundtapd does, until stop."""
    fd = os.open(PIPE, os.O_WRONLY)  # shairport-sync creates the FIFO and reads it
    payload = b"\x00" * FRAME
    try:
        while not stop.is_set():
            os.write(fd, b"M" + struct.pack(">I", len(payload)) + payload)
            time.sleep(0.2)
    except BrokenPipeError:
        print("shairport-sync stopped reading the FIFO", flush=True)
    os.close(fd)


def options() -> float:
    """Time one OPTIONS request from another sender on a fresh connection."""
    start = time.monotonic()
    try:
        with socket.create_connection((HOST, PORT), timeout=10) as s:
            s.sendall(b"OPTIONS * RTSP/1.0\r\nCSeq: 1\r\nUser-Agent: AirPlay/700\r\n\r\n")
            s.recv(4096)
    except OSError as err:
        print(f"OPTIONS failed: {err}", flush=True)
        return float("inf")
    return time.monotonic() - start


async def race() -> int:
    """Disconnect a relay client while a post holds a reference on it; 0 when nothing broke."""
    # shairport-sync frees a finished connection's slot when it next accepts one, and posts to
    # its connections in slot order. Let the last OPTIONS probe finish, so the silent client
    # reuses its slot and comes first, and the post is stuck there before the second one.
    await asyncio.sleep(1)
    silent, silent_ev = await relay()
    gone, gone_ev = await relay()
    stop = threading.Event()
    threading.Thread(target=feed, args=(stop,), daemon=True).start()
    silent_ev.settimeout(20)
    silent_ev.recv(1, socket.MSG_PEEK)  # the post has reached the silent client and waits there
    gone_ev.close()
    gone.close()
    await asyncio.sleep(8)  # the post times out on the silent client, then reaches the gone one
    stop.set()
    took = await asyncio.to_thread(options)
    log = LOG.read_text(errors="replace")
    ok = "AddressSanitizer" not in log and took < LIMIT
    if not ok:
        print(log[log.find("==ERROR"):][:3000] if "==ERROR" in log else log[-2000:], flush=True)
    print(f"{'PASS' if ok else 'FAIL'}: disconnect during a post; OPTIONS {took:.2f} s", flush=True)
    silent_ev.close()
    silent.close()
    return 0 if ok else 1


async def main() -> int:
    """Run the check; 0 when every OPTIONS was answered in time."""
    if not Path(PIPE).exists():
        os.mkfifo(PIPE)
    for _ in range(100):  # an ASan build starts slowly
        if options() < LIMIT:
            break
        await asyncio.sleep(0.2)
    if os.environ.get("MODE") == "race":
        return await race()
    conn, ev = await relay()
    stop = threading.Event()
    threading.Thread(target=feed, args=(stop,), daemon=True).start()
    worst, deadline = 0.0, time.monotonic() + SECONDS
    while time.monotonic() < deadline:
        took = await asyncio.to_thread(options)
        worst = max(worst, took)
        print(f"OPTIONS answered in {took:.2f} s", flush=True)
        await asyncio.sleep(0.5)
    stop.set()
    ok = worst < LIMIT
    print(f"{'PASS' if ok else 'FAIL'}: slowest OPTIONS {worst:.2f} s (limit {LIMIT} s)", flush=True)
    ev.close()
    conn.close()
    return 0 if ok else 1


sys.exit(asyncio.run(main()))
