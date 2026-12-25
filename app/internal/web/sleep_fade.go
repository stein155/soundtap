// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/sleeptimer"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// The sleep timer's fade-out (ADR 0155). Over the last half minute of a timer the volume
// goes down step by step to 0, on this speaker and on every speaker that follows it, so the
// music ends softly instead of being cut off. Once the timer is over -- by its own standby,
// any other standby, a cancel or a new timer -- each speaker gets back the level it had,
// unless someone set another meanwhile. Standby keeps the level, so the next morning starts
// where the evening did, not at 0.
//
// A leader's volume reaches its followers' sound only on some models (the master volume in
// the PCM before the snapserver tap, not in the codec), so the followers are faded each on
// their own, as the group slider moves them.

const (
	// sleepFadeSteps is how often a fade sets the volume: once a second on the speaker.
	sleepFadeSteps = 30
	// sleepPeerTimeout bounds one call to a follower during a fade: a slow one must not
	// hold up the steps of the rest.
	sleepPeerTimeout = 2 * time.Second
	// sleepRestoreTimeout bounds giving the levels back.
	sleepRestoreTimeout = 10 * time.Second
	// sleepFadeShare is the share of the timer's last minute the fade takes: a half.
	sleepFadeShare = 2
)

// fadedLevel is one speaker's level before the fade and the one the fade set last.
type fadedLevel struct{ from, at int }

// sleepFade is the fade that runs, or ran and has not given the levels back yet.
type sleepFade struct {
	mu     sync.Mutex
	active bool
	lead   *fadedLevel            // this speaker; nil when muted or at 0
	peers  map[string]*fadedLevel // the followers, by API base
}

// sleepMinute is one of the timer's minutes: time.Minute, shorter in tests.
func (s *Server) sleepMinute() time.Duration {
	if s.sleepUnit > 0 {
		return s.sleepUnit
	}

	return time.Minute
}

// sleepFadeFor is how long the fade lasts: the last half of the timer's last minute.
func (s *Server) sleepFadeFor() time.Duration { return s.sleepMinute() / sleepFadeShare }

// fadeOut fades this speaker and its followers to 0 over span and returns when span is up or ctx
// is over. Somebody who sets this speaker's volume or mutes it during the fade takes over:
// the fade stops turning down, and the timer still runs out at its end.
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
func (s *Server) startFade(ctx context.Context) bool {
	var lead *fadedLevel

	level, err := s.backend.Volume(ctx)
	if err == nil && level > 0 && !muted(s.backend) {
		lead = &fadedLevel{level, level}
	}

	peers := map[string]*fadedLevel{}

	for _, base := range s.followerPeers(ctx) {
		pctx, cancel := context.WithTimeout(ctx, sleepPeerTimeout)
		peerLevel, isMuted, err := s.peerNet.volume(pctx, base)

		cancel()

		if err == nil && peerLevel > 0 && !isMuted {
			peers[base] = &fadedLevel{peerLevel, peerLevel}
		}
	}

	fade := &s.sleepFading
	fade.mu.Lock()
	defer fade.mu.Unlock()

	// A timer cancelled meanwhile has given the levels back already, or will find none.
	if ctx.Err() != nil || lead == nil && len(peers) == 0 {
		return false
	}

	fade.active, fade.lead, fade.peers = true, lead, peers
	s.log.Info("sleep timer: fading out", "volume", level, "followers", len(peers))

	return true
}

// fadeStep sets every faded speaker to its level with left of span to go, and says whether
// to go on. It holds the fade's lock, as giving the levels back does: a step after that would
// turn down again what was just given back.
func (s *Server) fadeStep(ctx context.Context, left, span time.Duration) bool {
	fade := &s.sleepFading
	fade.mu.Lock()
	defer fade.mu.Unlock()

	if !fade.active || ctx.Err() != nil {
		return false
	}

	if lead := fade.lead; lead != nil {
		level, err := s.backend.Volume(ctx)
		if err != nil || level != lead.at || muted(s.backend) {
			return false // somebody took over
		}

		if next := sleeptimer.FadeLevel(lead.from, left, span); next != lead.at {
			if s.backend.SetVolume(ctx, next) != nil {
				return false
			}

			lead.at = next
		}
	}

	// ponytail: a follower someone turns during the fade is turned down again by the next
	// step; reading each one back every second would double the calls for a rare case.
	for base, peer := range fade.peers {
		next := sleeptimer.FadeLevel(peer.from, left, span)
		if next == peer.at {
			continue
		}

		pctx, cancel := context.WithTimeout(ctx, sleepPeerTimeout)
		err := s.peerNet.post(pctx, base, "/api/volume", map[string]int{"volume": next}, forwardedVolume())

		cancel()

		if err == nil {
			peer.at = next
		}
	}

	return true
}

// restoreSleepFadeLater is restoreSleepFade off the caller's goroutine: standby reaches
// it on the backend's, and a request must not wait for the followers.
func (s *Server) restoreSleepFadeLater() { safego.Go("sleep.restore", s.restoreSleepFade) }

// restoreSleepFade gives every faded speaker back the level it had before the fade, if the
// fade's level is still the one it has: a level someone chose since is the one they want, and
// a mute is left alone (a higher level would lift it). It does nothing when nothing was faded,
// so every end of a timer can call it.
func (s *Server) restoreSleepFade() {
	fade := &s.sleepFading
	fade.mu.Lock()
	lead, peers, active := fade.lead, fade.peers, fade.active
	fade.active, fade.lead, fade.peers = false, nil, nil
	fade.mu.Unlock()

	if !active {
		return
	}

	ctx, cancel := context.WithTimeout(speaker.WithOrigin(context.Background(), "sleep", ""), sleepRestoreTimeout)
	defer cancel()

	if lead != nil && lead.at != lead.from {
		level, err := s.backend.Volume(ctx)
		if err == nil && level == lead.at && !muted(s.backend) {
			err = s.backend.SetVolume(ctx, lead.from)
			if err != nil {
				s.log.Warn("sleep timer: could not give the volume back", "volume", lead.from, "err", err)
			}
		}
	}

	for base, peer := range peers {
		if peer.at == peer.from {
			continue
		}

		level, isMuted, err := s.peerNet.volume(ctx, base)
		if err != nil || isMuted || level != peer.at {
			continue
		}

		err = s.peerNet.post(ctx, base, "/api/volume", map[string]int{"volume": peer.from}, forwardedVolume())
		if err != nil {
			s.log.Info("sleep timer: follower volume not given back", "peer", base, "err", err)
		}
	}
}
