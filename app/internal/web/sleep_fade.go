// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/sleeptimer"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// The sleep timer's fade-out (ADR 0155). Over the last half minute of a timer the volume
// goes down step by step to 0, on this speaker and on every speaker that follows it, so the
// music ends softly instead of being cut off. Once the timer has turned the speaker off --
// or another standby, a cancel or a new timer ended it -- each speaker gets back the level
// it had, unless someone set another meanwhile. Standby keeps the level, so the next
// morning starts where the evening did, not at 0. A timer whose standby keeps failing
// leaves the music faded: turning it back up at night is worse than silence, and the next
// standby or timer gives the levels back.
//
// A leader's volume does not reach its followers' sound: the snapserver tap, like the mix
// for outputs, carries the music before this speaker's volume on every model. So the
// followers are faded each on their own, as the group slider moves them, and the other
// devices that play along by their own volume (sleep_fade_devices.go).

const (
	// sleepFadeSteps is how often a fade sets the volume: once a second on the speaker.
	sleepFadeSteps = 30
	// sleepPeerTimeout bounds one call to a follower during a fade or its restore: a slow
	// one must not hold up the rest.
	sleepPeerTimeout = 2 * time.Second
	// sleepRestoreTimeout bounds giving this speaker's level back.
	sleepRestoreTimeout = 5 * time.Second
	// sleepFadeShare is the share of the timer's last minute the fade takes: a half.
	sleepFadeShare = 2
)

// fadedLevel is one speaker's level before the fade, the one the fade set last, and the
// one it last tried to set: a follower may have taken a level whose answer was lost. gone
// counts the steps in a row a follower was not connected.
type fadedLevel struct{ from, at, tried, gone int }

// followerGoneSteps is how many steps in a row a follower is not connected before it counts
// as having left: snapserver also shows a snapclient that reconnects after a network
// hiccup as not connected for a moment.
const followerGoneSteps = 2

// ours is whether level is one the fade set.
func (l *fadedLevel) ours(level int) bool { return level == l.at || level == l.tried }

// saved is a copy of l for VolumeToSave, which reads it without the fade's lock.
func (l *fadedLevel) saved() *fadedLevel {
	c := *l

	return &c
}

// sleepFromHeader carries, on a leader's fade step to a follower, the follower's level from
// before the fade: the level the follower keeps for its next start (VolumeToSave).
const sleepFromHeader = "X-SoundTap-Sleep-From"

// sleepFadeVolume is the header of a fade step to a follower whose level was from.
func sleepFadeVolume(from int) http.Header {
	header := forwardedVolume()
	header.Set(sleepFromHeader, strconv.Itoa(from))

	return header
}

// sleepFade is the fade that runs, or ran and has not given the levels back yet.
type sleepFade struct {
	mu     sync.Mutex
	active bool
	lead   *fadedLevel            // this speaker; nil when muted or at 0
	peers  map[string]*fadedLevel // the followers, by API base
	// devices are the outputs and other Snapcast devices, by row id.
	devices map[string]*fadedLevel
}

// volumeSwapper is a backend that sets a level only if the stored one is still the one
// expected, and never ends a mute (speakerstate.Speaker.SwapVolume).
type volumeSwapper interface {
	SwapVolume(ctx context.Context, expect, level int) (bool, error)
}

// sleepMinute is one of the timer's minutes: time.Minute, shorter in tests.
func (s *Server) sleepMinute() time.Duration {
	if s.sleepUnit > 0 {
		return s.sleepUnit
	}

	return time.Minute
}

// sleepFadeFor is how long the fade lasts: the last half of the timer's last minute, or
// what a test sets.
func (s *Server) sleepFadeFor() time.Duration {
	if s.sleepFadeLen > 0 {
		return s.sleepFadeLen
	}

	return s.sleepMinute() / sleepFadeShare
}

// fadeOut fades this speaker and its followers to 0 over span and returns when span is up
// or ctx is over. Somebody who sets this speaker's volume or mutes it during the fade takes
// over: the fade stops turning down, and the timer still runs out at its end. A follower
// set or muted by hand drops out of the fade on its own.
func (s *Server) fadeOut(ctx context.Context, span time.Duration) {
	ctx = speaker.WithOrigin(ctx, "sleep", "")
	end := time.Now().Add(span)
	fading := s.startFade(ctx)

	ticker := time.NewTicker(max(span/sleepFadeSteps, time.Millisecond))
	defer ticker.Stop()

	for {
		left := time.Until(end)
		if fading {
			fading = s.fadeStep(ctx, left, span)
		}

		if left <= 0 {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// startFade records the levels the fade starts from and reports whether there is anything
// to fade. A muted speaker, one at 0 and a follower that does not answer are left alone.
// ponytail: the followers are asked one after another, which a slow one takes off the
// fade's half minute; ask them at once if groups grow large.
func (s *Server) startFade(ctx context.Context) bool {
	var lead *fadedLevel

	level, err := s.backend.Volume(ctx)
	if err == nil && level > 0 && !muted(s.backend) {
		lead = &fadedLevel{from: level, at: level, tried: level}
	}

	peers := map[string]*fadedLevel{}

	for _, base := range s.followerPeers(ctx) {
		pctx, cancel := context.WithTimeout(ctx, sleepPeerTimeout)
		peerLevel, isMuted, err := s.peerNet.volume(pctx, base)

		cancel()

		if err == nil && peerLevel > 0 && !isMuted {
			peers[base] = &fadedLevel{from: peerLevel, at: peerLevel, tried: peerLevel}
		}
	}

	devices := s.fadeDevices(ctx)

	fade := &s.sleepFading
	fade.mu.Lock()
	defer fade.mu.Unlock()

	// A timer cancelled meanwhile has given the levels back already, or will find none.
	if ctx.Err() != nil || lead == nil && len(peers) == 0 && len(devices) == 0 {
		return false
	}

	fade.active, fade.lead, fade.peers, fade.devices = true, lead, peers, devices

	if lead != nil {
		s.sleepSaved.Store(lead.saved())
	}

	s.log.Info("sleep timer: fading out", "volume", level, "followers", len(peers), "devices", len(devices))

	return true
}

// fadeStep sets every faded speaker to its level with left of span to go, and says whether
// to go on. It holds the fade's lock, as giving the levels back does: a step after that would
// turn down again what was just given back. A follower that left the group plays on by
// itself: it gets its level back once it is gone for followerGoneSteps, as a cancel gives it.
func (s *Server) fadeStep(ctx context.Context, left, span time.Duration) bool {
	following, known := s.followerPeersKnown(ctx) // before the lock: it asks snapserver

	fade := &s.sleepFading
	fade.mu.Lock()
	defer fade.mu.Unlock()

	if !fade.active || ctx.Err() != nil {
		return false
	}

	if lead := fade.lead; lead != nil {
		if muted(s.backend) {
			return false // somebody took over
		}

		next := sleeptimer.FadeLevel(lead.from, left, span)
		if next != lead.at {
			// Known to VolumeToSave before the speaker has it.
			s.sleepSaved.Store(&fadedLevel{from: lead.from, at: lead.at, tried: next})

			ok, err := s.swapVolume(ctx, lead.at, next)
			if err != nil || !ok {
				return false
			}

			lead.at, lead.tried = next, next
			s.sleepSaved.Store(lead.saved())
		}
	}

	for base, peer := range fade.peers {
		if ctx.Err() != nil {
			return false
		}

		switch {
		case !known: // snapserver did not say: as it was
		case slices.Contains(following, base):
			peer.gone = 0
		default:
			peer.gone++
		}

		if peer.gone >= followerGoneSteps {
			delete(fade.peers, base)
			//nolint:contextcheck // its level goes back past the fade, which may end first
			safego.Go("sleep.restore", func() {
				s.restorePeer(speaker.WithOrigin(context.Background(), "sleep", ""), base, peer)
			})

			continue
		}

		if !s.stepPeerFade(ctx, base, peer, sleeptimer.FadeLevel(peer.from, left, span)) {
			delete(fade.peers, base) // set or muted by hand, or gone: no more steps, no restore
		}
	}

	s.stepDevices(ctx, fade.devices, left, span)

	return true
}

// stepPeerFade sets one follower to next if it still has the level the fade gave it and is
// not muted, and says whether it stays in the fade. The call outlives a cancel of the
// timer: a level the follower took must be known, or the restore would not recognise it.
// ponytail: someone can still set the follower between the read and the write; the
// follower's API has no compare-and-set.
func (s *Server) stepPeerFade(ctx context.Context, base string, peer *fadedLevel, next int) bool {
	if next == peer.at {
		return true
	}

	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sleepPeerTimeout)
	defer cancel()

	level, isMuted, err := s.peerNet.volume(pctx, base)
	if err != nil {
		return true // try again next step; the restore checks the level itself
	}

	if isMuted || !peer.ours(level) {
		return false
	}

	peer.at, peer.tried = level, next

	err = s.peerNet.post(pctx, base, "/api/volume", map[string]int{"volume": next}, sleepFadeVolume(peer.from))
	if err == nil {
		peer.at = next
	}

	return true
}

// swapVolume sets this speaker to level if it is still at expect, without ending a mute.
// A backend without SwapVolume gets a read and a write.
func (s *Server) swapVolume(ctx context.Context, expect, level int) (bool, error) {
	if b, ok := s.backend.(volumeSwapper); ok {
		return b.SwapVolume(ctx, expect, level) //nolint:wrapcheck // the caller says what it was for
	}

	current, err := s.backend.Volume(ctx)
	if err != nil || current != expect || muted(s.backend) {
		return false, err //nolint:wrapcheck // as above
	}

	return true, s.backend.SetVolume(ctx, level) //nolint:wrapcheck // as above
}

// restoreSleepFadeLater is restoreSleepFade off the caller's goroutine: standby reaches
// it on the backend's, and a request must not wait for the followers.
func (s *Server) restoreSleepFadeLater() { safego.Go("sleep.restore", s.restoreSleepFade) }

// restoreSleepFade gives every faded speaker back the level it had before the fade, if the
// fade's level is still the one it has: a level someone chose since is the one they want.
// This speaker keeps a mute it has; a muted follower is left as it is, since a higher level
// would lift its mute. It does nothing when nothing was faded, so every end of a timer can
// call it.
func (s *Server) restoreSleepFade() { s.giveSleepFade(s.takeSleepFade()) }

// takenFade is a fade taken over for giving its levels back; nil when none was active.
type takenFade struct {
	lead    *fadedLevel
	peers   map[string]*fadedLevel
	devices map[string]*fadedLevel
	saved   *fadedLevel // VolumeToSave's copy of lead, kept until its level is back
}

// takeSleepFade ends the fade that is active, if any, and returns it for giveSleepFade. A
// fade step after it does nothing. It only takes the fade's lock, which a step holds for at
// most its calls to the followers.
func (s *Server) takeSleepFade() *takenFade {
	fade := &s.sleepFading
	fade.mu.Lock()
	defer fade.mu.Unlock()

	if !fade.active {
		return nil
	}

	taken := &takenFade{fade.lead, fade.peers, fade.devices, s.sleepSaved.Load()}
	fade.active, fade.lead, fade.peers, fade.devices = false, nil, nil, nil

	return taken
}

// giveSleepFade is restoreSleepFade for a fade already taken.
func (s *Server) giveSleepFade(taken *takenFade) {
	if taken == nil {
		return
	}

	lead, peers := taken.lead, taken.peers
	ctx := speaker.WithOrigin(context.Background(), "sleep", "")

	if lead != nil && lead.at != lead.from {
		lctx, cancel := context.WithTimeout(ctx, sleepRestoreTimeout)

		_, err := s.swapVolume(lctx, lead.at, lead.from)
		if err != nil {
			s.log.Warn("sleep timer: could not give the volume back", "volume", lead.from, "err", err)
		}

		cancel()
	}
	// Not before: a save between the take and the swap would keep the faded level. A newer
	// fade's own stays.
	s.sleepSaved.CompareAndSwap(taken.saved, nil)

	for base, peer := range peers {
		if peer.at == peer.from && peer.tried == peer.from {
			continue
		}

		s.restorePeer(ctx, base, peer)
	}

	s.restoreDevices(ctx, taken.devices)
}

// restorePeer gives one follower its level back, within its own timeout. It goes as a fade
// step (sleepFadeVolume), so the follower's ST20 panel shows no volume screen for it.
func (s *Server) restorePeer(ctx context.Context, base string, peer *fadedLevel) {
	ctx, cancel := context.WithTimeout(ctx, sleepPeerTimeout)
	defer cancel()

	level, isMuted, err := s.peerNet.volume(ctx, base)
	if err != nil || isMuted || !peer.ours(level) || level == peer.from {
		return
	}

	err = s.peerNet.post(ctx, base, "/api/volume", map[string]int{"volume": peer.from}, sleepFadeVolume(peer.from))
	if err != nil {
		s.log.Info("sleep timer: follower volume not given back", "peer", base, "err", err)
	}
}

// VolumeToSave is the level to keep for the next start while this speaker is at level: the
// one from before a sleep timer's fade while the fade's own level stands, else level. The
// fade is this speaker's own, or its leader's, which sends the level from before with each
// step (sleepFromHeader). A restart or a power cut during the fade, or after a timer that
// could not turn the speaker off, then brings it back at the evening's level, not at a
// faded one or at 0.
func (s *Server) VolumeToSave(level int) int {
	for _, saved := range []*fadedLevel{s.sleepSaved.Load(), s.sleepSavedHere.Load()} {
		if saved != nil && saved.ours(level) {
			return saved.from
		}
	}

	return level
}

// sleepStepOrigin is ctx with the fade as its origin when r is a step of the leader's
// fade (sleepFadeVolume): the ST20's panel shows no volume screen for one.
func sleepStepOrigin(ctx context.Context, r *http.Request) context.Context {
	if r.Header.Get(sleepFromHeader) == "" || r.Header.Get(volumeSyncHeader) == "" {
		return ctx
	}

	return speaker.WithOrigin(ctx, "sleep", "")
}

// noteSleepFrom records, for VolumeToSave, the level a leader's fade step set on this speaker
// and the level from before the fade it sent along. Any other volume request from the API
// ends it; the leader's giving back leaves the level from before, which saves as itself.
func (s *Server) noteSleepFrom(r *http.Request, set int) {
	from, err := strconv.Atoi(r.Header.Get(sleepFromHeader))
	if err != nil || r.Header.Get(volumeSyncHeader) == "" || from < 0 || from > maxVolume {
		s.sleepSavedHere.Store(nil)

		return
	}

	s.sleepSavedHere.Store(&fadedLevel{from: from, at: set, tried: set})
}
