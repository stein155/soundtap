// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/stein155/soundtap/app/internal/counters"
	"github.com/stein155/soundtap/app/internal/hw/battery"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/update"
)

// GET /api/checks (ADR 0157): what is wrong with the speaker, in a form the app can say in
// plain words. Each check is read from what the speaker already knows (the health report,
// the network, the clock, the cached release list); none of them plays, restarts or changes
// anything. The app words each check by its id in the owner's language and puts a button
// beside it for its action; a press on that button is the only thing that does anything.

// The states of a check.
const (
	checkOK   = "ok"
	checkWarn = "warn"
	checkFail = "fail"
)

// The actions a check can suggest, each a button in the app. None is a plain sentence only.
const (
	actWifi    = "wifi"    // open the Wi-Fi page
	actUpdate  = "update"  // open the Updates page
	actRestart = "restart" // POST /api/reboot, behind the press
	actSupport = "support" // download the support bundle, behind the press
)

const (
	// checksTimeout bounds the one backend read behind GET /api/checks: the network link.
	checksTimeout = 3 * time.Second
	// checksRestarts is how many soundtapd restarts in one boot are worth telling the owner.
	checksRestarts = 2
)

// check is one line of GET /api/checks.
type check struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Action string `json:"action,omitempty"`
}

// checkFacts is what the checks are decided from, read by Server.checkFacts.
type checkFacts struct {
	// wifiSignal is the link's "excellent" to "poor"; empty on Ethernet or when unknown.
	wifiSignal string
	// firmware is a flashed speaker: only there is the clock set by NTP and updates offered.
	firmware bool
	clockSet bool
	// newer is a newer release on offer; known is whether the release list answered.
	newer, known bool
	updatable    bool
	volatile     bool // /mnt/nv is the tmpfs on a boot that should have flash under it
	diskLow      bool
	memLow       bool
	ampFault     bool
	battery      *battery.Status
	restarts     uint64   // soundtapd restarts this boot
	resting      []string // media daemons crash-looped and put to rest now
	problems     int      // faults soundtapd found in itself, a store that did not read among them
}

// daemonCheck is the check a resting media daemon shows as: what the owner knows it by.
func daemonCheck(name string) string {
	switch name {
	case "librespot":
		return "spotify"
	case "shairport-sync", "nqptp":
		return "airplay"
	case "snapclient", "snapserver":
		return "multiroom"
	}

	return "service"
}

// decideChecks turns facts into the list, the failing first, then the warnings, then the
// passing ones. A check that does not apply to this speaker is left out.
func decideChecks(facts *checkFacts) []check {
	pass := func(ok bool, id, bad, action string) check {
		if ok {
			return check{ID: id, Status: checkOK}
		}

		return check{ID: id, Status: bad, Action: action}
	}

	var out []check

	if facts.wifiSignal != "" {
		out = append(out, pass(facts.wifiSignal != "poor", "wifi", checkWarn, actWifi))
	}

	if facts.firmware {
		out = append(out, pass(facts.clockSet, "clock", checkWarn, actWifi))
	}

	if facts.firmware && facts.updatable && facts.known {
		out = append(out, pass(!facts.newer, "update", checkWarn, actUpdate))
	}

	out = append(out, pass(!facts.volatile, "storage", checkFail, actSupport))

	if facts.updatable {
		out = append(out, pass(!facts.diskLow, "space", checkWarn, actSupport))
	}

	out = append(out,
		pass(!facts.memLow, "memory", checkWarn, actRestart),
		pass(!facts.ampFault, "amp", checkFail, actRestart))

	if bat := facts.battery; bat != nil {
		out = append(out, pass(bat.Present && bat.Fault == 0, "battery", checkFail, actSupport))
		if bat.Present && bat.Fault == 0 {
			out = append(out, pass(!bat.Low, "battery-low", checkWarn, ""))
		}
	}

	out = append(out, pass(facts.restarts < checksRestarts, "restarts", checkWarn, actSupport))

	seen := map[string]bool{}

	for _, name := range facts.resting {
		if id := daemonCheck(name); !seen[id] {
			seen[id] = true

			// Mostly the internet gone for a while (librespot cannot reach Spotify): supervise
			// tries again after its rest, so a warning, with a restart for one that stays away.
			out = append(out, check{ID: id, Status: checkWarn, Action: actRestart})
		}
	}

	out = append(out, pass(facts.problems == 0, "fault", checkWarn, actSupport))

	// Each state's place in the list: fail, warn, ok.
	order := []string{checkFail, checkWarn, checkOK}

	slices.SortStableFunc(out, func(a, b check) int {
		return cmp.Compare(slices.Index(order, a.Status), slices.Index(order, b.Status))
	})

	return out
}

// checkFacts reads what the checks need. The health report is the cached one /api/health
// gives; the release list is the one /api/releases fetched, read only while it is fresh and
// not being fetched again, so a slow GitHub never holds the answer up.
func (s *Server) checkFacts(ctx context.Context) checkFacts {
	report := s.health.get(ctx, s.collectHealth)
	facts := checkFacts{
		volatile: volatileStorage(sysPath(s.sysRoot, "/proc/mounts")) && !s.ramRecoveryBoot(),
		diskLow:  report.Disk.low(),
		memLow:   report.Memory.TotalBytes > 0 && report.Memory.AvailableBytes < memLowBytes,
		ampFault: report.AmpFault,
		battery:  report.Battery,
		restarts: report.Counters.SoundtapdRestarts,
		resting:  counters.Resting(),
	}

	if s.daemonProblems != nil {
		facts.problems = len(s.daemonProblems())
	}

	// A settings file from a newer build is the owner's own downgrade: /api/health says the
	// settings are read-only, but it is no fault to send a support bundle for.
	for _, store := range s.storeLoadErrs() {
		if store.err != nil && !errors.Is(store.err, settings.ErrNewerSchema) {
			facts.problems++
		}
	}

	net, err := s.backend.NetworkInfo(ctx)
	if err == nil && net != nil && net.Type == "wifi" {
		facts.wifiSignal = net.Signal
	}

	if s.update == nil {
		return facts
	}

	facts.firmware = s.update.Mode() == update.ModeFirmware
	facts.updatable = s.update.Updatable()
	facts.clockSet = s.clockSet(s.wallClock())

	if facts.firmware && facts.updatable {
		osVersion, _ := s.osBuild()

		var rel *update.Release

		rel, facts.known = s.update.CachedLatestCore(osVersion)
		facts.newer = rel != nil
	}

	return facts
}

func (s *Server) getChecks(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), checksTimeout)
	defer cancel()

	facts := s.checkFacts(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"checks": decideChecks(&facts)})
}
