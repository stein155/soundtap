// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Command soundtapd is the one daemon on a SoundTap speaker (ADR 0001): one process, one
// port (:80), no Bose application and no Bose cloud.
//
// What it does:
//   - In-process speaker state and control — speakerstate
//   - Web UI + JSON API for the browser (/api/…, /) — internal/web
//   - Radio: internal/player resolves a station and plays it through ffmpeg into the audio sink
//   - Physical buttons: buttons.go handles the keys internal/hw reads. Under the mainline
//     kernel the ST10/ST20 matrix is polled from userspace (internal/hw/keypad.go) and the
//     Wireless Link's gpio-keys-polled are read from /dev/input/event*;
//     /dev/shelby-keypad exists only under stock Linux
//   - IR remote: internal/hw decodes the raw timings of rc-core's /dev/lirc0
//     (internal/hw/ir_lirc.go); /dev/ir (stock ir.ko) exists only under stock Linux
//   - Status LEDs: internal/hw drives /sys/class/leds from speakerstate
//     (/dev/shelby-leds under stock Linux)
//   - AirPlay 2, Bluetooth, Snapcast and Spotify: supervised media daemons (ADR 0121)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/bluez"
	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/display"
	"github.com/stein155/soundtap/app/internal/hw"
	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/identity"
	"github.com/stein155/soundtap/app/internal/lanfilter"
	"github.com/stein155/soundtap/app/internal/lpm"
	"github.com/stein155/soundtap/app/internal/nowplaying"
	"github.com/stein155/soundtap/app/internal/osapi"
	"github.com/stein155/soundtap/app/internal/panel"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/spotify"
	"github.com/stein155/soundtap/app/internal/store"
	"github.com/stein155/soundtap/app/internal/tunein"
	"github.com/stein155/soundtap/app/internal/update"
	"github.com/stein155/soundtap/app/internal/web"
)

// version is stamped from os/VERSION with the app-v prefix; a plain `go build` says "dev".
var version = "dev"

// bcoImage is the BCO image Core ships (os/board/rootfs/post-build.sh, ADR 0031).
const bcoImage = "/usr/share/soundtap/bco-app.bcd"

// errOSAPITooOld is an app built for a newer SoundTap than the one it runs on.
var errOSAPITooOld = errors.New("SoundTap is too old for this app")

// checkOSAPI refuses an app built for a newer SoundTap than the one at path (ADR 0140).
func checkOSAPI(path string) error {
	if need, have := osapi.Need(), osapi.Have(path); need > have {
		return fmt.Errorf("%w: this app needs SoundTap level %d, this one has level %d", errOSAPITooOld, need, have)
	}

	return nil
}

func listenPort(addr string) string {
	_, p, err := net.SplitHostPort(addr)
	if err != nil || p == "" {
		return "80"
	}

	return p
}

// bootDisarmPath is touched once the HTTP listener is up. The firmware's mainline
// boot watchdog (etc/init.d/soundtap) reboots to stock if this file never appears, so
// a failed bring-up recovers itself instead of needing a power cycle.
const bootDisarmPath = "/run/soundtap/booted"

// The source names soundtapd branches on, as they appear in the API.
const (
	sourceAirPlay   = "AIRPLAY"
	sourceAux       = "AUX"
	sourceBluetooth = "BLUETOOTH"
	sourceTV        = "TV"   // the ST300 processor's TV input
	sourceHDMI      = "HDMI" // the ST300 processor's HDMI input
	sourceMultiroom = "MULTIROOM"
	sourceSpotify   = "SPOTIFY"
	sourceStandby   = "STANDBY"
	sourceTuneIn    = "TUNEIN"
	sourceUPnP      = "UPNP"
)

// sourceProduct is an input the ST300's soundbar processor plays, as the speaker's source.
const sourceProduct = lpm.SourceProduct

// The play statuses soundtapd branches on, as they appear in the API.
const (
	playPlaying   = "PLAY_STATE"
	playBuffering = "BUFFERING_STATE"
	statusPaused  = "PAUSE_STATE"
)

// defaultListenAddr is where soundtapd listens unless -listen says otherwise (ADR 0001).
const defaultListenAddr = ":80"

// sharedHostName is the name every speaker competes for, so a person can type one
// address and reach whichever speaker is switched on. See internal/mdns (EnableSharedName).
const sharedHostName = "soundtap"

// memLimit is soundtapd's soft Go memory limit. Without one the runtime hands freed pages back
// to the kernel slowly, and a firmware upload at USB speed grew soundtapd from ~31 MB to 59 MB
// RSS until the OOM killer took it on the ST20. GOMEMLIMIT overrides it.
const memLimit = 40 << 20

func main() {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(memLimit)
	}

	log := setupLogging()
	serial, serialErr := identity.DeviceSerial()

	defaultName, defaultDeviceID := identity.Defaults(&board, netSysDir)
	if serialErr != nil {
		log.Warn("serial unavailable; using default speaker name", "err", serialErr, "name", defaultName)
	}

	opt := defineOptions(defaultName, defaultDeviceID)

	flag.Parse()

	code := run(*opt, serial, log)
	if code != 0 {
		os.Exit(code)
	}
}

// exitDevOnSpeaker is the exit code of -dev on a flashed speaker.
const exitDevOnSpeaker = 2

// run is soundtapd after its command line: the one-shot answers init asks for, the checks
// before the daemon starts, and then the daemon. It returns the process's exit code.
func run(opt options, serial string, log *slog.Logger) int {
	setHome(opt.home)

	names, amp := identity.SpeakerNameFiles(layoutFor(opt.home).hostnameFile), speakerAmp()
	if opt.dev && !enterDevMode(&opt, &names, amp, log) {
		return exitDevOnSpeaker
	}

	useRootHelper(&names, log)

	if opt.denyRootCheck {
		return runDenyRootCheck()
	}

	if opt.printOSAPI {
		fmt.Println(osapi.Need())

		return 0
	}
	// The init script starts snapclient before soundtapd, and snapclient's --hostID used
	// to be built from a MAC of its own -- a second identifier for one box, chosen from a
	// different interface than the device id, and unrelated to the serial the API reports.
	// Groups are lists of device ids, so the audio layer has to use the same one. Reading
	// the manufacturing partition a second time in shell would be a second parser for one
	// layout; asking the binary that already owns it is one line.
	// It answers before anything that keeps state: init asks as root, before soundtapd
	// starts, and the boot records and start count it moved and wrote then were root's,
	// out of soundtapd's reach, and gone before the daemon itself could log them.
	if opt.printIdentity {
		fmt.Println(identity.Of(serial, opt.deviceID))

		return 0
	}

	panicLog = filepath.Join(opt.home, web.PanicLogName)

	defer safego.Recover("main")

	how, moved, err := keepLastBoot(opt.home, speakerLastBootFiles())
	if err != nil {
		log.Warn("previous boot records", "err", err)
	} else if moved {
		log.Info("previous boot ended", "how", how)
	}

	countSoundtapdStart(soundtapdStarts, log)

	if !osAPIMatches(log) {
		return 1
	}

	refuseUnknownHardware(boardErr, &opt, log)
	prepareHome(opt.home, log)
	// Before the audio side drives the amplifier: a park outlives a soundtapd restart.
	amp.restorePark(log)

	// Before the first https request, which would otherwise load them during play.
	safego.Go("tls.roots", safehttp.WarmRoots)

	keys := newSpeakerKeys(frontPanel, newDeviceConfirm(confirmTokenPath, web.ConfirmWindow))
	runDaemon(opt, names, keys, amp, serial, log)

	return 0
}

// runDaemon is the daemon itself: it wires every part and serves until shutdown. names are
// where it publishes the speaker's names.
func runDaemon(
	opt options, names identity.NameFiles, keys *speakerKeys, amp *ampControl, serial string, log *slog.Logger,
) {
	presetsPath := filepath.Join(opt.home, "presets.json")

	ctx, cancel := context.WithCancel(context.Background())

	life := &lifecycle{
		cancel: cancel, log: log, amp: amp.lines,
	}
	defer life.shutdown()

	stopSignals := life.shutdownOnSignal(ctx)
	defer stopSignals()

	set := settings.Open(presetsPath + ".settings")
	leftovers := stockTakeover(opt.home, log)
	name := identity.InitialName(set, &board, names, serial, opt.name, leftovers.name, log)
	// Published before anything reads it: bt.sh and the Bluetooth agent, started below,
	// otherwise find only the setup name and advertise that for the first seconds.
	names.PublishOrWarn(name, log)

	speakerState := newSpeaker(opt, &board, version, name, log)
	btAgent := bluetoothAgent(ctx, speakerState, names, log)
	tuneinClient := tunein.New()
	presets, stockLookups := openPresets(ctx, speakerState, presetsPath, leftovers.presets, log)
	upd := update.New(version, log.With("comp", "update"))

	port, advertisedPort := advertisedPorts(opt)
	enr := nowplaying.New(speakerState, tuneinClient)
	recents := recentStations(speakerState, opt.home)
	spot := spotify.New()
	disp := newDisplay(ctx, speakerState.IsStandby, log)
	leftovers.finishWithClock(set, disp, log)

	gate := newBootGate()
	wifiConf := filepath.Join(filepath.Dir(opt.home), "wifi.conf")
	changes, nameUpdates, receiverUpdates := changeNotifiers()
	mqttBridge := newMQTT(speakerState, set, upd, enr, log)
	firewall := web.NewFirewallCheck(web.ProfileFile, nil, log.With("comp", "firewall"))
	airplay, folder := newAirplaySinks(), newUPnPFolder()
	webSrv := web.New(web.Options{
		TuneIn: tuneinClient, Backend: speakerState, Settings: set, Update: upd, NowPlaying: enr,
		Home: opt.home, Log: log,
		Speaker: speakerOptions(serial, advertisedPort, port, recents, airplay.covers),
		Health: web.HealthOptions{
			PresetsLoadErr: presets.LoadErr, DaemonProblems: problems.list, MuteLine: amp.lines.MuteLine,
			Firewall: firewall,
		},
		Multiroom: multiroomOptions(),
		Firmware:  firmwareOptions(life, disp, func() { quietForInstall(speakerState) }),
		Setup:     setupOptions(life, opt.home, wifiConf, log, stockLookups, set, presets, tuneinStreams),
		Bluetooth: bluetoothOptions(btAgent),
		Panel:     panelOptions(disp, keys.confirm, log),
		Changed:   changes,
		MQTT:      mqttBridge,
	})
	wireWeb(ctx, webSrv, speakerState)
	wireTransport(ctx, speakerState, webSrv, spot, disp, airplay.remote, folder, log)
	startBootScreen(ctx, disp, amp, wifiConf, log)
	trial := startFirmwareLane(ctx, webSrv, upd, gate, opt.home, log)
	// Before the Wi-Fi manager reads wifi.conf: on the first boot after an install from
	// Bose's software it joins stock's network instead of opening the setup AP.
	adoptStockWifi(opt.home, wifiConf, log)
	startWifi(ctx, wifiConf, log)

	// One mux, one port. JSON /api/* plus embedded UI only: no legacy SoundTouch XML.
	mux := http.NewServeMux()
	mux.Handle("/", webSrv.Handler())

	startWebServices(ctx, webSrv, speakerState, mqttBridge, name, advertisedPort, opt, log)
	goSafe("firewallCheck", func() { firewall.Status(ctx) })
	// IPv6 addresses come without a DHCP hook to tell the filter (ADR 0134).
	if lanfilter.Wanted(web.ProfileFile) {
		goSafe("lanFilter6", func() { lanfilter.New(log.With("comp", "firewall")).Run(ctx, lanfilter.Interval) })
	}

	startPprof(ctx, pprofAddr, web.ProfileFile, log)

	pump := startAudioSide(ctx, opt, &audioWiring{
		sp: speakerState, web: webSrv, spot: spot, enr: enr, set: set, st: presets, lookups: stockLookups,
		tc: tuneinClient, disp: disp, mux: mux, upd: upd, home: opt.home, port: port, name: name,
		names: names, nameUpdates: nameUpdates, receiverUpdates: receiverUpdates, bt: btAgent, keys: keys, amp: amp,
		shutdown: life.shutdown, fadeOut: &life.fadeOut, savePrefs: &life.savePrefs, airplay: airplay, folder: folder,
		trial: trial, chime: nil, eventChime: nil, log: log, // wireChimes sets the chimes
	})
	serveUntilDone(ctx, &serveTarget{opt: opt, mux: mux, webSrv: webSrv, port: port, pump: pump, gate: gate}, log)
}

// httpShutdownGrace is how long the listeners get to finish their requests at shutdown.
const httpShutdownGrace = 3 * time.Second

// serveTarget is what serveUntilDone serves and watches.
type serveTarget struct {
	opt    options
	mux    *http.ServeMux
	webSrv *web.Server
	port   string // the API's port, as text for URLs
	pump   audioHealth
	gate   *bootGate
}

// serveUntilDone opens the listeners, starts the boot confirmation and watchdog, and
// blocks until shutdown.
func serveUntilDone(ctx context.Context, target *serveTarget, log *slog.Logger) {
	opt, port, gate := target.opt, target.port, target.gate
	servers := listen(ctx, opt, target.mux, log)
	log.Info("soundtapd up",
		"listen", listenAddrs(opt.listen), "primary_port", port, "device", opt.deviceID, "home", opt.home)
	// Also on a -no-audio boot: a speaker that answers is one that can be updated again,
	// and an unconfirmed boot is one U-Boot rolls back (ADR 0010).
	checks := gate.checks("http://127.0.0.1:" + port + "/api/version")

	if !devMode.Load() { // a computer has no U-Boot environment to confirm a boot in
		goSafe("confirmBoot", func() { confirmBoot(ctx, target.webSrv, gate, checks, log.With("comp", "boot")) })
	}

	if onFirmware() && !devMode.Load() {
		up := time.Now()

		goSafe("selfTest", func() {
			selfTestAfterUpdate(ctx, target.webSrv, gate, up, target.pump, log.With("comp", "selftest"))
		})
	}

	if onFirmware() {
		healthy := speakerHealthy("http://127.0.0.1:"+port+"/api/version", target.pump, pumpRest)

		goSafe("watchdog", func() { hw.RunWatchdog(ctx, healthy, log.With("comp", "watchdog")) })
	}

	<-ctx.Done()

	// ctx is over by now; the listeners still get their grace.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), httpShutdownGrace)
	defer cancel()

	for _, server := range servers {
		_ = server.Shutdown(sctx)
	}
}

// finishWithClock takes stock's clock over on a speaker with a panel, the last part of the
// takeover, and then records that the takeover is behind this home.
func (s stockLeftovers) finishWithClock(set *settings.Store, disp *display.Manager, log *slog.Logger) {
	takeStockClock(set, s.clockFor(disp), log)
	s.finish(log)
}

// clockFor is stock's clock for a speaker with disp: nil without a panel, which shows no clock.
func (s stockLeftovers) clockFor(disp *display.Manager) func() (settings.Display, bool) {
	if !disp.Available() {
		return nil
	}

	return s.clock
}

// osAPIMatches reports whether a flashed speaker's OS is new enough for this soundtapd.
func osAPIMatches(log *slog.Logger) bool {
	if !onFirmware() {
		return true
	}

	err := checkOSAPI(osapi.Path)
	if err != nil {
		log.Error("refusing to start", "err", err)

		return false
	}

	return true
}

// defaultAdvertisedPort is the API's port when the listen address names none (ADR 0001).
const defaultAdvertisedPort = 80

// advertisedPorts returns the port the API listens on (as text, for URLs) and the one
// advertised to peers (mDNS, UPnP, notify base URL): :80 on every model (ADR 0001).
func advertisedPorts(opt options) (string, uint16) {
	port := listenPort(board.ListenAddr)
	if opt.listen != "" {
		port = listenPort(strings.Split(opt.listen, ",")[0])
	}
	// Peers proxy to this port. The ST20 advertised 80, which on its address is the BCO's
	// web server, so every request a peer forwarded to it came back 404.
	advertisedPort := uint16(defaultAdvertisedPort)

	parsed, err := strconv.ParseUint(port, 10, 16)
	if err == nil {
		advertisedPort = uint16(parsed)
	}

	return port, advertisedPort
}

// updateFailedFor is how long the panel says an install failed.
const updateFailedFor = 10 * time.Second

// startFirmwareLane starts what only a flashed speaker runs beside its routes: Core updates
// through the server, the BCO's LAN watch and its flash, and the owner's trial of an untested
// model, which it returns: nil on every other.
func startFirmwareLane(
	ctx context.Context, webSrv *web.Server, upd *update.Manager, gate *bootGate, home string, log *slog.Logger,
) *ownerTrial {
	if onFirmware() {
		wireFirmwareLane(ctx, webSrv, upd, home, log)
	}

	if tty := os.Getenv("SOUNDTAP_BCO_TTY"); onFirmware() && tty != "" {
		// The boot confirmation waits for this step and the BCO link (ADR 0010).
		gate.waitForBCO()
		wireBCOFlash(ctx, tty, filepath.Join(filepath.Dir(home), "wifi.conf"), layoutFor(home).bcoImageMarker, gate,
			webSrv.RunningOnTrial, log)
	}

	return startOwnerTrial(ctx, webSrv, gate, home, log)
}

// installQuiet is how long an install waits after standby before it starts: the source's
// fade and the amp's mute on silence (about a second, ampMuteDelay) are over by then.
const installQuiet = 1500 * time.Millisecond

// quietForInstall puts a playing speaker in standby before an install, as stock stops
// playback for an update. Receiving, hashing and writing the package left the ST20's DAC
// short of samples while radio played on: an underrun mid-music, heard as a pop
// (2026-11-22). Standby fades the music out and mutes the amp on silence first.
func quietForInstall(playing interface {
	IsStandby() bool
	EnterStandby(ctx context.Context) error
},
) {
	if playing.IsStandby() {
		return
	}

	_ = playing.EnterStandby(context.Background())

	time.Sleep(installQuiet)
}

// firmwareOptions is the install lane: only a flashed speaker installs and reboots; every
// speaker shows an install on its lamps and panel. quiet runs as an install starts, before
// its work.
func firmwareOptions(life *lifecycle, disp *display.Manager, quiet func()) web.FirmwareOptions {
	opts := web.FirmwareOptions{
		// firmwareLaneOptions fills these in on a flashed speaker.
		Install: false, Reboot: nil, BootGuard: nil, RootRun: nil,
		Active: func(active bool) {
			if active && !firmwareActive.Load() {
				quiet()
			}

			firmwareActive.Store(active)
		},
		Progress: func(percent int) { firmwareProgress.Store(int64(percent)) },
		// As stock, the panel says so when an install fails; the reason is in the web UI.
		Failed: func() {
			disp.SetTransient(display.Content{Frame: panel.Say("Update failed")}, updateFailedFor)
		},
	}
	if onFirmware() {
		firmwareLaneOptions(&opts, life.audioOff)
	}

	return opts
}

// panelOptions is what the speaker's own front shows and asks: dangerous routes wait for a
// key press on the speaker, or the root-only token.
func panelOptions(disp *display.Manager, confirmer *deviceConfirm, log *slog.Logger) web.PanelOptions {
	opts := web.PanelOptions{
		DisplayAvailable: disp.Available,
		Notice: func(en string) {
			disp.SetTransient(display.Content{Frame: panel.Say(en)}, panel.NoticeFor)
		},
		Confirm:      nil, // a flashed speaker asks on its front, below
		ConfirmState: nil,
	}

	if onFirmware() {
		confirmer.log = log.With("comp", "confirm")
		confirmer.show = func(text string, d time.Duration) {
			disp.SetTransient(display.Content{Frame: panel.Say(text)}, d)
		}
		confirmer.rotate()
		opts.Confirm = confirmer.confirm
		opts.ConfirmState = confirmer.state
	}

	return opts
}

// bluetoothOptions reach BlueZ through agent (nil without Bluetooth). Only a speaker has
// BlueZ and bt.sh. Off-speaker the endpoints stay honest about there being no Bluetooth
// rather than shelling out to nothing.
func bluetoothOptions(agent *bluez.Agent) web.BluetoothOptions {
	opts := web.BluetoothOptions{Bus: nil, Pair: nil, Clear: nil, Forget: nil, Paired: nil}
	if !onFirmware() {
		return opts
	}

	opts.Bus = bluetoothBus
	if agent != nil {
		opts.Pair, opts.Clear = agent.Pair, func(ctx context.Context) error {
			_, err := agent.Clear(ctx)
			if err != nil {
				return fmt.Errorf("clear the Bluetooth pairings: %w", err)
			}

			return nil
		}
	}

	return opts
}

// onFirmware is set by init.d/soundtap: this soundtapd runs on a flashed speaker, with
// its NAND slots, mtd-utils, Bluetooth tools and boot watchdog.
func onFirmware() bool { return os.Getenv("SOUNDTAP_FIRMWARE") == "1" }

func setupLogging() *slog.Logger {
	log := slog.New(slog.NewTextHandler(os.Stderr, logOpts))
	// One format for every package, including those that log through slog.Default
	// (settings), and the level from SOUNDTAP_LOG_LEVEL (debug, info, warn, error).
	slog.SetDefault(log)

	err := logLevel.UnmarshalText([]byte(os.Getenv("SOUNDTAP_LOG_LEVEL")))
	if err != nil && os.Getenv("SOUNDTAP_LOG_LEVEL") != "" {
		log.Warn("SOUNDTAP_LOG_LEVEL ignored", "err", err)
	}

	return log
}

// options are soundtapd's command line.
type options struct {
	listen, home, deviceID, name string
	noAudio, dev                 bool
	printIdentity, printOSAPI    bool
	denyRootCheck                bool
}

// defineOptions defines soundtapd's flags; the options hold their values once main has
// parsed the command line.
func defineOptions(defaultName, defaultDeviceID string) *options {
	var opt options
	flag.StringVar(&opt.listen, "listen", "", "comma-separated listen addrs; empty = :80")
	flag.StringVar(&opt.home, "home", defaultHome,
		"writable state dir; its parent holds the key maps and stock's files")
	flag.StringVar(&opt.deviceID, "device-id", defaultDeviceID, "speaker device id")
	flag.StringVar(&opt.name, "name", defaultName, "speaker name")
	flag.BoolVar(&opt.noAudio, "no-audio", false, "skip audio/buttons/leds (for testing)")
	flag.BoolVar(&opt.dev, "dev", false,
		"development run on a computer: -no-audio, no hardware, nothing announced on the LAN (make dev)")
	flag.BoolVar(&opt.printIdentity, "print-identity", false,
		"print this speaker's stable identity and exit")
	flag.BoolVar(&opt.printOSAPI, "os-api", false,
		"print the SoundTap level this build needs and exit (ADR 0140)")
	flag.BoolVar(&opt.denyRootCheck, "deny-root-check", false,
		"ask the kernel for user and group 0, print its answers and exit: the hardware test's probe (ADR 0066)")

	return &opt
}

// homeDirMode is the mode of soundtapd's state directory and of its runtime directory.
const homeDirMode = 0o755

// wifiRestartDelay lets the setup client receive the HTTP success response before the
// Wi-Fi manager tears down the AP to join the selected network.
const wifiRestartDelay = 2 * time.Second

func prepareHome(home string, log *slog.Logger) {
	err := os.MkdirAll(home, homeDirMode)
	if err != nil {
		log.Warn("mkdir home", "err", err)
	}

	err = removeStalePlugins(home)
	if err != nil {
		log.Warn("remove stale plugins", "err", err)
	}

	err = removeRetiredFiles(home)
	if err != nil {
		log.Warn("remove retired files", "err", err)
	}

	cleanAtomicTemps(home, log)

	if devMode.Load() {
		return // no boot watchdog to disarm on a computer
	}

	err = os.MkdirAll(filepath.Dir(bootDisarmPath), homeDirMode)
	if err != nil {
		log.Warn("mkdir run dir", "err", err) // the disarm write after listening says so too
	}
}

// newSpeaker is the in-process speaker: speakerstate holds all playback state. It is the
// hardware model's, and reports release as its software.
func newSpeaker(opt options, hardware *model.Model, release, name string, log *slog.Logger) *speakerstate.Speaker {
	state := speakerstate.New()
	state.DeviceID = opt.deviceID
	state.Name = name
	state.Type = hardware.Type // product name per model profile (ST10/ST20)
	state.Software = strings.TrimPrefix(release, "app-v")
	state.SetStartVolume(hardware.DefaultVolume)
	state.SetWakeVolumeMax(hardware.WakeVolumeMax)
	state.SetWakeVolumeMin(hardware.WakeVolumeMin)

	if hardware.NoBass {
		state.NoBass()
	}

	state.OnWifiProfile(func(ssid, security, psk string) error {
		var err error

		// Not while a join reads or writes the saved networks (rememberJoined): it would take its
		// network over this one, or this save's known list over its own.
		editSavedWifi(func() {
			err = persistWifiProfile(filepath.Join(filepath.Dir(opt.home), "wifi.conf"), ssid, security, psk, log)
		})

		if err != nil {
			return err
		}

		restartWifiAfter(wifiRestartDelay, log)

		return nil
	})

	return state
}

// openPresets is loadPresets, then the lookups of stock's Radio Browser presets beside the
// presets file, once those are on the speaker. A factory reset closes the lookups.
func openPresets(
	ctx context.Context, state *speakerstate.Speaker, path string, stockPresets func() stockPresetSet,
	log *slog.Logger,
) (*store.Store, io.Closer) {
	presets := loadPresets(ctx, state, path, stockPresets, log)
	lookups := startStockPresetLookups(ctx, filepath.Dir(path), state, log)

	return presets, lookups
}

// keepStockPresets stores stock's TuneIn presets and writes its Radio Browser ones down beside
// the presets file, for the lookups.
func keepStockPresets(presets *store.Store, stock stockPresetSet, dir string, log *slog.Logger) {
	for _, preset := range stock.taken {
		err := presets.Set(preset)
		if err != nil {
			log.Warn("preset from stock not kept", "slot", preset.Slot, "err", err)
		}
	}

	recordPendingStockPresets(filepath.Join(dir, stockPendingName), stock.pending,
		trustedNow(time.Now(), clocksync.Synced), log)
}

// loadPresets opens the preset store and puts its presets on the speaker.
func loadPresets(
	ctx context.Context, state *speakerstate.Speaker, path string, stockPresets func() stockPresetSet,
	log *slog.Logger,
) *store.Store {
	// On the first start after an install from Bose's software (stockPresets is set then), no
	// file at all means no preset was ever stored here, so stock's presets are kept. Emptied
	// presets leave a file. Stock's Radio Browser presets are written down beside it, for
	// lookupStockPresets to store once the network answers.
	_, statErr := os.Stat(path)
	// An unreadable file leaves the store empty and read-only, so no preset write can
	// replace the owner's presets with this empty set; a corrupt one was moved aside.
	presets, err := store.Open(path)
	atomicjson.LogLoad(log, "presets", path, err)

	if stockPresets != nil {
		stock := stockPresets()

		switch {
		case stock.replace != nil:
			// A return to stock changed these slots there: stock's presets win in them.
			for _, slot := range stock.replace {
				err := presets.Remove(slot)
				if err != nil {
					log.Warn("preset from before the return to stock not removed", "slot", slot, "err", err)
				}
			}

			keepStockPresets(presets, stock, filepath.Dir(path), log)
		case statErr == nil:
			log.Info("stock presets not taken over: this speaker has presets of its own", "path", path)
		case errors.Is(statErr, fs.ErrNotExist):
			keepStockPresets(presets, stock, filepath.Dir(path), log)
		default:
			log.Info("stock presets: nothing to take over", "path", path)
		}
	}

	for _, preset := range presets.All() {
		source, itemType, loc := preset.Source, preset.Type, preset.Location
		if source == "" {
			source, itemType, loc = sourceTuneIn, "stationurl", speaker.StationLocation(preset.StationID)
		}

		// A held key of an earlier build stored what played under any name it had; refused
		// here, such a preset went at every start.
		name, logo := speaker.FitPreset(preset.Logo, preset.Name, preset.StationID, loc)

		err := state.StorePreset(ctx, preset.Slot, source, itemType, loc, name, logo)
		if err != nil {
			log.Warn("stored preset not loaded", "slot", preset.Slot, "err", err)
		}
	}

	state.OnPresetChange(persistPresetChange(presets))
	state.OnPresetSwap(presets.Swap)

	return presets
}

func persistPresetChange(presets *store.Store) func(int, *speaker.Preset) error {
	return func(slot int, preset *speaker.Preset) error {
		if preset == nil {
			return presets.Remove(slot)
		}

		return presets.Set(store.Preset{
			Slot: slot, StationID: preset.StationID, Source: preset.Source, Type: preset.Type,
			Location: preset.Location, Name: preset.Name, Logo: preset.Logo,
		})
	}
}

// leaderPlays is whether the leader this speaker follows said it plays, at the follower's
// last look (multiroom SyncLeaderPower, every few seconds). A leader that stops answering
// keeps its last answer: a follower cut off from a playing leader is a hole.
//
//nolint:gochecknoglobals // process-wide: the multiroom watch sets it, the health window reads it
var leaderPlays atomic.Bool

// noteLeaderPlay is the multiroom LeaderNow hook: it notes for followerSilence whether the
// leader plays, and passes what it plays on to show.
func noteLeaderPlay(show func(speaker.NowPlaying)) func(speaker.NowPlaying) {
	return func(now speaker.NowPlaying) {
		leaderPlays.Store(now.PlayStatus == playPlaying)
		show(now)
	}
}
