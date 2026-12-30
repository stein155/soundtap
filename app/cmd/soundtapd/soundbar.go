// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/lpm"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/web"
)

// soundbarKeys is how the SoundTouch 300 confirms a waiting request (lpm.Keys, ADR 0055): it
// has no buttons of its own, so its remote is the only way to confirm an update, a reset or
// the way back to Bose; it needs someone in the room, or an IR blaster in front of the bar.
// The processor shows a hold only as its store of a preset (0x85), so that hold confirms,
// and only with the bar switched on.
type soundbarKeys struct {
	confirm *deviceConfirm
	log     *slog.Logger
}

// soundbarAfterWait is how long after a request ended the remote still only confirms: the
// processor sends a hold's store only well into the hold, and a hold under way as the request
// was confirmed or ran out must not store a preset after it.
const soundbarAfterWait = 5 * time.Second

// Waiting says whether a request waits for a confirmation, or ended a moment ago.
func (k soundbarKeys) Waiting() bool {
	return k.confirm.waiting() != 0 || time.Since(k.confirm.endedAt()) < soundbarAfterWait
}

// Confirm confirms the waiting request with key held on the remote.
func (k soundbarKeys) Confirm(key string) bool {
	if !k.confirm.held(k.confirm.waiting()) {
		return false
	}

	k.log.Info("button confirmed a request", "key", key, "by", "soundbar remote")

	return true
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
	goSafe("lpm", func() { bar.Run(ctx, speaker, soundbarKeys{confirm: keys.confirm, log: log}, log) })
}
