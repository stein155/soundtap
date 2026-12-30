// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"encoding/binary"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/hw/model"
	"github.com/stein155/soundtap/app/internal/lpm"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// Only the SoundTouch 300 resumes after the refusal path's bar reboot: the Lifestyle
// 600/650 runs the same link under its own type, and the other models have no soundbar.
func TestResumesAfterBarRebootOnTheST300Only(t *testing.T) {
	t.Parallel()

	lifestyle, err := model.ForVariant("bardeen")
	if err != nil {
		t.Fatal(err)
	}

	st300, wla := model.Named(model.ST300), model.Named(model.WLA)

	if lifestyle.Name != model.ST300 {
		t.Fatalf("the Lifestyle runs as %q, not as the ST300: this test no longer covers it", lifestyle.Name)
	}

	for _, test := range []struct {
		profile *model.Model
		want    bool
	}{{&st300, true}, {&lifestyle, false}, {&wla, false}} {
		if got := resumesAfterBarReboot(test.profile); got != test.want {
			t.Errorf("%s (%s): %v, want %v", test.profile.Name, test.profile.Type, got, test.want)
		}
	}
}

// barFrame is a frame of the processor's key queue: op, byte 2 and the u32 at 0x10 (a 0x05's
// key, state 1 at 0x14 as the remote sends it at the release) or at 4 (a 0x85's preset).
func barFrame(op, what byte, which uint32) []byte {
	frame := make([]byte, 128)
	frame[1], frame[2] = op, what

	if op == 0x05 {
		binary.BigEndian.PutUint32(frame[0x08:], 2)
		binary.BigEndian.PutUint32(frame[0x10:], which)
		binary.BigEndian.PutUint32(frame[0x14:], 1)
	} else {
		binary.BigEndian.PutUint32(frame[4:], which)
	}

	return frame
}

// The SoundTouch 300's remote confirms through the soundbar: while a request waits, a tap of
// preset 2 (its key, then the processor's play) confirms nothing and plays nothing, and a
// hold (the processor's store, then the key) confirms it and stores nothing. A store just
// after it stores nothing either, and with nothing waiting for a while the store stores again.
func TestSoundbarRemoteHoldConfirms(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)
		spk := speakerstate.New()
		log := slog.New(slog.DiscardHandler)
		remote := lpm.NewRemote(spk, soundbarKeys{confirm: conf, log: log}, log)
		tune := func(location string) {
			err := spk.Select(t.Context(), "TUNEIN", "", location, location, "", "")
			if err != nil {
				t.Fatal(err)
			}
		}
		state := func() (string, string) {
			now, _ := spk.NowPlaying(t.Context())
			presets, _ := spk.Presets(t.Context())

			for _, p := range presets {
				if p.Slot == 2 {
					return now.Location, p.Location
				}
			}

			return now.Location, ""
		}

		tune("/station/s6712")

		stored, err := spk.StoreCurrentAsPreset("PRESET_2")
		if !stored || err != nil {
			t.Fatalf("stored=%v err=%v", stored, err)
		}

		tune("/station/s6707")

		done := wait(conf, "POST /api/core-update")

		remote.Frame(barFrame(0x05, 0, 0x42))
		remote.Frame(barFrame(0x85, 0, 2))
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("a tap confirmed the request")
		}

		if playing, _ := state(); playing != "/station/s6707" {
			t.Fatalf("a tap while a request waits played %s", playing)
		}

		remote.Frame(barFrame(0x85, 1, 2))
		remote.Frame(barFrame(0x05, 0, 0x42))
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("the hold: answered=%v err=%v, want it to confirm", ok, err)
		}

		if playing, preset := state(); playing != "/station/s6707" || preset != "/station/s6712" {
			t.Fatalf("the confirming hold played %s or stored %s", playing, preset)
		}

		remote.Frame(barFrame(0x85, 1, 2))

		if _, preset := state(); preset != "/station/s6712" {
			t.Fatalf("a store just after the confirmation stored preset 2 at %s", preset)
		}

		time.Sleep(soundbarAfterWait)
		remote.Frame(barFrame(0x85, 1, 2))

		if _, preset := state(); preset != "/station/s6707" {
			t.Fatalf("a hold with nothing waiting left preset 2 at %s, want it stored", preset)
		}
	})
}
