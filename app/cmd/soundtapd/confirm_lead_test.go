// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/web"
)

// A key that went down shortly before the request began waiting is the hold for it, as
// on the SoundTouch 300 where the owner's remote key went down 0.6 s before the request:
// it confirms once held confirmHold from the start of the wait, and does nothing else,
// although the press is past holdToStore by then. Its release goes to the confirmation.
func TestKeyDownBeforeTheRequestConfirms(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		handler, actor := panelHandler(conf)

		handler.Handle(1, true, "PRESET_1")
		time.Sleep(600 * time.Millisecond)

		done := wait(conf, "POST /api/firmware")

		time.Sleep(confirmHold - time.Millisecond)
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("confirmed before the key was held confirmHold into the wait")
		}

		time.Sleep(time.Millisecond)
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("answered=%v err=%v, want the key already down to confirm", ok, err)
		}

		time.Sleep(time.Second)
		handler.Handle(1, false, "PRESET_1")
		synctest.Wait()

		if keys, stored := actor.snapshot(); len(keys) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want nothing from the confirming key", keys, stored)
		}

		handler.Handle(1, true, "PRESET_1")
		handler.Handle(1, false, "PRESET_1")

		if actor.count("PRESET_1") != 1 {
			t.Fatal("the next press of the key did not play its preset")
		}
	})
}

// The owner's case on the SoundTouch 300: remote key 1 (producer 2) down before the request,
// held through. The log says the key was already down and names the producer, and nothing
// tries to store.
func TestSoundbarKeyDownBeforeTheRequestConfirms(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		var (
			logged strings.Builder
			mu     sync.Mutex
		)

		actor := newFakeActor(false)
		shared := testKeys(conf)
		keys := newSoundbarKeys(actor, shared, slog.New(slog.NewTextHandler(writerFunc(func(b []byte) (int, error) {
			mu.Lock()
			defer mu.Unlock()

			return logged.Write(b)
		}), nil)))

		keys.Key(0x41, true, "PRESET_1", 2)
		time.Sleep(600 * time.Millisecond)

		done := wait(conf, "POST /api/firmware")

		time.Sleep(confirmHold)
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("answered=%v err=%v, want the remote key held through to confirm", ok, err)
		}

		keys.Key(0x41, false, "PRESET_1", 2)
		time.Sleep(time.Second)
		synctest.Wait()

		if applied, stored := actor.snapshot(); len(applied) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want no store attempt and no play", applied, stored)
		}

		mu.Lock()
		out := logged.String()
		mu.Unlock()

		for _, want := range []string{
			"button already down held for a waiting request", "button confirmed a request", "producer=2",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("log %q lacks %q", out, want)
			}
		}
	})
}

// Let go before confirmHold into the wait, a key already down confirms nothing, plays
// nothing and asks again.
func TestKeyDownBeforeTheRequestReleasedEarly(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		var shows panelShows

		conf.show = shows.show
		handler, actor := panelHandler(conf)

		handler.Handle(1, true, "PRESET_1")
		time.Sleep(600 * time.Millisecond)

		done := wait(conf, "POST /api/reboot")

		time.Sleep(time.Second)
		handler.Handle(1, false, "PRESET_1")
		time.Sleep(confirmHold)
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("a key let go early confirmed the request")
		}

		if keys, stored := actor.snapshot(); len(keys) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want the release swallowed", keys, stored)
		}

		if got := shows.all(); len(got) != 2 || got[1] != "Restart?" {
			t.Fatalf("panel = %q, want the prompt and then the prompt again", got)
		}

		err := <-done
		if !errors.Is(err, web.ErrNotConfirmed) {
			t.Fatalf("confirm = %v, want ErrNotConfirmed", err)
		}
	})
}

// A key down confirmLead or longer before the request ran its own hold, or lost its
// release on the polled keypad: it is not taken as the hold.
func TestLongHeldKeyDoesNotConfirmALaterRequest(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		handler, actor := panelHandler(conf)

		handler.Handle(1, true, "PRESET_1")
		time.Sleep(confirmLead)
		synctest.Wait()

		done := wait(conf, "POST /api/factory-reset")

		time.Sleep(2 * confirmHold)
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("a key down since confirmLead before the request confirmed it")
		}

		if _, stored := actor.snapshot(); len(stored) != 1 {
			t.Fatalf("stored=%v, want the preset stored by its own hold", stored)
		}

		handler.Handle(1, false, "PRESET_1")

		err := <-done
		if !errors.Is(err, web.ErrNotConfirmed) {
			t.Fatalf("confirm = %v, want ErrNotConfirmed", err)
		}
	})
}

// Volume keys already down never confirm and keep ramping; neither does a key of the other
// models' IR remote, which acts as usual.
func TestVolumeAndRemoteDownBeforeTheRequestDoNotConfirm(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		handler, actor := panelHandler(conf)
		remoteActor := newFakeActor(true)
		remote := newButtonHandler(remoteActor, testKeys(conf), quietLog()) // as runIR builds it: confirms stays false

		handler.Handle(0, true, keyVolumeDown)
		remote.Handle(0x41, true, "PRESET_2")
		time.Sleep(500 * time.Millisecond)

		done := wait(conf, "POST /api/reboot")

		time.Sleep(2 * confirmHold)
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("a volume or remote key already down confirmed the request")
		}

		handler.Handle(0, false, keyVolumeDown)
		remote.Handle(0x41, false, "PRESET_2")

		if actor.count(keyVolumeDown) < 2 {
			t.Fatal("the volume key stopped ramping when the request began")
		}

		if _, stored := remoteActor.snapshot(); len(stored) != 1 {
			t.Fatalf("remote stored=%v, want its preset hold to work as usual", stored)
		}

		err := <-done
		if !errors.Is(err, web.ErrNotConfirmed) {
			t.Fatalf("confirm = %v, want ErrNotConfirmed", err)
		}
	})
}

// The source key's Bluetooth hold and the Bluetooth key's pairing hold, armed before the
// request, are dropped: the key confirms and switches nothing.
func TestKeyDownBeforeTheRequestDropsItsHolds(t *testing.T) {
	t.Parallel()

	for _, key := range []string{keySourceToggle, sourceBluetooth} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				conf := testConfirmer(t)

				handler, actor := panelHandler(conf)
				handler.auxHoldBT = true

				var paired atomic.Bool

				handler.btPair = func() { paired.Store(true) }

				handler.Handle(3, true, key)
				time.Sleep(time.Second)

				done := wait(conf, "POST /api/wifi")

				time.Sleep(confirmHold)
				synctest.Wait()
				handler.Handle(3, false, key)

				ok, err := answered(done)
				if !ok || err != nil {
					t.Fatalf("answered=%v err=%v, want confirmed", ok, err)
				}

				time.Sleep(time.Second)
				synctest.Wait()

				if keys, _ := actor.snapshot(); len(keys) != 0 || paired.Load() {
					t.Fatalf("keys=%v paired=%v, want nothing switched", keys, paired.Load())
				}
			})
		})
	}
}

// A hold taken from before the request still confirms only that request: one that
// replaces it meanwhile gets no confirmation from it, and the first gets 409.
func TestKeyDownBeforeTheRequestDoesNotConfirmANewerOne(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		handler, actor := panelHandler(conf)

		handler.Handle(1, true, "PRESET_1")
		time.Sleep(600 * time.Millisecond)

		first := wait(conf, "POST /api/reboot")

		time.Sleep(confirmHold / 2)

		second := wait(conf, "POST /api/factory-reset")

		time.Sleep(2 * confirmHold)
		synctest.Wait()

		err := <-first
		if !errors.Is(err, web.ErrConfirmSuperseded) {
			t.Fatalf("first = %v, want ErrConfirmSuperseded", err)
		}

		if ok, _ := answered(second); ok {
			t.Fatal("a hold taken for the first request confirmed the second")
		}

		handler.Handle(1, false, "PRESET_1")
		time.Sleep(time.Second)
		synctest.Wait()

		if keys, stored := actor.snapshot(); len(keys) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want nothing", keys, stored)
		}

		err = <-second
		if !errors.Is(err, web.ErrNotConfirmed) {
			t.Fatalf("second = %v, want ErrNotConfirmed", err)
		}
	})
}

// A key down as part of a counting recovery chord stays the chord's.
func TestChordKeyDownBeforeTheRequestDoesNotConfirm(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		var fired atomic.Bool

		handler := newButtonHandler(newFakeActor(true), testKeys(conf), quietLog(),
			recoveryChords(func() { fired.Store(true) }, func() {}, nil)...)
		handler.chordShow = newFakeChordPanel()
		handler.confirms = true

		handler.Handle(1, true, "PRESET_1")
		handler.Handle(0, true, keyVolumeDown)
		time.Sleep(500 * time.Millisecond)

		done := wait(conf, "POST /api/reboot")

		time.Sleep(2 * confirmHold)
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("a chord key confirmed the request")
		}

		time.Sleep(chordHold)
		synctest.Wait()

		if !fired.Load() {
			t.Fatal("the chord no longer fired")
		}

		handler.Handle(0, false, keyVolumeDown)
		handler.Handle(1, false, "PRESET_1")

		err := <-done
		if !errors.Is(err, web.ErrNotConfirmed) {
			t.Fatalf("confirm = %v, want ErrNotConfirmed", err)
		}
	})
}

// A press handled as the request began, after confirmPressed found no request waiting and
// before the confirmer could see the key, is taken by the handler itself.
func TestPressRacingTheRequestIsTaken(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		handler, actor := panelHandler(conf)
		// Handle split at the point of the race: the press is handled with no request
		// waiting, the request begins, and only then does the handler report the key.
		handler.mu.Lock()
		handler.handle(1, true, "PRESET_1")

		done := wait(conf, "POST /api/reboot")

		handler.trackDown("PRESET_1")
		handler.mu.Unlock()
		time.Sleep(confirmHold)
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("answered=%v err=%v, want the racing press to confirm", ok, err)
		}

		handler.Handle(1, false, "PRESET_1")
		time.Sleep(time.Second)
		synctest.Wait()

		if keys, stored := actor.snapshot(); len(keys) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want nothing", keys, stored)
		}
	})
}

// The ST300's processor sends its own preset request (0x85) next to a remote key, and a
// store while the key stays down; the link drops it while Confirming. That covers the wait
// before any key, the confirming key, the confirming key still down after it confirmed, up
// to its release and the grace after it, in which the processor sends the request of a
// key it saw let go, and a second key swallowed meanwhile, up to its own release. With
// nothing waiting it never holds, and a press of the confirming key after a lost release is
// a key of its own again.
func TestSoundbarKeysConfirmingCoversTheWholeHold(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)
		actor := newFakeActor(true)
		keys := newSoundbarKeys(actor, testKeys(conf), slog.New(slog.DiscardHandler))

		check := func(when string, want bool) {
			t.Helper()

			if got := keys.Confirming(); got != want {
				t.Fatalf("%s: Confirming=%v, want %v", when, got, want)
			}
		}
		confirmed := func(done <-chan error) {
			t.Helper()

			time.Sleep(confirmHold)
			synctest.Wait()

			ok, err := answered(done)
			if !ok || err != nil {
				t.Fatalf("answered=%v err=%v, want the held key to confirm", ok, err)
			}
		}

		keys.Key(0x42, true, "PRESET_2", 2)
		check("a key down with nothing waiting", false)
		keys.Key(0x42, false, "PRESET_2", 2)

		done := wait(conf, "GET /api/debug")

		check("a request waiting, no key yet", true)

		keys.Key(0x42, true, "PRESET_2", 2)
		keys.Key(0x43, true, "PRESET_3", 2)
		check("the confirming key down", true)

		confirmed(done)
		check("the key still down after it confirmed", true)

		keys.Key(0x42, false, "PRESET_2", 2)
		check("the confirming key let go, the swallowed one still down", true)

		keys.Key(0x43, false, "PRESET_3", 2)
		check("both keys let go, within the grace", true)
		time.Sleep(confirmTrail)
		synctest.Wait()
		check("both keys let go", false)

		done = wait(conf, "GET /api/debug")

		keys.Key(0x42, true, "PRESET_2", 2)
		confirmed(done)

		// Its release lost: the next press is a key of its own again.
		keys.Key(0x42, true, "PRESET_2", 2)
		check("pressed again after a lost release", false)
		keys.Key(0x42, false, "PRESET_2", 2)

		if applied, stored := actor.snapshot(); len(applied) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want nothing from the processor's keys", applied, stored)
		}
	})
}

// A second press of the confirming key without a release in between, the release lost, is
// the same hold while it has not run its time: it confirms confirmHold after the first press.
func TestConfirmingKeyPressedAgainBeforeItRanIsTheSameHold(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)
		handler, actor := panelHandler(conf)

		done := wait(conf, "POST /api/firmware")

		handler.Handle(1, true, "PRESET_1")
		time.Sleep(confirmHold / 2)
		handler.Handle(1, true, "PRESET_1")
		time.Sleep(confirmHold / 2)
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("answered=%v err=%v, want the hold from the first press to confirm", ok, err)
		}

		handler.Handle(1, false, "PRESET_1")

		if keys, stored := actor.snapshot(); len(keys) != 0 || len(stored) != 0 {
			t.Fatalf("keys=%v stored=%v, want nothing from the confirming key", keys, stored)
		}
	})
}

// On 2026-12-30 preset 2 on the SoundTouch 300's remote confirmed a request, and the next
// request found the same key pressed about a second before it: the hold left by the first
// confirmation, its release never seen (SoundTap read the release state as a press), kept
// the key from being adopted, and the preset stored instead. A release lost within
// soundbarKeyLost must not do that either.
func TestSoundbarKeyAdoptedAfterAConfirmationWithoutRelease(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)
		actor := newFakeActor(true)
		keys := newSoundbarKeys(actor, testKeys(conf), slog.New(slog.DiscardHandler))

		done := wait(conf, "GET /api/debug")

		keys.Key(0x42, true, "PRESET_2", 2)
		time.Sleep(confirmHold)
		synctest.Wait()

		isAnswered, err := answered(done)
		if !isAnswered || err != nil {
			t.Fatalf("answered=%v err=%v, want the first hold to confirm", isAnswered, err)
		}

		time.Sleep(soundbarKeyLost / 2)
		keys.Key(0x42, true, "PRESET_2", 2) // no release came in between
		time.Sleep(1080 * time.Millisecond)

		done = wait(conf, "GET /api/debug")

		time.Sleep(confirmHold)
		synctest.Wait()

		isAnswered, err = answered(done)
		if !isAnswered || err != nil {
			t.Fatalf("answered=%v err=%v, want the key down before the request to be adopted", isAnswered, err)
		}

		if _, stored := actor.snapshot(); len(stored) != 0 {
			t.Fatalf("stored %v, want the adopted key to store nothing", stored)
		}
	})
}
