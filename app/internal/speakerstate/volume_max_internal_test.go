// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"context"
	"sync"
	"testing"

	"github.com/stein155/soundtap/app/internal/speaker"
)

const testVolumeMax = 40

// capped is a speaker at level with the owner's maximum at testVolumeMax.
func capped(t *testing.T, level int) *Speaker {
	t.Helper()

	spk := New()

	err := spk.SetVolume(bg(), level)
	if err != nil {
		t.Fatal(err)
	}

	err = spk.SetVolumeMax(bg(), testVolumeMax)
	if err != nil {
		t.Fatal(err)
	}

	return spk
}

// No way of turning the speaker up goes past the owner's maximum volume (ADR 0156).
func TestVolumeMaxHoldsEveryWrite(t *testing.T) {
	t.Parallel()

	paths := map[string]func(*Speaker) error{
		// The web app, the AirPlay sender's slider, UPnP, MQTT, scenes, alarms, a restore.
		"SetVolume": func(spk *Speaker) error { return spk.SetVolume(bg(), 90) },
		// The Home tile and Spotify Connect.
		"SetHeardVolume": func(spk *Speaker) error { return spk.SetHeardVolume(bg(), 90) },
		// The soundbar's processor (its own keys and IR remote), the host link, an alarm.
		"SetUnmutedVolume": func(spk *Speaker) error { return spk.SetUnmutedVolume(bg(), 90) },
		// A phone over Bluetooth AVRCP, in steps of at most ten.
		"SetBluetoothVolume": func(spk *Speaker) error {
			for range 10 {
				v, _ := spk.Volume(bg())

				_, _, err := spk.SetBluetoothVolume(bg(), v, 90, false)
				if err != nil {
					return err
				}
			}

			return nil
		},
		// The speaker's own buttons and the IR remote.
		"VOLUME_UP": func(spk *Speaker) error {
			for range 30 {
				spk.ApplyKey(keyVolumeUp)
			}

			return nil
		},
	}
	for name, turnUp := range paths {
		spk := capped(t, 20)

		err := turnUp(spk)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if got, _ := spk.Volume(bg()); got != testVolumeMax {
			t.Errorf("%s: volume %d, want the maximum %d", name, got, testVolumeMax)
		}
	}
}

// Below the maximum nothing changes: a lower level is set as asked.
func TestVolumeMaxLeavesLowerLevels(t *testing.T) {
	t.Parallel()

	spk := capped(t, 20)

	err := spk.SetVolume(bg(), 35)
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := spk.Volume(bg()); got != 35 {
		t.Fatalf("volume %d, want 35", got)
	}
}

// A maximum below the level playing brings it down at once, and the gain follows; none
// lets it up again.
func TestVolumeMaxBringsALouderLevelDown(t *testing.T) {
	t.Parallel()

	spk := New()

	err := spk.SetVolume(bg(), 80)
	if err != nil {
		t.Fatal(err)
	}

	var heard []int

	spk.OnVolume(func(level int) { heard = append(heard, level) })

	err = spk.SetVolumeMax(bg(), 50)
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := spk.Volume(bg()); got != 50 || len(heard) != 1 || heard[0] != 50 {
		t.Fatalf("volume %d, hooks %v; want 50 and [50]", got, heard)
	}

	err = spk.SetVolumeMax(bg(), 0)
	if err != nil {
		t.Fatal(err)
	}

	err = spk.SetVolume(bg(), 90)
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := spk.Volume(bg()); got != 90 {
		t.Fatalf("volume %d without a maximum, want 90", got)
	}
}

// One that asks past the maximum while the speaker sits at it is told the maximum: the
// soundbar's processor turned up by its own remote, the host, Spotify's slider.
func TestVolumeMaxSetsBackWhoAskedMore(t *testing.T) {
	t.Parallel()

	spk := capped(t, testVolumeMax)

	var (
		mu    sync.Mutex
		heard []int
	)

	spk.OnVolume(func(level int) {
		mu.Lock()

		heard = append(heard, level)
		mu.Unlock()
	})

	err := spk.SetUnmutedVolume(context.Background(), 60)
	if err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(heard) != 1 || heard[0] != testVolumeMax {
		t.Fatalf("hooks %v, want [%d]", heard, testVolumeMax)
	}
}

// Asking a muted speaker at the maximum for more is turning it up: it unmutes, at the
// maximum, as it does below it.
func TestVolumeMaxRaiseUnmutes(t *testing.T) {
	t.Parallel()

	spk := capped(t, testVolumeMax)
	spk.ApplyKey(keyMute)

	err := spk.SetVolume(bg(), 90)
	if err != nil {
		t.Fatal(err)
	}

	if snap := spk.StatusSnapshot(); snap.Muted || snap.Output() != testVolumeMax {
		t.Fatalf("muted %v, heard %d; want unmuted at %d", snap.Muted, snap.Output(), testVolumeMax)
	}
}

// A notification or announcement with a level of its own plays no louder either.
func TestVolumeMaxHoldsNotifications(t *testing.T) {
	t.Parallel()

	spk := capped(t, 20)

	var got *Notification

	spk.OnNotify(func(n *Notification) { got = n })

	err := spk.PlayNotification(bg(), speaker.Notification{URL: "http://example.invalid/a.mp3", Volume: 90})
	if err != nil {
		t.Fatal(err)
	}

	if got == nil || got.Volume != testVolumeMax {
		t.Fatalf("notification %+v, want volume %d", got, testVolumeMax)
	}
}

// The wake floor (stock's thresholdLow) does not lift a level past a lower maximum.
func TestVolumeMaxHoldsTheWakeFloor(t *testing.T) {
	t.Parallel()

	spk := New()
	spk.SetWakeVolumeMin(10)
	selectX(t, spk)

	err := spk.SetVolume(bg(), 3)
	if err != nil {
		t.Fatal(err)
	}

	err = spk.SetVolumeMax(bg(), 5)
	if err != nil {
		t.Fatal(err)
	}

	spk.ApplyKey("POWER")
	spk.Wake(bg())

	if got, _ := spk.Volume(bg()); got != 5 {
		t.Fatalf("woke at %d, want the maximum 5", got)
	}
}
