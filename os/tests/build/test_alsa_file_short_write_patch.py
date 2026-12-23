# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
# SPDX-FileCopyrightText: 2000 Abramo Bagnara <abramo@alsa-project.org>

"""alsa-lib 1.2.13 is patched so the file plugin writes the rest after a short write.

Every player writes to ALSA "default", which /etc/asound.conf.bus sends through the file plugin
into the source bus FIFO. snd_pcm_file_write_bytes() stopped at a short write and kept the
rest in its buffer; drop, drain and reset then assert the buffer is empty. The fd is blocking,
so a short write is a signal during it, such as the TERM bt.sh sends bluealsa-aplay when a
stream ends: the player aborted with "Assertion failed: file->wbuf_used_bytes == 0
(pcm_file.c: snd_pcm_file_drop: 531)".

The test applies the patch to snd_pcm_file_write_bytes() as 1.2.13 has it, compiles it with a
write() whose first call comes back short, and reads what is left in the buffer.
"""
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCH = ROOT / "os/board/common/patches/alsa-lib/0001-pcm_file-write-the-rest-after-a-short-write.patch"

# src/pcm/pcm_file.c of alsa-lib 1.2.13: safe_write() and snd_pcm_file_write_bytes().
SOURCE_1_2_13 = """\
static ssize_t safe_write(int fd, const void *buf, size_t len)
{
\twhile (1) {
\t\tssize_t r = write(fd, buf, len);
\t\tif (r < 0) {
\t\t\tif (errno == EINTR)
\t\t\t\tcontinue;
\t\t\tif (errno == EPIPE)
\t\t\t\treturn -EIO;
\t\t\treturn -errno;
\t\t}
\t\treturn r;
\t}
}

static int snd_pcm_file_write_bytes(snd_pcm_t *pcm, size_t bytes)
{
\tsnd_pcm_file_t *file = pcm->private_data;
\tsnd_pcm_sframes_t err = 0;
\tassert(bytes <= file->wbuf_used_bytes);

\tif (file->format == SND_PCM_FILE_FORMAT_WAV &&
\t    !file->wav_header.fmt) {
\t\terr = write_wav_header(pcm);
\t\tif (err < 0) {
\t\t\tfile->wbuf_used_bytes = 0;
\t\t\tfile->file_ptr_bytes = 0;
\t\t\treturn err;
\t\t}
\t}

\twhile (bytes > 0) {
\t\tsize_t n = bytes;
\t\tsize_t cont = file->wbuf_size_bytes - file->file_ptr_bytes;
\t\tif (n > cont)
\t\t\tn = cont;
\t\terr = safe_write(file->fd, file->wbuf + file->file_ptr_bytes, n);
\t\tif (err < 0) {
\t\t\tfile->wbuf_used_bytes = 0;
\t\t\tfile->file_ptr_bytes = 0;
\t\t\tSYSERR("%s write failed, file data may be corrupt", file->fname);
\t\t\treturn err;
\t\t}
\t\tbytes -= err;
\t\tfile->wbuf_used_bytes -= err;
\t\tfile->file_ptr_bytes += err;
\t\tif (file->file_ptr_bytes == file->wbuf_size_bytes)
\t\t\tfile->file_ptr_bytes = 0;
\t\tfile->filelen += err;
\t\tif ((snd_pcm_uframes_t)err != n)
\t\t\tbreak;
\t}
\treturn 0;
}
"""

# Just enough of alsa-lib's types for the two functions, and a write() that a signal cuts
# short once: 10 bytes of the first call (none with the argument "zero"), then all it is given.
HARNESS = r"""
#include <assert.h>
#include <errno.h>
#include <stdio.h>
#include <string.h>
#include <sys/types.h>

typedef long snd_pcm_sframes_t;
typedef unsigned long snd_pcm_uframes_t;
enum { SND_PCM_FILE_FORMAT_RAW, SND_PCM_FILE_FORMAT_WAV };
typedef struct {
	int format, fd;
	struct { int fmt; } wav_header;
	char *wbuf, *fname;
	size_t wbuf_size_bytes, wbuf_used_bytes, file_ptr_bytes, filelen;
} snd_pcm_file_t;
typedef struct { snd_pcm_file_t *private_data; } snd_pcm_t;
#define SYSERR(...) fprintf(stderr, __VA_ARGS__)
static int write_wav_header(snd_pcm_t *pcm) { (void)pcm; return 0; }

static char out[64];
static size_t out_len;
static int calls, zero;
static ssize_t short_write(int fd, const void *buf, size_t len) {
	(void)fd;
	if (calls++ == 0 && len > 10)
		len = zero ? 0 : 10;
	memcpy(out + out_len, buf, len);
	out_len += len;
	return len;
}
#define write short_write
#include "pcm_file.c"

int main(int argc, char **argv) {
	zero = argc > 1 && strcmp(argv[1], "zero") == 0;
	char wbuf[64];
	for (int i = 0; i < 64; i++)
		wbuf[i] = i;
	snd_pcm_file_t file = { SND_PCM_FILE_FORMAT_RAW, 1, { 0 }, wbuf, "bus", 64, 64, 0, 0 };
	snd_pcm_t pcm = { &file };
	int err = snd_pcm_file_write_bytes(&pcm, 64);
	printf("err %d, left %zu, written %zu, same %d\n", err, file.wbuf_used_bytes, out_len,
		memcmp(out, wbuf, out_len) == 0);
	return 0;
}
"""


def run_harness(src: Path, *args: str) -> str:
    """Compile the harness around `src`/pcm_file.c, run it with `args` and return what it printed."""
    (src / "harness.c").write_text(HARNESS)
    cc = subprocess.run(["cc", "-std=gnu11", "-Wall", "-Werror", "-Wno-unused-function", "-I", str(src), "-o", str(src / "harness"),
                         str(src / "harness.c")], check=False, capture_output=True, text=True, timeout=120)
    if cc.returncode != 0:
        raise AssertionError(cc.stderr)
    return subprocess.run([str(src / "harness"), *args], check=True, capture_output=True, text=True, timeout=30).stdout.strip()


@unittest.skipUnless(shutil.which("cc"), "no C compiler")
class AlsaFileShortWrite(unittest.TestCase):
    """A short write to the bus FIFO leaves nothing in the file plugin's buffer."""

    def test_unpatched_keeps_the_rest(self) -> None:
        """Without the patch 54 bytes stay behind: the state drop's assert aborts on."""
        with tempfile.TemporaryDirectory() as d:
            (Path(d) / "pcm_file.c").write_text(SOURCE_1_2_13)
            self.assertEqual(run_harness(Path(d)), "err 0, left 54, written 10, same 1")

    def test_patch_writes_the_rest(self) -> None:
        """With the patch the rest is written, in order, and the buffer is empty."""
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "src/pcm"
            src.mkdir(parents=True)
            (src / "pcm_file.c").write_text(SOURCE_1_2_13)
            r = subprocess.run(["git", "apply", "-"], input=PATCH.read_text(), cwd=d, check=False,
                               capture_output=True, text=True, timeout=30)
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertEqual(run_harness(src), "err 0, left 0, written 64, same 1")
            # A write of nothing would never end the loop: it fails like an error instead.
            self.assertEqual(run_harness(src, "zero"), "err -5, left 0, written 0, same 1")


if __name__ == "__main__":
    unittest.main()
