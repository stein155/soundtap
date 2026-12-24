// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/modeltable"
)

// setupAPUp is the marker of a setup AP that is up on the air, which the front panel and the
// Wi-Fi lamp show (hw.ReadLink). hostapd alone says nothing on the ST20: it runs on the SCM and
// drives the BCO's radio, and it stayed up on 2026-12-23 while that radio was deaf.
const setupAPUp = "setup-ap-up"

// The setup network (ADR 0063): an open AP on wlan1 named after the speaker, our own
// subnet, a catch-all DNS that sends every captive-portal probe to the setup page, and
// leases of 600 s.
const (
	APAddress    = "192.168.42.1"
	APFallback   = "SoundTap-Setup"
	MaxSSIDBytes = 32
	apPrefix     = 24
)

// The 2.4 GHz channels the setup AP picks from, by their centre frequency in MHz, and the
// spacing that numbers them: channel n is at channelZeroMHz + n*channelStepMHz.
const (
	channel1MHz    = 2412
	channel6MHz    = 2437
	channel11MHz   = 2462
	channelZeroMHz = 2407
	channelStepMHz = 5
	defaultChannel = 6
	scanAttempts   = 3
)

// SetupAPForSetup is what the setup AP's marker says while the AP is up for setup: no
// network is saved, or someone asked for it (the setup chord, or POST /api/setup after its
// hold), and after a failed join until a join works (Manager.setupMarker). A phone on it then
// joins the speaker to a network without the hold (ADR 0144). The AP that only waits for the
// saved network's next try after a network that worked (apUntilRetry) opened by itself, with
// nobody at the speaker, and leaves the marker empty.
const SetupAPForSetup = "setup"

// freqLine finds the frequencies in iw's scan output.
var freqLine = regexp.MustCompile(`(?m)^\s*freq:\s*([0-9.]+)`)

// errNoPhy and errPortalNotReady are setup AP failures the owner sees as the Wi-Fi problem.
var (
	errNoPhy          = errors.New("no wireless phy; setup AP unavailable")
	errPortalNotReady = errors.New("soundtapd does not answer; captive portal unavailable")
)

// apChannel is the setup AP's channel: of 1, 6 and 11 the one with the fewest networks in
// scan (iw scan output), 6 on a tie or without a scan, as stock picks it.
func apChannel(scan string) int {
	counts := map[int]int{}

	for _, match := range freqLine.FindAllStringSubmatch(scan, -1) {
		mhz, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			continue
		}

		switch int(mhz) {
		case channel1MHz, channel6MHz, channel11MHz:
			counts[int(mhz)]++
		default:
			// Another channel: not one the AP picks from.
		}
	}

	best := channel6MHz
	if counts[channel1MHz] < counts[best] {
		best = channel1MHz
	}

	if counts[channel11MHz] < counts[best] {
		best = channel11MHz
	}

	return (best - channelZeroMHz) / channelStepMHz
}

// hostapdConf is the setup AP's hostapd configuration: open, 802.11g, no WMM, and the
// country in the beacon (802.11d) when one is known. The ST20's AP is the BCO's radio
// (soundtap_bco, ADR 0031), proven on channel 6 without a country element, and stays so,
// as on the other boards with that radio.
// rates is added as it is: st20Rates there.
func hostapdConf(iface, ssid string, channel int, country, rates string) string {
	conf := fmt.Sprintf("interface=%s\ndriver=nl80211\nssid=%s\nhw_mode=g\nchannel=%d\nwmm_enabled=0\n",
		iface, ssid, channel)
	if country != "" && country != "00" {
		conf += fmt.Sprintf("country_code=%s\nieee80211d=1\n", country)
	}

	return conf + rates
}

// st20Rates caps the rates a phone may send at on the ST20's setup AP to 24 Mb/s, the 11b
// rates basic: a phone next to the speaker got null-data through but next to none of its
// data, which goes at the top OFDM rates (2026-11-27), and a setup page needs no more.
const st20Rates = "supported_rates=10 20 55 110 60 90 120 180 240\nbasic_rates=10 20 55 110\n"

// The setup AP's address pool: udhcpd hands out .10 to .50.
const (
	apPoolStart = 10
	apPoolEnd   = 50
)

// udhcpdConf hands phones on the setup AP an address, the speaker as router and DNS, and
// a 600 s lease. max_leases is the pool's size (busybox's default of 235 is more than the
// pool holds and it says so), and lease_file names a file of ours: without one udhcpd
// tries to open an empty path at start and stop and logs that it cannot.
func udhcpdConf(iface, leaseFile string) string {
	return fmt.Sprintf("start 192.168.42.%d\nend   192.168.42.%d\nmax_leases %d\ninterface %s\nlease_file %s\n",
		apPoolStart, apPoolEnd, apPoolEnd-apPoolStart+1, iface, leaseFile) +
		"option subnet 255.255.255.0\noption router " + APAddress + "\noption dns " + APAddress +
		"\noption lease 600\n"
}

// setupSSID is the speaker's name as the AP's SSID, or the fallback when it does not fit
// IEEE 802.11's 32 octets: a speaker name may be 64 characters, and hostapd refuses a
// longer SSID.
func (m *Manager) setupSSID() string {
	ssid := ""
	if m.cfg.SetupSSID != nil {
		ssid = m.cfg.SetupSSID()
	}

	if ssid == "" || len(ssid) > MaxSSIDBytes || strings.ContainsAny(ssid, "\n\x00") {
		m.log.Info("speaker name does not fit an SSID; using the fallback", "ssid", APFallback)

		return APFallback
	}

	return ssid
}

// openAP brings up the setup network. wlan0 stays managed for the scans the setup page
// shows; the wl18xx cannot reliably scan off-channel once hostapd owns a second interface,
// so the scan is taken first and cached. Every step that fails undoes what came before it.
// marker goes into the AP's marker: SetupAPForSetup when the AP is up for setup, "" when it
// only waits for the saved network's next try (apUntilRetry, which passes setupMarker).
func (m *Manager) openAP(ctx context.Context, reason, marker string) error {
	ssid := m.setupSSID()
	m.log.Info("starting the setup AP", "reason", reason, "iface", m.cfg.AP, "ssid", ssid, "ip", APAddress)

	started := time.Now()

	scan, err := m.stationForAP(ctx)
	if err != nil {
		return err
	}

	base := m.readAPState()

	stopAP, err := m.startHostapd(ctx, ssid, scan)
	if err != nil {
		return err
	}

	err = m.startPortal(ctx, stopAP, marker)
	if err != nil {
		return err
	}

	if marker == SetupAPForSetup {
		m.setupMarker = marker
	}

	m.watchAP(ctx, started, base)

	return nil
}

// stationForAP stops the station and keeps wlan0 managed and up for the scan the setup
// page shows, and returns that scan.
func (m *Manager) stationForAP(ctx context.Context) (string, error) {
	m.stopDaemon(ctx, "wpa")
	m.stopDaemon(ctx, "udhcpc")
	// Only global addresses: Linux brings an interface's fe80 address back only when the
	// interface goes down and up, and without it avahi announces no AAAA record.
	m.runLogged(ctx, "ip", "addr", "flush", "dev", m.cfg.STA, "scope", "global")
	m.lanAllow(ctx, "del", m.cfg.STA)

	_, err := m.runCmd(ctx, "iw", "dev", m.cfg.STA, "set", "type", "managed")
	if err != nil {
		return "", fmt.Errorf("could not set %s to managed; setup AP unavailable: %w", m.cfg.STA, err)
	}

	err = m.linkUp(ctx, m.cfg.STA)
	if err != nil {
		return "", fmt.Errorf("could not bring up %s; setup AP unavailable: %w", m.cfg.STA, err)
	}

	return m.scanForAP(ctx), nil
}

// bcoRadio reports whether the radio is the BCO's, as on every board that runs as the ST20:
// the SoundTouch 30 Series I/II, the Portable and the first adapter too.
func (m *Manager) bcoRadio() bool {
	board, ok := modeltable.VariantNamed(m.variant)

	return ok && board.Model == "st20"
}

// startHostapd adds wlan1 and starts hostapd on it with its address. stopAP undoes it.
func (m *Manager) startHostapd(ctx context.Context, ssid, scan string) (func(), error) {
	phy := m.firstPhy()
	if phy == "" {
		return nil, errNoPhy
	}

	_, err := m.runCmd(ctx, "iw", "phy", phy, "interface", "add", m.cfg.AP, "type", "__ap")
	if err != nil {
		return nil, fmt.Errorf("could not create %s; setup AP unavailable: %w", m.cfg.AP, err)
	}

	delAP := func() { m.runLogged(context.WithoutCancel(ctx), "iw", "dev", m.cfg.AP, "del") }

	m.refuseRouterAdverts()

	channel, country, rates := defaultChannel, m.reg.Country, ""
	if m.bcoRadio() {
		country, rates = "", st20Rates
	} else {
		channel = apChannel(scan)
	}

	conf := filepath.Join(m.cfg.Paths.Tmp, "hostapd.conf")

	err = os.WriteFile(conf, []byte(hostapdConf(m.cfg.AP, ssid, channel, country, rates)), privateFileMode)
	if err != nil {
		delAP()

		return nil, fmt.Errorf("hostapd.conf: %w", err)
	}

	_, err = m.runCmd(ctx, "hostapd", "-B", "-P", m.pid("hostapd"), conf)
	if err != nil {
		delAP()

		return nil, fmt.Errorf("hostapd failed; setup AP unavailable: %w", err)
	}

	m.log.Info("hostapd up", "ssid", ssid, "channel", channel)
	// A radio that counts nothing cannot prove the AP on the air: it is up as hostapd is. The
	// ST20's BCO counts what it receives, and its watch (watchAP) marks it once a frame comes.
	if m.bcoAP() == "" {
		touch(m.state(setupAPUp))
	}

	stopAP := func() {
		m.stopDaemon(ctx, "hostapd")
		delAP()
	}

	_, err = m.runCmd(ctx, "ip", "addr", "add", fmt.Sprintf("%s/%d", APAddress, apPrefix), "dev", m.cfg.AP)
	if err != nil {
		stopAP()

		return nil, fmt.Errorf("could not assign the setup AP's address: %w", err)
	}

	m.lanAllow(ctx, "add", m.cfg.AP, APAddress, strconv.Itoa(apPrefix))

	return stopAP, nil
}

// startPortal starts the catch-all DNS and, once soundtapd answers, the DHCP server. The
// setup AP's marker holds marker (openAP).
func (m *Manager) startPortal(ctx context.Context, stopAP func(), marker string) error {
	dnsConf := filepath.Join(m.cfg.Paths.Tmp, "dnsd.conf")

	err := os.WriteFile(dnsConf, []byte("* "+APAddress+"\n"), privateFileMode)
	if err != nil {
		stopAP()

		return fmt.Errorf("dnsd.conf: %w", err)
	}

	err = m.startDaemon(ctx, "dnsd", "dnsd", "-i", APAddress, "-c", dnsConf)
	if err != nil {
		stopAP()

		return fmt.Errorf("dnsd failed; captive portal unavailable: %w", err)
	}

	stopHostapd := stopAP
	stopAP = func() {
		m.stopDaemon(ctx, "dnsd")
		stopHostapd()
	}

	// Let the boot skip its internet-only clock wait, then withhold DHCP until the web UI
	// listens: phones probe for a captive portal as soon as they have a lease, and when that
	// first request is refused iOS may not open the setup sheet at all.
	// Written whole and renamed: a reader never sees it half written.
	tmp := m.state("setup-ap.tmp")
	if os.WriteFile(tmp, []byte(marker), publicFileMode) != nil || os.Rename(tmp, m.state("setup-ap")) != nil {
		remove(tmp)
	}

	if !m.waitReady(ctx) {
		remove(m.state("setup-ap"), m.state("network-ready"))
		stopAP()

		return errPortalNotReady
	}

	dhcpConf := filepath.Join(m.cfg.Paths.Tmp, "udhcpd.conf")
	// An empty lease file each time the AP starts: udhcpd reads it at start (and warns
	// when it is missing), and a phone keeps its address across a lease anyway.
	leases := filepath.Join(m.cfg.Paths.Tmp, "udhcpd.leases")

	err = os.WriteFile(leases, nil, privateFileMode)
	if err != nil {
		remove(m.state("setup-ap"))
		stopAP()

		return fmt.Errorf("udhcpd.leases: %w", err)
	}

	err = os.WriteFile(dhcpConf, []byte(udhcpdConf(m.cfg.AP, leases)), privateFileMode)
	if err != nil {
		remove(m.state("setup-ap"))
		stopAP()

		return fmt.Errorf("udhcpd.conf: %w", err)
	}

	// -v: each DISCOVER and REQUEST in the log next to the OFFER and ACK udhcpd always logs
	// (busybox UDHCP_DEBUG, board/rootfs/busybox.fragment), so a phone without an address
	// shows whether its request arrived.
	err = m.startDaemon(ctx, "udhcpd", "udhcpd", "-f", "-v", dhcpConf)
	if err != nil {
		remove(m.state("setup-ap"), m.state("network-ready"))
		stopAP()

		return fmt.Errorf("udhcpd failed; setup AP unavailable: %w", err)
	}

	touch(m.state("network-ready"))
	m.log.Info("udhcpd up", "net", fmt.Sprintf("%s/%d", APAddress, apPrefix))

	return nil
}

// scanForAP caches a scan for the setup page and returns it. wlan0 may exist before
// cfg80211 can scan it, so it is tried three times while it is still the radio's only
// interface. No scan leaves an empty cache: the page then offers manual entry.
func (m *Manager) scanForAP(ctx context.Context) string {
	cache := m.cfg.Paths.ScanCache
	remove(cache)

	for attempt := 1; attempt <= scanAttempts; attempt++ {
		if out, ok := m.scanOnce(ctx); ok && os.WriteFile(cache, out, publicFileMode) == nil {
			m.log.Info("setup scan cached", "attempt", attempt, "networks", len(freqLine.FindAllIndex(out, -1)))

			return string(out)
		}

		m.log.Info("setup scan failed", "attempt", attempt)

		if !sleep(ctx, m.cfg.Timing.ScanRetry) {
			break
		}
	}

	_ = os.WriteFile(cache, nil, publicFileMode)

	m.log.Info("setup scan found no networks; the setup page offers manual entry")

	return ""
}

// scanOnce scans on wlan0 once, if it is there and cfg80211 knows it.
func (m *Manager) scanOnce(ctx context.Context) ([]byte, bool) {
	if !exists(filepath.Join(m.cfg.Paths.SysNet, m.cfg.STA)) {
		return nil, false
	}

	_, err := m.runCmd(ctx, "iw", "dev", m.cfg.STA, "info")
	if err != nil {
		return nil, false
	}

	sctx, cancel := context.WithTimeout(ctx, m.cfg.Timing.Scan)
	defer cancel()

	out, err := m.runCmd(sctx, "iw", "dev", m.cfg.STA, "scan")

	return out, err == nil
}

// firstPhy is the first wireless phy, phy0 on every model.
func (m *Manager) firstPhy() string {
	entries, err := os.ReadDir(m.cfg.Paths.SysPhy)
	if err != nil || len(entries) == 0 {
		return ""
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}

	slices.Sort(names)

	return names[0]
}

// waitReady waits for soundtapd's own listener, at most Timing.Ready.
func (m *Manager) waitReady(ctx context.Context) bool {
	deadline := time.Now().Add(m.cfg.Timing.Ready)
	for m.cfg.Ready != nil && !m.cfg.Ready() {
		if time.Now().After(deadline) || !sleep(ctx, m.cfg.Timing.Poll) {
			return false
		}
	}

	return true
}

// holdAP keeps the setup AP up while saved credentials wait (ADR 0063): usually the router
// is still booting after a power cut. Every pause it tries the saved network again while
// nobody is on the AP, so the speaker does not stay an open AP for good. A device that
// stays on the AP longer than a setup by hand takes, such as a phone that remembers the open
// network, holds it off for Timing.Hold at most. It reports true when it is time to try.
func (m *Manager) holdAP(ctx context.Context, pause time.Duration) bool {
	var held time.Duration

	for sleep(ctx, pause) {
		if !exists(m.state("setup-ap")) {
			return false
		}

		out, _ := m.runCmd(ctx, "iw", "dev", m.cfg.AP, "station", "dump") // no AP interface reads as no stations
		if strings.TrimSpace(string(out)) != "" {
			held += pause
			if held < m.cfg.Timing.Hold {
				continue
			}

			m.log.Info("a device has stayed on the setup AP; trying the saved network anyway", "held", held)
		} else {
			m.log.Info("setup AP idle; trying the saved network again")
		}

		m.tries++

		return true
	}

	return false
}

// retryPause is how long the setup AP waits before trying the saved network again: every
// short pause for the first ten tries while the router is simply not there yet. A wrong
// password is not helped by trying sooner, and needs the AP.
func (m *Manager) retryPause(reason string) time.Duration {
	if (reason == "not_found" || reason == noAddress) && m.tries < 10 {
		return m.cfg.Timing.ShortPause
	}

	return m.cfg.Timing.LongPause
}

// refuseRouterAdverts keeps the setup AP from taking IPv6 router advertisements: the
// network is open, and a phone on it must not hand the speaker an address or a default
// route through itself (ADR 0134). A kernel without IPv6 has no such setting.
func (m *Manager) refuseRouterAdverts() {
	path := filepath.Join(m.cfg.Paths.IPv6Conf, m.cfg.AP, "accept_ra")

	err := os.WriteFile(path, []byte("0\n"), privateFileMode)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.log.Warn("setup AP still takes router advertisements", "err", err)
	}
}
