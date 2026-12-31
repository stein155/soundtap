// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/radiobrowser"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/tunein"
	"github.com/stein155/soundtap/app/internal/web"
	"github.com/stein155/soundtap/app/internal/wifi"
)

// sourceRadioBrowser is the source stock gives a preset from Radio Browser.
const sourceRadioBrowser = "RADIO_BROWSER"

// stockPendingName is the file in soundtapd's home that holds stock's Radio Browser
// presets until their stream address is looked up (ADR 0129).
const stockPendingName = "stock-presets-pending.json"

// The pending file's format, and how the lookups are paced.
const (
	stockPendingVersion = 1
	stockPendingMode    = 0o600
	// stockPendingMaxAge is how long a preset is looked up for before it is given up.
	stockPendingMaxAge = 7 * 24 * time.Hour
	// stockLookupFirstRetry is the wait after the first round that left presets waiting;
	// it doubles up to stockLookupRetry. There is no signal for "the network is up", and
	// on the first start the network comes up some time after the takeover.
	stockLookupFirstRetry = 30 * time.Second
	stockLookupRetry      = 10 * time.Minute
	stockLookupGrowth     = 2
)

// buildEpochPath holds the build's time, which init sets the clock to on a boot with no
// saved clock, such as the first one after an install from stock.
const buildEpochPath = "/etc/soundtap-build-epoch"

// buildClockGrace is how long after the build's time a preset counts as dated by init's
// build clock rather than by NTP: the takeover runs in the boot's first minutes.
const buildClockGrace = time.Hour

// saneClockFloor is the earliest time a speaker's clock is believed: before NTP it may
// read 1970, and a preset first seen then would be given up at once.
func saneClockFloor() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

// pendingStockPreset is one of stock's Radio Browser presets waiting for its lookup.
type pendingStockPreset struct {
	Slot int    `json:"slot"`
	UUID string `json:"uuid"`
	Name string `json:"name"`
	Logo string `json:"logo,omitempty"`
	// FirstSeen is when the takeover wrote it down, or the first lookup round after it once
	// NTP had set the clock; zero until then.
	FirstSeen time.Time `json:"firstSeen,omitzero"`
}

// pendingStockFile is the pending file.
type pendingStockFile struct {
	Version int                  `json:"version"`
	Presets []pendingStockPreset `json:"presets"`
}

// errPendingVersion is a pending file of a format this build does not know.
var errPendingVersion = errors.New("unknown version")

// trustedNow is now when the clock can date a preset: NTP set it this boot (synced, as
// clocksync.Synced reports) and it reads later than saneClockFloor. Otherwise it is zero,
// which leaves the preset undated: on the first boot after an install from stock init sets
// the clock to the build's time, and a preset dated by it would be given up at the first
// failed lookup once NTP moves the clock on by more than a week.
func trustedNow(now time.Time, synced func() bool) time.Time {
	if now.Before(saneClockFloor()) || !synced() {
		return time.Time{}
	}

	return now
}

// readBuildEpoch reads the build's time from path: zero when it does not read.
func readBuildEpoch(path string) time.Time {
	data, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}

	secs, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || secs <= 0 {
		return time.Time{}
	}

	return time.Unix(secs, 0).UTC()
}

// recordPendingStockPresets writes stock's Radio Browser presets down for the lookups, dated
// now (trustedNow: zero leaves them undated). A preset already waiting for the same station
// keeps the time it was first seen, so a takeover that runs again does not restart its week.
func recordPendingStockPresets(path string, pending []pendingStockPreset, now time.Time, log *slog.Logger) {
	if len(pending) == 0 {
		return
	}

	before, _ := readPendingStockPresets(path)

	out := make([]pendingStockPreset, 0, len(pending))
	for _, preset := range pending {
		preset.FirstSeen = time.Time{}
		if !now.Before(saneClockFloor()) {
			preset.FirstSeen = now.UTC()
		}

		for _, old := range before.Presets {
			if old.Slot == preset.Slot && old.UUID == preset.UUID && !old.FirstSeen.IsZero() {
				preset.FirstSeen = old.FirstSeen
			}
		}

		out = append(out, preset)
	}

	err := atomicjson.Write(path, pendingStockFile{Version: stockPendingVersion, Presets: out}, stockPendingMode)
	if err != nil {
		log.Warn("stock presets for Radio Browser not written down", "path", path, "err", err)
	}
}

// readPendingStockPresets reads the pending file: found false for no file.
func readPendingStockPresets(path string) (pendingStockFile, error) {
	var file pendingStockFile

	data, found, err := atomicjson.Read(path)
	if err != nil || !found {
		return file, err //nolint:wrapcheck // Read names the path and the cause
	}

	err = json.Unmarshal(data, &file)
	if err != nil {
		return pendingStockFile{}, fmt.Errorf("parse %s: %w", path, err)
	}

	if file.Version != stockPendingVersion {
		return file, fmt.Errorf("%s: %w %d", path, errPendingVersion, file.Version)
	}

	return file, nil
}

// stockLookups stores stock's Radio Browser presets once their stream address is known. A
// preset whose uuid Radio Browser no longer knows is looked for by its name: on TuneIn, then
// on Radio Browser (stock_byname.go). Close ends them for a factory reset: a round still in
// flight then never writes the pending file back after the reset removed it.
type stockLookups struct {
	path string
	// resolve looks a station up (radiobrowser.Client.Station).
	resolve func(ctx context.Context, uuid string) (radiobrowser.Station, error)
	// searchTuneIn searches TuneIn's stations for a name (tunein.Client.Search).
	searchTuneIn func(ctx context.Context, name string) ([]tunein.Station, error)
	// searchByName lists Radio Browser's stations of exactly a name (radiobrowser.Client.ByName).
	searchByName func(ctx context.Context, name string) ([]radiobrowser.Station, error)
	// country is the speaker's country, two capitals, "" when unknown: a station of that
	// country is preferred among Radio Browser's of the same name.
	country func() string
	// slotHeld reports whether a slot holds a preset, so a held one is not looked up.
	slotHeld func(ctx context.Context, slot int) bool
	// store stores a preset at location (a stream address, or a TuneIn station's
	// /v1/playback/station/ location) in a slot only while it is empty (StorePresetIfEmpty).
	store func(ctx context.Context, slot int, location, name, logo string) (bool, error)
	now   func() time.Time
	// synced reports whether NTP set the clock this boot (clocksync.Synced): only then does
	// a preset get its date.
	synced func() bool
	// buildEpoch is the build's time (readBuildEpoch): a preset dated before it, or within
	// buildClockGrace after it, may have been dated by init's build clock (as builds before
	// this check did) and is dated again; at worst its week starts again after an update.
	buildEpoch time.Time
	log        *slog.Logger

	mu     sync.Mutex // held over a write of the pending file and over Close
	closed bool
	cancel context.CancelFunc // ends run's context; nil when nothing runs
}

// Close ends the lookups: no write of the pending file comes after it, and a round in flight
// stops at its next preset.
func (l *stockLookups) Close() error {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()

	if l.cancel != nil {
		l.cancel()
	}

	return nil
}

// noLookups is the Closer of lookups that never started: nothing waited.
type noLookups struct{}

func (noLookups) Close() error { return nil }

// startStockPresetLookups looks stock's Radio Browser presets up in the background while
// any wait, at every start and then with a growing pause, up to every ten minutes. A
// factory reset closes what it returns before it removes the pending file.
func startStockPresetLookups(
	ctx context.Context, home string, state *speakerstate.Speaker, log *slog.Logger,
) io.Closer {
	path := filepath.Join(home, stockPendingName)

	_, err := os.Stat(path)
	if err != nil {
		return noLookups{} // nothing waits: the usual case
	}

	ctx, cancel := context.WithCancel(ctx)

	client := radiobrowser.New("SoundTap/" + strings.TrimPrefix(version, "app-v"))
	lookups := &stockLookups{
		path:         path,
		resolve:      client.Station,
		searchTuneIn: tunein.New().Search,
		searchByName: client.ByName,
		country:      sync.OnceValue(wifi.ManufacturingCountry),
		slotHeld: func(ctx context.Context, slot int) bool {
			presets, err := state.Presets(ctx)
			if err != nil {
				return false // StorePresetIfEmpty checks again
			}

			for _, preset := range presets {
				if preset.Slot == slot {
					return true
				}
			}

			return false
		},
		store: func(ctx context.Context, slot int, location, name, logo string) (bool, error) {
			return state.StorePresetIfEmpty(ctx, slot, sourceTuneIn, "stationurl", location, name, logo)
		},
		now:        time.Now,
		synced:     clocksync.Synced,
		buildEpoch: readBuildEpoch(buildEpochPath),
		log:        log.With("comp", "stock-presets"),
		cancel:     cancel,
	}

	goSafe("stockPresetLookups", func() { lookups.run(ctx, sleepCtx) })

	return lookups
}

// run looks up until nothing waits, waiting between rounds with wait.
func (l *stockLookups) run(ctx context.Context, wait func(context.Context, time.Duration) bool) {
	pause := stockLookupFirstRetry

	for l.round(ctx) {
		if !wait(ctx, pause) {
			return
		}

		pause = min(stockLookupGrowth*pause, stockLookupRetry)
	}
}

// load reads the presets that wait: none when nothing waits. A file that does not read is
// logged and removed, a newer format left alone.
func (l *stockLookups) load() []pendingStockPreset {
	file, err := readPendingStockPresets(l.path)

	switch {
	case errors.Is(err, errPendingVersion) && file.Version > stockPendingVersion:
		l.log.Warn("stock presets for Radio Browser: a newer format, left alone", "path", l.path, "err", err)

		return nil
	case errors.Is(err, atomicjson.ErrUnreadable):
		l.log.Warn("stock presets for Radio Browser not read", "path", l.path, "err", err)

		return nil
	case err != nil:
		l.log.Warn("stock presets for Radio Browser not read; removed", "path", l.path, "err", err)
		_ = os.Remove(l.path)

		return nil
	case len(file.Presets) == 0:
		_ = os.Remove(l.path)

		return nil
	}

	return file.Presets
}

// round tries every waiting preset once and reports whether any still waits.
func (l *stockLookups) round(ctx context.Context) bool {
	presets := l.load()
	if len(presets) == 0 {
		return false
	}

	now := l.now()
	stamp := trustedNow(now, l.synced)
	waiting := make([]pendingStockPreset, 0, len(presets))
	unreachable, changed := false, false

	for _, preset := range presets {
		if !stamp.IsZero() && l.undated(preset.FirstSeen) {
			preset.FirstSeen, changed = stamp.UTC(), true
		}

		if ctx.Err() != nil || unreachable {
			waiting = append(waiting, preset)

			continue
		}

		keep, noServer := l.lookup(ctx, &preset, now)
		if keep {
			waiting = append(waiting, preset)
		}

		unreachable = noServer // the next ones would wait for the same servers
	}

	// Written only when something changed: a week of retries must not rewrite NAND each time.
	if changed || len(waiting) != len(presets) {
		l.save(waiting)
	}

	if len(waiting) > 0 {
		l.log.Info("stock presets wait for Radio Browser", "waiting", len(waiting))
	}

	return len(waiting) > 0 && ctx.Err() == nil
}

// undated reports whether a preset's first-seen time does not count: none yet, or one an
// older build took from init's build clock before NTP had set it.
func (l *stockLookups) undated(firstSeen time.Time) bool {
	if firstSeen.IsZero() {
		return true
	}

	return !l.buildEpoch.IsZero() && !firstSeen.After(l.buildEpoch.Add(buildClockGrace))
}

// lookup looks one preset up and stores it: keep reports that it still waits, noServer
// that no Radio Browser server answered.
func (l *stockLookups) lookup(ctx context.Context, preset *pendingStockPreset, now time.Time) (bool, bool) {
	log := l.log.With("slot", preset.Slot, "name", preset.Name)

	why := pendingProblem(preset)
	if why != "" {
		log.Warn("stock preset not taken over", "why", why)

		return false, false
	}

	if l.slotHeld(ctx, preset.Slot) {
		log.Info("stock preset not taken over: the slot holds a preset already")

		return false, false
	}

	station, err := l.resolve(ctx, preset.UUID)

	switch {
	case errors.Is(err, radiobrowser.ErrUnknownStation):
		return l.takeOverByName(ctx, log, preset, now), false
	case err != nil:
		return retryOrGiveUp(log, preset, now, err), errors.Is(err, radiobrowser.ErrNoServer)
	}

	stream := station.StreamURL()
	if !web.ValidStreamURL(stream) {
		log.Info("stock preset not taken over: Radio Browser gives no usable stream address",
			"uuid", preset.UUID, "length", len(stream))

		return false, false
	}

	// Stock keeps no picture for most of its Radio Browser presets: the station's own, from
	// the answer just read, when it fits a preset.
	logo := preset.Logo
	if favicon := strings.TrimSpace(station.Favicon); logo == "" && speaker.CheckPreset(preset.Name, favicon) == nil {
		logo = favicon
	}

	stored, err := l.store(ctx, preset.Slot, stream, preset.Name, logo)

	switch {
	case err != nil:
		return retryOrGiveUp(log, preset, now, err), false
	case !stored:
		log.Info("stock preset not taken over: the slot holds a preset already")
	default:
		log.Info("stock preset taken over from Radio Browser", "route", routeUUID, "uuid", preset.UUID)
	}

	return false, false
}

// retryOrGiveUp keeps a preset whose lookup failed for the next round, until it has waited
// stockPendingMaxAge; reports whether it still waits.
func retryOrGiveUp(log *slog.Logger, preset *pendingStockPreset, now time.Time, err error) bool {
	if !preset.FirstSeen.IsZero() && now.Sub(preset.FirstSeen) >= stockPendingMaxAge {
		log.Warn("stock preset given up: its lookup failed for 7 days",
			"uuid", preset.UUID, "since", preset.FirstSeen, "err", err)

		return false
	}

	log.Info("stock preset lookup failed; tried again later", "err", err)

	return true
}

// pendingProblem is why an entry of the pending file cannot become a preset, "" when it can.
func pendingProblem(preset *pendingStockPreset) string {
	if preset.Slot < 1 || preset.Slot > speaker.PresetSlots {
		return fmt.Sprintf("no preset slot %d", preset.Slot)
	}

	if !radiobrowser.ValidUUID(preset.UUID) {
		return "not a Radio Browser station"
	}

	err := speaker.CheckPreset(preset.Name, preset.Logo)
	if err != nil {
		return err.Error()
	}

	return ""
}

// save writes what still waits back, and removes the file once nothing does; after Close it
// writes nothing.
func (l *stockLookups) save(waiting []pendingStockPreset) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed {
		return
	}

	if len(waiting) == 0 {
		err := os.Remove(l.path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			l.log.Warn("stock presets for Radio Browser: file not removed", "path", l.path, "err", err)

			return
		}

		l.log.Info("stock presets for Radio Browser: none waits any more")

		return
	}

	err := atomicjson.Write(l.path, pendingStockFile{Version: stockPendingVersion, Presets: waiting}, stockPendingMode)
	if err != nil {
		l.log.Warn("stock presets for Radio Browser not written back", "path", l.path, "err", err)
	}
}
