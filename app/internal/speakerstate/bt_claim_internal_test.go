// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"testing"
	"time"
)

// A phone may take the amp from standby and from a source that plays nothing, never from one
// that plays or buffers.
func TestMayClaimBluetooth(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		setup func(*Speaker)
		want  bool
	}{
		"standby":      {func(*Speaker) {}, true},
		"tunein plays": {func(sp *Speaker) { sp.ConfirmPlaying(sp.BeginBuffering("TUNEIN")) }, false},
		"buffering":    {func(*Speaker) {}, false},
		"stopped":      {func(sp *Speaker) { sp.FailCurrentPlayback() }, true},
		"spotify":      {func(sp *Speaker) { _ = sp.SetSource(bg(), "SPOTIFY") }, false},
		"paused": {func(sp *Speaker) {
			_ = sp.SetSource(bg(), "SPOTIFY")
			sp.SetPaused("SPOTIFY", true)
		}, true},
		"bluetooth": {func(sp *Speaker) { _ = sp.SetSource(bg(), "BLUETOOTH") }, true},
	} {
		spk := New()
		if name != "standby" && name != "spotify" && name != "paused" && name != "bluetooth" {
			selectX(t, spk) // TuneIn, buffering
		}

		test.setup(spk)

		if got := spk.MayClaimBluetooth(); got != test.want {
			t.Errorf("%s: MayClaimBluetooth = %v, want %v (%+v)", name, got, test.want, now(t, spk))
		}
	}
}

// A Bluetooth claim from standby still raises a low volume to the wake minimum.
func TestBluetoothClaimFromStandbyKeepsTheStoredVolume(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ stored, want int }{{40, 40}, {3, 10}} {
		spk := New()
		spk.SetWakeVolumeMin(10)

		err := spk.SetVolume(bg(), test.stored)
		if err != nil {
			t.Fatal(err)
		}

		if !spk.MayClaimBluetooth() {
			t.Fatal("a phone may not wake the speaker")
		}

		err = spk.SetSource(bg(), "BLUETOOTH")
		if err != nil {
			t.Fatal(err)
		}

		if np := now(t, spk); np.Source != "BLUETOOTH" {
			t.Fatalf("source = %q, want BLUETOOTH", np.Source)
		}

		if got, _ := spk.Volume(bg()); got != test.want {
			t.Errorf("stored %d woke at %d, want %d", test.stored, got, test.want)
		}
	}
}

// claim is the stream's claim as bt-source.sh on makes it; it fails the test when the claim
// asks to listen other than listen says.
//
//nolint:revive // listen is what the claim must answer, not a mode of the helper
func claim(t *testing.T, sp *Speaker, listen bool) bool {
	t.Helper()

	taken, ear := sp.ClaimBluetoothStream()
	if ear != listen {
		t.Errorf("listen %v, want %v (%+v)", ear, listen, now(t, sp))
	}

	return taken
}

// A phone that is started takes a source that plays once its stream carries sound, its play
// before or after its stream. A stream alone does not, even with sound (a notification), nor
// a started phone that streams only silence (Spotify's remote control, Werkkamer 2026-12-30),
// nor sound more than btStartWindow after the start; one start takes the speaker once.
func TestClaimBluetoothStream(t *testing.T) {
	t.Parallel()

	stale := -btStartWindow - time.Second
	orders := []struct {
		name string
		run  func(*testing.T, *Speaker) bool
		want bool
	}{
		{"a stream alone", func(t *testing.T, spk *Speaker) bool {
			t.Helper()

			return claim(t, spk, false)
		}, false},
		{"a stream alone that sounds", func(t *testing.T, spk *Speaker) bool {
			t.Helper()

			return claim(t, spk, false) || spk.BluetoothHeard() || claim(t, spk, false)
		}, false},
		{"the play, then the stream, then sound", func(t *testing.T, spk *Speaker) bool {
			t.Helper()

			return !spk.BluetoothPlayed() && !claim(t, spk, true) && spk.BluetoothHeard() && claim(t, spk, false)
		}, true},
		{"the stream, then the play, then sound", func(t *testing.T, spk *Speaker) bool {
			t.Helper()

			return !claim(t, spk, false) && spk.BluetoothPlayed() && spk.BluetoothHeard() && claim(t, spk, false)
		}, true},
		{"a started phone that streams silence", func(t *testing.T, spk *Speaker) bool {
			t.Helper()

			if spk.BluetoothPlayed() || claim(t, spk, true) || !spk.BluetoothListen() {
				return true
			}

			spk.btPlayedAt = spk.btPlayedAt.Add(stale)

			return spk.BluetoothListen() || spk.BluetoothHeard() || claim(t, spk, false)
		}, false},
		{"a play long before the stream", func(t *testing.T, spk *Speaker) bool {
			t.Helper()
			spk.BluetoothPlayed()
			spk.btPlayedAt = spk.btPlayedAt.Add(stale)

			return claim(t, spk, false)
		}, false},
		{"a stream that ended before the play", func(t *testing.T, spk *Speaker) bool {
			t.Helper()
			claim(t, spk, false)
			spk.SetPaused("BLUETOOTH", true)

			return spk.BluetoothPlayed()
		}, false},
		{"a stream the phone's disconnect ended", func(t *testing.T, spk *Speaker) bool {
			t.Helper()
			claim(t, spk, false)
			spk.BluetoothDisconnected()

			return spk.BluetoothPlayed()
		}, false},
		{"a sound the stream's end took along", func(t *testing.T, spk *Speaker) bool {
			t.Helper()
			spk.BluetoothPlayed()
			claim(t, spk, true)
			spk.BluetoothHeard()
			spk.SetPaused("BLUETOOTH", true)

			return claim(t, spk, true)
		}, false},
		{"the stream again after the start was taken", func(t *testing.T, spk *Speaker) bool {
			t.Helper()
			spk.BluetoothPlayed()
			claim(t, spk, true)
			spk.BluetoothHeard()
			claim(t, spk, false)

			return claim(t, spk, false)
		}, false},
	}

	for source, start := range map[string]func(*testing.T, *Speaker){
		"TUNEIN": func(t *testing.T, sp *Speaker) {
			t.Helper()
			selectX(t, sp)
			sp.ConfirmPlaying(sp.BeginBuffering("TUNEIN"))
		},
		"AIRPLAY": nil, "SPOTIFY": nil, "AUX": nil,
	} {
		for _, order := range orders {
			if start == nil {
				start = func(t *testing.T, sp *Speaker) {
					t.Helper()

					err := sp.SetSource(bg(), source)
					if err != nil {
						t.Fatal(err)
					}
				}
			}

			spk := New()
			start(t, spk)

			if got := order.run(t, spk); got != order.want {
				t.Errorf("%s over %s: taken %v, want %v (%+v)", order.name, source, got, order.want, now(t, spk))
			}
		}
	}
}

// From standby, or a source that plays nothing, the stream takes the speaker once it carries
// sound, without a start; a stream that stays silent past btStartWindow wakes nothing.
func TestClaimBluetoothStreamFromStandby(t *testing.T) {
	t.Parallel()

	spk := New()
	if claim(t, spk, true) || !spk.BluetoothHeard() || !claim(t, spk, false) {
		t.Fatal("a phone's sound did not wake the speaker")
	}

	selectX(t, spk)
	spk.FailCurrentPlayback()

	if claim(t, spk, true) || !spk.BluetoothHeard() || !claim(t, spk, false) {
		t.Fatalf("a phone's sound did not take a stopped source (%+v)", now(t, spk))
	}

	silent := New()
	claim(t, silent, true)
	silent.btStreamAt = silent.btStreamAt.Add(-btStartWindow - time.Second)

	if silent.BluetoothListen() || silent.BluetoothHeard() || claim(t, silent, true) {
		t.Fatalf("a silent stream woke the speaker (%+v)", now(t, silent))
	}
}

// With Bluetooth the source the stream resumes it, sound or not: a phone that owns the speaker
// keeps it through a pause and a track change, which start the stream again.
func TestClaimBluetoothStreamWhileBluetoothPlays(t *testing.T) {
	t.Parallel()

	spk := New()

	err := spk.SetSource(bg(), "BLUETOOTH")
	if err != nil {
		t.Fatal(err)
	}

	spk.SetPaused("BLUETOOTH", true)

	if !claim(t, spk, false) || spk.BluetoothPlayed() || spk.BluetoothListen() {
		t.Fatalf("the phone's stream did not resume Bluetooth (%+v)", now(t, spk))
	}
}

// A phone whose stream runs on after Bluetooth was left is listened to again when it is
// started again before the stream ends, as bt.sh sends no new start for that stream. Only
// bt-source.sh's word counts as a stream: an AVRCP status alone is none.
func TestBluetoothStartedWhileItStreams(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		streams     bool
		then        string
		endedBefore bool
		want        bool
	}{
		"left while it streams":            {streams: true, then: "AIRPLAY", want: true},
		"left to standby while it streams": {streams: true, then: "STANDBY", want: true},
		"left, then its stream ended":      {streams: true, then: "AIRPLAY", endedBefore: true},
		"left with a status and no stream": {then: "AIRPLAY"},
	} {
		spk := New()

		if test.streams && (claim(t, spk, true) || !spk.BluetoothHeard() || !claim(t, spk, false)) {
			t.Fatalf("%s: the stream did not wake the speaker", name)
		}

		err := spk.SetSource(bg(), "BLUETOOTH")
		spk.BluetoothStatusChanged("playing")

		if err == nil {
			err = spk.SetSource(bg(), test.then)
		}

		if err != nil {
			t.Fatal(err)
		}

		if test.endedBefore {
			spk.SetPaused("BLUETOOTH", true)
		}

		if got := spk.BluetoothPlayed(); got != test.want {
			t.Errorf("%s: listen again %v, want %v", name, got, test.want)
		}
	}
}

// A phone whose stream runs while another source plays is listened to again when that source
// stops or pauses: playback moved to a phone that was Spotify's remote control streams on
// without a new start. A power-off, a change of source and a stop without a stream are no
// such stop.
func TestBluetoothFreedWhenThePlayingSourceStops(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		streams bool
		then    func(*Speaker)
		want    bool
	}{
		"spotify paused": {streams: true, then: func(sp *Speaker) { sp.SetPaused("SPOTIFY", true) }, want: true},
		"spotify stopped": {
			streams: true, then: func(sp *Speaker) { sp.FailSource("SPOTIFY", "", "gone") }, want: true,
		},
		"powered off":       {streams: true, then: func(sp *Speaker) { _ = sp.SetSource(bg(), "STANDBY") }},
		"another source":    {streams: true, then: func(sp *Speaker) { _ = sp.SetSource(bg(), "AUX") }},
		"paused, no stream": {then: func(sp *Speaker) { sp.SetPaused("SPOTIFY", true) }},
		"plays on":          {streams: true, then: func(*Speaker) {}},
	} {
		spk := New()

		err := spk.SetSource(bg(), "SPOTIFY")
		if err != nil {
			t.Fatal(err)
		}

		if test.streams {
			claim(t, spk, false)
		}

		if spk.BluetoothFreed() {
			t.Fatalf("%s: freed while Spotify plays", name)
		}

		test.then(spk)

		if got := spk.BluetoothFreed(); got != test.want {
			t.Errorf("%s: freed %v, want %v (%+v)", name, got, test.want, now(t, spk))
		}

		if test.want && (!spk.BluetoothHeard() || !claim(t, spk, false)) {
			t.Errorf("%s: the phone's sound did not take the speaker", name)
		}
	}
}
