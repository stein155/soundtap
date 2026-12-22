/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The real wifi.c (all its parts), wpa.c and wsec.c for a host test, which includes this once.
 *
 * wifi.c is BCO code: it keeps the core's and its buffers' 32-bit addresses in unsigned words and
 * casts them to pointers and back. On the 64-bit host each such cast warns, so those two warnings
 * are off for wifi.c alone, between push and pop; the test's own code keeps them, and casts through
 * uintptr_t. The test links without PIE (run-all.sh), so its globals sit below 4 GiB, where the
 * 32-bit addresses reach them. wifi.c also brings its own memcpy and memset for the freestanding
 * build; the test keeps the C library's. */
#pragma GCC diagnostic push
#pragma GCC diagnostic ignored "-Wpointer-to-int-cast"
#pragma GCC diagnostic ignored "-Wint-to-pointer-cast"
#define memcpy wifi_memcpy
#define memset wifi_memset
#include "../src/wifi.c"
#undef memcpy
#undef memset
#pragma GCC diagnostic pop
#include "../src/wpa.c"
#include "../src/wsec.c"
