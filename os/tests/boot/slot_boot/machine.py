# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""One power-on of the simulated speaker: QEMU's am335x machine, its console and its memory."""
import os
import socket
import subprocess
import tempfile
import time
from collections.abc import Callable
from pathlib import Path
from types import TracebackType
from typing import Self

QEMU = Path("/opt/soundtap-boot/qemu-system-arm")
RAM = 0x80000000
# Linux keeps its log in its own image, at the start of RAM.
LOG_WINDOW = 24 * 1024 * 1024
POLL = 0.05
# An instruction takes 2^6 ns.
INSTRUCTION_SHIFT = 6


class Machine:
    """A speaker with its power on. The NAND file is the chip: what U-Boot saves stays in it.

    A new Machine on the same file is a power cut and a cold start: RAM and the RTC's scratch
    registers start empty. A reset U-Boot asks for is a warm one, inside the same Machine.
    """

    def __init__(self, uboot: Path, chip: Path, module: str, adc: int) -> None:
        """Switch the speaker on."""
        self._work = tempfile.TemporaryDirectory(prefix="speaker.")
        work = Path(self._work.name)
        self._console, self._monitor, self._ram = work / "console", work / "monitor", work / "ram"
        self._process = subprocess.Popen(
            [str(QEMU), "-M", "am335x", "-m", "128", "-display", "none", "-nic", "none", "-no-user-config", "-nodefaults",
             "-monitor", f"unix:{self._monitor},server=on,wait=off",
             "-serial", f"file:{self._console}", "-serial", "null", "-serial", "null", "-serial", "null",
             # Time as the count of instructions, so a wait in U-Boot costs none and a busy runner
             # makes no difference to what happens.
             "-icount", f"shift={INSTRUCTION_SHIFT},sleep=off", "-bios", str(uboot)],
            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
            env=dict(os.environ, AM335X_NAND=str(chip), AM335X_ADC=str(adc), AM335X_MODULE=module.upper(), AM335X_KEYS="0"))

    def __enter__(self) -> Self:
        """Return the speaker, switched on."""
        return self

    def __exit__(self, kind: type[BaseException] | None, error: BaseException | None, trace: TracebackType | None) -> None:
        """Cut the power."""
        self._process.kill()
        self._process.communicate()
        self._work.cleanup()

    def console(self) -> str:
        """Return what the console (UART0) said since the power came on."""
        raw = self._console.read_bytes() if self._console.exists() else b""
        return raw.decode("ascii", "replace").replace("\r", "")

    def wait(self, done: Callable[[], bool], seconds: float) -> bool:
        """Wait until done() holds, at most this long; return whether it does."""
        end = time.monotonic() + seconds
        while not done():
            if self._process.poll() is not None:
                msg = f"QEMU stopped by itself: {self._process.stderr.read().decode(errors='replace')}"
                raise SystemExit(msg)
            if time.monotonic() > end:
                return False
            time.sleep(POLL)
        return True

    def memory(self) -> bytes:
        """Return the start of RAM, where Linux and its log are."""
        with socket.socket(socket.AF_UNIX) as monitor:
            monitor.settimeout(60)
            monitor.connect(str(self._monitor))
            self._prompt(monitor)
            monitor.sendall(f'pmemsave {RAM:#x} {LOG_WINDOW:#x} "{self._ram}"\n'.encode())
            self._prompt(monitor)
        return self._ram.read_bytes()

    @staticmethod
    def _prompt(monitor: socket.socket) -> None:
        said = b""
        while not said.endswith(b"(qemu) "):
            more = monitor.recv(4096)
            if not more:
                msg = "QEMU's monitor closed"
                raise SystemExit(msg)
            said += more
