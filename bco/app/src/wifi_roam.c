/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Background scan and roaming within the SSID (ADR 0135), like wpa_supplicant's bgscan simple,
 * and the sweep a SCAN asks for while joined: one channel per visit away from the own one.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

/* The next allowed channel after c other than the own one, 0 when none is left. */
static unsigned next_visit(unsigned c)
{
    while ((c = next_chan(c)) && c == cur.chan) {}
    return c;
}

/* The strongest access point of the SSID heard since this background scan began (on the own
 * channel or on a visit), other than the joined one; -1 if none. */
static int roam_candidate(void)
{
    int best = -1;
    for (unsigned i = 0; i < nbss; i++) {
        const struct bss *b = &bsstab[i];
        if (b->gen != scan_gen || b->rssi >= 0 || !match(b) || same(b->bssid, cur.bssid, 6) ||
            ((prof_flags & WIFI_BSSID_FIXED) && !same(b->bssid, prof_bssid, 6)))
            continue;
        if (best < 0 || stronger(b, &bsstab[best]))
            best = (int)i;
    }
    return best;
}

/* Leave the access point (locally, nothing on air) and join bsstab[i] with the same profile: the
 * same PMK, a fresh 4-way. */
static void roam_to(int i)
{
    copy(roam_bssid, bsstab[i].bssid, 6);
    drop_link();
    roaming = 1, jtries = 0, state = WIFI_JOINING;
    bg_phase = BG_IDLE, tx_hold = TX_OPEN;
    join_attempt();
}

/* A background scan visited every channel: roam when it found an access point at least
 * ROAM_DELTA stronger, else wait twice as long for the next one. */
static void bg_finish(void)
{
    int i = roam_candidate();
    bg_phase = BG_IDLE, bg_last = now, bg_scanned = 1, bg_list = 0;
    scan_end = now, scanned = 1;
    if (!roam_on || !weak) /* a SCAN's sweep on a strong link: the list only */
        return;
    if (i >= 0 && bsstab[i].rssi >= cur_rssi() + ROAM_DELTA) {
        roam_to(i);
        return;
    }
    bg_interval = bg_interval * 2 < BG_LONG_MS ? bg_interval * 2 : BG_LONG_MS;
    bg_next = now + bg_interval;
}

/* Back on the own channel: the core's join (0xbc) retunes the radio and its receive filter to the
 * access point and keeps the peer and its keys (JOIN_DONE, which would drop them, is not sent).
 * Beacon loss does not count the time away. 0 while the command ring is full. */
static int go_home(void)
{
    unsigned char bc[28];
    build_join_bc(bc, cur.bssid, cur.chan);
    if (!wr_cmd_checked(&tx, 0xbc, MGMT_MODULE, 11, bc, sizeof bc))
        return 0;
    DOORBELL();
    scan_chan = 0;
    if ((int)(off_since - last_beacon) >= 0)
        last_beacon += now - off_since;
    if ((int)(off_since - last_ap_rx) >= 0)
        last_ap_rx += now - off_since;
    loss_probe_t = now; /* an answer missed while away: the last probe gets a full interval again */
    tx_hold = TX_OPEN;
    return 1;
}

/* One step of the background scan, from wifi_poll while the link is up. */
static void bg_step(void)
{
    int r = cur_rssi();
    if (!roam_on && !bg_list)
        return;
    if (!weak && r < ROAM_THRESHOLD) {
        weak = 1, bg_interval = BG_SHORT_MS;
        /* elapsed ms since the last scan: a scan from 24.8 days back compared as signed ms put the
         * next one weeks ahead, and the station stayed on a weak access point meanwhile */
        bg_next = bg_scanned && now - bg_last < BG_SHORT_MS ? bg_last + BG_SHORT_MS : now;
    } else if (weak && r >= ROAM_THRESHOLD + ROAM_HYSTERESIS) {
        weak = 0;
    }
    switch (bg_phase) {
    case BG_IDLE:
        if (roam_on && weak && due(bg_next)) {
            age_table(); /* a new generation: what this scan hears */
            bg_chan = 0, bg_phase = BG_HOME, bg_until = now;
        }
        return;
    case BG_HOME:
        if (!due(bg_until))
            return;
        if (bg_list_restart) { /* a SCAN came during a roam scan: every channel from the first */
            bg_list_restart = 0;
            age_table();
            bg_chan = 0;
        }
        if (!weak && !bg_list) { /* strong again: stop looking */
            bg_phase = BG_IDLE;
            return;
        }
        /* a SCAN's sweep visits the own channel too: other networks there are not heard while
         * the receive filter keeps to the access point */
        if (!(bg_chan = bg_list ? next_chan(bg_chan) : next_visit(bg_chan))) {
            bg_finish();
            return;
        }
        bg_phase = BG_DRAIN, bg_until = now + BG_DRAIN_MS, tx_hold = TX_DRAIN;
        return;
    case BG_DRAIN: /* no new credit; leave once the buffers are back, or after BG_DRAIN_MS */
        tx_reclaim();
        if (txnfree < NTXFBUF && !due(bg_until))
            return;
        if (chan_active(bg_chan) && bg_list)
            probe_on(bg_chan, scan_ssid, scan_ssidlen); /* the SCAN's: a wildcard unless it named one */
        else if (chan_active(bg_chan))
            probe_on(bg_chan, cur.ssid, cur.ssidlen); /* directed: only the SSID's access points answer */
        else
            listen_on(bg_chan);
        scan_chan = bg_chan, off_since = now;
        bg_phase = BG_OFF, bg_until = now + DWELL_MS, tx_hold = TX_OFF;
        return;
    case BG_OFF:
        if (due(bg_until) && go_home())
            bg_phase = BG_HOME, bg_until = now + (bg_list ? BG_LIST_HOME_MS : BG_HOME_MS);
        return;
    }
}
