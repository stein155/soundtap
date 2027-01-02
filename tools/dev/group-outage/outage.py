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

With BULK_S, a download takes the place of the holds, as librespot's on a SoundTouch 20
that leads: for BULK_S seconds the leader receives as fast as it can, and its
acknowledgements share its narrowed way out with the stream (leader_way_out). The queue
there is pfifo_fast's three bands (prio), so a socket's priority decides what goes first.
PASS when the download leaves at most 1 s of silence: each window's count has about 0.3 s
of noise (a settled stream has shown up to 318 ms), and a stream that waits behind the
acknowledgements loses most of the download's length.
"""

import array
import contextlib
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
PASS_BULK_SILENCE_MS = 1000
BULK_PORT = 5001  # the download's server


def speaker_conf() -> tuple[int, str, int]:
    """Return the speakers' buffer (ms), codec and sample rate from snapserver.conf."""
    text = Path("/snapserver.conf").read_text()
    buffer_ms = int(re.search(r"^buffer\s*=\s*(\d+)", text, re.MULTILINE).group(1))
    codec = re.search(r"codec=([^&\s]+)", text).group(1)
    # audio-bus.sh announces the Mixer tap's rate, 48000, in place of the file's
    return buffer_ms, codec, 48000


def tc(*args: str) -> None:
    """Run tc on the loopback link."""
    subprocess.run(["tc", "qdisc", *args], check=True)


def link(rate: str, *, lost: bool) -> None:
    """Set the loopback link: narrowed to rate, and dropping everything while lost."""
    tc("change", "dev", "lo", "root", "netem", "rate", rate, "delay", "5ms", "limit", str(QUEUE), *(["loss", "100%"] if lost else []))


def leader_way_out(rate: str) -> None:
    """Narrow the leader's way out to rate at one frame a packet, in pfifo_fast's bands.

    What the leader sends (the stream and the download's acknowledgements) shares a class at
    rate, counted as at least 1500 bytes a packet, because the SoundTouch 20's card is limited
    in frames, not bytes: 6600kbit is its 550 frames a second. What it receives (the download)
    and what the follower sends pass beside it: they travel on other links.
    """
    # one frame per packet, as on Wi-Fi: no 64 KB GSO packets
    subprocess.run(["ip", "link", "set", "lo", "gso_max_size", "1500", "gso_max_segs", "1"], check=True)
    tc("add", "dev", "lo", "root", "handle", "1:", "htb", "default", "10")
    subprocess.run(["tc", "class", "add", "dev", "lo", "parent", "1:", "classid", "1:10", "htb", "rate", rate, "mpu", "1500"], check=True)
    subprocess.run(["tc", "class", "add", "dev", "lo", "parent", "1:", "classid", "1:20", "htb", "rate", "10gbit", "quantum", "60000"], check=True)
    tc("add", "dev", "lo", "parent", "1:10", "handle", "10:", "prio")
    for match in (("sport", str(BULK_PORT)), ("dport", "1704")):
        subprocess.run(["tc", "filter", "add", "dev", "lo", "parent", "1:", "protocol", "ip", "u32", "match", "ip", *match, "0xffff", "flowid", "1:20"], check=True)


def bulk(seconds: float) -> None:
    """Download for seconds: send as much as a reader on BULK_PORT takes."""
    with socket.create_server(("127.0.0.1", BULK_PORT)) as listener:
        threading.Thread(target=lambda: drain(socket.create_connection(("127.0.0.1", BULK_PORT))), daemon=True).start()
        conn, _ = listener.accept()
        conn.settimeout(0.2)
        data, end = bytes(65536), time.monotonic() + seconds
        while time.monotonic() < end:
            with contextlib.suppress(TimeoutError):
                conn.send(data)
        conn.close()


def drain(conn: socket.socket) -> None:
    """Read and drop what comes on conn until it closes."""
    with conn:
        while conn.recv(65536):
            pass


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
            while piece := fifo.read(4096):  # about 21 ms: when a piece came is when it sounded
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
        what = "settled stream, 5 s" if hold is None else f"hold {hold:g} s" if hold > 0 else f"download {-hold:g} s"
        print(f"{what}: silence {silence} ms", flush=True)
        if os.environ.get("SHOWLOG"):  # second by second
            for sec in range(int(end - begin)):
                got = sum(n for at, n in sound if begin + sec + 0.2 <= at < begin + sec + 1.2)
                print(f"  {sec:3d} s: {max(0, rate - got) * 1000 // rate} ms", flush=True)
        if hold == PASS_HOLD:
            verdict = silence <= PASS_SILENCE_MS
        elif hold is not None and hold < 0:
            verdict = silence <= PASS_BULK_SILENCE_MS
    if os.environ.get("SHOWLOG"):
        print(text, flush=True)
    hard_syncs = len(re.findall(r"abs\(age > 500\)|pBuffer->full|pShortBuffer->full|pMiniBuffer->full", text))
    print(f"snapclient: {text.count('Connected to') - 1} reconnect(s), {text.count('Time sync request failed')} time sync timeout(s), {hard_syncs} hard sync(s)", flush=True)
    return verdict


def start_server(rate: int, codec: str, buffer_ms: int) -> subprocess.Popen:
    """Start snapserver on the loopback link and the signal into its pipe."""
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
    return srv


def main() -> int:
    """Run the holds or the download; 0 when the 2 s hold, or the download, is inaudible."""
    buffer_ms, codec, rate = speaker_conf()
    if os.environ.get("BUFFER_MS"):
        buffer_ms = int(os.environ["BUFFER_MS"])
    net_rate = os.environ.get("RATE") or ("6600kbit" if os.environ.get("BULK_S") else "3mbit")
    holds = [float(h) for h in (os.environ.get("HOLDS") or "2 3 4 5").split()]
    latency_ms = int(os.environ.get("LATENCY_MS") or "400")
    bulk_s = float(os.environ.get("BULK_S") or "0")
    what = f"a {bulk_s:g} s download" if bulk_s else f"holds {holds}"
    print(f"buffer {buffer_ms} ms, latency {latency_ms} ms, {codec} at {rate} Hz, link {net_rate}, {what}", flush=True)

    subprocess.run(["ip", "link", "set", "lo", "mtu", "1500"], check=True)
    if bulk_s:
        leader_way_out(net_rate)
    else:
        tc("add", "dev", "lo", "root", "netem", "rate", net_rate, "delay", "5ms", "limit", str(QUEUE))
    srv = start_server(rate, codec, buffer_ms)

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
    if bulk_s:
        start = time.monotonic()
        # its own process: in this one the sending loop would hold up the reader's thread
        subprocess.run([sys.executable, __file__, "--bulk", str(bulk_s)], check=True)
        time.sleep(RECOVER / 3)
        windows.append((start, time.monotonic(), -bulk_s))
        holds = []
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
        print(f"no {PASS_HOLD} s hold and no download, no verdict")
        return 0
    print("PASS" if verdict else "FAIL")
    return 0 if verdict else 1


if __name__ == "__main__":
    if sys.argv[1:2] == ["--bulk"]:
        bulk(float(sys.argv[2]))
        sys.exit(0)
    sys.exit(main())
