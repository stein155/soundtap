// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"log/slog"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// lpmKeyPair is how far apart a key (0x05) and the processor's request for it (0x85) may
// come and still be one press: a tap's request came 1 to 77 ms after its key, the store of a
// three second hold 0.6 s before it (2026-12-30), and a longer hold's earlier still.
const lpmKeyPair = 5 * time.Second

// Remote takes the frames of the key queue, the processor's keys (0x05) and its requests
// (0x85), one at a time in their order: from the link's handler, or from a test that replays
// a capture of the bar's remote.
//
// Awake, the processor times taps and holds itself and sends what a key does: a 0x85 plays
// or stores a preset or is a transport key, a 0x50 is power or an input. Stock acts on those
// alone. In standby it sends no 0x85, only the key, so there Remote does what a preset does
// on any other speaker in standby: it wakes the speaker and plays. The other keys do nothing
// in standby there either, and power comes as a 0x50.
//
// While a request waits for a confirmation the keys do nothing else, and only the processor's
// own hold confirms: its store of a preset, which then stores nothing. A tap confirms nothing,
// and in standby, where the processor tells no tap from a hold, no key confirms.
type Remote struct {
	spk  *speakerstate.Speaker
	keys Keys
	log  *slog.Logger

	// stored is the key of the processor's last store and when it came, woke the last key done
	// in standby and when: each keeps the other from acting a second time within lpmKeyPair.
	// A play is not kept, as it comes after its key.
	stored, woke     string
	storedAt, wokeAt time.Time
}

// NewRemote is a Remote that acts on spk and confirms through keys.
func NewRemote(spk *speakerstate.Speaker, keys Keys, log *slog.Logger) *Remote {
	return &Remote{spk: spk, keys: keys, log: log}
}

// Frame takes one frame of the key queue.
func (r *Remote) Frame(frame []byte) {
	switch frame[1] {
	case lpmKey:
		r.key(frame)
	case lpmContent:
		r.content(frame)
	default:
		// Not a frame of the key queue.
	}
}

// key takes a 0x05, which comes when the key is let go.
func (r *Remote) key(frame []byte) {
	key, ok := lpmKeyOf(frame)

	switch {
	case !ok || !strings.HasPrefix(key, "PRESET_") || !r.spk.StatusSnapshot().Standby:
		// Awake the processor's request says what a key does.
	case key == r.stored && time.Since(r.storedAt) < lpmKeyPair:
		// The processor stored this key's preset already, as a hold's store comes before its key.
	case r.keys.Waiting():
		r.log.Info("lpm key in standby confirms nothing: switch the bar on, then hold a preset", "key", key)
	default:
		r.log.Info("lpm preset in standby", "key", key)
		r.spk.ApplyKey(key)
		r.woke, r.wokeAt = key, time.Now()
	}
}

// content takes a 0x85: play or store a preset, or a transport key.
func (r *Remote) content(frame []byte) {
	key, store := lpmContentOf(frame)
	if key == "" {
		return
	}

	if store {
		defer func() { r.stored, r.storedAt = key, time.Now() }()
	}

	switch waiting := r.keys.Waiting(); {
	case time.Since(r.wokeAt) < lpmKeyPair && (store || key == r.woke):
		r.log.Info("lpm content request ignored: its key acted in standby", "key", key, "store", store)
	case waiting && store:
		if r.keys.Confirm(key) {
			r.log.Info("lpm hold confirmed a request", "key", key)
		}
	case waiting:
		r.log.Info("lpm content request ignored: a request waits for a hold", "key", key, "store", store)
	case store:
		_, err := r.spk.StoreCurrentAsPreset(key)
		if err != nil {
			r.log.Error("lpm store preset", "key", key, "err", err)
		}
	default:
		// A key of the bar's remote, as a key pressed on any other speaker: a preset
		// picked there ends a group's standby.
		r.spk.ApplyKey(key)
	}
}
