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

// A phone that is started takes a source that plays, its play before or after its stream;
// a stream alone does not, nor a play or a stream more than btStartWindow apart, and one
// start takes the speaker once.
func TestClaimBluetoothStream(t *testing.T) {
	t.Parallel()

	stale := -btStartWindow - time.Second
	orders := []struct {
		name string
		run  func(*Speaker) bool
		want bool
	}{
		{"a stream alone", (*Speaker).ClaimBluetoothStream, false},
		{"the play, then the stream", func(sp *Speaker) bool {
			return !sp.BluetoothPlayed() && sp.ClaimBluetoothStream()
		}, true},
		{"the stream, then the play", func(sp *Speaker) bool {
			return !sp.ClaimBluetoothStream() && sp.BluetoothPlayed() && sp.ClaimBluetoothStream()
		}, true},
		{"a play long before the stream", func(sp *Speaker) bool {
			sp.BluetoothPlayed()
			sp.btPlayedAt = sp.btPlayedAt.Add(stale)

			return sp.ClaimBluetoothStream()
		}, false},
		{"a stream that ended before the play", func(sp *Speaker) bool {
			sp.ClaimBluetoothStream()
			sp.SetPaused("BLUETOOTH", true)

			return sp.BluetoothPlayed()
		}, false},
		{"a stream the phone's disconnect ended", func(sp *Speaker) bool {
			sp.ClaimBluetoothStream()
			sp.BluetoothDisconnected()

			return sp.BluetoothPlayed()
		}, false},
		{"the stream again after the start was taken", func(sp *Speaker) bool {
			sp.BluetoothPlayed()
			sp.ClaimBluetoothStream()

			return sp.ClaimBluetoothStream()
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

			if got := order.run(spk); got != order.want {
				t.Errorf("%s over %s: taken %v, want %v (%+v)", order.name, source, got, order.want, now(t, spk))
			}
		}
	}
}

// From standby, or a source that plays nothing, the stream alone takes the speaker, as before.
func TestClaimBluetoothStreamFromStandby(t *testing.T) {
	t.Parallel()

	spk := New()
	if !spk.ClaimBluetoothStream() {
		t.Fatal("a phone's stream did not wake the speaker")
	}

	selectX(t, spk)
	spk.FailCurrentPlayback()

	if !spk.ClaimBluetoothStream() {
		t.Fatalf("a phone's stream did not take a stopped source (%+v)", now(t, spk))
	}
}

// A phone whose stream runs on after Bluetooth was left takes the speaker back when it is
// started again before the stream ends, as bt.sh sends no new start for that stream. Only
// bt.sh's word counts as a stream: an AVRCP status alone is none.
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

		if test.streams && !spk.ClaimBluetoothStream() {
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
			t.Errorf("%s: claim again %v, want %v", name, got, test.want)
		}
	}
}
