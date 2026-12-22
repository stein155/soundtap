/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The receive rings, as wifi_poll empties them: frames from the core (rx_frames) go to the scan
 * table and the watch on the joined access point (its beacons, their Privacy bit, beacon loss
 * and the probes that ask it), to the access point or to the station; the core's events go
 * through rx_cmds.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

/* A beacon or probe response (record b, n bytes) from the access point joined or being joined: its
 * heartbeat and level, and while joined its capability bit 4, Privacy, which must stay what the
 * profile needs; WIFI_SEC_MISMATCHES in a row that do not mean the access point changed its
 * security under the link (sec_changed). One alone did not: a single odd frame dropped a good link
 * (hardware 2026-12-06, back after 6 s; which frame it was, the log line below shows next time).
 * Beacons are not authenticated, so this stops a single forged frame, not a burst: three forged
 * beacons with an interval of 512 TU or more all pass the core's thinning (bco/wild/fw mac.c), and
 * three forged probe responses to us are not thinned at all; either still ends the link, also
 * under PMF. */
static void cur_beacon(const volatile unsigned char *b, unsigned n)
{
    if (!have_cur || !same(b + 0xac + 16, cur.bssid, 6))
        return;
    last_beacon = now;
    if (state != WIFI_UP)
        return;
    rssi_track((signed char)b[0xac + RXRSSI]);
    if (n <= 0xac + RXBODY + 11)
        return;
    if (!(b[0xac + RXBODY + 10] & 0x10) != (prof_sec == WIFI_SEC_OPEN)) {
#ifdef BCO_DEBUG_TRACE
        /* frame control, capability's low byte, channel scanned (0 home), count; then the length.
         * Trace build only: the shipped one stays quiet on the UART while the link is up. */
        hex("link privacy mismatch ", (unsigned)b[0xac] << 24 | (unsigned)b[0xac + RXBODY + 10] << 16 |
                                          (scan_chan & 0xff) << 8 | ((sec_bad + 1) & 0xff));
        hex("link privacy mismatch len ", n);
#endif
        if (++sec_bad >= WIFI_SEC_MISMATCHES)
            sec_changed = 1;
    } else {
        sec_bad = 0;
    }
}

/* A probe request to the joined access point alone (addr1 its BSSID), for its SSID: its probe
 * response reaches cur_beacon as a beacon does. 0 while no TX buffer is free. */
static int send_loss_probe(void)
{
    unsigned char body[2 + 32 + 2 + 8] = {0};
    static const unsigned char srates[8] = {0x82, 0x84, 0x8b, 0x96, 0x0c, 0x12, 0x18, 0x24};
    unsigned a = tx_buf(), n = 2 + cur.ssidlen;
    if (!a)
        return 0;
    body[1] = (unsigned char)cur.ssidlen;
    copy(body + 2, cur.ssid, cur.ssidlen);
    body[n] = 1, body[n + 1] = sizeof srates;
    copy(body + n + 2, srates, sizeof srates);
    n += 2 + sizeof srates;
    if (wframe((volatile uint8_t *)a, TXFBUF, 0x40, cur.bssid, own, cur.bssid, rates, 0, body, n) <= 0)
        return 0;
    tx_push(a, n, PEER_NONE, 0xffff);
    return 1;
}

/* Whether the joined access point is gone, from wifi_poll while the link is up and the radio home.
 * No beacon for WIFI_BEACON_LOSS_MS is loss only when no data came from it either: beacons alone
 * dropped a link still carrying data. While data still comes, probe requests ask the access point
 * itself; once WIFI_LOSS_PROBES went unanswered, or WIFI_BEACON_LOSS_MAX_MS passed without a
 * beacon or probe response, it is gone. */
static int beacon_lost(void)
{
    if (!due(last_beacon + WIFI_BEACON_LOSS_MS)) {
        loss_probes = 0;
        return 0;
    }
    if (due(last_ap_rx + WIFI_BEACON_LOSS_MS) || due(last_beacon + WIFI_BEACON_LOSS_MAX_MS))
        return 1;
    if (loss_probes && !due(loss_probe_t + WIFI_LOSS_PROBE_MS))
        return 0;
    if (loss_probes >= WIFI_LOSS_PROBES)
        return 1;
    /* Only while the radio is home and the SCM's frames flow: not while a background scan drains
     * the TX buffers before it leaves the channel, where the answer would come once it is gone. */
    if (tx_hold == TX_OPEN && (bg_phase == BG_IDLE || bg_phase == BG_HOME) && send_loss_probe()) {
#ifdef BCO_DEBUG_TRACE
        hex("link beacons gone, probe ", loss_probes);
#endif
        loss_probes++, loss_probe_t = now;
    }
    return 0;
}

static void rx_frames(void)
{
    while (wr_avail(&sup, 3)) {
        const volatile unsigned *e = wr_reserve(&sup, 3, 1);
        unsigned buf = e[0], len = e[2] >> 16;
#ifdef BCO_DEBUG_TRACE
        dg_sup3++;
#endif
        if (len > RXBUF)
            len = RXBUF;
        if (buf - rxfbase < NRXBUF * RXBUF && (buf - rxfbase) % RXBUF == 0 && nfree < NRXBUF) {
            const volatile unsigned char *b = (const volatile unsigned char *)buf;
            unsigned fc = le16(b + 0xac);
            /* Supply length excludes the eight-byte pool header (stock subtracts 0xc4). */
            unsigned n = len < RXBUF - 8 ? len + 8 : RXBUF;
#ifdef BCO_DEBUG_TRACE
            dg_frame++;
            {   /* any delivered frame from the test AP, BEFORE the fc/0x94 filter: splits
                 * never-delivered (PHY/core, dg_bokraw==0) from delivered-but-filtered.
                 * low16 = count, [23:16] = fc low byte, [31:24] = descriptor byte b[0x94]. */
                static const unsigned char bok[6] = {0x02, 0x00, 0x00, 0x00, 0x00, 0xa0};
                if (n >= 0xac + 24 && same(b + 0xac + 16, bok, 6))
                    dg_bokraw = ((dg_bokraw & 0xffff) + 1) | ((fc & 0xff) << 16) |
                                ((unsigned)b[0x94] << 24);
            }
#endif
            if (n > 0xac + 38 && ((fc & 0xfc) == 0x80 || (fc & 0xfc) == 0x50) && b[0x94] == 0x18) {
                /* beacon / probe response: the scan table, and the AP's heartbeat. Match the
                 * subtype only (mask the flag byte): a Retry-flagged probe response (fc 0x0850)
                 * passes the core subtype filter (REG(0x630)&0xfc) and must pass here too. */
#ifdef BCO_DEBUG_TRACE
                dg_bcn++;
                if ((fc & 0xfc) == 0x50)
                    dg_presp++;
                {   /* does the test AP's beacon (BSSID bok, ch1) reach RX at all? proves
                     * AGC-capture (never received, co-channel with the -33 dBm iPhone) vs a
                     * store/parse bug (received but not in bsstab). */
                    static const unsigned char bok[6] = {0x02, 0x00, 0x00, 0x00, 0x00, 0xa0};
                    if (same(b + 0xac + 16, bok, 6))   /* low16 = beacon count, high16 = last RSSI byte */
                        dg_bok = ((dg_bok & 0xffff) + 1) | ((unsigned)(unsigned char)b[0xac + RXRSSI] << 16);
                }
#endif
                bss_add((const unsigned char *)b + 0xac, n - 0xac, scan_chan, (signed char)b[0xac + RXRSSI]);
                cur_beacon(b, n);
            } else if (state == WIFI_AP) {
                rx_ap(b, n);
            } else {
#ifdef BCO_DEBUG_TRACE
                dg_nonbcn++;
                if (!dg_nbmark)
                    dg_nbmark = fc << 16 | b[0x94] << 8 | b[0x97];
                if (!dg_rxsub && n >= 0xcc && b[0x94] == 0x18 && b[0x97] == 0xc4) {
                    const volatile unsigned char *h = b + 0xac;
                    dg_rxsub = ((le16(h) & 0xfc) << 8)
                             | (same(h + 10, cur.bssid, 6) << 1)
                             | same(h + 4, own, 6);
                }
#endif
                rx_station(b, n);
            }
            rxfree[nfree++] = buf;
        }
#ifdef BCO_DEBUG_TRACE
        else
            dg_rxleak++;   /* completion whose buffer didn't match the pool: lost from rxfree */
#endif
        wr_commit(&sup, 3, 1);
    }
    rx_refill();
}

/* Command ring from the core: only event 0xbd (BSS set up) matters; skip the rest. */
static void rx_cmds(void)
{
    while (wr_avail(&rx, 1)) {
        unsigned w = wr_get(&rx, 1), kind = w & 0xff, len = w >> 16, words;
        if (kind == 1 && len >= 8 && len < 2400)
            words = 2 + (len - 8 + 3) / 4;
        else if (kind == 2 && len < 2400)
            words = (len + 3) / 4;
        else
            continue;
        for (unsigned t = 0; wr_avail(&rx, 1) < words; t++)
            if (t > 100000)
                return; /* the rest of the record never came; the next poll resyncs on it */
        if (kind == 1) {
            unsigned type = wr_get(&rx, 1) & 0xffff;
            words--;
            if (type == 0xbd && len == 8)
                corebd++;
#ifdef BCO_DEBUG_TRACE
            if (type == 0xc3 || type == 0xc4) {
                dg_evt++; /* the core's own scan progress / done events */
                if (words >= 7) {                   /* payload = {rxfiq, rxkeep, chan, vco, rxfcs, rxdwell} THIS channel */
                    wr_get(&rx, 1), words--;        /* module|src word */
                    hex(type == 0xc3 ? "core scan P rxfiq " : "core scan A rxfiq ", wr_get(&rx, 1)), words--;
                    hex("core scan rxkeep ", wr_get(&rx, 1)), words--;
                    hex("core scan chan ", wr_get(&rx, 1)), words--;
                    hex("core scan vco ", wr_get(&rx, 1)), words--;   /* bit31=good-initial; [23:16]=lockfail; [15:0]=m */
                    hex("core scan rxfcs ", wr_get(&rx, 1)), words--; /* frame-in with good FCS */
                    hex("core scan rxdwell ", wr_get(&rx, 1)), words--; /* frame-in during listen dwell (4|6) */
                }
            }
            dg_cmdrec++;
            if (dg_nev < sizeof dg_evseq)
                dg_evseq[dg_nev++] = type;
#endif
        }
        while (words--)
            wr_get(&rx, 1);
    }
}
