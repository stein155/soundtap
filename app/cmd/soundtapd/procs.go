// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/identity"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/rootd"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/spotify"
	"github.com/stein155/soundtap/app/internal/supervise"
)

// receivers holds the supervised processes that play a source.
//
//nolint:gochecknoglobals // process-wide state: the receiver loop runs them, the source arbiter preempts them
var receivers = supervise.NewProcesses()

// librespotBin is Spotify Connect's receiver, its supervised name and its user's key.
const librespotBin = "librespot"

// daemon is how the media daemon name runs as bin: as its own user, with its capabilities
// and environment.
func daemon(name, bin string, args func() []string) supervise.Spec {
	return daemonAs(procUsers(), name, bin, args)
}

// daemonAs is daemon with the users each daemon runs as taken from users (procUsers).
func daemonAs(users map[string]string, name, bin string, args func() []string) supervise.Spec {
	return supervise.Spec{
		Name: name, Bin: bin, Args: args, Env: procEnv()[name], User: users[name], Caps: procCaps()[name],
	}
}

// procEnv is extra environment per supervised process.
func procEnv() map[string][]string {
	return map[string][]string{
		// librespot serves soundtapd's Spotify browsing on this loopback address.
		librespotBin: {
			"SOUNDTAP_SPOTIFY_CTL=" + spotify.CtlAddr, "SOUNDTAP_SPOTIFY_BOUNDARY=1",
			"SOUNDTAP_SPOTIFY_DISCOVERY=/run/soundtap/spotify",
			// Group measurement build only: the player's loads, the file downloads and the
			// queue, to see whether the next track was loaded ahead, and when its head was
			// asked for. The player stays at info: at debug it logs every command, with the
			// user name, session id and client id. The targets left at warn print user names,
			// device or session ids, or context URIs at debug.
			"RUST_LOG=librespot=warn,librespot_playback::player=info,librespot_audio::fetch=debug," +
				"librespot_connect::state=debug,librespot_connect::state::context=warn",
		},
	}
}

// procUsers is the system user each media daemon runs as (ADR 0066). The users come from
// os/board/rootfs/users.txt, all with primary group audio, the one group that may write
// the source bus. A daemon whose user is missing does not start: running it as root
// instead would quietly undo the separation.
func procUsers() map[string]string {
	return map[string]string{
		"shairport-sync": "airplay",
		librespotBin:     "spotify",
		snapclient:       "snapcast",
		// snapserver parses what any client on TCP 1704 sends.
		"snapserver": "snapcast",
		// nqptp parses PTP from the LAN on UDP 319 and 320. Its shared memory for
		// shairport-sync is created mode 0666, so the two users still share it.
		"nqptp": "ptp",
	}
}

// capNetBindService (CAP_NET_BIND_SERVICE, linux/capability.h) lets a non-root process
// bind a port below 1024. syscall does not name it.
const capNetBindService = 10

// procCaps are the capabilities a daemon keeps after dropping root, as ambient ones.
func procCaps() map[string][]uintptr {
	return map[string][]uintptr{"nqptp": {capNetBindService}} // PTP's ports are 319 and 320
}

// decoderUser runs every ffmpeg soundtapd starts: radio streams and announcements, both
// fetched from URLs the LAN can choose.
const decoderUser = "radio"

// The modes of librespot's state: its directories and its stored login are the user's alone.
const (
	spotifyDirMode         = 0o700
	spotifyCredentialsMode = 0o600
)

// runSubprocesses supervises the AirPlay receiver (shairport-sync). Its audio reaches the
// speaker via ALSA "default", which is the source bus the Mixer reads (see
// asound.conf.bus); the arbiter mixes/ducks it. Bluetooth is owned by the init script's
// bt.sh (not here). System bring-up (kernel modules, wifi, dbus, avahi, bt.sh) lives in
// os/overlay/etc/init.d/soundtap; here we keep network receivers running.
// airplayEnabled reports whether to run shairport-sync. An ST20 SCM needs explicit scm-ap2
// bridge mode; every other ST20 mode keeps native BCO AirPlay 1 to avoid an unreachable AP2
// receiver competing for the mDNS name behind BCO NAT.
func airplayEnabled(mode, name string) bool {
	if name == model.ST20 {
		return mode == "scm-ap2"
	}

	return mode != "bco-ap1"
}

// receiverSetup is what the AirPlay and Spotify receivers start from: the speaker's name
// and device ID, librespot's state, and where a new name is published.
type receiverSetup struct {
	name, deviceID string
	spotify        spotifyAccount
	published      identity.NameFiles
}

// runSubprocesses runs the receivers setup describes. integrations says which ones the owner
// has switched on; a value on changed restarts them with the current set. A new name on
// names is published through setup's published files.
func runSubprocesses(
	ctx context.Context, setup *receiverSetup, names <-chan string, changed <-chan struct{},
	integrations func() settings.Integrations, volume func() int, log *slog.Logger,
) {
	name, deviceID := setup.name, setup.deviceID

	modelAirplay := airplayEnabled(os.Getenv("SOUNDTAP_AIRPLAY_MODE"), board.Name)
	if !modelAirplay {
		log.Info("shairport skipped", "mode", os.Getenv("SOUNDTAP_AIRPLAY_MODE"), "model", board.Name)
	}

	conf := shairportConf(shairportBaseConf, shairportRunConf, deviceID, log)
	// Bluetooth is brought up entirely by the init
	// script's /opt/soundtap/bt.sh (TI attach + bluetoothd + bluealsa + pairing agent +
	// per-session source signalling) — running a second BlueZ stack from soundtapd fought
	// bt.sh for the HCI adapter and thrashed on the D-Bus name.
	for {
		enabled := integrations()
		airplay := modelAirplay && enabled.AirPlay()
		log.Info("receivers", "airplay", airplay, "spotify", enabled.Spotify())

		childCtx, cancel := context.WithCancel(ctx)

		var wg sync.WaitGroup
		if airplay {
			wg.Go(func() { runShairport(childCtx, conf, name, log) })
		}

		wg.Go(func() {
			if enabled.Spotify() {
				runLibrespot(childCtx, setup.spotify, name, deviceID, volume, log)
			}
		})

		select {
		case <-ctx.Done():
			cancel()
			wg.Wait()

			return
		case name = <-names:
			cancel()
			wg.Wait()

			setup.published.PublishOrWarn(name, log)

			log.Info("receivers renamed", "name", name)
		case <-changed:
			cancel()
			wg.Wait()
		}
	}
}

// runShairport supervises shairport-sync until ctx ends, once nqptp listens or after
// nqptpWait.
func runShairport(ctx context.Context, conf, name string, log *slog.Logger) {
	args := shairportCommand(conf, name)

	if !waitUntil(ctx, nqptpWait, func() bool { return udpListening(procNetUDP, nqptpControlPort) }) {
		log.Warn("nqptp not ready; AirPlay 2 may fall back to Classic", "after", nqptpWait)
	}

	shairport := daemon("shairport-sync", "nice", func() []string { return args })

	if shairportVerbosity != "" {
		shairport.Out = os.Stderr // the debug output whole, not capped as a child's
	}

	supervise.Run(ctx, log, receivers, sourceAirPlay, shairport)
}

// shairportCommand places AirPlay decoding below the mixer and DAC sink.
func shairportCommand(conf, name string) []string {
	return append([]string{"-n", mediaNice, "shairport-sync"}, shairportArgs(conf, name)...)
}

// runLibrespot supervises librespot until ctx ends, once its state is its user's own and
// the speaker has a route or after librespotRouteWait.
func runLibrespot(
	ctx context.Context, account spotifyAccount, name, deviceID string, volume func() int, log *slog.Logger,
) {
	_, err := exec.LookPath(librespotBin)
	if err != nil {
		log.Warn("not installed, skipping", "bin", librespotBin)

		return
	}

	securePath(account.dir, spotifyDirMode, log)
	securePath(account.systemDir, spotifyDirMode, log)
	securePath(filepath.Join(account.systemDir, "credentials.json"), spotifyCredentialsMode, log)
	// Older builds ran librespot as root and left everything here root's.
	ownTree(account.dir, procUsers()[librespotBin], log)
	ownTree(spotifyStateDir, procUsers()[librespotBin], log)
	// librespot reaches Spotify's servers as it starts and exits at once without a
	// route ("could not initialize spirc"): on every boot it died once and came back
	// 6 s later. A speaker with no route at all (its setup network) starts it anyway.
	routed := waitUntil(ctx, librespotRouteWait, func() bool { return hasDefaultRoute(procNetRoute) })
	if !routed && ctx.Err() == nil {
		log.Info("no default route yet; starting librespot anyway", "after", librespotRouteWait)
	}
	// librespot registers its service with avahi once, under the host name avahi has then;
	// runAfterHostName starts it after soundtapd has given avahi the speaker's own.
	// umask 077 so the credentials librespot writes are the owner's alone;
	// librespot creates them with the default mode.
	// The volume is read at every start, crash restarts included: librespot reports
	// --initial-volume to Spotify clients, and the boot-time level went stale.
	runAfterHostName(ctx, avahiHost, librespotHostWait, log, func(ctx context.Context) {
		supervise.Run(ctx, log, receivers, sourceSpotify, librespotSpec(account, name, deviceID, volume))
	})
}

// librespotSpec is librespot's supervised process, with its Spotify Connect device id.
// The id goes in the environment, not a flag: a librespot from before the id came from
// SoundTap ignores it, where an unknown flag would stop it from starting, and soundtapd
// can be updated without the OS.
func librespotSpec(account spotifyAccount, name, deviceID string, volume func() int) supervise.Spec {
	spec := daemon(librespotBin, "nice", func() []string { return librespotCommand(account, name, volume()) })
	spec.Env = append(spec.Env, "SOUNDTAP_SPOTIFY_DEVICE_ID="+spotifyDeviceID(deviceID))

	return spec
}

// spotifyDeviceID is the Spotify Connect device id for the speaker whose device id is
// deviceID. librespot's own default is the SHA-1 of the name, so two speakers called
// "Keuken" on one Spotify account, one at home and one at the parents', shared an id, and
// the Spotify app hid one of them; a rename gave a speaker a new id too. This one follows
// the box: the same across reboots, renames and reinstalls. A factory reset keeps it too,
// so a speaker that is sold on keeps its Spotify identity. Hashed, in librespot's shape of
// 40 hex digits, so the MAC is not sent raw; a hash of a MAC is no secret, its maker's
// prefix is public and the rest takes little guessing.
func spotifyDeviceID(deviceID string) string {
	sum := sha256.Sum256([]byte("soundtap spotify connect " + deviceID))

	return hex.EncodeToString(sum[:20])
}

// librespotCommand is nice's command line for librespot: at mediaNice, below the Mixer and
// aplay, with umask 077. nice and sh both exec, so the process soundtapd stops is librespot
// itself, and the event hook it runs (spotify-source.sh) inherits the niceness.
//
// librespot has the whole track, not a live stream: whenever the Mixer's jitter buffer has
// room (the start, every track boundary, a skip, a seek) it decodes and resamples as fast as
// the bus FIFO takes it, until that buffer holds seconds again. At full priority that burst
// competed with aplay for the ST20's one CPU, whose ring holds a few hundred milliseconds:
// the likeliest cause of the ST20's pops on Spotify (aplay underruns in /api/health), which
// TuneIn, whose ffmpeg already ran at nice 5, did not have (2026-11-28).
func librespotCommand(account spotifyAccount, name string, volume int) []string {
	return append([]string{"-n", mediaNice, "sh", "-c", `umask 077; exec librespot "$@"`, "librespot"},
		librespotArgs(account, name, volume)...)
}

// snapclient is the Snapcast client binary and its supervised name.
const snapclient = "snapclient"

// mediaDaemons holds the supervised processes that belong to no source (ADR 0121).
//
//nolint:gochecknoglobals // process-wide state: started at boot, restarted and woken by the multiroom code
var mediaDaemons = supervise.NewProcesses()

// runMediaDaemons supervises, for the life of ctx, the daemons that belong to no source:
// nqptp, AirPlay 2's clock, where AirPlay 2 can run, and Snapcast where the init script
// prepared a snapserver configuration: snapserver always, snapclient while snapclientWanted.
// They die with soundtapd, so shairport-sync, which registers with nqptp only at its own
// start, always starts after the nqptp it talks to.
// source is the speaker's current source, which decides where snapclient plays; users is
// who each daemon runs as (procUsers).
func runMediaDaemons(
	ctx context.Context, home string, users map[string]string, source func() string, log *slog.Logger,
) {
	var wg sync.WaitGroup

	run := func(name, bin string, args func() []string) {
		wg.Go(func() {
			supervise.Run(ctx, log, mediaDaemons, name, daemonAs(users, name, bin, args))
		})
	}
	if os.Getenv("SOUNDTAP_AIRPLAY_MODE") == "scm-ap2" {
		run("nqptp", "nqptp", func() []string { return nil })
	} else {
		log.Info("nqptp skipped", "mode", os.Getenv("SOUNDTAP_AIRPLAY_MODE"))
	}

	if conf := os.Getenv("SOUNDTAP_SNAPSERVER_CONF"); conf != "" {
		keep := layoutFor(home).snapserverKeepDir
		seedSnapserverState(snapserverDataDir, keep, log)

		ownTree(snapserverDataDir, users["snapserver"], log)
		go keepSnapserverState(ctx, snapserverDataDir, keep, log)

		run("snapserver", "nice", func() []string { return snapserverArgs(conf) })
		// The arguments are read at every start, so following another speaker is a restart.
		serverFile, clientID := filepath.Join(home, "multiroom-server"), os.Getenv("SOUNDTAP_SNAPCLIENT_ID")

		wg.Go(func() {
			wanted := func() bool { return snapclientWanted(serverFile, source(), anchor.Wanted()) }
			supervise.RunWhileWanted(ctx, wanted, snapclientPoke, func(ctx context.Context) {
				supervise.Run(ctx, log, mediaDaemons, snapclient, daemonAs(users, snapclient, "nice", func() []string {
					return snapclientArgs(serverFile, clientID, source())
				}))
			}, func() { log.Info("snapclient parked: no group to anchor or follow") })
		})
	} else {
		log.Info("snapcast skipped: no snapserver configuration")
	}

	wg.Wait()
}

// mediaNice is the niceness of the media daemons that feed the Mixer or the group but are
// not on the path to the DAC: shairport, the decoder (player.DecoderNice) and librespot
// (librespotCommand); snapserver runs a little above them (snapserverNice). On the ST20's one
// CPU, a multiroom leader at full priority let snapserver and ffmpeg take the CPU aplay
// needed, and aplay ran dry ("underrun!!!", heard as a pop, 2026-11-24). All keep seconds of
// buffer behind them; aplay keeps a ring of a few hundred milliseconds.
const mediaNice = "5"

// snapserverNice is snapserver's niceness: below the Mixer and aplay, as mediaNice is, but above
// the decoder and the other feeders. A leader streams to every listener in real time, so its
// share is what the group plays on. At mediaNice, against soundtapd at 0 and ffmpeg at 5, a
// Wireless Link leading three listeners gave snapserver about the 18 to 20 % it needs and no
// more: any burst in soundtapd, a page load or a title refresh, cost every listener sound. At 2
// (weight 655 against aplay's 1024) aplay still comes first.
const snapserverNice = "2"

// snapserverArgs is nice's command line for snapserver.
func snapserverArgs(conf string) []string {
	return []string{"-n", snapserverNice, "snapserver", "-c", conf}
}

// snapclientPoke tells the snapclient gate (RunWhileWanted) to look again whether it runs.
//
//nolint:gochecknoglobals // process-wide state: every multiroom change pokes the one snapclient gate
var snapclientPoke = make(chan struct{}, 1)

// pokeSnapclient starts or parks snapclient as snapclientWanted now says. It never blocks.
func pokeSnapclient() {
	select {
	case snapclientPoke <- struct{}{}:
	default: // a poke is pending and will read the state then
	}
}

// anchor is this speaker's demand for its silent group anchor.
//
//nolint:gochecknoglobals // process-wide state: the group code wants it, the snapclient gate reads it
var anchor = multiroom.NewAnchorDemand(multiroom.AnchorHold, pokeSnapclient)

// restartSnapclient makes snapclient re-read which server it follows, starting it if it
// is parked and now wanted.
func restartSnapclient() {
	chainSession.Add(1) // a new follow session: runChainMeter forgets the old chain
	pokeSnapclient()
	mediaDaemons.Restart(snapclient)
}

// followYielded is set once a follower has handed the bus to another source, from the
// handoff until the source change that follows it: snapclient then counts as following
// nobody (followingSource).
//
//nolint:gochecknoglobals // process-wide state: the receivers' handoff sets it, the ownership loop clears it
var followYielded atomic.Bool

// followingSource is source as snapclient's gate and arguments read it: no source while a
// follower has yielded.
func followingSource(source func() string) func() string {
	return func() string {
		if followYielded.Load() {
			return ""
		}

		return source()
	}
}

// yieldFollow stops a follower's snapclient before another source takes the amp: the
// MULTIROOM preempt in the receivers' handoff. Leaving the group waited for the ownership
// loop to see the new source, and until then snapclient wrote the leader's stream into the
// bus next to the new source. The restart waits for the old snapclient to exit; what
// starts again, if anything, is the silent anchor. source is the speaker's: once it is no
// longer MULTIROOM the handoff is over (the player loop's preempt after the state change)
// and the flag, which switchSource has cleared by then, stays clear.
func yieldFollow(source func() string) {
	if source() != sourceMultiroom {
		return
	}

	followYielded.Store(true)
	restartSnapclient()
}

// wakeSnapclient starts snapclient at once if it is parked or waiting out a crash backoff:
// a follower whose group was in standby joins the moment the leader plays.
func wakeSnapclient() {
	pokeSnapclient()
	mediaDaemons.Wake(snapclient)
}

// snapclientWanted reports whether snapclient runs at all: while this speaker follows
// another one on MULTIROOM, or while it wants its anchor (multiroom.AnchorDemand: it leads
// a group or is about to). In plain standby, and in its group's standby as a follower, it
// is parked: the anchor alone woke 35 times a second to write silence into /dev/null.
func snapclientWanted(serverFile, source string, anchorWanted bool) bool {
	return anchorWanted || followedHost(serverFile, source) != ""
}

// snapclientArgs is nice's command line for one snapclient, pointed where serverFile says
// while source is MULTIROOM. On any other source it is the anchor, which runs only while
// this speaker leads a group or is about to (snapclientWanted): a follower in the group's
// standby keeps its follow but not the leader's silent stream, which kept the whole chain
// busy, and parks; the leader's wake switches the source, which starts this again.
//
// Following nobody, it is the silent group anchor: tcp://127.0.0.1:1704 rendered into
// /dev/null, there so snapserver holds this speaker's group for SetMember. This speaker's Mixer already
// drives the card; a client that played here would fight it for the PCM. The anchor takes
// the stream's own format, since resampling into /dev/null cost the ST20 a third of its CPU
// (2026-09-24), and runs at nice 19: at full priority it took the CPU librespot needs at
// every track start on a Spotify leader (2026-09-29). The stream is FLAC (ADR 0013), so the
// anchor decodes it as every follower does; snapclient has no way to receive without
// decoding. That is libFLAC's cheap direction, estimated at 1-2 % of the CPU, still to be
// measured on a leader.
//
// Following another speaker, it writes that speaker's stream into the bus FIFO, which the
// Mixer reads at audio.SampleRate. The channel field must be "*": snapclient 0.35 exits on
// a number.
func snapclientArgs(serverFile, id, source string) []string {
	if id == "" {
		id = "soundtap-local"
	}

	common := []string{"--mixer", "none", "--logsink", "stderr", "--logfilter", "*:warning", "--hostID", id}

	if host := followedHost(serverFile, source); host != "" {
		follower := []string{
			"-n", "0", snapclient, "--player", "file:filename=" + busPath(),
			"--sampleformat", strconv.Itoa(audio.SampleRate) + ":16:*",
		}
		args := make([]string, 0, len(follower)+len(common)+1)
		args = append(args, follower...)
		args = append(args, common...)
		// Group measurement build only: a follower logs its clock, its hard syncs and the
		// seconds it has no chunk (snapclient's info lines, at most one a second each).
		args[slices.Index(args, "*:warning")] = "*:info"

		return append(args, "tcp://"+host+":1704")
	}

	silent := []string{"-n", "19", snapclient, "--player", "file:filename=/dev/null"}
	args := make([]string, 0, len(silent)+len(common)+1)
	args = append(args, silent...)
	args = append(args, common...)

	return append(args, "tcp://127.0.0.1:1704")
}

// followedHost is the other speaker snapclient follows while source is MULTIROOM, "" when
// it follows nobody, follows this speaker itself, or the source is another one. The address
// is serverFile's first line (the leader's id follows it). Whatever is in it, only these
// characters reach the command line.
func followedHost(serverFile, source string) string {
	if source != sourceMultiroom {
		return ""
	}

	b, err := os.ReadFile(serverFile)
	if err != nil {
		return ""
	}

	line, _, _ := strings.Cut(string(b), "\n")

	host := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || strings.ContainsRune(".:_-", r) {
			return r
		}

		return -1
	}, line)
	if host == "127.0.0.1" || host == "localhost" {
		return ""
	}

	return host
}

// spotifyAccount is librespot's state: its cache and credentials in dir, its system cache,
// which holds the Connect login, in systemDir. It lets the web UI forget that login.
type spotifyAccount struct {
	dir, systemDir string
	helper         *rootd.Client // soundtap-root (rootHelper), nil when soundtapd removes the login itself
}

// spotifyAccountAt is librespot's state beside home (homeLayout's spotifyDir and
// spotifySystemDir).
func spotifyAccountAt(home string) spotifyAccount {
	layout := layoutFor(home)

	return spotifyAccount{dir: layout.spotifyDir, systemDir: layout.spotifySystemDir, helper: rootHelper}
}

// Forget deletes the stored credentials and restarts librespot, which comes back
// unpaired and waits for the Spotify app again.
func (a spotifyAccount) Forget() error {
	err := removeSpotifyLogin(a.helper, a.systemDir)
	if err != nil {
		return fmt.Errorf("forget the Spotify login: %w", err)
	}

	receivers.Restart(sourceSpotify)

	return nil
}

// removeSpotifyLogin removes librespot's stored login; none stored is a success. The
// file is in a directory only librespot's user may write, so soundtap-root removes it
// when soundtapd runs as its own user (ADR 0066).
func removeSpotifyLogin(helper *rootd.Client, systemDir string) error {
	if helper != nil {
		err := helper.ForgetSpotifyLogin()
		if err != nil {
			return fmt.Errorf("through soundtap-root: %w", err)
		}

		return nil
	}

	err := os.Remove(filepath.Join(systemDir, "credentials.json"))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing the login: %w", err)
	}

	return nil
}

// librespotDither is none: the default TPDF dither draws a random number and a square root
// for every sample on the SoundTouch 20's single core, and the ALSA rate converter after it
// computes every sample anew anyway.
const librespotDither = "none"

// librespotVolumeMax is the top of librespot's --initial-volume, a percentage.
const librespotVolumeMax = 100

// librespotArgs are librespot's arguments, with its state in account's directories.
func librespotArgs(account spotifyAccount, name string, volume int) []string {
	volume = min(max(volume, 0), librespotVolumeMax)

	return []string{
		"-q", "--name", name, "--device-type", "speaker", "--backend", "alsa",
		"--device", "default", "--disable-gapless", "--mixer", "softvol", "--volume-ctrl", "fixed",
		"--initial-volume", strconv.Itoa(volume),
		"--bitrate", "320", "--disable-audio-cache", "--cache", account.dir + "/cache",
		"--system-cache", account.systemDir, "--emit-sink-events",
		"--onevent", "/opt/soundtap/spotify-source.sh",
		"--dither", librespotDither,
	}
}

const (
	spotifyDrainQuiet = 100 * time.Millisecond
	spotifyDrainMax   = 1500 * time.Millisecond
)

// busQuietPolls is how many times waitBusQuiet looks within quiet.
const busQuietPolls = 4

// waitBusQuiet returns once no source has written to the bus for quiet, or after maxWait.
// It watches the bus itself, not the playout: SourceBytes keeps moving while the jitter
// buffer plays what an already stopped writer left, so every handoff waited its full
// maxWait with the old source still audible (2026-12-11). A full jitter buffer stops the
// feeder reading, so call it after a Flush.
func waitBusQuiet(health func() audio.Health, quiet, maxWait time.Duration) {
	poll := quiet / busQuietPolls

	last, still := health().BusBytes, time.Duration(0)
	for end := time.Now().Add(maxWait); time.Now().Before(end) && still < quiet; {
		time.Sleep(poll)

		if b := health().BusBytes; b != last {
			last, still = b, 0
		} else {
			still += poll
		}
	}
}
