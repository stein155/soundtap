// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/bco"
	"github.com/stein155/soundtap/app/internal/childproc"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/wifi"
	"github.com/stein155/soundtap/app/internal/wpactrl"
)

// scanBusyWait is how long a survey waits for a scan already running, which takes about 4 s.
const scanBusyWait = 6 * time.Second

// iwScanWait bounds iw's own wait for the end of a survey. The ST20's BCO surveys every channel
// even while joined, one visit at a time between stays on its own channel, which takes about
// 7 s; with the setup AP up the link driver answers at once, before iw listens for that answer,
// so iw would wait for ever: past this, the results are read with "scan dump".
const iwScanWait = 20 * time.Second

// iwSeenSlack is how much older than the survey itself a BSS in iw's answer may be and still
// count as heard by it: iw prints the kernel's whole cache, which keeps a BSS for 30 s after
// it was last heard, so a network switched off stayed listed for up to about 40 s and an older
// entry of a network, stronger and with the security it had before, could win its name.
const iwSeenSlack = time.Second

// Waits: wpa_supplicant gets wpaTimeout to answer; a busy radio is asked again every
// scanRetryStep.
const (
	wpaTimeout    = 3 * time.Second
	scanRetryStep = 250 * time.Millisecond
)

// The quality thresholds of the UI's signal tokens, in percent.
const (
	qualityExcellent = 75
	qualityGood      = 50
	qualityFair      = 25
)

// dBm to percent: about -100 dBm is 0 % and -50 dBm 100 %.
const (
	dbmFloor = 100
	dbmScale = 2
)

func (s *Speaker) ScanWifi(ctx context.Context) ([]speaker.WifiNetwork, error) {
	err := live(ctx)
	if err != nil {
		return nil, err
	}

	if os.Getenv("SOUNDTAP_WIFI_MODE") == wifiModeBCO {
		networks, scanErr := bco.ScanNetworks(ctx, os.Getenv("SOUNDTAP_BCO_TTY"))
		if scanErr != nil {
			return nil, fmt.Errorf("BCO scan: %w", scanErr)
		}

		result := make([]speaker.WifiNetwork, 0, len(networks))
		for _, network := range networks {
			result = append(result, speaker.WifiNetwork{
				SSID: network.SSID, Signal: qualityToken(network.Quality), Secure: network.Secure, WEP: network.WEP,
			})
		}

		return result, nil
	}

	if os.Getenv("SOUNDTAP_WIFI_MODE") == "disabled" {
		return []speaker.WifiNetwork{}, nil
	}

	files := s.wifiFiles.orDefaults()

	_, err = os.Stat(files.setupAPMarker)
	if err == nil {
		// The setup AP owns the radio. A live scan there takes the BCO off the AP's channel
		// (its beacons stop) and never finishes, past the UI's 8 s deadline; the Wi-Fi
		// manager scanned just before hostapd started, so answer from that.
		return cachedScan(files.scanCache), nil
	}

	const iface = "wlan0"

	// nil when iw listed nothing; empty when all it listed was older than the survey, which
	// the tables below would list again.
	networks, err := iwScan(ctx, iface, cmp.Or(s.iwScanWait, iwScanWait))
	if err == nil && networks != nil {
		return networks, nil
	}
	// What wpa_supplicant last saw is next, then the scan the Wi-Fi manager captured before
	// hostapd occupied the radio.
	if networks := supplicantScan(ctx, files); len(networks) != 0 {
		return networks, nil
	}

	return cachedScan(files.scanCache), nil
}

// supplicantScan is wpa_supplicant's last scan table, or nothing without a supplicant.
func supplicantScan(ctx context.Context, files wifiFiles) []speaker.WifiNetwork {
	client, err := wpactrl.Dial(files.wpaPath, files.wpaClientDir)
	if err != nil {
		return nil
	}
	defer client.Close()

	cctx, cancel := context.WithTimeout(ctx, wpaTimeout)
	defer cancel()

	out, err := client.Request(cctx, "SCAN_RESULTS")
	if err != nil {
		return nil
	}

	return parseScanResults(out)
}

// iwScan surveys the air and waits for the answer, about 4 s. wpa_supplicant's SCAN cannot
// serve here: it only starts one, and SCAN_RESULTS until then is an old table, which after
// a few idle minutes holds nothing but the network the speaker is on. iw waits up to wait
// for the survey's end (iwScanWait).
func iwScan(ctx context.Context, iface string, wait time.Duration) ([]speaker.WifiNetwork, error) {
	deadline := time.Now().Add(scanBusyWait)

	for {
		var stderr bytes.Buffer

		start := time.Now()
		attempt, cancel := context.WithTimeout(ctx, wait)
		cmd := exec.CommandContext(attempt, "iw", "dev", iface, "scan")
		childproc.NetTool(cmd)
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		missed := attempt.Err() != nil && ctx.Err() == nil

		cancel()

		if missed {
			out, err = exec.CommandContext(ctx, "iw", "dev", iface, "scan", "dump").Output()
		}

		if err == nil {
			// After "scan dump" start is iwScanWait old, so nearly the whole cache passes:
			// the survey's end is not known there.
			maxAge := time.Since(start) + iwSeenSlack
			found := iwNetworks(string(out))

			if len(found) == 0 {
				return nil, nil
			}

			heard := slices.DeleteFunc(found, func(n iwNetwork) bool { return n.age > maxAge && !n.joined })

			return strongestPerSSID(heard), nil
		}

		if !strings.Contains(stderr.String(), "busy") || time.Now().After(deadline) {
			return nil, fmt.Errorf("iw scan: %w", err)
		}

		select { // wpa_supplicant's own scan has the radio
		case <-ctx.Done():
			return nil, live(ctx)
		case <-time.After(scanRetryStep):
		}
	}
}

// Written by the Wi-Fi manager: the setup AP's marker, and the scan it took before
// hostapd started.
const (
	setupAPMarker = "/run/soundtap/setup-ap"
	scanCache     = "/run/soundtap-wifi-scan"
)

// wifiFiles are where the Wi-Fi state is read: wpa_supplicant's control socket for the
// station and the directory this package's client binds in, the setup AP's marker and the
// scan the Wi-Fi manager captured. Zero on the speaker; a test points them at its own.
type wifiFiles struct{ wpaPath, wpaClientDir, setupAPMarker, scanCache string }

// orDefaults is files with the speaker's own path for each one not set.
func (files wifiFiles) orDefaults() wifiFiles {
	return wifiFiles{
		wpaPath:       cmp.Or(files.wpaPath, filepath.Join(wpactrl.Dir, stationIface)),
		wpaClientDir:  cmp.Or(files.wpaClientDir, wpactrl.ClientDir),
		setupAPMarker: cmp.Or(files.setupAPMarker, setupAPMarker),
		scanCache:     cmp.Or(files.scanCache, scanCache),
	}
}

func cachedScan(path string) []speaker.WifiNetwork {
	out, err := os.ReadFile(path)
	if err != nil {
		return []speaker.WifiNetwork{} // honest empty — never fabricated networks
	}

	return parseIWScan(string(out))
}

func qualityToken(quality int) string {
	switch {
	case quality >= qualityExcellent:
		return "excellent"
	case quality >= qualityGood:
		return "good"
	case quality >= qualityFair:
		return "fair"
	default:
		return "poor"
	}
}

// iwNetwork is one BSS in the output of iw scan: secure when it has Privacy or a WPA or RSN
// element, wpa when it has one of those elements (secure without it is WEP); age is its
// "last seen" (0 without that line), joined whether the station is associated with it, which
// the kernel keeps without refreshing its "last seen" when the driver filters beacons.
type iwNetwork struct {
	ssid   string
	dbm    int
	secure bool
	wpa    bool
	joined bool
	age    time.Duration
}

func parseIWScan(out string) []speaker.WifiNetwork {
	return strongestPerSSID(iwNetworks(out))
}

// iwSecurityLine reports a line of a BSS that says the network is secured.
func iwSecurityLine(field string) bool {
	return strings.HasPrefix(field, "RSN:") || strings.HasPrefix(field, "WPA:") ||
		strings.Contains(field, "capability:") && strings.Contains(field, "Privacy")
}

func iwNetworks(out string) []iwNetwork {
	var (
		found   []iwNetwork
		current *iwNetwork
	)

	flush := func() {
		if current != nil && listedSSID(current.ssid) {
			found = append(found, *current)
		}
	}

	for line := range strings.SplitSeq(out, "\n") {
		// Only the indentation goes: SSID bytes are significant.
		field := strings.TrimLeft(strings.TrimRight(line, "\r"), " \t")
		if strings.HasPrefix(field, "BSS ") {
			flush()

			current = &iwNetwork{joined: strings.HasSuffix(field, "-- associated")}
		} else if current != nil {
			current.read(field)
		}
	}

	flush()

	return found
}

// read takes one line of the BSS.
func (n *iwNetwork) read(field string) {
	switch {
	case strings.HasPrefix(field, "SSID: "):
		n.ssid = unescapeIW(strings.TrimPrefix(field, "SSID: "))
	case strings.HasPrefix(field, "signal: "):
		value := strings.Fields(strings.TrimPrefix(field, "signal: "))
		if len(value) != 0 {
			level, _ := strconv.ParseFloat(value[0], 64)
			n.dbm = int(level)
		}
	case strings.HasPrefix(field, "last seen: ") && strings.HasSuffix(field, " ms ago"):
		// not the "last seen: 123.456s [boottime]" line newer iw prints too
		ms, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(field, "last seen: "), " ms ago"))
		if err == nil {
			n.age = time.Duration(ms) * time.Millisecond
		}
	case iwSecurityLine(field):
		n.secure = true
		n.wpa = n.wpa || strings.HasPrefix(field, "RSN:") || strings.HasPrefix(field, "WPA:")
	default: // a line this does not read
	}
}

// strongestPerSSID keeps one entry per network name, strongest first.
func strongestPerSSID(found []iwNetwork) []speaker.WifiNetwork {
	strongest := map[string]iwNetwork{}
	order := []string{}

	for _, net := range found {
		if old, ok := strongest[net.ssid]; ok && old.dbm >= net.dbm {
			continue
		}

		if _, ok := strongest[net.ssid]; !ok {
			order = append(order, net.ssid)
		}

		strongest[net.ssid] = net
	}
	// Strongest first; a BSS without a level (0 dBm: not measured) goes last.
	level := func(ssid string) int {
		if d := strongest[ssid].dbm; d < 0 {
			return d
		}

		return -1000
	}

	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(level(b), level(a)) })

	result := make([]speaker.WifiNetwork, 0, len(order))
	for _, ssid := range order {
		net := strongest[ssid]
		result = append(result, speaker.WifiNetwork{
			SSID: net.ssid, Signal: dbmToken(net.dbm), Secure: net.secure, WEP: net.secure && !net.wpa,
		})
	}

	return result
}

// unescapeIW undoes iw's SSID escaping: it prints a leading or trailing space, a
// backslash and any non-printable byte as \xNN.
func unescapeIW(text string) string {
	if !strings.Contains(text, `\x`) {
		return text
	}

	var out strings.Builder

	for index := 0; index < len(text); index++ {
		if text[index] == '\\' && index+3 < len(text) && text[index+1] == 'x' {
			v, err := strconv.ParseUint(text[index+2:index+4], 16, 8)
			if err == nil {
				out.WriteByte(byte(v))

				index += 3

				continue
			}
		}

		out.WriteByte(text[index])
	}

	return out.String()
}

// parseScanResults parses SCAN_RESULTS (wpactrl.ParseScanResults, which undoes the SSID's
// escapes) into networks, dropping hidden SSIDs and keeping the strongest per SSID.
func parseScanResults(out string) []speaker.WifiNetwork {
	seen := map[string]int{} // ssid -> index in result
	strongest := map[string]int{}

	var res []speaker.WifiNetwork

	for _, bss := range wpactrl.ParseScanResults(out) {
		ssid, dbm := bss.SSID, bss.Signal
		if !listedSSID(ssid) {
			continue // hidden network
		}

		net := speaker.WifiNetwork{
			SSID:   ssid,
			Signal: dbmToken(dbm),
			Secure: strings.Contains(bss.Flags, "WPA") || strings.Contains(bss.Flags, "WEP") ||
				strings.Contains(bss.Flags, "RSN"),
			WEP: strings.Contains(bss.Flags, "WEP") && !strings.Contains(bss.Flags, "WPA") &&
				!strings.Contains(bss.Flags, "RSN"),
		}
		if idx, ok := seen[ssid]; ok {
			if dbm > strongest[ssid] {
				res[idx], strongest[ssid] = net, dbm
			}

			continue
		}

		seen[ssid] = len(res)
		strongest[ssid] = dbm

		res = append(res, net)
	}

	slices.SortStableFunc(res, func(a, b speaker.WifiNetwork) int {
		return cmp.Compare(strongest[b.SSID], strongest[a.SSID])
	})

	return res
}

// dbmToken maps a Wi-Fi signal in dBm to the same tokens the UI expects.
func dbmToken(dbm int) string {
	if dbm < -dbmFloor || dbm >= 0 {
		return ""
	}

	return qualityToken(dbmScale * (dbm + dbmFloor)) // ~ -100dBm=0%, -50dBm=100%
}

// listedSSID reports whether a scanned network's name is one the setup can join (CheckWifi). A
// hidden network sends no name, or keeps its length and sends zero bytes (hostapd's
// ignore_broadcast_ssid=2, a mesh system's backhaul): listed, the strongest one became the setup
// page's first choice, without a name, and Connect was refused.
func listedSSID(ssid string) bool {
	return ssid != "" && len(ssid) <= maxSSIDBytes && strings.IndexFunc(ssid, controlRune) < 0
}

// controlRune is a character no network name the speaker joins may hold.
func controlRune(r rune) bool { return r < ' ' }

// CheckWifi says what is wrong with join details, in words a client can show.
func CheckWifi(ssid, security, password string) error {
	if !listedSSID(ssid) {
		return errSSIDRequired
	}

	switch security {
	case "none":
		if password != "" {
			return errOpenPassword
		}
	case "", "wpa_or_wpa2":
		if bco.IsHexPSK(password) {
			return nil
		}

		if len(password) < 8 || len(password) > 63 || strings.IndexFunc(password, controlRune) >= 0 {
			return errWPAPassword
		}
	case wifi.SecurityWEP: // ADR 0136
		if !wifi.IsWEPKey(password) {
			return errWEPKey
		}
	default:
		return fmt.Errorf("%w %q", errUnknownSecurity, security)
	}

	return nil
}

func (s *Speaker) SetWifi(ctx context.Context, ssid, security, password string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	mode := os.Getenv("SOUNDTAP_WIFI_MODE")
	if mode == "disabled" {
		return errWifiDisabled
	}

	err = CheckWifi(ssid, security, password)
	if err != nil {
		return err
	}
	// On the ST20 the radio belongs to the BCO front processor, so the join goes
	// through its supplicant. bco.Connect waits for the association and only then
	// persists it, so an error here means the speaker did not actually join — and the
	// credentials must not be recorded as current.
	if mode == wifiModeBCO {
		// Bose's BCO app, still there before SoundTap's replaces it, is driven for WPA only.
		if security == wifi.SecurityWEP {
			return errWEPStockBCO
		}

		err := bco.Connect(ctx, os.Getenv("SOUNDTAP_BCO_TTY"), ssid, password)
		if err != nil {
			return err //nolint:wrapcheck // the BCO's own words for the client, which shows them as they are.
		}

		s.lock()
		s.wifiSSID = ssid
		s.unlock()

		return nil
	}

	s.lock()
	save := s.wifiSave
	s.unlock()

	if save != nil {
		err := save(ssid, security, password)
		if err != nil {
			return err
		}
	}

	s.lock()
	s.wifiSSID = ssid
	s.unlock()

	return nil
}
