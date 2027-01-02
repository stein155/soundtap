# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
"""Serve dlload.sh's downloads from the test computer, each at the rate it asks for.

GET /dl?size=<bytes>&rate=<bytes per second, 0 for full speed>&phase=<name> sends that many
zero bytes, paced in 16 KiB writes. GET /stop ends every running download and refuses every
later one, so the speaker's script stops at once; the runner calls it the moment somebody
uses a speaker. One log line per download on stdout: UTC start, client, phase, size, asked
rate, seconds, reached rate, and ok or the reason it ended early.

    python3 dlserve.py [port, default 8765]
"""

import sys
import threading
import time
from datetime import UTC, datetime
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

BLOCK = bytes(16384)
stopped = threading.Event()


def log(*parts: object) -> None:
    """Print one line, led by the UTC time to 10 ms."""
    print(datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%S.%fZ")[:-4], *parts, flush=True)


class Handler(BaseHTTPRequestHandler):
    """Answers /dl and /stop."""

    def log_message(self, *_: object) -> None:
        """Leave out the per-request line: do_GET logs one per download."""

    def do_GET(self) -> None:
        """Send one download at its rate, or stop them all."""
        url = urlparse(self.path)
        if url.path == "/stop":
            stopped.set()
            log("stop asked by", self.client_address[0])
            self.send_response(200)
            self.end_headers()
            return
        if url.path != "/dl" or stopped.is_set():
            self.send_error(503 if stopped.is_set() else 404)
            return
        q = {k: v[0] for k, v in parse_qs(url.query).items()}
        size, rate, phase = int(q.get("size", "0")), int(q.get("rate", "0")), q.get("phase", "-")
        self.send_response(200)
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("Content-Length", str(size))
        self.end_headers()
        start, sent, why = time.monotonic(), 0, "ok"
        try:
            while sent < size:
                if stopped.is_set():
                    why = "stopped"
                    break
                n = min(len(BLOCK), size - sent)
                self.wfile.write(BLOCK[:n])
                sent += n
                if rate > 0:
                    ahead = start + sent / rate - time.monotonic()
                    if ahead > 0:
                        time.sleep(ahead)
        except OSError as e:
            why = type(e).__name__
        secs = time.monotonic() - start
        log(self.client_address[0], phase, size, rate, f"{secs:.2f}s", f"{sent / max(secs, 1e-3):.0f}B/s", why)
        if why == "stopped":
            self.close_connection = True


def main() -> None:
    """Serve until killed."""
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8765
    log("serving on port", port)
    ThreadingHTTPServer(("", port), Handler).serve_forever()


if __name__ == "__main__":
    main()
