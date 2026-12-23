// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package wifi

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/wpactrl"
)

// session is one wpa_supplicant run as soundtapd configured it: the control connection,
// and the saved record behind each network id.
type session struct {
	conn     *wpactrl.Conn
	records  map[int]Record
	wrongKey bool // wpa_supplicant said a key was wrong (CTRL-EVENT-SSID-TEMP-DISABLED reason=WRONG_KEY)
	security bool // the router refused our security (status 31, 43, 45 or 72): none this station can use
	lost     bool // the event stream ended: wpa_supplicant went away
}

// askTimeout bounds one request to wpa_supplicant inside a join or a watch, so a supplicant that
// stopped answering cannot stretch a 90 s join tenfold.
const askTimeout = 3 * time.Second

// bootTraceMax is the boot trace's size at which a join adds no line: init trims a trace
// above it at boot (storage.sh rotate_boot_logs).
const bootTraceMax = 64 << 10

// The station's waits.
const (
	attachWait  = 5 * time.Second        // for wpa_supplicant's control socket to appear
	attachRetry = 100 * time.Millisecond // between tries at it
	pingTimeout = 2 * time.Second        // for wpa_supplicant to answer a watch's ping
	pingEvery   = 6                      // a watch pings every this many looks
	pingMisses  = 3                      // pings in a row without an answer: wpa_supplicant is gone
)

func (s *session) status(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	status, err := s.conn.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("wpa_supplicant status: %w", err)
	}

	return status, nil
}

func (s *session) scanResults(ctx context.Context) ([]wpactrl.BSS, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	results, err := s.conn.ScanResults(ctx)
	if err != nil {
		return nil, fmt.Errorf("wpa_supplicant scan results: %w", err)
	}

	return results, nil
}

func (s *session) close() {
	if s != nil && s.conn != nil {
		_ = s.conn.Close()
	}
}

// joinResult is how far a join got.
type joinResult struct {
	joined bool
	assoc  int // seconds to COMPLETED, -1 when never
	took   int // seconds to an address
	seen   []string
	reason string // why it failed: no_address, wrong_password, refused, timeout, not_found
	bss    int    // networks in the scan results when it failed, -1 when they could not be read
}

// supplicantConf is the configuration wpa_supplicant starts with: its control socket, and
// optional management frame protection where the radio's driver can do it (pmf=1 is turned off
// for a driver without BIP, which the WL1835's is), ADR 0136. No SAE is offered: a
// WPA2/WPA3 router joins over PSK. The networks come over the socket, so no key is ever written
// to a file.
func supplicantConf(ctrlDir string) string {
	return "ctrl_interface=" + ctrlDir + "\npmf=1\n"
}

// The settings a wpa_supplicant build may not know, each refused at most once per run
// (Manager.refused): a join goes on without them and never fails for want of one.
const (
	refusedGlobal = "pmf=1"
	refusedSHA256 = "WPA-PSK-SHA256"
	refusedWEP    = "WEP"
)

// refuse notes that this wpa_supplicant turned setting down, and logs it the first time.
func (m *Manager) refuse(setting, means string) {
	if m.refused[setting] {
		return
	}

	m.refused[setting] = true
	m.log.Warn("wpa_supplicant refused an optional setting", "setting", setting, "means", means)
}

// startSupplicant starts wpa_supplicant on the station with supplicantConf. pmf is
// optional: when wpa_supplicant does not start with it, it is started
// with the control socket alone. Only a refusal whose output names it (wpa_supplicant
// prints "Line 2: unknown global field 'pmf=1'." for a build that does not know it) is taken
// as this build's answer and kept for the run; any other failure (the interface busy, the
// ST20's network card not ready yet) leaves the next start to try the full configuration
// again, so PMF is never given up for a passing error.
func (m *Manager) startSupplicant(ctx context.Context) error {
	conf := filepath.Join(m.cfg.Paths.Tmp, "wpa_supplicant.conf")
	bare := "ctrl_interface=" + m.cfg.Paths.CtrlDir + "\n"

	run := func(body string) ([]byte, error) {
		err := os.WriteFile(conf, []byte(body), privateFileMode)
		if err != nil {
			return nil, fmt.Errorf("write %s: %w", conf, err)
		}

		return m.runCmd(ctx, "wpa_supplicant", "-B", "-P", m.pid("wpa"), "-i", m.cfg.STA, "-D", "nl80211", "-c", conf)
	}

	if m.refused[refusedGlobal] {
		_, err := run(bare)

		return err
	}

	out, err := run(supplicantConf(m.cfg.Paths.CtrlDir))
	if err == nil {
		return nil
	}

	_, bareErr := run(bare)
	if bareErr != nil {
		return err
	}

	if !refusesGlobal(out) {
		m.log.Warn("wpa_supplicant started only without pmf=1 this time", "err", err)

		return nil
	}

	m.log.Warn("wpa_supplicant did not start with pmf=1", "err", err)
	m.refuse(refusedGlobal, "no management frame protection: WPA2 networks join without it")

	return nil
}

// refusesGlobal reports whether wpa_supplicant's output names one of the optional global
// settings supplicantConf adds, as its configuration parser does for a line it turns down.
func refusesGlobal(out []byte) bool {
	text := string(out)

	return strings.Contains(text, "pmf")
}

// join starts wpa_supplicant with nets and udhcpc on wlan0 and waits for an address.
// An error means wpa_supplicant could not be run or configured at all.
func (m *Manager) join(ctx context.Context, nets []network) (*session, joinResult, error) {
	var none joinResult

	sta := m.cfg.STA
	// The interface may still be in whatever mode the setup AP left it in. Always normalise
	// the type; the down/up cycle stays out, it was what broke association on mainline.
	_, err := m.runCmd(ctx, "iw", "dev", sta, "set", "type", "managed")
	if err != nil {
		m.log.Warn("could not set the station to managed", "iface", sta, "err", err)
	}

	err = m.linkUp(ctx, sta)
	if err != nil {
		m.log.Warn("could not bring the station up", "iface", sta, "err", err)
	}

	m.keepAwake(ctx, "join")

	err = m.startSupplicant(ctx)
	if err != nil {
		return nil, none, fmt.Errorf("wpa_supplicant failed: %w", err)
	}

	sess, err := m.attach(ctx)
	if err != nil {
		return nil, none, fmt.Errorf("wpa_supplicant failed: %w", err)
	}

	err = m.configure(ctx, sess, nets)
	if err != nil {
		sess.close()

		return nil, none, fmt.Errorf("wpa_supplicant failed: %w", err)
	}

	m.log.Info("wpa_supplicant up", "ssid", nets[0].ssid, "networks", len(nets))
	// A move to another saved network needs a new address (renewLease); the first
	// connection only renews.
	m.lastSSID, m.hasLast = "", false
	m.startDHCP()

	return sess, m.waitJoin(ctx, sess, &nets[0]), nil
}

// attach connects to wpa_supplicant's control socket for wlan0, which appears once it has
// started, and subscribes to its events.
func (m *Manager) attach(ctx context.Context) (*session, error) {
	path := filepath.Join(m.cfg.Paths.CtrlDir, m.cfg.STA)
	deadline := time.Now().Add(attachWait)

	for {
		conn, err := wpactrl.Dial(path, m.cfg.Paths.CtrlClient)
		if err == nil {
			err = conn.Attach(ctx)
			if err == nil {
				return &session{
					conn: conn, records: map[int]Record{},
				}, nil
			}

			_ = conn.Close()
		}

		if time.Now().After(deadline) || !sleep(ctx, attachRetry) {
			return nil, fmt.Errorf("control socket %s: %w", path, err)
		}
	}
}

// keyMgmt is wpa_supplicant's network variable for the authentication suites.
const keyMgmt = "key_mgmt"

// The authentication suites a password network offers, most capable first (ADR 0136):
// WPA/WPA2 with PSK-SHA256, then plain WPA-PSK. A wpa_supplicant built without PSK-SHA256
// refuses the first; the network then joins over the second.
const (
	mgmtPSKSHA256 = "WPA-PSK WPA-PSK-SHA256"
	mgmtPSK       = "WPA-PSK"
)

// setSecurity sets a network's security variables in wpa_supplicant (ADR 0136). It reports
// false, without an error, for a network this build cannot join at all (WEP without
// CONFIG_WEP); a refused optional setting only narrows what the network offers.
//
//   - WEP: the static key at the index it was saved with (0 unless stock's BCO had another),
//     sent at that index, open system or shared key authentication, whichever the access
//     point takes.
//   - A password or a raw key: the PSK, then the most capable suites (offers) that
//     wpa_supplicant takes; management frame protection comes from supplicantConf's pmf=1, so
//     wpa_supplicant leaves it off for a driver that cannot do it.
//   - Neither: an open network.
func (m *Manager) setSecurity(ctx context.Context, conn *wpactrl.Conn, netID int, saved *network) (bool, error) {
	switch {
	case saved.wepHex != "":
		if m.refused[refusedWEP] {
			return false, nil
		}

		index := strconv.Itoa(saved.wepIndex)
		for _, setting := range [][2]string{
			{keyMgmt, "NONE"}, {"wep_key" + index, saved.wepHex}, {"wep_tx_keyidx", index}, {"auth_alg", "OPEN SHARED"},
		} {
			err := conn.SetNetwork(ctx, netID, setting[0], setting[1])
			if wpactrl.Refused(err) && setting[0] == "wep_key"+index {
				m.refuse(refusedWEP, "this build cannot join WEP networks")

				return false, nil
			}

			if err != nil {
				return false, fmt.Errorf("%s: %w", setting[0], err)
			}
		}

		return true, nil
	case saved.keyHex == "":
		err := conn.SetNetwork(ctx, netID, keyMgmt, "NONE")
		if err != nil {
			return false, fmt.Errorf("%s: %w", keyMgmt, err)
		}

		return true, nil
	default:
		return m.setPSK(ctx, conn, netID, saved)
	}
}

// setPSK sets a password network: its PSK, then PSK-SHA256 beside WPA-PSK where wpa_supplicant
// takes it, else WPA-PSK alone. A refused PSK-SHA256 is logged once.
func (m *Manager) setPSK(ctx context.Context, conn *wpactrl.Conn, netID int, saved *network) (bool, error) {
	err := conn.SetNetwork(ctx, netID, "psk", saved.keyHex)
	if err != nil {
		return false, fmt.Errorf("psk: %w", err)
	}

	if !m.refused[refusedSHA256] {
		err = conn.SetNetwork(ctx, netID, keyMgmt, mgmtPSKSHA256)
		if err == nil {
			return true, nil
		}

		if !wpactrl.Refused(err) {
			return false, fmt.Errorf("%s: %w", keyMgmt, err)
		}

		m.refuse(refusedSHA256, "no PSK-SHA256: WPA2 networks join without it")
	}

	err = conn.SetNetwork(ctx, netID, keyMgmt, mgmtPSK)
	if err != nil {
		return false, fmt.Errorf("%s: %w", keyMgmt, err)
	}

	return true, nil
}

// configure hands wpa_supplicant the networks: wifi.conf at the highest priority, the
// known ones below in order. The name goes as hex and the key as the 32-byte PSK in hex, so
// no quoting can go wrong; A hidden network answers only a probe that names it, and a typed
// SSID may be hidden: every network is probed for.
//
// Only a control socket that stops answering for wifi.conf's network fails the join. A
// network wpa_supplicant refuses, or one this build cannot join, is removed and the others
// still join: a missing optional feature never leaves the speaker without Wi-Fi.
func (m *Manager) configure(ctx context.Context, sess *session, nets []network) error {
	conn := sess.conn

	err := conn.RemoveAllNetworks(ctx)
	if err != nil {
		return fmt.Errorf("remove networks: %w", err)
	}

	for rank := range nets {
		err = m.addNetwork(ctx, sess, &nets[rank], rank)
		if err != nil {
			return err
		}
	}

	return nil
}

// addNetwork hands wpa_supplicant one saved network at rank's priority. Only a control socket
// that stops answering for rank 0 is an error; a network refused or this build cannot join is
// removed again and logged.
func (m *Manager) addNetwork(ctx context.Context, sess *session, saved *network, rank int) error {
	conn := sess.conn

	netID, err := conn.AddNetwork(ctx)
	if err != nil {
		return fmt.Errorf("add network: %w", err)
	}

	usable, setErr := m.setNetwork(ctx, conn, netID, saved, rank)
	if setErr != nil && rank == 0 && !wpactrl.Refused(setErr) {
		return fmt.Errorf("set network: %w", setErr)
	}

	if !usable || setErr != nil {
		if setErr != nil {
			m.log.Warn("a saved network was skipped", "rank", rank, "err", setErr)
		} else {
			m.log.Warn("a saved network was skipped: this build cannot join it", "rank", rank)
		}

		err = conn.RemoveNetwork(ctx, netID)
		if err != nil {
			return fmt.Errorf("remove network: %w", err)
		}

		return nil
	}

	sess.records[netID] = saved.rec

	err = conn.EnableNetwork(ctx, netID)
	if err != nil {
		return fmt.Errorf("enable network: %w", err)
	}

	return nil
}

// addTheRest hands wpa_supplicant, once a pass that went alone has joined (passNetworks), the
// saved networks it left out, below the one joined: without them a station whose network went
// away later never came back to another one, and sat without Wi-Fi until soundtapd restarted.
//
// It holds m.saved from the read to the last network loaded: a forget in between (EditSaved)
// found the network not loaded yet, removed nothing, and it was loaded after all.
func (m *Manager) addTheRest(ctx context.Context, sess *session, confPath string, conf Record, joined []network) {
	m.saved.Lock()
	defer m.saved.Unlock()

	all, err := networks(confPath, conf)
	if err != nil {
		return
	}

	if m.afterSavedRead != nil {
		m.afterSavedRead()
	}

	rank := len(joined)

	for i := range all {
		if slices.ContainsFunc(joined, func(n network) bool { return n.rec.SSIDB64 == all[i].rec.SSIDB64 }) {
			continue
		}

		err = m.addNetwork(ctx, sess, &all[i], rank)
		if err != nil {
			m.log.Warn("a saved network was not loaded after the join", "err", err)

			return
		}

		rank++
	}
}

// EditSaved runs edit, a change to the saved networks (a forget: the files, then the networks
// loaded in wpa_supplicant), while no join reads or loads them (rememberJoined, addTheRest).
func (m *Manager) EditSaved(edit func()) {
	m.saved.Lock()
	defer m.saved.Unlock()

	edit()
}

// setNetwork sets one network's name, probe and priority, then its security.
func (m *Manager) setNetwork(
	ctx context.Context, conn *wpactrl.Conn, netID int, saved *network, rank int,
) (bool, error) {
	for _, setting := range [][2]string{
		{"ssid", hex.EncodeToString([]byte(saved.ssid))},
		{"scan_ssid", "1"},
		{"priority", strconv.Itoa(KnownMax + 1 - rank)},
	} {
		err := conn.SetNetwork(ctx, netID, setting[0], setting[1])
		if err != nil {
			return false, fmt.Errorf("%s: %w", setting[0], err)
		}
	}

	return m.setSecurity(ctx, conn, netID, saved)
}

// bssMatches reports whether a scanned BSS is saved's network: its SSID, with the security it
// was saved with, as wpa_supplicant's flags show it. An open BSS never matches a WEP or WPA
// network, nor a protected one an open network; a WPA network matches over PSK only: a WPA3-only
// network (SAE without PSK) never matches.
func bssMatches(b wpactrl.BSS, saved *network) bool {
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(b.Flags, w) })
	}

	if b.SSID != saved.ssid {
		return false
	}

	switch saved.rec.security() {
	case SecurityWEP:
		return has("WEP") && !has("WPA", "RSN")
	case secPSK:
		return has("PSK")
	default:
		return !has("WEP", "WPA", "RSN")
	}
}

// startDHCP starts udhcpc on wlan0 in the background. No -q: udhcpc stays and renews the
// lease; with -q it exited once bound, and when the lease ran out the router could hand the
// address to another host (ADR 0063). -A 3: discovery often starts before the join
// completes, and busybox then waits 20 s before it tries again. -O ntpsrv keeps the lease's
// NTP servers for clock.sh; the hostname lets the router list the speaker by name.
func (m *Manager) startDHCP() {
	args := udhcpcArgs(m.cfg.STA, m.pid("udhcpc"), m.cfg.Hostname())

	_, _, err := m.cfg.Sys.Start("udhcpc", args...)
	if err != nil {
		m.log.Warn("dhcp not started", "iface", m.cfg.STA, "err", err)

		return
	}

	m.log.Info("dhcp requested", "iface", m.cfg.STA)
}

func udhcpcArgs(iface, pidfile, hostname string) []string {
	return []string{"-i", iface, "-p", pidfile, "-b", "-A", "3", "-O", "ntpsrv", "-x", "hostname:" + hostname}
}

// waitJoin waits Timing.Join for an address and logs each wpa_state change with the scan
// results seen so far: on the ST20 a slow join finished in the same second as the BCO's LAN
// link came up, and this splits it into scan, association and DHCP.
func (m *Manager) waitJoin(ctx context.Context, sess *session, saved *network) joinResult {
	res := joinResult{assoc: -1, bss: -1}
	state := ""
	// The window is wall-clock time: a poll can take seconds when wpa_supplicant waits on the
	// ST20's BCO driver, and 90 polls then stretched "90 s" of "Connecting" to minutes.
	start := time.Now()
	polls := max(int(m.cfg.Timing.Join/m.cfg.Timing.Poll), 1)

	secs := func(int) int { return int(time.Since(start) / time.Second) }

	for poll := range polls {
		if poll > 0 && time.Since(start) >= m.cfg.Timing.Join {
			break
		}

		if m.cfg.Sys.HasIPv4(m.cfg.STA) {
			res.joined, res.took = true, secs(poll)

			return res
		}

		st, err := sess.status(ctx)
		if err == nil && st["wpa_state"] != state {
			state = st["wpa_state"]
			res.seen = append(res.seen, state)

			found := 0

			bss, err := sess.scanResults(ctx)
			if err == nil {
				found = len(bss)
			}

			m.log.Info("wpa_state", "state", state, "after_s", secs(poll), "scan_results", found)
		}

		if res.assoc < 0 && state == stateCompleted {
			res.assoc = secs(poll)
			m.log.Info("associated", "after_s", res.assoc)
		}

		if !m.events(ctx, sess, m.cfg.Timing.Poll) {
			return res
		}
	}

	if res.joined = m.cfg.Sys.HasIPv4(m.cfg.STA); res.joined {
		res.took = secs(polls)

		return res
	}

	res.reason = m.failReason(ctx, sess, res.seen, saved)

	bss, err := sess.scanResults(ctx)
	if err == nil {
		res.bss = len(bss)
	}

	return res
}

// failReason is joinFailure, except that a network this speaker cannot join for lack of PMF says
// so, and a WPA3-only one has its own reason.
func (m *Manager) failReason(ctx context.Context, sess *session, seen []string, saved *network) string {
	reason := joinFailure(ctx, sess, seen, saved.ssid)
	if reason == noAddress {
		return reason
	}

	if wpa3Only(ctx, sess, saved) {
		return "wpa3_required"
	}

	if m.pmfRequired(ctx, sess, saved) {
		return "pmf_required"
	}

	return reason
}

const noAddress = "no_address"

// joinFailure says why a join failed from the furthest wpa_state it reached. A wrong WPA
// passphrase stalls in the 4-way handshake while the router repeats its first message, and
// wpa_supplicant also reports it outright.
func joinFailure(ctx context.Context, sess *session, seen []string, ssid string) string {
	has := func(states ...string) bool {
		return slices.ContainsFunc(seen, func(st string) bool { return slices.Contains(states, st) })
	}
	switch {
	case has(stateCompleted):
		return noAddress
	case sess.wrongKey || has("4WAY_HANDSHAKE", "GROUP_HANDSHAKE"):
		return "wrong_password"
	case sess.security || has("AUTHENTICATING", "ASSOCIATING", "ASSOCIATED"):
		return "refused"
	default:
		// Never got that far: is the network there at all?
	}

	bss, err := sess.scanResults(ctx)
	if err == nil {
		for _, b := range bss {
			if b.SSID == ssid {
				return "timeout"
			}
		}
	}

	return "not_found"
}

// events handles wpa_supplicant's events for d. It reports false when ctx ended.
func (m *Manager) events(ctx context.Context, sess *session, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return true
		case event, ok := <-sess.conn.Events():
			if !ok {
				if !sess.lost {
					sess.lost = true

					m.log.Warn("wpa_supplicant's event stream ended")
				}
				// Nothing more will come; wait out the rest of d.
				select {
				case <-ctx.Done():
					return false
				case <-timer.C:
					return true
				}
			}

			m.event(ctx, sess, event)
		}
	}
}

func (m *Manager) event(ctx context.Context, sess *session, event wpactrl.Event) {
	switch event.Name {
	case "CTRL-EVENT-CONNECTED":
		m.keepAwake(ctx, "associated")
		m.renewLease(ctx, sess)
	case "CTRL-EVENT-SSID-TEMP-DISABLED":
		if reason, _ := event.Field("reason"); reason == "WRONG_KEY" {
			sess.wrongKey = true

			m.log.Info("wpa_supplicant reports a wrong key")
		}
	case "CTRL-EVENT-DISCONNECTED":
		m.log.Info("wifi disconnected")
	case "CTRL-EVENT-ASSOC-REJECT":
		// The router's IEEE 802.11 status code. On the ST20 the BCO reports its own join
		// failures this way too: 15 when the 4-way handshake did not complete (with handshake
		// offload wpa_supplicant never sees WRONG_KEY), 43 when the network offers only security
		// it cannot join (an enterprise network, or one whose security its profile does not have).
		code, _ := event.Field("status_code")
		m.log.Info("association refused", "status_code", code)

		switch code {
		case "15":
			sess.wrongKey = true
		case "31", "43", "45", "72":
			sess.security = true
		default:
			// Another refusal: the furthest wpa_state decides.
		}
	default:
		// Not one the manager acts on.
	}
}

// renewLease keeps the address right when wpa_supplicant moves to another saved network on
// its own, when the current one goes away: udhcpc would keep the old network's address
// until its lease ran out. On a connection to another SSID udhcpc drops the address and
// asks again; the same SSID (a router back after a power cut, a roam between access points)
// only renews, so nothing playing is cut off.
func (m *Manager) renewLease(ctx context.Context, sess *session) {
	pid := readPid(m.pid("udhcpc"))
	if pid == 0 {
		return // udhcpc not started yet: it asks on its own
	}

	st, err := sess.status(ctx)
	if err != nil {
		return
	}

	ssid := st["ssid"]
	if m.hasLast && m.lastSSID != ssid {
		m.log.Info("joined another network; asking for a new address", "ssid", ssid)
		_ = m.cfg.Sys.Signal(pid, syscall.SIGUSR2) // release: the old network's address is no use here
		sleep(ctx, m.cfg.Timing.Release)           // let udhcpc finish the release before it is asked again
	}

	m.lastSSID, m.hasLast = ssid, true
	_ = m.cfg.Sys.Signal(pid, syscall.SIGUSR1) // renew, or a new discover after the release
}

// joined is what follows an address: the markers, the network to the front of the known
// list, wifi.conf.good, the boot trace and the clock.
func (m *Manager) joined(ctx context.Context, sess *session, confPath string, conf Record, res *joinResult) {
	touch(m.state("network-ready"))

	good := confPath + ".good"
	// New settings that joined; the fallback pass has wifi.conf equal to .good and keeps
	// the notice.
	if !sameFile(confPath, good) {
		remove(m.state("wifi-fallback-reason"))
	}

	remove(m.state("wifi-join-failed"))
	m.tries, m.triedOthers, m.setupMarker = 0, false, ""
	m.problem("")
	m.log.Info("dhcp ok", "iface", m.cfg.STA, "after_s", res.took)
	m.logDomain(ctx)
	m.rememberJoined(ctx, sess, confPath, conf)
	// The log lives in RAM; the split goes to flash next to the boot's "network up after"
	// mark, so a slow join can still be read after the next reboot.
	seconds := func(n int) string {
		if n < 0 {
			return "?"
		}

		return strconv.Itoa(n)
	}

	appendBootTrace(m.cfg.Paths.BootLog, fmt.Sprintf("%s wifi: associated after %ss, address after %ss\n",
		time.Now().Format(time.UnixDate), seconds(res.assoc), seconds(res.took)))

	if m.cfg.Joined != nil {
		m.cfg.Joined()
	}
}

// appendBootTrace adds line to the boot trace on flash. Init trims the trace only at boot, and
// a network that drops and comes back adds a line each time: over weeks of uptime that would
// fill the flash the settings live on. Once the trace reaches bootTraceMax, a join's line is
// dropped until the next boot's trim.
func appendBootTrace(path, line string) {
	info, err := os.Stat(path)
	if err == nil && info.Size() >= bootTraceMax {
		return
	}

	trace, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, privateFileMode)
	if err != nil {
		return // no flash: the RAM log has the join
	}

	_, _ = trace.WriteString(line)
	_ = trace.Close()
}

// powerSaveState is what `iw dev <sta> get power_save` says.
type powerSaveState int

const (
	powerSaveUnknown powerSaveState = iota // no answer: the driver has no power save (the ST20's BCO)
	powerSaveOff
	powerSaveOn
)

// parsePowerSave reads `iw dev <sta> get power_save`: "Power save: on" or "Power save: off".
func parsePowerSave(out []byte) powerSaveState {
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "power save") {
			continue
		}

		switch strings.ToLower(strings.TrimSpace(value)) {
		case "off":
			return powerSaveOff
		case "on":
			return powerSaveOn
		default:
			return powerSaveUnknown
		}
	}

	return powerSaveUnknown
}

// keepAwakeTries is how often keepAwake sets power save off before it warns that it stays on.
const keepAwakeTries = 2

// keepAwake turns the station's power save off and reads it back: before the join and again on
// every association (when says which). With power save on, the wl18xx wakes only for its DTIM
// beacon, so a sparse frame to the speaker waits for it: pings averaged 68 ms (up to 246 ms)
// against 15 ms with it off, and an mDNS query waits the same way although avahi answers the
// speaker's unique A and AAAA records at once. Set once before wpa_supplicant started, never read
// back and with a failure only a debug line, a station that came out of an association in power
// save stayed there unseen. An "on" gets a second try; one that stays on is a warning. The ST20's
// BCO has no power save and refuses both requests: that stays a debug line.
func (m *Manager) keepAwake(ctx context.Context, when string) {
	sta := m.cfg.STA

	for try := 1; ; try++ {
		_, setErr := m.runCmd(ctx, "iw", "dev", sta, "set", "power_save", "off")
		out, getErr := m.runCmd(ctx, "iw", "dev", sta, "get", "power_save")

		switch state := parsePowerSave(out); {
		case state == powerSaveOff:
			return
		case state == powerSaveOn && try < keepAwakeTries:
			continue
		case state == powerSaveOn:
			m.log.Warn("Wi-Fi power save stays on: frames to the speaker wait for its DTIM wake",
				"iface", sta, "when", when, "err", setErr)

			return
		default:
			m.log.Debug("power save left as it was", "iface", sta, "when", when, "set_err", setErr, "get_err", getErr)

			return
		}
	}
}

// rememberJoined puts the network that joined at the front of wifi.conf.known (the newest
// KnownMax are kept), when wpa_supplicant picked another than wifi.conf makes it wifi.conf, and
// keeps wifi.conf as wifi.conf.good. It holds m.saved, so a forget or a save (EditSaved) is not
// written back. A network saved since this pass read wifi.conf (conf) stays: the restart that
// follows the save joins it. Taking the joined network over it lost the owner's new choice, and
// copying it to wifi.conf.good made settings that never joined the ones to fall back to.
func (m *Manager) rememberJoined(ctx context.Context, sess *session, confPath string, conf Record) {
	m.saved.Lock()
	defer m.saved.Unlock()

	rec := conf

	st, err := sess.status(ctx)
	if err == nil {
		netID, idErr := strconv.Atoi(st["id"])
		if idErr == nil {
			if r, ok := sess.records[netID]; ok {
				rec = r
			}
		}
	}

	err = Remember(confPath+".known", rec)
	if err != nil {
		m.log.Warn("could not remember the network", "err", err)
	}

	if now, _ := os.ReadFile(confPath); ParseConf(now) != conf {
		m.log.Info("a network was saved during the join; it is joined next")

		return
	}

	if rec.SSIDB64 != conf.SSIDB64 {
		err := WriteConf(confPath, rec)
		if err != nil {
			m.log.Warn("could not keep the joined network", "err", err)

			return
		}

		m.log.Info("joined a saved network instead of wifi.conf")
	}

	if good := confPath + ".good"; !sameFile(confPath, good) {
		err := copyFile(confPath, good)
		if err != nil {
			m.log.Warn("could not keep the working network", "err", err)
		}
	}
}

// watch supervises a station until ctx ends or wpa_supplicant is gone: it renews the lease
// on a network change and, for a station still waiting (no AP mode), runs onAddress once the
// address comes; nil for a station that is joined. It reports whether wpa_supplicant went
// away, or a joined station has had no link for Timing.ShortPause (linkLost), so the caller
// starts over. That follows the supplicant's own end or the lost link, never an unanswered
// gateway.
func (m *Manager) watch(ctx context.Context, sess *session, onAddress func()) bool {
	misses := 0
	downSince, noAddrSince := time.Time{}, time.Time{}

	for look := 1; ; look++ {
		if !m.events(ctx, sess, m.cfg.Timing.Watch) {
			return false
		}
		// A datagram socket has no end of stream: a supplicant that went away shows only
		// as requests without an answer. One slow answer, during a scan say, is not that.
		if look%pingEvery == 0 {
			pctx, cancel := context.WithTimeout(ctx, pingTimeout)
			answered := sess.conn.Ping(pctx)

			cancel()

			switch {
			case answered:
				misses = 0
			case ctx.Err() == nil:
				misses++
				if misses >= pingMisses {
					sess.lost = true

					m.log.Warn("wpa_supplicant no longer answers", "pings", misses)
				}
			default:
				// ctx ended during the ping: the loop's next look returns.
			}
		}

		if sess.lost {
			return ctx.Err() == nil
		}

		if onAddress == nil && m.stationGone(ctx, sess, &downSince, &noAddrSince) {
			return ctx.Err() == nil
		}

		if onAddress != nil && m.cfg.Sys.HasIPv4(m.cfg.STA) {
			onAddress()

			onAddress = nil
		}
	}
}

const stateCompleted = "COMPLETED"

// linkLost reports a joined station that has been without a link for Timing.ShortPause:
// wpa_supplicant alone would scan for a vanished network for ever and the setup AP never open.
// downSince is when the link went, zero while it is up.
func (m *Manager) linkLost(ctx context.Context, sess *session, downSince *time.Time) bool {
	st, err := sess.status(ctx)

	switch {
	case err != nil:
		return false
	case st["wpa_state"] == stateCompleted:
		*downSince = time.Time{}

		return false
	case downSince.IsZero():
		*downSince = time.Now()

		return false
	case time.Since(*downSince) < m.cfg.Timing.ShortPause:
		return false
	default:
		m.log.Warn("wifi link lost; starting over", "after", time.Since(*downSince).Round(time.Second))

		return true
	}
}

// stationGone reports a joined station that lost its link (linkLost) or its address (addressLost).
func (m *Manager) stationGone(ctx context.Context, sess *session, down, noAddr *time.Time) bool {
	return m.linkLost(ctx, sess, down) || m.addressLost(noAddr)
}

// addressLost reports a joined station that has held no IPv4 address for Timing.Join while
// wpa_supplicant says the link is up: the router's DHCP server stopped answering after a
// power cut, or udhcpc died. Starting over gives it a join with its own window, and then the
// other saved networks or the setup AP. since is when the address went, zero while it is there.
func (m *Manager) addressLost(since *time.Time) bool {
	switch {
	case m.cfg.Sys.HasIPv4(m.cfg.STA):
		*since = time.Time{}

		return false
	case since.IsZero():
		*since = time.Now()

		return false
	case time.Since(*since) < m.cfg.Timing.Join:
		return false
	default:
		m.log.Warn("wifi has no address; starting over", "after", time.Since(*since).Round(time.Second))

		return true
	}
}

const pmfDiagnosticTimeout = 2 * time.Second

// pmfRequired checks the cached scan only when the radio explicitly lists its ciphers.
//
//nolint:lll,nlreturn,wsl_v5 // Checks kernel and supplicant output conservatively.
func (m *Manager) pmfRequired(ctx context.Context, sess *session, saved *network) bool {
	if saved.rec.security() != secPSK {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, pmfDiagnosticTimeout)
	defer cancel()
	phy, err := m.cfg.Sys.Run(ctx, "iw", "phy")
	if err != nil {
		return false
	}
	text := string(phy)
	if !strings.Contains(text, "Supported Ciphers:") || strings.Contains(text, "00-0f-ac:6") || strings.Contains(text, "00-0f-ac:11") || strings.Contains(text, "00-0f-ac:12") || strings.Contains(text, "00-0f-ac:13") {
		return false
	}
	bss, err := sess.scanResults(ctx)
	if err != nil {
		return false
	}
	found := false
	for _, b := range bss {
		if !bssMatches(b, saved) {
			continue
		}
		found = true
		detail, err := sess.conn.Request(ctx, "BSS "+b.BSSID)
		if err != nil || !rsnRequiresPMF(wpactrl.ParseKV(detail)["ie"]) {
			return false
		}
	}
	return found
}

// wpa3Only reports whether the network's name is in the scan only as WPA3 (SAE without PSK).
// This speaker offers no SAE, so such a network is reported as wpa3_required.
func wpa3Only(ctx context.Context, sess *session, saved *network) bool {
	if saved.rec.security() != secPSK {
		return false
	}

	ctx, cancel := context.WithTimeout(ctx, pmfDiagnosticTimeout)
	defer cancel()

	bss, err := sess.scanResults(ctx)
	if err != nil {
		return false
	}

	sae := false

	for _, res := range bss {
		if res.SSID != saved.ssid {
			continue
		}

		if strings.Contains(res.Flags, "PSK") {
			return false
		}

		sae = sae || strings.Contains(res.Flags, "SAE")
	}

	return sae
}

// rsnRequiresPMF reads the MFPR bit in an RSN information element.
//
//nolint:mnd,nlreturn,varnamelen,wsl_v5 // RSN fields use fixed IEEE 802.11 offsets.
func rsnRequiresPMF(encoded string) bool {
	data, err := hex.DecodeString(encoded)
	if err != nil {
		return false
	}
	for len(data) >= 2 {
		id, n := data[0], int(data[1])
		if len(data) < n+2 {
			return false
		}
		e := data[2 : n+2]
		data = data[n+2:]
		if id != 48 {
			continue
		}
		if len(e) < 8 || e[0] != 1 || e[1] != 0 {
			return false
		}
		pos := 6
		for range 2 {
			if pos+2 > len(e) {
				return false
			}
			count := int(e[pos]) | int(e[pos+1])<<8
			pos += 2 + count*4
			if pos > len(e) {
				return false
			}
		}
		return pos+2 <= len(e) && e[pos]&0x40 != 0
	}
	return false
}
