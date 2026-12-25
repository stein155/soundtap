// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package wifi brings up the speaker's Wi-Fi: it joins the saved networks through
// wpa_supplicant's control socket, falls back to the network that last worked, and opens
// the setup access point with hostapd when nothing joins (ADR 0063, ADR 0115).
//
// It runs inside soundtapd. wpa_supplicant, hostapd, udhcpc, udhcpd and dnsd are daemons
// that outlive a soundtapd restart, so a crash of the daemon does not take the speaker off
// the network: the next soundtapd finds them by their pid files and keeps them.
package wifi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/wpactrl"
)

// Sys is what the manager does to the box. A test records it.
type Sys interface {
	// Run runs a command to its end and returns its combined output.
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	// Start starts a command that keeps running, in its own process group, and returns
	// its pid; exited closes when it ends.
	Start(name string, args ...string) (pid int, exited <-chan struct{}, err error)
	// Signal sends sig to pid; 0 asks whether pid lives.
	Signal(pid int, sig syscall.Signal) error
	// HasIPv4 reports whether iface holds an IPv4 address.
	HasIPv4(iface string) bool
	// Find pins pid when it is this instance of the daemon name (arg among its arguments), for
	// stopDaemon: os.ErrProcessDone when it has ended, errNotDaemon when its pid is another
	// process's by now, another error when it could not be pinned.
	Find(pid int, name, arg string) (Proc, error)
}

// Proc is one process Sys.Find pinned: its signals reach that process, never another that
// gets its pid after it ended.
type Proc interface {
	// Signal sends sig; 0 asks whether it lives. An error once it has ended.
	Signal(sig syscall.Signal) error
	// Release lets go of the process.
	Release()
}

// Paths is where the manager reads and writes. A test points them into a temp tree.
type Paths struct {
	State      string // /run/soundtap: the markers soundtapd's other parts and the boot read
	CtrlClient string // where this manager binds its wpa_supplicant client sockets: wpactrl.ClientDir
	Pid        string // /run: the daemons' pid files
	Tmp        string // /tmp: hostapd.conf (docs/hardware/hardware-test.md reads it), udhcpd.conf, dnsd.conf
	CtrlDir    string // wpa_supplicant's ctrl_interface
	ScanCache  string // the setup AP's scan, for the setup page
	SysNet     string // /sys/class/net
	SysPhy     string // /sys/class/ieee80211
	ProcMTD    string
	Dev        string
	Cmdline    string
	Firmware   string // /lib/firmware/ti-connectivity
	BootLog    string // the boot trace on /mnt/nv
	LanAllow   string // the production filter's subnet helper
	IPv6Conf   string // /proc/sys/net/ipv6/conf: the setup AP takes no router advertisements
}

// DefaultPaths are the speaker's.
func DefaultPaths() Paths {
	return Paths{
		State:      "/run/soundtap",
		CtrlClient: wpactrl.ClientDir,
		Pid:        "/run",
		Tmp:        "/tmp",
		CtrlDir:    "/var/run/wpa_supplicant",
		ScanCache:  "/run/soundtap-wifi-scan",
		SysNet:     "/sys/class/net",
		SysPhy:     "/sys/class/ieee80211",
		ProcMTD:    "/proc/mtd",
		Dev:        "/dev",
		Cmdline:    "/proc/cmdline",
		Firmware:   "/lib/firmware/ti-connectivity",
		BootLog:    "/mnt/nv/soundtap-boot.log",
		LanAllow:   "/opt/soundtap/lan-allow.sh",
		IPv6Conf:   "/proc/sys/net/ipv6/conf",
	}
}

// Timing holds every wait. Tests shorten them.
type Timing struct {
	Iface      time.Duration // for wlan0 to appear
	Join       time.Duration // for an address after wpa_supplicant starts
	Poll       time.Duration // between looks at the join
	Ready      time.Duration // for soundtapd's listener before the AP hands out leases
	Settle     time.Duration // for a daemon started in the background to die if it will
	Scan       time.Duration // one setup scan
	ScanRetry  time.Duration // between setup scans
	ShortPause time.Duration // AP before the next try, router not there yet
	LongPause  time.Duration // AP before the next try otherwise
	Hold       time.Duration // the longest a device on the AP holds the next try off
	Release    time.Duration // between a DHCP release and the renew after a network change
	Watch      time.Duration // between looks at a joined station
	Gone       time.Duration // for a stopped daemon to exit
	APWatch    time.Duration // between looks at the setup AP's state, for the log and the ST20's verdict (0: none)
}

// The speaker's waits (DefaultTiming).
const (
	defaultIfaceWait  = 20 * time.Second
	defaultJoinWait   = 90 * time.Second
	defaultScanWait   = 15 * time.Second
	defaultScanRetry  = 2 * time.Second
	defaultLongPause  = 5 * time.Minute
	defaultHold       = 30 * time.Minute
	defaultWatchEvery = 5 * time.Second
	defaultGoneWait   = 3 * time.Second
	defaultAPWatch    = 10 * time.Second
)

// DefaultTiming is the speaker's. The join window is 90 s, not 45: the ST20's BCO join
// took 10-50 s (2026-10-27), and a join past the window dropped the speaker onto the setup
// AP for 5 minutes.
func DefaultTiming() Timing {
	return Timing{
		Iface: defaultIfaceWait, Join: defaultJoinWait, Poll: time.Second, Ready: time.Minute,
		Settle: time.Second, Scan: defaultScanWait, ScanRetry: defaultScanRetry,
		ShortPause: time.Minute, LongPause: defaultLongPause, Hold: defaultHold,
		Release: time.Second, Watch: defaultWatchEvery, Gone: defaultGoneWait, APWatch: defaultAPWatch,
	}
}

// The modes of the files the manager writes: private ones hold keys or configuration,
// public ones are markers and caches other parts read.
const (
	privateFileMode = 0o600
	publicFileMode  = 0o644
	publicDirMode   = 0o755
)

// pidPoll is how often a stopped daemon is looked at until it is gone.
const pidPoll = 20 * time.Millisecond

// errBootContract is wlan0 never appearing: the radio's driver did not probe.
var errBootContract = errors.New("BOOT CONTRACT FAILURE")

// errExitedAtOnce is a daemon gone again before Timing.Settle.
var errExitedAtOnce = errors.New("exited at once")

// Config wires a Manager.
type Config struct {
	Conf     string // /mnt/nv/wifi.conf
	Baked    string // /etc/soundtap-wifi.conf: read when Conf is missing
	STA, AP  string // wlan0, wlan1
	Variant  string // binky, spotty, …; from the kernel command line when empty
	Paths    Paths
	Timing   Timing
	Sys      Sys
	Hostname func() string
	// SetupSSID is the name the setup AP carries: the speaker's published name.
	SetupSSID func() string
	// Ready reports soundtapd's listener up; the AP hands out no lease before.
	Ready func() bool
	// Joined runs after a join gave an address: the clock sync.
	Joined func()
	// Problem reports what keeps Wi-Fi from working, "" once it works.
	Problem func(string)
	// RegulatoryProblem reports a Wi-Fi regulatory warning independently of connectivity.
	RegulatoryProblem func(string)
	// RadioBusy reports a firmware flash of the radio's own processor (the ST20's BCO): its
	// interface is gone for minutes, which is no probe failure.
	RadioBusy func() bool
	// RadioHeard reports what the radio hears where the LAN cannot tell: false for a join
	// whose scan found no network at all, true for one that found any. On the ST20 the LAN
	// watch power-cycles a BCO that stays deaf (bco.ReportRadio); nil reports nothing.
	RadioHeard func(heard bool)
	Log        *slog.Logger
}

type kind int

const (
	kindBoot    kind = iota // keep what a previous soundtapd left running, else bring up
	kindRestart             // read wifi.conf again and join
	kindSetup               // the setup AP, keeping the saved network
)

// Manager owns the speaker's Wi-Fi for as long as Run runs.
type Manager struct {
	cfg     Config
	log     *slog.Logger
	mu      sync.Mutex
	pending *kind
	// saved is held while the saved networks are read and loaded after a join, or changed
	// from outside (EditSaved).
	saved sync.Mutex
	wake  chan struct{}

	// Owned by Run's transitions, one at a time.
	reg      Regulatory
	regDone  bool
	variant  string
	tries    int
	apGen    atomic.Uint64 // one more per setup AP opened: an older AP's watch ends
	lastSSID string
	hasLast  bool
	refused  map[string]bool // optional wpa_supplicant settings this build turned down
	// others are the saved networks in range the next pass joins instead of wifi.conf's, which
	// failed; triedOthers says that pass ran since the last join or setup AP, so it runs once.
	others      []network
	triedOthers bool
	// setupMarker is SetupAPForSetup from the time an AP was up for setup until a join
	// works: the AP that follows a failed join is then for setup too, so a password mistyped
	// while setting up is corrected from the phone without the hold.
	setupMarker string
	// noIface says the missing interface was reported, so that it is cleared when it is back.
	noIface bool
	// afterSavedRead runs in addTheRest between its read of the saved networks and loading
	// them: a test's way into that window, nil on the speaker.
	afterSavedRead func()
}

// New returns a Manager; Run starts it.
//
//nolint:gocritic // hugeParam: cmd/soundtapd builds the Config by value; a pointer changes the API it uses
func New(cfg Config) *Manager {
	var noPaths Paths
	if cfg.Paths == noPaths {
		cfg.Paths = DefaultPaths()
	}

	var noTiming Timing
	if cfg.Timing == noTiming {
		cfg.Timing = DefaultTiming()
	}

	if cfg.STA == "" {
		cfg.STA = "wlan0"
	}

	if cfg.AP == "" {
		cfg.AP = "wlan1"
	}

	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}

	if cfg.Hostname == nil {
		cfg.Hostname = func() string {
			h, _ := os.Hostname()

			return h
		}
	}

	return &Manager{
		cfg:     cfg,
		log:     cfg.Log,
		wake:    make(chan struct{}, 1),
		reg:     normalise("", ""),
		refused: map[string]bool{},
	}
}

// Restart reads wifi.conf again and joins, or opens the setup AP when there is nothing to
// join. A transition still running is cut short: the new one starts from a clean slate.
func (m *Manager) Restart() { m.request(kindRestart) }

// OpenSetup opens the setup AP and keeps the saved network: wifi.conf stays as it is, so a
// power cycle, or nobody on the AP for the retry pause, goes back to that network.
func (m *Manager) OpenSetup() { m.request(kindSetup) }

// Run brings Wi-Fi up and handles requests until ctx ends. The daemons stay when it
// returns: soundtapd stopping does not take the network.
func (m *Manager) Run(ctx context.Context) {
	if m.cfg.Variant != "" {
		m.variant = m.cfg.Variant
	} else {
		m.variant = variant(m.cfg.Paths.Cmdline)
	}

	cancel := context.CancelFunc(func() {})
	done := make(chan struct{})
	close(done)

	start := func(next kind) {
		cancel()
		<-done

		tctx, c := context.WithCancel(ctx)
		cancel, done = c, make(chan struct{})
		d := done

		safego.Go("wifi-transition", func() {
			defer close(d)

			m.transition(tctx, next)
		})
	}
	start(kindBoot)

	for {
		select {
		case <-ctx.Done():
			cancel()
			<-done

			return
		case <-m.wake:
			if next, ok := m.take(); ok {
				start(next)
			}
		}
	}
}

func (m *Manager) request(want kind) {
	m.mu.Lock()
	m.pending = &want
	m.mu.Unlock()

	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) take() (kind, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.pending == nil {
		return 0, false
	}

	next := *m.pending
	m.pending = nil

	return next, true
}

func (m *Manager) transition(ctx context.Context, want kind) {
	m.others, m.triedOthers = nil, false

	if want == kindBoot {
		adopted := m.adopt(ctx)
		if adopted == adoptKept {
			return
		}
		// Kept the setup AP until its retry: join. Nothing kept: bring up as asked.
		if adopted == adoptRetry {
			want = kindRestart
		}
	}
	// Only the first pass opens the setup AP when asked; the passes after it join.
	pass := want
	for ctx.Err() == nil {
		again, err := m.bringUp(ctx, pass)
		pass = kindRestart

		if err != nil && ctx.Err() == nil {
			m.log.Error("wifi", "err", err)
			m.problem(err.Error())
		}

		if !again {
			return
		}
	}
}

// radioHeard passes a verdict on the radio to Config.RadioHeard.
func (m *Manager) radioHeard(heard bool) {
	if m.cfg.RadioHeard != nil {
		m.cfg.RadioHeard(heard)
	}
}

func (m *Manager) problem(s string) {
	if m.cfg.Problem != nil {
		m.cfg.Problem(s)
	}
}

type adoption int

const (
	adoptNone  adoption = iota // nothing kept: bring up
	adoptKept                  // kept and supervised until ctx ended
	adoptRetry                 // kept the setup AP until its retry, or a kept station lost wpa_supplicant: bring up
)

// adoptStation keeps a station a previous soundtapd left joined, and supervises it until ctx
// ends (adoptKept) or its wpa_supplicant goes away (adoptRetry). It reports false when there
// is no joined station to keep.
func (m *Manager) adoptStation(ctx context.Context) (adoption, bool) {
	sess, err := m.attach(ctx)
	if err != nil {
		return adoptNone, false
	}

	status, err := sess.status(ctx)
	if err != nil || status["wpa_state"] != stateCompleted {
		sess.close()

		return adoptNone, false
	}

	m.log.Info("wifi already joined; keeping it", "ssid", status["ssid"])
	m.keepAwake(ctx, "adopted")
	m.lastSSID, m.hasLast = status["ssid"], true
	m.ensureRegulatory(ctx)
	m.logDomain(ctx)
	m.problem("")

	// Closed on either way out: a transition cut short (a Wi-Fi restart, the setup AP) left
	// its socket, reader and client socket file behind until soundtapd ended.
	lost := m.watch(ctx, sess, nil)
	sess.close()

	if lost {
		// wpa_supplicant went away: bring it up again.
		return adoptRetry, true
	}

	return adoptKept, true
}

// adopt keeps what a previous soundtapd left running: a joined station, or the setup AP.
// At boot nothing runs and it returns at once.
func (m *Manager) adopt(ctx context.Context) adoption {
	if m.alive(m.pid("wpa")) && m.cfg.Sys.HasIPv4(m.cfg.STA) {
		if adopted, ok := m.adoptStation(ctx); ok {
			return adopted
		}
	}

	if m.alive(m.pid("hostapd")) && exists(m.state("setup-ap")) && exists(m.state("network-ready")) {
		m.log.Info("setup AP already up; keeping it")
		m.watchAP(ctx, time.Now(), m.readAPState())
		m.ensureRegulatory(ctx)
		m.checkCountry(ctx, m.reg.Country)
		m.problem("")

		if _, saved := m.readConf(); !saved {
			<-ctx.Done()

			return adoptKept
		}

		if m.holdAP(ctx, m.cfg.Timing.LongPause) {
			return adoptRetry
		}

		return adoptKept
	}

	return adoptNone
}

// ensureRegulatory reads the country and region once. The WiLink's board configuration for
// the region was linked at boot, before its driver loaded (BoardConfig).
func (m *Manager) ensureRegulatory(ctx context.Context) {
	if m.regDone {
		return
	}

	m.regDone = true
	// Read once, so a transition cut short must not cut the read short too.
	rctx := context.WithoutCancel(ctx)
	reg, country, region := readRegulatory(&m.cfg.Paths, func(cfg string) ([]byte, error) {
		return m.runCmd(rctx, "fw_printenv", "-c", cfg)
	})
	m.reg = reg
	m.log.Info("regulatory domain from manufacturing data or environment",
		"country", reg.Country, "region", reg.Region, "read_country", country, "read_region", region)
}

// readConf reads wifi.conf, or the image's baked one when there is none, and reports
// whether it names a network. A damaged wifi.conf is put right first (restoreConf).
func (m *Manager) readConf() (string, bool) {
	m.restoreConf()

	path := m.cfg.Conf
	if !exists(path) && m.cfg.Baked != "" {
		path = m.cfg.Baked
	}

	b, err := os.ReadFile(path)

	return path, err == nil && ParseConf(b).SSIDB64 != ""
}

// noNetworkLine is the line of a wifi.conf that says no network is saved: what a factory reset
// and forgetting the last network write.
const noNetworkLine = "\nSSID_B64=\n"

// restoreConf puts the network that worked last back in a wifi.conf that is damaged: empty, cut
// off, not a wifi.conf, a network that does not decode, unreadable, or gone, while wifi.conf.good
// or wifi.conf.known still holds one. Such a file read as "no network saved", and the speaker
// stayed on its setup AP for good with the owner's network beside it. A wifi.conf that says it
// has no network is the owner's choice and stays, as does everything when nothing else is saved.
// The damaged file is kept as wifi.conf.corrupt.
func (m *Manager) restoreConf() {
	m.saved.Lock()
	defer m.saved.Unlock()

	conf := m.cfg.Conf

	text, err := os.ReadFile(conf)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if m.cfg.Baked != "" && exists(m.cfg.Baked) {
			return
		}
	case err == nil:
		_, err = decode(ParseConf(text))
		if err == nil || strings.Contains("\n"+string(text), noNetworkLine) {
			return
		}
	default: // unreadable: a directory, a read error
	}

	good, _ := os.ReadFile(conf + ".good")
	known, _ := os.ReadFile(conf + ".known")

	for _, rec := range append([]Record{ParseConf(good)}, ParseKnown(known)...) {
		_, bad := decode(rec)
		if bad != nil {
			continue
		}

		kept := "nothing to keep"
		if !errors.Is(err, fs.ErrNotExist) {
			kept = atomicjson.Quarantine(conf, err).Error()
		}

		m.log.Warn("wifi.conf damaged; back to the last network that worked", "kept", kept)

		werr := WriteConf(conf, rec)
		if werr != nil {
			m.log.Warn("wifi.conf not written back", "err", werr)
		}

		return
	}
}

// noInterface is a pass whose interface did not appear within Timing.Iface. It reports whether
// to try again after Timing.ShortPause: the card may only be late or restarting (the ST20's
// BCO after a firmware crash), and rather than never it is looked for again. A flash of the
// radio's processor takes the interface away for minutes: that is waited out, not reported as
// a failed probe.
func (m *Manager) noInterface(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}

	if m.cfg.RadioBusy != nil && m.cfg.RadioBusy() {
		m.log.Info("waiting for the radio's firmware flash", "iface", m.cfg.STA)

		return sleep(ctx, m.cfg.Timing.ShortPause)
	}

	err := fmt.Errorf(
		"%w: %s never appeared; check the radio's probe in dmesg (wl18xx over SDIO, soundtap_bco on the ST20)",
		errBootContract, m.cfg.STA)

	m.log.Error("wifi", "err", err)
	m.problem(err.Error())
	m.noIface = true

	return sleep(ctx, m.cfg.Timing.ShortPause)
}

// bringUp is one pass of a transition of kind pass: clean up, then join the saved networks
// or open the setup AP. It returns again for another pass: the fallback to the last network
// that worked, or the setup AP's retry. Otherwise it supervises what it brought up until ctx
// ends.
func (m *Manager) bringUp(ctx context.Context, pass kind) (bool, error) {
	m.ensureRegulatory(ctx)
	remove(m.state("network-ready"), m.state("setup-ap"), m.state(setupAPUp), m.cfg.Paths.ScanCache)

	if !m.waitIface(ctx) {
		return m.noInterface(ctx), nil
	}

	// The report that it never appeared is stale now, whatever the pass finds next.
	if m.noIface {
		m.noIface = false
		m.problem("")
	}

	m.cleanup(ctx)

	confPath, saved := m.readConf()
	// A Wireless Link that has only the setup AP to open needs a real country for it.
	if !saved && m.variant == "binky" {
		err := m.setSetupCountry(ctx)
		if err != nil {
			return false, err
		}
	} else {
		m.setCountry(ctx)
	}

	if !saved {
		return false, m.apOnly(ctx, "no wifi.conf")
	}

	if pass == kindSetup {
		err := m.openAP(ctx, "asked for", SetupAPForSetup)
		if err == nil {
			m.problem("")

			return m.holdSetupAP(ctx), nil
		}

		m.log.Warn("setup AP unavailable; back to the saved network", "err", err)
	}

	conf, _ := os.ReadFile(confPath)
	confRec := ParseConf(conf)

	nets, err := m.passNetworks(confPath, confRec)
	if err != nil {
		return false, m.apOnly(ctx, err.Error())
	}

	sess, res, err := m.joinOrRetry(ctx, nets)
	if err != nil {
		if ctx.Err() != nil {
			return false, nil
		}
		// wpa_supplicant did not start or answer twice (joinOrRetry): there is a saved network,
		// so the setup AP waits for the next try.
		m.log.Warn("wifi join could not start", "err", err)

		return m.apUntilRetry(ctx, err.Error(), m.cfg.Timing.ShortPause), nil
	}
	defer sess.close()

	switch {
	case res.joined:
		m.joined(ctx, sess, confPath, confRec, &res)
		m.addTheRest(ctx, sess, confPath, confRec, nets)

		return m.watch(ctx, sess, nil), nil
	case ctx.Err() != nil:
		return false, nil
	default:
		return m.joinFailed(ctx, sess, confPath, &res)
	}
}

// joinOrRetry is join, with one more try from a clean slate when wpa_supplicant could not be
// started or configured: a start that fails for a reason of the moment (the interface not up
// yet, a previous wpa_supplicant still letting go of it) must not hand the radio to the setup
// AP for Timing.ShortPause while the saved network is in range.
func (m *Manager) joinOrRetry(ctx context.Context, nets []network) (*session, joinResult, error) {
	sess, res, err := m.join(ctx, nets)
	if err == nil || ctx.Err() != nil {
		return sess, res, err
	}

	m.log.Warn("wifi join could not start; trying once more", "err", err)
	m.cleanup(ctx)

	if !sleep(ctx, m.cfg.Timing.Settle) {
		return nil, res, err
	}

	return m.join(ctx, nets)
}

// joinFailed decides what follows a join that gave no address: keep trying without an AP,
// go back to the last network that worked, or open the setup AP until the next try.
func (m *Manager) joinFailed(ctx context.Context, sess *session, confPath string, res *joinResult) (bool, error) {
	good := confPath + ".good"
	_ = os.WriteFile(m.state("wifi-join-failed"), []byte(res.reason+"\n"), publicFileMode)
	m.log.Warn("wifi join failed", "reason", res.reason, "states", strings.Join(res.seen, " "), "bss", res.bss)
	// No network at all in a whole join is a deaf radio, not one out of range: the ST20's
	// BCO went deaf on 2026-12-23 and scanned nothing for minutes, where a healthy scan of
	// the same room found 12.
	if res.bss >= 0 {
		m.radioHeard(res.bss > 0)
	}

	switch {
	case exists(good) && !sameFile(confPath, good) && goodStandsIn(confPath, good, res.reason) &&
		copyFile(good, confPath) == nil:
		// New settings that do not join, a mistyped password above all: a speaker that was
		// on the network must not need the setup AP to get back, with or without AP mode:
		// they are tried alone (passNetworks), so nothing else joins meanwhile.
		m.log.Info("wifi join failed; back to the last network that worked")
		_ = os.WriteFile(m.state("wifi-fallback-reason"), []byte(res.reason+"\n"), publicFileMode)

		return true, nil
	case !m.hasAPMode(ctx):
		// No AP mode: a setup AP cannot start, so wpa_supplicant and udhcpc keep trying
		// instead of the network being dropped.
		m.log.Info("wifi join pending; no AP mode, the station keeps trying")

		watchConf, _ := m.readConf()

		return m.watch(ctx, sess, func() {
			// The address came: what a join does next.
			b, _ := os.ReadFile(watchConf)
			m.joined(ctx, sess, watchConf, ParseConf(b), &joinResult{
				assoc: -1, took: -1,
			})
		}), nil
	case !m.triedOthers && m.othersInRange(ctx, sess, confPath):
		// wifi.conf's network is there but refuses the speaker (a bad key management, say):
		// wpa_supplicant keeps at it for the whole join and never reaches a saved network
		// below it. Another one in range is joined before the setup AP opens.
		m.log.Info("wifi join failed; trying the other saved networks in range", "networks", len(m.others))
		m.triedOthers = true

		return true, nil
	default:
		// Open the setup AP until the next try.
	}

	pause := m.retryPause(res.reason)

	sess.close()

	return m.apUntilRetry(ctx, "wifi join failed", pause), nil
}

// goodStandsIn reports whether wifi.conf.good may replace wifi.conf after its join failed:
// another network, or the same one with the same security that refused the password, a typo.
// A save replaces the network's whole profile, so an older profile of the same SSID with other
// security (open where WEP was saved, WEP where WPA2 was) never takes its place, and neither does
// an older password when the network was simply not there (a router restarting after its
// settings changed).
func goodStandsIn(confPath, good, reason string) bool {
	conf, _ := os.ReadFile(confPath)
	last, _ := os.ReadFile(good)
	saved, worked := ParseConf(conf), ParseConf(last)

	if saved.SSIDB64 != worked.SSIDB64 {
		return true
	}

	return reason == "wrong_password" && saved.security() == worked.security()
}

// othersInRange keeps for the next pass the saved networks other than wifi.conf's that the
// last scan shows with the security they were saved with (bssMatches), and reports whether there
// are any: wifi.conf.good first, then the known ones in their order.
func (m *Manager) othersInRange(ctx context.Context, sess *session, confPath string) bool {
	bss, err := sess.scanResults(ctx)
	if err != nil {
		return false
	}

	conf, _ := os.ReadFile(confPath)
	skip := map[string]bool{ParseConf(conf).SSIDB64: true}
	good, _ := os.ReadFile(confPath + ".good")
	known, _ := os.ReadFile(confPath + ".known")
	m.others = nil

	for _, rec := range append([]Record{ParseConf(good)}, ParseKnown(known)...) {
		if rec.SSIDB64 == "" || skip[rec.SSIDB64] || len(m.others) > KnownMax {
			continue
		}

		saved, err := decode(rec)
		if err != nil || !slices.ContainsFunc(bss, func(b wpactrl.BSS) bool { return bssMatches(b, &saved) }) {
			continue
		}

		skip[rec.SSIDB64] = true

		m.others = append(m.others, saved)
	}

	return len(m.others) > 0
}

// holdSetupAP holds the setup AP someone asked for (OpenSetup) as holdAP does. One that
// closes with no network saved from it, idle or closed (the chord again, a Wi-Fi restart),
// ends the setup state with it: an outage's AP after it keeps the hold (ADR 0144).
func (m *Manager) holdSetupAP(ctx context.Context) bool {
	before, _ := os.ReadFile(m.cfg.Conf)
	back := m.holdAP(ctx, m.cfg.Timing.LongPause)

	after, _ := os.ReadFile(m.cfg.Conf)
	if bytes.Equal(before, after) {
		m.setupMarker = ""
	}

	return back
}

// apUntilRetry opens the setup AP until the saved network's next try. An AP that does not
// open is a problem, not the end: the saved network is tried again after the pause, so a
// speaker never stays without both its network and its setup AP.
func (m *Manager) apUntilRetry(ctx context.Context, reason string, pause time.Duration) bool {
	m.triedOthers = false // the next try may find another saved network in range again

	err := m.openAP(ctx, reason, m.setupMarker)
	if err != nil {
		if ctx.Err() != nil {
			return false
		}

		m.log.Error("wifi", "err", err)
		m.problem(err.Error())
		m.tries++

		return sleep(ctx, pause)
	}

	m.problem("")

	return m.holdAP(ctx, pause)
}

// apOnly opens the setup AP with no saved network to go back to, and keeps it. An AP that
// fails to open is tried again every Timing.LongPause, with the reason reported meanwhile:
// with no network saved it is the speaker's only way to be set up.
func (m *Manager) apOnly(ctx context.Context, reason string) error {
	for {
		err := m.openAP(ctx, reason, SetupAPForSetup)
		if err == nil {
			m.problem("")
			<-ctx.Done()

			return nil
		}

		if ctx.Err() != nil {
			return fmt.Errorf("setup AP: %w", ctx.Err())
		}

		m.log.Error("wifi", "err", err)
		m.problem(err.Error())
		m.log.Warn("setup AP unavailable; trying it again", "after", m.cfg.Timing.LongPause)

		if !sleep(ctx, m.cfg.Timing.LongPause) {
			return fmt.Errorf("setup AP: %w", ctx.Err())
		}
	}
}

// passNetworks is what a pass joins: networks, or after wifi.conf's network failed the other
// saved networks in range alone (othersInRange). New settings that have not joined yet (a
// wifi.conf other than wifi.conf.good) go alone too: with the known networks loaded below
// them, wpa_supplicant joined one of those as soon as a scan found it, before a hidden network
// answered its probe or a scan found the new one, and the new choice was dropped for it. When
// the new network fails, joinFailed goes back to the last network that worked and says why.
func (m *Manager) passNetworks(confPath string, conf Record) ([]network, error) {
	nets, err := networks(confPath, conf)
	if err != nil {
		return nil, err
	}

	if len(m.others) > 0 {
		nets, m.others = m.others, nil

		return nets, nil
	}

	if good := confPath + ".good"; exists(good) && !sameFile(confPath, good) {
		return nets[:1], nil
	}

	return nets, nil
}

// networks is wifi.conf first, then every known network not already there, at falling
// priority. A broken known entry is skipped; a broken wifi.conf is an error.
func networks(confPath string, conf Record) ([]network, error) {
	first, err := decode(conf)
	if err != nil {
		return nil, err
	}

	nets := []network{first}

	b, _ := os.ReadFile(confPath + ".known") // none yet: wifi.conf alone
	for _, rec := range ParseKnown(b) {
		if rec.SSIDB64 == conf.SSIDB64 || len(nets) > KnownMax {
			continue
		}

		known, err := decode(rec)
		if err != nil {
			continue
		}

		nets = append(nets, known)
	}

	return nets, nil
}

// waitIface waits for wlan0.
func (m *Manager) waitIface(ctx context.Context) bool {
	dev := filepath.Join(m.cfg.Paths.SysNet, m.cfg.STA)

	deadline := time.Now().Add(m.cfg.Timing.Iface)
	for !exists(dev) {
		if time.Now().After(deadline) || !sleep(ctx, m.cfg.Timing.Poll) {
			return false
		}
	}

	return true
}

// cleanup stops every network daemon and takes the addresses away, so each pass starts
// from nothing.
func (m *Manager) cleanup(ctx context.Context) {
	for _, d := range []string{"wpa", "udhcpc", "hostapd", "udhcpd", "dnsd"} {
		m.stopDaemon(ctx, d)
	}

	if exists(filepath.Join(m.cfg.Paths.SysNet, m.cfg.AP)) {
		m.runLogged(ctx, "ip", "addr", "flush", "dev", m.cfg.AP, "scope", "global")
		m.runLogged(ctx, "iw", "dev", m.cfg.AP, "del")
	}

	// Global addresses only, as in stationForAP: the fe80 address keeps the AAAA record.
	m.runLogged(ctx, "ip", "addr", "flush", "dev", m.cfg.STA, "scope", "global")
	// A killed udhcpc reports no deconfig, so its subnet leaves the filter here.
	m.lanAllow(ctx, "del", m.cfg.AP)
	m.lanAllow(ctx, "del", m.cfg.STA)
}

// hasAPMode reports whether the phy can host an AP. The ST20's BCO card before its AP
// support could not.
func (m *Manager) hasAPMode(ctx context.Context) bool {
	out, err := m.runCmd(ctx, "iw", "phy")
	if err != nil {
		return false
	}

	for line := range strings.Lines(string(out)) {
		if strings.TrimSpace(line) == "* AP" {
			return true
		}
	}

	return false
}

// --- small helpers ---------------------------------------------------------------

func (m *Manager) pid(daemon string) string {
	return filepath.Join(m.cfg.Paths.Pid, "soundtap-"+daemon+".pid")
}

func (m *Manager) state(name string) string { return filepath.Join(m.cfg.Paths.State, name) }

func (m *Manager) runCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := m.cfg.Sys.Run(ctx, name, args...)
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			err = fmt.Errorf("%s: %w: %s", name, err, lastLine(msg))
		} else {
			err = fmt.Errorf("%s: %w", name, err)
		}
	}

	return out, err
}

// runLogged runs a command whose failure is only worth a debug line.
func (m *Manager) runLogged(ctx context.Context, name string, args ...string) {
	_, err := m.runCmd(ctx, name, args...)
	if err != nil {
		m.log.Debug("wifi step failed", "cmd", name+" "+strings.Join(args, " "), "err", err)
	}
}

func (m *Manager) lanAllow(ctx context.Context, args ...string) {
	if m.cfg.Paths.LanAllow == "" {
		return
	}

	m.runLogged(ctx, m.cfg.Paths.LanAllow, args...) // logs its own failure
}

func (m *Manager) linkUp(ctx context.Context, iface string) error {
	_, err := m.runCmd(ctx, "ip", "link", "set", iface, "up")
	if err == nil {
		return nil
	}

	_, err2 := m.runCmd(ctx, "ifconfig", iface, "up")
	if err2 != nil {
		return err
	}

	return nil
}

// startDaemon starts a daemon that does not fork (dnsd, udhcpd), keeps its pid in a pid
// file, and fails when it is gone again after Timing.Settle.
func (m *Manager) startDaemon(ctx context.Context, pidName, name string, args ...string) error {
	pid, exited, err := m.cfg.Sys.Start(name, args...)
	if err != nil {
		// The caller names the daemon; the owner reads the text as the Wi-Fi problem.
		return err //nolint:wrapcheck // the caller wraps it with the daemon's name
	}

	path := m.pid(pidName)
	_ = os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), publicFileMode)

	select {
	case <-exited:
		remove(path)

		return errExitedAtOnce
	case <-time.After(m.cfg.Timing.Settle):
		// A daemon that ends later takes its pid file along, so a reused pid is never
		// signalled as this daemon. A newer daemon's pid file is left alone.
		safego.Go("wifi-pidfile", func() {
			<-exited

			if readPid(path) == pid {
				remove(path)
			}
		})

		return nil
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", name, ctx.Err())
	}
}

func readPid(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		return 0
	}

	return pid
}

func (m *Manager) alive(pidfile string) bool {
	pid := readPid(pidfile)

	return pid > 0 && m.cfg.Sys.Signal(pid, 0) == nil
}

// stopDaemon stops the daemon whose pid file pid(daemon) names and waits for it to go, so the
// next one does not find its socket or interface still taken. The pid is signalled only while
// it is still that daemon (Sys.Find), and the same pinned process gets every signal: a stale pid
// file, or a pid reused during the wait, never sends a signal to another process. One still
// there after Timing.Gone is killed: on the ST20 a wpa_supplicant waits on the BCO for its
// disconnect, and one that outlived the wait kept its control socket, so the next one exited 255
// and the setup AP took the radio with the saved network in range (2026-12-05).
//
// The waits end with ctx, so a Restart, OpenSetup or shutdown does not wait for them; the pid
// file then stays, and the next transition's cleanup finishes the stop.
func (m *Manager) stopDaemon(ctx context.Context, daemon string) {
	path := m.pid(daemon)

	pid := readPid(path)
	if pid == 0 {
		remove(path)

		return
	}

	// What tells this daemon from another of the same program: its pid file, or for the two
	// whose pid file the manager writes, its configuration.
	name, arg := daemon, path

	switch daemon {
	case "wpa":
		name = "wpa_supplicant"
	case "udhcpd", "dnsd":
		arg = filepath.Join(m.cfg.Paths.Tmp, daemon+".conf")
	default:
		// udhcpc and hostapd are started with their pid file
	}

	proc, err := m.cfg.Sys.Find(pid, name, arg)
	if errors.Is(err, os.ErrProcessDone) || errors.Is(err, errNotDaemon) {
		remove(path) // ended, or its pid is another process's: nothing of ours to stop

		return
	}

	if err != nil {
		// Not pinned, so not signalled: the pid file stays for the next cleanup.
		m.log.Warn("daemon not stopped", "daemon", daemon, "pid", pid, "err", err)

		return
	}

	defer proc.Release()

	ended, err := m.end(ctx, proc, syscall.SIGTERM)
	if ended {
		remove(path)

		return
	}

	if err != nil {
		// Not signalled, so maybe still running: the pid file stays for the next cleanup.
		m.log.Warn("daemon not stopped", "daemon", daemon, "pid", pid, "err", err)

		return
	}

	if ctx.Err() != nil {
		return
	}

	m.log.Warn("daemon still running after SIGTERM; killing it", "daemon", daemon, "pid", pid)

	ended, err = m.end(ctx, proc, syscall.SIGKILL)
	if ended {
		remove(path)

		return
	}

	if err != nil {
		m.log.Warn("daemon not killed", "daemon", daemon, "pid", pid, "err", err)

		return
	}

	if ctx.Err() == nil {
		m.log.Warn("daemon still running after SIGKILL", "daemon", daemon, "pid", pid)
	}
}

// end sends sig to proc and waits (gone) for it to end, and reports whether it did. An error
// other than its end leaves it maybe running.
func (m *Manager) end(ctx context.Context, proc Proc, sig syscall.Signal) (bool, error) {
	err := proc.Signal(sig)
	if errors.Is(err, os.ErrProcessDone) {
		return true, nil
	}

	if err != nil {
		return false, err //nolint:wrapcheck // Proc.Signal names the pid; the caller logs it with the daemon
	}

	return m.gone(ctx, proc), nil
}

// gone waits up to Timing.Gone, or until ctx ends, for proc to end and reports whether it did.
func (m *Manager) gone(ctx context.Context, proc Proc) bool {
	timer := time.NewTimer(m.cfg.Timing.Gone)
	defer timer.Stop()

	for proc.Signal(0) == nil {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case <-time.After(pidPoll):
		}
	}

	return true
}

func exists(p string) bool {
	_, err := os.Stat(p)

	return err == nil
}

func touch(p string) { _ = os.WriteFile(p, nil, publicFileMode) }

func remove(paths ...string) {
	for _, p := range paths {
		_ = os.Remove(p)
	}
}

// sleep waits d, or less when ctx ends; it reports whether the whole wait passed.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func lastLine(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}

	return s
}
