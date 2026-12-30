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

// barKey is a 0x05 frame of the bar's remote (producer 2) as the processor sends it: the
// key code at 0x10 and its state at 0x14, 0 down, 1 or 2 up, 3 to 7 held.
func barKey(code, state uint32) []byte {
	frame := make([]byte, barFrameLen)
	frame[1] = 0x05
	binary.BigEndian.PutUint32(frame[0x08:], 2)
	binary.BigEndian.PutUint32(frame[0x10:], code)
	binary.BigEndian.PutUint32(frame[0x14:], state)

	return frame
}

// barContent is a 0x85 content request of the processor for preset 2: what at byte 2 (0
// play, 1 store), the preset at 4.
func barContent(what byte) []byte {
	frame := make([]byte, barFrameLen)
	frame[1] = 0x85
	frame[2] = what
	binary.BigEndian.PutUint32(frame[4:], 2)

	return frame
}

const (
	barFrameLen = 128
	barPreset2  = 0x42
	barUp       = 1
	barUpToo    = 2
	barHeld     = 3
	barPlay     = 0
	barStore    = 1
)

// barRig is the SoundTouch 300's key path in a test: the processor's frames go to the
// soundbar keys and the speaker as the link hands them on, and actor records what the keys
// themselves do, which is nothing.
type barRig struct {
	t     *testing.T
	spk   *speakerstate.Speaker
	keys  *soundbarKeys
	actor *fakeActor
	conf  *deviceConfirm
}

func newBarRig(t *testing.T) *barRig {
	t.Helper()

	conf := testConfirmer(t)
	actor := newFakeActor(true)
	rig := &barRig{
		t: t, spk: speakerstate.New(), keys: newSoundbarKeys(actor, testKeys(conf), slog.New(slog.DiscardHandler)),
		actor: actor, conf: conf,
	}
	rig.tune("/station/s6712", "Radio 2")

	stored, err := rig.spk.StoreCurrentAsPreset("PRESET_2")
	if !stored || err != nil {
		t.Fatalf("stored=%v err=%v", stored, err)
	}

	rig.tune("/station/s6707", "Radio 1")

	return rig
}

func (r *barRig) tune(location, name string) {
	r.t.Helper()

	err := r.spk.Select(r.t.Context(), "TUNEIN", "", location, name, "", "")
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *barRig) replay(frames ...[]byte) {
	lpm.KeyFrames(r.spk, r.keys, slog.New(slog.DiscardHandler), frames...)
	synctest.Wait()
}

// playing is the location the speaker plays.
func (r *barRig) playing() string {
	now, err := r.spk.NowPlaying(r.t.Context())
	if err != nil || now == nil {
		return ""
	}

	return now.Location
}

// preset2 is the location preset 2 holds.
func (r *barRig) preset2() string {
	presets, _ := r.spk.Presets(r.t.Context())
	for _, p := range presets {
		if p.Slot == 2 {
			return p.Location
		}
	}

	return ""
}

// check fails unless the speaker plays playing, preset 2 holds preset2, and the keys did
// nothing of their own.
func (r *barRig) check(when, playing, preset2 string) {
	r.t.Helper()

	if got := r.playing(); got != playing {
		r.t.Fatalf("%s: plays %q, want %q", when, got, playing)
	}

	if got := r.preset2(); got != preset2 {
		r.t.Fatalf("%s: preset 2 holds %q, want %q", when, got, preset2)
	}

	if applied, stored := r.actor.snapshot(); len(applied) != 0 || len(stored) != 0 {
		r.t.Fatalf("%s: keys=%v stored=%v, want nothing from the 0x05 keys", when, applied, stored)
	}
}

// A tap of a preset on the bar's remote plays it and stores nothing, however long after;
// a hold stores once, from the processor's request. The 0x05 keys do nothing of their
// own: stock only counts them, and the processor sends what a key does as a 0x85. SoundTap
// read a release as a second press, so every tap stored after holdToStore: the owner found
// every preset of the bar on one station.
func TestSoundbarTapPlaysAndHoldStoresOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newBarRig(t)

		rig.replay(barKey(barPreset2, 0))
		time.Sleep(150 * time.Millisecond)
		rig.replay(barKey(barPreset2, barUp), barContent(barPlay))
		time.Sleep(2 * holdToStore)
		synctest.Wait()
		rig.check("after a tap", "/station/s6712", "/station/s6712")

		rig.tune("/station/s6707", "Radio 1")
		rig.replay(barKey(barPreset2, 0))
		time.Sleep(confirmHold)
		rig.replay(barKey(barPreset2, barHeld), barContent(barStore))
		time.Sleep(time.Second)
		rig.replay(barKey(barPreset2, barUpToo))
		time.Sleep(2 * holdToStore)
		synctest.Wait()
		rig.check("after a hold", "/station/s6707", "/station/s6707")

		// Transport and power taps: the 0x05 alone does nothing, as on stock.
		for _, code := range []uint32{0x55, 0x56, 0x59, 0x5a, 0x1a, 0x4c} {
			rig.replay(barKey(code, 0), barKey(code, barUp))
		}

		rig.check("after transport and power taps", "/station/s6707", "/station/s6707")
	})
}

// While a request waits, a tap of a remote preset confirms nothing and a hold of
// confirmHold confirms; neither plays nor stores, also when the processor's request comes
// just after the release. Once the request is answered, or ran out, the next tap plays.
func TestSoundbarRemoteConfirmsAndPlaysNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newBarRig(t)
		radio1, radio2 := "/station/s6707", "/station/s6712"

		done := wait(rig.conf, "POST /api/firmware")

		rig.replay(barKey(barPreset2, 0))
		time.Sleep(150 * time.Millisecond)
		rig.replay(barKey(barPreset2, barUp))
		time.Sleep(50 * time.Millisecond)
		rig.replay(barContent(barPlay))
		time.Sleep(confirmHold)
		synctest.Wait()

		if ok, _ := answered(done); ok {
			t.Fatal("a tap confirmed the request")
		}

		rig.check("a tap while a request waits", radio1, radio2)

		rig.replay(barKey(barPreset2, 0))
		time.Sleep(confirmHold)
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("answered=%v err=%v, want the hold to confirm", ok, err)
		}

		rig.replay(barKey(barPreset2, barHeld), barContent(barStore))
		time.Sleep(time.Second)
		rig.replay(barKey(barPreset2, barUpToo))
		time.Sleep(50 * time.Millisecond)
		rig.replay(barContent(barStore), barContent(barPlay))
		rig.check("the confirming hold", radio1, radio2)

		time.Sleep(time.Second)
		rig.replay(barKey(barPreset2, 0), barKey(barPreset2, barUp), barContent(barPlay))
		rig.check("a tap after the confirmation", radio2, radio2)

		rig.tune(radio1, "Radio 1")

		done = wait(rig.conf, "POST /api/factory-reset")

		time.Sleep(2 * time.Minute)
		synctest.Wait()

		if ok, _ := answered(done); !ok {
			t.Fatal("the request did not run out")
		}

		rig.replay(barKey(barPreset2, 0), barKey(barPreset2, barUp), barContent(barPlay))
		rig.check("a tap after the request ran out", radio2, radio2)
	})
}

// A release the processor never sent, or the link dropped, keeps the keys confirming, and
// every 0x85 dropped, no longer than soundbarKeyLost.
func TestSoundbarLostReleaseEndsTheHold(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newBarRig(t)

		done := wait(rig.conf, "POST /api/firmware")

		rig.replay(barKey(barPreset2, 0))
		time.Sleep(confirmHold)
		synctest.Wait()

		ok, err := answered(done)
		if !ok || err != nil {
			t.Fatalf("answered=%v err=%v, want the hold to confirm", ok, err)
		}

		if !rig.keys.Confirming() {
			t.Fatal("not confirming while the confirming key is down")
		}

		time.Sleep(soundbarKeyLost)
		synctest.Wait()

		if rig.keys.Confirming() {
			t.Fatalf("still confirming %v after the key went down with no release", soundbarKeyLost)
		}

		rig.replay(barContent(barPlay))
		rig.check("a tap after the lost release", "/station/s6712", "/station/s6712")
	})
}

// The confirming key pressed again in the trail after its release, for a request that
// began meanwhile, is a hold of its own: it confirms that request.
func TestSoundbarKeyPressedAgainInTheTrailConfirmsTheNextRequest(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newBarRig(t)

		for _, what := range []string{"POST /api/firmware", "POST /api/factory-reset"} {
			done := wait(rig.conf, what)

			rig.replay(barKey(barPreset2, 0))
			time.Sleep(confirmHold)
			synctest.Wait()

			ok, err := answered(done)
			if !ok || err != nil {
				t.Fatalf("%s: answered=%v err=%v, want the hold to confirm", what, ok, err)
			}

			rig.replay(barKey(barPreset2, barUp))
			time.Sleep(confirmTrail / 4)
		}

		rig.check("two confirmations", "/station/s6707", "/station/s6712")
	})
}
