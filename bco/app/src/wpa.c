/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* WPA2-PSK (CCMP) 4-way supplicant -- see wpa.h. Pure, freestanding, no libc.
 *
 * One translation unit in parts, as wifi.c: the helpers below, then wpa_hash.c and wpa_cipher.c, then
 * the PTK and the 4-way state machine. Kept as one unit, the static functions stay static and every
 * definition keeps its old order, so -Os builds the image exactly as it did for the single file. Only
 * wpa.c is compiled, never a part alone; the host tests include it. */
#include "wpa.h"

/* ---- local libc-free helpers (freestanding: no implicit memcpy/memset) ---- */
static void cp(void *d, const void *s, size_t n)
{
    unsigned char *p = d;
    const unsigned char *q = s;
    while (n--)
        *p++ = *q++;
}
static void zero(void *d, size_t n)
{
    unsigned char *p = d;
    while (n--)
        *p++ = 0;
}
static int eq(const void *a, const void *b, size_t n)
{
    const unsigned char *p = a, *q = b;
    while (n--)
        if (*p++ != *q++)
            return 0;
    return 1;
}

#include "wpa_hash.c"
#include "wpa_cipher.c"

/* ============================ PTK ============================ */
static void ptk_data(const uint8_t aa[6], const uint8_t spa[6], const uint8_t anonce[32],
                     const uint8_t snonce[32], uint8_t data[76]);

void wpa_pmk_to_ptk(const uint8_t pmk[32], const uint8_t aa[6], const uint8_t spa[6],
                    const uint8_t anonce[32], const uint8_t snonce[32], uint8_t *ptk, unsigned ptk_len)
{
    uint8_t data[76];
    ptk_data(aa, spa, anonce, snonce, data);
    wpa_sha1_prf(pmk, 32, "Pairwise key expansion", data, 76, ptk, ptk_len);
}

/* Under the SHA-256 AKMs (PSK-SHA256) the PTK comes from the KDF over the same data. */
void wpa_pmk_to_ptk_sha256(const uint8_t pmk[32], const uint8_t aa[6], const uint8_t spa[6],
                           const uint8_t anonce[32], const uint8_t snonce[32], uint8_t *ptk, unsigned ptk_len)
{
    uint8_t data[76];
    ptk_data(aa, spa, anonce, snonce, data);
    wpa_kdf_sha256(pmk, 32, "Pairwise key expansion", data, 76, ptk, ptk_len);
}

static void ptk_data(const uint8_t aa[6], const uint8_t spa[6], const uint8_t anonce[32],
                     const uint8_t snonce[32], uint8_t data[76])
{
    /* min||max MAC (12) + min||max nonce (64), by byte compare */
    {
        int maccmp = 0, noncecmp = 0;
        unsigned i;
        for (i = 0; i < 6; i++) {
            if (aa[i] != spa[i]) {
                maccmp = aa[i] < spa[i] ? -1 : 1;
                break;
            }
        }
        for (i = 0; i < 32; i++) {
            if (anonce[i] != snonce[i]) {
                noncecmp = anonce[i] < snonce[i] ? -1 : 1;
                break;
            }
        }
        cp(data + 0, maccmp <= 0 ? aa : spa, 6);
        cp(data + 6, maccmp <= 0 ? spa : aa, 6);
        cp(data + 12, noncecmp <= 0 ? anonce : snonce, 32);
        cp(data + 44, noncecmp <= 0 ? snonce : anonce, 32);
    }
}

/* ============================ 4-way state machine ============================ */
/* EAPOL-Key offsets from the 802.1X header byte. */
#define O_KEYINFO 5
#define O_KEYLEN 7
#define O_REPLAY 9
#define O_NONCE 17
#define O_IV 49
#define O_RSC 65
#define O_MIC 81
#define O_KDLEN 97
#define O_KD 99
#define KI_VER 0x0007
#define KI_PAIRWISE 0x0008
#define KI_KEYIDX 0x0030 /* WPA (descriptor 254) group messages: the GTK's key id */
#define KI_INSTALL 0x0040
#define KI_ACK 0x0080
#define KI_MIC 0x0100
#define KI_SECURE 0x0200
#define KI_ERROR 0x0400
#define KI_REQUEST 0x0800
#define KI_ENCRYPTED 0x1000
#define DESC_RSN 2
#define DESC_WPA 254

static uint16_t be16(const uint8_t *p) { return (uint16_t)(p[0] << 8 | p[1]); }
static void wbe16(uint8_t *p, uint16_t v) { p[0] = (uint8_t)(v >> 8), p[1] = (uint8_t)v; }

/* The security IE this station sends (wpa_own_ie): the RSN IE (IEEE 802.11-2020 9.4.2.24) or WPA's
 * vendor IE (00-50-F2 type 1), one pairwise suite, one AKM, and for RSN the capabilities. */
unsigned wpa_own_ie(uint8_t *out, unsigned proto, unsigned group, unsigned pairwise, unsigned akm,
                    unsigned caps)
{
    unsigned o = 0;
    static const uint8_t rsn_oui[3] = {0x00, 0x0f, 0xac}, wpa_oui[3] = {0x00, 0x50, 0xf2};
    const uint8_t *oui = proto == WPA_PROTO_WPA ? wpa_oui : rsn_oui;
    if (proto == WPA_PROTO_WPA) {
        out[o++] = 0xdd, out[o++] = 22;
        cp(out + o, wpa_oui, 3), o += 3, out[o++] = 1;
    } else {
        out[o++] = 0x30, out[o++] = 20;
    }
    out[o++] = 1, out[o++] = 0; /* version 1 */
    cp(out + o, oui, 3), o += 3, out[o++] = (uint8_t)group;
    out[o++] = 1, out[o++] = 0;
    cp(out + o, oui, 3), o += 3, out[o++] = (uint8_t)pairwise;
    out[o++] = 1, out[o++] = 0;
    cp(out + o, oui, 3), o += 3, out[o++] = (uint8_t)akm;
    if (proto != WPA_PROTO_WPA)
        out[o++] = (uint8_t)caps, out[o++] = (uint8_t)(caps >> 8);
    return o;
}

/* The RSN IE of a WPA2-PSK station with pairwise CCMP and the given group (kept for the tests and
 * the access point's needs); wpa_own_ie is the general form. */
void wpa_rsn_ie(uint8_t out[WPA_RSN_IE_LEN], unsigned group)
{
    wpa_own_ie(out, WPA_PROTO_RSN, group == 2 ? 2 : 4, WPA_CIPHER_CCMP, WPA_AKM_PSK, 0);
}

void wpa_sm_init(struct wpa_sm *sm, const uint8_t pmk[32], const uint8_t aa[6], const uint8_t spa[6],
                 const uint8_t snonce[32])
{
    zero(sm, sizeof *sm);
    cp(sm->pmk, pmk, 32);
    cp(sm->aa, aa, 6);
    cp(sm->spa, spa, 6);
    cp(sm->snonce, snonce, 32);
    sm->state = WPA_IDLE;
    sm->gtk_idx = -1;
    sm->igtk_idx = -1;
    wpa_sm_config(sm, WPA_PROTO_RSN, WPA_CIPHER_CCMP, WPA_CIPHER_CCMP, WPA_AKM_PSK, 0);
}

void wpa_sm_config(struct wpa_sm *sm, unsigned proto, unsigned pairwise, unsigned group, unsigned akm,
                   unsigned caps)
{
    sm->proto = (uint8_t)proto, sm->pairwise = (uint8_t)pairwise, sm->group = (uint8_t)group;
    sm->akm = (uint8_t)akm;
    sm->ielen = (uint8_t)wpa_own_ie(sm->ie, proto, group, pairwise, akm, caps);
    /* the key descriptor version: HMAC-MD5 and RC4 under TKIP, HMAC-SHA1 and AES key wrap under
     * CCMP; under PSK-SHA256 version 3, AES-CMAC and AES key wrap (IEEE 802.11-2020 12.7.2) */
    sm->ver = akm == WPA_AKM_PSK_SHA256 ? 3 : pairwise == WPA_CIPHER_TKIP ? 1 : 2;
    sm->mfp = (caps & WPA_CAP_MFPC) != 0;
    sm->ptk_len = pairwise == WPA_CIPHER_TKIP ? 64 : 48;
}

/* Walk msg3 decrypted key data: it is the RSN IE (0x30..) followed by the GTK KDE (0xdd 00 0f ac 01
 * keyid res GTK..) and then 0-padding. Skip anything that is not the GTK KDE; stop on padding/end.
 * Returns 1 with the GTK filled in, or 0 if no GTK KDE is present. */
int wpa_extract_gtk(const uint8_t *kd, unsigned plen, uint8_t gtk[32], unsigned *gtk_len,
                    int *gtk_idx, int *gtk_tx)
{
    for (unsigned p = 0; p + 2 <= plen;) {
        unsigned l = kd[p + 1];
        if (l == 0 || p + 2 + l > plen) /* padding (0xdd 00 / 00..) or end */
            break;
        if (kd[p] == 0xdd && l >= 6 && kd[p + 2] == 0x00 && kd[p + 3] == 0x0f &&
            kd[p + 4] == 0xac && kd[p + 5] == 0x01) { /* GTK KDE (skip RSN IE & others) */
            unsigned n = l - 6;
            if (n > 32)
                n = 32;
            *gtk_idx = kd[p + 6] & 3;
            *gtk_tx = (kd[p + 6] >> 2) & 1;
            *gtk_len = n;
            cp(gtk, kd + p + 8, n);
            return 1;
        }
        p += 2 + l;
    }
    return 0;
}

/* The IGTK KDE (00-0F-AC:9: key id, IPN, IGTK) of decrypted key data, under management frame
 * protection. Returns 1 with the key taken. */
static int extract_igtk(struct wpa_sm *sm, const uint8_t *kd, unsigned plen)
{
    for (unsigned p = 0; p + 2 <= plen;) {
        unsigned l = kd[p + 1];
        if (l == 0 || p + 2 + l > plen)
            break;
        if (kd[p] == 0xdd && l >= 4 + 2 + 6 + 16 && kd[p + 2] == 0x00 && kd[p + 3] == 0x0f &&
            kd[p + 4] == 0xac && kd[p + 5] == 0x09) {
            unsigned id = kd[p + 6] | kd[p + 7] << 8;
            if (id != 4 && id != 5)
                return 0;
            sm->igtk_idx = (int)id;
            cp(sm->ipn, kd + p + 8, 6);
            cp(sm->igtk, kd + p + 14, 16);
            sm->igtk_set = 1;
            return 1;
        }
        p += 2 + l;
    }
    return 0;
}

/* 1 when the 8-byte big-endian replay counter a is newer than b. */
static int replay_newer(const uint8_t *a, const uint8_t *b)
{
    for (unsigned i = 0; i < 8; i++)
        if (a[i] != b[i])
            return a[i] > b[i];
    return 0;
}

/* The EAPOL-Key MIC of a frame (its MIC field zeroed) under the KCK, by descriptor version. */
static void mic_calc(const struct wpa_sm *sm, const uint8_t kck[16], const uint8_t *f, size_t n,
                     uint8_t mic[16])
{
    uint8_t d[20];
    if (sm->ver == 0 || sm->ver == 3) {
        wpa_cmac(kck, f, n, mic);
        return;
    }
    if (sm->ver == 1)
        wpa_hmac_md5(kck, 16, f, n, d);
    else
        wpa_hmac_sha1(kck, 16, f, n, d);
    cp(mic, d, 16);
}

static int mic_ok(const struct wpa_sm *sm, const uint8_t kck[16], const uint8_t *in, size_t in_len)
{
    uint8_t frame[WPA_EAPOL_RX_MAX], mic[16];
    if (in_len > sizeof frame)
        return 0;
    cp(frame, in, in_len);
    zero(frame + O_MIC, 16);
    mic_calc(sm, kck, frame, in_len, mic);
    return eq(mic, in + O_MIC, 16);
}

/* An EAPOL-Key frame head of ours: protocol version echoed, descriptor type, key info, the key
 * length echoed, the replay counter, zeroed nonce, IV, RSC, ID and MIC; kdlen key data bytes. */
static void head(const struct wpa_sm *sm, const uint8_t *in, uint16_t ki, const uint8_t *replay,
                 unsigned kdlen, uint8_t *out)
{
    zero(out, O_KD);
    out[0] = in ? in[0] : 2, out[1] = 3;
    wbe16(out + 2, (uint16_t)(O_KD - 4 + kdlen));
    out[4] = sm->proto == WPA_PROTO_WPA ? DESC_WPA : DESC_RSN;
    wbe16(out + O_KEYINFO, ki);
    if (in)
        cp(out + O_KEYLEN, in + O_KEYLEN, 2);
    cp(out + O_REPLAY, replay, 8);
    wbe16(out + O_KDLEN, (uint16_t)kdlen);
}

/* A reply without nonce or key data (Message 4, group Message 2), MICed under the current KCK. */
static size_t reply(const struct wpa_sm *sm, const uint8_t *in, uint16_t ki, uint8_t *out)
{
    head(sm, in, (uint16_t)(sm->ver | ki), sm->replay, 0, out);
    mic_calc(sm, sm->ptk, out, O_KD, out + O_MIC);
    return O_KD;
}

/* Decipher an EAPOL-Key frame's key data under kek into kd: AES key wrap (version 2) or, under
 * version 1, RC4 keyed with the frame's IV and the KEK, the first 256 bytes of its stream dropped
 * (IEEE 802.11-2020 12.7.2). Returns the plaintext length, 0 when it does not check out. */
static unsigned key_data(const struct wpa_sm *sm, const uint8_t *kek, const uint8_t *in, unsigned kdlen,
                         uint8_t kd[128])
{
    if (sm->ver == 1) {
        uint8_t key[32];
        if (!kdlen || kdlen > 128)
            return 0;
        cp(key, in + O_IV, 16);
        cp(key + 16, kek, 16);
        cp(kd, in + O_KD, kdlen);
        wpa_rc4_skip(key, 32, 256, kd, kdlen);
        return kdlen;
    }
    if (kdlen < 16 || kdlen % 8 || kdlen > 128 + 8 || !wpa_aes_unwrap(kek, kdlen / 8 - 1, in + O_KD, kd))
        return 0;
    return kdlen - 8;
}

/* RSN: the GTK KDE out of encrypted key data, and under management frame protection the IGTK
 * KDE beside it, which must be there. */
static int unwrap_gtk(struct wpa_sm *sm, const uint8_t *kek, uint16_t ki, const uint8_t *in,
                      uint16_t kdlen)
{
    uint8_t kd[128];
    unsigned n;
    if (!(ki & KI_ENCRYPTED) || !(n = key_data(sm, kek, in, kdlen, kd)))
        return 0;
    if (sm->mfp && !extract_igtk(sm, kd, n))
        return 0;
    return wpa_extract_gtk(kd, n, sm->gtk, &sm->gtk_len, &sm->gtk_idx, &sm->gtk_tx);
}

/* The group keys before a frame's key data replaced them, to tell a new GTK or IGTK from the same
 * one sent again (group_new). */
struct group_keys {
    uint8_t gtk[32], igtk[16], ipn[6], gtk_set, igtk_set;
    unsigned gtk_len;
    int gtk_idx, igtk_idx;
};

static void group_save(const struct wpa_sm *sm, struct group_keys *o)
{
    cp(o->gtk, sm->gtk, 32), cp(o->igtk, sm->igtk, 16), cp(o->ipn, sm->ipn, 6);
    o->gtk_set = sm->gtk_set, o->igtk_set = sm->igtk_set;
    o->gtk_len = sm->gtk_len, o->gtk_idx = sm->gtk_idx, o->igtk_idx = sm->igtk_idx;
}

/* A frame that failed after its key data was read leaves the group keys as they were. */
static void group_restore(struct wpa_sm *sm, const struct group_keys *o)
{
    cp(sm->gtk, o->gtk, 32), cp(sm->igtk, o->igtk, 16), cp(sm->ipn, o->ipn, 6);
    sm->gtk_set = o->gtk_set, sm->igtk_set = o->igtk_set;
    sm->gtk_len = o->gtk_len, sm->gtk_idx = o->gtk_idx, sm->igtk_idx = o->igtk_idx;
}

/* The install bits for the group keys a verified frame brought: only a key other than the one
 * handed out before, as wpa_supplicant does. Installing the same key again would set its receive
 * counter back to the frame's Key RSC or IPN, so frames already received could be replayed (the
 * KRACK group-key class: an AP that resends group Message 1 or Message 3, or an attacker who
 * replays one inside the window). A new GTK takes the frame's Key RSC as its last packet number. */
static int group_new(struct wpa_sm *sm, const struct group_keys *o, const uint8_t *in)
{
    int r = 0;
    if (!o->gtk_set || o->gtk_len != sm->gtk_len || o->gtk_idx != sm->gtk_idx ||
        !eq(o->gtk, sm->gtk, sm->gtk_len)) {
        cp(sm->gtk_rsc, in + O_RSC, 6);
        r |= WPA_RX_INSTALL_GTK;
    }
    sm->gtk_set = 1;
    if (sm->mfp && (!o->igtk_set || o->igtk_idx != sm->igtk_idx || !eq(o->igtk, sm->igtk, 16)))
        r |= WPA_RX_INSTALL_IGTK;
    else
        cp(sm->ipn, o->ipn, 6); /* the same IGTK keeps the IPN it was installed with */
    return r;
}

/* WPA (descriptor 254) group Message 1: the GTK itself as key data, encrypted (RC4 under version
 * 1, AES key wrap under 2) although the Encrypted bit is RSN's only; its length in the key length
 * field and its key id in the key info. */
static int wpa1_gtk(struct wpa_sm *sm, uint16_t ki, const uint8_t *in, uint16_t kdlen)
{
    uint8_t kd[128];
    unsigned n = key_data(sm, sm->ptk + 16, in, kdlen, kd), len = be16(in + O_KEYLEN);
    if (!n || (len != 16 && len != 32) || n < len)
        return 0;
    cp(sm->gtk, kd, len);
    sm->gtk_len = len;
    sm->gtk_idx = (ki & KI_KEYIDX) >> 4;
    sm->gtk_tx = (ki & KI_INSTALL) != 0;
    return 1;
}

/* Michael MIC failure report (IEEE 802.11-2020 12.7.2): an EAPOL-Key frame with Error and Request
 * set, MICed under the KCK, its replay counter above every one used before (the AP checks the
 * requests' counters apart from its own). pairwise: the failure was under the pairwise key. */
size_t wpa_mic_failure(struct wpa_sm *sm, int pairwise, uint8_t *out)
{
    unsigned i;
    if (!sm->ptk_set)
        return 0;
    if (replay_newer(sm->rx_replay, sm->req_replay))
        cp(sm->req_replay, sm->rx_replay, 8);
    for (i = 8; i-- && !++sm->req_replay[i];) {}
    head(sm, 0, (uint16_t)(sm->ver | KI_MIC | KI_ERROR | KI_REQUEST | (pairwise ? KI_PAIRWISE : 0)),
         sm->req_replay, 0, out);
    mic_calc(sm, sm->ptk, out, O_KD, out + O_MIC);
    return O_KD;
}

int wpa_sm_rx(struct wpa_sm *sm, const uint8_t *in, size_t in_len, uint8_t *out, size_t *out_len)
{
    struct group_keys old;
    uint16_t ki, kdlen;
    int wpa1 = sm->proto == WPA_PROTO_WPA;
    if (in_len < O_KD || in[1] != 3 || in[4] != (wpa1 ? DESC_WPA : DESC_RSN)) /* EAPOL-Key */
        return WPA_RX_FAIL;
    ki = be16(in + O_KEYINFO);
    if ((ki & KI_VER) != sm->ver || !(ki & KI_ACK)) /* the version the negotiated cipher names */
        return WPA_RX_FAIL;
    kdlen = be16(in + O_KDLEN);
    if ((size_t)O_KD + kdlen > in_len)
        return WPA_RX_FAIL;
    /* A replayed frame is dropped unanswered: the counter must be above that of the last frame
     * whose MIC verified (IEEE 802.11-2020 12.7.2, as wpa_supplicant does). Only a verified frame
     * moves that counter: Message 1 has no MIC, so a forged one with a huge counter would otherwise
     * shut out the real handshake, and an AP that resends Message 1 with the same counter must
     * still get its Message 2. */
    if (sm->rx_replay_set && !replay_newer(in + O_REPLAY, sm->rx_replay))
        return WPA_RX_FAIL;

    if (!(ki & KI_PAIRWISE)) {
        /* ---- Group Message 1 (WPA's GTK after the 4-way, or a rekey): only once keyed, answered
         * with group Message 2. It verifies under the PTK in use, also while a PTK rekey waits for
         * its Message 3. ---- */
        group_save(sm, &old);
        if (!sm->ptk_set || !(ki & KI_MIC) || !mic_ok(sm, sm->ptk, in, in_len) ||
            !(wpa1 ? wpa1_gtk(sm, ki, in, kdlen) : unwrap_gtk(sm, sm->ptk + 16, ki, in, kdlen))) {
            group_restore(sm, &old);
            return WPA_RX_FAIL;
        }
        cp(sm->replay, in + O_REPLAY, 8);
        cp(sm->rx_replay, in + O_REPLAY, 8);
        *out_len = reply(sm, in, (uint16_t)(KI_MIC | KI_SECURE | (wpa1 ? ki & KI_KEYIDX : 0)), out);
        return WPA_RX_SEND | group_new(sm, &old, in);
    }

    if (!(ki & KI_MIC)) {
        /* ---- Message 1: ANonce in, build Message 2 ----
         * The new PTK waits in tptk until a MICed Message 3 proves it: Message 1 carries no MIC, so
         * a forged one must not replace the keys in use. A rekey (Message 1 while DONE) gets a fresh
         * SNonce derived from the old one and the new ANonce; a resent Message 1 of the same
         * handshake keeps the SNonce and takes the (possibly new) ANonce. Message 2 echoes this
         * Message 1's counter, which is not stored as verified, and carries the IE of the
         * association request (the AP compares the two). */
        if (sm->state == WPA_DONE)
            wpa_sha1_prf(sm->snonce, 32, "SoundTap SNonce", in + O_NONCE, 32, sm->snonce, 32);
        cp(sm->anonce, in + O_NONCE, 32);
        if (sm->akm == WPA_AKM_PSK_SHA256)
            wpa_pmk_to_ptk_sha256(sm->pmk, sm->aa, sm->spa, sm->anonce, sm->snonce, sm->tptk, sm->ptk_len);
        else
            wpa_pmk_to_ptk(sm->pmk, sm->aa, sm->spa, sm->anonce, sm->snonce, sm->tptk, sm->ptk_len);
        cp(sm->replay, in + O_REPLAY, 8);
        head(sm, in, (uint16_t)(sm->ver | KI_PAIRWISE | KI_MIC), sm->replay, sm->ielen, out);
        cp(out + O_NONCE, sm->snonce, 32);
        cp(out + O_KD, sm->ie, sm->ielen);
        mic_calc(sm, sm->tptk, out, O_KD + sm->ielen, out + O_MIC);
        sm->state = WPA_GOT_MSG1;
        *out_len = O_KD + sm->ielen;
        return WPA_RX_SEND;
    }

    /* ---- Message 3: verify MIC, take the GTK (RSN), build Message 4, install ---- */
    if (sm->state == WPA_DONE) {
        /* Our Message 4 got lost and the AP resends Message 3: answer again, install nothing
         * (reinstalling would reset the nonce, the KRACK class). */
        if (!mic_ok(sm, sm->ptk, in, in_len))
            return WPA_RX_FAIL;
        cp(sm->replay, in + O_REPLAY, 8);
        cp(sm->rx_replay, in + O_REPLAY, 8);
        *out_len = reply(sm, in, (uint16_t)(KI_PAIRWISE | KI_MIC | (ki & KI_SECURE)), out);
        return WPA_RX_SEND;
    }
    /* An RSN Message 3 always carries the GTK: key data that does not decipher or holds no GTK
     * fails the frame before any key is taken. WPA's carries its IE in the clear and the GTK
     * follows in a group handshake. */
    group_save(sm, &old);
    if (!eq(in + O_NONCE, sm->anonce, 32) || !(ki & KI_INSTALL) || !mic_ok(sm, sm->tptk, in, in_len) ||
        (!wpa1 && !unwrap_gtk(sm, sm->tptk + 16, ki, in, kdlen))) {
        group_restore(sm, &old);
        return WPA_RX_FAIL;
    }
    cp(sm->ptk, sm->tptk, sizeof sm->ptk);
    cp(sm->replay, in + O_REPLAY, 8);
    cp(sm->rx_replay, in + O_REPLAY, 8);
    sm->rx_replay_set = 1, sm->ptk_set = 1;
    *out_len = reply(sm, in, (uint16_t)(KI_PAIRWISE | KI_MIC | (ki & KI_SECURE)), out);
    sm->state = WPA_DONE;
    return WPA_RX_SEND | WPA_RX_INSTALL_PTK | (wpa1 ? 0 : group_new(sm, &old, in)) | WPA_RX_DONE;
}
