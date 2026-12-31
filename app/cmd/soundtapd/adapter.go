// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/stein155/soundtap/app/internal/abl"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// adapterSession is the running link to the adapter's host, nil until it runs.
//
//nolint:gochecknoglobals // process-wide state: the link sets it, the mixer and API read it
var adapterSession atomic.Pointer[abl.Session]

// adapterActions is how many of the host's keys and selections may wait for the one before.
const adapterActions = 16

// originHostLink names the adapter's host as the origin of what it changes: its keys and
// presets are no pick on this speaker, and do not end a group's standby.
const originHostLink = "host link"

// adapterFullScale is the mixer level while the host or the soundbar applies the volume.
const adapterFullScale = 100

// mixerLevel is the level the mixer plays at: full scale while the host product or the
// soundbar processor applies the volume (stock VOLUME_FORWARD_ABL, ADR 0109), the volume
// itself otherwise.
func mixerLevel(output int) int {
	if session := adapterSession.Load(); session != nil && session.OwnsVolume() {
		return adapterFullScale
	}

	return soundbar.MixerLevel(output)
}

// volumePastBus reports whether the host product or the soundbar processor applies the
// listening volume after the bus, to an announcement mixed in too. Not mixerLevel: right
// after the bar resumes that is silent for a moment while the processor still owns the
// volume.
func volumePastBus() bool {
	if session := adapterSession.Load(); session != nil && session.OwnsVolume() {
		return true
	}

	return soundbar.OwnsVolume()
}

// adapterSpeaker is the speaker as the link sees it. abl.Speaker's methods take no context,
// so it carries the link's own.
type adapterSpeaker struct {
	ctx     context.Context //nolint:containedctx // abl.Speaker's methods take none: the link's lifetime
	speaker *speakerstate.Speaker
	do      func(func()) // runs what may take long away from the bus
}

func (a adapterSpeaker) Playing() bool {
	st := a.speaker.StatusSnapshot()

	return !st.Standby && st.Source != ""
}

func (a adapterSpeaker) Volume() int { return a.speaker.StatusSnapshot().Volume }

// SetVolume takes a level the host reported unmuted: the host plays it, so SoundTap's mute
// ends too, also when the level is below the one stored for the unmute.
func (a adapterSpeaker) SetVolume(level int) {
	_ = a.speaker.SetUnmutedVolume(speakerstate.WithOrigin(a.ctx, originHostLink, ""), level)
}

// MarkMuted takes the host's own mute.
func (a adapterSpeaker) MarkMuted() { a.speaker.MarkMuted(originHostLink) }

// HostLeft follows the host to its own source or off, as stock does: SoundTap stops.
func (a adapterSpeaker) HostLeft() { a.do(func() { _ = a.speaker.EnterStandby(a.ctx) }) }

// newAdapterWorker runs what the host asks one at a time, in order, away from the bus: a
// preset or a follower's key can take seconds, and a host that is not polled meanwhile takes
// the adapter for gone. It returns what hands an action over; one that no longer fits, or
// comes after ctx ended, is dropped.
func newAdapterWorker(ctx context.Context, log *slog.Logger) func(func()) {
	actions := make(chan func(), adapterActions)

	goSafe("adapter keys", func() {
		for {
			select {
			case <-ctx.Done():
				return
			case action := <-actions:
				action()
			}
		}
	})

	return func(action func()) {
		select {
		case actions <- action:
		default:
			log.Warn("adapter: the speaker is busy, a request of the host is dropped")
		}
	}
}

// runAdapterLink runs the SoundTouch adapter's link to its host product until ctx ends: it
// finds the host, selects the adapter on it while SoundTap plays, and hands the volume over
// (docs/hardware/lisa/README.md). A model without the link never calls it.
func runAdapterLink(ctx context.Context, speaker *speakerstate.Speaker, btPair func(), log *slog.Logger) {
	port, err := abl.OpenSerial(ctx, board.HostLinkDev) // the module's UART0 (stock /dev/ttyO0)
	if err != nil {
		log.Error("adapter link", "err", err)

		return
	}

	context.AfterFunc(ctx, func() { _ = port.Close() })
	handOver := newAdapterWorker(ctx, log)
	session := abl.NewSession(abl.NewMaster(port, nil), adapterSpeaker{ctx: ctx, speaker: speaker, do: handOver}, log)
	// The adapter takes its host's name, as stock's product XML for that host does.
	session.OnHost = func(host abl.Host) { speaker.SetType(board.Type + " (" + host.Product() + ")") }
	session.Bluetooth = board.BTUart != ""
	session.OnKey = func(key string, preset int, store bool) {
		hostKey := adapterHostKey{key: key, preset: preset, store: store}

		handOver(func() { adapterKey(ctx, speaker, btPair, hostKey, log) })
	}
	session.OnSelect = func(preset int) {
		handOver(func() {
			if preset > 0 {
				_ = speaker.PlayPreset(speakerstate.WithOrigin(ctx, originHostLink, ""), preset)
			} else if speaker.StatusSnapshot().Standby {
				// Wakes into the last source, as stock's TellBoseAppToSelectLastSoundtouchSource.
				speaker.ApplyKeyFrom(originHostLink, "POWER")
			}
		})
	}
	// The hook's level is 0 while muted: the host gets the volume itself and the mute apart.
	speaker.OnVolume(func(int) {
		st := speaker.StatusSnapshot()
		session.SetVolume(st.Volume)
		session.SetMute(st.Muted)
	})
	adapterSession.Store(session)
	session.Run(ctx)
}

// adapterKey does what a key of the host's remote asks: a preset played or stored, a
// transport key, Bluetooth pairing or clearing the pairings.
func adapterKey(
	ctx context.Context, speaker *speakerstate.Speaker, btPair func(), hostKey adapterHostKey, log *slog.Logger,
) {
	switch {
	case hostKey.preset > 0 && hostKey.store:
		ok, err := speaker.StoreCurrentAsPreset(fmt.Sprintf("PRESET_%d", hostKey.preset))
		if err != nil || !ok {
			log.Warn("adapter: host remote store preset", "preset", hostKey.preset, "stored", ok, "err", err)
		}
	case hostKey.preset > 0:
		_ = speaker.PlayPreset(speakerstate.WithOrigin(ctx, originHostLink, ""), hostKey.preset)
	case hostKey.key == abl.KeyBTPair:
		if btPair != nil {
			btPair()
		}
	case hostKey.key == abl.KeyBTClear:
		// Not cut short when the link ends: the owner asked for the pairings to go.
		clearBluetoothPairings(context.WithoutCancel(ctx), log)
	case hostKey.key != "":
		speaker.ApplyKeyFrom(originHostLink, hostKey.key)
	default: // no key and no preset: nothing to do
	}
}

// adapterHostKey is one key of the host's remote as the link reports it: a key name, or a
// preset to play or (store) to store.
type adapterHostKey struct {
	key    string
	preset int
	store  bool
}
