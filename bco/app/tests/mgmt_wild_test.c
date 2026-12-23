/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Host test of what a WILD_OWN build (the shipped link-own image) adds to the management server:
 * HELLO's core version and the dev-phase WILD_WRITE, WILD_BOOT and WILD_PEEK requests that
 * tools/wildload.c sends. Built with -DWILD_OWN (run-all.sh); mgmt_test covers the rest. */
#include <assert.h>
#include <stdio.h>
#include <string.h>
#include "mgmt.h"
#include "wifi.h"

unsigned netcard_dropped, netcard_to_wifi; /* netcard.c is not linked in */
unsigned wild_own_type = 0xa, wild_own_desc = 0x1234abcd;

/* The core loader in wifi.c, faked: records its arguments, fails when fake_wild_fail is set. */
static unsigned w_off, w_n, w_calls, b_len, b_crc, b_calls, p_off, p_n, p_calls, fake_wild_fail;
static unsigned char w_first;
int wifi_wild_write(unsigned off, const unsigned char *p, unsigned n)
{
    w_off = off, w_n = n, w_first = n ? p[0] : 0, w_calls++;
    return fake_wild_fail ? -1 : 0;
}
int wifi_wild_boot(unsigned len, unsigned crc)
{
    b_len = len, b_crc = crc, b_calls++;
    return fake_wild_fail ? -1 : 0;
}
int wifi_wild_peek(unsigned off, unsigned n)
{
    p_off = off, p_n = n, p_calls++;
    return fake_wild_fail ? -1 : 0;
}

static unsigned seq = 1;
static unsigned send(unsigned char t, const unsigned char *pl, unsigned pn, unsigned char *r)
{
    unsigned char q[MGMT_HDR + 64] = {1, t, seq >> 8, seq, pn >> 8, pn};
    if (pn)
        memcpy(q + MGMT_HDR, pl, pn);
    return mgmt_handle(q, MGMT_HDR + pn, r);
}
static unsigned ask(unsigned char t, const unsigned char *pl, unsigned pn, unsigned char *r)
{
    seq++;
    return send(t, pl, pn, r);
}

int main(void)
{
    unsigned char r[MGMT_MAX];
    unsigned n = ask(MGMT_HELLO, 0, 0, r); /* the version names our own core */
    assert(n == MGMT_HDR + 2 + 22 + 6 + 1 + 4 + 1 + 4 && r[6] == 0 && r[7] == 22 &&
           !memcmp(r + 8, "link-2 wild=a:1234abcd", 22));

    const unsigned char wr[] = {0x00, 0x01, 0x02, 0x03, 0xe5, 0x01};
    n = ask(MGMT_WILD_WRITE, wr, sizeof wr, r);
    assert(n == MGMT_HDR + 1 && r[1] == (MGMT_WILD_WRITE | 0x80) && r[6] == 0 && w_calls == 1 &&
           w_off == 0x010203 && w_n == 2 && w_first == 0xe5);
    send(MGMT_WILD_WRITE, wr, sizeof wr, r); /* not a kept reply: a resend writes again */
    assert(r[6] == 0 && w_calls == 2);
    ask(MGMT_WILD_WRITE, wr, 3, r); assert(r[6] == 1 && w_calls == 2); /* no offset */
    ask(MGMT_WILD_WRITE, wr, 4, r); assert(r[6] == 0 && w_calls == 3 && w_n == 0);

    const unsigned char bt[] = {0x00, 0x00, 0x70, 0x00, 0xde, 0xad, 0xbe, 0xef, 0x00};
    n = ask(MGMT_WILD_BOOT, bt, 8, r);
    assert(n == MGMT_HDR + 1 && r[1] == (MGMT_WILD_BOOT | 0x80) && r[6] == 0 && b_calls == 1 &&
           b_len == 0x7000 && b_crc == 0xdeadbeef);
    ask(MGMT_WILD_BOOT, bt, 7, r); assert(r[6] == 1 && b_calls == 1);
    ask(MGMT_WILD_BOOT, bt, 9, r); assert(r[6] == 1 && b_calls == 1); /* exactly 8 bytes */

    const unsigned char pk[] = {0x00, 0x00, 0x01, 0x00, 0x01, 0x40, 0x00};
    n = ask(MGMT_WILD_PEEK, pk, 6, r);
    assert(n == MGMT_HDR + 1 && r[1] == (MGMT_WILD_PEEK | 0x80) && r[6] == 0 && p_calls == 1 &&
           p_off == 0x100 && p_n == 0x140);
    ask(MGMT_WILD_PEEK, pk, 5, r); assert(r[6] == 1 && p_calls == 1);
    ask(MGMT_WILD_PEEK, pk, 7, r); assert(r[6] == 1 && p_calls == 1); /* exactly 6 bytes */

    fake_wild_fail = 1; /* the loader refuses: status 1 */
    ask(MGMT_WILD_WRITE, wr, sizeof wr, r); assert(r[6] == 1 && w_calls == 4);
    ask(MGMT_WILD_BOOT, bt, 8, r); assert(r[6] == 1 && b_calls == 2);
    ask(MGMT_WILD_PEEK, pk, 6, r); assert(r[6] == 1 && p_calls == 2);
    puts("mgmt_wild ok");
    return 0;
}
