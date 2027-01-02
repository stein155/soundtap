// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/spotify"
	"github.com/stein155/soundtap/app/internal/web"
)

// presetLoadWindow bounds how long a Spotify preset counts as still loading. librespot's
// /load only queues the request; activating the device and resolving the context took
// more than ten seconds on the ST20 (2026-10-07). A claim later than this is not the
// preset's any more but someone starting Spotify from a phone.
const presetLoadWindow = 60 * time.Second

// presetLoad remembers a Spotify preset that librespot has not started yet. When the
// user picks another source before it starts, librespot's late "sink running" claim
// must not take the amp back: on 2026-10-07 a radio preset pressed during the load was
// replaced by Spotify seconds later, because the pause sent on the switch arrived while
// librespot was "Not Active" and was ignored.
type presetLoad struct {
	mu        sync.Mutex
	at        time.Time // zero: no preset loading
	abandoned bool
	retried   bool // the load was sent again after librespot stopped it
	now       func() time.Time
}

// newPresetLoad is a load tracker with no preset loading; now is its clock, nil for the
// wall clock.
func newPresetLoad(now func() time.Time) *presetLoad {
	return &presetLoad{now: now}
}

func (p *presetLoad) clock() time.Time {
	if p.now != nil {
		return p.now()
	}

	return time.Now()
}

func (p *presetLoad) pendingLocked() bool {
	return !p.at.IsZero() && p.clock().Sub(p.at) < presetLoadWindow
}

// start records a preset load sent to librespot and returns its stamp for unclaimed.
func (p *presetLoad) start() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.at, p.abandoned, p.retried = p.clock(), false, false

	return p.at
}

// stoppedEarly reports whether librespot's stop came while the preset was still loading
// and not yet retried. librespot can accept a load and then stop it at once ("failed
// filling up next_track during stopping"); the same press a moment later plays.
// The first such stop asks for one more load; a second one shows it failed (stoppedAgain).
func (p *presetLoad) stoppedEarly() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.pendingLocked() || p.abandoned || p.retried {
		return false
	}

	p.retried = true

	return true
}

// stoppedAgain reports whether librespot's stop came while the preset was still loading
// after its one retry: it is not going to start. The load stays pending, so a late start
// of it after the user moved on is still refused (claim).
func (p *presetLoad) stoppedAgain() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.pendingLocked() && !p.abandoned && p.retried
}

// unclaimed settles the load stamped at when librespot never claimed it: it accepted
// the load and then played nothing ("context is not available"). The speaker
// showed Spotify playing in silence, with pause and play doing nothing. False when the
// load was claimed, cleared or replaced by a newer one.
func (p *presetLoad) unclaimed(at time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.at.IsZero() || !p.at.Equal(at) {
		return false
	}

	p.at, p.abandoned = time.Time{}, false

	return true
}

// clear forgets the load (it failed, so nothing will claim).
func (p *presetLoad) clear() {
	p.mu.Lock()
	p.at, p.abandoned = time.Time{}, false
	p.mu.Unlock()
}

// leave records that SPOTIFY lost the amp; a load still in flight is now abandoned.
func (p *presetLoad) leave() {
	p.mu.Lock()
	if p.pendingLocked() {
		p.abandoned = true
	}
	p.mu.Unlock()
}

// claim reports whether librespot's SPOTIFY claim may take the amp. It is false only
// for the late start of a preset the user already left: one a yield marked as left, or one
// the speaker is no longer on (selected false). The state says so at once; the yield runs
// only once a loop has handed the change off, and a power-off a few ms before librespot's
// start, or a handoff dropped or never run, let the left preset take the speaker back
// (Woonkamer, 2026-12-29). Either way the load is settled. took is how long the preset
// waited for this claim, zero when none was loading: the number that says whether a slow
// preset is librespot or us.
func (p *presetLoad) claim(selected bool) (bool, time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var took time.Duration
	if p.pendingLocked() {
		took = p.clock().Sub(p.at)
	}

	late := p.pendingLocked() && (p.abandoned || !selected)
	p.at, p.abandoned = time.Time{}, false

	return !late, took
}

// wireSpotify hooks Spotify's volume, presets and source handover into the speaker.
func wireSpotify(ctx context.Context, a *audioWiring, tap *audioTap) {
	spk, webSrv, spot, log := a.sp, a.web, a.spot, a.log
	account := spotifyAccountAt(a.home)

	spk.OnVolume(spot.FollowVolume(ctx))
	spk.OnVolume(func(int) { wakeBluetooth(btWakeFIFO) })

	presets := newPresetLoad(nil)
	loads := wireSpotifyPresets(ctx, spk, spot, presets, log)
	webSrv.AttachSpotify(web.SpotifyHooks{
		Client:  spot,
		Account: account,
		Setup:   startSoloistSetup(ctx, soloistHooks(), log),
		Claim:   spotifyClaim(ctx, spk, spot, presets, log),
		Stop:    spotifyStop(presets, loads.retry, loads.fail),
		Play:    loads.play,
	})
	// Pause librespot rather than kill it when another source takes over: a killed
	// librespot has to log in again, which made every Spotify preset a cold start.
	receivers.SetYield(sourceSpotify, func() bool {
		presets.leave()

		yctx, cancel := context.WithTimeout(ctx, spotifyPauseTimeout)
		defer cancel()

		err := spot.Command(yctx, "pause")
		if err == nil {
			// librespot acknowledges the pause before it stops writing: what it had
			// buffered still reaches the bus and chopped up the next source.
			waitBusQuiet(tap.Health, spotifyDrainQuiet, spotifyDrainMax)
		}

		return err == nil || errors.Is(err, spotify.ErrNotConnected)
	})
}

// spotifyStop decides about librespot's stop: a preset it stopped before it started is
// loaded once more, and shown as failed when it stops again; any other stop releases the
// source. It reports whether to release.
func spotifyStop(presets *presetLoad, retry, fail func()) func(source string) bool {
	return func(source string) bool {
		if source != sourceSpotify {
			return true
		}

		switch {
		case presets.stoppedEarly():
			go retry()
		case presets.stoppedAgain():
			go fail()
		default:
			return true
		}

		return false
	}
}

// What a Spotify preset that cannot start shows, in the speaker's few words (now playing's
// failReason, which the app words).
const (
	spotifyNotSignedIn = "not signed in"
	spotifyNoSession   = "cannot connect"
	spotifyDidNotStart = "did not start"
)

// spotifyFailure is why a preset's load failed, in those words.
func spotifyFailure(err error) string {
	switch {
	case errors.Is(err, spotify.ErrNotAuthenticated):
		return spotifyNotSignedIn
	case errors.Is(err, spotify.ErrNotConnected):
		return spotifyNoSession
	default:
		return spotifyDidNotStart
	}
}

// spotifyPauseTimeout bounds the pause sent to librespot when another source takes over.
const spotifyPauseTimeout = 2 * time.Second

// spotifyLoadTimeout bounds one preset load sent to librespot, a wait for its reconnect
// included: after Spotify closed the session or the network dropped, librespot logs in
// again, or is restarted, before it takes the load.
const spotifyLoadTimeout = 30 * time.Second

// spotifyLoads sends Spotify loads, of a preset key or of what the app picked, and shows
// one as failed if it never starts. librespot's /load only queues the request, so an
// accepted load says nothing about whether it plays: the app's play answered ok while
// nothing played for 80 s, and pause, seek and next did nothing either (Zolder, 0.1.0-
// alpha.54, 2026-12-27).
type spotifyLoads struct {
	ctx     context.Context //nolint:containedctx // the daemon's, which the never-started check runs under
	spk     *speakerstate.Speaker
	spot    *spotify.Client
	presets *presetLoad
	log     *slog.Logger

	mu   sync.Mutex
	last [3]string // track, context and the speaker's location of the newest load
}

// wireSpotifyPresets loads a Spotify preset on request, and returns what also loads what
// the app picks and settles a load librespot stops before it starts.
func wireSpotifyPresets(
	ctx context.Context, spk *speakerstate.Speaker, spot *spotify.Client, presets *presetLoad, log *slog.Logger,
) *spotifyLoads {
	loads := &spotifyLoads{ctx: ctx, spk: spk, spot: spot, presets: presets, log: log}

	spk.OnSpotifyPreset(func(uri string) {
		pctx, cancel := context.WithTimeout(ctx, spotifyLoadTimeout)
		defer cancel()

		track, contextURI := "", uri
		if kind, _, _ := spotify.ParseURI(uri); kind == "track" {
			track, contextURI = uri, ""
		}

		_ = loads.load(pctx, track, contextURI, uri) // a failure shows on the speaker
	})

	return loads
}

// play starts what the app picked as a preset key starts what it holds: the speaker shows
// item loading at once, and as failed if librespot never plays it.
func (l *spotifyLoads) play(ctx context.Context, track, contextURI string, item *speaker.Item) error {
	err := l.spk.StartSpotify(ctx, item)
	if err != nil {
		return fmt.Errorf("spotify start: %w", err)
	}

	return l.load(ctx, track, contextURI, item.Location)
}

// load sends one load; location is what the speaker shows for it, which a failure names.
func (l *spotifyLoads) load(ctx context.Context, track, contextURI, location string) error {
	loadStamp := l.presets.start()

	l.mu.Lock()
	l.last = [3]string{track, contextURI, location}
	l.mu.Unlock()

	began := time.Now()

	// librespot may be waiting out a crash backoff after the network was gone.
	receivers.Wake(sourceSpotify)

	err := l.spot.Play(ctx, track, contextURI)
	if err != nil {
		l.presets.clear()
		l.log.Warn("spotify load", "uri", location, "err", err)

		l.spk.FailSource(sourceSpotify, location, spotifyFailure(err))

		return fmt.Errorf("spotify load: %w", err)
	}

	l.log.Info("spotify loaded", "uri", location, "load", time.Since(began).Round(time.Millisecond))

	go func() {
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(presetLoadWindow):
		}

		if l.presets.unclaimed(loadStamp) {
			l.log.Warn("spotify load never started", "uri", location)

			l.spk.FailSource(sourceSpotify, location, spotifyDidNotStart)
		}
	}()

	return nil
}

// retry loads once more what librespot stopped before it started.
func (l *spotifyLoads) retry() {
	l.mu.Lock()
	track, contextURI, location := l.last[0], l.last[1], l.last[2]
	l.mu.Unlock()
	l.log.Warn("spotify load stopped before it started; loading it again", "track", track, "context", contextURI)

	ctx, cancel := context.WithTimeout(l.ctx, spotifyLoadTimeout)
	defer cancel()

	receivers.Wake(sourceSpotify)

	err := l.spot.Play(ctx, track, contextURI)
	if err != nil {
		l.presets.clear()
		l.log.Warn("spotify load retry", "err", err)

		l.spk.FailSource(sourceSpotify, location, spotifyFailure(err))
	}
}

// fail shows the load librespot stopped again after its retry as failed.
func (l *spotifyLoads) fail() {
	l.mu.Lock()
	location := l.last[2]
	l.mu.Unlock()
	l.log.Warn("spotify load stopped again before it started", "uri", location)
	l.spk.FailSource(sourceSpotify, location, spotifyDidNotStart)
}

// spotifyClaim keeps a preset the user already left from starting late and taking the amp back,
// and takes nothing for a start while Spotify already has the speaker.
func spotifyClaim(
	ctx context.Context, spk *speakerstate.Speaker, spot *spotify.Client, presets *presetLoad, log *slog.Logger,
) func(source, event string) bool {
	return func(source, event string) bool {
		// A phone's stream takes Bluetooth once it carries sound, from whatever plays when the
		// phone was started too (owner decision, 2026-12-30): the ear listens to it and claims
		// again once it hears sound. A pairing, as any other claim, takes it only from standby
		// or when nothing plays.
		if source == sourceBluetooth {
			if event == "" {
				taken, listen := spk.ClaimBluetoothStream()
				if listen {
					btEar.Listen(ctx)
				}

				return taken
			}

			return spk.MayClaimBluetooth()
		}

		if source != sourceSpotify {
			return true
		}

		selected := spk.StatusSnapshot().Source == sourceSpotify

		ok, took := presets.claim(selected)
		if took > 0 {
			log.Info("spotify preset started", "after", took.Round(time.Millisecond), "taken", ok, "selected", selected)
		}

		if ok {
			// A start while Spotify is selected belongs to the playback the speaker has: there
			// is nothing to take, so web applies nothing. web applies a taken claim later: it
			// reads the speaker again and, when that no longer shows Spotify, waits for the
			// handoff behind one already running. A preset start decided here 29 ms before a
			// power-off read the standby there and woke the speaker 400 ms later (Zolder,
			// 2026-12-29).
			return !selected
		}

		log.Info("spotify preset started after it was left; pausing it")

		go func() {
			pctx, cancel := context.WithTimeout(ctx, spotifyPauseTimeout)
			defer cancel()

			err := spot.Command(pctx, "pause")
			if err != nil {
				log.Warn("pause late spotify preset", "err", err)
			}
		}()

		return false
	}
}
