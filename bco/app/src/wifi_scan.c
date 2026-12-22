/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The scan (SCAN, ADR 0031 and 0135): passive and probing passes over the allowed channels, the
 * scan table's ageing, and the networks it lists for the SCM.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

/* passes per scan (the last one directed at the profile's SSID, if any). On hardware the pure-listen (passive) pass receives nothing: the core's RX/AGC
 * only wakes once a frame has been transmitted, so every captured frame comes from an active pass
 * (probe-req TX, then listen). All passes are therefore active: each is a fresh probe on the
 * channel, which both keeps RX alive and gives a weak AP (the test AP, -56 dBm next to a -33 dBm
 * hotspot on ch1) several independent chances to answer a directed probe. */
#define SCAN_PASSES 2u
#define SCAN_ALL_ACTIVE 1

/* The SSID the SCM's SCAN asked the directed pass to probe for (ADR 0135), 0 = the profile's. */
static unsigned char scan_ssid[32];
static unsigned scan_ssidlen;

void wifi_scan_ssid(const unsigned char *ssid, unsigned n)
{
    scan_ssidlen = ssid && n <= 32 ? n : 0;
    copy(scan_ssid, ssid, scan_ssidlen);
    bss_want(1, scan_ssid, scan_ssidlen);
}

/* One probe request on chan ([6] SSID length, [7..] SSID, the core's probe_req; n = 0 is the
 * wildcard), then its listen; the answers reach the scan table through rx_frames. */
static void probe_on(unsigned chan, const unsigned char *ssid, unsigned n)
{
    static const unsigned char rate_block[13] = {0x0c, 0x02, 0x04, 0x0b, 0x12, 0x96, 0x24,
                                                 0x48, 0x6c, 0x0c, 0x18, 0x30, 0x60};
    unsigned w[16];
    unsigned char *pr = (unsigned char *)w;
    for (unsigned j = 0; j < 64; j++)
        pr[j] = j < 6 ? 0xff : 0;
    if (n && n <= 32) {
        pr[6] = (unsigned char)n;
        copy(pr + 7, ssid, n);
    }
    pr[0x27] = (unsigned char)chan;
    copy(pr + 0x28, rate_block, 13);
    /* listen ~112 ms per channel (0x36, units of 1024 ticks ~= ms) so a full ~102 ms beacon
     * interval is covered and a weak AP is caught by its beacon, not only by a probe response;
     * extend ~30 ms (0x38) each time a probe response keeps the dwell alive. */
    pr[0x36] = LISTEN_MS, pr[0x38] = 30, pr[0x3c] = 6;
    wr_cmd(&tx, 0xc2, 0x0013, 2, w, 62);
    DOORBELL();
}

/* A listen without a probe (0xc1: channel, dwell, band), for a channel the regulatory domain
 * allows only passively. */
static void listen_on(unsigned chan)
{
    const unsigned p[2] = {chan | LISTEN_MS << 16, 6};
    wr_cmd(&tx, 0xc1, 0x0013, 1, p, 6);
    DOORBELL();
}

static void scan_step(void)
{
    if (!due(scan_next))
        return;
    if (scan_pass == SCAN_PASSES) { /* 0xe4 was sent a dwell ago: done */
        state = WIFI_IDLE;
        scan_chan = 0;
        scan_end = now, scanned = 1;
#ifdef BCO_DEBUG_TRACE
        hex("scan sup3 ", dg_sup3);
        hex("scan frame ", dg_frame);
        hex("scan bcn ", dg_bcn);
        hex("scan presp ", dg_presp);
        hex("scan evt ", dg_evt);
        hex("scan bshort ", dg_bss_short);
        hex("scan bnossid ", dg_bss_nossid);
        hex("scan nbss ", nbss);
        hex("scan bok ", dg_bok);   /* test AP beacons received this far: low16 count, high16 RSSI (0 = AGC-deaf) */
        hex("scan bokraw ", dg_bokraw);   /* test AP pre-filter: low16 count (0 = never delivered to app = PHY/core) */
        /* which APs the own core actually parsed this scan: SSID (8 bytes), len/chan/rssi.
         * proves whether the test AP reaches bsstab at all, and how strong. */
        for (unsigned i = 0; i < nbss && i < 16; i++) {
            const struct bss *bs = &bsstab[i];
            hex("scan ssidA ", (unsigned)bs->ssid[0] << 24 | bs->ssid[1] << 16 |
                               bs->ssid[2] << 8 | bs->ssid[3]);
            hex("scan ssidB ", (unsigned)bs->ssid[4] << 24 | bs->ssid[5] << 16 |
                               bs->ssid[6] << 8 | bs->ssid[7]);
            hex("scan ssidM ", (unsigned)bs->ssidlen << 24 | bs->chan << 16 |
                               ((unsigned)(unsigned char)bs->rssi << 8) | (bs->seen & 0xff));
        }
#endif
        return;
    }
    if (!(scan_chan = next_chan(scan_chan))) { /* the regulatory mask's channels, in order */
        if (++scan_pass == SCAN_PASSES) {
            wr_cmd(&tx, 0xe4, 0x13, 2, 0, 0);
            DOORBELL();
            scan_next = now + 200;
            return;
        }
        scan_chan = next_chan(0);
    }
    if (!SCAN_ALL_ACTIVE && scan_pass < SCAN_PASSES - 1) { /* passive beacon-listen passes (disabled: RX is deaf without a TX) */
        const unsigned p[2] = {scan_chan | 250u << 16, 6};
        wr_cmd(&tx, 0xc1, 0x0013, 1, p, 6);
        DOORBELL();
    } else if (!chan_active(scan_chan)) {
        listen_on(scan_chan); /* a passive channel of the regulatory domain: no probe on it */
    } else if (scan_pass == SCAN_PASSES - 1 && scan_ssidlen) {
        /* The last pass probes for one SSID: the one the SCM's SCAN named, else the profile's. A
         * hidden network answers only a probe that names it. The first pass stays a wildcard,
         * so the list still holds every network around. */
        probe_on(scan_chan, scan_ssid, scan_ssidlen);
    } else if (scan_pass == SCAN_PASSES - 1 && have_cur && cur.ssidlen <= 32) {
        probe_on(scan_chan, cur.ssid, cur.ssidlen);
    } else {
        probe_on(scan_chan, 0, 0);
    }
    scan_next = now + DWELL_MS;
}

/* A new scan generation. Age the table instead of wiping it: drop BSSes not heard in the last
 * BSS_KEEP scans, keep the rest so an intermittently-heard target survives into the join decision. */
static void age_table(void)
{
    unsigned w = 0;
    scan_gen++;
    for (unsigned i = 0; i < nbss; i++)
        if ((unsigned short)(scan_gen - bsstab[i].gen) < BSS_KEEP) {
            if (w != i)
                bsstab[w] = bsstab[i];
            w++;
        }
    nbss = w;
}

static void scan_begin(void)
{
    age_table();
#ifdef BCO_DEBUG_TRACE
    dg_sup3 = dg_frame = dg_bcn = dg_presp = dg_evt = dg_bok = dg_bokraw = 0;   /* per-scan so a capture is readable */
    dg_bss_short = dg_bss_nossid = 0;
#endif
    scan_pass = 0, scan_chan = 0, scan_next = now;
    state = WIFI_SCANNING;
}

int wifi_scan(int start)
{
#ifdef BCO_DEBUG_TRACE
    /* diag: every driver T_SCAN call — start flag, current state, nbss, join_pending — to see
     * why cfg80211 gets 0 BSSes while the core's own scan finds APs. */
    hex("scanreq ", (unsigned)start << 24 | (state & 0xff) << 16 | (join_pending & 1) << 12 |
                    (nbss & 0xff));
#endif
    if (state == WIFI_AP)
        return (int)nbss; /* the radio stays on the AP channel: the scan made before it */
    if (state == WIFI_UP) {
        /* Joined: the background scan visits every channel, one at a time between stays on the
         * own one (bg_step), so the list holds what is in range now and the link stays up. The
         * table without it held only what the join's scan heard, however long ago. */
        if (start && !bg_list) {
            bg_list = 1;
            if (bg_phase == BG_IDLE) {
                age_table();
                bg_chan = 0, bg_phase = BG_HOME, bg_until = now;
            } else {
                bg_list_restart = 1;
            }
        }
        return bg_list ? -1 : (int)nbss;
    }
    if (state == WIFI_SCANNING)
        return -1;
    if (start && (state == WIFI_IDLE || state == WIFI_FAILED) && !join_pending) {
        scan_begin();
        return -1;
    }
    return (int)nbss;
}

/* What a BSS offers, WIFI_BSS_*. */
static unsigned bss_sec(const struct bss *b)
{
    return b->rsn ? WIFI_BSS_RSN : b->wpa ? WIFI_BSS_WPA : (b->caps & 0x10) ? WIFI_BSS_WEP : WIFI_BSS_OPEN;
}

/* Whether SCAN lists bsstab[i]: a BSS heard in the last scan (its generation), or the one joined.
 * The table keeps BSS_KEEP scans for the join decision; the list says what is in range now. */
int wifi_bss_heard(unsigned i)
{
    if (i >= nbss)
        return 0;
    return bsstab[i].gen == scan_gen || (have_cur && state == WIFI_UP && same(bsstab[i].bssid, cur.bssid, 6));
}

int wifi_bss(unsigned i, struct wifi_bss *o)
{
    if (i >= nbss)
        return -1;
    const struct bss *b = &bsstab[i];
    o->ssid_len = b->ssidlen;
    copy(o->ssid, b->ssid, b->ssidlen);
    copy(o->bssid, b->bssid, 6);
    o->chan = b->chan;
    o->sec = bss_sec(b);
    o->grp = b->grp;
    o->rpair = b->rpair, o->rakm = b->rakm, o->rcaps = b->rcaps, o->wgrp = b->wgrp, o->wpair = b->wpair;
    /* the joined BSS: the core's own level (MIB 20:11); the rest: their last beacon */
    o->rssi = have_cur && state == WIFI_UP && same(cur.bssid, b->bssid, 6) ? link_rssi() : b->rssi;
    return 0;
}
