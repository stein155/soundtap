// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

// countingPhone counts the pauses and drops it is asked for, and never sounds.
func countingPhone(pauses, drops *atomic.Int32) btPhone {
	return btPhone{
		pause: func() error {
			pauses.Add(1)

			return nil
		},
		play: func() error { return nil },
		disconnect: func([]dbus.ObjectPath) error {
			drops.Add(1)

			return nil
		},
		heard:     func() uint64 { return 0 },
		started:   func() uint64 { return 0 },
		connected: func() map[dbus.ObjectPath]uint64 { return nil },
		asleep:    func() bool { return false },
	}
}

// keepingPhone is countingPhone connected as connects says, which hands the phones each drop
// keeps to kept.
func keepingPhone(pauses, drops *atomic.Int32, connects *atomic.Pointer[map[dbus.ObjectPath]uint64],
	kept chan<- []dbus.ObjectPath,
) btPhone {
	phone := countingPhone(pauses, drops)
	phone.connected = func() map[dbus.ObjectPath]uint64 { return *connects.Load() }
	phone.disconnect = func(keep []dbus.ObjectPath) error {
		drops.Add(1)

		kept <- keep

		return nil
	}

	return phone
}

func TestFollowBluetoothLeavesAndDropsTheLink(t *testing.T) {
	t.Parallel()

	speaker := speakerstate.New()

	var pauses, drops atomic.Int32

	ctx := t.Context()

	go followBluetooth(ctx, speaker, countingPhone(&pauses, &drops), 50*time.Millisecond, slog.Default())

	speaker.ApplyKey(sourceBluetooth)
	time.Sleep(50 * time.Millisecond)
	speaker.ApplyKey("AUX_INPUT")
	waitFor(t, "the pause", func() bool { return pauses.Load() == 1 })
	waitFor(t, "the link to drop", func() bool { return drops.Load() == 1 })
}

func TestFollowBluetoothKeepsTheLinkWhenSelectedAgain(t *testing.T) {
	t.Parallel()

	speaker := speakerstate.New()

	var pauses, drops atomic.Int32

	ctx := t.Context()

	go followBluetooth(ctx, speaker, countingPhone(&pauses, &drops), 200*time.Millisecond, slog.Default())

	speaker.ApplyKey(sourceBluetooth)
	time.Sleep(50 * time.Millisecond)
	speaker.ApplyKey("AUX_INPUT")
	waitFor(t, "the pause", func() bool { return pauses.Load() == 1 })
	speaker.ApplyKey(sourceBluetooth)
	time.Sleep(300 * time.Millisecond)

	if drops.Load() != 0 {
		t.Fatal("dropped the link of a Bluetooth selected again")
	}
}

// A phone connects within the idle minute after Bluetooth was left, and is not playing yet
// when the minute is over. Its link is kept: it just connected. It is the phone that walked out
// of range, which left Bluetooth, coming back; or a second phone, and the first phone, left
// unused, still loses its link.
func TestFollowBluetoothKeepsThePhoneThatConnectedSince(t *testing.T) {
	t.Parallel()

	const phoneA, phoneB = dbus.ObjectPath("/org/bluez/hci0/dev_A"), dbus.ObjectPath("/org/bluez/hci0/dev_B")

	for name, test := range map[string]struct {
		since map[dbus.ObjectPath]uint64
		keep  dbus.ObjectPath
	}{
		"the phone came back": {since: map[dbus.ObjectPath]uint64{phoneA: 2}, keep: phoneA},
		"a second phone came": {since: map[dbus.ObjectPath]uint64{phoneA: 1, phoneB: 1}, keep: phoneB},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			speaker := speakerstate.New()

			var pauses, drops atomic.Int32

			var connects atomic.Pointer[map[dbus.ObjectPath]uint64]

			connects.Store(&map[dbus.ObjectPath]uint64{phoneA: 1})

			kept := make(chan []dbus.ObjectPath, 1)

			go followBluetooth(t.Context(), speaker, keepingPhone(&pauses, &drops, &connects, kept),
				200*time.Millisecond, slog.Default())

			speaker.ApplyKey(sourceBluetooth)
			time.Sleep(50 * time.Millisecond)
			speaker.ApplyKey("POWER")
			waitFor(t, "the pause", func() bool { return pauses.Load() == 1 })
			connects.Store(&test.since)

			select {
			case keep := <-kept:
				if !slices.Equal(keep, []dbus.ObjectPath{test.keep}) {
					t.Fatalf("the drop kept %v, want only %s", keep, test.keep)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no link was dropped after idle")
			}
		})
	}
}

// The pause for leaving Bluetooth is still inside bluetoothctl when the phone's sound is heard
// (it pressed play, and woke the speaker). Once the pause returns, the phone is told to play
// again, whether its claim has taken Bluetooth back yet or not; Bluetooth picked by key, with
// no sound heard, leaves it paused, as does a phone only started, which the ear does not count.
func TestFollowBluetoothPlaysAPhoneHeardWhileItsPauseWasOnItsWay(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		heard, started, reselect bool
		left                     string
		want                     int32
	}{
		"the phone sounded and took Bluetooth back":  {heard: true, reselect: true, want: 1},
		"the phone sounded, its claim still to come": {heard: true, want: 1},
		"Bluetooth picked by key":                    {reselect: true},
		"started into standby, no sound yet":         {started: true, left: sourceStandby, want: 1},
		"started under another source, no sound":     {started: true},
		"started under another source by Spotify":    {started: true, left: "SPOTIFY"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			speaker := speakerstate.New()
			inPause, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})

			var pauses, heard, started, reads atomic.Uint64

			var plays atomic.Int32

			go func() {
				defer close(done)

				followBluetooth(ctx, speaker, btPhone{
					pause: func() error {
						if pauses.Add(1) == 1 { // the first pause holds on, as bluetoothctl does
							inPause <- struct{}{}

							<-release
						}

						return nil
					},
					play: func() error {
						plays.Add(1)

						return nil
					},
					disconnect: func([]dbus.ObjectPath) error { return nil },
					heard: func() uint64 {
						reads.Add(1)

						return heard.Load()
					},
					started:   started.Load,
					connected: func() map[dbus.ObjectPath]uint64 { return nil },
					asleep:    func() bool { return speaker.StatusSnapshot().Source == sourceStandby },
				}, time.Hour, slog.Default())
			}()

			sel := func(source string) {
				err := speaker.SetSource(t.Context(), source)
				if err != nil {
					t.Fatal(err)
				}
			}

			// Select Bluetooth and leave it until the loop has seen it leave: the first pause is
			// on its way and cannot be called back.
			for left := false; !left; {
				for _, source := range []string{sourceBluetooth, "AUX"} {
					sel(source)

					select {
					case <-inPause:
						left = true
					case <-time.After(20 * time.Millisecond): // a turn for the loop to see it
					}

					if left {
						break
					}
				}
			}

			if test.left != "" {
				sel(test.left)
			}

			if test.heard {
				heard.Add(1)
			}

			if test.started {
				started.Add(1)
			}

			if test.reselect {
				sel(sourceBluetooth)
			}

			close(release)

			// The loop reads the count on the leave and once more when the pause returned; it
			// stops only after that pass, so a play it sent is counted.
			waitFor(t, "the pause to return", func() bool { return reads.Load() == 2 })
			cancel()
			<-done

			if got := plays.Load(); got != test.want {
				t.Fatalf("plays %d, want %d", got, test.want)
			}
		})
	}
}

func TestYieldBluetoothWaitsForTheWriterToGo(t *testing.T) {
	t.Parallel()

	routed := filepath.Join(t.TempDir(), "routed")

	err := os.WriteFile(routed, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	var woken atomic.Bool

	// bt.sh, woken: it reads the selected source and reaps its writer a moment later.
	wake := func() {
		woken.Store(true)

		go func() {
			time.Sleep(100 * time.Millisecond)

			_ = os.Remove(routed)
		}()
	}

	start := time.Now()

	yieldBluetooth(routed, wake, 5*time.Second)

	if !woken.Load() {
		t.Fatal("bt.sh was not woken")
	}

	if exists(routed) {
		t.Fatal("yieldBluetooth returned while the writer still ran")
	}

	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestYieldBluetoothIsBoundedWithoutAnAnswer(t *testing.T) {
	t.Parallel()

	routed := filepath.Join(t.TempDir(), "routed")

	err := os.WriteFile(routed, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()

	yieldBluetooth(routed, func() {}, 100*time.Millisecond)

	if took := time.Since(start); took > time.Second {
		t.Fatalf("a bt.sh that never answers held the source change for %v", took)
	}
}

func TestYieldBluetoothWithNothingRoutedReturnsAtOnce(t *testing.T) {
	t.Parallel()

	woken := false

	yieldBluetooth(filepath.Join(t.TempDir(), "routed"), func() { woken = true }, time.Second)

	if woken {
		t.Fatal("woke bt.sh with nothing of Bluetooth's on the bus")
	}
}
