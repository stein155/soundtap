/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The setup access point (ADR 0031): open only, BSSID = own MAC. Its clients, the frames held
 * for clients that doze, beacons on the TBTT, probe responses, authentication, association and
 * data both ways (rx_ap, ap_tx_eth).
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

/* Frames held for clients that doze (802.11 power save): a client that sets the power-management
 * bit listens only for beacons, so unicast frames for it wait here and its bit in the beacons' TIM
 * says so; it comes back for them with a PS-Poll (one frame each) or by clearing the bit (all of
 * them). While any client dozes, group frames wait for the next beacon, which is a DTIM beacon
 * with its group bit set, and follow it. Without this a phone that dozed after its DHCP request
 * never heard the answer. AP_HOLD frames per queue: a full queue loses its oldest frame. */
#define AP_HOLD 4u
struct hold {
    unsigned char head, n;
};
static struct held {
    unsigned short n;
    unsigned char f[14 + 1500];
} ap_held[WIFI_AP_CLIENTS + 1][AP_HOLD] /* the last row is the group frames' */
#ifdef NETCARD_HW
    /* 42 KB: in SDRAM past the image (app.ld .noinit), not in the image as zeros; only the
     * counts say what is in it */
    __attribute__((section(".noinit")))
#endif
    ;

static struct client {
    unsigned char mac[6], state, rates[8]; /* state 1 authenticated, 2 associated */
    unsigned char dozing, rate; /* rate code of its last frame (500 kb/s units) */
    signed char rssi;           /* and its level */
    struct hold h;
    unsigned seen, rx_data, rx_null, tx_ok, tx_failed;
    unsigned retries, repeats, seq; /* frames with Retry, repeated sequence numbers, the last one */
    /* its null-data: when the last came, the ms between the last two, how many had the
     * power-management bit set and clear, and the gaps of 700-730 ms (wifi.h) */
    unsigned null_t, null_gap, null_pm1, null_pm0, null_g7;
    unsigned char null_seen;
} cl[WIFI_AP_CLIENTS];
static struct hold ap_gh;              /* group frames held */
static unsigned char ap_body[WIFI_AP_BODY_MAX];
static unsigned ap_len, ap_ready, ap_deadline, ap_probes, ap_rx;
static unsigned ap_bint, ap_beacons;   /* beacon interval (TU), beacons sent */
static unsigned ap_t0;                 /* ms when the BSS came up: its TSF 0 */
static unsigned long long ap_tbtt;     /* TSF (us) of the next beacon, a multiple of the interval */
static unsigned ap_tim;                /* the TIM's offset in ap_body, 0 if it has none */
static unsigned ap_first, ap_hdrop;    /* ms from AP_START to the first beacon; held frames lost */
static const unsigned char ap_mrates[8] = {2, 2, 2, 2, 2, 2, 2, 2}; /* 1 Mb/s: every client hears it */

/* The core's ap_mode counters in its flight recorder, which HOST_FLAG2 (core 0x1fddc) locates:
 * bco/wild/fw/src/hw.h RC_APIN, RC_APNOFILT, RC_APKEEP (the core asserts these indices). */
#define CORE_RC_APIN 29u
#define CORE_RC_N 8u
/* RC_APTYPE: WIFI_AP_KINDS frames to us by kind, as many missed by the filter, RC_APBLOST */
#define CORE_RC_APTYPE 39u

/* An associated client heard within WIFI_AP_GONE_MS. One silent longer left without a word: it
 * is not listed (soundtapd's hold then sees the setup AP idle) and holds no group frame back. */
static int ap_fresh(const struct client *c)
{
    return c->state == 2 && now - c->seen < WIFI_AP_GONE_MS;
}

static void ap_tx_report(unsigned rec4, unsigned bad)
{
    unsigned slot = rec4 & 0xffff;
    if (state != WIFI_AP || rec4 >> 16 != 0x11 || slot >= WIFI_AP_CLIENTS || !cl[slot].state)
        return;
    if (bad)
        cl[slot].tx_failed++;
    else
        cl[slot].tx_ok++;
}

/* A client's core peer slot is its index: unicast to a client goes through its slot, as the
 * station's frames go through PEER_AP; a PEER_NONE frame goes to the BSS, which is us. */
static void ap_peer(const struct client *c, unsigned cmd)
{
    unsigned char pr[10] = {0};
    copy(pr, c->mac, 6);
    pr[6] = (unsigned char)(c - cl);
    wr_cmd_checked(&tx, cmd, 0x12, 0x11, pr, sizeof pr);
    DOORBELL();
}

static void ap_drop(struct client *c)
{
    if (c->state)
        ap_peer(c, CMD_PEER_DEL);
    c->state = c->dozing = 0;
    c->h.n = 0;
    c->rx_data = c->rx_null = c->tx_ok = c->tx_failed = 0;
    c->retries = c->repeats = c->seq = 0;
    c->null_t = c->null_gap = c->null_pm1 = c->null_pm0 = c->null_g7 = 0;
    c->null_seen = 0;
}

/* to a client (its peer slot) or, with c = 0, to every client */
static int ap_send(const struct client *c, unsigned fc, const unsigned char *a1, const unsigned char *a3,
                   const unsigned char *r, unsigned et, const unsigned char *body, unsigned blen)
{
    unsigned a = tx_buf();
    int n;
    if (!a || (n = wframe((volatile uint8_t *)a, TXFBUF, fc, a1, own, a3, r, et, body, blen)) <= 0) {
        wifi_tx_drop++;
        return 0;
    }
    if (c)
        tx_push(a, (unsigned)n, (unsigned)(c - cl), 0x11);
    else
        tx_push(a, (unsigned)n, PEER_NONE, 0xffff);
    return 1;
}

/* An IE of the beacon body (after timestamp, interval, capability), 0 if absent. */
static const unsigned char *ap_ie(unsigned id)
{
    for (unsigned o = 12; o + 2 <= ap_len && o + 2 + ap_body[o + 1] <= ap_len; o += 2 + ap_body[o + 1])
        if (ap_body[o] == id)
            return ap_body + o;
    return 0;
}

#define AP_IDLE_MS 300000u /* an associated client silent this long may lose its slot (hostapd's
                            * ap_max_inactivity) */

/* The client with this address; with add, a slot for a new one (an authentication), 0 if none. */
static struct client *ap_client(const volatile unsigned char *mac, int add)
{
    struct client *old = 0;
    for (unsigned i = 0; i < WIFI_AP_CLIENTS; i++)
        if (cl[i].state && same(mac, cl[i].mac, 6))
            return &cl[i];
    if (!add)
        return 0;
    for (unsigned i = 0; i < WIFI_AP_CLIENTS && !old; i++)
        if (!cl[i].state)
            old = &cl[i];
    /* Full: the longest silent client that is only authenticated goes, or an associated one that
     * has been silent past AP_IDLE_MS (it left without a deauthentication). An associated client
     * that is still there keeps its slot: else an authentication from any made-up address would
     * throw the owner's phone off the setup network. None to spare: 0, the caller refuses. */
    if (!old) {
        for (unsigned i = 0, age = 0; i < WIFI_AP_CLIENTS; i++)
            if ((cl[i].state == 1 || now - cl[i].seen >= AP_IDLE_MS) && (!old || now - cl[i].seen >= age))
                age = now - cl[i].seen, old = &cl[i];
        if (!old)
            return 0;
    }
    ap_drop(old);
    old->seen = now;
    return old;
}

/* The timestamp field of the AP's beacons and probe responses: its TSF, in microseconds since
 * the BSS came up. The core keeps no TSF for us. */
static void ap_stamp(unsigned char *b, unsigned long long us)
{
    for (unsigned i = 0; i < 8; i++)
        b[i] = (unsigned char)(us >> 8 * i);
}

/* The TSF now, to the millisecond, and the ms at which the TSF reaches us. */
static unsigned long long ap_tsf(void)
{
    return (unsigned long long)(now - ap_t0) * 1000u;
}

static unsigned ap_ms(unsigned long long us)
{
    return ap_t0 + (unsigned)((us + 999u) / 1000u);
}

/* A frame from the SCM held in row q (a client's index, or WIFI_AP_CLIENTS for group frames). */
static void ap_hold(unsigned q, struct hold *h, const unsigned char *f, unsigned n)
{
    if (h->n == AP_HOLD) {
        h->head = (unsigned char)((h->head + 1) % AP_HOLD), h->n--;
        ap_hdrop++;
    }
    struct held *s = &ap_held[q][(h->head + h->n) % AP_HOLD];
    s->n = (unsigned short)n;
    copy(s->f, f, n);
    h->n++;
}

/* Up to max held frames of row q out, fromDS to c (0: to everybody), More Data on each but the
 * row's last. What finds no transmit buffer stays for the next poll. */
static void ap_release(unsigned q, struct hold *h, const struct client *c, unsigned max)
{
    while (h->n && max-- && tx_buf()) {
        const struct held *s = &ap_held[q][h->head];
        unsigned fc = 0x0208 | (h->n > 1 ? 0x2000 : 0);
        if (!ap_send(c, fc, s->f, s->f + 6, c ? c->rates : ap_mrates, s->f[12] << 8 | s->f[13],
                     s->f + 14, s->n - 14u))
            return;
        h->head = (unsigned char)((h->head + 1) % AP_HOLD), h->n--;
    }
}

static int ap_anyone_dozing(void)
{
    for (unsigned i = 0; i < WIFI_AP_CLIENTS; i++)
        if (ap_fresh(&cl[i]) && cl[i].dozing)
            return 1;
    return 0;
}

/* A client that authenticates or associates again (it left without a word and came back) starts
 * awake, and the frames held for its earlier association are dropped (counted as lost), as hostapd
 * and mac80211 flush them: a kept dozing flag held every frame for a phone that no longer dozed,
 * and that now waits for its association response and DHCP answer. */
static void ap_restart(struct client *c)
{
    ap_hdrop += c->h.n;
    c->h.n = c->h.head = 0;
    c->dozing = 0;
}

/* A client's power-management bit, from a data or null-data frame of it: waking up (bit clear)
 * releases what was held for it. */
static void ap_pm(struct client *c, unsigned fc)
{
    unsigned dozing = fc >> 12 & 1;
    c->dozing = (unsigned char)dozing;
    if (!dozing)
        ap_release((unsigned)(c - cl), &c->h, c, AP_HOLD);
}

/* diag: a client's null-data frame (fc its frame control). A phone that associates but sends only
 * null-data, every 7 beacon intervals (~717 ms), is listening for beacons it does not hear: the
 * gap between its nulls, and whether they say it dozes, show that. A retransmission (Retry bit)
 * is the same null again and starts no new gap. */
#define AP_NULL_GAP_LO 700u
#define AP_NULL_GAP_HI 730u
static void ap_null(struct client *c, unsigned fc)
{
    if (fc & 0x1000)
        c->null_pm1++;
    else
        c->null_pm0++;
    if (fc & 0x0800)
        return;
    if (c->null_seen) {
        c->null_gap = now - c->null_t;
        if (c->null_gap >= AP_NULL_GAP_LO && c->null_gap <= AP_NULL_GAP_HI)
            c->null_g7++;
    }
    c->null_t = now, c->null_seen = 1;
}

/* One beacon: hostapd's body behind a broadcast header, at 1 Mb/s so every client hears it. The
 * core has no TBTT timer of its own (bco/wild/fw scan.c join), so ap_step sends one every beacon
 * interval from the main loop. Every beacon is a DTIM beacon (count 0, period 1): its TIM has the
 * group bit when group frames are held, which then follow it, and the bit of each client (AID =
 * slot + 1, one octet from offset 0) that has frames held. */
static void ap_beacon(void)
{
    static unsigned char b[WIFI_AP_BODY_MAX];
    copy(b, ap_body, ap_len);
    ap_stamp(b, ap_tbtt);
    if (ap_tim) {
        unsigned pvb = 0;
        for (unsigned i = 0; i < WIFI_AP_CLIENTS; i++)
            if (cl[i].state == 2 && cl[i].h.n)
                pvb |= 2u << i;
        b[ap_tim + 2] = 0, b[ap_tim + 3] = 1, b[ap_tim + 4] = ap_gh.n ? 1 : 0;
        b[ap_tim + 5] = (unsigned char)pvb;
    }
    if (ap_send(0, 0x80, ap_bcast, own, ap_mrates, 0, b, ap_len)) {
        if (!ap_beacons++)
            ap_first = now - (ap_deadline - 1000);
        ap_release(WIFI_AP_CLIENTS, &ap_gh, 0, AP_HOLD);
    }
}

/* Rate v (500 kb/s units) in the supported-rate IEs (1, 50) of an IE list. */
static int ap_has_rate(const unsigned char *ies, unsigned len, unsigned v)
{
    for (unsigned o = 0; o + 2 <= len && o + 2 + ies[o + 1] <= len; o += 2 + ies[o + 1])
        if (ies[o] == 1 || ies[o] == 50)
            for (unsigned k = 0; k < ies[o + 1]; k++)
                if ((ies[o + 2 + k] & 0x7f) == v)
                    return 1;
    return 0;
}

/* An associating client's data rates, as wstation_rate_chain lists them (fastest first, up to
 * eight, the last repeated), but only those the AP offers too (IEs 1 and 50 of hostapd's body).
 * The core sends unicast data at the chain's first rate at most (xport.c data_cls): with the
 * client's own chain a phone got 54 Mb/s data from an AP that offers it 24 Mb/s at most
 * (app/internal/wifi/ap.go st20Rates). A client that shares no rate with the AP gets the AP's
 * chain; 0 when the request lists no rate at all. */
static int ap_client_rates(const unsigned char *ies, unsigned il, unsigned char out[8])
{
    unsigned n = 0, prev = 0x80;
    if (!wstation_rate_chain(ies, il, out))
        return 0;
    while (n < 8) { /* next rate below prev that both have */
        unsigned best = 0;
        for (unsigned v = prev - 1; v && !best; v--)
            if (ap_has_rate(ies, il, v) && ap_has_rate(ap_body + 12, ap_len - 12, v))
                best = v;
        if (!best)
            break;
        out[n++] = (unsigned char)(prev = best);
    }
    if (!n)
        return wstation_rate_chain(ap_body + 12, ap_len - 12, out);
    for (unsigned i = n; i < 8; i++)
        out[i] = out[n - 1];
    return 1;
}

/* The probe request's SSID IE is a wildcard (length 0) or our SSID. */
static int ap_probe_for_us(const volatile unsigned char *ies, unsigned n)
{
    const unsigned char *our = ap_ie(0);
    for (unsigned o = 0; o + 2 <= n && o + 2 + ies[o + 1] <= n; o += 2 + ies[o + 1])
        if (ies[o] == 0)
            return !ies[o + 1] || (our && our[1] == ies[o + 1] && same(ies + o + 2, our + 2, our[1]));
    return 0;
}

/* A probe response to sa: the beacon body without its TIM (IEEE 802.11-2020 9.3.3.10). */
static void ap_probe_rsp(const volatile unsigned char *sa, const volatile unsigned char *ies,
                         unsigned n)
{
    static unsigned char r[WIFI_AP_BODY_MAX];
    unsigned char to[6];
    unsigned o = 12, k = 12;
    if (!ap_probe_for_us(ies, n) || (sa[0] & 1))
        return;
    copy(to, sa, 6);
    copy(r, ap_body, 12);
    while (o + 2 <= ap_len && o + 2 + ap_body[o + 1] <= ap_len) {
        unsigned l = 2 + ap_body[o + 1];
        if (ap_body[o] != 5) /* TIM: beacons only */
            copy(r + k, ap_body + o, l), k += l;
        o += l;
    }
    ap_stamp(r, ap_tsf());
    ap_send(0, 0x50, to, own, ap_mrates, 0, r, k);
}

/* A non-beacon frame while the access point runs. Header at +0xac, body at +0xcc. */
static void rx_ap(const volatile unsigned char *b, unsigned len)
{
    const volatile unsigned char *h = b + 0xac, *body = b + 0xcc;
    unsigned fc, sub, n;
    struct client *c;
    if (!ap_ready || len < 0xcc || b[0x94] != 0x18 || b[0x97] != 0xc4 || (h[10] & 1))
        return;
    fc = le16(h), sub = fc & 0xfc, n = len - 0xcc;
    ap_rx++;
    if (sub == 0xa4) { /* PS-Poll (the core pads it to a header): one held frame to its sender */
        if (same(h + 4, own, 6) && (c = ap_client(h + 10, 0)) && c->state == 2) {
            c->seen = now, c->dozing = 1, c->rssi = (signed char)b[0x94 + 4], c->rate = b[0x94 + 6];
            ap_release((unsigned)(c - cl), &c->h, c, 1);
        }
        return;
    }
    if ((fc & 0x0c) == 0) {
        if (sub == 0x40) { /* probe request: answer a wildcard one or one for our SSID */
            ap_probes++;
            ap_probe_rsp(h + 10, body, n);
            return;
        }
        if (!same(h + 4, own, 6) || !same(h + 16, own, 6))
            return;
        unsigned auth = sub == 0xb0 && n >= 6 && le16(body) == 0 && le16(body + 2) == 1; /* open system, seq 1 */
        c = ap_client(h + 10, auth);
        if (!c && auth) { /* every slot holds an associated client: status 17, too many stations */
            static const unsigned char full[6] = {0, 0, 2, 0, 17, 0};
            unsigned char to[6];
            copy(to, h + 10, 6);
            ap_send(0, 0xb0, to, own, ap_mrates, 0, full, sizeof full);
            return;
        }
        if (!c)
            return;
        c->seen = now;
        if (auth) {
            static const unsigned char ok[6] = {0, 0, 2, 0, 0, 0}; /* open system, seq 2, success */
            if (!c->state) {
                copy(c->mac, (const unsigned char *)h + 10, 6);
                ap_peer(c, CMD_PEER_ADD);
                c->state = 1;
            }
            ap_restart(c);
            ap_send(c, 0xb0, c->mac, own, ap_mrates, 0, ok, sizeof ok);
        } else if ((sub == 0x00 || sub == 0x20) && c->state) {
            unsigned skip = sub ? 10 : 4, o = 6;
            unsigned char rsp[6 + 2 + 8 + 2 + 255];
            const unsigned char *r1 = ap_ie(1), *r50 = ap_ie(50);
            unsigned char ies[256];
            unsigned il = n > skip ? n - skip : 0;
            if (il > sizeof ies)
                il = sizeof ies;
            copy(ies, body + skip, il);
            if (!ap_client_rates(ies, il, c->rates))
                return;
            ap_restart(c);
            c->state = 2;
            rsp[0] = ap_body[10], rsp[1] = ap_body[11]; /* capability */
            rsp[2] = rsp[3] = 0;                         /* success */
            rsp[4] = (unsigned char)(1 + (c - cl)), rsp[5] = 0xc0;
            if (r1 && r1[1] <= 8)
                copy(rsp + o, r1, 2 + r1[1]), o += 2 + r1[1];
            if (r50 && r50[1] <= 255 - 10)
                copy(rsp + o, r50, 2 + r50[1]), o += 2 + r50[1];
            ap_send(c, sub + 0x10, c->mac, own, ap_mrates, 0, rsp, o);
        } else if (sub == 0xa0 || sub == 0xc0) {
            ap_drop(c);
        }
        return;
    }
    /* data to the distribution system (toDS) from an associated client; null frames only refresh */
    if ((fc & 0x0c) != 8 || (fc & 0x0300) != 0x0100 || !same(h + 4, own, 6) ||
        !(c = ap_client(h + 10, 0)) || c->state != 2)
        return;
    c->seen = now, c->rssi = (signed char)b[0x94 + 4], c->rate = b[0x94 + 6];
    unsigned seq = le16(h + 22);
    if (fc & 0x0800)
        c->retries++;
    if (seq >> 4 == c->seq >> 4 && (c->rx_data || c->rx_null))
        c->repeats++;
    c->seq = seq;
    if (sub & 0x40) {
        ap_null(c, fc);
        c->rx_null++;
    } else {
        c->rx_data++;
        rx_data(h + 16, h + 10, body, n);
    }
    ap_pm(c, fc);
}

/* An Ethernet frame from the SCM's wlan1: fromDS to an associated client or to every client;
 * held while that client dozes (group frames: while any client dozes), and behind frames still
 * held for it, so their order holds. */
static int ap_tx_eth(const unsigned char *f, unsigned n)
{
    struct client *c = 0;
    if (!ap_ready || !same(f + 6, own, 6) || (!(f[0] & 1) && (!(c = ap_client(f, 0)) || c->state != 2))) {
        wifi_tx_drop++;
        return -1;
    }
    if (c ? c->dozing || c->h.n : ap_gh.n || ap_anyone_dozing()) {
        ap_hold(c ? (unsigned)(c - cl) : WIFI_AP_CLIENTS, c ? &c->h : &ap_gh, f, n);
        return 0;
    }
    if (!ap_send(c, 0x0208, f, f + 6, c ? c->rates : ap_mrates, f[12] << 8 | f[13], f + 14, n - 14)) {
        wifi_tx_drop++;
        return -1;
    }
    return 0;
}
