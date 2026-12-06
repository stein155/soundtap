/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The station's standard firmware features (ADR 0135) with the real wifi.c on the host, built
 * with the shipped image's -DWILD_OWN:
 *
 * - link events: a deauthentication, a disassociation, beacon loss and a roam are queued for the
 *   SCM with the access point, its channel and the reason code;
 * - the regulatory domain: a scan visits only the allowed channels and only listens on the
 *   passive ones; a BSS on a channel outside it is not joined, the access point not started there;
 * - the SCAN's SSID: the directed pass probes for it, also without a profile;
 * - SET_PROFILE's BSSID: a fixed one is the only one joined, a hinted one comes first;
 * - roaming: below the threshold the station scans one channel per visit away from its own and
 *   goes back (0xbc) between visits, holds the SCM's frames while away, and roams only to an
 *   access point at least ROAM_DELTA stronger; the threshold has hysteresis; a fixed BSSID or a
 *   profile without the roam flag never leaves its channel;
 * - a SCAN while joined sweeps every channel with a wildcard probe the same way, the own one too,
 *   and lists what it heard and the joined BSS, not what older scans left in the table;
 * - a joined access point whose beacons change the Privacy bit the profile needs is left, after
 *   WIFI_SEC_MISMATCHES of them in a row, not on a single one;
 * - beacons that stop while the access point's data still comes do not drop the link at once:
 *   probe requests ask the access point, and only unanswered ones (or WIFI_BEACON_LOSS_MAX_MS)
 *   end it.
 *
 * As in wifi_poll_test.c, the test links without PIE and maps the pages wifi.c reaches by
 * address. Nothing here talks to a speaker. */
#include <assert.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>

#pragma GCC diagnostic ignored "-Wpointer-to-int-cast"
#pragma GCC diagnostic ignored "-Wint-to-pointer-cast"
#define memcpy wifi_memcpy
#define memset wifi_memset
#include "../src/wifi.c"
#undef memcpy
#undef memset
#include "../src/wpa.c"
#include "../src/wsec.c"

const unsigned char wild_own[4], wild_own_end[1];

void netcard_from_port(unsigned ch, const unsigned char *f, unsigned n)
{
    (void)ch, (void)f, (void)n;
}

__attribute__((constructor)) static void map_pages(void)
{
    static const unsigned long at[3] = {(unsigned long)WREG, MB & ~0xffful, 0xb1001000ul};
    static int probe;
    for (int i = 0; i < 3; i++)
        if (mmap((void *)at[i], 0x1000, PROT_READ | PROT_WRITE,
                 MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED_NOREPLACE, -1, 0) != (void *)at[i]) {
            perror("wifi_roam: map the WiLD registers, mailbox and UART");
            exit(2);
        }
    if ((uintptr_t)&probe >> 32) {
        fputs("wifi_roam: globals above 4 GiB; build with -no-pie\n", stderr);
        exit(2);
    }
}

static unsigned cmdbuf[4096];

static void cmd_ring(void)
{
    memset(cmdbuf, 0, sizeof cmdbuf);
    wr_init(&tx, 0, (uintptr_t)cmdbuf, sizeof cmdbuf / 4, 4, 2);
}

/* The commands written since cmd_ring(), in order: type, channel (scan commands), payload. */
struct cmd {
    unsigned type, chan;
    const unsigned char *pl;
};

static unsigned cmds(struct cmd *c, unsigned max)
{
    unsigned n = 0;
    for (unsigned w = 1; w < sizeof cmdbuf / 4 && cmdbuf[w] && n < max;) {
        unsigned len = cmdbuf[w] >> 16;
        const unsigned char *pl = (const unsigned char *)(cmdbuf + w + 3);
        c[n].type = cmdbuf[w + 1], c[n].pl = pl;
        c[n].chan = c[n].type == 0xc2 ? pl[0x27] : c[n].type == 0xc1 ? pl[0] : c[n].type == 0xbc ? pl[8] : 0;
        n++;
        w += 3 + (len - 8 + 3) / 4;
    }
    return n;
}

/* The joined access point's beacons reach the app while the radio is home (the core passes about
 * two a second up, here one, bco/wild/fw mac.c), unless it went dark. */
static int ap_dark;

static void tick(unsigned t)
{
    if (!ap_dark && state == WIFI_UP && bg_phase != BG_OFF && t % 1000 == 0)
        last_beacon = t;
    wifi_poll(t);
}

static void poll(unsigned t0, unsigned t1)
{
    for (unsigned t = t0; t < t1; t++)
        tick(t);
}

static void set_bss(unsigned i, const char *ssid, unsigned last, unsigned chan, signed char rssi)
{
    static const unsigned char ap_rates[] = {1, 4, 0x82, 0x84, 0x8b, 0x96};
    struct bss *b = &bsstab[i];
    memset(b, 0, sizeof *b);
    memcpy(b->bssid, "\x02\xaa\xbb\xcc\xdd\x00", 6), b->bssid[5] = (unsigned char)last;
    b->ssidlen = (unsigned char)strlen(ssid), memcpy(b->ssid, ssid, b->ssidlen);
    b->chan = (unsigned char)chan, b->rsn = 1, b->rsnok = 1, b->grp = 4; /* WPA2-PSK, CCMP */
    b->rssi = rssi, b->gen = (unsigned short)scan_gen;
    b->caps = 0x0011, b->seen = 1;
    memcpy(b->ies, ap_rates, sizeof ap_rates), b->ielen = sizeof ap_rates;
}

/* Joined to bsstab[0] ("Lab", channel 6) at the given averaged level, with these profile flags. */
static void joined(unsigned flags, signed char level, unsigned t)
{
    state = WIFI_IDLE; /* nothing to tear down in the core */
    wifi_leave();
    copy(cur.ssid, (const unsigned char *)"Lab", 3);
    cur.ssidlen = 3, have_cur = 1, prof_sec = WIFI_SEC_PSK;
    prof_flags = flags, copy(prof_bssid, bsstab[0].bssid, 6);
    roam_on = (flags & WIFI_ROAM) && !(flags & WIFI_BSSID_FIXED);
    copy(cur.bssid, bsstab[0].bssid, 6), cur.chan = bsstab[0].chan;
    now = t, state = WIFI_UP;
    link_up();
    rssi_avg16 = 16 * level;
    last_beacon = t, kicked = 0, txnfree = NTXFBUF, txready = 1; /* as join_done */
    while (wifi_event_next(&(struct wifi_event){0})) {}
}

/* Host-side TX frame buffers and the management frame ring, as wifi_join_test.c. */
static unsigned char txmem[NTXFBUF * TXFBUF] __attribute__((aligned(8)));
static unsigned frmbuf[28 * 6];
static void tx_frames(void)
{
    memset(frmbuf, 0, sizeof frmbuf);
    wr_init(&frm[2], 0, (uintptr_t)frmbuf, 28, 0x18, 5);
    txfbase = (unsigned)(uintptr_t)txmem;
    for (txnfree = 0; txnfree < NTXFBUF; txnfree++)
        txfbuf[txnfree] = txfbase + txnfree * TXFBUF, txbusy[txnfree] = 0;
}

/* The core hands every TX buffer back (wifi_join_test.c). */
static void core_returns_frames(void)
{
    while (wr_avail(&frm[2], 1)) {
        volatile unsigned *e = wr_reserve(&frm[2], 1, 1);
        e[1] = e[0], e[3] = 0;
        wr_commit(&frm[2], 1, 1);
        wr_reserve(&frm[2], 2, 1);
        wr_commit(&frm[2], 2, 1);
    }
}

/* A data frame from the joined access point (fromDS), as the core hands it up: AP_CLEAR a broadcast
 * IPv4 frame in the clear, AP_DECIPHERED the same deciphered by the core, AP_EAPOL an EAPOL frame
 * to us in the clear (which the supplicant takes also on a keyed link). */
enum { AP_CLEAR, AP_DECIPHERED, AP_EAPOL };
static void ap_data(int kind)
{
    static unsigned char d[0xcc + 8 + 20];
    memset(d, 0, sizeof d);
    d[0x94] = 0x18, d[0x97] = 0xc4;
    d[0xac] = 0x08, d[0xac + 1] = 0x02;
    memset(d + 0xac + 4, 0xff, 6);
    memcpy(d + 0xac + 10, cur.bssid, 6);
    memcpy(d + 0xac + 16, "\x02\x11\x22\x33\x44\x55", 6);
    memcpy(d + 0xcc, "\xaa\xaa\x03\x00\x00\x00\x08\x00", 8);
    d[0xcc + 8] = 0x45, d[0xcc + 8 + 3] = 20;
    if (kind == AP_DECIPHERED)
        d[0x94 + 7] = RX_DECIPHERED;
    if (kind == AP_EAPOL) {
        memcpy(d + 0xac + 4, own, 6);
        d[0xcc + 6] = 0x88, d[0xcc + 7] = 0x8e;
        d[0xcc + 8] = 2, d[0xcc + 9] = 3, d[0xcc + 10] = 0, d[0xcc + 11] = 0; /* 802.1X, Key, no body */
    }
    rx_station(d, sizeof d);
}

/* A beacon (fc 0x80) or probe response (0x50) of the joined access point with capability caps. */
static void joined_beacon(unsigned fc, unsigned caps)
{
    static unsigned char f[0xcc + 16];
    memset(f, 0, sizeof f);
    f[0x94] = 0x18, f[0xac] = (unsigned char)fc;
    memcpy(f + 0xac + 10, cur.bssid, 6), memcpy(f + 0xac + 16, cur.bssid, 6);
    f[0xcc + 10] = (unsigned char)caps;
    cur_beacon(f, sizeof f);
}

/* The probe requests to the joined access point among the TX frames since tx_frames(). */
static unsigned probes_sent(void)
{
    unsigned n = 0;
    for (unsigned i = 0; i < NTXFBUF; i++) {
        const unsigned char *d = txmem + i * TXFBUF + 8;
        if (txbusy[i] && d[0x18] == 0x40 && !memcmp(d + 0x1c, cur.bssid, 6) &&
            d[WSTATION_ASSOC_HDR] == 0 && d[WSTATION_ASSOC_HDR + 1] == cur.ssidlen &&
            !memcmp(d + WSTATION_ASSOC_HDR + 2, cur.ssid, cur.ssidlen))
            n++;
    }
    return n;
}

int main(void)
{
    struct wifi_event e;
    static struct cmd c[512];
    unsigned n;

    /* ---- link events ---- */
    scan_gen = 3;
    set_bss(0, "Lab", 1, 6, -60);
    nbss = 1;
    cmd_ring();
    joined(0, -60, 1000);
    kicked = 1, kick_sub = 0xc0, kick_reason = 3;
    wifi_poll(1001);
    assert(state == WIFI_FAILED && wifi_event_next(&e) && e.type == WIFI_EV_DEAUTH && e.reason == 3 &&
           !memcmp(e.bssid, bsstab[0].bssid, 6) && e.chan == 6 && !wifi_event_next(&e));
    joined(0, -60, 2000);
    kicked = 1, kick_sub = 0xa0, kick_reason = 8;
    wifi_poll(2001);
    assert(wifi_event_next(&e) && e.type == WIFI_EV_DISASSOC && e.reason == 8);
    /* the access point goes dark right after the join (power cut, no deauthentication): no beacon
     * ever reaches the app, and the link is lost all the same */
    joined(0, -60, 3000);
    ap_dark = 1;
    poll(3001, 3000 + WIFI_BEACON_LOSS_MS);
    assert(state == WIFI_UP && !wifi_event_next(&e));
    wifi_poll(3000 + WIFI_BEACON_LOSS_MS);
    assert(state == WIFI_FAILED && wifi_event_next(&e) && e.type == WIFI_EV_BEACON_LOSS && e.reason == 0);
    ap_dark = 0;
    /* a full queue keeps the newest */
    for (unsigned i = 0; i < NEVQ + 2; i++)
        post(WIFI_EV_DEAUTH, i);
    for (unsigned i = 2; i < NEVQ + 2; i++)
        assert(wifi_event_next(&e) && e.reason == i);
    assert(!wifi_event_next(&e));

    /* ---- regulatory domain: channels 1..11, 10 and 11 passive; the SCAN's SSID ---- */
    wifi_leave();
    state = WIFI_IDLE, have_cur = 0;
    assert(wifi_set_regdom((const unsigned char *)"US", 0x07ff, 0x0600, 30) == 0);
    assert(wifi_set_regdom((const unsigned char *)"XX", 0, 0, 20) == -1 && reg_chans == 0x07ff);
    assert(wifi_set_regdom((const unsigned char *)"XX", 0x07ff, 0, 31) == -1);
    cmd_ring();
    wifi_scan_ssid((const unsigned char *)"Hid", 3);
    assert(wifi_scan(1) == -1);
    poll(10000, 20000);
    assert(state == WIFI_IDLE);
    n = cmds(c, 512);
    unsigned probes[14] = {0}, listens[14] = {0}, directed = 0;
    for (unsigned i = 0; i < n; i++) {
        if (c[i].type == 0xc2) {
            probes[c[i].chan]++;
            if (c[i].pl[6]) {
                assert(c[i].pl[6] == 3 && !memcmp(c[i].pl + 7, "Hid", 3));
                directed++;
            }
        } else if (c[i].type == 0xc1) {
            listens[c[i].chan]++;
        }
    }
    for (unsigned ch = 1; ch <= 13; ch++) {
        assert(probes[ch] == (ch <= 9 ? SCAN_PASSES : 0));
        assert(listens[ch] == (ch == 10 || ch == 11 ? SCAN_PASSES : 0));
    }
    assert(directed == 9);
    /* nothing to join on a channel outside the domain; no access point on a passive one */
    copy(cur.ssid, (const unsigned char *)"Lab", 3);
    cur.ssidlen = 3, have_cur = 1, prof_sec = WIFI_SEC_PSK;
    set_bss(0, "Lab", 1, 12, -40);
    nbss = 1;
    assert(pick() == -1);
    bsstab[0].chan = 11; /* passive, but heard there: joinable */
    assert(pick() == 0);
    unsigned char body[16] = {0};
    assert(wifi_ap_start(11, 100, body, sizeof body) == -1 && wifi_ap_start(12, 100, body, sizeof body) == -1);
    assert(wifi_set_regdom((const unsigned char *)"00", 0x1fff, 0, 20) == 0);

    /* ---- the profile's BSSID ---- */
    scan_gen = 9;
    set_bss(0, "Lab", 1, 6, -75);
    set_bss(1, "Lab", 2, 1, -50);
    nbss = 2;
    have_cur = 1, roaming = 0;
    prof_flags = 0;
    assert(pick() == 1);                                   /* the strongest */
    prof_flags = WIFI_BSSID_HINT, copy(prof_bssid, bsstab[0].bssid, 6);
    assert(pick() == 0);                                   /* the hinted one first */
    prof_flags = WIFI_BSSID_FIXED;
    assert(pick() == 0);
    copy(prof_bssid, (const unsigned char *)"\x02\x00\x00\x00\x00\x77", 6);
    assert(pick() == -1);                                  /* fixed and not heard: nothing */
    prof_flags = WIFI_BSSID_HINT;
    assert(pick() == 1);                                   /* hinted and not heard: the strongest */

    /* ---- roaming: weak on channel 6, a 20 dB stronger AP of the SSID on channel 1 ---- */
    scan_gen = 20;
    set_bss(0, "Lab", 1, 6, -80);
    set_bss(1, "Lab", 2, 1, -60);
    set_bss(2, "Other", 3, 1, -30);                       /* another network: never a candidate */
    nbss = 3;
    cmd_ring();
    joined(WIFI_ROAM, -80, 100000);
    unsigned t = 100001, off_seen = 0, held = 0, dropped = 0;
    static const unsigned char frame[60] = {0x02, 0, 0, 0, 0, 1};
    copy(own, (const unsigned char *)"\x02\x11\x22\x33\x44\x55", 6);
    unsigned char f[60];
    memcpy(f, frame, sizeof f), memcpy(f + 6, own, 6);
    for (; t < 100000 + 12 * 1000 && state == WIFI_UP; t++) {
        tick(t);
        if (bg_phase == BG_OFF) {
            off_seen++;
            held += wifi_tx_free() == 0;
            unsigned d = wifi_tx_drop;
            dropped += radio_tx_eth(f, sizeof f) == -1 && wifi_tx_drop == d + 1;
            if (bg_chan == 1) /* the probe on channel 1 is answered */
                bsstab[1].gen = (unsigned short)scan_gen, bsstab[1].rssi = -60;
        }
    }
    assert(off_seen && held == off_seen && dropped == off_seen);
    assert(roaming && state == WIFI_JOINING && !memcmp(roam_bssid, bsstab[1].bssid, 6) &&
           !memcmp(cur.bssid, bsstab[1].bssid, 6) && cur.chan == 1);
    n = cmds(c, 512);
    unsigned visits = 0, homes = 0, last = 0;
    for (unsigned i = 0; i < n; i++) {
        if (c[i].type == 0xc2) {
            assert(c[i].chan != 6 && c[i].chan > last); /* never the own channel; each once, in order */
            assert(c[i].pl[6] == 3 && !memcmp(c[i].pl + 7, "Lab", 3)); /* directed at the SSID */
            last = c[i].chan, visits++;
            /* the next command takes the radio home to the access point */
            assert(i + 1 < n && c[i + 1].type == 0xbc && c[i + 1].chan == 6 &&
                   !memcmp(c[i + 1].pl, bsstab[0].bssid, 6));
            homes++;
        }
    }
    assert(visits == 12 && homes == 12);
    /* the roam completes: the SCM hears of it */
    jstep = J_4WAY, sm.state = WPA_DONE, keyed = 1, keys_due = 0;
    join_step();
    assert(state == WIFI_UP && !roaming && wifi_event_next(&e) && e.type == WIFI_EV_ROAMED &&
           !memcmp(e.bssid, bsstab[1].bssid, 6) && e.chan == 1);

    /* a candidate only 5 dB stronger: no roam, the next scan twice as far off */
    scan_gen = 30;
    set_bss(0, "Lab", 1, 6, -80);
    set_bss(1, "Lab", 2, 1, -75);
    nbss = 2;
    cmd_ring();
    joined(WIFI_ROAM, -80, 200000);
    for (t = 200001; t < 200000 + 12 * 1000; t++) {
        tick(t);
        if (bg_phase == BG_OFF && bg_chan == 1)
            bsstab[1].gen = (unsigned short)scan_gen;
    }
    assert(state == WIFI_UP && !roaming && bg_phase == BG_IDLE && bg_interval == 2 * BG_SHORT_MS &&
           bg_next == bg_last + 2 * BG_SHORT_MS);

    /* hysteresis: weak below -70, strong again only from -65 */
    weak = 0, rssi_avg16 = 16 * -68;
    bg_step();
    assert(!weak);
    rssi_avg16 = 16 * -71;
    bg_step();
    assert(weak && bg_phase == BG_IDLE); /* the next scan waits out its interval */
    rssi_avg16 = 16 * -68;
    bg_step();
    assert(weak);
    rssi_avg16 = 16 * -65;
    bg_step();
    assert(!weak);
    rssi_avg16 = 16 * -69;
    bg_step();
    assert(!weak);

    /* weak again 25 days after the last background scan (the ms clock past its sign wrap): the
     * next scan starts now, not some 24 days ahead */
    bg_scanned = 1, bg_last = now = 400000, bg_phase = BG_IDLE;
    now += 0x80000000u + 60000;
    rssi_avg16 = 16 * -75;
    bg_step();
    assert(weak && bg_next == now && bg_phase == BG_HOME);
    /* a scan 10 s back still holds the next one off for the rest of BG_SHORT_MS */
    weak = 0, bg_phase = BG_IDLE, bg_last = now - 10000;
    bg_step();
    assert(weak && bg_next == bg_last + BG_SHORT_MS && bg_phase == BG_IDLE);
    weak = 0, bg_scanned = 0;

    /* strong, a fixed BSSID or no roam flag: the radio never leaves its channel */
    static const struct {
        unsigned flags;
        signed char level;
    } stay[] = {{WIFI_ROAM, -60}, {WIFI_ROAM | WIFI_BSSID_FIXED, -85}, {0, -85}};
    for (unsigned k = 0; k < sizeof stay / sizeof *stay; k++) {
        cmd_ring();
        joined(stay[k].flags, stay[k].level, 300000);
        poll(300001, 300000 + 60000);
        assert(state == WIFI_UP && bg_phase == BG_IDLE && cmds(c, 512) == 0);
    }

    /* ---- a SCAN while joined (strong, no roam flag): every channel once, the own one too, with a
     * wildcard probe, home to the access point after each; the link stays up; the list holds what
     * this sweep heard (a network on the own channel too) and the joined BSS, not older entries ---- */
    scan_gen = 40;
    set_bss(0, "Lab", 1, 6, -50);
    set_bss(1, "Old", 4, 3, -60);
    bsstab[1].gen = (unsigned short)(scan_gen - 2); /* heard two scans ago, not since */
    nbss = 2;
    cmd_ring();
    joined(0, -50, 500000);
    wifi_scan_ssid(0, 0);
    assert(wifi_scan(1) == -1 && bg_list);
    static unsigned char ab[0xcc + 16]; /* the joined access point's beacon */
    memset(ab, 0, sizeof ab);
    ab[0x94] = 0x18, ab[0xac] = 0x80, ab[0xcc + 10] = 0x11;
    memcpy(ab + 0xac + 10, bsstab[0].bssid, 6), memcpy(ab + 0xac + 16, bsstab[0].bssid, 6);
    for (t = 500001; t < 500000 + 20000 && bg_list; t++) {
        tick(t);
        if (bg_phase == BG_OFF && bg_chan == 6 && nbss == 2) { /* the test AP on the own channel answers */
            set_bss(2, "New", 9, 6, -55);
            nbss = 3;
            cur_beacon(ab, sizeof ab); /* and the joined one beacons, heard during the visit */
        }
        assert(state == WIFI_UP && (!bg_list || wifi_scan(0) == -1));
    }
    assert(!bg_list && bg_phase == BG_IDLE && t - 500000 < 8000 && !roaming);
    /* home again, the joined access point's beacons keep the link: no beacon loss after the scan */
    poll(t, t + 2 * WIFI_BEACON_LOSS_MS);
    assert(state == WIFI_UP && !wifi_event_next(&e));
    assert(wifi_scan(0) == 3 && wifi_bss_heard(0) && !wifi_bss_heard(1) && wifi_bss_heard(2));
    n = cmds(c, 512);
    unsigned seen_ch[14] = {0};
    for (unsigned i = 0; i < n; i++)
        if (c[i].type == 0xc2) {
            assert(c[i].pl[6] == 0); /* wildcard: every network answers */
            seen_ch[c[i].chan]++;
            assert(i + 1 < n && c[i + 1].type == 0xbc && c[i + 1].chan == 6);
        }
    for (unsigned ch = 1; ch <= 13; ch++)
        assert(seen_ch[ch] == 1);

    /* ---- beacons stop, the access point's data keeps coming: probe it before leaving ---- */
    set_bss(0, "Lab", 1, 6, -50);
    nbss = 1;
    cmd_ring();
    tx_frames();
    joined(0, -50, 800000);
    for (t = 800001; t < 800000 + WIFI_BEACON_LOSS_MS; t++) {
        if (t % 100 == 0)
            ap_data(AP_CLEAR);
        wifi_poll(t);
    }
    /* no beacon for WIFI_BEACON_LOSS_MS, data until now: the link stays, the first probe goes out */
    assert(state == WIFI_UP && !wifi_event_next(&e) && probes_sent() == 0);
    for (; t < 800000 + WIFI_BEACON_LOSS_MS + 3 * WIFI_LOSS_PROBE_MS - 1; t++) {
        if (t % 100 == 0)
            ap_data(AP_CLEAR);
        wifi_poll(t);
    }
    assert(state == WIFI_UP && !wifi_event_next(&e) && probes_sent() == WIFI_LOSS_PROBES);
    /* none answered: the link is lost one interval after the last, within the bound */
    for (; state == WIFI_UP && t < 800000 + WIFI_BEACON_LOSS_MAX_MS + 10; t++) {
        if (t % 100 == 0)
            ap_data(AP_CLEAR);
        wifi_poll(t);
    }
    assert(state == WIFI_FAILED && t - 1 - 800000 == WIFI_BEACON_LOSS_MS + WIFI_LOSS_PROBES * WIFI_LOSS_PROBE_MS &&
           t - 1 - 800000 <= WIFI_BEACON_LOSS_MAX_MS);
    assert(wifi_event_next(&e) && e.type == WIFI_EV_BEACON_LOSS && !wifi_event_next(&e));

    /* the same, but the access point answers the first probe and its beacons come back: no loss */
    tx_frames();
    joined(0, -50, 900000);
    for (t = 900001; t < 900000 + 30000; t++) {
        if (t % 100 == 0)
            ap_data(AP_CLEAR);
        wifi_poll(t);
        if (probes_sent() == 1 && t < 900000 + WIFI_BEACON_LOSS_MS + 100)
            joined_beacon(0x50, 0x11); /* the probe response */
        if (t >= 900000 + WIFI_BEACON_LOSS_MS + 500 && t % 500 == 0)
            joined_beacon(0x80, 0x11);
    }
    assert(state == WIFI_UP && !wifi_event_next(&e) && probes_sent() == 1 && loss_probes == 0);
    core_returns_frames();
    tx_reclaim();
    assert(txnfree == NTXFBUF);

    /* keyed, frames from the access point's address that the core did not decipher are no sign of
     * life: unprotected data (dropped), and EAPOL to us in the clear, which the supplicant still
     * takes but anyone can send: lost after WIFI_BEACON_LOSS_MS, no probe */
    memcpy(own, "\x02\x00\x00\x00\x00\x01", 6);
    for (int kind = AP_CLEAR; kind <= AP_EAPOL; kind += AP_EAPOL - AP_CLEAR) {
        tx_frames();
        joined(0, -50, 950000);
        keyed = 1;
        for (t = 950001; state == WIFI_UP && t < 950000 + WIFI_BEACON_LOSS_MAX_MS; t++) {
            if (t % 100 == 0)
                ap_data(kind);
            wifi_poll(t);
        }
        keyed = 0;
        assert(state == WIFI_FAILED && t - 1 - 950000 == WIFI_BEACON_LOSS_MS && probes_sent() == 0 &&
               wifi_event_next(&e) && e.type == WIFI_EV_BEACON_LOSS);
    }
    /* keyed, data the core deciphered is: the link outlives WIFI_BEACON_LOSS_MS and probes */
    tx_frames();
    joined(0, -50, 960000);
    keyed = 1;
    for (t = 960001; t <= 960000 + WIFI_BEACON_LOSS_MS + 500; t++) {
        if (t % 100 == 0)
            ap_data(AP_DECIPHERED);
        wifi_poll(t);
    }
    keyed = 0;
    assert(state == WIFI_UP && !wifi_event_next(&e) && probes_sent() == 1);

    /* the probe waits while a background scan drains the TX buffers before leaving the channel */
    tx_frames();
    joined(0, -50, 970000);
    for (t = 970001; t < 970000 + WIFI_BEACON_LOSS_MS; t++) {
        if (t % 100 == 0)
            ap_data(AP_CLEAR);
        wifi_poll(t);
    }
    now = t, bg_phase = BG_DRAIN, tx_hold = TX_DRAIN;
    assert(!beacon_lost() && probes_sent() == 0 && loss_probes == 0);
    bg_phase = BG_HOME, tx_hold = TX_OPEN;
    assert(!beacon_lost() && probes_sent() == 1 && loss_probes == 1);
    /* back home from a channel visit: the time away counts for neither the beacons nor the data,
     * and the probes sent stay counted, the last one given a full interval again */
    cmd_ring();
    last_beacon = now - 9000, last_ap_rx = now - 300, off_since = now - 200, loss_probes = 2;
    loss_probe_t = now - 1200; /* the last probe went out before the visit */
    unsigned was = now;
    assert(go_home());
    assert(last_beacon == was - 8800 && last_ap_rx == was - 100 && loss_probes == 2 && loss_probe_t == was);
    /* a stamp from 24.8 days back or more reads as the future: a new link starts its data clock */
    tx_frames();
    last_ap_rx = 1000000 + 0x80000000u + 5000;
    joined(0, -50, 1000000);
    assert(last_ap_rx == 1000000);

    /* no beacon and no data either: lost after WIFI_BEACON_LOSS_MS as before, no probe needed */
    tx_frames();
    joined(0, -50, 1000000);
    for (t = 1000001; state == WIFI_UP && t < 1000000 + WIFI_BEACON_LOSS_MAX_MS; t++)
        wifi_poll(t);
    assert(state == WIFI_FAILED && t - 1 - 1000000 == WIFI_BEACON_LOSS_MS && probes_sent() == 0 &&
           wifi_event_next(&e) && e.type == WIFI_EV_BEACON_LOSS);

    /* data still comes but no TX buffer is ever free for a probe: lost at WIFI_BEACON_LOSS_MAX_MS */
    tx_frames();
    joined(0, -50, 1100000);
    for (t = 1100001; state == WIFI_UP && t < 1100000 + 2 * WIFI_BEACON_LOSS_MAX_MS; t++) {
        if (t % 100 == 0)
            ap_data(AP_CLEAR);
        if (t == 1100000 + WIFI_BEACON_LOSS_MS - 1)
            txnfree = 0, wifi_tx_ok++; /* buffers all out, the core still completing (no TX wedge) */
        if (t > 1100000 + WIFI_BEACON_LOSS_MS)
            wifi_tx_ok++;
        wifi_poll(t);
    }
    assert(state == WIFI_FAILED && t - 1 - 1100000 == WIFI_BEACON_LOSS_MAX_MS && probes_sent() == 0 &&
           wifi_event_next(&e) && e.type == WIFI_EV_BEACON_LOSS);

    /* ---- the joined access point drops the Privacy bit under the link: leave, the SCM hears it ---- */
    static unsigned char rb[0xcc + 16];
    memset(rb, 0, sizeof rb);
    rb[0x94] = 0x18, rb[0xac] = 0x80;
    set_bss(0, "Lab", 1, 6, -50);
    nbss = 1;
    cmd_ring();
    joined(0, -50, 600000);
    memcpy(rb + 0xac + 10, bsstab[0].bssid, 6), memcpy(rb + 0xac + 16, bsstab[0].bssid, 6);
    rb[0xcc + 10] = 0x11; /* ESS, Privacy: as joined */
    cur_beacon(rb, sizeof rb);
    wifi_poll(600001);
    assert(state == WIFI_UP && !wifi_event_next(&e));
    /* one frame without Privacy (a bad one, or forged), then fewer than WIFI_SEC_MISMATCHES in a
     * row with a good one between: the link stays (hardware 2026-12-06 left on the first) */
    rb[0xcc + 10] = 0x01; /* ESS alone */
    cur_beacon(rb, sizeof rb);
    wifi_poll(600002);
    assert(state == WIFI_UP && !wifi_event_next(&e));
    for (unsigned k = 1; k < WIFI_SEC_MISMATCHES - 1; k++) {
        cur_beacon(rb, sizeof rb);
        wifi_poll(600002 + k);
        assert(state == WIFI_UP && !wifi_event_next(&e));
    }
    rb[0xcc + 10] = 0x11;
    rb[0xac] = 0x50; /* a probe response counts as a beacon does */
    cur_beacon(rb, sizeof rb);
    rb[0xac] = 0x80;
    rb[0xcc + 10] = 0x01;
    for (unsigned k = 0; k < WIFI_SEC_MISMATCHES - 1; k++) {
        cur_beacon(rb, sizeof rb);
        wifi_poll(600010 + k);
        assert(state == WIFI_UP && !wifi_event_next(&e));
    }
    /* the network turned open: WIFI_SEC_MISMATCHES in a row, leave */
    cur_beacon(rb, sizeof rb);
    wifi_poll(600020);
    assert(state == WIFI_FAILED && fail_step == WIFI_FAIL_SECURITY && wifi_event_next(&e) &&
           e.type == WIFI_EV_SECURITY && !memcmp(e.bssid, bsstab[0].bssid, 6));
    /* an open profile on a network that turned protected leaves as well, not on the first beacon */
    joined(0, -50, 700000);
    prof_sec = WIFI_SEC_OPEN;
    rb[0xcc + 10] = 0x11;
    for (unsigned k = 0; k < WIFI_SEC_MISMATCHES; k++) {
        assert(state == WIFI_UP && !wifi_event_next(&e));
        cur_beacon(rb, sizeof rb);
        wifi_poll(700001 + k);
    }
    assert(state == WIFI_FAILED && wifi_event_next(&e) && e.type == WIFI_EV_SECURITY);
    /* a new join starts the count over: mismatches left from the last link do not count */
    joined(0, -50, 710000);
    prof_sec = WIFI_SEC_PSK;
    rb[0xcc + 10] = 0x01;
    for (unsigned k = 0; k < WIFI_SEC_MISMATCHES - 1; k++)
        cur_beacon(rb, sizeof rb);
    joined(0, -50, 720000);
    cur_beacon(rb, sizeof rb);
    wifi_poll(720001);
    assert(state == WIFI_UP && !wifi_event_next(&e));

    printf("ok: link events, regulatory channels, the SCAN's SSID, the profile's BSSID, roaming, a SCAN while "
           "joined, beacons that stop while data still comes and a network that changes its security under the link\n");
    return 0;
}
