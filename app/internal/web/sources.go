// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
)

// What a source can be or report, as the API and the state stream name them.
const (
	sourceAUX         = "AUX"
	sourceMultiroom   = "MULTIROOM"
	sourceBluetooth   = "BLUETOOTH"
	sourceUPnP        = "UPNP"
	sourceAirPlay     = "AIRPLAY"
	playPaused        = "PAUSE_STATE"
	statusReady       = "READY"
	statusUnavailable = "UNAVAILABLE"
)

// dropBluetooth removes name from list when the speaker has no Bluetooth adapter.
func (s *Server) dropBluetooth(list []string, name string) []string {
	if !slices.Contains(list, name) || s.bluetoothPresent() {
		return list
	}

	return slices.DeleteFunc(slices.Clone(list), func(v string) bool { return v == name })
}

// availableSources are the user sources this speaker can offer right now.
func (s *Server) availableSources() []string { return s.dropBluetooth(s.userSources, sourceBluetooth) }

// validSource reports whether name is a source the daemon actually owns. Anything
// else would be stored verbatim in speaker state: the amp unmutes, the arbiter takes
// ownership on behalf of a source that has no daemon, and nothing ever releases it.
func validSource(name string) bool {
	switch name {
	case sourceTuneIn, sourceUPnP, sourceAirPlay, sourceBluetooth, sourceSpotify, sourceAUX, standbySource:
		return true
	}

	return false
}

func (s *Server) getUserSources(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.availableSources())
}

// setUserSource is LAN-facing control, separate from daemon-only /api/source.
func (s *Server) setUserSource(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
	}

	err := decodeJSON(w, r, tinyBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	allowed := false
	for _, source := range s.availableSources() {
		allowed = allowed || source == body.Source
	}

	if !allowed {
		apiError(w, http.StatusBadRequest, "source unavailable")

		return
	}

	s.sourcePick.Lock()
	defer s.sourcePick.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	if s.sourceChanging != nil {
		s.sourceChanging(body.Source)
	}

	if s.pickInput != nil {
		err = s.pickInput(body.Source)
	} else {
		// One key: AUX first and then a toggle put the AUX passed on the way on the
		// recent list.
		key := "AUX_INPUT"
		if body.Source == sourceBluetooth {
			key = sourceBluetooth
		}

		err = s.backend.Key(ctx, key)
	}

	if err != nil {
		s.fail(w, "source failed", err)

		return
	}

	s.hub.nudge()
	writeJSON(w, http.StatusOK, map[string]string{"source": body.Source})
}

// setSource is called by shairport-sync (AirPlay) and bluealsa-aplay (Bluetooth)
// via airplay-source.sh / bt-source.sh to signal source start/stop.
// POST /api/source  {"source":"AIRPLAY"|sourceBluetooth|standbySource}
// When source is set, the TUNEIN player stops (it only plays when source==TUNEIN).
// When set to STANDBY the speaker returns to idle.
// flushedFor waits for source's queued audio to be dropped, when source owns the amp. It
// reports false when that cannot be done or said.
func (s *Server) flushedFor(ctx context.Context, source string) bool {
	playing, err := s.backend.NowPlaying(ctx)
	if err != nil {
		return false
	}

	if playing.Source != source {
		return true
	}

	return s.flushAudioWait != nil && s.flushAudioWait(ctx) == nil
}

func (s *Server) setSource(w http.ResponseWriter, r *http.Request) {
	// Loopback-only, like the other daemon hooks. Every caller is a local
	// *-source.sh; exposed to the LAN this endpoint let any host claim the amp under
	// an arbitrary source name, force standby by spoofing a stop, or kill the running
	// receivers in a loop through the flush branch.
	if !s.loopbackOnly(w, r) {
		return
	}

	var body struct {
		Source string `json:"source"`
		// "stop" => source released, "flush" => drop queued audio, "pause"/"play" => transport,
		// "paired" => a claim that waits paused for the phone to stream
		Event string `json:"event"`
	}

	err := decodeJSON(w, r, maxRequestBody, &body)
	if err != nil || body.Source == "" {
		refuseBody(w, "source required", err)

		return
	}

	if !validSource(body.Source) {
		apiError(w, http.StatusBadRequest, "unknown source")

		return
	}

	// The daemon that plays it posts this over loopback: the change is the source's, not
	// a pick in the app.
	origin := speaker.WithOrigin(r.Context(), strings.ToLower(body.Source), "")

	ctx, cancel := context.WithTimeout(origin, backendCallTimeout)
	defer cancel()

	// The sender is back (a stream set up again, a play, a new pause): its earlier hold is spent.
	s.airplayHold.sourceCalled(body.Source, body.Event)

	if body.Event == "flush_wait" {
		if !s.flushedFor(ctx, body.Source) {
			apiError(w, http.StatusServiceUnavailable, "audio_flush_failed")

			return
		}

		writeJSON(w, http.StatusOK, map[string]string{"source": body.Source, "event": body.Event})

		return
	}

	if s.sourceEvent(ctx, body.Source, body.Event) {
		writeJSON(w, http.StatusOK, map[string]string{"source": body.Source, "event": body.Event})

		return
	}

	if s.claimSource != nil && !s.claimSource(body.Source, body.Event) {
		writeJSON(w, http.StatusOK, map[string]string{"source": body.Source, "event": "ignored"})

		return
	}

	// A restarted Spotify sink reclaims the SAME source before writing PCM, on every
	// pause, resume and track boundary, and librespot's player waits for this answer.
	// soundtapd's Claim drops it (there is nothing to take, and taking it after a power-off
	// that lands meanwhile turned the speaker back on). Should one get here, it is no
	// source change: neither the recent list (a write to flash) nor the
	// handoff runs for it. Its boundary already flushed synchronously; a second,
	// asynchronous flush here would discard the new track's opening after the producer
	// resumes.
	err = s.claim(ctx, body.Source, body.Event)

	s.hub.nudge()

	if err != nil {
		// A daemon told 200 here believes it owns the amp; a failure lets its post retry.
		s.fail(w, "source claim failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"source": body.Source})
}

// claim makes source own the amp: the recent-list snapshot and the hardware handoff when it
// is a change, then the new source or standby. The error is the backend's refusal of that
// source or standby.
func (s *Server) claim(ctx context.Context, source, event string) error {
	np, err := s.backend.NowPlaying(ctx)
	switched := err != nil || np.Source != source

	if switched {
		s.snapshotRecent(ctx)

		if s.sourceChanging != nil {
			s.sourceChanging(source)
		}
	}

	if source == standbySource {
		err = s.backend.EnterStandby(ctx)
	} else {
		err = s.backend.SetSource(ctx, source)
	}

	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}

	// A phone that has just paired holds the source paused until it streams; one that pairs
	// while Bluetooth already plays leaves it playing.
	if pb, ok := s.backend.(PauseRecorder); ok && switched && event == "paired" {
		pb.SetPaused(source, true)
	}

	return nil
}

// sourceEvent handles what a running source reports about itself; false means the request
// is a plain claim of the amp.
func (s *Server) sourceEvent(ctx context.Context, source, event string) bool {
	switch event {
	case "flush":
		// A flush only drops audio already queued for the DAC (a track change inside the
		// same source). It must NOT run the source-change handoff: that stops the daemons
		// owning the other sources, which turned every Spotify track boundary into a
		// SIGKILL of shairport-sync.
		// Only the source that owns the amp may flush: a paused background daemon (librespot
		// told to pause after another source took over) must not cut the new source's audio.
		np, err := s.backend.NowPlaying(ctx)
		if s.flushAudio != nil && (err != nil || np.Source == source) {
			s.flushAudio()
		}
	case "status_playing", "status_paused", "status_stopped":
		s.bluetoothStatusEvent(source, event)
	case "disconnected":
		s.bluetoothDisconnected(source)
	case "pause", "play":
		// A pause or resume in the source's own daemon (the Spotify app on a phone).
		if pb, ok := s.backend.(PauseRecorder); ok {
			pb.SetPaused(source, event == "pause")
		}

		s.hub.nudge()
	case "stop":
		// A source ending releases the amp: return to the interrupted source (or standby),
		// but only if it still owns it: a late stop must not clobber whoever took over.
		if s.stopSource != nil && !s.stopSource(source) {
			return true
		}

		// An AirPlay 2 sender tears its stream down when paused and sets it up again on
		// resume, over the same connection, and a sender of video sound does so at the start
		// and on a seek too. Releasing then stops shairport-sync, which ends the session (the
		// sender reports the connection lost) and clears the track.
		if source == sourceAirPlay {
			s.holdAirPlay(ctx, source)

			return true
		}

		s.releaseSource(ctx, source)
	default:
		return false
	}

	return true
}

func (s *Server) bluetoothDisconnected(source string) {
	if source != sourceBluetooth {
		return
	}

	if bt, ok := s.backend.(interface{ BluetoothDisconnected() }); ok {
		bt.BluetoothDisconnected()
	}

	s.hub.nudge()
}

func (s *Server) bluetoothStatusEvent(source, event string) {
	if source != sourceBluetooth {
		return
	}

	if bt, ok := s.backend.(interface{ BluetoothStatusChanged(status string) }); ok {
		bt.BluetoothStatusChanged(strings.TrimPrefix(event, "status_"))
	}

	s.hub.nudge()
}

// releaseSource ends source if it still owns the amp. A late stop leaves whoever took over
// alone, and off the recent list: that is still playing.
func (s *Server) releaseSource(ctx context.Context, source string) {
	np, err := s.backend.NowPlaying(ctx)
	if err == nil && np.Source != source {
		return
	}

	s.snapshotRecent(ctx)
	_ = s.backend.ReleaseSource(ctx, source)
	s.hub.nudge()
}

func (s *Server) airplayPaused(ctx context.Context) bool {
	np, err := s.backend.NowPlaying(ctx)

	return err == nil && np.Source == sourceAirPlay && np.PlayStatus == playPaused
}

// airplayPauseHold is how long a paused AirPlay session keeps the amp after its stream
// ends. A sender that left for good while paused sends no further stop.
const airplayPauseHold = 10 * time.Minute

// airplayStopHold is how long a playing AirPlay session keeps the amp after its stream ends,
// for the sender to set the next one up. A sender that left sends no further begin.
const airplayStopHold = 3 * time.Second

// airplayHold is the one pending release of an AirPlay session whose stream ended.
type airplayHold struct {
	mu    sync.Mutex
	timer *time.Timer
	// pauseWait and stopWait are airplayPauseHold and airplayStopHold unless a test
	// shortened them.
	pauseWait, stopWait time.Duration
	// gen counts the holds set and cancelled: a release whose timer fired as the sender came
	// back finds it changed and does not run. The release runs under mu, so a sender coming
	// back waits for one already under way instead of being released just after its begin.
	gen uint64
	// paused and release are the pending hold's: whether it is the pause hold, and what
	// runs at its end. release is nil when no hold is pending.
	paused  bool
	release func()
	// stopped and left say what happened since the sender was last heard: its stream
	// stopped (a hold was set), and a connection from it closed (shairport-sync's disc).
	// The session ended by itself only with both. A stream that stopped with its
	// connection still open is not ended: stopping shairport-sync is what lets that sender
	// go, so another can connect. A disc alone is not either: shairport-sync also sends
	// one when a remote-control-only connection from the same sender closes while it
	// streams. The two can come in either order.
	stopped, left bool
}

// set replaces the pending release with one that runs release after the hold: the pause
// hold when paused, else the stop hold.
//
//nolint:revive // flag-parameter: paused picks the hold
func (h *airplayHold) set(paused bool, release func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	wait := cmp.Or(h.stopWait, airplayStopHold)
	if paused {
		wait = cmp.Or(h.pauseWait, airplayPauseHold)
	}

	h.stopped = true
	h.arm(paused, wait, release)
}

// arm replaces the pending release with release after wait; mu is held.
func (h *airplayHold) arm(paused bool, wait time.Duration, release func()) {
	if h.timer != nil {
		h.timer.Stop()
	}

	h.gen++
	gen := h.gen
	h.paused, h.release = paused, release
	h.timer = time.AfterFunc(wait, func() {
		h.mu.Lock()
		defer h.mu.Unlock()

		if h.gen == gen {
			h.timer, h.release = nil, nil
			release()
		}
	})
}

// senderLeft shortens a pending pause hold to the stop hold: the sender closed its
// connection, so no resume can come over it. A stop hold, or none, is left as it is.
func (h *airplayHold) senderLeft() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.left = true

	if h.release != nil && h.paused {
		h.arm(false, cmp.Or(h.stopWait, airplayStopHold), h.release)
	}
}

// cancel drops the pending release: the sender is back, and a later pause arms its own.
func (h *airplayHold) cancel() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.gen++
	h.stopped, h.left = false, false

	if h.timer != nil {
		h.timer.Stop()
		h.timer, h.release = nil, nil
	}
}

// sourceCalled cancels the pending release when AirPlay calls in with anything but a stop.
func (h *airplayHold) sourceCalled(source, event string) {
	if source == sourceAirPlay && event != "stop" {
		h.cancel()
	}
}

// AirPlaySenderLeft is told that the AirPlay sender closed its connection (shairport-sync's
// disc item). An iPhone that is told to play on itself pauses first and then tears its stream
// down, so its stop took the pause hold; with the connection gone it gets the stop hold.
func (s *Server) AirPlaySenderLeft() {
	s.airplayHold.senderLeft()
}

// AirPlayEnded reports whether the AirPlay session ended by itself, its stream stopped and
// its sender gone (airplayHold.stopped and left): its receiver then need not be stopped when
// the speaker leaves AirPlay. Stopping shairport-sync restarts it, and a sender that
// connected in that second was refused.
func (s *Server) AirPlayEnded() bool {
	s.airplayHold.mu.Lock()
	defer s.airplayHold.mu.Unlock()

	return s.airplayHold.stopped && s.airplayHold.left
}

// holdAirPlay releases source after the hold unless the sender comes back (sourceCalled) or
// another source took over; a session paused at its stop only while it is still paused.
func (s *Server) holdAirPlay(ctx context.Context, source string) {
	base := context.WithoutCancel(ctx) // the request ends long before the hold
	paused := s.airplayPaused(ctx)

	s.airplayHold.set(paused, func() {
		ctx, cancel := context.WithTimeout(base, backendCallTimeout)
		defer cancel()

		if !paused || s.airplayPaused(ctx) {
			s.releaseSource(ctx, source)
		}
	})
}
