// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"fmt"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/web"
)

// trialSoundClip is the test sound of an untested model's trial (ADR 0146).
const trialSoundClip = "trial.wav"

const (
	// trialSoundWait bounds the wait for the test sound: from standby the amplifier alone
	// takes up to 4 seconds. It ends before the web UI gives up.
	trialSoundWait = 10 * time.Second
	// trialSoundPoll is how often the wait looks; far shorter than the clip.
	trialSoundPoll = 50 * time.Millisecond
)

// trialSound plays the test sound through the same path as every chime and at their level.
// Unlike an event chime it also plays from standby and on every ask: somebody stands there
// and listens for it.
type trialSound struct {
	url  string
	play func(context.Context, speaker.Notification) error
	// level is the level a chime plays at, 0 while muted.
	level func() int
	// announcing and health are the arbiter's; nil without one.
	announcing func() bool
	health     audioHealth
	wait       time.Duration
}

// wireTrialSound gives the trial of an untested model its test sound.
func wireTrialSound(wiring *audioWiring, tap *audioTap) {
	if wiring.trial == nil {
		return
	}

	wiring.web.SetBuiltinClip(trialSoundClip, genTonesWAV(
		tone{523, 300}, tone{0, 60}, tone{659, 300}, tone{0, 60}, tone{784, 500}), "audio/wav")

	sound := &trialSound{
		url:        "http://127.0.0.1:" + wiring.port + "/api/speaker/audio/" + trialSoundClip,
		play:       wiring.sp.PlayNotification,
		level:      func() int { return chimeVolume(wiring.sp.StatusSnapshot().Output(), board.ChimeVolume) },
		announcing: tap.Announcing, health: tap.Health,
		wait: trialSoundWait,
	}
	wiring.trial.playWith(sound.run)
}

// run plays the test sound and returns once its samples reach the DAC, or why they do not:
// the owner judges the speaker by this sound, so "playing" must not be a guess.
func (s *trialSound) run(ctx context.Context) error {
	level := s.level()
	if level == 0 {
		return web.ErrTrialMuted
	}

	if s.announcing == nil || s.health == nil {
		return web.ErrTrialSilent
	}

	err := s.play(ctx, chimeNotification(s.url, level))
	if err != nil {
		return fmt.Errorf("play the test sound: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, s.wait)
	defer cancel()

	for !s.announcing() {
		if !sleepCtx(ctx, trialSoundPoll) {
			return web.ErrTrialSilent
		}
	}

	// Counted from here: before the clip, music may have reached the DAC.
	for heard := s.health().SinkNonzeroBlocks; s.health().SinkNonzeroBlocks == heard; {
		if !sleepCtx(ctx, trialSoundPoll) {
			return web.ErrTrialSilent
		}
	}

	return nil
}
