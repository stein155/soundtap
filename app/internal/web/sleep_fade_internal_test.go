// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
)

// fadeUnit is a sleep timer minute in these tests: the fade starts after half of it and
// lasts the other half.
const fadeUnit = 600 * time.Millisecond

func setVolume(t *testing.T, spk *countingBackend, v int) {
	t.Helper()

	err := spk.SetVolume(context.Background(), v)
	if err != nil {
		t.Fatal(err)
	}
}

// The last half minute turns the volume down while the music still plays; after standby
// the speaker has its old level again, for the next time it is switched on.
func TestSleepTimerFadesOutThenGivesTheVolumeBack(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit = fadeUnit
	handler := srv.Handler()

	playStation(t, spk)
	setVolume(t, spk, 30)
	radioDo(t, handler, http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "fading while playing", func() bool {
		v := volumeOf(context.Background(), spk)

		return v > 0 && v < 30 && !spk.IsStandby()
	})
	eventually(t, "standby", spk.IsStandby)
	eventually(t, "volume given back", func() bool { return volumeOf(context.Background(), spk) == 30 })
}

// Cancelling during the fade gives the volume back at once and keeps the music on.
func TestSleepTimerCancelledWhileFadingGivesTheVolumeBack(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit = 4 * time.Second
	handler := srv.Handler()

	playStation(t, spk)
	setVolume(t, spk, 30)
	radioDo(t, handler, http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "fading", func() bool { return volumeOf(context.Background(), spk) < 30 })
	radioDo(t, handler, http.MethodPost, "/api/sleep", `{"minutes":0}`)
	eventually(t, "volume given back", func() bool { return volumeOf(context.Background(), spk) == 30 })

	if spk.IsStandby() {
		t.Fatal("a cancelled timer turned the speaker off")
	}
}

// Somebody who sets the volume during the fade takes over: the fade stops, the timer still
// turns the speaker off at its end, and their level is the one kept.
func TestSleepTimerFadeYieldsToAVolumeSetMeanwhile(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit = 2 * time.Second
	handler := srv.Handler()

	playStation(t, spk)
	setVolume(t, spk, 30)
	radioDo(t, handler, http.MethodPost, "/api/sleep", `{"minutes":1}`)

	eventually(t, "fading", func() bool { return volumeOf(context.Background(), spk) < 30 })
	setVolume(t, spk, 70)
	eventually(t, "standby", spk.IsStandby)

	if v := volumeOf(context.Background(), spk); v != 70 {
		t.Fatalf("volume = %d after the timer, want the 70 set during the fade", v)
	}
}

// A muted speaker has nothing to fade: its level, the one an unmute returns to, stays.
func TestSleepTimerLeavesAMutedSpeakerAlone(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	srv.sleepUnit = fadeUnit
	handler := srv.Handler()

	playStation(t, spk)
	setVolume(t, spk, 30)

	err := spk.Key(context.Background(), "MUTE")
	if err != nil {
		t.Fatal(err)
	}

	radioDo(t, handler, http.MethodPost, "/api/sleep", `{"minutes":1}`)
	eventually(t, "standby", spk.IsStandby)

	if v := volumeOf(context.Background(), spk); v != 30 || !spk.Muted() {
		t.Fatalf("volume %d, muted %v; want 30 and still muted", v, spk.Muted())
	}
}

// A leader fades its followers too, each from its own level, and gives each its level back
// once the group is off, whether the group is kept or dissolved on standby.
func TestSleepTimerFadesTheWholeGroup(t *testing.T) {
	t.Parallel()

	for _, dissolve := range []bool{false, true} {
		fixture := groupServer(t, settings.Multiroom{DissolveGroups: dissolve, SyncVolume: false})
		srv, spk := fixture.srv, fixture.spk
		srv.sleepUnit = fadeUnit

		playStation(t, spk)
		radioDo(t, srv.Handler(), http.MethodPost, "/api/sleep", `{"minutes":1}`)

		eventually(t, "follower fading", func() bool {
			v, _, _ := fixture.followerA.snapshot()

			return v < 50
		})
		eventually(t, "standby", spk.IsStandby)
		eventually(t, "followers given their levels back", func() bool {
			a, _, _ := fixture.followerA.snapshot()
			b, _, _ := fixture.followerB.snapshot()

			return a == 50 && b == 95
		})
		srv.group.WaitPeers()

		if v := volumeOf(context.Background(), spk); v != 30 {
			t.Fatalf("dissolve %v: leader volume %d, want 30", dissolve, v)
		}
	}
}
