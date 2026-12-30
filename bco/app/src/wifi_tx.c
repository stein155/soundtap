/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* What the station sends: the core's key commands, the join body (0xbc), authentication and
 * association requests, protected management frames with the SA Query (and the openers of the
 * protected frames that answer them), data the app enciphers itself (WEP, TKIP), EAPOL-Key
 * frames and the SCM's Ethernet frames (radio_tx_eth).
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

/* ---- keys (stock builders 0x60113268/3e0/3424/36e8: types 11..14, module 18, flag 1) ---- */

static void put32(unsigned char *p, unsigned v)
{
    p[0] = v, p[1] = v >> 8, p[2] = v >> 16, p[3] = v >> 24;
}

/* Pairwise (type 13) or group (type 11) key of cipher suite type cipher; key == 0 deletes (types
 * 14 / 12). A CCMP key goes to the core's engine. Any other (WEP, TKIP) is the app's (ADR 0136):
 * the install names the cipher and carries no key bytes, so the core only knows to pass the frames
 * under it up undeciphered; the key itself stays here (sw_pair, sw_grp). A group key's rsc (6
 * bytes, little-endian, or 0) is its last packet number, from the Key RSC, at bytes 24-29: the
 * core accepts only frames above it. */
static int set_key(int pairwise, unsigned idx, const unsigned char *key, unsigned cipher,
                   const unsigned char *rsc)
{
    union { unsigned w[13]; unsigned char b[52]; } p;
    unsigned type, len;
    for (unsigned i = 0; i < 13; i++)
        p.w[i] = 0;
    if (pairwise) {
        type = key ? 13 : 14, len = key ? 52 : 6;
        if (key) {
            put32(p.b + 8, cipher), p.b[19] = 16;
            if (cipher == WSEC_CCMP)
                copy(p.b + 20, key, 16);
        }
        copy(p.b + (key ? 12 : 0), cur.bssid, 6);
    } else {
        type = key ? 11 : 12, len = key ? 40 : 2;
        if (key) {
            put32(p.b, cipher), p.b[4] = idx, p.b[7] = 16;
            if (cipher == WSEC_CCMP)
                copy(p.b + 8, key, 16);
            if (rsc)
                copy(p.b + 24, rsc, 6);
        } else {
            p.b[0] = idx;
        }
    }
    if (!wr_cmd_checked(&tx, type, 18, 1, p.w, len))
        return -1;
    DOORBELL();
    return 0;
}

/* ---- join body (0xbc): BSSID, capability, channel, 13-byte rate block, HT u16s, band ---- */

static void build_join_bc(unsigned char bc[28], const unsigned char bssid[6], unsigned chan)
{
    static const unsigned char tail[13] = {0x0c, 0x82, 0x84, 0x8b, 0x0c, 0x12, 0x96,
                                           0x18, 0x24, 0x30, 0x48, 0x60, 0x6c};
    for (unsigned i = 0; i < 28; i++)
        bc[i] = 0;
    copy(bc, bssid, 6);
    bc[6] = 0x64; /* capability as captured from stock */
    bc[8] = chan;
    copy(bc + 9, tail, 13);
    bc[26] = 6; /* band selector: 2.4 GHz */
}

/* ---- TX ---- */

static unsigned tx_buf(void)
{
    tx_reclaim();
    if (!txnfree || !wr_avail(&frm[2], 0))
        return 0;
    return txfbuf[txnfree - 1];
}

/* Record = stock 0x600584b0: buffer, {1, len+0xc4}, peer slot, destination. The core enciphers a
 * protected frame on its cipher engine (ADR 0031). */
static void tx_push(unsigned addr, unsigned body_len, unsigned peer, unsigned dest)
{
    txnfree--;
    txbusy[(addr - txfbase) / TXFBUF] = 1;
    volatile unsigned *e = wr_reserve(&frm[2], 0, 1);
    e[0] = addr, e[1] = 0, e[2] = 1u | (body_len + 0xc4) << 16;
    e[3] = 0, e[4] = peer | dest << 16, e[5] = 0;
    wr_commit(&frm[2], 0, 1);
    DOORBELL();
    wifi_tx_frames++;
}

/* The first authentication frame: open system (wstation_auth), or for WEP's shared key algorithm
 * 1, transaction 1. */
static int send_auth(void)
{
    unsigned a = tx_buf();
    static const unsigned char shared1[6] = {AUTH_SHARED_KEY, 0, 1, 0, 0, 0};
    if (!a)
        return 0;
    if (auth_alg == AUTH_SHARED_KEY ?
            wframe((volatile uint8_t *)a, TXFBUF, 0xb0, cur.bssid, own, cur.bssid, rates, 0, shared1, 6) <= 0 :
            !wstation_auth((volatile uint8_t *)a, TXFBUF, own, cur.bssid, rates))
        return 0;
    tx_push(a, 6, PEER_NONE, 0xffff);
    return 1;
}

/* Shared key authentication's third frame: algorithm 1, transaction 3, status 0 and the AP's
 * challenge text, enciphered with the WEP key (IEEE 802.11-2020 12.3.3.3): the Protected bit set,
 * sent TX_RAW, as the app enciphered it. */
static int send_challenge(void)
{
    unsigned a = tx_buf(), n = 6 + 2 + challenge_len, len;
    unsigned char *p = secbuf + WSEC_WEP_HDR;
    volatile unsigned char *b = (volatile unsigned char *)a;
    if (!a)
        return 0;
    p[0] = AUTH_SHARED_KEY, p[1] = 0, p[2] = 3, p[3] = 0, p[4] = 0, p[5] = 0;
    p[6] = 16, p[7] = (unsigned char)challenge_len;
    copy(p + 8, challenge, challenge_len);
    len = wsec_wep_protect(wep_key, wep_len, wep_idx, wep_iv++, secbuf, n);
    if (wframe(b, TXFBUF, 0x40b0, cur.bssid, own, cur.bssid, rates, 0, secbuf, len) <= 0)
        return 0;
    b[8 + 0x13] = b[0x94 + 0x13] = 1; /* TX_RAW */
    tx_push(a, len, PEER_NONE, 0xffff);
    return 1;
}

/* The RSN capabilities this station asks for: MFPC when management frame protection is on, and
 * MFPR when the access point requires it. */
static unsigned rsn_caps(void)
{
    return cur.mfp ? WPA_CAP_MFPC | (cur.rcaps & WPA_CAP_MFPR) : 0;
}

static int send_assoc(void)
{
    unsigned a = tx_buf();
    int body;
    if (!a)
        return 0;
    /* an open network: neither a security IE nor the Privacy bit; a PSK one the RSN or WPA IE of
     * what join_attempt chose */
    unsigned char ie[WPA_IE_MAX];
    unsigned ielen = 0;
    if (prof_sec == WIFI_SEC_PSK)
        ielen = wpa_own_ie(ie, cur.proto, cur.grp, cur.pair, cur.akm, rsn_caps());
    body = wstation_assoc((volatile uint8_t *)a, TXFBUF, own, cur.bssid, rates,
                          (const char *)cur.ssid, cur.ssidlen, cur.caps, ie, ielen,
                          prof_sec != WIFI_SEC_OPEN);
    if (body <= 0)
        return 0;
    tx_push(a, (unsigned)body, PEER_NONE, 0xffff);
    return 1;
}

/* ---- protected management frames (ADR 0136) ---- */

/* A robust management frame to the AP under PMF: action, deauthentication or disassociation,
 * enciphered by the app as CCMP under the PTK's TK, sent TX_RAW. */
static int send_protected(unsigned fc, const unsigned char *body, unsigned n)
{
    unsigned a = tx_buf(), len;
    unsigned char hdr[24];
    volatile unsigned char *b = (volatile unsigned char *)a;
    if (!a || !pmf || n > 64)
        return 0;
    for (unsigned i = 0; i < 24; i++)
        hdr[i] = 0;
    hdr[0] = (unsigned char)fc, hdr[1] = 0x40;
    copy(hdr + 4, cur.bssid, 6), copy(hdr + 10, own, 6), copy(hdr + 16, cur.bssid, 6);
    copy(secbuf + WSEC_CCMP_HDR, body, n);
    /* The core writes the sequence number and the Duration after this; CCMP masks the first out
     * of its AAD and leaves the second out. */
    len = wsec_ccmp_protect(mgmt_tk, hdr, ++mgmt_pn, secbuf, n);
    if (wframe(b, TXFBUF, fc | 0x4000, cur.bssid, own, cur.bssid, rates, 0, secbuf, len) <= 0)
        return 0;
    b[8 + 0x13] = b[0x94 + 0x13] = 1; /* TX_RAW */
    tx_push(a, len, PEER_NONE, 0xffff);
    return 1;
}

/* The SA Query request; SAQ_MS counts from when it went out. With every TX buffer taken it is
 * tried again on the next poll: counted from the forged frame, an unsent query became a
 * disconnect whenever the transmit queue was full. */
static void saq_send(void)
{
    const unsigned char q[4] = {8, 0, (unsigned char)saq_id, (unsigned char)(saq_id >> 8)};
    if (send_protected(0xd0, q, 4))
        saq_sent = 1, saq_deadline = now + SAQ_MS;
}

/* An unprotected deauthentication or disassociation under PMF may be forged: ask the AP over a
 * protected SA Query whether it still has the association; no answer within SAQ_MS ends the link
 * with the frame's reason (IEEE 802.11-2020 11.13). */
static void saq_start(unsigned sub, unsigned reason)
{
    if (saq_on)
        return;
    saq_id = (now ^ WREG[0x580 / 4]) & 0xffff;
    saq_on = 1, saq_sent = 0, saq_sub = sub, saq_reason = reason;
    saq_send();
}

/* An SA Query that got no protected answer within SAQ_MS of going out: the AP did send us away. */
static void saq_check(void)
{
    if (saq_on && !saq_sent)
        saq_send();
    else if (saq_on && due(saq_deadline) && !kicked) /* a frame that sent us away comes first */
        saq_on = 0, kicked = 1, kick_sub = saq_sub, kick_reason = saq_reason,
        fail_step = WIFI_FAIL_KICKED, fail_code = saq_reason;
}

/* Open a protected management frame from the AP (the body at body, n bytes) into secbuf: CCMP
 * under the PTK's TK, its PN above the last one. Returns the plaintext's length, -1 to drop. */
static int mgmt_open(const volatile unsigned char *h, const volatile unsigned char *body, unsigned n)
{
    unsigned char hh[24];
    unsigned long long pn;
    int r;
    if (n < WSEC_CCMP_HDR + WSEC_CCMP_MIC || n > sizeof secbuf)
        return -1;
    copy(hh, h, 24);
    copy(secbuf, body, n);
    pn = wsec_ccmp_pn(secbuf);
    if (pn <= mgmt_rxpn || (r = wsec_ccmp_open(mgmt_tk, hh, secbuf, n)) < 0)
        return -1;
    mgmt_rxpn = pn;
    return r;
}

/* Open protected QoS data to us (body: QoS control, CCMP header, ciphertext, MIC; n bytes) into
 * secbuf. Returns the plaintext's length, -1 to drop. */
static int qos_open(const volatile unsigned char *h, const volatile unsigned char *body, unsigned n)
{
    unsigned char hh[24];
    unsigned long long pn;
    unsigned tid;
    int r;
    if (!qos_keyed || !same(h + 4, own, 6) || n < 2 + WSEC_CCMP_HDR + WSEC_CCMP_MIC || n - 2 > sizeof secbuf)
        return -1;
    tid = body[0] & 0x0f;
    copy(hh, h, 24);
    copy(secbuf, body + 2, n - 2);
    pn = wsec_ccmp_pn(secbuf);
    if (pn <= qos_rxpn[tid] || (r = wsec_ccmp_open_qos(qos_tk, hh, (int)tid, secbuf, n - 2)) < 0)
        return -1;
    qos_rxpn[tid] = pn;
    return r;
}

/* A group-addressed robust management frame under PMF: it must end in an MMIE whose MIC holds
 * under the IGTK, with a newer IPN. Returns the body's length without the MMIE, -1 to drop. */
static int bip_open(const volatile unsigned char *h, const volatile unsigned char *body, unsigned n)
{
    unsigned char hh[24];
    unsigned keyid;
    uint64_t got;
    if (n > sizeof secbuf || n < WSEC_MMIE_LEN)
        return -1;
    copy(hh, h, 24);
    copy(secbuf, body, n);
    if (!wsec_bip_check(igtk, hh, secbuf, n, &keyid, &got) || keyid != igtk_id || got <= ipn)
        return -1;
    ipn = got;
    return (int)(n - WSEC_MMIE_LEN);
}

/* A data frame to the AP under the app's own pairwise key (TKIP, ADR 0136): the MSDU (LLC/SNAP for
 * et, then p) enciphered in secbuf, sent as TX_RAW so the core passes it as it is. The TSC counts up
 * per frame; a retry is the core's, of the same frame. Returns the body length, 0 on reject. */
static int sw_data(unsigned a, const unsigned char *da, unsigned et, const unsigned char *p, unsigned n)
{
    int wep = prof_sec == WIFI_SEC_WEP;
    unsigned char *m = secbuf + (wep ? WSEC_WEP_HDR : WSEC_TKIP_HDR);
    unsigned len;
    if ((!wep && sw_pair.cipher != WSEC_TKIP) || n > 1500)
        return 0;
    m[0] = 0xaa, m[1] = 0xaa, m[2] = 3, m[3] = m[4] = m[5] = 0;
    m[6] = (unsigned char)(et >> 8), m[7] = (unsigned char)et;
    copy(m + 8, p, n);
    if (wep) /* WEP: the profile's key and index, the next IV */
        len = wsec_wep_protect(wep_key, wep_len, wep_idx, wep_iv++ & 0xffffff, secbuf, 8 + n);
    else
        len = wsec_tkip_protect(sw_pair.key, sw_pair.key + 24, 0, ++sw_pair.tsc, own, da, own, secbuf,
                                8 + n);
    return wstation_raw((volatile uint8_t *)a, TXFBUF, own, cur.bssid, da, data_rates,
                        et == WPA_EAPOL_ETHERTYPE, secbuf, len);
}

/* EAPOL-Key to the AP. Once the AP uses the PTK it goes out Protected, as stock sends it (a later
 * rekey's messages). Before that it goes in the clear, also when the PTK is already in our core:
 * the AP installs its key only on our Message 4, so when that got lost and it resends Message 3,
 * the second Message 4 must be readable without the key. An AP accepts EAPOL in the clear at any
 * time (802.1X control port), so the clear one is never the wrong choice.
 * The core enciphers a Protected frame when it stages it, after the key commands queued before
 * (xport.c schedule): a rekey's Message 4 followed at once by the new PTK went out under the new
 * TK, which the AP installs only on that Message 4, so it resent Message 3 and then dropped us.
 * Its buffer is kept in eapol_buf and the new PTK waits until the core hands it back (as Linux
 * drivers wait for pending 802.1X frames before a key install). Under TKIP the app enciphers
 * here, before the new key exists. */
static int send_eapol(const unsigned char *f, unsigned n)
{
    unsigned a = tx_buf();
    int body;
    if (!a)
        return 0;
    /* under the app's own pairwise key (TKIP) the app enciphers it, once the AP uses the key */
    if (keyed && ap_keyed && sw_pair.cipher && prof_sec != WIFI_SEC_WEP)
        body = sw_data(a, cur.bssid, WPA_EAPOL_ETHERTYPE, f, n);
    else
        body = wstation_eapol((volatile uint8_t *)a, TXFBUF, own, cur.bssid, rates, f, n);
    if (body <= 0)
        return 0;
    if (keyed && ap_keyed && !sw_pair.cipher) {
        volatile unsigned char *b = (volatile unsigned char *)a;
        b[8 + 0x19] |= 0x40, b[0x94 + 0x19] |= 0x40;
        eapol_buf = a;
    }
    tx_push(a, (unsigned)body, PEER_AP, 0x11);
    return 1;
}

static int ap_tx_eth(const unsigned char *f, unsigned n);

/* An Ethernet frame from the SCM's wlan0: only our own source address, only when keyed. */
int radio_tx_eth(const unsigned char *f, unsigned n)
{
    unsigned a, et = f[12] << 8 | f[13];
    int body;
    if (state == WIFI_AP)
        return ap_tx_eth(f, n);
    if (state != WIFI_UP || tx_hold == TX_OFF || !same(f + 6, own, 6) || et == WPA_EAPOL_ETHERTYPE ||
        !(a = tx_buf())) {
        wifi_tx_drop++;
        return -1;
    }
    body = sw_pair.cipher || prof_sec == WIFI_SEC_WEP ? sw_data(a, f, et, f + 14, n - 14) :
           wstation_data((volatile uint8_t *)a, TXFBUF, own, cur.bssid, f, data_rates, et, f + 14,
                         n - 14, prof_sec != WIFI_SEC_OPEN);
    if (body <= 0) {
        wifi_tx_drop++;
        return -1;
    }
    tx_push(a, (unsigned)body, PEER_AP, 0x11);
    return 0;
}
