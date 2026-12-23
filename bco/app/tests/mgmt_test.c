/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Host test of the management server (ADR 0031 messages on BCO link channel 0). */
#include <assert.h>
#include <string.h>
#include <stdio.h>
#include "bcolink.h"
#include "mgmt.h"
#include "wifi.h"
extern unsigned fake_state, fake_scanning, fake_nbss, fake_joins, fake_leaves, fake_ssid_len;
extern unsigned char fake_ssid[32], fake_pmk[32], fake_seed[32];
extern unsigned fake_tx_free, fake_resets;
/* netcard.c's counters LINK_STATS reports; netcard.c itself is not linked into this test */
unsigned netcard_dropped = 0x404, netcard_to_wifi = 0x505;
static unsigned le32(const unsigned char *p) { return p[0] | p[1] << 8 | p[2] << 16 | (unsigned)p[3] << 24; }
static unsigned seq = 7;
/* Each request gets the next seq, as the driver sends them; again() resends with the same seq. */
static unsigned send(unsigned char t, const unsigned char *pl, unsigned pn, unsigned char *r)
{
    unsigned char q[MGMT_HDR + 600] = {1, t, seq >> 8, seq, pn >> 8, pn};
    if (pn)
        memcpy(q + MGMT_HDR, pl, pn);
    return mgmt_handle(q, MGMT_HDR + pn, r);
}
static unsigned ask(unsigned char t, const unsigned char *pl, unsigned pn, unsigned char *r)
{
    seq++;
    return send(t, pl, pn, r);
}
#define again send

/* A PersParam sector for NV_INFO: the MAC, a one-byte setting and a 32-byte secret. */
#include "persparam.h"
static uint8_t nv[PERSPARAM_SIZE];
static unsigned nv_at = 0x20, nv_present = 1;
static void nv_rec(uint32_t key, const uint8_t *val, unsigned vl)
{
    unsigned rl = 16 + 4 + vl + 4;
    const uint32_t w[5] = {rl, vl, 0, 4, key};
    for (unsigned i = 0; i < 20; i++)
        nv[nv_at + i] = w[i / 4] >> 8 * (i % 4);
    memcpy(nv + nv_at + 20, val, vl);
    memset(nv + nv_at + 20 + vl, 0, 4);
    nv_at += (rl + 3) & ~3u; /* records start word-aligned */
}
const volatile unsigned char *mgmt_nv(void)
{
    if (nv_at == 0x20) {
        memset(nv, 0xff, sizeof nv);
        memcpy(nv + 0x10, "PersParam", 9);
        nv_rec(PP_KEY('M', 'A', 'C', '0'), (const uint8_t *)"\x00\x0c\x8a\x01\x02\x03\x00\x00", 8);
        nv_rec(PP_KEY('A', 'N', 'T', 'X'), (const uint8_t *)"\x01", 1);
        uint8_t secret[32];
        memset(secret, 0x5a, sizeof secret);
        nv_rec(PP_KEY('W', 'P', 'S', 'K'), secret, sizeof secret);
        nv_rec(PP_KEY('A', 'N', 'T', 'X'), (const uint8_t *)"\x02", 1); /* the newest value counts */
    }
    return nv_present ? nv : 0;
}
int main(void)
{
    unsigned char r[MGMT_MAX]; unsigned n;
    memcpy(mgmt_wifi_mac, "\x00\x0c\x8a\x01\x02\x03", 6);
    mgmt_uptime = 0x01020304;
    n = ask(MGMT_HELLO, 0, 0, r); /* status, ver_len, ver, wifi mac, state, uptime, proto, caps */
    assert(n == MGMT_HDR + 24 && r[1] == 0x81 && r[3] == 8 && r[5] == 24 && r[6] == 0 && r[7] == 6 &&
           !memcmp(r + 8, "link-2", 6) && !memcmp(r + 14, mgmt_wifi_mac, 6) && r[21] == 4 &&
           r[24] == 1 && r[25] == BCOLINK_PROTO && le32(r + 26) == BCOLINK_CAPS &&
           (BCOLINK_CAPS & (BCOLINK_CAP_AP | BCOLINK_CAP_REPLAY | BCOLINK_CAP_FLOW | BCOLINK_CAP_STATS |
                            BCOLINK_CAP_EVENTS | BCOLINK_CAP_ROAM | BCOLINK_CAP_REGDOM |
                            BCOLINK_CAP_SCAN_SSID | BCOLINK_CAP_NVINFO | BCOLINK_CAP_APDIAG |
                            BCOLINK_CAP_SECURITY | BCOLINK_CAP_PMF | BCOLINK_CAP_APBEACON)) == BCOLINK_CAPS &&
           BCOLINK_CAPS == 0x1fff);
    n = ask(MGMT_STATUS, 0, 0, r);
    assert(r[6] == 0 && r[7] == WIFI_IDLE && r[8] == 0 && n == MGMT_HDR + 16 + MGMT_SCAN_DETAIL_LEN &&
           r[17] == WIFI_FAIL_NONE && r[18] == 0 && r[19] == 0 && r[20] == 0);
    /* a refused association: the step and the AP's status code (le16) follow the BSS */
    extern unsigned fake_fail_step, fake_fail_code;
    fake_fail_step = WIFI_FAIL_ASSOC, fake_fail_code = 0x0131;
    ask(MGMT_STATUS, 0, 0, r); assert(r[17] == WIFI_FAIL_ASSOC && r[18] == 0x31 && r[19] == 0x01);
    fake_fail_step = fake_fail_code = 0;

    /* scan: start -> still scanning (3), poll -> results */
    unsigned char one = 1;
    ask(MGMT_SCAN, &one, 1, r); assert(r[6] == 3 && r[7] == 0 && fake_scanning);
    ask(MGMT_SCAN, 0, 0, r); assert(r[6] == 3);
    fake_scanning = 0, fake_nbss = 2;
    n = ask(MGMT_SCAN, 0, 0, r);
    assert(r[6] == 0 && r[7] == 2 && n == MGMT_HDR + 2 + 2 * 13);
    assert(r[8] == 3 && !memcmp(r + 9, "ap0", 3) && r[12 + 5] == 0x10 && r[18] == 1 &&
           (signed char)r[19] == -40 && r[20] == 1);                   /* entry 0 */
    assert(r[21] == 3 && !memcmp(r + 22, "ap1", 3) && r[31] == 2);     /* entry 1 */
    /* an entry the last scan did not hear (kept in the table for the join) is not listed */
    {
        extern unsigned fake_stale;
        fake_nbss = 3, fake_stale = 1u << 1;
        n = ask(MGMT_SCAN, 0, 0, r);
        assert(r[7] == 2 && n == MGMT_HDR + 2 + 2 * 13 && !memcmp(r + 9, "ap0", 3) && !memcmp(r + 22, "ap2", 3));
        fake_stale = 0;
    }
    fake_nbss = 24;
    n = ask(MGMT_SCAN, 0, 0, r); assert(r[7] == 24 && n <= MGMT_MAX);
    /* a full table of 32-byte SSIDs (a beacon flood) is more than one reply holds: the list stops
     * before the entry that would not fit, the count matches, nothing lands past the buffer */
    {
        static struct { unsigned char r[MGMT_MAX], guard[64]; } big;
        extern unsigned fake_ssid_max;
        memset(big.guard, 0x5c, sizeof big.guard);
        fake_ssid_max = 1, fake_nbss = 40;
        n = ask(MGMT_SCAN, 0, 0, big.r);
        unsigned at = MGMT_HDR + 2, k = 0;
        while (at < n)
            at += 1 + big.r[at] + 6 + 1 + 1 + 1, k++;
        assert(big.r[6] == 0 && big.r[7] == 36 && k == 36 && at == n && n == MGMT_HDR + 2 + 36 * 42 &&
               n <= MGMT_MAX && (big.r[4] << 8 | big.r[5]) == n - MGMT_HDR);
        for (unsigned i = 0; i < sizeof big.guard; i++)
            assert(big.guard[i] == 0x5c);
        /* 36 entries leave 16 bytes: an entry of exactly that size (a 6-byte SSID) still goes in,
         * one byte more does not */
        extern unsigned fake_ssid_last;
        fake_nbss = 37, fake_ssid_last = 6;
        n = ask(MGMT_SCAN, 0, 0, big.r);
        assert(big.r[7] == 37 && n == MGMT_MAX);
        fake_ssid_last = 7;
        n = ask(MGMT_SCAN, 0, 0, big.r);
        assert(big.r[7] == 36 && n == MGMT_MAX - 16);
        fake_ssid_last = 0;
        /* with the security detail (MGMT_SCAN_DETAIL, a poll {2}): 6 bytes more per entry, fewer fit */
        const unsigned char det = MGMT_SCAN_DETAIL;
        n = ask(MGMT_SCAN, &det, 1, big.r);
        at = MGMT_HDR + 2, k = 0;
        while (at < n)
            at += 1 + big.r[at] + 6 + 1 + 1 + 1 + MGMT_SCAN_DETAIL_LEN, k++;
        assert(big.r[6] == 0 && big.r[7] == k && at == n && k == (MGMT_MAX - MGMT_HDR - 2) / 48 &&
               n <= MGMT_MAX && !fake_scanning);
        for (unsigned i = 0; i < sizeof big.guard; i++)
            assert(big.guard[i] == 0x5c);
        fake_ssid_max = 0;
        fake_nbss = 1;
        n = ask(MGMT_SCAN, &det, 1, r);
        assert(n == MGMT_HDR + 2 + 13 + MGMT_SCAN_DETAIL_LEN && r[21] == 0 && r[22] == 0); /* the fake's detail: zeros */
    }
    /* SCAN naming an SSID (BCOLINK_CAP_SCAN_SSID): the directed probe looks for it */
    extern unsigned char fake_scan_ssid[32];
    extern unsigned fake_scan_ssid_len;
    const unsigned char dir[] = {1, 3, 'H', 'i', 'd'};
    ask(MGMT_SCAN, dir, sizeof dir, r); assert(fake_scan_ssid_len == 3 && !memcmp(fake_scan_ssid, "Hid", 3));
    ask(MGMT_SCAN, dir, 4, r); assert(fake_scan_ssid_len == 0);                /* cut short: none */
    ask(MGMT_SCAN, dir, 2, r); assert(fake_scan_ssid_len == 0);
    fake_scan_ssid_len = 99;
    ask(MGMT_SCAN, 0, 0, r); assert(fake_scan_ssid_len == 99);                  /* a poll leaves it */
    ask(MGMT_SCAN, &one, 1, r); assert(fake_scan_ssid_len == 0);                /* a start without one clears it */
    fake_scanning = 0;

    /* profile: ssid, security 1, the 32-byte PMK, the 32-byte seed */
    unsigned char sp[1 + 4 + 2 + 32 + 32] = {4, 't', 'e', 's', 't', 1, 32};
    memset(sp + 7, 0xab, 32), memset(sp + 39, 0xcd, 32);
    extern unsigned fake_join_flags;
    extern unsigned char fake_join_bssid[6];
    ask(MGMT_SET_PROFILE, sp, sizeof sp, r);
    assert(r[6] == 0 && fake_joins == 1 && fake_ssid_len == 4 && fake_pmk[31] == 0xab &&
           fake_seed[0] == 0xcd && fake_join_flags == 0xff);             /* no tail: no BSSID, no roaming */
    /* the reply got lost: the driver resends with the same seq and must not join twice */
    unsigned char first[MGMT_MAX]; memcpy(first, r, MGMT_HDR + 1);
    n = again(MGMT_SET_PROFILE, sp, sizeof sp, r);
    assert(fake_joins == 1 && n == MGMT_HDR + 1 && !memcmp(r, first, n));
    /* a retired type (18, an old SAE message) answers 0xff and leaves the kept reply alone */
    unsigned joined = seq;
    ask(18, 0, 0, r); assert(r[6] == 0xff);
    unsigned later = seq;
    seq = joined;
    n = again(MGMT_SET_PROFILE, sp, sizeof sp, r);
    assert(fake_joins == 1 && n == MGMT_HDR + 1 && !memcmp(r, first, n));
    seq = later;
    again(MGMT_STATUS, 0, 0, r); assert(r[7] == WIFI_JOINING); /* a query with a stale seq still runs */
    /* the target's RSN group cipher comes last (2 = TKIP, a mixed-mode router) */
    extern unsigned fake_grp;
    fake_grp = 2;
    n = ask(MGMT_STATUS, 0, 0, r);
    assert(r[7] == WIFI_JOINING && r[8] == 4 && !memcmp(r + 9, "test", 4) && r[19] == 6 &&
           (signed char)r[20] == -50 && n == MGMT_HDR + 15 + 5 + MGMT_SCAN_DETAIL_LEN && r[24] == 2 && r[25] == WIFI_BSS_RSN &&
           r[26] == 2 && r[27] == WIFI_SET_CCMP && r[28] == WIFI_SET_PSK);
    fake_grp = 0;
    for (unsigned i = 0; i + 4 <= n; i++) assert(memcmp(r + i, "\xab\xab\xab\xab", 4)); /* PMK never echoed */
    ask(MGMT_SET_PROFILE, sp, sizeof sp - 1, r); assert(r[6] == 1);              /* no seed */
    /* the tail (BCOLINK_CAP_ROAM): flags and the BSSID */
    unsigned char spt[sizeof sp + MGMT_PROFILE_TAIL];
    memcpy(spt, sp, sizeof sp);
    spt[sizeof sp] = MGMT_PROFILE_BSSID_HINT | MGMT_PROFILE_ROAM;
    memcpy(spt + sizeof sp + 1, "\x02\x00\x00\x00\x00\x42", 6);
    ask(MGMT_SET_PROFILE, spt, sizeof spt, r);
    assert(r[6] == 0 && fake_joins == 2 && fake_join_flags == (MGMT_PROFILE_BSSID_HINT | MGMT_PROFILE_ROAM) &&
           fake_join_bssid[5] == 0x42);
    ask(MGMT_SET_PROFILE, spt, sizeof spt - 1, r); assert(r[6] == 1 && fake_joins == 2); /* a short tail */
    sp[5] = 0; ask(MGMT_SET_PROFILE, sp, sizeof sp, r); assert(r[6] == 2);       /* open with a key: unsupported */
    sp[5] = 7; ask(MGMT_SET_PROFILE, sp, sizeof sp, r); assert(r[6] == 2);       /* an unknown security */
    sp[5] = 1, sp[0] = 0; ask(MGMT_SET_PROFILE, sp, sizeof sp, r); assert(r[6] == 1); /* empty ssid */
    ask(MGMT_SET_PROFILE, sp, 0, r); assert(r[6] == 1);                           /* no payload at all */
    assert(fake_joins == 2);
    /* an open network (security 0): no key, the seed */
    extern unsigned fake_sec, fake_key_len;
    unsigned char so[1 + 4 + 2 + 32] = {4, 'o', 'p', 'e', 'n', 0, 0};
    memset(so + 7, 0xcd, 32);
    ask(MGMT_SET_PROFILE, so, sizeof so, r);
    assert(r[6] == 0 && fake_joins == 3 && fake_sec == 0 && fake_key_len == 0 && fake_seed[0] == 0xcd);
    so[6] = 1; ask(MGMT_SET_PROFILE, so, sizeof so, r); assert(r[6] == 1);       /* a key length past the end */
    sp[0] = 4;
    unsigned char sk[sizeof sp - 16];                              /* PSK with a 16-byte key */
    memcpy(sk, sp, 7), sk[6] = 16, memset(sk + 7, 0xab, 16), memset(sk + 23, 0xcd, 32);
    ask(MGMT_SET_PROFILE, sk, sizeof sk, r); assert(r[6] == 2 && fake_joins == 3);
    /* no SAE: security 3 (SAE) and its request types 18 to 20 are refused */
    unsigned char ss[1 + 3 + 2 + 32] = {3, 'w', 'p', '3', 3, 0};
    memset(ss + 6, 0xcd, 32);
    ask(MGMT_SET_PROFILE, ss, sizeof ss, r); assert(r[6] == 2 && fake_joins == 3);
    for (unsigned t = 18; t <= 20; t++)
        ask(t, ss, sizeof ss, r), assert(r[6] != 0);
    ask(MGMT_FORGET, 0, 0, r); assert(r[6] == 0 && fake_leaves == 1);
    assert(fake_resets == 0); /* FORGET leaves the network; the core keeps running */
    ask(MGMT_STATUS, 0, 0, r); assert(r[7] == WIFI_IDLE && r[8] == 0);
    /* AP: channel 6, 100 TU, a 40-byte body; status lists the clients; stop */
    extern unsigned fake_ap_chan, fake_ap_bint, fake_ap_len, fake_ap_stops;
    unsigned char ap[3 + 40] = {6, 0, 100};
    ask(MGMT_AP_START, ap, sizeof ap, r);
    assert(r[6] == 0 && fake_ap_chan == 6 && fake_ap_bint == 100 && fake_ap_len == 40);
    n = ask(MGMT_AP_STATUS, 0, 0, r);
    assert(r[6] == 0 && r[7] == 1 && r[13] == 0x77 &&
           n == MGMT_HDR + 8 + 4 * MGMT_AP_COUNTERS + 4 * MGMT_AP_DIAG + MGMT_AP_CLIENT + 4 * MGMT_AP_EXTRA +
                    MGMT_AP_CLIENT2 + 4 * MGMT_AP_EXTRA2 + MGMT_AP_CLIENT3 &&
           r[14] == 0x11 && r[18] == 0x22);
    /* the diagnostics tail (BCOLINK_CAP_APDIAG), then the one client's block */
    const unsigned char *t = r + 14 + 4 * MGMT_AP_COUNTERS, *k = t + 4 * MGMT_AP_DIAG;
    assert(le32(t) == 0x1000 && le32(t + 4 * (MGMT_AP_DIAG - 1)) == 0x1000 + MGMT_AP_DIAG - 1);
    assert(k[0] == 1 && k[1] == 2 && (signed char)k[2] == -45 && k[3] == 0x6c && le32(k + 4) == 250 &&
           le32(k + 8) == 7 && le32(k + 12) == 3 && le32(k + 16) == 5 && le32(k + 20) == 1);
    assert(le32(k + MGMT_AP_CLIENT) == 0x2000 && le32(k + MGMT_AP_CLIENT + 4 * (MGMT_AP_EXTRA - 1)) == 0x2006);
    const unsigned char *k2 = k + MGMT_AP_CLIENT + 4 * MGMT_AP_EXTRA;
    assert(le32(k2) == 0x31 && k2[4] == 0x12 && k2[5] == 0 && k2[6] == 0x30 && k2[7] == 0x12);
    /* then the last block (failures by kind, lost beacons, the core's kinds) and the client's nulls */
    const unsigned char *x2 = k2 + MGMT_AP_CLIENT2, *k3 = x2 + 4 * MGMT_AP_EXTRA2;
    assert(le32(x2) == 0x3000 && le32(x2 + 4 * (MGMT_AP_EXTRA2 - 1)) == 0x3000 + MGMT_AP_EXTRA2 - 1);
    assert(le32(k3) == 711 && le32(k3 + 4) == 40 && le32(k3 + 8) == 2 && le32(k3 + 12) == 35);
    /* AP_BEACON: hostapd's update replaces the body while the AP runs */
    extern unsigned fake_ap_beacons;
    n = ask(MGMT_AP_BEACON, ap + 3, 30, r);
    assert(n == MGMT_HDR + 1 && r[1] == (MGMT_AP_BEACON | 0x80) && r[6] == 0 && fake_ap_beacons == 1 &&
           fake_ap_len == 30);
    ask(MGMT_AP_STOP, 0, 0, r); assert(r[6] == 0 && fake_ap_stops == 1);
    ask(MGMT_AP_BEACON, ap + 3, 30, r); assert(r[6] == 1 && fake_ap_beacons == 1); /* no AP: refused */
    ask(MGMT_AP_STATUS, 0, 0, r); assert(r[7] == 0);
    ap[0] = 14; ask(MGMT_AP_START, ap, sizeof ap, r); assert(r[6] == 1);       /* no channel 14 */
    ask(MGMT_AP_START, ap, 2, r); assert(r[6] == 1);                           /* short */
    n = ask(MGMT_WIRED_PROBE, 0, 0, r); /* no wired port in this build */
    assert(n == MGMT_HDR + 1 && r[1] == (MGMT_WIRED_PROBE | 0x80) && r[6] == 1);
    /* LINK_STATS: tx ok, failed, dropped, link dropped, to the radio */
    n = ask(MGMT_LINK_STATS, 0, 0, r);
    assert(n == MGMT_HDR + 1 + 4 * MGMT_STATS_N && r[1] == (MGMT_LINK_STATS | 0x80) && r[6] == 0 &&
           le32(r + 7) == 0x101 && le32(r + 11) == 0x202 && le32(r + 15) == 0x303 &&
           le32(r + 19) == 0x404 && le32(r + 23) == 0x505);

    /* FLOW: off until the driver asks; the reply is a report: status, free, total, on, taken */
    unsigned char rep[MGMT_HDR + MGMT_FLOW_LEN];
    assert(!mgmt_flow && mgmt_flow_due(rep) == 0);
    unsigned char on = 1, bad = 2;
    n = ask(MGMT_FLOW, &bad, 1, r); assert(n == MGMT_HDR + 1 && r[6] == 1 && !mgmt_flow);
    mgmt_taken = 40, fake_tx_free = 6;
    n = ask(MGMT_FLOW, &on, 1, r);
    assert(n == MGMT_HDR + MGMT_FLOW_LEN && r[1] == (MGMT_FLOW | 0x80) && r[5] == MGMT_FLOW_LEN &&
           r[6] == 0 && r[7] == 6 && r[8] == WIFI_TX_BUFS && r[9] == 1 && le32(r + 10) == 40 && mgmt_flow);
    assert(mgmt_flow_due(rep) == 0);                                   /* nothing new */
    mgmt_taken = 44, fake_tx_free = 2;                                 /* four frames took four buffers */
    assert(mgmt_flow_due(rep) == 0);                                   /* the driver counted them */
    mgmt_taken = 46;                                                   /* two more, dropped: no buffer used */
    assert(mgmt_flow_due(rep) == MGMT_HDR + MGMT_FLOW_LEN);           /* 2 free, the driver thinks 0 */
    assert(rep[0] == 1 && rep[1] == (MGMT_FLOW | 0x80) && rep[2] == 0 && rep[3] == 0 && rep[5] == MGMT_FLOW_LEN &&
           rep[7] == 2 && le32(rep + 10) == 46);
    assert(mgmt_flow_due(rep) == 0);
    fake_tx_free = 3;                                                  /* a buffer came back */
    assert(mgmt_flow_due(rep) && rep[7] == 3);
    mgmt_flow_lost();                                                  /* the link could not take it */
    assert(mgmt_flow_due(rep) && rep[7] == 3);
    mgmt_uptime += MGMT_FLOW_HEARTBEAT_MS - 1;
    assert(mgmt_flow_due(rep) == 0);
    mgmt_uptime += 1;                                                  /* the heartbeat */
    assert(mgmt_flow_due(rep) && rep[7] == 3);
    unsigned char off = 0;
    ask(MGMT_FLOW, &off, 1, r); assert(r[6] == 0 && r[9] == 0 && !mgmt_flow);
    fake_tx_free = 6, mgmt_uptime += 1000;
    assert(mgmt_flow_due(rep) == 0);                                   /* off: no reports */

    /* EVENTS: nothing unasked until the driver asks; then each event once, a lost one again */
    extern struct wifi_event fake_evq[8];
    extern unsigned fake_evn;
    unsigned char evm[MGMT_HDR + MGMT_EVENT_LEN];
    fake_evq[0] = (struct wifi_event){.type = WIFI_EV_BEACON_LOSS};
    fake_evn = 1;
    assert(!mgmt_events && mgmt_event_due(evm) == 0 && fake_evn == 1);
    n = ask(MGMT_EVENTS, &on, 1, r);
    assert(n == MGMT_HDR + MGMT_EVENTS_REPLY_LEN && r[1] == (MGMT_EVENTS | 0x80) && r[6] == 0 && r[7] == 1 &&
           mgmt_events && fake_evn == 0);                             /* older events dropped */
    again(MGMT_EVENTS, &off, 1, r);                                             /* a resend: the kept reply */
    assert(mgmt_events && r[7] == 1);
    assert(mgmt_event_due(evm) == 0);
    fake_evq[0] = (struct wifi_event){.type = WIFI_EV_DEAUTH, .bssid = {2, 0, 0, 0, 0, 9}, .chan = 11,
                                      .reason = 0x0103, .rssi = -61};
    fake_evq[1] = (struct wifi_event){.type = WIFI_EV_ROAMED, .bssid = {2, 0, 0, 0, 0, 10}, .chan = 1};
    fake_evn = 2;
    assert(mgmt_event_due(evm) == MGMT_HDR + MGMT_EVENT_LEN);
    assert(evm[0] == 1 && evm[1] == (MGMT_EVENTS | 0x80) && evm[2] == 0 && evm[3] == 0 && evm[5] == MGMT_EVENT_LEN &&
           evm[6] == 0 && evm[7] == MGMT_EV_DEAUTH && evm[8] == 3 && evm[9] == 1 && evm[15] == 9 &&
           evm[16] == 11 && (signed char)evm[17] == -61);
    mgmt_event_lost();                                                 /* the link could not take it */
    assert(mgmt_event_due(evm) && evm[7] == MGMT_EV_DEAUTH);
    assert(mgmt_event_due(evm) && evm[7] == MGMT_EV_ROAMED && evm[15] == 10);
    assert(mgmt_event_due(evm) == 0);
    ask(MGMT_EVENTS, &bad, 1, r); assert(r[6] == 1);
    ask(MGMT_EVENTS, &off, 1, r); assert(r[6] == 0 && r[7] == 0 && !mgmt_events);

    /* SET_REGDOM: country, channels, passive, dBm; the reply says the limit is not enforced */
    extern unsigned char fake_cc[2];
    extern unsigned fake_chans, fake_passive;
    extern int fake_dbm;
    const unsigned char rd[MGMT_REGDOM_LEN] = {'N', 'L', 0xff, 0x1f, 0x00, 0x18, 20};
    n = ask(MGMT_SET_REGDOM, rd, sizeof rd, r);
    assert(n == MGMT_HDR + 2 && r[6] == 0 && r[7] == 0 && !memcmp(fake_cc, "NL", 2) &&
           fake_chans == 0x1fff && fake_passive == 0x1800 && fake_dbm == 20);
    ask(MGMT_SET_REGDOM, rd, sizeof rd - 1, r); assert(r[6] == 1);                 /* short */
    const unsigned char rd0[MGMT_REGDOM_LEN] = {'N', 'L', 0, 0, 0, 0, 20};
    ask(MGMT_SET_REGDOM, rd0, sizeof rd0, r); assert(r[6] == 1 && fake_chans == 0x1fff); /* no channel: refused */

    ask(99, 0, 0, r); assert(r[6] == 0xff && r[1] == (99 | 0x80));
    unsigned char q[8] = {2, 1, 0, 0, 0, 0}; assert(mgmt_handle(q, 6, r) == 0); /* wrong version */
    q[0] = 1, q[5] = 9; assert(mgmt_handle(q, 8, r) == 0);                      /* length past the end */
    assert(mgmt_handle(q, 3, r) == 0);                                            /* short */
    /* NV_INFO: keys and lengths; a value only when it is at most 4 bytes */
    n = ask(MGMT_NV_INFO, 0, 0, r);
    assert(r[1] == (MGMT_NV_INFO | 0x80) && r[6] == 0 && r[7] == 3 && n == MGMT_HDR + 2 + 3 * MGMT_NV_ENTRY);
    assert(le32(r + 8) == PP_KEY('M', 'A', 'C', '0') && r[12] == 8 && r[13] == 0 && !le32(r + 14));
    assert(le32(r + 18) == PP_KEY('A', 'N', 'T', 'X') && r[22] == 1 && r[24] == 2 && !r[25]);
    assert(le32(r + 28) == PP_KEY('W', 'P', 'S', 'K') && r[32] == 32 && !le32(r + 34));
    for (unsigned i = 0; i + 4 <= n; i++) assert(memcmp(r + i, "\x5a\x5a\x5a\x5a", 4)); /* the long secret never */
    nv_present = 0;
    n = ask(MGMT_NV_INFO, 0, 0, r); assert(n == MGMT_HDR + 2 && r[6] == 1 && r[7] == 0);
    /* Duplicate requests as raw bytes: the driver resends a state-changing request with the same
     * type and seq when it missed the reply. The kept reply comes back byte for byte and nothing runs twice. */
    {
        const unsigned char forget[MGMT_HDR] = {1, MGMT_FORGET, 0x70, 0x01, 0, 0},
                            stop[MGMT_HDR] = {1, MGMT_AP_STOP, 0x70, 0x01, 0, 0},
                            status[MGMT_HDR] = {1, MGMT_STATUS, 0x70, 0x01, 0, 0},
                            cut[MGMT_HDR] = {1, MGMT_FORGET, 0x70, 0x01, 0, 9};
        unsigned char a[MGMT_MAX], b[MGMT_MAX];
        unsigned base = fake_leaves, na, nb;
        na = mgmt_handle(forget, sizeof forget, a);
        assert(na == MGMT_HDR + 1 && a[0] == 1 && a[1] == (MGMT_FORGET | 0x80) && a[2] == 0x70 && a[3] == 0x01 &&
               a[4] == 0 && a[5] == 1 && a[6] == 0 && fake_leaves == base + 1);
        nb = mgmt_handle(forget, sizeof forget, b);                         /* the resend */
        assert(nb == na && !memcmp(a, b, na) && fake_leaves == base + 1);
        const unsigned char changed[] = {1, MGMT_FORGET, 0x70, 0x01, 0, 1, 0xff};
        nb = mgmt_handle(changed, sizeof changed, b);
        assert(nb == na && !memcmp(a, b, na) && fake_leaves == base + 1);
        mgmt_handle(status, sizeof status, b);                              /* a query in between */
        nb = mgmt_handle(forget, sizeof forget, b);
        assert(nb == na && !memcmp(a, b, na) && fake_leaves == base + 1);   /* does not drop the kept reply */
        assert(mgmt_handle(cut, sizeof cut, b) == 0 && fake_leaves == base + 1); /* length past the end: no reply */
        nb = mgmt_handle(stop, sizeof stop, b);                             /* same seq, other type: not a duplicate */
        assert(nb == MGMT_HDR + 1 && b[1] == (MGMT_AP_STOP | 0x80) && b[3] == 0x01);
        nb = mgmt_handle(forget, sizeof forget, b);                         /* only the newest reply is kept */
        assert(nb == MGMT_HDR + 1 && b[1] == (MGMT_FORGET | 0x80) && fake_leaves == base + 2);
        unsigned char fresh[MGMT_HDR] = {1, MGMT_FORGET, 0x70, 0x02, 0, 0};
        mgmt_handle(fresh, sizeof fresh, b);                                /* a new seq runs again */
        assert(fake_leaves == base + 3);
    }
    puts("mgmt ok");
    return 0;
}
