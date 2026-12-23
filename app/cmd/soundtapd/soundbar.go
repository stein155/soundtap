// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"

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
type soundbarKeys struct{ *buttonHandler }

func newSoundbarKeys(sp keyActor, keys *speakerKeys, log *slog.Logger) soundbarKeys {
	h := newButtonHandler(sp, keys, log)
	h.confirms = true

	return soundbarKeys{h}
}

// Key hands a key of the processor to the handler, with its producer for the log of a
// confirming hold.
func (k soundbarKeys) Key(index int, pressed bool, action string, producer uint32) {
	k.handleFrom(index, pressed, action, []any{"producer", producer})
}

// resumesAfterBarReboot says whether profile plays what played again after the refusal path's
// bar reboot (lpm.Link.ResumeAfterReboot): only the SoundTouch 300 itself. The Lifestyle
// 600/650 runs as the ST300 under its own type, and was never tested with it.
func resumesAfterBarReboot(profile *model.Model) bool {
	return profile.Name == model.ST300 && profile.Type == model.Named(model.ST300).Type
}

// saveLog keeps the tail of the RAM log on flash now, through the boot script's save-log,
// as root (ADR 0066): a bar reboot cuts the module's power, and the 15-minute save before
// it may be up to 15 minutes old.
func saveLog(ctx context.Context, log *slog.Logger) {
	var err error

	switch _, missing := os.Stat(initScript); {
	case rootHelper != nil:
		err = rootHelper.SaveLog()
	case missing == nil:
		err = exec.CommandContext(ctx, initScript, "save-log").Run()
	default: // a development run: no boot script, no log to keep
	}

	if err != nil {
		log.Warn("log save", "err", err)
	}
}

// wireSoundbar hands the SoundTouch 300's soundbar processor to the web server and runs
// the link to it (ADR 0109).
func wireSoundbar(
	ctx context.Context, webSrv *web.Server, speaker *speakerstate.Speaker, keys *speakerKeys, log *slog.Logger,
) {
	bar := soundbar
	bar.BootConfirmed = webSrv.BootConfirmed
	bar.ResumeAfterReboot = resumesAfterBarReboot(&board)
	bar.SaveLog = func() { saveLog(ctx, log) }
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
