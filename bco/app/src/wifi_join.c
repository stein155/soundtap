/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The join: choosing the BSS for the profile, the steps from the join body through
 * authentication and association to the 4-way, the key installs, the supplicant's EAPOL, and
 * dropping the link.
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

/* a heard above b: the stronger last beacon (a BSS without a level counts as the weakest), on a
 * tie the one heard in the later scan. */
static int stronger(const struct bss *a, const struct bss *b)
{
    int ra = a->rssi < 0 ? a->rssi : -128, rb = b->rssi < 0 ? b->rssi : -128;
    if (ra != rb)
        return ra > rb;
    return (unsigned short)(scan_gen - a->gen) < (unsigned short)(scan_gen - b->gen);
}

/* A BSS with the profile's SSID on a channel the regulatory domain allows. A passive channel
 * counts: the access point was heard there, and a station may answer the BSS it heard. */
static int named(const struct bss *b)
{
    return b->ssidlen == cur.ssidlen && same(b->ssid, cur.ssid, cur.ssidlen) && chan_ok(b->chan);
}

/* What join_attempt joins b with under a PSK profile, as wpa_supplicant picks it: RSN over WPA,
 * and in either pairwise CCMP over TKIP; the group is the access point's. 0 when neither IE lets
 * this station join (wscan.h rsn_parse, wpa_parse). */
static int choose(const struct bss *b, unsigned *proto, unsigned *pair, unsigned *grp)
{
    if (b->rsnok)
        *proto = WPA_PROTO_RSN, *pair = (b->rpair & BSS_CCMP) ? WPA_CIPHER_CCMP : WPA_CIPHER_TKIP,
        *grp = b->grp;
    else if (b->wpaok)
        *proto = WPA_PROTO_WPA, *pair = (b->wpair & BSS_CCMP) ? WPA_CIPHER_CCMP : WPA_CIPHER_TKIP,
        *grp = b->wgrp;
    else
        return 0;
    return 1;
}

/* A named BSS this station can join with the profile's security: an open network (no Privacy
 * bit, capability bit 4) for an open profile; for a PSK profile one whose RSN or WPA IE it can join
 * (choose). During the TKIP countermeasures no network that would use TKIP, pairwise or group. */
static int match(const struct bss *b)
{
    unsigned proto, pair, grp;
    if (!named(b))
        return 0;
    if (prof_sec == WIFI_SEC_OPEN)
        return !(b->caps & 0x10) && !b->rsn && !b->wpa;
    if (prof_sec == WIFI_SEC_WEP) /* the Privacy bit without an RSN or WPA IE */
        return (b->caps & 0x10) && !b->rsn && !b->wpa;
    if (!choose(b, &proto, &pair, &grp))
        return 0;
    return !(cm_on && now - cm_t < CM_HOLD_MS && (pair == WPA_CIPHER_TKIP || grp == WPA_CIPHER_TKIP));
}

/* The SSID is there, but only with security this station cannot join with the profile (WPA3
 * only, which it does not offer; management frame protection required, no CCMP, or another security than the profile's),
 * so the failure says so instead of "not found". */
static int seen_other(void)
{
    for (unsigned i = 0; i < nbss; i++)
        if (named(&bsstab[i]) && !match(&bsstab[i]))
            return 1;
    return 0;
}

/* The BSS to join, -1 if none: during a roam its target only, with a fixed BSSID that one only,
 * else the hinted BSSID when it was heard, else the strongest match. */
static int pick(void)
{
    int best = -1, hint = -1;
    for (unsigned i = 0; i < nbss; i++) {
        const struct bss *b = &bsstab[i];
        if (!match(b) || (roaming && !same(b->bssid, roam_bssid, 6)) ||
            ((prof_flags & WIFI_BSSID_FIXED) && !same(b->bssid, prof_bssid, 6)))
            continue;
        if ((prof_flags & WIFI_BSSID_HINT) && same(b->bssid, prof_bssid, 6))
            hint = (int)i;
        if (best < 0 || stronger(b, &bsstab[best]))
            best = (int)i;
    }
    return !roaming && hint >= 0 ? hint : best;
}

/* The BSS being joined still lets the profile join it: its entry, which every beacon and probe
 * response heard since keeps current (bss_add), still matches. A WEP or WPA profile never goes on
 * to an access point whose frames dropped the Privacy bit, an open one never to one that set it. */
static int target_ok(void)
{
    for (unsigned i = 0; i < nbss; i++)
        if (same(bsstab[i].bssid, cur.bssid, 6))
            return match(&bsstab[i]);
    return 0;
}

/* A BSS heard in a scan that ended at most JOIN_FRESH_MS ago. */
static int fresh(const struct bss *b)
{
    return b->gen == scan_gen && scanned && now - scan_end < JOIN_FRESH_MS;
}

/* Lowest rate the AP advertises: the one frame rate it is sure to decode. */
static unsigned lowest_rate(const struct bss *b)
{
    const unsigned char *ie = b->ies, *end = ie + b->ielen;
    unsigned lo = 0;
    for (; ie + 2 <= end && ie + 2 + ie[1] <= end; ie += 2 + ie[1])
        if (ie[0] == 1 || ie[0] == 50)
            for (unsigned r = 0; r < ie[1]; r++) {
                unsigned v = ie[2 + r] & 0x7f;
                if (v && (!lo || v < lo))
                    lo = v;
            }
    return lo;
}

static void fail(void)
{
    /* One line per failed join, for support: the step it ended in and whether the AP answered the
     * authentication and association or sent us away. */
    hex("join failed ", jstep << 16 | rxauthok << 8 | rxassocok << 4 | kicked);
#ifdef BCO_DEBUG_TRACE
    /* Join diagnostics, for a join that does not complete: how far it got — core BSS setup,
     * auth/assoc responses, deauth, TX counters and the 4-way state — so the dead step is
     * clear without a sniffer. */
    hex("join jstep ", jstep);
    hex("join corebd ", corebd);
    hex("join authassockick ", rxauthok << 16 | rxassocok << 8 | kicked);
    hex("join nonbcn ", dg_nonbcn);          /* non-beacon frames (auth/assoc/data) delivered during join */
    hex("join nbmark ", dg_nbmark);          /* first: fc<<16 | b[0x94]<<8 | b[0x97]: did a mgmt frame arrive, with what descriptor */
    hex("join rxsub ", dg_rxsub);            /* first passing layout gate: sub<<8 | bssidmatch<<1 | damatch */
    hex("join txok/fail ", wifi_tx_ok << 16 | (wifi_tx_failed & 0xffff));
    hex("join txframes ", wifi_tx_frames);
    hex("join 4way/keyed ", sm.state << 8 | keyed);
    hex("join cmdrec ", dg_cmdrec);
    for (unsigned i = 0; i < dg_nev; i += 4) /* the event-type stream, four per word */
        hex("join evseq ", dg_evseq[i] | dg_evseq[i + 1] << 8 | dg_evseq[i + 2] << 16 |
                           (unsigned)dg_evseq[i + 3] << 24);
#endif
    if (roaming)
        post(WIFI_EV_ROAM_FAILED, 0); /* the old link is gone too: the SCM learns it now */
    roaming = 0;
    state = WIFI_FAILED;
    join_pending = 0;
}

/* The join ends on security: the target no longer matches the profile (target_ok) or its
 * association response disagrees on privacy. An access point that authenticated or associated us
 * hears that we leave. */
static void refuse_security(void)
{
    if (rxauthok)
        send_deauth(3); /* leaving */
    fail_step = WIFI_FAIL_SECURITY, fail_code = 0;
    fail();
}

static void join_attempt(void)
{
    unsigned char bc[28];
    int i = pick();
    unsigned lo;
    if (i < 0 || !(lo = lowest_rate(&bsstab[i])) ||
        !wstation_rate_chain(bsstab[i].ies, bsstab[i].ielen, data_rates)) {
        if (i < 0)
            fail_step = seen_other() ? WIFI_FAIL_SECURITY : WIFI_FAIL_NOT_FOUND, fail_code = 0;
        fail();
        return;
    }
    copy(cur.bssid, bsstab[i].bssid, 6);
    cur.chan = bsstab[i].chan;
    cur.caps = bsstab[i].caps; /* the association request mirrors its short slot and preamble */
    {   /* and carries the RSN or WPA IE with the ciphers chosen */
        unsigned proto = 0, pair = 0, grp = 0;
        choose(&bsstab[i], &proto, &pair, &grp);
        cur.proto = (unsigned char)proto, cur.pair = (unsigned char)pair, cur.grp = (unsigned char)grp;
        /* the AKM wpa_supplicant would take: PSK-SHA256 over PSK; PMF
         * whenever the access point can and the pairwise cipher is CCMP */
        cur.akm = proto == WPA_PROTO_RSN && (bsstab[i].rakm & BSS_PSK256) ? WPA_AKM_PSK_SHA256 : WPA_AKM_PSK;
        cur.mfp = proto == WPA_PROTO_RSN && pair == WPA_CIPHER_CCMP && (bsstab[i].rcaps & WPA_CAP_MFPC);
    }
    cur.rsn = bsstab[i].rsn, cur.wpa = bsstab[i].wpa; /* what STATUS reports it offers */
    cur.rpair = bsstab[i].rpair, cur.rakm = bsstab[i].rakm, cur.rcaps = bsstab[i].rcaps;
    cur.wgrp = bsstab[i].wgrp, cur.wpair = bsstab[i].wpair;
    for (unsigned r = 0; r < 8; r++)
        rates[r] = lo;
    keyed = ap_keyed = 0, keys_due = 0, rxauthok = rxassocok = kicked = 0, eappend = 0, assoc_caps = 0;
    eapol_buf = 0;
    /* WEP shared key asks with algorithm 1 at once; "auto" starts with open system */
    auth_alg = prof_sec == WIFI_SEC_WEP && wep_auth == WIFI_WEP_SHARED ? AUTH_SHARED_KEY : 0;
    challenge_due = 0;
    build_join_bc(bc, cur.bssid, cur.chan);
    corebd = 0;
    wr_cmd_checked(&tx, 0xbc, MGMT_MODULE, 11, bc, sizeof bc);
    DOORBELL();
    jstep = J_SETUP, deadline = now + 1000;
}

static void retry(void)
{
    if (++jtries >= JOIN_TRIES)
        fail();
    else
        join_attempt();
}

/* A handshake that did not complete. A join ends: tried again at once, a wrong password only
 * makes the access point send us away a second time, past wpa_supplicant's 10 s (join_t0), and
 * wpa_supplicant and soundtapd connect again anyway. A roam tries again, as before. */
static void handshake_failed(void)
{
    if (roaming) {
        retry();
        return;
    }
    fail_step = WIFI_FAIL_HANDSHAKE;
    fail();
}

/* How long the handshake may take from now (join_t0). */
static unsigned handshake_ms(void)
{
    int left = (int)(join_t0 + JOIN_REPORT_MS - now);
    return roaming ? HS_MS : left > (int)HS_MIN_MS ? (unsigned)left : HS_MIN_MS;
}

static void snonce(unsigned char out[32])
{
    unsigned char mix[6 + 16];
    const unsigned v[4] = {now, wifi_rx_frames, wifi_tx_frames, WREG[0x580 / 4]};
    copy(mix, own, 6);
    for (unsigned i = 0; i < 16; i++)
        mix[6 + i] = v[i / 4] >> 8 * (i % 4);
    wpa_sha1_prf(seed, 32, "SoundTap SNonce", mix, sizeof mix, out, 32);
}

/* The join completed: the handshake, or for an open network the association. */
static void join_done(void)
{
    state = WIFI_UP;
    fail_step = fail_code = 0;
    last_beacon = now;
    link_up();
}

static void join_step(void)
{
    if (kicked && jstep >= J_AUTH) {
        /* Sent away after our Message 2, before a Message 3 verified: the access point gave up
         * on the handshake, as it does when the password is wrong (hostapd after four Messages 1,
         * about 4 s). fail_code keeps its reason. Sent away before that, a band-steering or
         * refusing access point: the next attempt. */
        if (jstep == J_4WAY && sm.state == WPA_GOT_MSG1)
            handshake_failed();
        else
            retry();
        return;
    }
    switch (jstep) {
    case J_SCAN:
        return; /* waiting for the scan; wifi_poll starts the attempt */
    case J_SETUP: { /* 0xbd, or a second, then JOIN_DONE and the auth request */
        unsigned char jd[6] = {prof_sec != WIFI_SEC_OPEN, 1, 0, 0, 0, 0}; /* privacy, open the AC queues */
        if (!corebd && !due(deadline))
            return;
        if (!target_ok()) { /* a beacon heard on its channel since the scan says otherwise */
            refuse_security();
            return;
        }
        if (!wr_cmd_checked(&tx, CMD_JOIN_DONE, 0x12, 11, jd, sizeof jd))
            return; /* ring full: still J_SETUP, the next poll tries again */
        DOORBELL();
        if (!send_auth()) {
            retry();
            return;
        }
        jstep = J_AUTH, deadline = now + 2000;
        return;
    }
    case J_AUTH:
        /* WEP shared key: answer the challenge, then wait for transaction 4. With "auto" an AP
         * that refuses open system for its algorithm gets shared key, in the same attempt. */
        if (challenge_due) {
            challenge_due = 0;
            if (!send_challenge())
                retry();
            return;
        }
        if (!rxauthok && fail_step == WIFI_FAIL_AUTH && fail_code == STATUS_ALG_UNSUPPORTED &&
            prof_sec == WIFI_SEC_WEP && wep_auth == WIFI_WEP_AUTO && auth_alg != AUTH_SHARED_KEY) {
            auth_alg = AUTH_SHARED_KEY, fail_step = fail_code = 0;
            if (!send_auth())
                retry();
            deadline = now + 2000;
            return;
        }
        if (rxauthok) { /* associate at once: the AP ages the auth state out within ~1 s */
            if (!target_ok()) {
                refuse_security();
                return;
            }
            if (!send_assoc()) {
                retry();
                return;
            }
            jstep = J_ASSOC, deadline = now + 1500;
        } else if (due(deadline)) {
            if (fail_step != WIFI_FAIL_AUTH)
                fail_step = WIFI_FAIL_AUTH_TIMEOUT, fail_code = 0;
            retry();
        }
        return;
    case J_ASSOC:
        /* The answer must agree on privacy: a WEP or WPA profile needs the Privacy bit (WEP
         * has no handshake that proves the access point holds the key, so this is its only proof
         * the network is not open), an open profile needs it clear. Otherwise leave and fail on
         * security; the entry learns the change, so the next attempt fails at once. */
        if (rxassocok && !(assoc_caps & 0x10) != (prof_sec == WIFI_SEC_OPEN)) {
            for (unsigned i = 0; i < nbss; i++)
                if (same(bsstab[i].bssid, cur.bssid, 6))
                    bsstab[i].caps = (unsigned short)assoc_caps;
            refuse_security();
            return;
        }
        if (rxassocok) {
            unsigned char pr[10] = {0};
            unsigned char sn[32];
            copy(pr, cur.bssid, 6);
            pr[6] = PEER_AP;
            /* Ring full: still J_ASSOC, the next poll tries again until the assoc deadline. A lost
             * PEER_ADD left the core without the AP's slot, so the PTK installed nothing. */
            if (!wr_cmd_checked(&tx, CMD_PEER_ADD, 0x12, 0x11, pr, sizeof pr)) {
                if (due(deadline))
                    retry();
                return;
            }
            DOORBELL();
            if (prof_sec == WIFI_SEC_OPEN) { /* no handshake: the link is up */
                join_done();
                return;
            }
            /* WEP: the key is the app's (ADR 0136); the core only learns that frames under its
             * index are, and the link is up. A full ring tries again on the next poll. */
            if (prof_sec == WIFI_SEC_WEP) {
                sw_grp[wep_idx].cipher = 0;
                if (set_key(0, wep_idx, wep_key, wep_len == 5 ? WSEC_WEP40 : WSEC_WEP104, 0)) {
                    jstep = J_KEYS;
                    return;
                }
                copy(sw_grp[wep_idx].key, wep_key, wep_len);
                sw_grp[wep_idx].cipher = wep_len == 5 ? WSEC_WEP40 : WSEC_WEP104;
                keyed = ap_keyed = 1;
                join_done();
                return;
            }
            snonce(sn);
            wpa_sm_init(&sm, pmk, cur.bssid, own, sn);
            /* Message 2 repeats the IE of the request */
            wpa_sm_config(&sm, cur.proto, cur.pair, cur.grp, cur.akm, rsn_caps());
            jstep = J_4WAY, deadline = now + handshake_ms();
        } else if (due(deadline)) {
            if (fail_step != WIFI_FAIL_ASSOC)
                fail_step = WIFI_FAIL_ASSOC_TIMEOUT, fail_code = 0;
            retry();
        }
        return;
    case J_KEYS: /* a WEP key the full command ring did not take */
        if (!set_key(0, wep_idx, wep_key, wep_len == 5 ? WSEC_WEP40 : WSEC_WEP104, 0)) {
            copy(sw_grp[wep_idx].key, wep_key, wep_len);
            sw_grp[wep_idx].cipher = wep_len == 5 ? WSEC_WEP40 : WSEC_WEP104;
            keyed = ap_keyed = 1;
            join_done();
        } else if (due(deadline)) {
            retry();
        }
        return;
    case J_4WAY:
        if (sm.state == WPA_DONE && keyed && !keys_due) {
            join_done();
        } else if (due(deadline)) {
            /* No Message 1, or keys the command ring never took after a verified Message 3:
             * the access point or the core did not answer, a timeout and not a wrong password,
             * as when it sends us away before Message 1 (above). A join ends on it: there is no
             * time left for another attempt inside wpa_supplicant's 10 s (join_t0). */
            if (sm.state != WPA_GOT_MSG1 && !roaming) {
                fail_step = WIFI_FAIL_ASSOC_TIMEOUT, fail_code = 0;
                fail();
                return;
            }
            /* our Message 2 went unanswered, no Message 3 verified: almost always a wrong
             * password */
            if (fail_step != WIFI_FAIL_KICKED || !roaming)
                fail_step = WIFI_FAIL_HANDSHAKE, fail_code = 0;
            handshake_failed();
        }
        return;
    }
}

/* Hand the keys the supplicant produced to the core, PTK before GTK. A full command ring
 * leaves a key due, tried again on the next poll instead of being lost. */
static void install_keys(void)
{
    /* the IGTK stays in the app: BIP runs in software (ADR 0136) */
    if ((keys_due & WPA_RX_INSTALL_IGTK) && sm.igtk_set) {
        copy(igtk, sm.igtk, 16);
        igtk_id = (unsigned)sm.igtk_idx, ipn = 0;
        for (unsigned i = 0; i < 6; i++)
            ipn |= (unsigned long long)sm.ipn[i] << (8 * i);
        keys_due &= ~WPA_RX_INSTALL_IGTK;
    }
    /* A CCMP PTK's TK goes to the engine; a TKIP one (TK and both MIC keys) stays here. Not
     * while a Message 4 under the old key is still in the core (send_eapol). */
    if ((keys_due & WPA_RX_INSTALL_PTK) && !eapol_buf &&
        !set_key(1, 0, sm.ptk + 32, sm.pairwise == WPA_CIPHER_TKIP ? WSEC_TKIP : WSEC_CCMP, 0)) {
        keys_due &= ~WPA_RX_INSTALL_PTK, keyed = 1;
        /* PMF: the same TK protects the robust management frames, in software */
        pmf = sm.mfp && sm.pairwise == WPA_CIPHER_CCMP;
        if (pmf)
            copy(mgmt_tk, sm.ptk + 32, 16), mgmt_pn = MGMT_PN0, mgmt_rxpn = 0;
        qos_keyed = sm.pairwise == WPA_CIPHER_CCMP;
        copy(qos_tk, sm.ptk + 32, 16);
        for (unsigned i = 0; i < 16; i++)
            qos_rxpn[i] = 0;
        sw_pair.cipher = 0;
        if (sm.pairwise == WPA_CIPHER_TKIP) {
            copy(sw_pair.key, sm.ptk + 32, 32);
            sw_pair.tsc = sw_pair.rxtsc = 0;
            sw_pair.cipher = WSEC_TKIP;
        }
    }
    /* A CCMP group key goes to the engine. A TKIP one (32 bytes: a WPA/WPA2 mixed router keeps
     * TKIP for its broadcasts) stays here and the core only learns that its frames are the app's
     * (ADR 0136), so mDNS, ARP and DHCP broadcasts come through. A key of any other length is
     * not installed. Either starts its receive counter at the Key RSC; the supplicant asks for
     * no install of a GTK it handed out before (wpa.h). */
    if ((keys_due & WPA_RX_INSTALL_GTK) && !(keys_due & WPA_RX_INSTALL_PTK)) {
        unsigned idx = (unsigned)sm.gtk_idx & 3;
        int ccmp = sm.group == 4 && sm.gtk_len == 16, tkip = sm.group == 2 && sm.gtk_len == 32;
        if (!ccmp && !tkip) {
            keys_due &= ~WPA_RX_INSTALL_GTK;
        } else if (!set_key(0, idx, sm.gtk, ccmp ? WSEC_CCMP : WSEC_TKIP, sm.gtk_rsc)) {
            keys_due &= ~WPA_RX_INSTALL_GTK;
            sw_grp[idx].cipher = 0;
            if (tkip) {
                copy(sw_grp[idx].key, sm.gtk, 32);
                sw_grp[idx].rxtsc = 0; /* from the Key RSC: frames up to it are replays */
                for (unsigned i = 0; i < 6; i++)
                    sw_grp[idx].rxtsc |= (unsigned long long)sm.gtk_rsc[i] << (8 * i);
                sw_grp[idx].cipher = WSEC_TKIP;
            }
        }
    }
}

/* Feed a received EAPOL-Key frame to the supplicant: replies first, then key installs. */
static void eapol(void)
{
    unsigned char out[WPA_EAPOL_MAX];
    size_t ol = 0;
    int r;
    install_keys();
    /* a Message 1 that beats the assoc wait stays pending until the supplicant is set up */
    if (!eappend || !(state == WIFI_UP || (state == WIFI_JOINING && jstep == J_4WAY)))
        return;
    r = wpa_sm_rx(&sm, eapframe, eappend, out, &ol);
    eappend = 0;
    if (r & WPA_RX_FAIL)
        return;
    if (r & WPA_RX_SEND)
        send_eapol(out, (unsigned)ol);
    keys_due |= (unsigned)r & (WPA_RX_INSTALL_PTK | WPA_RX_INSTALL_GTK | WPA_RX_INSTALL_IGTK);
    install_keys();
}

/* Drop the association locally: no frame goes on air, the core forgets the peer and its keys. */
static void drop_link(void)
{
    if (have_cur && (state == WIFI_UP || state == WIFI_JOINING)) {
        unsigned char pd[8] = {0};
        copy(pd, cur.bssid, 6);
        pd[6] = PEER_AP;
        if (keyed && prof_sec == WIFI_SEC_WEP) {
            set_key(0, wep_idx, 0, 0, 0);
        } else if (keyed) {
            set_key(1, 0, 0, 0, 0);
            if (sm.gtk_idx >= 0)
                set_key(0, (unsigned)(sm.gtk_idx & 3), 0, 0, 0);
        }
        wr_cmd_checked(&tx, CMD_PEER_DEL, 0x12, 0x11, pd, sizeof pd);
        DOORBELL();
    }
    keyed = ap_keyed = 0, keys_due = 0, eapol_buf = 0;
    for (unsigned i = 0; i < sizeof sm; i++)
        ((volatile unsigned char *)&sm)[i] = 0;
    for (unsigned i = 0; i < sizeof sw_pair; i++)
        ((volatile unsigned char *)&sw_pair)[i] = 0;
    for (unsigned i = 0; i < sizeof sw_grp; i++)
        ((volatile unsigned char *)sw_grp)[i] = 0;
    pmf = saq_on = qos_keyed = 0;
    for (unsigned i = 0; i < 16; i++)
        ((volatile unsigned char *)mgmt_tk)[i] = ((volatile unsigned char *)igtk)[i] =
            ((volatile unsigned char *)qos_tk)[i] = 0;
}
