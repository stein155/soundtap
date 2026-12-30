/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* What the station receives from its access point (rx_station): data for the SCM or the
 * supplicant, the authentication, association, deauthentication and SA Query frames, and data
 * under the app's own keys, with the TKIP countermeasures a Michael MIC failure starts.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

static const unsigned char ap_bcast[6] = {0xff, 0xff, 0xff, 0xff, 0xff, 0xff}; /* every station */
static unsigned char eapframe[WPA_EAPOL_RX_MAX];
static unsigned eappend;
static unsigned char eth[14 + 1500];

static unsigned le16(const volatile unsigned char *p)
{
    return p[0] | p[1] << 8;
}

/* A received data frame: EAPOL to the supplicant, everything else to the SCM as an Ethernet
 * frame from sa to da (station: addr1/addr3, access point: addr3/addr2). */
static void rx_data(const volatile unsigned char *da, const volatile unsigned char *sa,
                    const volatile unsigned char *body, unsigned n)
{
    unsigned et, pl;
    if (n < 8 || body[0] != 0xaa || body[1] != 0xaa || body[2] != 3 || body[3] || body[4] ||
        body[5])
        return;
    et = body[6] << 8 | body[7];
    pl = n - 8;
    if (et == WPA_EAPOL_ETHERTYPE) {
        /* the 802.1X header (version, type, length) first: its length is read only once it is there */
        unsigned k = pl >= 4 ? 4 + (body[10] << 8 | body[11]) : ~0u;
        if (k <= pl && k <= sizeof eapframe) {
            copy(eapframe, body + 8, k);
            eappend = k;
        }
        return;
    }
    if ((state != WIFI_UP && state != WIFI_AP) || same(sa, own, 6))
        return; /* not keyed yet, or our own broadcast coming back */
    /* the core leaves trailing bytes past the payload: cut IP to its own length */
    if (et == 0x0800 && pl >= 20 && (body[8 + 2] << 8 | body[8 + 3]) <= pl)
        pl = body[8 + 2] << 8 | body[8 + 3];
    else if (et == 0x86dd && pl >= 40 && 40u + (body[8 + 4] << 8 | body[8 + 5]) <= pl)
        pl = 40 + (body[8 + 4] << 8 | body[8 + 5]);
    if (pl > 1500) {
        wifi_rx_drop++;
        return;
    }
    copy(eth, da, 6);
    copy(eth + 6, sa, 6);
    eth[12] = et >> 8, eth[13] = et;
    copy(eth + 14, body + 8, pl);
    wifi_rx_frames++;
    netcard_from_port(BCOLINK_CH_WIFI, eth, 14 + pl);
}

/* One received non-beacon frame. Header at +0xac, body at +0xcc (measured layout only). */
#define RX_DECIPHERED 1   /* record byte 7: the core deciphered this frame (bco/wild/fw xport.c) */
#define RX_SOFT 2         /* record byte 7: under a key the app deciphers (ADR 0136) */
#define REASON_MIC_FAILURE 14 /* IEEE 802.11 reason: Michael MIC failure (countermeasures) */

static void drop_link(void);

/* A deauthentication to the AP with an IEEE 802.11 reason code. */
static void send_deauth(unsigned reason)
{
    unsigned a = tx_buf();
    const unsigned char r[2] = {(unsigned char)reason, (unsigned char)(reason >> 8)};
    if (a && wframe((volatile uint8_t *)a, TXFBUF, 0xc0, cur.bssid, own, cur.bssid, rates, 0, r, 2) > 0)
        tx_push(a, 2, PEER_NONE, 0xffff);
}

/* A Michael MIC failure under the TKIP key (pairwise or group) with a good ICV: report it to the
 * AP, and on the second within CM_WINDOW_MS start the countermeasures (IEEE 802.11-2020
 * 12.5.2.4): deauthenticate with reason 14, drop the link and join no TKIP network for CM_HOLD_MS. */
static void mic_failure(int pairwise)
{
    unsigned char out[WPA_EAPOL_MAX];
    size_t n = wpa_mic_failure(&sm, pairwise, out);
    int second = mic_fail_seen && now - mic_fail_t < CM_WINDOW_MS;
    hex("tkip mic failure ", (unsigned)pairwise << 8 | (unsigned)second);
    if (n)
        send_eapol(out, (unsigned)n);
    mic_fail_seen = 1, mic_fail_t = now;
    if (!second)
        return;
    send_deauth(REASON_MIC_FAILURE);
    drop_link();
    cm_on = 1, cm_t = now;
    kicked = 1, fail_step = WIFI_FAIL_KICKED, fail_code = REASON_MIC_FAILURE;
    if (state == WIFI_UP)
        post(WIFI_EV_DEAUTH, REASON_MIC_FAILURE);
    state = WIFI_FAILED, join_pending = 0;
}

/* The countermeasures' clocks run out, on every poll: a failure older than CM_WINDOW_MS no longer
 * counts and the hold ends. Compared as signed ms, a failure or hold from 24.8 days back read as
 * recent again: one Michael failure then dropped the link, and TKIP networks stayed shut out. */
static void cm_expire(void)
{
    if (mic_fail_seen && now - mic_fail_t >= CM_WINDOW_MS)
        mic_fail_seen = 0;
    if (cm_on && now - cm_t >= CM_HOLD_MS)
        cm_on = 0;
}

/* Open a data frame from the AP that came up under one of the app's keys (RX_SOFT): copy its body
 * (n bytes) into secbuf and decipher it there. h is the 802.11 header (TA addr2; DA addr1 and SA
 * addr3, the frame coming from the DS). A TKIP frame must carry a TSC above its key's last one,
 * which it then takes. Returns the plaintext's length, *off its offset in secbuf, or -1 to drop. */
static int sw_open(const volatile unsigned char *h, const volatile unsigned char *body, unsigned n,
                   unsigned *off)
{
    unsigned char hh[24];
    struct swkey *k;
    unsigned long long tsc;
    int r;
    if (n < WSEC_WEP_OVERHEAD || n > sizeof secbuf)
        return -1;
    copy(hh, h, 24);
    copy(secbuf, body, n);
    if (!wsec_extiv(secbuf)) { /* WEP: a default key, unicast and group alike */
        k = &sw_grp[wsec_keyid(secbuf)];
        if (k->cipher != WSEC_WEP40 && k->cipher != WSEC_WEP104)
            return -1;
        r = wsec_wep_open(k->key, k->cipher == WSEC_WEP40 ? 5 : 13, secbuf, n);
        if (r < 0)
            return -1;
        *off = WSEC_WEP_HDR;
        return r;
    }
    k = (hh[4] & 1) ? &sw_grp[wsec_keyid(secbuf)] : &sw_pair;
    if (k->cipher != WSEC_TKIP || n < WSEC_TKIP_OVERHEAD)
        return -1;
    tsc = wsec_tkip_tsc(secbuf);
    if (tsc <= k->rxtsc)
        return -1; /* a replay, or a frame from before the key */
    r = wsec_tkip_open(k->key, k->key + 16, hh + 10, hh + 4, hh + 16, secbuf, n);
    if (r == WSEC_MIC_FAIL)
        mic_failure(k == &sw_pair);
    if (r < 0)
        return -1;
    k->rxtsc = tsc;
    *off = WSEC_TKIP_HDR;
    return r;
}

static void rx_station(const volatile unsigned char *b, unsigned len)
{
    const volatile unsigned char *h = b + 0xac, *body = b + 0xcc;
    unsigned fc, sub;
    /* Only a join or a link takes the AP's frames: after a join ended, its failure (STATUS) stays
     * as it ended until the driver has read it, whatever the AP still sends. */
    if (!have_cur || (state != WIFI_JOINING && state != WIFI_UP) || len < 0xcc || b[0x94] != 0x18 ||
        b[0x97] != 0xc4)
        return;
    fc = le16(h), sub = fc & 0xfc;
    if (!same(h + 10, cur.bssid, 6))
        return;
    if ((fc & 0x0c) == 0) { /* management, addressed to us */
        /* A deauthentication or disassociation may also go to everyone: an AP that restarts or
         * shuts its BSS down sends one broadcast instead of one per station. From our BSS (addr2
         * and addr3) it ends the link as a unicast one does. */
        int all = (sub == 0xc0 || sub == 0xa0) && same(h + 4, ap_bcast, 6) && same(h + 16, cur.bssid, 6);
        if ((!all && !same(h + 4, own, 6)) || (fc & 0x0300) || len < 0xcc + 2)
            return;
        /* Under PMF (ADR 0136) a robust frame from the AP (deauthentication, disassociation,
         * action) counts only protected: unicast under CCMP, group-addressed with BIP. An
         * unprotected deauthentication or disassociation starts an SA Query instead, an
         * unprotected action frame is dropped; any other protected frame is dropped too. */
        if (pmf && (sub == 0xc0 || sub == 0xa0 || sub == 0xd0)) {
            int m = all ? bip_open(h, body, len - 0xcc) : (fc & 0x4000) ? mgmt_open(h, body, len - 0xcc) : -2;
            if (m == -2 && sub != 0xd0)
                saq_start(sub, le16(body));
            if (m < 0)
                return;
            body = secbuf + (all ? 0 : WSEC_CCMP_HDR), len = 0xcc + (unsigned)m;
            if (len < 0xcc + 2)
                return;
        } else if (fc & 0x4000) {
            return;
        }
        if (sub == 0xd0 && pmf && len >= 0xcc + 4 && body[0] == 8) { /* SA Query (protected) */
            if (body[1] == 0) {        /* the AP asks: answer with its transaction id */
                const unsigned char r[4] = {8, 1, body[2], body[3]};
                send_protected(0xd0, r, 4);
            } else if (body[1] == 1 && saq_on && le16(body + 2) == saq_id)
                saq_on = 0;            /* it still has us: the unprotected frame was forged */
            return;
        }
        if (sub == 0xc0 || sub == 0xa0) {
            /* deauth / disassoc: keep the first one's reason. An AP often sends more than one
             * (the bench's: 15 for a wrong password, then 2 within a second); one before this
             * attempt's authentication went out was meant for the last attempt. */
            if (!kicked && (state == WIFI_UP || jstep >= J_AUTH))
                kicked = 1, kick_sub = sub, kick_reason = le16(body), fail_step = WIFI_FAIL_KICKED,
                fail_code = le16(body);
        } else if (sub == 0xb0 && len >= 0xcc + 6 && le16(body) == auth_alg && !(fc & 0x4000)) {
            /* Open system answers transaction 2; shared key's 2 carries the challenge text and
             * its 4 the result (IEEE 802.11-2020 12.3.3) */
            unsigned seq = le16(body + 2), st = le16(body + 4);
            if (st) { /* refused: the AP's status code says why */
                fail_step = WIFI_FAIL_AUTH, fail_code = st;
            } else if (seq == 2 && auth_alg != AUTH_SHARED_KEY) {
                rxauthok = 1;
            } else if (seq == 2 && len >= 0xcc + 8 && body[6] == 16 && body[7] &&
                       body[7] <= sizeof challenge && len >= 0xcc + 8 + body[7]) {
                /* the Challenge Text element is 1-253 bytes (IEEE 802.11-2020 9.4.2.8): a
                 * longer one, which only a forged frame carries, ran past the buffer */
                challenge_len = body[7];
                copy(challenge, body + 8, challenge_len);
                challenge_due = 1;
            } else if (seq == 4 && auth_alg == AUTH_SHARED_KEY) {
                rxauthok = 1;
            }
        } else if (sub == 0x10 && len >= 0xcc + 4) {
            if (le16(body + 2) == 0)
                rxassocok = 1, assoc_caps = le16(body);
            else
                fail_step = WIFI_FAIL_ASSOC, fail_code = le16(body + 2);
        }
        return;
    }
    /* data from the AP (fromDS), to us or a group address, with a body */
    if ((fc & 0x0c) != 8 || (fc & 0x0300) != 0x0200 || (sub & 0x40) ||
        !(same(h + 4, own, 6) || (h[4] & 1)))
        return;
    /* The core deciphers protected frames (ADR 0031) and marks them in record byte 7. Once keyed,
     * take nothing else: a frame still protected had no key, an unmarked one came in clear. One
     * exception: EAPOL to us in the clear (802.1X control port). An AP that missed our Message 4
     * has no key yet and resends Message 3 unprotected; the supplicant checks its MIC. */
    /* A frame under one of the app's keys (TKIP, ADR 0136) the app deciphers itself, and from then
     * on it counts as the core's deciphered ones do. */
    int clear_eapol = same(h + 4, own, 6) && len >= 0xcc + 8 && body[6] == 0x88 && body[7] == 0x8e;
    int dec = b[0x94 + 7] == RX_DECIPHERED;
    unsigned n = len - 0xcc, off = 0;
    const volatile unsigned char *pl = body;
    if ((fc & 0x4000) && b[0x94 + 7] == RX_SOFT && (sub & 0x80) && qos_keyed) {
        int m = qos_open(h, body, n);
        if (m < 0) {
            wifi_rx_drop++;
            return;
        }
        pl = secbuf + WSEC_CCMP_HDR, n = (unsigned)m, dec = 1;
    } else if ((fc & 0x4000) && b[0x94 + 7] == RX_SOFT) {
        int m = sw_open(h, body, n, &off);
        if (m < 0) {
            wifi_rx_drop++;
            return;
        }
        pl = secbuf + off, n = (unsigned)m, dec = 1;
    } else if (fc & 0x4000) {
        wifi_rx_drop++;
        return;
    }
    if (keyed && !dec && !clear_eapol) {
        wifi_rx_drop++;
        return;
    }
    if (keyed && dec && same(h + 4, own, 6))
        ap_keyed = 1; /* a group frame proves only the GTK, which the AP uses regardless */
    if (!keyed || dec)
        last_ap_rx = now; /* the access point is still there, whatever its beacons do */
    rx_data(h + 4, h + 16, pl, n);
}
