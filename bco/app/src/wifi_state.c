/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The station's state, which the parts after this one share: the profile and its keys, the
 * network joined and its level, the 4-way's state machine, the keys the app enciphers with
 * itself, management frame protection, the join and scan steps. With it the small requests that
 * only set or read that state: the regulatory domain (SET_REGDOM) and the link events (EVENTS),
 * and the roaming state that link_up resets.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

static unsigned char own[6];
static unsigned g19, g20;
static unsigned state = WIFI_IDLE, now;
static struct bss cur;                 /* the network joined or being joined */
static int have_cur;
static unsigned char rates[8];         /* management/EAPOL rate vector: the AP's lowest rate */
static unsigned char data_rates[8];    /* data frames: the AP's rates fastest first (wstation_rate_chain) */
static unsigned char pmk[32], seed[32];
static unsigned prof_sec; /* the profile's security, WIFI_SEC_* (SET_PROFILE) */
/* A WEP profile (ADR 0136): the key and its index, the authentication asked for (WIFI_WEP_*), the
 * next IV (from the SCM's random seed, then counting up per frame), and the authentication
 * algorithm the join tries now (0 open system, 1 shared key) with the shared key's challenge. */
static unsigned char wep_key[13], wep_len, wep_idx, wep_auth;
static unsigned wep_iv, auth_alg, challenge_due;
static unsigned char challenge[253];
static unsigned challenge_len;
#define AUTH_SHARED_KEY 1
#define STATUS_ALG_UNSUPPORTED 13

/* MIB 20:11 Rssi (S8, read-only): the core's RSSI of the BSS we are joined to, in dBm. The own
 * WiLD core never writes that MIB, so it reads 0 there; the level of the AP's last beacon
 * in the scan table, which rx_frames keeps refreshing while joined, stands in for it. */
static signed char link_rssi(void)
{
    signed char v = g20 ? (signed char)WSRAM[g20 + MIB_RSSI] : 0;
    unsigned i;
    if (v < 0)
        return v;
    for (i = 0; i < nbss; i++)
        if (same(bsstab[i].bssid, cur.bssid, 6))
            return bsstab[i].rssi;
    return 0;
}

/* The joined access point's level averaged over its beacons (each moves it 1/8 of the way), in
 * 1/16 dBm, for the roaming decisions (ADR 0135); 0 until its first beacon after the join. */
static int rssi_avg16;

static void rssi_track(signed char r)
{
    if (r < 0)
        rssi_avg16 = rssi_avg16 ? rssi_avg16 + (16 * r - rssi_avg16) / 8 : 16 * r;
}

static int cur_rssi(void)
{
    return rssi_avg16 ? rssi_avg16 / 16 : link_rssi();
}

static struct wpa_sm sm;
static int keyed;                      /* PTK installed in the core */
static int ap_keyed;                   /* and the AP uses it: a unicast frame from it deciphered */
static unsigned keys_due;              /* WPA_RX_INSTALL_PTK/GTK not yet in the command ring */

/* The keys the app enciphers and deciphers itself (WEP, TKIP; ADR 0136), the core holding only a
 * mark for them (set_key). A TKIP key is the TK, then the MIC key from the AP (bytes 16-23, which
 * the station receives with) and the one to it (24-31, which it sends with). tsc: the last TSC
 * sent (pairwise) or accepted (both); a fresh key starts at 0, as the core's CCMP PN does. */
static struct swkey {
    unsigned char cipher; /* WSEC_*, 0 = none */
    unsigned char key[32];
    unsigned long long tsc, rxtsc;
} sw_pair, sw_grp[4];
/* A frame's body while the app enciphers or deciphers it: up to a TKIP header, LLC/SNAP and 1500
 * bytes, the Michael MIC and the ICV. */
static unsigned char secbuf[WSEC_TKIP_HDR + 8 + 1500 + WSEC_MIC + WSEC_ICV];
/* TKIP countermeasures (IEEE 802.11-2020 12.5.2.4): when a Michael MIC failed last, and since when
 * no TKIP network is joined after two failures within a minute (for CM_HOLD_MS). Both compare as
 * elapsed ms (cm_expire), so they hold across the ms clock's sign wrap at 24.8 days of uptime. */
static unsigned mic_fail_t, mic_fail_seen, cm_t, cm_on;
#define CM_WINDOW_MS 60000u
#define CM_HOLD_MS 60000u

/* Management frame protection (IEEE 802.11w, ADR 0136), once the 4-way negotiated it: the PTK's
 * TK for the robust unicast management frames the app protects and opens in software (CCMP with
 * the nonce's Management flag), their packet numbers (sent from MGMT_PN0 up, so they never meet
 * the core's data PNs under the same key; received checked apart from data, as the standard
 * keeps them), the IGTK for BIP on group-addressed ones, and an SA Query in flight after an
 * unprotected deauthentication or disassociation. */
static unsigned pmf;
static unsigned char mgmt_tk[16], igtk[16];
static unsigned long long mgmt_pn, mgmt_rxpn, ipn;
static unsigned igtk_id;
/* Protected QoS data from the AP, which the core passes up undeciphered (xport.c): an AP may send
 * it although we announce no WMM (a UniFi U6+ sent the ST20 all unicast so, 2026-12-13). The app
 * deciphers it under the CCMP PTK's TK, with a replay counter per TID (IEEE 802.11-2020
 * 12.5.3.4.4), apart from the core's for non-QoS data.
 * ponytail: software AES, about 1 MB/s; the engine with a 26-byte header if that is measured. */
static unsigned qos_keyed;
static unsigned char qos_tk[16];
static unsigned long long qos_rxpn[16];
static unsigned saq_on, saq_sent, saq_deadline, saq_id, saq_sub, saq_reason;
#define MGMT_PN0 (1ull << 40)
#define SAQ_MS 1000u /* wpa_supplicant's SA Query limit: no protected answer in this long, the link is gone */

/* join sub-steps */
enum { J_SCAN, J_SETUP, J_AUTH, J_ASSOC, J_4WAY, J_KEYS };
static unsigned jstep, jtries, deadline, join_pending, corebd, rxauthok, rxassocok, kicked;
static unsigned kick_sub, kick_reason; /* the deauthentication (0xc0) or disassociation (0xa0) and its reason */
static unsigned assoc_caps; /* the capability field of the AP's accepting association response */
/* Why the last join failed, for STATUS (wifi_fail): the step and the AP's status or reason code. */
static unsigned fail_step, fail_code;
#define JOIN_TRIES 5u /* auth/assoc attempts per join: a band-steering AP ignores the first few */
/* When SET_PROFILE came. wpa_supplicant (ap_scan=1) gives the driver's connect 10 s from about
 * then (wpas_start_assoc_cb), then disconnects, and the driver sends FORGET: a join result after
 * that never reaches it. So a join's handshake ends by JOIN_REPORT_MS after SET_PROFILE, and the
 * driver, which reads STATUS every second, reports it inside those 10 s; a handshake still gets
 * HS_MIN_MS, past the access point's first resend (1 s), when a scan came first. A roam's
 * handshake has HS_MS, as every handshake had before. */
static unsigned join_t0;
#define JOIN_REPORT_MS 7500u
#define HS_MIN_MS 1500u
#define HS_MS 8000u
static unsigned last_beacon;
/* The last data frame from the joined access point that passed the receive checks, and the probe
 * requests sent to it since its beacons stopped (loss_probes, the last at loss_probe_t). */
static unsigned last_ap_rx, loss_probes, loss_probe_t;
/* The joined access point's beacon or probe response no longer has the Privacy bit the profile
 * needs (set for WEP and WPA, clear for an open network): the BSS changed its security. Set after
 * WIFI_SEC_MISMATCHES such frames in a row (sec_bad counts them); one that matches starts over. */
static unsigned sec_changed, sec_bad;

/* scan: pass 0 passive (0xc1) channels 1..13, pass 1 wildcard probe (0xc2), then 0xe4 */
static unsigned scan_pass, scan_chan, scan_next;
/* When the last scan or background sweep ended (scanned: there was one). SET_PROFILE joins at once
 * only from a BSS heard in a scan this recent; otherwise it scans first, so no join starts from a
 * table entry heard before the access point changed its security (bsstab keeps BSS_KEEP scans). */
static unsigned scan_end, scanned;
#define JOIN_FRESH_MS 15000u
#define DWELL_MS 200u   /* per-channel app budget; must exceed the core listen (~112 ms) + its tail */
#define NCHAN 13u
#define LISTEN_MS 110u  /* a passive listen per channel (units of 1024 ticks ~= ms), as a probe listens */

/* ---- regulatory domain (SET_REGDOM, ADR 0135) ---- */

#define CHANS_ALL ((1u << NCHAN) - 1)
static unsigned reg_chans = CHANS_ALL, reg_passive;
static unsigned char reg_cc[2] = {'0', '0'};
static int reg_dbm = 20;

/* A channel the station may use, and one it may also probe on (and beacon on as the AP). */
static int chan_ok(unsigned c)
{
    return c >= 1 && c <= NCHAN && (reg_chans >> (c - 1) & 1);
}

static int chan_active(unsigned c)
{
    return chan_ok(c) && !(reg_passive >> (c - 1) & 1);
}

/* The next allowed channel after c, 0 when none is left. */
static unsigned next_chan(unsigned c)
{
    while (++c <= NCHAN)
        if (chan_ok(c))
            return c;
    return 0;
}

int wifi_set_regdom(const unsigned char cc[2], unsigned chans, unsigned passive, int max_dbm)
{
    if (!(chans & CHANS_ALL) || max_dbm < 0 || max_dbm > 30)
        return -1;
    reg_cc[0] = cc[0], reg_cc[1] = cc[1];
    reg_chans = chans & CHANS_ALL;
    reg_passive = passive & reg_chans;
    reg_dbm = max_dbm;
    /* The core has no TX power control we know of: the limit is recorded, not applied (ADR 0135).
     * Never guess an RF register for it. */
    return 0;
}

/* ---- link events (ADR 0135) ---- */

#define NEVQ 4u
static struct wifi_event evq[NEVQ];
static unsigned evhead, evcount;

int wifi_event_next(struct wifi_event *o)
{
    if (!evcount)
        return 0;
    *o = evq[evhead];
    evhead = (evhead + 1) % NEVQ, evcount--;
    return 1;
}

/* Queue an event about the access point in cur; a full queue gives up its oldest. */
static void post(unsigned type, unsigned reason)
{
    struct wifi_event *e;
    if (evcount == NEVQ)
        evhead = (evhead + 1) % NEVQ, evcount--;
    e = &evq[(evhead + evcount++) % NEVQ];
    e->type = (unsigned char)type, e->reason = (unsigned short)reason;
    copy(e->bssid, cur.bssid, 6);
    e->chan = cur.chan;
    e->rssi = (signed char)cur_rssi();
}

/* ---- roaming within the SSID (ADR 0135), like wpa_supplicant's bgscan simple ----
 * While the averaged level of the access point stays below ROAM_THRESHOLD the station scans in
 * the background, one channel per visit away from its own, and goes back between visits so the
 * link keeps running. It stops looking once the level is ROAM_HYSTERESIS above the threshold. A
 * scan that finds no access point of the SSID at least ROAM_DELTA stronger doubles the time to
 * the next, up to BG_LONG_MS. Above the threshold it never leaves its channel. */
#define ROAM_THRESHOLD (-70)
#define ROAM_HYSTERESIS 5
#define ROAM_DELTA 8
#define BG_SHORT_MS 30000u
#define BG_LONG_MS 300000u
#define BG_DRAIN_MS 50u  /* at most this long for the transmit buffers to empty before leaving */
#define BG_HOME_MS 500u  /* on the own channel between two visits */
#define BG_LIST_HOME_MS 300u /* the same during a sweep the SCM's SCAN asked for */
enum { BG_IDLE, BG_HOME, BG_DRAIN, BG_OFF };
static unsigned prof_flags, roam_on, roaming, weak;
static unsigned char prof_bssid[6], roam_bssid[6];
static unsigned bg_phase, bg_chan, bg_until, bg_next, bg_last, bg_interval, bg_scanned, off_since;
/* A SCAN while joined: the background scan visits every channel, the own one too, with a
 * wildcard probe (bg_list); bg_list_restart starts it over when a roam scan was running. */
static unsigned bg_list, bg_list_restart;

/* The station is (again) joined: a fresh level average and no background scan yet. A roam that
 * got here is reported. */
static void link_up(void)
{
    rssi_avg16 = 0, weak = 0, sec_changed = sec_bad = 0;
    last_ap_rx = now, loss_probes = 0;
    bg_phase = BG_IDLE, tx_hold = TX_OPEN, bg_list = bg_list_restart = 0;
    bg_interval = BG_SHORT_MS;
    if (roaming)
        post(WIFI_EV_ROAMED, 0);
    roaming = 0;
}

#define PEER_AP 0u
#define PEER_NONE 6u
#define CMD_PEER_ADD 0xb5
#define CMD_PEER_DEL 0xb6
#define CMD_JOIN_DONE 0xb8
#define CMD_PEER_CLEAR 0xb7
#define MGMT_MODULE 0x13

static int due(unsigned t)
{
    return (int)(now - t) >= 0;
}
