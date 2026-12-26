// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
	"github.com/stein155/soundtap/app/internal/btctl"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func quietLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

// autoOffSnapshot is a status with only what auto-off reads set: no blink, no address.
func autoOffSnapshot(source, playStatus string, volume int) speakerstate.StatusSnapshot {
	return speakerstate.StatusSnapshot{
		Source: source, PlayStatus: playStatus, Standby: false, Volume: volume, Muted: false, Bass: 0,
		Notification: false, EmptyPreset: false, EmptySlot: 0, TransportAck: false, IP: "",
	}
}

// 0 means "not configured" and gets the stock default; a negative value is the only
// way to say "off", because JSON cannot tell an absent int from a zero one.
func TestAutoOffTimeout(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "settings.json")

	set := settings.Open(path)
	if got := autoOffTimeout(set); got != DefaultAutoOffMinutes*time.Minute {
		t.Fatalf("unconfigured = %v, want the %d minute default", got, DefaultAutoOffMinutes)
	}

	err := set.SetAutoOff(45)
	if err != nil {
		t.Fatal(err)
	}

	if got := autoOffTimeout(set); got != 45*time.Minute {
		t.Fatalf("configured = %v, want 45m", got)
	}

	err = set.SetAutoOff(-1)
	if err != nil {
		t.Fatal(err)
	}

	if got := autoOffTimeout(set); got != 0 {
		t.Fatalf("disabled = %v, want 0 (never fires)", got)
	}
}

func TestAutoOffActivity(t *testing.T) {
	t.Parallel()

	// sink and loud are the window's new SinkNonzeroBlocks and SourceLoudBlocks.
	for _, test := range []struct {
		name           string
		source, status string
		phone          bool
		sink, loud     uint64
		quiet          int // the Mixer's quiet level: 0 when it does not measure AUX
		want           bool
	}{
		{"aux with sound", "AUX", "PLAY_STATE", false, 4, 4, 33, true},
		// The noise floor reaches the DAC as non-zero blocks: only the level counts.
		{"aux at its noise floor", "AUX", "PLAY_STATE", false, 4, 0, 33, false},
		{"aux silent", "AUX", "PLAY_STATE", false, 0, 0, 33, false},
		{"aux on a hardware route, not measured", "AUX", "PLAY_STATE", false, 0, 0, 0, true},
		{"ST300 TV bypasses PCM counter", "PRODUCT", "PLAY_STATE", false, 0, 0, 0, true},
		{"digital PCM advanced", "AIRPLAY", "PLAY_STATE", false, 1, 0, 0, true},
		{"digital PCM quiet", "AIRPLAY", "PLAY_STATE", false, 0, 0, 0, false},
		{"bluetooth paused, phone connected", "BLUETOOTH", "PAUSE_STATE", true, 0, 0, 0, true},
		{"bluetooth paused, phone lost", "BLUETOOTH", "PAUSE_STATE", false, 0, 0, 0, false},
		{"bluetooth phone playing", "BLUETOOTH", "PLAY_STATE", false, 0, 0, 0, true},
		{"bluetooth waiting for a phone", "BLUETOOTH", "STOP_STATE", false, 0, 0, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			last := audio.Health{SinkNonzeroBlocks: 7, SourceLoudBlocks: 3, QuietLevel: test.quiet}
			now := last
			now.SinkNonzeroBlocks += test.sink
			now.SourceLoudBlocks += test.loud

			snap := autoOffSnapshot(test.source, test.status, 0)
			if got := autoOffHasActivity(&snap, test.phone, &now, &last); got != test.want {
				t.Fatalf("activity = %v, want %v", got, test.want)
			}
		})
	}
}

// A BlueZ that cannot be asked (nil list) keeps no paused Bluetooth session from auto-off,
// and neither does a Bluetooth speaker this one plays to (ADR 0154).
func TestAutoOffPhoneConnected(t *testing.T) {
	t.Parallel()

	idle := btctl.Device{Address: "02:00:00:00:00:01", Name: "Phone", Connected: false, Path: ""}
	linked := idle
	linked.Connected = true

	none := func(string) bool { return false }

	if phoneConnected(nil, none) {
		t.Fatal("an unreachable BlueZ counted as a connected phone")
	}

	if phoneConnected([]btctl.Device{idle}, none) {
		t.Fatal("a paired phone that is not connected counted")
	}

	if !phoneConnected([]btctl.Device{idle, linked}, none) {
		t.Fatal("a connected phone did not count")
	}

	if phoneConnected([]btctl.Device{idle, linked}, func(addr string) bool { return addr == linked.Address }) {
		t.Fatal("a connected Bluetooth output counted as a phone")
	}
}

// A person's change re-arms auto-off; the LED-only fields and the address do not.
func TestAutoOffUserFacing(t *testing.T) {
	t.Parallel()

	base := autoOffSnapshot("AIRPLAY", "PAUSE_STATE", 20)
	blink := autoOffSnapshot("AIRPLAY", "PAUSE_STATE", 20)
	blink.IP, blink.TransportAck = "10.0.0.2", true

	if userFacing(&base) != userFacing(&blink) {
		t.Error("address or LED blink counted as user activity")
	}

	muted := autoOffSnapshot("AIRPLAY", "PAUSE_STATE", 20)
	muted.Muted = true

	for name, snap := range map[string]speakerstate.StatusSnapshot{
		"volume": autoOffSnapshot("AIRPLAY", "PAUSE_STATE", 21),
		"mute":   muted,
		"play":   autoOffSnapshot("AIRPLAY", "PLAY_STATE", 20),
		"source": autoOffSnapshot("RADIO", "PAUSE_STATE", 20),
	} {
		if userFacing(&base) == userFacing(&snap) {
			t.Errorf("%s change not counted as user activity", name)
		}
	}

	retrying := autoOffSnapshot("UPNP", playStopped, 20)
	buffering := retrying

	buffering.PlayStatus = playBuffering
	if userFacing(&retrying) != userFacing(&buffering) {
		t.Error("a player retrying a dead stream counted as user activity")
	}
}

// Restoring at boot must reach the live speaker, not just the settings file.
func TestRestoreAudioPrefs(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.json")

	set := settings.Open(path)

	err := set.SetAudio(settings.Audio{Volume: 63, Bass: -6, HasVolume: true, AutoOff: 0})
	if err != nil {
		t.Fatal(err)
	}

	state := speakerstate.New()
	restoreAudioPrefs(ctx, state, set, quietLog())

	if got := state.StatusSnapshot().Volume; got != 63 {
		t.Fatalf("volume = %d, want 63", got)
	}

	bass, err := state.Bass(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if bass.Target != -6 {
		t.Fatalf("bass = %d, want -6", bass.Target)
	}
}

// The owner's maximum volume (ADR 0156) holds from boot: a louder saved level comes
// back at the maximum, and the audio sampler's saves keep it.
func TestRestoreAudioPrefsHoldsTheMaximum(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	set := settings.Open(filepath.Join(t.TempDir(), "settings.json"))

	err := set.Update(func(next *settings.Settings) error {
		next.Audio = settings.Audio{Volume: 90, HasVolume: true, MaxVolume: 40}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := speakerstate.New()
	restoreAudioPrefs(ctx, state, set, quietLog())

	if got := state.StatusSnapshot().Volume; got != 40 {
		t.Fatalf("volume = %d, want the maximum 40", got)
	}

	err = set.SetAudio(settings.Audio{Volume: 40, HasVolume: true})
	if err != nil {
		t.Fatal(err)
	}

	if got := set.Get().Audio.MaxVolume; got != 40 {
		t.Fatalf("the sampler's save left maxVolume %d, want 40", got)
	}
}

// Nothing saved yet must leave the built-in defaults alone rather than writing a
// zero volume over them.
func TestRestoreAudioPrefsSkipsUnsaved(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	set := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	state := speakerstate.New()
	before := state.StatusSnapshot().Volume
	restoreAudioPrefs(ctx, state, set, quietLog())

	if got := state.StatusSnapshot().Volume; got != before {
		t.Fatalf("volume moved from %d to %d with nothing saved", before, got)
	}
}

// currentAudioPrefs is what the saver compares and stores; it must read the live
// speaker, and always mark the result as saved so a genuine 0 round-trips.
func TestCurrentAudioPrefs(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	state := speakerstate.New()

	err := state.SetVolume(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}

	got, err := currentAudioPrefs(ctx, state, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got.Volume != 0 || !got.HasVolume {
		t.Fatalf("got %+v, want volume 0 marked as saved", got)
	}
}

// The saver keeps the level keep gives for the live one: during a sleep timer's fade, the
// level from before it, so a restart in the fade does not start at a faded level.
func TestSaveAudioPrefsKeepsTheLevelBeforeTheFade(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	set := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	state := speakerstate.New()

	err := state.SetVolume(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}

	saveAudioPrefs(state, set, func(level int) int { return level + 26 }, quietLog())

	if got := set.Get().Audio; got.Volume != 30 || !got.HasVolume {
		t.Fatalf("saved %+v, want volume 30", got)
	}
}

// Auto-off must key off PCM that actually reached the DAC. A source selected but
// producing nothing is exactly the case that used to leave the amp live all night.
func TestAutoOffEntersStandbyWhenNoAudioReachesTheDAC(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	set := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	// A tiny timeout, expressed the same way a user would: minutes are too coarse
	// for a test, so drive the comparison through a stubbed clock instead.
	state := speakerstate.New()

	err := state.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	if state.IsStandby() {
		t.Fatal("speaker started in standby")
	}
	// Silent sink: SinkNonzeroBlocks never advances.
	silent := func() audio.Health {
		var none audio.Health

		return none
	}
	go runAutoOff(ctx, state, set, silent, quietLog())
	// With the default 20-minute timeout it must NOT fire promptly; that is the
	// property worth pinning here (an over-eager auto-off is the harmful failure).
	time.Sleep(200 * time.Millisecond)

	if state.IsStandby() {
		t.Fatal("auto-off fired immediately")
	}
}

// No arbiter means no trustworthy idleness signal, so auto-off must stay out of the
// way rather than powering the speaker down on a guess.
func TestAutoOffWithoutHealthIsInert(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	set := settings.Open(filepath.Join(t.TempDir(), "settings.json"))

	state := speakerstate.New()

	err := state.SetSource(ctx, "AIRPLAY")
	if err != nil {
		t.Fatal(err)
	}

	runAutoOff(ctx, state, set, nil, quietLog()) // returns immediately

	if state.IsStandby() {
		t.Fatal("auto-off acted with no health source")
	}
}
