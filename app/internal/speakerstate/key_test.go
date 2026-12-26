// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate_test

import (
	"context"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func TestMuteKeepsTheLevelAndToggles(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	spk.ApplyKey("VOLUME_UP") // 30 -> 31, so the restored level is not the default
	spk.ApplyKey("MUTE")

	st := spk.StatusSnapshot()
	if st.Volume != 31 || !st.Muted || st.Output() != 0 {
		t.Fatalf("muted: %+v, want level 31 muted, output 0", st)
	}

	spk.ApplyKey("MUTE")

	if st := spk.StatusSnapshot(); st.Volume != 31 || st.Muted || st.Output() != 31 {
		t.Fatalf("unmuted: %+v, want level 31 heard", st)
	}
}

// Up on a muted speaker only unmutes, at the level it had; down steps and stays muted.
func TestVolumeKeysOnAMutedSpeaker(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		key         string
		muted       bool
		level, next int
	}{{"VOLUME_UP", false, 40, 41}, {"VOLUME_DOWN", true, 39, 38}} {
		spk := speakerstate.New()

		err := spk.SetVolume(context.Background(), 40)
		if err != nil {
			t.Fatal(err)
		}

		spk.ApplyKey("MUTE")
		spk.ApplyKey(test.key)

		if st := spk.StatusSnapshot(); st.Muted != test.muted || st.Volume != test.level {
			t.Fatalf("%s while muted: %+v, want muted %v at %d", test.key, st, test.muted, test.level)
		}

		spk.ApplyKey(test.key) // the next press steps

		if st := spk.StatusSnapshot(); st.Volume != test.next || st.Muted != test.muted {
			t.Fatalf("%s second press: %+v, want muted %v at %d", test.key, st, test.muted, test.next)
		}
	}
}

// A controller shown the level heard, 0 while muted, raises from 0: any level above it
// unmutes, also one below the level stored for the unmute; 0 stays muted.
func TestSetHeardVolumeRaisesFromTheLevelHeard(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		level int
		muted bool
	}{{10, false}, {0, true}, {45, false}} {
		spk := speakerstate.New() // level 30
		spk.ApplyKey("MUTE")

		err := spk.SetHeardVolume(context.Background(), test.level)
		if err != nil {
			t.Fatal(err)
		}

		if st := spk.StatusSnapshot(); st.Muted != test.muted || st.Volume != test.level {
			t.Fatalf("SetHeardVolume(%d) from 30 muted: %+v, want muted %v", test.level, st, test.muted)
		}
	}
}

// A muted speaker lifts its mute only when the level goes up, as stock SetTargetVolume:
// the same or a lower level is kept for the unmute and stays silent.
func TestSetVolumeUnmutesOnlyOnARaise(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		level int
		muted bool
	}{{20, true}, {30, true}, {0, true}, {31, false}} {
		spk := speakerstate.New() // level 30
		spk.ApplyKey("MUTE")

		err := spk.SetVolume(context.Background(), test.level)
		if err != nil {
			t.Fatal(err)
		}

		st := spk.StatusSnapshot()
		if st.Muted != test.muted || st.Volume != test.level || spk.Muted() != test.muted {
			t.Fatalf("SetVolume(%d) from 30 muted: %+v, want muted %v", test.level, st, test.muted)
		}
	}
}

// SetUnmutedVolume ends the mute also on a lower level, and not when the context is done.
func TestSetUnmutedVolume(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	spk.ApplyKey("MUTE")

	done, cancel := context.WithCancel(context.Background())
	cancel()

	err := spk.SetUnmutedVolume(done, 20)
	if err == nil || !spk.Muted() {
		t.Fatalf("cancelled: err %v muted %v, want an error and still muted", err, spk.Muted())
	}

	_ = spk.SetUnmutedVolume(context.Background(), 20)

	if st := spk.StatusSnapshot(); st.Muted || st.Output() != 20 {
		t.Fatalf("after SetUnmutedVolume(20): %+v, want 20 heard", st)
	}
}

func TestMutePushesTheChangeToListeners(t *testing.T) {
	t.Parallel()

	s := speakerstate.New()
	fired := 0

	s.OnPlayChange(func() { fired++ })
	s.ApplyKey("MUTE")

	if fired != 1 {
		t.Fatalf("play-change hook fired %d times, want 1", fired)
	}
}

func TestSkipKeysReachTheTransportHook(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()

	var got []string

	spk.OnTransport(func(action string) error {
		got = append(got, action)

		return nil
	})
	spk.ApplyKey("SOURCE_TOGGLE") // leave standby
	spk.ApplyKey("NEXT_TRACK")
	spk.ApplyKey("PREV_TRACK")

	if len(got) != 2 || got[0] != "NEXT_TRACK" || got[1] != "PREV_TRACK" {
		t.Fatalf("hook saw %v, want [NEXT_TRACK PREV_TRACK]", got)
	}
}

// A remote pointed at a sleeping speaker must not wake the amp through a skip.
func TestSkipKeysDoNothingInStandby(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	called := false

	spk.OnTransport(func(string) error {
		called = true

		return nil
	})
	spk.ApplyKey("NEXT_TRACK")

	if called {
		t.Fatal("skip reached the transport hook from standby")
	}
}

func TestSkipKeysAreHarmlessWithoutAHook(t *testing.T) {
	t.Parallel()

	s := speakerstate.New()
	s.ApplyKey("SOURCE_TOGGLE")
	s.ApplyKey("NEXT_TRACK") // must not panic on a nil hook
}

// Selecting Bluetooth runs the select hook once per switch to it, whichever path picked
// it; staying on Bluetooth does not run it again.
func TestBluetoothSelectHook(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	calls := make(chan struct{}, 4)

	spk.OnBluetoothSelect(func() { calls <- struct{}{} })
	spk.ApplyKey("AUX_INPUT")
	spk.ApplyKey("BLUETOOTH")
	spk.ApplyKey("BLUETOOTH")

	err := spk.SetSource(context.Background(), "BLUETOOTH")
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-calls:
	case <-time.After(2 * time.Second):
		t.Fatal("the hook did not run when Bluetooth was selected")
	}

	select {
	case <-calls:
		t.Fatal("the hook ran again while Bluetooth stayed the source")
	case <-time.After(100 * time.Millisecond):
	}

	spk.ApplyKey("SOURCE_TOGGLE") // to AUX
	spk.ApplyKey("SOURCE_TOGGLE") // back to Bluetooth

	select {
	case <-calls:
	case <-time.After(2 * time.Second):
		t.Fatal("the hook did not run on the way back to Bluetooth")
	}
}

// On a speaker without a Bluetooth radio (the SoundTouch 20 Series I and II) the source
// key only picks AUX: a tap while AUX plays stays on AUX, and a hold, which sends the
// Bluetooth key, picks AUX too, also from standby.
func TestSourceKeysWithoutBluetoothPickAux(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	spk.BluetoothPresent(func() bool { return false })

	keys := []string{"BLUETOOTH", "SOURCE_TOGGLE", "SOURCE_TOGGLE", "AUX_INPUT", "BLUETOOTH", "SOURCE_TOGGLE"}
	for _, key := range keys {
		spk.ApplyKey(key)

		if got := spk.StatusSnapshot().Source; got != "AUX" {
			t.Fatalf("after %s a speaker without Bluetooth plays %s, want AUX", key, got)
		}
	}
}

// The AUX input plays under the name the person gave it, and as "AUX" without one.
func TestAuxName(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()
	name := ""

	spk.AuxName(func() string { return name })
	spk.ApplyKey("AUX_INPUT")

	station := func() string {
		np, err := spk.NowPlaying(context.Background())
		if err != nil {
			t.Fatal(err)
		}

		return np.Station
	}
	if got := station(); got != "AUX" {
		t.Errorf("unnamed AUX plays as %q, want AUX", got)
	}

	name = "Record player"
	if got := station(); got != name {
		t.Errorf("named AUX plays as %q, want %q", got, name)
	}
}

func TestMarkMutedKeepsTheLevelAndSendsNoVolume(t *testing.T) {
	t.Parallel()

	spk := speakerstate.New()

	ctx := context.Background()

	err := spk.SetVolume(ctx, 6)
	if err != nil {
		t.Fatal(err)
	}

	fired := 0

	spk.OnVolume(func(int) { fired++ })
	spk.MarkMuted("lpm")

	st := spk.StatusSnapshot()
	if !st.Muted || st.Volume != 6 || fired != 0 {
		t.Fatalf("muted=%v volume=%d hooks=%d", st.Muted, st.Volume, fired)
	}

	_ = spk.SetUnmutedVolume(context.Background(), 6)

	if st := spk.StatusSnapshot(); st.Muted || st.Output() != 6 {
		t.Fatalf("after unmute muted=%v output=%d", st.Muted, st.Output())
	}
}

// resumeOf is what played from slot, which was no podcast.
func resumeOf(slot int, source, location, name string) *speakerstate.Resume {
	return &speakerstate.Resume{Slot: slot, Source: source, Location: location, Name: name}
}

// ResumeIf changes nothing when its check refuses the state it reads under the lock, and
// otherwise plays the preset, or with slot 0 selects the location, from standby.
func TestResumeIf(t *testing.T) {
	t.Parallel()

	const station = "http://radio.example/538"

	ctx := t.Context()

	for _, slot := range []int{0, 1} {
		spk := speakerstate.New()

		err := spk.StorePreset(ctx, 1, "TUNEIN", "stationurl", station, "Radio 538", "")
		if err != nil {
			t.Fatal(err)
		}

		var seen speakerstate.StatusSnapshot

		played, err := spk.ResumeIf(ctx, resumeOf(slot, "TUNEIN", station, "Radio 538"),
			func(status *speakerstate.StatusSnapshot) bool {
				seen = *status

				return false
			})
		if played || err != nil || !spk.IsStandby() || !seen.Standby {
			t.Fatalf("slot %d refused: played %v, %v, standby %v, seen %+v", slot, played, err, spk.IsStandby(), seen)
		}

		played, err = spk.ResumeIf(ctx, resumeOf(slot, "TUNEIN", station, "Radio 538"),
			func(status *speakerstate.StatusSnapshot) bool { return status.Standby })

		playing, nowErr := spk.NowPlaying(ctx)
		if !played || err != nil || nowErr != nil || playing.Location != station || spk.SelectedSlot() != slot {
			t.Fatalf("slot %d: played %v, %v, now %+v, slot %d", slot, played, err, playing, spk.SelectedSlot())
		}
	}
}

// A resume whose slot the owner changed since it started plays what played, not what the
// slot holds now: the ST300's bar reboot (lpm) saves the slot that started the station.
func TestResumeIfPlaysTheLocationWhenTheSlotChanged(t *testing.T) {
	t.Parallel()

	const (
		played = "http://radio.example/538"
		stored = "http://radio.example/qmusic"
	)

	ctx := t.Context()
	spk := speakerstate.New()

	err := spk.StorePreset(ctx, 1, "TUNEIN", "stationurl", stored, "Qmusic", "")
	if err != nil {
		t.Fatal(err)
	}

	resumed, err := spk.ResumeIf(ctx, resumeOf(1, "TUNEIN", played, "Radio 538"),
		func(status *speakerstate.StatusSnapshot) bool { return status.Standby })

	playing, nowErr := spk.NowPlaying(ctx)
	if !resumed || err != nil || nowErr != nil || playing.Location != played || spk.SelectedSlot() != 0 {
		t.Fatalf("played %v, %v, now %+v, slot %d; want %s without a slot",
			resumed, err, playing, spk.SelectedSlot(), played)
	}
}

// A Spotify preset is pressed even when the location played moved on from it: the phone
// moves Spotify's location on, and only the key starts Spotify itself.
func TestResumeIfPressesASpotifyPreset(t *testing.T) {
	t.Parallel()

	const stored = "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"

	ctx := t.Context()
	spk := speakerstate.New()
	spk.OnSpotifyPreset(func(string) {}) // librespot

	err := spk.StorePreset(ctx, 1, "SPOTIFY", "uri", stored, "Road trip", "")
	if err != nil {
		t.Fatal(err)
	}

	resumed, err := spk.ResumeIf(ctx, resumeOf(1, "SPOTIFY", "spotify:album:4aawyAB9vmqN3uQ7FjRGTy", "Song"),
		func(status *speakerstate.StatusSnapshot) bool { return status.Standby })

	playing, nowErr := spk.NowPlaying(ctx)
	if !resumed || err != nil || nowErr != nil || playing.Location != stored || spk.SelectedSlot() != 1 {
		t.Fatalf("played %v, %v, now %+v, slot %d; want preset 1 pressed",
			resumed, err, playing, spk.SelectedSlot())
	}
}
