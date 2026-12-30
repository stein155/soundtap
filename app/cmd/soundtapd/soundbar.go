// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/lpm"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/web"
)

// soundbarKeys is the button handler for the keys the soundbar processor reports. They
// confirm a waiting request (buttonHandler.confirms): the SoundTouch 300 has no buttons of
// its own, so its remote (producer 2) is the only way to confirm an update, a reset or the
// way back to Bose; it needs someone in the room, or an IR blaster in front of the bar.
// The producer is logged with every hold (ADR 0055).
//
// They do nothing else (buttonHandler.confirmOnly). Stock's A4VServer only counts the
// 0x05 keys for its usage data; the processor times taps and holds itself and sends what
// a key does as a request of its own: a 0x85 plays or stores a preset or is a transport
// key, a 0x50 is power or an input.
type soundbarKeys struct {
	*buttonHandler

	keyMu sync.Mutex             // orders the edges; taken before the handler's mu
	lost  map[string]*time.Timer // per key down: takes it as released after soundbarKeyLost
}

// soundbarKeyLost is how long a key of the processor may stay down before soundbarKeys
// takes it as released. A release the processor never sent, or the handler dropped, would
// otherwise keep the keys confirming, and every 0x85 dropped, until that key came again.
// It is well past a confirming hold and the processor's own hold to store.
const soundbarKeyLost = 10 * time.Second

func newSoundbarKeys(sp keyActor, keys *speakerKeys, log *slog.Logger) *soundbarKeys {
	h := newButtonHandler(sp, keys, log)
	h.confirms = true
	h.confirmOnly = true

	return &soundbarKeys{buttonHandler: h, keyMu: sync.Mutex{}, lost: map[string]*time.Timer{}}
}

// Key hands a key of the processor to the handler, with its producer for the log of a
// confirming hold.
func (k *soundbarKeys) Key(index int, pressed bool, action string, producer uint32) {
	k.keyMu.Lock()
	defer k.keyMu.Unlock()

	k.key(index, pressed, action, producer)
}

// key is Key with keyMu held: the edges and the releases taken for lost ones reach the
// handler one at a time, in order, so a taken release cannot let go of a newer press.
//
//nolint:revive // Key's signature
func (k *soundbarKeys) key(index int, pressed bool, action string, producer uint32) {
	if timer := k.lost[action]; timer != nil {
		timer.Stop()
		delete(k.lost, action)
	}

	if pressed {
		var timer *time.Timer

		timer = time.AfterFunc(soundbarKeyLost, func() {
			k.keyMu.Lock()
			defer k.keyMu.Unlock()

			if k.lost[action] != timer {
				return
			}

			k.log.Warn("soundbar key release never came; taken as released", "key", action, "after", soundbarKeyLost)
			k.key(index, false, action, producer)
		})
		k.lost[action] = timer
	}

	k.handleFrom(index, pressed, action, []any{"producer", producer})
}

// resumesAfterBarReboot says whether profile plays what played again after the refusal path's
// bar reboot (lpm.Link.ResumeAfterReboot): only the SoundTouch 300 itself. The Lifestyle
// 600/650 runs as the ST300 under its own type, and was never tested with it.
func resumesAfterBarReboot(profile *model.Model) bool {
	return profile.Name == model.ST300 && profile.Type == model.Named(model.ST300).Type
}

// wireSoundbar hands the SoundTouch 300's soundbar processor to the web server and runs
// the link to it (ADR 0109).
func wireSoundbar(
	ctx context.Context, webSrv *web.Server, speaker *speakerstate.Speaker, keys *speakerKeys, log *slog.Logger,
) {
	bar := soundbar
	bar.BootConfirmed = webSrv.BootConfirmed
	bar.ResumeAfterReboot = resumesAfterBarReboot(&board)
	bar.Alarms = webSrv
	bar.Sleep = webSrv
	bar.Problem = func(refused bool) {
		if !refused {
			problems.clear("soundbar")

			return
		}

		problems.set("soundbar", lpm.RefusedWarning)
	}
	webSrv.AttachSoundbar(web.SoundbarHooks{
		Speakers: bar.Soundbar,
		Tone:     bar.Tone,
		SetTone:  bar.SetTone,
		Choices: map[string]web.SoundbarChoice{
			"audio-mode": {Get: bar.AudioModes.Get, Set: bar.AudioModes.Set},
			"cec-mode":   {Get: bar.CECModes.Get, Set: bar.CECModes.Set},
			"hdmi-input": {Get: bar.HDMIInputs.Get, Set: bar.HDMIInputs.Set},
		},
		LipSync:      bar.LipSync,
		SetLipSync:   bar.SetLipSync,
		LipSyncMax:   lpm.LipSyncMax,
		StartADAPTiQ: bar.StartADAPTiQ,
		PickInput:    bar.PickInput,
	})
	goSafe("lpm", func() { bar.Run(ctx, speaker, newSoundbarKeys(speaker, keys, log), log) })
}
