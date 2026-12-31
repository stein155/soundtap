# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors
# SPDX-FileCopyrightText: 2013 Tom Cocagne

"""shairport-sync 5.6 is patched so the AirPlay 2 pairing salt always goes out as 16 bytes.

srp_create_salted_verification_key() in pair_ap/pair_homekit.c draws a 128-bit salt with
gcry_mpi_randomize, which does not set the top bit, and sends bnum_num_bytes(s) bytes of it.
About 1 salt in 256 has a top byte of 0 and went out as 15 bytes; OwnTone refuses a salt that
is not 16 bytes, so that connection failed.

The test applies the patch to the function as 5.6 has it and compiles it with a stand-in for
libgcrypt's numbers whose first random draw has a top byte of 0. It checks the length sent and
the length x was hashed over: the fix must draw again, not pad, or a sender that hashes all
16 bytes would find another x.
"""
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PATCH = ROOT / "os/package/soundtap-shairport-sync/0016-send-a-16-byte-pairing-salt.patch"

# pair_ap/pair_homekit.c of shairport-sync 5.6: srp_create_salted_verification_key().
SOURCE_5_6 = """\
static int
srp_create_salted_verification_key(enum hash_alg alg,
                                   SRP_NGType ng_type, const char *username,
                                   const unsigned char *password, int len_password,
                                   unsigned char **bytes_s, int *len_s,
                                   unsigned char **bytes_v, int *len_v,
                                   const char *n_hex, const char *g_hex )
{
  bnum s, v, x;
  NGConstant *ng;

  bnum_new(s);
  bnum_new(v);
  x = NULL;

  ng = new_ng(ng_type, n_hex, g_hex);

  *bytes_s = NULL;
  *bytes_v = NULL;

  if (!s || !v || !ng)
    goto error;

  bnum_random(s, 128); // MODIFIED from csrp's BN_rand(s, 32, -1, 0)
#ifdef DEBUG_PAIR
  bnum_dump("Random value of s:\\n", s);
#endif

  x = calculate_x(alg, s, username, password, len_password);
  if (!x)
    goto error;

  bnum_modexp(v, ng->g, x, ng->N);

  *len_s = bnum_num_bytes(s);
  *len_v = bnum_num_bytes(v);

  *bytes_s = malloc(*len_s);
  *bytes_v = malloc(*len_v);
  if (!(*bytes_s) || !(*bytes_v))
    goto error;

  bnum_bn2bin(s, (unsigned char *) *bytes_s, *len_s);
  bnum_bn2bin(v, (unsigned char *) *bytes_v, *len_v);

  free_ng(ng);
  bnum_free(s);
  bnum_free(v);
  bnum_free(x);
  return 0;

 error:
  free(*bytes_s);
  free(*bytes_v);
  free_ng(ng);
  bnum_free(s);
  bnum_free(v);
  bnum_free(x);
  return -1;
}
"""

# A number is 16 big-endian bytes. bnum_random() hands out the scripted draws in turn: the
# first has a top byte of 0, the second does not. calculate_x() notes how many bytes of the
# salt it was given, the way H_ns() hashes bnum_num_bytes() of it.
HARNESS = r"""
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct { unsigned char b[16]; } *bnum;
typedef struct { bnum N, g; } NGConstant;
typedef int SRP_NGType;
enum hash_alg { HASH_SHA512 };

static const unsigned char draws[][16] = {
	{ 0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff },
	{ 0x80, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff },
};
static int drawn, hashed;

static int num_bytes(bnum bn) {
	int i = 0;
	while (i < 16 && bn->b[i] == 0)
		i++;
	return 16 - i;
}
#define bnum_new(bn) bn = calloc(1, sizeof(*bn))
#define bnum_free(bn) free(bn)
#define bnum_random(bn, num_bits) memcpy((bn)->b, draws[drawn++], 16)
#define bnum_num_bytes(bn) num_bytes(bn)
#define bnum_bn2bin(bn, buf, len) memcpy(buf, (bn)->b + 16 - (len), len)
#define bnum_modexp(bn, y, q, p) memset((bn)->b, 0x42, 16)

static NGConstant ng_static;
static NGConstant *new_ng(SRP_NGType t, const char *n, const char *g) { (void)t; (void)n; (void)g; return &ng_static; }
static void free_ng(NGConstant *ng) { (void)ng; }
static bnum calculate_x(enum hash_alg alg, const bnum salt, const char *u, const unsigned char *p, int len) {
	(void)alg; (void)u; (void)p; (void)len;
	hashed = num_bytes(salt);
	bnum x;
	bnum_new(x);
	return x;
}

#include "pair_ap/pair_homekit.c"

int main(void) {
	unsigned char *s, *v;
	int len_s, len_v;
	int err = srp_create_salted_verification_key(HASH_SHA512, 0, "Pair-Setup", (const unsigned char *)"3939", 4,
		&s, &len_s, &v, &len_v, NULL, NULL);
	printf("err %d, draws %d, sent %d, hashed %d, top %02x\n", err, drawn, len_s, hashed, s[0]);
	return 0;
}
"""


def run_harness(src: Path) -> str:
    """Compile the harness around `src`/pair_ap/pair_homekit.c, run it and return what it printed."""
    (src / "harness.c").write_text(HARNESS)
    cc = subprocess.run(["cc", "-std=gnu11", "-Wall", "-Werror", "-I", str(src), "-o", str(src / "harness"),
                         str(src / "harness.c")], check=False, capture_output=True, text=True, timeout=120)
    if cc.returncode != 0:
        raise AssertionError(cc.stderr)
    return subprocess.run([str(src / "harness")], check=True, capture_output=True, text=True, timeout=30).stdout.strip()


def tree(d: str) -> Path:
    """Write the 5.6 function to `d`/pair_ap/pair_homekit.c and return `d`."""
    (Path(d) / "pair_ap").mkdir()
    (Path(d) / "pair_ap/pair_homekit.c").write_text(SOURCE_5_6)
    return Path(d)


@unittest.skipUnless(shutil.which("cc"), "no C compiler")
class ShairportPairSalt(unittest.TestCase):
    """A salt with a top byte of 0 is drawn again, not sent short."""

    def test_unpatched_sends_15_bytes(self) -> None:
        """Without the patch the salt goes out as 15 bytes, the length senders refuse."""
        with tempfile.TemporaryDirectory() as d:
            self.assertEqual(run_harness(tree(d)), "err 0, draws 1, sent 15, hashed 15, top 11")

    def test_patch_draws_again(self) -> None:
        """With the patch the second draw is sent, 16 bytes, and x is hashed over the same 16."""
        with tempfile.TemporaryDirectory() as d:
            src = tree(d)
            r = subprocess.run(["git", "apply", "-"], input=PATCH.read_text(), cwd=d, check=False,
                               capture_output=True, text=True, timeout=30)
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertEqual(run_harness(src), "err 0, draws 2, sent 16, hashed 16, top 80")


if __name__ == "__main__":
    unittest.main()
