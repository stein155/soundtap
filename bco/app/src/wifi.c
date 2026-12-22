/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Wi-Fi station of the BCO network card (ADR 0031). Boots our own WiLD core (bco/wild/fw, ADR 0031,
 * linked in by wild_own.S), then runs scan, join, the WPA2-PSK 4-way and the data path from the
 * main loop, never blocking it for more than a few milliseconds. Every core command and frame
 * layout here was proven by the one-shot bring-up (ADR 0031, the former wild.c): boot and
 * handshake, rings, scan (0xc1/0xc2/0xe4), join (0xbc, JOIN_DONE), the auth and assoc frames,
 * PEER_ADD, the key commands and data frames both ways (DHCP over WPA2, 2026-10-06).
 * 2.4 GHz and WPA2-PSK only: pairwise CCMP, the AP's group cipher (CCMP, or TKIP from a mixed-mode
 * router, whose group key the core cannot use: unicast works, its broadcasts are dropped).
 *
 * One translation unit in parts: wifi.c includes the wifi_*.c files below, in this order, and
 * ends with the status requests, the poll and the core's boot. Each part uses what the parts
 * before it define, apart from three forward declarations of later parts' functions
 * (ap_tx_report, drop_link, ap_tx_eth). Kept as one unit, the static functions and data stay static and every
 * definition keeps its old order, so -Os inlines and lays out the image exactly as it did for the
 * single file (README, "Wi-Fi station"). Only wifi.c is compiled, never a part alone; the host
 * tests include it (tests/wifi_host.h). */
#include "board.h"
#include "netcard.h"
#include "bcolink.h"
#include "wifi.h"
#include "wscan.h"
#include "wring.h"
#include "wstation.h"
#include "wpa.h"
#include "wsec.h"

#include "wifi_core.c"
#include "wifi_state.c"
#include "wifi_tx.c"
#include "wifi_rx.c"
#include "wifi_ap.c"
#include "wifi_frames.c"
#include "wifi_scan.c"
#include "wifi_join.c"
#include "wifi_roam.c"
#include "wifi_ctl.c"

unsigned wifi_state(void)
{
    return state;
}

void wifi_fail(unsigned *step, unsigned *code)
{
    *step = fail_step, *code = fail_code;
}

int wifi_current(struct wifi_bss *o)
{
    if (!have_cur) {
        o->ssid_len = o->chan = o->sec = o->grp = 0, o->rssi = 0;
        o->rpair = o->rakm = o->rcaps = o->wgrp = o->wpair = 0;
        for (unsigned i = 0; i < 6; i++)
            o->bssid[i] = 0;
        return 0;
    }
    o->ssid_len = cur.ssidlen;
    copy(o->ssid, cur.ssid, cur.ssidlen);
    copy(o->bssid, cur.bssid, 6);
    o->chan = cur.chan, o->sec = bss_sec(&cur), o->rssi = state == WIFI_UP ? link_rssi() : 0;
    o->grp = cur.grp; /* the target's from join_attempt on, 0 before */
    o->rpair = cur.rpair, o->rakm = cur.rakm, o->rcaps = cur.rcaps, o->wgrp = cur.wgrp, o->wpair = cur.wpair;
    return 1;
}

void wifi_poll(unsigned t)
{
    now = t;
    cm_expire();
#ifdef BCO_DEBUG_TRACE
    {   /* one line per state change: [31:24]=state [23:16]=jstep [15:8]=sm.state
         * [2:0]=rxauthok|rxassocok|keyed. shows exactly how far an own-core join gets. */
        static unsigned last = 0xffffffff;
        unsigned tr = (unsigned)state << 24 | jstep << 16 | (unsigned)sm.state << 8 |
                      (unsigned)(rxauthok << 2 | rxassocok << 1 | keyed);
        if (tr != last)
            last = tr, hex("join trace ", tr);
    }
    {   /* sup-ring health: does the host keep RX buffers supplied to the core? pinpoints the
         * data-RX starvation (core rxnoslot) as host-side (nfree drained / buffers leaked) vs
         * core-side (supply present but never completed back on ch3). byte: nfree | avail0 |
         * avail3 | leak. */
        static unsigned slast;
        if (due(slast + 3000)) {
            slast = now;
            hex("sup nfree/av0/av3/leak ", (nfree & 0xff) << 24 | (wr_avail(&sup, 0) & 0xff) << 16 |
                                           (wr_avail(&sup, 3) & 0xff) << 8 | (dg_rxleak & 0xff));
            /* running counts, low 16 bits: frames the core completed back on ch3 | frames
             * passed up to the host; then transmits ACKed | failed. Two heartbeats apart
             * they show whether a dead LAN still has a radio under it. */
            hex("sup core/rx ", (dg_sup3 & 0xffff) << 16 | (wifi_rx_frames & 0xffff));
            hex("sup txok/fail ", (wifi_tx_ok & 0xffff) << 16 | (wifi_tx_failed & 0xffff));
        }
    }
#endif
    if (MB16(0x10e) == 1)
        MB16(0x10e) = 0;
    rx_frames();
    rx_cmds();
    tx_reclaim();
    eapol();
    switch (state) {
    case WIFI_SCANNING:
        scan_step();
        if (state != WIFI_SCANNING && join_pending) {
            join_pending = 0;
            state = WIFI_JOINING;
            join_attempt();
        }
        break;
    case WIFI_JOINING:
        join_step();
        break;
    case WIFI_AP:
        ap_step();
        break;
    case WIFI_UP:
        /* The AP sent us away, or went quiet: no beacon of it since the join or the last one, the
         * core passing about two a second up (bco/wild/fw mac.c), and no data or no answer to a
         * probe either (beacon_lost); not judged while a background scan has the radio on another
         * channel. The SCM hears of it at once (ADR 0135). */
        saq_check();
        if (sec_changed && !kicked) {
            /* The access point's beacon no longer asks for the profile's privacy: a WEP or WPA
             * profile stays on no network that turned open (nor an open one on one that turned
             * protected). Leave; the SCM scans again and finds the change. */
            hex("link lost security ", 0);
            send_deauth(3);
            post(WIFI_EV_SECURITY, 0);
            fail_step = WIFI_FAIL_SECURITY, fail_code = 0;
            drop_link();
            state = WIFI_FAILED;
            bg_phase = BG_IDLE, tx_hold = TX_OPEN, bg_list = bg_list_restart = 0;
        }
        /* cppcheck-suppress knownConditionTrueFalse ; it follows only beacon_lost's return 1 paths,
         * but beacon_lost returns 0 while beacons, data or probe answers still come */
        else if (kicked || (bg_phase != BG_OFF && beacon_lost())) {
            hex("link lost kicked ", kicked);
            if (kicked)
                post(kick_sub == 0xc0 ? WIFI_EV_DEAUTH : WIFI_EV_DISASSOC, kick_reason);
            else
                post(WIFI_EV_BEACON_LOSS, 0);
            drop_link();
            state = WIFI_FAILED;
            bg_phase = BG_IDLE, tx_hold = TX_OPEN;
        }
#ifdef WILD_OWN
        /* TX-starvation self-heal: if every TX buffer is outstanding and the core has reported no
         * TX completion for 3 s, the TX ring is wedged (a frame the MAC never finished). Left alone
         * it starves all TX, including the next join's EAPOL, so wifi can never recover. Reboot the
         * core to a clean slate and fail the link so the SCM rejoins. Dev-phase guard for the
         * data-egress frontier; a healthy link completes TX constantly and never trips this. */
        else {
            static unsigned last_prog, last_prog_t;
            unsigned prog = wifi_tx_ok + wifi_tx_failed;
            if (prog != last_prog || txnfree)
                last_prog = prog, last_prog_t = now;
            else if (due(last_prog_t + 3000)) {
                hex("link lost tx wedge ", prog);
                post(WIFI_EV_TX_WEDGE, 0);
                drop_link();
                bg_phase = BG_IDLE, tx_hold = TX_OPEN;
                wifi_reset_core();
                state = WIFI_FAILED;
                last_prog_t = now;
            }
        }
#endif
        if (state == WIFI_UP)
            bg_step();
        break;
    }
}

#ifdef WILD_OWN
/* Identity probe of our own core (bco/wild/fw), linked in by wild_own.S: boot it, note what its
 * ready message says, then let wifi_init reset the core and boot it for real. mgmt.c reports the
 * note in HELLO's version string. */
extern const unsigned char wild_own[], wild_own_end[];
unsigned wild_own_type, wild_own_desc;

static void wild_own_probe(void)
{
    CLK[0x40 / 4] &= ~0x8000u;
    *(volatile unsigned *)0xe0013028 &= ~1u;
    CLK[0x20 / 4] = 2;
    CLK[0x20 / 4] = 0x80000;
    ms(6);
    CLK[0x24 / 4] = 0x80000;
    for (unsigned i = 0; i < (unsigned)(wild_own_end - wild_own); i++)
        WSRAM[i] = wild_own[i];
    MB16(0x10e) = 0;
    WREG[0x584 / 4] |= 0x8000;
    CLK[0x24 / 4] = 2;
    wild_own_type = wait_msg(3000);
    wild_own_desc = MB32(0x110);
    MB16(0x10e) = 0;
    hex("wild own type ", wild_own_type); /* also in the flasher's transcript */
    hex("wild own desc ", wild_own_desc);
    /* identify the WiLD silicon: the IDs our core read into its id1 block (reg0 = core silicon
     * ID, rf0 = RF transceiver ID/rev). Reads over the host window, so the real chip answers. */
#ifdef BCO_DEBUG_TRACE
    if (wild_own_type == 4) {
        unsigned b = 0x30000000 + desc(1);
        hex("wild id reg0 ", *(volatile unsigned *)(b + 0x04));
        hex("wild id mb218 ", *(volatile unsigned *)(b + 0x08));
        hex("wild id reg600 ", *(volatile unsigned *)(b + 0x10));
        hex("wild id reg734 ", *(volatile unsigned *)(b + 0x18));
        hex("wild id regb00 ", *(volatile unsigned *)(b + 0x1c));
        hex("wild id rf0 ", *(volatile unsigned *)(b + 0x20));
    }
#endif
}
#endif

/* Load a WiLD core image into the core's SRAM, boot it, and run the full operational handshake
 * (stock SuluWlanDevice::create 0x60113c7c and adapter init 0x60065db0): ready message, host-memory
 * window probe, rings, the second mailbox handshake, the MIB descriptors and the pre-scan class.
 * Returns 0 once the core is operational, negative if it never answered as expected. The caller can
 * then fall back to another image, so a core that fails to come up never leaves the speaker without
 * its LAN. */
static int core_bring_up(const unsigned char *img, unsigned len)
{
    unsigned umr;
    CLK[0x40 / 4] &= ~0x8000u;
    *(volatile unsigned *)0xe0013028 &= ~1u;
    CLK[0x20 / 4] = 2;
    CLK[0x20 / 4] = 0x80000;
    ms(6);
    CLK[0x24 / 4] = 0x80000;
    for (unsigned i = 0; i < len; i++)
        WSRAM[i] = img[i];
    MB16(0x10e) = 0;
    WREG[0x584 / 4] |= 0x8000;
    CLK[0x24 / 4] = 2;
    if (wait_msg(3000) != 4)
        return -2;
    /* UMR0: 0x500000 is the uncached alias of 0x400000 when the probe word shows through */
    *(volatile unsigned *)0x00407ff0 = 0x5a5aa5a5;
    umr = *(volatile unsigned *)0x00507ff0 == 0x5a5aa5a5 ? 0x00500000 : 0x00400000;
    rings(umr);
    WREG[0x580 / 4] = WREG[0x580 / 4];
    MB16(0x10e) = 0;
    MB16(0) = 4; /* host done; the core answers with type 4 again, not the 8 stock waits for */
    MB16(2) = 1;
    wait_msg(3000);
    MB16(0x10e) = 0;
    rx_refill();
    /* dot11StationID (MIB 19:00) holds the device MAC, or the core never answers for us */
    g19 = desc(6);
    /* MIB group 20 (statistics) is descriptor 7: stock 0x6003e3ac fills its MIB base array
     * slot g*4 from ids 1..7 as groups 0,13,14,15,16,19,20 */
    g20 = desc(7);
    if (!g19 || !g20)
        return -3;
    copy(WSRAM + g19 + MIB_STATION_ID, own, 6);
    /* pre-scan init: class 0x0c x4, as stock does before every join */
    for (unsigned k = 0; k < 4; k++)
        wr_cmd(&tx, 0x0c, 0x12, 1, &k, 2);
    DOORBELL();
    return 0;
}

int wifi_init(const unsigned char mac[6])
{
    copy(own, mac, 6);
#ifdef WILD_OWN
    wild_own_probe();   /* records the core's identity for HELLO, then resets to reload below */
    return core_bring_up(wild_own, (unsigned)(wild_own_end - wild_own));
#else
    return -1;
#endif
}

/* Reboot the WiLD core from scratch (our core image), same path wifi_init uses, with the station
 * state already cleared by the caller. A sticky MAC wedge only clears on a fresh core boot: the
 * TX-wedge self-heal in wifi_poll and WILD_BOOT call it, FORGET does not. It is the same ~1 s
 * bring-up wifi_init runs at boot, busy waits included. */
#ifdef WILD_OWN
/* Runtime core image (dev-phase iteration aid): the SCM streams a WiLD build into this staging
 * area (mgmt WILD_WRITE) and boots it (WILD_BOOT) without re-flashing the app. Free SDRAM below
 * the mode stacks (stacks.h). The embedded image stays the fallback. */
#define WILD_RAM ((unsigned char *)0x60e80000)
#define WILD_RAM_MAX 0x10000u
static unsigned wild_ram_len;

int wifi_wild_write(unsigned off, const unsigned char *p, unsigned n)
{
    if (off > WILD_RAM_MAX || n > WILD_RAM_MAX - off)
        return -1;
    copy(WILD_RAM + off, p, n);
    return 0;
}

/* Dump n bytes of the core's SRAM (host window 0x30000000, core offset off) to the UART, so new
 * core-side diagnostics need only a runtime core reload, not an app flash. */
int wifi_wild_peek(unsigned off, unsigned n)
{
    if (off >= 0x40000 || n > 0x400 || n > 0x40000 - off)
        return -1;
    for (unsigned i = 0; i < n; i += 4)
        hex("peek ", *(volatile unsigned *)(0x30000000u + ((off + i) & ~3u)));
    return 0;
}

int wifi_wild_boot(unsigned len, unsigned crc)
{
    if (!len || len > WILD_RAM_MAX || crc32(WILD_RAM, len) != crc) {
        hex("wild ram bad crc ", len <= WILD_RAM_MAX ? crc32(WILD_RAM, len) : 0);
        return -1;
    }
    wild_ram_len = len;
    wifi_leave();
    return wifi_reset_core();
}
#endif

int wifi_reset_core(void)
{
    state = WIFI_IDLE;
#ifdef WILD_OWN
    if (wild_ram_len) {
        int r = core_bring_up(WILD_RAM, wild_ram_len);
        hex("wild ram boot ", (unsigned)r << 16 | (wild_ram_len & 0xffff));
        if (r == 0)
            return 0;
        wild_ram_len = 0; /* a dead image falls back once, not on every reset */
    }
    return core_bring_up(wild_own, (unsigned)(wild_own_end - wild_own));
#else
    return -1;
#endif
}
