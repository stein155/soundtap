# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""bluez-alsa 4.3.1 is patched to log a PCM overrun at most once a second.

When a phone's stream arrives faster than bluealsa-aplay reads it (a sender that stalls and
then bursts), bluealsa drops audio on every decoded write and logged "Dropping PCM frames: PCM
overrun" for each one: 300 to 400 lines a second on an ST10 with a computer as the phone, which
rotated the 256 KiB log within seconds and pushed all other lines out of it and out of the
tail saved to flash. The patch keeps the warning but logs one line a second at most, with the
audio dropped since the last line and how long ago that was.

The test applies the patch to io_pcm_write() as 4.3.1 has it, compiles the result against a
full non-blocking pipe and counts the lines.
"""
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCH = ROOT / "os/board/common/patches/bluez-alsa/0001-io-rate-limit-the-pcm-overrun-warning.patch"

# src/io.c of bluez-alsa 4.3.1: the includes and io_pcm_write(), with the line before it.
SOURCE_4_3_1 = """\
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <pthread.h>
#include <stdbool.h>
#include <stdint.h>
#include <string.h>
#include <unistd.h>

#include <glib.h>

static int before(void) {
\treturn 0;
}

/**
 * Write PCM signal to the transport PCM FIFO. */
ssize_t io_pcm_write(
\t\tstruct ba_transport_pcm *pcm,
\t\tconst void *buffer,
\t\tsize_t samples) {

\tpthread_mutex_lock(&pcm->mutex);

\tconst int fd = pcm->fd;
\tconst uint8_t *buffer_ = buffer;
\tsize_t len = samples * BA_TRANSPORT_PCM_FORMAT_BYTES(pcm->format);
\tssize_t ret;

\tdo {

\t\tif ((ret = write(fd, buffer_, len)) == -1)
\t\t\tswitch (errno) {
\t\t\tcase EINTR:
\t\t\t\tcontinue;
\t\t\tcase EAGAIN:
\t\t\t\t/* If the client is so slow that the FIFO fills up, then it
\t\t\t\t * is inevitable that audio frames will be eventually be
\t\t\t\t * dropped in the bluetooth controller if we block here.
\t\t\t\t * It is better that we discard frames here so that the
\t\t\t\t * decoder is not interrupted. */
\t\t\t\twarn("Dropping PCM frames: %s", "PCM overrun");
\t\t\t\tret = len;
\t\t\t\tbreak;
\t\t\tcase EPIPE:
\t\t\t\t/* This errno value will be received only, when the SIGPIPE
\t\t\t\t * signal is caught, blocked or ignored. */
\t\t\t\tdebug("PCM client closed connection: %d", fd);
\t\t\t\tba_transport_pcm_release(pcm);
\t\t\t\tret = 0;
\t\t\t\t/* fall-through */
\t\t\tdefault:
\t\t\t\tgoto final;
\t\t\t}

\t\tbuffer_ += ret;
\t\tlen -= ret;

\t} while (len != 0);

\t/* It is guaranteed, that this function will write data atomically. */
\tret = samples;

final:
\tpthread_mutex_unlock(&pcm->mutex);
\treturn ret;
}
"""

# Drives io_pcm_write() into a full non-blocking pipe, as bluealsa's PCM FIFO is when
# bluealsa-aplay falls behind: 300 writes of 10 ms each at once, then one more after a second.
HARNESS = r"""
#include <fcntl.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <sys/types.h>
#include <time.h>
#include <unistd.h>

#define BA_TRANSPORT_PCM_FORMAT_BYTES(format) (((format) >> 8) & 0x3F)
struct ba_transport_pcm {
	pthread_mutex_t mutex;
	int fd;
	unsigned int format;
	unsigned int channels;
	unsigned int sampling;
};
static void ba_transport_pcm_release(struct ba_transport_pcm *pcm) { (void)pcm; }
#define warn(M, ...) printf(M "\n", ## __VA_ARGS__)
#define debug(M, ...) do {} while (0)

#include "io.c"

int main(void) {
	static int16_t buffer[441 * 2]; /* 10 ms of 44.1 kHz stereo */
	int p[2];
	if (pipe(p) != 0 || fcntl(p[1], F_SETFL, O_NONBLOCK) != 0)
		return 2;
	while (write(p[1], buffer, sizeof(buffer)) > 0)
		continue;
	struct ba_transport_pcm pcm = { PTHREAD_MUTEX_INITIALIZER, p[1], 0x8210, 2, 44100 };
	for (int i = 0; i < 300; i++)
		if (io_pcm_write(&pcm, buffer, 441 * 2) != 441 * 2)
			return 3;
	const struct timespec pause = { 1, 100000000 };
	nanosleep(&pause, NULL);
	if (io_pcm_write(&pcm, buffer, 441 * 2) != 441 * 2)
		return 3;
	return 0;
}
"""


def git_apply(patch: str, d: Path) -> subprocess.CompletedProcess[str]:
    """Write the 4.3.1 source under `d`/src and apply `patch` to it."""
    (d / "src").mkdir()
    (d / "src/io.c").write_text(SOURCE_4_3_1)
    return subprocess.run(["git", "apply", "-"], input=patch, cwd=d, check=False, capture_output=True, text=True, timeout=30)


def run_harness(src: Path) -> list[str]:
    """Compile the harness around `src`/io.c, run it and return the lines it logged."""
    (src / "glib.h").write_text("")
    (src / "harness.c").write_text(HARNESS)
    cc = subprocess.run(["cc", "-std=gnu11", "-Wall", "-Werror", "-Wno-unused-function", "-pthread", "-I", str(src), "-o", str(src / "harness"), str(src / "harness.c")],
                        check=False, capture_output=True, text=True, timeout=120)
    if cc.returncode != 0:
        raise AssertionError(cc.stderr)
    r = subprocess.run([str(src / "harness")], check=True, capture_output=True, text=True, timeout=30)
    return r.stdout.splitlines()


@unittest.skipUnless(shutil.which("cc"), "no C compiler")
class BluealsaOverrunPatch(unittest.TestCase):
    """A PCM overrun is logged once a second at most, with what it dropped."""

    def test_unpatched_logs_every_write(self) -> None:
        """Without the patch, each dropped write is a line: the flood seen on the ST10."""
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "src"
            src.mkdir()
            (src / "io.c").write_text(SOURCE_4_3_1)
            self.assertEqual(len(run_harness(src)), 301)

    def test_patch_logs_once_a_second_with_the_audio_dropped(self) -> None:
        """The first drop logs at once; the 299 drops in that second come out a second later."""
        with tempfile.TemporaryDirectory() as d:
            r = git_apply(PATCH.read_text(), Path(d))
            self.assertEqual(r.returncode, 0, r.stderr)
            first, second = run_harness(Path(d) / "src")
            # The first line's time is since boot: there was no line before it.
            self.assertRegex(first, r"^Dropping PCM frames: PCM overrun: 10 ms of audio in the last \d+ s$")
            self.assertEqual(second, "Dropping PCM frames: PCM overrun: 3000 ms of audio in the last 1 s")


if __name__ == "__main__":
    unittest.main()
