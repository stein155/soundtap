// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// The self-test after an update (ADR 0158). Once the first boot on a new version is
// confirmed and has run a few minutes, soundtapd looks at itself once: services up, the
// clock set, the stores read, the group kept. It reads what the speaker already knows; it
// plays nothing, restarts nothing and changes no setting. The result is kept in the home
// until the next version replaces it and quoted in the support bundle. The app shows it
// nowhere: a part that does not work shows under What's wrong? (GET /api/checks).

const (
	// selfTestFile keeps the last self-test in the speaker's home.
	selfTestFile = "selftest.json"
	selfTestMode = 0o644
	// selfTestRestarts is how many restarts of one media daemon since soundtapd started
	// count as one that keeps stopping.
	selfTestRestarts = 3
	// selfTestFlowWait is how long the self-test watches the Mixer write to the DAC. Awake, it
	// writes silence too, so the count moves within a block whenever the path runs.
	selfTestFlowWait = time.Second
	// selfTestTimeout bounds each read that can wait: Spotify's control API, the network link.
	selfTestTimeout = 5 * time.Second
)

// What the self-test found of the network: on Wi-Fi, or lost (no link). On a wire it is left
// empty and the network check out.
const (
	selfNetWifi = "wifi"
	selfNetLost = "lost"
	// selfNetSetup: on its own setup network, not set up yet (a first install from USB) or
	// dropped there. The self-test is not kept then and runs again at the next boot.
	selfNetSetup = "setup"
)

// selfTest is GET /api/selftest and selftest.json: which version was tested, when, what was
// found, and whether it counts as seen. It is kept seen from the start: an older app shows an
// unseen one as a notice after the update.
type selfTest struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	Checks  []check   `json:"checks"`
	Seen    bool      `json:"seen"`
}

// selfTestFacts is what the self-test decides from, read by Server.selfTestFacts: the facts
// of GET /api/checks (ADR 0157), and what only an update needs looked at.
type selfTestFacts struct {
	checkFacts

	// audioKnown is false where soundtapd runs without an audio path to watch, or while the
	// Mixer pump rests.
	audioKnown, audioFlows bool
	// network: "wifi" (on its network), "lost" (no network), "setup" (on its setup network),
	// "" on a cable.
	network string
	// spotifyOn is Spotify Connect switched on; spotifyUp its control API answering.
	spotifyOn, spotifyUp bool
	// daemons is each supervised daemon soundtapd wants running: whether it runs now.
	daemons        map[string]bool
	daemonRestarts map[string]uint64
	// bluetooth: the model can have it; btUp an adapter is there; btBefore it was there at the
	// last self-test, so an ST20 sold without Bluetooth is not flagged for it.
	bluetooth, btUp, btBefore bool
	storesRead                bool
	// followedBefore is the leader this speaker followed when soundtapd started, followed now.
	followedBefore, followed string
}

// decideSelfTest turns facts into the checks, in a fixed order, the failing ones first. A
// check that does not apply to this speaker is left out. The ids it shares with GET
// /api/checks (restarts, amp, clock, spotify, airplay, multiroom) name the same parts there.
// The self-test is stricter: one soundtapd restart already fails it, and it carries no action
// (its lines are text only).
func decideSelfTest(facts *selfTestFacts) []check {
	var out []check

	add := func(checkID string, good bool) {
		status := checkFail
		if good {
			status = checkOK
		}

		out = append(out, check{ID: checkID, Status: status})
	}

	add("restarts", facts.restarts == 0)
	add("amp", !facts.ampFault)

	if facts.audioKnown {
		add("audio", facts.audioFlows)
	}

	if facts.network != "" {
		add("network", facts.network == selfNetWifi)
	}

	if facts.spotifyOn {
		_, good := facts.daemonsOK("librespot")
		add("spotify", facts.spotifyUp && good)
	}

	if wanted, good := facts.daemonsOK("shairport-sync", "nqptp"); wanted {
		add("airplay", good)
	}

	if facts.bluetooth && (facts.btUp || facts.btBefore) {
		add("bluetooth", facts.btUp)
	}

	if wanted, good := facts.daemonsOK("snapserver", "snapclient"); wanted {
		add("multiroom", good)
	}

	if facts.firmware {
		add("clock", facts.clockSet)
	}

	add("settings", facts.storesRead)

	if facts.followedBefore != "" {
		add("group", facts.followed == facts.followedBefore)
	}

	slices.SortStableFunc(out, func(a, b check) int {
		return cmp.Compare(a.Status, b.Status) // "fail" before "ok"
	})

	return out
}

// daemonsOK reports whether a supervisor runs any of names (wanted) and whether each of those
// runs now, did not keep stopping and is not resting after a crash loop (good).
func (f *selfTestFacts) daemonsOK(names ...string) (bool, bool) {
	wanted, good := false, true

	for _, name := range names {
		up, found := f.daemons[name]
		if found {
			wanted = true
			good = good && up && f.daemonRestarts[name] < selfTestRestarts && !slices.Contains(f.resting, name)
		}
	}

	return wanted, good
}

// checked reports whether the check id is in checks, passed or not.
func checked(checks []check, id string) bool {
	return slices.ContainsFunc(checks, func(c check) bool { return c.ID == id })
}

// SinkFlow is the Mixer's count of bytes written to the DAC, and whether its pump rests: idle
// in standby it stops (audio_rest.go), and the count stands still without anything wrong.
type SinkFlow func() (sinkBytes uint64, resting bool)

// selfTestFacts reads what the self-test needs. sink is nil where soundtapd runs without its
// audio path.
func (s *Server) selfTestFacts(ctx context.Context, sink SinkFlow, before *selfTest) selfTestFacts {
	checksCtx, cancel := context.WithTimeout(ctx, checksTimeout)
	defer cancel()

	facts := selfTestFacts{
		checkFacts:     s.checkFacts(checksCtx),
		daemons:        counters.DaemonsUp(),
		daemonRestarts: counters.DaemonRestarts(),
		bluetooth:      slices.Contains(s.capabilities, "bluetooth"),
		btUp:           s.bluetoothPresent(),
		btBefore:       before != nil && checked(before.Checks, "bluetooth"),
		storesRead:     true,
		followedBefore: s.followAtStart,
		followed:       s.followedHost(),
	}

	for _, store := range s.storeLoadErrs() {
		facts.storesRead = facts.storesRead && store.err == nil
	}

	if sink != nil {
		facts.audioKnown, facts.audioFlows = watchSink(ctx, sink)
	}

	if s.settings != nil && s.spotify != nil {
		facts.spotifyOn = s.settings.Get().Integrations.Spotify()
		if facts.spotifyOn {
			spotifyCtx, cancel := context.WithTimeout(ctx, selfTestTimeout)
			facts.spotifyUp = s.spotify.Status(spotifyCtx).Available

			cancel()
		}
	}

	facts.network = s.selfTestNetwork(ctx)

	return facts
}

// watchSink watches the Mixer write to the DAC for selfTestFlowWait: whether there is
// anything to judge (a resting pump writes nothing by design) and whether the count moved.
func watchSink(ctx context.Context, sink SinkFlow) (bool, bool) {
	from, restFrom := sink()

	sleepCtx(ctx, selfTestFlowWait)

	to, restTo := sink()

	return !restFrom && !restTo, to != from
}

// selfTestNetwork is the network as the self-test sees it: selfNetWifi, selfNetLost,
// selfNetSetup, or "" on a cable.
func (s *Server) selfTestNetwork(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, selfTestTimeout)
	defer cancel()

	net, err := s.backend.NetworkInfo(ctx)

	switch {
	case err != nil || net == nil:
		return selfNetLost
	case net.IP == speakerstate.SetupAPAddress:
		return selfNetSetup
	case net.Type == selfNetWifi:
		return selfNetWifi
	default: // on a wire: no Wi-Fi to check
		return ""
	}
}

// sleepCtx waits d, or less when ctx ends first.
func sleepCtx(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func (s *Server) selfTestPath() string { return filepath.Join(s.homeDir, selfTestFile) }

// readSelfTest is the kept self-test; nil when there is none or it does not read.
func (s *Server) readSelfTest() *selfTest {
	raw, err := os.ReadFile(s.selfTestPath())
	if err != nil {
		return nil
	}

	var st selfTest
	if json.Unmarshal(raw, &st) != nil {
		return nil
	}

	return &st
}

// selfTestVersion is the version a self-test is kept for: the release the image carries.
func (s *Server) selfTestVersion() string {
	osVersion, _ := s.osBuild()

	return cmp.Or(osVersion, s.version)
}

// RunSelfTest runs the self-test once per version (ADR 0158): it returns at once when the
// running version already has one. soundtapd calls it a few minutes into a confirmed boot.
func (s *Server) RunSelfTest(ctx context.Context, sink SinkFlow) {
	version := s.selfTestVersion()
	before := s.readSelfTest()

	if before != nil && before.Version == version {
		return
	}

	facts := s.selfTestFacts(ctx, sink, before)
	// Stopped halfway (a reboot, the power key), the reads came back short: kept, they would
	// show failures that are not there, and this version would not be tested again.
	if ctx.Err() != nil {
		return
	}

	if facts.network == selfNetSetup {
		s.log.Info("self-test after the update waits: the speaker is on its setup network")

		return
	}

	result := selfTest{
		Version: version, At: s.wallClock().UTC(), Checks: decideSelfTest(&facts), Seen: true,
	}

	s.selfTestMu.Lock()
	defer s.selfTestMu.Unlock()

	err := atomicjson.Write(s.selfTestPath(), result, selfTestMode)
	if err != nil {
		s.log.Warn("self-test after the update not kept", "err", err)

		return
	}

	failed := []string{}

	for _, c := range result.Checks {
		if c.Status != checkOK {
			failed = append(failed, c.ID)
		}
	}

	s.log.Info("self-test after the update", "version", version, "failed", failed)
}

// getSelfTest is GET /api/selftest: the kept self-test, or null before the first one.
func (s *Server) getSelfTest(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"selfTest": s.readSelfTest()})
}

// selfTestSeen is POST /api/selftest/seen: a client showed it, so it is not shown again. The
// self-test is kept seen from the start; this stays for older apps.
func (s *Server) selfTestSeen(w http.ResponseWriter, _ *http.Request) {
	s.selfTestMu.Lock()
	defer s.selfTestMu.Unlock()

	kept := s.readSelfTest()
	if kept == nil {
		apiError(w, http.StatusNotFound, "no self-test")

		return
	}

	if !kept.Seen {
		kept.Seen = true

		err := atomicjson.Write(s.selfTestPath(), kept, selfTestMode)
		if err != nil {
			s.fail(w, "marking the self-test seen failed", err)

			return
		}
	}

	writeOK(w)
}

// writeDebugSelfTest quotes the kept self-test in the support bundle.
func (s *Server) writeDebugSelfTest(out *strings.Builder) {
	out.WriteString("\n== self-test after update ==\n")

	raw, err := os.ReadFile(s.selfTestPath())
	if errors.Is(err, os.ErrNotExist) {
		out.WriteString("none\n")

		return
	}

	if err != nil {
		out.WriteString(err.Error() + "\n")

		return
	}

	out.Write(raw)
	out.WriteString("\n")
}
