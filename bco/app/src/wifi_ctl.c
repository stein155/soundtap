/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The control requests mgmt.c passes on: join and leave a network (SET_PROFILE, FORGET), start,
 * update and stop the setup access point with its counters and client reports, and the access
 * point's step on each poll.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

int wifi_join(const unsigned char *ssid, unsigned ssid_len, unsigned sec, const unsigned char *key,
              unsigned key_len, const unsigned char s[32], unsigned flags, const unsigned char bssid[6])
{
    if (ssid_len < 1 || ssid_len > 32 || state == WIFI_AP ||
        !((sec == WIFI_SEC_OPEN && !key_len) || (sec == WIFI_SEC_PSK && key_len == 32) ||
          (sec == WIFI_SEC_WEP && (key_len == 7 || key_len == 15) && key[0] < 4 && key[1] <= WIFI_WEP_AUTO)))
        return -1;
    drop_link();
    copy(cur.ssid, ssid, ssid_len);
    cur.ssidlen = ssid_len;
    cur.grp = cur.rsn = cur.wpa = cur.proto = cur.pair = 0; /* STATUS reports nothing of an earlier network until one is picked */
    cur.rpair = cur.rakm = cur.rcaps = cur.wgrp = cur.wpair = 0;
    cur.caps = 0;
    bss_want(0, ssid, ssid_len);
    for (unsigned i = 0; i < 32; i++)
        pmk[i] = sec == WIFI_SEC_PSK ? key[i] : 0;
    for (unsigned i = 0; i < sizeof wep_key; i++)
        wep_key[i] = sec == WIFI_SEC_WEP && i < key_len - 2 ? key[2 + i] : 0;
    wep_len = sec == WIFI_SEC_WEP ? (unsigned char)(key_len - 2) : 0;
    wep_idx = sec == WIFI_SEC_WEP ? key[0] : 0, wep_auth = sec == WIFI_SEC_WEP ? key[1] : 0;
    prof_sec = sec;
    copy(seed, s, 32);
    wep_iv = seed[0] | seed[1] << 8 | (unsigned)seed[2] << 16;
    prof_flags = bssid ? flags & (WIFI_BSSID_FIXED | WIFI_BSSID_HINT | WIFI_ROAM) : 0;
    if (bssid)
        copy(prof_bssid, bssid, 6);
    roam_on = (prof_flags & WIFI_ROAM) && !(prof_flags & WIFI_BSSID_FIXED);
    roaming = 0, bg_phase = BG_IDLE, tx_hold = TX_OPEN, bg_scanned = 0;
    have_cur = 1, jtries = 0, join_t0 = now;
    fail_step = fail_code = 0;
    join_pending = 1, jstep = J_SCAN;
    if (state != WIFI_SCANNING) {
        int i = pick();
        if (i >= 0 && fresh(&bsstab[i])) {
            state = WIFI_JOINING, join_pending = 0;
            join_attempt();
        } else {
            scan_begin();
        }
    }
    return 0;
}

void wifi_leave(void)
{
    drop_link();
    for (unsigned i = 0; i < 32; i++)
        pmk[i] = seed[i] = 0;
    for (unsigned i = 0; i < sizeof wep_key; i++)
        wep_key[i] = 0;
    wep_len = 0;
    bss_want(0, 0, 0);
    have_cur = 0, join_pending = 0;
    prof_flags = roam_on = roaming = 0, bg_phase = BG_IDLE, tx_hold = TX_OPEN;
    if (state != WIFI_SCANNING && state != WIFI_AP)
        state = WIFI_IDLE;
}

/* AP start: 0xbc with our own MAC as BSSID, the beacon interval and the channel tunes the core and
 * puts it in ap_mode (bco/wild/fw scan.c), where it passes us probe requests; once it reports the
 * BSS (0xbd, or after a second) JOIN_DONE opens its queues and ap_step starts beaconing. Stock's
 * core beacons from a template (0xe2/0xe3) on its own TBTT timer; ours has neither, so the beacons
 * come from here. The body must be a well-formed IE list with an SSID. */
/* A beacon body the access point can send: fixed fields, then a well-formed IE list with an SSID.
 * Its TIM's offset (0 if it has none) in *tim; 0 if the body will do, -1 if not. */
static int ap_body_check(const unsigned char *body, unsigned len, unsigned *tim)
{
    unsigned o = 12, ssid = 0;
    if (len < 12 || len > sizeof ap_body)
        return -1;
    *tim = 0;
    while (o + 2 <= len && o + 2 + body[o + 1] <= len) {
        ssid |= body[o] == 0;
        if (body[o] == 5 && body[o + 1] >= 4)
            *tim = o;
        o += 2 + body[o + 1];
    }
    return o == len && ssid ? 0 : -1;
}

int wifi_ap_start(unsigned chan, unsigned bint, const unsigned char *body, unsigned len)
{
    unsigned char bc[28];
    unsigned tim;
    if (!chan_active(chan) || bint < 20 || bint > 1000 || state == WIFI_SCANNING ||
        ap_body_check(body, len, &tim))
        return -1;
    wifi_leave();
    for (unsigned i = 0; i < WIFI_AP_CLIENTS; i++)
        ap_drop(&cl[i]);
    copy(ap_body, body, len);
    ap_len = len, ap_ready = 0, ap_bint = bint, ap_beacons = 0, ap_tim = tim;
    ap_first = ap_hdrop = 0, ap_gh.n = 0;
    build_join_bc(bc, own, chan);
    bc[6] = bint, bc[7] = bint >> 8; /* beacon interval (a station passes its AP's, 100) */
    corebd = 0;
    if (!wr_cmd_checked(&tx, 0xbc, MGMT_MODULE, 11, bc, sizeof bc))
        return -1;
    DOORBELL();
    ap_deadline = now + 1000;
    state = WIFI_AP;
    return 0;
}

/* hostapd's beacon update (ERP protection and the like). The main loop runs this between two
 * passes, as it runs ap_step: a beacon or probe response is built whole from one body or the
 * other, and one already queued is a copy. The interval and TSF stay. */
int wifi_ap_beacon(const unsigned char *body, unsigned len)
{
    unsigned tim;
    if (state != WIFI_AP || ap_body_check(body, len, &tim))
        return -1;
    copy(ap_body, body, len);
    ap_len = len, ap_tim = tim;
    return 0;
}

void wifi_ap_stop(void)
{
    if (state == WIFI_AP) {
        state = WIFI_IDLE;
        /* every peer goes, and with them the core's ap_mode (bco/wild/fw sta.c) */
        if (wr_cmd_checked(&tx, CMD_PEER_CLEAR, 0x12, 0x11, 0, 0))
            DOORBELL();
    }
    ap_ready = 0, ap_gh.n = 0;
    for (unsigned i = 0; i < WIFI_AP_CLIENTS; i++)
        ap_drop(&cl[i]);
}

void wifi_ap_counters(unsigned c[WIFI_AP_COUNTERS])
{
    unsigned v[WIFI_AP_COUNTERS] = {ap_ready, ap_probes, ap_rx, wifi_tx_ok, wifi_tx_failed,
                                    wifi_tx_drop, wifi_rx_frames, ap_beacons};
    copy((unsigned char *)c, (unsigned char *)v, sizeof v);
}

unsigned wifi_ap_clients(unsigned char macs[][6])
{
    unsigned n = 0;
    for (unsigned i = 0; state == WIFI_AP && i < WIFI_AP_CLIENTS; i++)
        if (ap_fresh(&cl[i]))
            copy(macs[n++], cl[i].mac, 6);
    return n;
}

void wifi_ap_diag(unsigned d[WIFI_AP_DIAG])
{
    unsigned a = (unsigned)MB16(-8) << 2; /* HOST_FLAG2: the core's flight recorder, 0 before */
    d[0] = ap_first;
    for (unsigned i = 0; i < 3; i++)
        d[1 + i] = a && a < 0x1fd00u ? *(const volatile unsigned *)(WSRAM + a + 4 * (CORE_RC_APIN + i)) : 0;
    d[4] = ap_hdrop;
}

void wifi_ap_extra(unsigned d[WIFI_AP_EXTRA])
{
    unsigned a = (unsigned)MB16(-8) << 2;
    for (unsigned i = 0; i < WIFI_AP_EXTRA; i++)
        d[i] = a && a < 0x1fd00u ? *(const volatile unsigned *)(WSRAM + a + 4 * (CORE_RC_APIN + 3 + i)) : 0;
}

void wifi_ap_extra2(unsigned d[WIFI_AP_EXTRA2])
{
    unsigned a = (unsigned)MB16(-8) << 2;
    d[0] = tx_fail_beacon, d[1] = tx_fail_presp, d[2] = tx_fail_other;
    /* the core's RC_APBLOST follows its two blocks of kinds; the kinds follow in d */
    for (unsigned i = 0; i <= 2 * WIFI_AP_KINDS; i++) {
        unsigned v = a && a < 0x1fd00u ? *(const volatile unsigned *)(WSRAM + a + 4 * (CORE_RC_APTYPE + i)) : 0;
        d[i < 2 * WIFI_AP_KINDS ? 4 + i : 3] = v;
    }
}

unsigned wifi_ap_client_info(struct wifi_ap_client o[WIFI_AP_CLIENTS])
{
    unsigned n = 0;
    for (unsigned i = 0; state == WIFI_AP && i < WIFI_AP_CLIENTS; i++) {
        const struct client *c = &cl[i];
        if (!ap_fresh(c))
            continue;
        copy(o[n].mac, c->mac, 6);
        o[n].dozing = c->dozing, o[n].held = c->h.n, o[n].rssi = c->rssi, o[n].rate = c->rate;
        o[n].idle_ms = now - c->seen, o[n].rx_data = c->rx_data, o[n].rx_null = c->rx_null;
        o[n].tx_ok = c->tx_ok, o[n].tx_failed = c->tx_failed;
        o[n].retries = c->retries, o[n].repeats = c->repeats, o[n].seq = c->seq;
        o[n].null_gap_ms = c->null_gap, o[n].null_pm1 = c->null_pm1, o[n].null_pm0 = c->null_pm0;
        o[n].null_gaps_700_730 = c->null_g7;
        n++;
    }
    return n;
}

static void ap_step(void)
{
    if (!ap_ready) {
        unsigned char jd[6] = {0, 1, 0, 0, 0, 0}; /* no privacy, open the AC queues */
        if (!corebd && !due(ap_deadline))
            return;
        if (!wr_cmd_checked(&tx, CMD_JOIN_DONE, 0x12, 11, jd, sizeof jd))
            return; /* ring full: the next poll tries again */
        DOORBELL();
        ap_ready = 1;
        ap_t0 = now, ap_tbtt = 0;
    }
    /* what is still held for a client that woke up, and group frames once nobody dozes, go as
     * transmit buffers free up */
    for (unsigned i = 0; i < WIFI_AP_CLIENTS; i++)
        if (cl[i].state == 2 && !cl[i].dozing && cl[i].h.n)
            ap_release(i, &cl[i].h, &cl[i], AP_HOLD);
    if (ap_gh.n && !ap_anyone_dozing())
        ap_release(WIFI_AP_CLIENTS, &ap_gh, 0, AP_HOLD);
    /* One beacon at each target beacon transmission time: a TSF that is a multiple of the
     * interval (1 TU = 1024 us), stamped with that TSF. A dozing phone wakes at those times to
     * hear it. Before, beacons went every 102 ms instead of 102.4 and carried the ms clock, so
     * they drifted 0.4 ms a beacon against the times a phone wakes at (it missed most of them).
     * A late poll sends one, not a burst: the missed times are skipped. */
    if (due(ap_ms(ap_tbtt))) {
        ap_beacon();
        do
            ap_tbtt += ap_bint * 1024ull;
        while (due(ap_ms(ap_tbtt)));
    }
}
