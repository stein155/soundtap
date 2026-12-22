/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* The WiLD core as the app reaches it: its SRAM, registers and mailbox, the freestanding
 * memcpy and memset, the MIB offsets the app uses, then the command and frame rings with the RX
 * and TX buffer pools in UMR0 (stacks.h): RX refill, TX reclaim with its reports, and the TX
 * credit the SCM gets (wifi_tx_free).
 *
 * Part of wifi.c's translation unit, which includes it (see there). */

#define WSRAM ((volatile unsigned char *)0x30000000)
#define WREG ((volatile unsigned *)0x30200000)
#define MB 0x3001fde4u
#define MB16(o) (*(volatile unsigned short *)(MB + (o)))
#define MB32(o) (*(volatile unsigned *)(MB + (o)))
#define CLK ((volatile unsigned *)0xe0007000)
#define DOORBELL() (WREG[0x210 / 4] |= 4)

/* GCC may emit these for aggregate copies even freestanding; nothing else here provides them. */
/* cppcheck-suppress unusedFunction ; GCC calls it for aggregate copies */
void *memcpy(void *d, const void *s, unsigned n)
{
    unsigned char *o = d;
    const unsigned char *i = s;
    while (n--)
        *o++ = *i++;
    return d;
}

/* cppcheck-suppress unusedFunction ; GCC calls it for aggregate initialisation */
void *memset(void *d, int c, unsigned n)
{
    unsigned char *o = d;
    while (n--)
        *o++ = (unsigned char)c;
    return d;
}

static unsigned crc32(const unsigned char *p, unsigned n)
{
    unsigned c = ~0u;
    while (n--) {
        c ^= *p++;
        for (int k = 0; k < 8; k++)
            c = c >> 1 ^ (0xedb88320u & -(c & 1));
    }
    return ~c;
}

/* Busy-wait loops per millisecond at the core clock. A host test raises it: its stand-in core
 * answers from another thread, whose turn may come later than the firmware's timeouts allow. */
#ifndef WIFI_MS_LOOPS
#define WIFI_MS_LOOPS 2400
#endif

/* ~1 ms busy wait; only used while booting the core, before the tick runs. */
static void ms(unsigned n)
{
    for (volatile unsigned i = 0; i < n * WIFI_MS_LOOPS; i++) {}
}

static unsigned wait_msg(unsigned timeout_ms)
{
    for (unsigned t = 0; t < timeout_ms; t++) {
        if (MB16(0x10e) == 1)
            return MB16(0x10c);
        ms(1);
    }
    return 0;
}

/* Descriptor value for id (an SRAM offset), 0 if absent. */
static unsigned desc(unsigned id)
{
    for (unsigned o = MB32(0x110); o < 0x20000 && WSRAM[o] != 0xff; o += 8)
        if (WSRAM[o] == id)
            return *(volatile unsigned *)(0x30000000 + o + 4);
    return 0;
}

/* The MIB elements the app touches, at their offsets in the core's MIB blocks (descriptor 6 =
 * group 19, 7 = group 20). Stock's metadata table (0x603bc15c) gave the same offsets, but only
 * a stock first stage puts it in SDRAM: read through it, a Bose-free image would follow whatever
 * an earlier boot left there and hang. */
#define MIB_STATION_ID 0x03 /* 19:00 dot11StationID */
#define MIB_RSSI 0x30       /* 20:11 Rssi */

static void copy(volatile unsigned char *d, const volatile unsigned char *s, unsigned n)
{
    while (n--)
        *d++ = *s++;
}

static int same(const volatile unsigned char *a, const unsigned char *b, unsigned n)
{
    while (n--)
        if (*a++ != *b++)
            return 0;
    return 1;
}

/* ---- rings and buffers (layout: stacks.h) ---- */

static volatile struct wring tx, rx, frm[4], sup;

/* RX: stock pool list 1 + 8, and room for a TKIP frame, which arrives with its 20 bytes of IV, MIC
 * and ICV for the app to decipher (ADR 0136; the core's RXBUF_HOST): 7 x 0x6e0 from +0x1000 end at
 * +0x4020, below the TX buffers. */
#define RXBUF 0x6e0u
#define NRXBUF 7
_Static_assert(0x1000u + NRXBUF * RXBUF <= 0x4100u, "RX buffers run into the TX buffers");
/* TX: 8 + 0xc4 descriptor + LLC/SNAP + 1500 + the CCMP header and MIC the core adds in place, or
 * the 20 bytes of a TKIP frame the app enciphered, from UMR0 +0x4100 (rings at +0x7220): 7 x 0x6d0
 * end at +0x70b0, and an eighth would not fit below the rings (the SRAM budget is in stacks.h). */
#define TXFOFF 0x4100u
#define TXFBUF 0x6d0u
#define NTXFBUF WIFI_TX_BUFS
_Static_assert(TXFOFF + NTXFBUF * TXFBUF <= 0x7220u, "TX buffers run into the command rings");
static unsigned rxfree[NRXBUF], nfree, rxfbase;
static unsigned txfbuf[NTXFBUF], txnfree, txfbase, txbusy[NTXFBUF], txready;
/* The TX buffer of an EAPOL-Key frame the core enciphers under the PTK in use (a rekey's
 * Message 4), until the core hands it back: the new PTK waits for it (install_keys). */
static unsigned eapol_buf;
unsigned wifi_rx_frames, wifi_tx_frames, wifi_tx_drop, wifi_rx_drop, wifi_tx_ok, wifi_tx_failed;
/* wifi_tx_failed by what failed: beacons, probe responses, anything else (AP_STATUS) */
static unsigned tx_fail_beacon, tx_fail_presp, tx_fail_other;
#ifdef BCO_DEBUG_TRACE
/* RX diagnostics (the trace build only, build-app.sh link-own-trace: every line goes out on the UART,
 * which busy-waits per character and starves USB and the RX rings meanwhile), for when the hardware finds fewer networks than the emulator: these count,
 * per scan, how far frames get: records pulled off the
 * supply ring, frames inside the pool window, and beacons/probe-responses matched. rx_cmds
 * counts the core's own scan events. scan_step prints one line when a scan finishes. */
static unsigned dg_sup3, dg_frame, dg_bcn, dg_evt;
static unsigned dg_presp;             /* probe responses (fc 0x50): proof our probe TX egressed on HW */
static unsigned dg_cmdrec;           /* total kind-1 event records seen from the core */
/* The two bok[] probes below count frames from one AP, the test AP: put its BSSID there for a
 * probe run. The 02:00:00:00:00:a0 placeholder matches no real AP, so both counters stay 0. */
static unsigned dg_bok;              /* test AP beacon probe: low16 = count received, high16 = last RSSI byte */
static unsigned dg_bokraw;           /* test AP pre-filter: low16 = count, [23:16] = fc low byte, [31:24] = descriptor b[0x94] */
static unsigned dg_nonbcn;           /* non-beacon/presp frames delivered to host (auth/assoc/data during join) */
static unsigned dg_nbmark;           /* first non-beacon frame: fc<<16 | b[0x94]<<8 | b[0x97] (descriptor markers vs rx_station gate) */
static unsigned dg_rxsub;            /* first non-beacon that passed rx_station layout gate: sub<<8 | (bssid-match<<1|da-match) */
static unsigned char dg_evseq[16];   /* the first 16 event types, to see what the core sends */
static unsigned dg_nev;
static unsigned dg_rxleak;           /* sup-ring completions whose buffer failed the recycle guard (leaked, not returned to rxfree) */
#endif

static void rings(unsigned host_umr)
{
    volatile struct wring *p = (void *)(0x30000000 + desc(15));
    wr_init(p, 0x508600, 0x508600, 1000, 4, 2);
    wr_init(&tx, 0x508600, host_umr + 0x8600, 1000, 4, 2);
    wr_link(&tx, p, 0, 1, 1);
    p = (void *)(0x30000000 + desc(16));
    wr_init(p, 0x507220, 0x507220, 1250, 4, 2);
    wr_init(&rx, 0x507220, host_umr + 0x7220, 1250, 4, 2);
    wr_link(&rx, p, 0, 1, 2);
    for (unsigned i = 0; i < 4; i++) {
        unsigned b = 0x509600 + i * 28 * 0x18;
        p = (void *)(0x30000000 + desc(12) + i * sizeof(struct wring));
        wr_init(p, b, b, 28, 0x18, 5);
        wr_init(&frm[i], b, host_umr + (b & 0xffff), 28, 0x18, 5);
        wr_link(&frm[i], p, 1, 3, 2);
    }
    p = (void *)(0x30000000 + desc(13));
    wr_init(p, 0x50a080, 0x50a080, 8, 0x18, 4);
    wr_init(&sup, 0x50a080, host_umr + 0xa080, 8, 0x18, 4);
    wr_link(&sup, p, 1, 3, 2);
    rxfbase = host_umr + 0x1000;
    for (nfree = 0; nfree < NRXBUF; nfree++)
        rxfree[nfree] = rxfbase + nfree * RXBUF;
    txfbase = host_umr + TXFOFF;
    for (txnfree = 0; txnfree < NTXFBUF; txnfree++) {
        txfbuf[txnfree] = txfbase + txnfree * TXFBUF;
        txbusy[txnfree] = 0;
    }
    eapol_buf = 0;
    txready = 1;
}

static void rx_refill(void)
{
    unsigned n = 0;
    while (nfree && wr_avail(&sup, 0)) {
        volatile unsigned *e = wr_reserve(&sup, 0, 1);
        e[1] = rxfree[--nfree];
        wr_commit(&sup, 0, 1);
        n++;
    }
    if (n)
        DOORBELL();
}

static void ap_tx_report(unsigned rec4, unsigned bad);

static void tx_reclaim(void)
{
    for (unsigned c = 0; c < 4; c++) {
        while (wr_avail(&frm[c], 3)) {
            const volatile unsigned *e = wr_reserve(&frm[c], 3, 1);
            unsigned buf = e[1], off = buf - txfbase, bad = (e[3] & 0xffff) != 0;
            int ours = off < NTXFBUF * TXFBUF && off % TXFBUF == 0 && txbusy[off / TXFBUF];
            wr_commit(&frm[c], 3, 1);
            if (buf == eapol_buf)
                eapol_buf = 0;
            /* a failed frame by its kind, read while the buffer is still ours: the descriptor's
             * frame control (wframe d[0x18]); its report, counted in wifi_tx_failed, follows */
            if (bad) {
                unsigned fc = ours ? ((const volatile unsigned char *)buf)[8 + 0x18] : 0;
                if (fc == 0x80)
                    tx_fail_beacon++;
                else if (fc == 0x50)
                    tx_fail_presp++;
                else
                    tx_fail_other++;
            }
            if (ours && txnfree < NTXFBUF) {
                txbusy[off / TXFBUF] = 0;
                txfbuf[txnfree++] = buf;
            }
        }
        /* the TX reports (wring.h wr_tx_status), each also to the setup AP's client it was for */
        for (unsigned n = wr_avail(&frm[c], 4); n--;) {
            const volatile unsigned *e = wr_reserve(&frm[c], 4, 1);
            unsigned bad = (e[3] & 0xffff) != 0;
            if (bad)
                wifi_tx_failed++;
            else
                wifi_tx_ok++;
            ap_tx_report(e[4], bad);
            wr_commit(&frm[c], 4, 1);
        }
    }
}

/* A background scan's hold on the SCM's frames (ADR 0135): TX_DRAIN gives no new credit while the
 * buffers empty before the radio leaves its channel, TX_OFF also drops what comes while it is away
 * (it would go out on the wrong channel). */
enum { TX_OPEN, TX_DRAIN, TX_OFF };
static unsigned tx_hold;

unsigned wifi_tx_free(void)
{
    if (!txready || tx_hold)
        return 0;
    tx_reclaim();
    return txnfree > 1 ? txnfree - 1 : 0;
}

void wifi_tx_counters(unsigned c[3])
{
    c[0] = wifi_tx_ok, c[1] = wifi_tx_failed, c[2] = wifi_tx_drop;
}
