# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Holds the link between snapserver and snapclient and counts the silence after (check.sh).

snapserver streams a never-silent signal from its pipe with the speakers' format, codec and
buffer (snapserver.conf, BUFFER_MS to override). snapclient follows it at LATENCY_MS, as a
follower's chain, and writes what it plays. The loopback link runs with
1500-byte packets at RATE, 5 ms each way. After the stream settles, tc netem drops every
packet for each of HOLDS seconds in turn, with 15 s between, as a Wi-Fi link that goes away:
TCP retransmits and backs off as it would there. snapclient writes into a FIFO the stand-in
reads; what it does not write as sound in a window, zero frames and the time it writes
nothing (a reconnect), is the silence. PASS when the 2 s hold leaves at most 20 ms.
"""

import array
import json
import math
import os
import random
import re
import socket
import subprocess
import sys
import threading
import time
from pathlib import Path

FIFO = "/tmp/src.pcm"
OUT = "/tmp/out.pcm"
CONF = Path("/tmp/snapserver.conf")
SETTLE = 12.0  # s before the first hold
RECOVER = 15.0  # s after each hold
QUEUE = 100  # packets the narrowed link may queue
PASS_HOLD, PASS_SILENCE_MS = 2, 20


def speaker_conf() -> tuple[int, str, int]:
    """Return the speakers' buffer (ms), codec and sample rate from snapserver.conf."""
    text = Path("/snapserver.conf").read_text()
    buffer_ms = int(re.search(r"^buffer\s*=\s*(\d+)", text, re.MULTILINE).group(1))
    codec = re.search(r"codec=([^&\s]+)", text).group(1)
    rate = int(re.search(r"sampleformat=(\d+):16:2", text).group(1))
    return buffer_ms, codec, rate


def tc(*args: str) -> None:
    """Run tc on the loopback link."""
    subprocess.run(["tc", "qdisc", *args], check=True)


def link(rate: str, *, lost: bool) -> None:
    """Set the loopback link: narrowed to rate, and dropping everything while lost."""
    tc("change", "dev", "lo", "root", "netem", "rate", rate, "delay", "5ms", "limit", str(QUEUE), *(["loss", "100%"] if lost else []))


def signal(rate: int) -> bytes:
    """Return 2 s of a tone with a little noise, never zero, about as dense as music in FLAC."""
    rnd = random.Random(1)
    samples = array.array("h")
    for n in range(2 * rate):
        v = 12000 + int(8000 * math.sin(2 * math.pi * 440 * n / rate))
        samples.extend((v + rnd.randint(-256, 255), v + rnd.randint(-256, 255)))
    return samples.tobytes()


def writer(rate: int) -> None:
    """Write the signal into the pipe, 20 ms at a time, in real time."""
    data = signal(rate)
    block = rate // 50 * 4
    while not Path(FIFO).exists():
        time.sleep(0.05)
    fd = os.open(FIFO, os.O_WRONLY)
    due, at = time.monotonic(), 0
    while True:
        if at + block > len(data):
            at = 0
        try:
            os.write(fd, data[at : at + block])
        except BrokenPipeError:
            return
        at += block
        due += 0.02
        time.sleep(max(0, due - time.monotonic()))


def set_latency(ms: int) -> None:
    """Client.SetLatency on the control port, as soundtapd sends it."""
    with socket.create_connection(("127.0.0.1", 1705), timeout=5) as ctl:
        req = {"id": 1, "jsonrpc": "2.0", "method": "Client.SetLatency", "params": {"id": "follower", "latency": ms}}
        ctl.sendall(json.dumps(req).encode() + b"\r\n")
        ctl.recv(4096)


def reader(sound: list[tuple[float, int]]) -> None:
    """Read snapclient's output, and note when each piece came and how many frames sounded."""
    rest = b""
    while True:
        with Path(OUT).open("rb", buffering=0) as fifo:  # again after each reconnect
            while piece := fifo.read(65536):
                data = rest + piece
                whole = len(data) - len(data) % 4
                data, rest = data[:whole], data[whole:]
                frames = array.array("I", data)
                sound.append((time.monotonic(), len(frames) - frames.count(0)))


def report(windows: list[tuple[float, float, float | None]], sound: list[tuple[float, int]], rate: int, text: str) -> bool | None:
    """Print the silence in each window and snapclient's counts; the 2 s hold's verdict."""
    verdict = None
    for begin, end, hold in windows:
        # what came as sound from the window's start on, against the frames it lasts
        heard = sum(n for at, n in sound if begin + 0.2 <= at < end + 0.2)
        silence = max(0, int((end - begin) * rate) - heard) * 1000 // rate
        what = "settled stream, 5 s" if hold is None else f"hold {hold:g} s"
        print(f"{what}: silence {silence} ms", flush=True)
        if hold == PASS_HOLD:
            verdict = silence <= PASS_SILENCE_MS
    if os.environ.get("SHOWLOG"):
        print(text, flush=True)
    hard_syncs = len(re.findall(r"abs\(age > 500\)|pBuffer->full|pShortBuffer->full|pMiniBuffer->full", text))
    print(f"snapclient: {text.count('Connected to') - 1} reconnect(s), {text.count('Time sync request failed')} time sync timeout(s), {hard_syncs} hard sync(s)", flush=True)
    return verdict


def main() -> int:
    """Run the holds; 0 when the 2 s hold is inaudible."""
    buffer_ms, codec, rate = speaker_conf()
    if os.environ.get("BUFFER_MS"):
        buffer_ms = int(os.environ["BUFFER_MS"])
    net_rate = os.environ.get("RATE") or "3mbit"
    holds = [float(h) for h in (os.environ.get("HOLDS") or "2 3 4 5").split()]
    latency_ms = int(os.environ.get("LATENCY_MS") or "400")
    print(f"buffer {buffer_ms} ms, latency {latency_ms} ms, {codec} at {rate} Hz, link {net_rate}, holds {holds}", flush=True)

    subprocess.run(["ip", "link", "set", "lo", "mtu", "1500"], check=True)
    tc("add", "dev", "lo", "root", "netem", "rate", net_rate, "delay", "5ms", "limit", str(QUEUE))
    CONF.write_text(
        "[server]\nthreads = 0\nmdns_enabled = false\n[http]\nenabled = false\n"
        "[tcp-control]\nenabled = true\nbind_to_address = 127.0.0.1\nport = 1705\n"
        "[tcp-streaming]\nenabled = true\nbind_to_address = 127.0.0.1\nport = 1704\n"
        f"[stream]\nsource = pipe://{FIFO}?name=SoundTap&mode=create&sampleformat={rate}:16:2&codec={codec}&chunk_ms=20\n"
        f"buffer = {buffer_ms}\n[logging]\nfilter = *:warning,ControlSessionTCP:fatal\nsink = stdout\n",
    )
    srv = subprocess.Popen(["snapserver", "-c", str(CONF)], stdout=subprocess.DEVNULL)
    for _ in range(100):  # until the stream port listens
        try:
            socket.create_connection(("127.0.0.1", 1704), timeout=1).close()
            break
        except OSError:
            time.sleep(0.1)
    threading.Thread(target=writer, args=(rate,), daemon=True).start()

    os.mkfifo(OUT)
    sound: list[tuple[float, int]] = []
    threading.Thread(target=reader, args=(sound,), daemon=True).start()
    log: list[str] = []
    cli = subprocess.Popen(
        ["snapclient", "--player", f"file:filename={OUT}", "--hostID", "follower", "--mixer", "none", "--logsink", "stderr", "--logfilter", "*:info", "tcp://127.0.0.1:1704"],
        stderr=subprocess.PIPE,
        text=True,
    )
    threading.Thread(target=lambda: log.extend(cli.stderr), daemon=True).start()
    t0 = time.monotonic()
    time.sleep(2)
    set_latency(latency_ms)
    time.sleep(SETTLE - 2)

    windows = [(t0 + SETTLE - 5, t0 + SETTLE, None)]  # the settled stream, before the holds
    for hold in holds:
        start = time.monotonic()
        link(net_rate, lost=True)
        time.sleep(hold)
        link(net_rate, lost=False)
        time.sleep(RECOVER)
        windows.append((start, time.monotonic(), hold))
    cli.terminate()
    cli.wait(5)
    srv.terminate()
    srv.wait(5)

    verdict = report(windows, sound, rate, "".join(log))
    if verdict is None:
        print(f"no {PASS_HOLD} s hold, no verdict")
        return 0
    print("PASS" if verdict else "FAIL")
    return 0 if verdict else 1


if __name__ == "__main__":
    sys.exit(main())
