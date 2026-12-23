/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

#include "bcolink.h"
#include "mgmt.h"
#include "netcard.h"
#include "persparam.h"
#include "wifi.h"

_Static_assert(MGMT_EV_DEAUTH == WIFI_EV_DEAUTH && MGMT_EV_DISASSOC == WIFI_EV_DISASSOC &&
               MGMT_EV_BEACON_LOSS == WIFI_EV_BEACON_LOSS && MGMT_EV_TX_WEDGE == WIFI_EV_TX_WEDGE &&
               MGMT_EV_ROAMED == WIFI_EV_ROAMED && MGMT_EV_ROAM_FAILED == WIFI_EV_ROAM_FAILED &&
               MGMT_EV_SECURITY == WIFI_EV_SECURITY,
               "the link's event numbers are the station's");
_Static_assert(MGMT_PROFILE_BSSID_FIXED == WIFI_BSSID_FIXED && MGMT_PROFILE_BSSID_HINT == WIFI_BSSID_HINT &&
               MGMT_PROFILE_ROAM == WIFI_ROAM, "SET_PROFILE's flags are the station's");

/* The management server on top of the station in wifi.c (host tests: a fake wifi). */
unsigned char mgmt_wifi_mac[6];
volatile unsigned mgmt_uptime;

_Static_assert(MGMT_AP_COUNTERS == WIFI_AP_COUNTERS && MGMT_AP_DIAG == WIFI_AP_DIAG &&
               MGMT_AP_CLIENT == 4 + 5 * 4 && MGMT_AP_EXTRA == WIFI_AP_EXTRA && MGMT_AP_CLIENT2 == 4 + 2 + 2 &&
               MGMT_AP_EXTRA2 == WIFI_AP_EXTRA2 && MGMT_AP_CLIENT3 == 4 * 4,
               "AP_STATUS's layout (mgmt.h) is what AP_STATUS writes");

static unsigned char *put32(unsigned char *o, unsigned v)
{
    for (unsigned i = 0; i < 32; i += 8)
        *o++ = v >> i;
    return o;
}

/* ---- flow control (MGMT_FLOW_LEN in mgmt.h) ---- */
unsigned mgmt_flow, mgmt_taken;
static unsigned rep_free, rep_taken, rep_ms; /* what the last report told the driver, and when */

static unsigned char *put_flow(unsigned char *o)
{
    unsigned f = wifi_tx_free();
    *o++ = 0;
    *o++ = f;
    *o++ = WIFI_TX_BUFS;
    *o++ = mgmt_flow;
    o = put32(o, mgmt_taken);
    rep_free = f, rep_taken = mgmt_taken, rep_ms = mgmt_uptime;
    return o;
}

unsigned mgmt_flow_due(unsigned char *r)
{
    if (!mgmt_flow)
        return 0;
    /* What the driver may still send as far as the app can tell: the last report's free buffers,
     * less what arrived since. Its frames still in flight only make that smaller, and once they are
     * all taken the app's count equals the driver's, so a freed buffer is always reported. */
    unsigned seen = mgmt_taken - rep_taken, known = rep_free > seen ? rep_free - seen : 0;
    if (wifi_tx_free() <= known && mgmt_uptime - rep_ms < MGMT_FLOW_HEARTBEAT_MS)
        return 0;
    put_flow(r + MGMT_HDR);
    r[0] = 1, r[1] = MGMT_FLOW | 0x80, r[2] = 0, r[3] = 0, r[4] = 0, r[5] = MGMT_FLOW_LEN;
    return MGMT_HDR + MGMT_FLOW_LEN;
}

void mgmt_flow_lost(void)
{
    rep_free = 0, rep_ms = mgmt_uptime - MGMT_FLOW_HEARTBEAT_MS;
}

/* ---- link events (MGMT_EVENT_LEN in mgmt.h) ---- */
unsigned mgmt_events;
static struct wifi_event ev;
static unsigned ev_held; /* ev is due again: the link could not take it */

unsigned mgmt_event_due(unsigned char *r)
{
    unsigned char *o = r + MGMT_HDR;
    if (!mgmt_events || (!ev_held && !wifi_event_next(&ev)))
        return 0;
    ev_held = 0;
    *o++ = 0, *o++ = ev.type, *o++ = (unsigned char)ev.reason, *o++ = ev.reason >> 8;
    for (unsigned i = 0; i < 6; i++)
        *o++ = ev.bssid[i];
    *o++ = ev.chan, *o++ = (unsigned char)ev.rssi;
    r[0] = 1, r[1] = MGMT_EVENTS | 0x80, r[2] = 0, r[3] = 0, r[4] = 0, r[5] = MGMT_EVENT_LEN;
    return MGMT_HDR + MGMT_EVENT_LEN;
}

void mgmt_event_lost(void)
{
    ev_held = 1;
}

/* The PersParam sector NV_INFO reads (netcard.c maps the NOR on hardware); the weak default has
 * none. */
__attribute__((weak)) const volatile unsigned char *mgmt_nv(void)
{
    return 0;
}

/* SCAN's and STATUS's security detail (MGMT_SCAN_DETAIL_LEN bytes). */
static unsigned char *put_detail(unsigned char *o, const struct wifi_bss *b)
{
    *o++ = b->grp, *o++ = b->rpair, *o++ = b->rakm, *o++ = b->rcaps, *o++ = b->wgrp, *o++ = b->wpair;
    return o;
}

static unsigned char *put_bss(unsigned char *o, const struct wifi_bss *b)
{
    *o++ = b->ssid_len;
    for (unsigned i = 0; i < b->ssid_len; i++) *o++ = b->ssid[i];
    for (unsigned i = 0; i < 6; i++) *o++ = b->bssid[i];
    *o++ = b->chan;
    *o++ = (unsigned char)b->rssi;
    return o;
}

/* The wired port's register and PHY readout (wired.c on hardware). The weak default says the
 * build has no wired port: -1, no bytes. */
__attribute__((weak)) int wired_probe(unsigned char *o)
{
    (void)o;
    return -1;
}

/* The driver resends a request whose reply it missed, with the same seq. Re-running SET_PROFILE or
 * AP_START would join or start twice, so the last state-changing reply is kept and resent instead.
 * The same type and seq always resends that reply, even if the payload differs; callers must use a
 * new seq for a new request. Queries simply run again. Only the reply is kept, never the request:
 * SET_PROFILE carries the PMK. */
static unsigned char last_rsp[16];
static unsigned last_len, last_key; /* type << 16 | seq; 0 = nothing kept */

/* Replies kept for a resend of the same type and seq. These state changes are not kept and run
 * again on a resend: SCAN with MGMT_SCAN_START, FLOW, SET_REGDOM, AP_BEACON, WILD_WRITE and
 * WILD_BOOT. */
static int caches_reply(unsigned type)
{
    return type == MGMT_SET_PROFILE || type == MGMT_FORGET || type == MGMT_AP_START || type == MGMT_AP_STOP ||
           type == MGMT_EVENTS;
}

/* One handler per message type. Each writes its reply payload at o and returns the end of it; a is
 * the request payload of len bytes. mgmt_handle checks the request's header, writes the reply's
 * header and keeps the reply of a state change for a resend. */

/* status, ver_len, ver, wifi mac, state, uptime, proto, caps */
static unsigned char *hello(unsigned char *o)
{
    *o++ = 0;
#ifdef WILD_OWN
    { /* "link-2 wild=T:DDDDDDDD": our own core's ready type and descriptor table */
        extern unsigned wild_own_type, wild_own_desc;
        static const char hx[] = "0123456789abcdef";
        *o++ = 22;
        for (const char *v = "link-2 wild="; *v;) *o++ = *v++;
        *o++ = hx[wild_own_type & 15];
        *o++ = ':';
        for (int i = 28; i >= 0; i -= 4) *o++ = hx[wild_own_desc >> i & 15];
    }
#else
    *o++ = 6;
    for (const char *v = "link-2"; *v;) *o++ = *v++;
#endif
    for (unsigned i = 0; i < 6; i++) *o++ = mgmt_wifi_mac[i];
    *o++ = wifi_state();
    for (unsigned i = 0; i < 32; i += 8) /* uptime in ms, le32 */
        *o++ = mgmt_uptime >> i;
    *o++ = BCOLINK_PROTO;
    return put32(o, BCOLINK_CAPS); /* capabilities, le32 */
}

/* [flags [ssid_len ssid]]: status (3 = still scanning), count, entries; flags MGMT_SCAN_START and
 * MGMT_SCAN_DETAIL (mgmt.h). end is the end of the reply buffer (MGMT_MAX). */
static unsigned char *scan(unsigned char *o, const unsigned char *a, unsigned len, const unsigned char *end)
{
    int start = len >= 1 && (a[0] & MGMT_SCAN_START), detail = len >= 1 && (a[0] & MGMT_SCAN_DETAIL), found;
    if (start) /* the directed probe's SSID (BCOLINK_CAP_SCAN_SSID); none leaves the profile's */
        wifi_scan_ssid(a + 2, len >= 2 && a[1] <= 32 && len >= 2u + a[1] ? a[1] : 0);
    found = wifi_scan(start);
    struct wifi_bss b;
    *o++ = found < 0 ? 3 : 0;
    unsigned char *cnt = o++;
    *cnt = 0;
    /* An entry is up to 43 bytes (put_bss, then sec) and the table holds 40, more than the reply
     * buffer (MGMT_MAX) takes: a beacon flood from anyone in range fills the table. The list
     * stops before the first entry that no longer fits; the count says how many went in. */
    for (int i = 0; i < found && *cnt < 255 && wifi_bss(i, &b) == 0; i++) {
        if (!wifi_bss_heard(i)) /* kept for the join, not heard in this scan */
            continue;
        if (1u + b.ssid_len + 6 + 1 + 1 + 1 + (detail ? MGMT_SCAN_DETAIL_LEN : 0) > (unsigned)(end - o))
            break;
        o = put_bss(o, &b);
        *o++ = b.sec;
        if (detail)
            o = put_detail(o, &b);
        ++*cnt;
    }
    return o;
}

/* ssid_len, ssid, security, key_len, key, 32-byte seed [, flags, bssid]. security WIFI_SEC_*: 0 open
 * (no key), 1 PSK (the 32-byte PMK), 2 WEP (key index, authentication, then a 5- or 13-byte key: 7 or
 * 15 bytes); any other, or a key length that does not fit it, is unsupported (status 2). */
static unsigned char *set_profile(unsigned char *o, const unsigned char *a, unsigned len)
{
    unsigned base = len >= 1 && len >= 1u + a[0] + 2 ? 1u + a[0] + 2 + a[1 + a[0] + 1] + 32 : 0;
    unsigned sec = base ? a[1 + a[0]] : 0, klen = base ? a[1 + a[0] + 1] : 0;
    if (len < 1 || a[0] < 1 || a[0] > 32 || !base || (len != base && len != base + MGMT_PROFILE_TAIL))
        *o++ = 1;
    else if (!(sec == WIFI_SEC_OPEN && klen == 0) && !(sec == WIFI_SEC_PSK && klen == 32) &&
             !(sec == WIFI_SEC_WEP && (klen == 7 || klen == 15)))
        *o++ = 2;
    else { /* without the tail (an older driver): any BSSID, no roaming */
        const unsigned char *tail = len > base ? a + base : 0;
        *o++ = wifi_join(a + 1, a[0], sec, a + 1 + a[0] + 2, klen, a + 1 + a[0] + 2 + klen,
                         tail ? tail[0] : 0, tail ? tail + 1 : 0) ? 1 : 0;
    }
    return o;
}

/* Drop the association and the profile. The core keeps running: a reboot would recalibrate the
 * radio in busy waits that stall USB, and wifi.c already reboots a core whose transmitter wedged. */
static unsigned char *forget(unsigned char *o)
{
    wifi_leave();
    *o++ = 0;
    return o;
}

/* status, state, ssid_len, ssid, bssid, channel, rssi, then why the last join failed: step
 * (WIFI_FAIL_*), le16 IEEE status or reason code. The driver reads the failure only when the reply is
 * long enough, so an older driver is unaffected. Last, the BSS's RSN group cipher suite type (2 TKIP,
 * 4 CCMP, 0 unknown), which the SCM logs: a TKIP group's broadcasts the app deciphers itself
 * (wifi_join.c install_keys, ADR 0136). Again read only when present. Then what the network offers
 * (WIFI_BSS_*, BCOLINK_CAP_SECURITY) and its security detail (MGMT_SCAN_DETAIL_LEN bytes), for the
 * driver's scan cache. */
static unsigned char *status(unsigned char *o)
{
    struct wifi_bss b;
    unsigned step, code;
    *o++ = 0; *o++ = wifi_state();
    wifi_current(&b);
    o = put_bss(o, &b);
    wifi_fail(&step, &code);
    *o++ = step;
    *o++ = code, *o++ = code >> 8;
    *o++ = b.grp;
    *o++ = b.sec;
    return put_detail(o, &b);
}

/* channel, beacon interval (TU, network order), beacon body */
static unsigned char *ap_start(unsigned char *o, const unsigned char *a, unsigned len)
{
    *o++ = len < 3 || wifi_ap_start(a[0], a[1] << 8 | a[2], a + 3, len - 3) ? 1 : 0;
    return o;
}

static unsigned char *ap_stop(unsigned char *o)
{
    wifi_ap_stop();
    *o++ = 0;
    return o;
}

/* status, count, client MACs, counters, diagnostics, per client (mgmt.h) */
static unsigned char *ap_status(unsigned char *o)
{
    struct wifi_ap_client cl[WIFI_AP_CLIENTS];
    unsigned c = wifi_ap_client_info(cl), k[WIFI_AP_COUNTERS], d[WIFI_AP_DIAG];
    *o++ = 0; *o++ = c;
    for (unsigned i = 0; i < c * 6; i++) *o++ = cl[i / 6].mac[i % 6];
    wifi_ap_counters(k);
    for (unsigned i = 0; i < WIFI_AP_COUNTERS; i++) o = put32(o, k[i]);
    wifi_ap_diag(d);
    for (unsigned i = 0; i < WIFI_AP_DIAG; i++) o = put32(o, d[i]);
    for (unsigned i = 0; i < c; i++) {
        const unsigned v[5] = {cl[i].idle_ms, cl[i].rx_data, cl[i].rx_null, cl[i].tx_ok, cl[i].tx_failed};
        *o++ = cl[i].dozing, *o++ = cl[i].held, *o++ = (unsigned char)cl[i].rssi, *o++ = cl[i].rate;
        for (unsigned j = 0; j < 5; j++) o = put32(o, v[j]);
    }
    unsigned x[WIFI_AP_EXTRA];
    wifi_ap_extra(x);
    for (unsigned i = 0; i < WIFI_AP_EXTRA; i++) o = put32(o, x[i]);
    for (unsigned i = 0; i < c; i++) {
        o = put32(o, cl[i].retries);
        *o++ = cl[i].repeats, *o++ = cl[i].repeats >> 8;
        *o++ = cl[i].seq, *o++ = cl[i].seq >> 8;
    }
    unsigned x2[WIFI_AP_EXTRA2];
    wifi_ap_extra2(x2);
    for (unsigned i = 0; i < WIFI_AP_EXTRA2; i++) o = put32(o, x2[i]);
    for (unsigned i = 0; i < c; i++) {
        o = put32(o, cl[i].null_gap_ms);
        o = put32(o, cl[i].null_pm1);
        o = put32(o, cl[i].null_pm0);
        o = put32(o, cl[i].null_gaps_700_730);
    }
    return o;
}

/* on (1) or off (0); the reply is a credit report (mgmt.h) */
static unsigned char *flow(unsigned char *o, const unsigned char *a, unsigned len)
{
    if (len != 1 || a[0] > 1) {
        *o++ = 1;
        return o;
    }
    mgmt_flow = a[0];
    return put_flow(o);
}

/* status, MGMT_STATS_N le32 counters (mgmt.h) */
static unsigned char *link_stats(unsigned char *o)
{
    unsigned k[3];
    wifi_tx_counters(k);
    *o++ = 0;
    o = put32(put32(put32(o, k[0]), k[1]), k[2]);
    return put32(put32(o, netcard_dropped), netcard_to_wifi);
}

/* on (1) or off (0); reply status, on. Turning them on drops older events. */
static unsigned char *events(unsigned char *o, const unsigned char *a, unsigned len)
{
    if (len != 1 || a[0] > 1) {
        *o++ = 1;
        return o;
    }
    if (a[0] && !mgmt_events)
        for (ev_held = 0; wifi_event_next(&ev);) {}
    mgmt_events = a[0];
    *o++ = 0, *o++ = (unsigned char)mgmt_events;
    return o;
}

/* country[2], le16 channels, le16 passive, i8 dBm; reply status, enforced */
static unsigned char *set_regdom(unsigned char *o, const unsigned char *a, unsigned len)
{
    int res = len != MGMT_REGDOM_LEN ? -1 : wifi_set_regdom(a, a[2] | a[3] << 8, a[4] | a[5] << 8, (signed char)a[6]);
    *o++ = res < 0, *o++ = res > 0;
    return o;
}

/* the new beacon body (mgmt.h) */
static unsigned char *ap_beacon(unsigned char *o, const unsigned char *a, unsigned len)
{
    *o++ = wifi_ap_beacon(a, len) ? 1 : 0;
    return o;
}

/* status, count, entries (mgmt.h); read-only */
static unsigned char *nv_info(unsigned char *o)
{
    static uint32_t keys[MGMT_NV_MAX];
    static unsigned lens[MGMT_NV_MAX];
    const volatile unsigned char *nv = mgmt_nv();
    unsigned count = nv ? pp_keys(nv, PERSPARAM_SIZE, keys, lens, MGMT_NV_MAX) : 0;
    *o++ = !nv, *o++ = (unsigned char)count;
    for (unsigned i = 0; i < count; i++) {
        uint8_t v[4] = {0, 0, 0, 0};
        if (lens[i] <= sizeof v) /* never a longer value: no passphrase or PMK leaves the BCO */
            pp_get(nv, PERSPARAM_SIZE, keys[i], v, sizeof v);
        o = put32(o, keys[i]);
        *o++ = (unsigned char)lens[i], *o++ = (unsigned char)(lens[i] >> 8);
        for (unsigned k = 0; k < sizeof v; k++)
            *o++ = v[k];
    }
    return o;
}

/* status (1 = no wired port in this build), then wired_probe's bytes */
static unsigned char *wired(unsigned char *o)
{
    int w = wired_probe(o + 1);
    *o = w < 0;                    /* cppcheck-suppress knownConditionTrueFalse ; the weak stub fails, wired.c replaces it */
    return o + 1 + (w > 0 ? w : 0); /* cppcheck-suppress knownConditionTrueFalse ; the same stub */
}

#ifdef WILD_OWN
static unsigned be32(const unsigned char *a)
{
    return (unsigned)a[0] << 24 | a[1] << 16 | a[2] << 8 | a[3];
}

/* be32 offset, bytes into the runtime core-image staging area */
static unsigned char *wild_write(unsigned char *o, const unsigned char *a, unsigned len)
{
    *o++ = len < 4 || wifi_wild_write(be32(a), a + 4, len - 4) ? 1 : 0;
    return o;
}

/* be32 length, be32 crc32; boot the staged image (falls back if dead) */
static unsigned char *wild_boot(unsigned char *o, const unsigned char *a, unsigned len)
{
    *o++ = len != 8 || wifi_wild_boot(be32(a), be32(a + 4)) ? 1 : 0;
    return o;
}

/* be32 core offset, be16 length; words go to the UART */
static unsigned char *wild_peek(unsigned char *o, const unsigned char *a, unsigned len)
{
    *o++ = len != 6 || wifi_wild_peek(be32(a), a[4] << 8 | a[5]) ? 1 : 0;
    return o;
}
#endif

unsigned mgmt_handle(const unsigned char *p, unsigned n, unsigned char *r)
{
    if (n < MGMT_HDR)
        return 0;
    unsigned len = p[4] << 8 | p[5];
    if (p[0] != 1 || MGMT_HDR + len > n)
        return 0;
    unsigned key = (unsigned)p[1] << 16 | p[2] << 8 | p[3];
    if (caches_reply(p[1]) && key == last_key) {
        for (unsigned i = 0; i < last_len; i++) r[i] = last_rsp[i];
        return last_len;
    }
    unsigned char *o = r + MGMT_HDR; /* reply payload; header filled at the end */
    unsigned char type = p[1];
    const unsigned char *a = p + MGMT_HDR;
    switch (type) {
    case MGMT_HELLO: o = hello(o); break;
    case MGMT_SCAN: o = scan(o, a, len, r + MGMT_MAX); break;
    case MGMT_SET_PROFILE: o = set_profile(o, a, len); break;
    case MGMT_FORGET: o = forget(o); break;
    case MGMT_STATUS: o = status(o); break;
    case MGMT_AP_START: o = ap_start(o, a, len); break;
    case MGMT_AP_STOP: o = ap_stop(o); break;
    case MGMT_AP_STATUS: o = ap_status(o); break;
    case MGMT_FLOW: o = flow(o, a, len); break;
    case MGMT_LINK_STATS: o = link_stats(o); break;
    case MGMT_EVENTS: o = events(o, a, len); break;
    case MGMT_SET_REGDOM: o = set_regdom(o, a, len); break;
    case MGMT_AP_BEACON: o = ap_beacon(o, a, len); break;
    case MGMT_NV_INFO: o = nv_info(o); break;
    case MGMT_WIRED_PROBE: o = wired(o); break;
#ifdef WILD_OWN
    case MGMT_WILD_WRITE: o = wild_write(o, a, len); break;
    case MGMT_WILD_BOOT: o = wild_boot(o, a, len); break;
    case MGMT_WILD_PEEK: o = wild_peek(o, a, len); break;
#endif
    default: *o++ = 0xff; break;
    }
    unsigned plen = o - (r + MGMT_HDR);
    r[0] = 1; r[1] = type | 0x80; r[2] = p[2]; r[3] = p[3]; r[4] = plen >> 8; r[5] = plen;
    if (caches_reply(type) && MGMT_HDR + plen <= sizeof last_rsp) {
        for (unsigned i = 0; i < MGMT_HDR + plen; i++) last_rsp[i] = r[i];
        last_len = MGMT_HDR + plen, last_key = key;
    }
    return MGMT_HDR + plen;
}
