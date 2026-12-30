// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package lpm

import (
	"encoding/hex"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stein155/soundtap/app/internal/speakerstate"
)

// The key queue's frames from the SoundTouch 300 while its owner pressed the remote, as the
// link logged them (2026-12-30): preset 1 and 2 tapped, preset 3 held about three seconds,
// presets 4, 5 and 6 tapped quickly, then next, play, pause and power. Each line is the
// seconds since the round's first frame and the frame's first 24 bytes; the rest is zero. A
// 0x05 has the key at 0x10, its state at 0x14 and the producer, 2 for the remote, at 0x08; a
// 0x85 has what it asks for at byte 2 and which one at 4; a 0x50 is the input the processor
// picked, 0 for standby.
const (
	// With the bar in standby: one 0x05 per key, state 1, and no 0x85 at all. Power gives a
	// 0x50 for the TV.
	remoteInStandby = `
0.000 2605000001175a3d00000002000000000000004100000001
2.126 260500000117629a00000002000000000000004200000001
7.665 260500000117785500000002000000000000004300000001
12.369 2605000001178ade00000002000000000000004400000001
12.814 2605000001178c9900000002000000000000004500000001
13.285 2605000001178e6f00000002000000000000004600000001
26.488 260500000117c25c00000002000000000000005a00000001
29.163 260500000117ccee00000002000000000000005500000001
31.114 260500000117d49a00000002000000000000005600000001
39.066 260500000117f3e200000002000000000000004c00000001
39.090 265000000000000800000000000000000000000000000000`
	// Awake: the same 0x05 at the release, with the processor's request next to it. A tap's
	// play comes just after the key, the hold's store 0.6 s before it.
	remoteAwake = `
0.000 26050000011a9a9d00000002000000000000004100000001
0.078 268500000000000100000000000000000000000000000000
2.963 26050000011aa61400000002000000000000004200000001
2.964 268500000000000200000000000000000000000000000000
6.555 268501000000000300000000000000000000000000000000
7.150 26050000011ab6db00000002000000000000004300000001
9.950 26050000011ac1ef00000002000000000000004400000001
9.956 268500000000000400000000000000000000000000000000
10.837 26050000011ac53f00000002000000000000004500000001
10.839 268500000000000500000000000000000000000000000000
11.604 26050000011ac7e500000002000000000000004600000001
11.605 268500000000000600000000000000000000000000000000
20.994 268503000000000400000000000000000000000000000000
20.997 26050000011ada6d00000002000000000000005a00000001
21.012 268503000000000100000000000000000000000000000000
21.037 26050000011ae84000000002000000000000005500000001
21.070 268503000000000200000000000000000000000000000000
21.072 26050000011aecb500000002000000000000005600000001
25.285 26050000011afe4f00000002000000000000004c00000001
25.303 265000000000000000000000000000000000000000000000`
)

// waitKeys is a Keys whose request waits while waiting is set, and records what confirmed it.
type waitKeys struct {
	waiting   bool
	confirmed []string
}

func (k *waitKeys) Waiting() bool { return k.waiting }

func (k *waitKeys) Confirm(key string) bool {
	if !k.waiting {
		return false
	}

	k.waiting = false
	k.confirmed = append(k.confirmed, key)

	return true
}

// remoteRig is a speaker with a station on each preset, playing another, and a Remote on it.
type remoteRig struct {
	t      *testing.T
	spk    *speakerstate.Speaker
	keys   *waitKeys
	remote *Remote
}

func newRemoteRig(t *testing.T) *remoteRig {
	t.Helper()

	spk := speakerstate.New()
	keys := &waitKeys{waiting: false, confirmed: nil}

	for n := 1; n <= lpmPresets; n++ {
		_ = spk.Select(t.Context(), "TUNEIN", "", station(n), "Radio "+strconv.Itoa(n), "", "")

		stored, err := spk.StoreCurrentAsPreset("PRESET_" + strconv.Itoa(n))
		if !stored || err != nil {
			t.Fatalf("preset %d: stored=%v err=%v", n, stored, err)
		}
	}

	_ = spk.Select(t.Context(), "TUNEIN", "", station(0), "Radio 0", "", "")

	return &remoteRig{t: t, spk: spk, keys: keys, remote: NewRemote(spk, keys, slog.New(slog.DiscardHandler))}
}

func station(n int) string { return "/station/s" + strconv.Itoa(6700+n) }

// replay hands the frames of lines to the Remote, as far apart as they came.
func (r *remoteRig) replay(lines string) {
	r.t.Helper()

	last := -1.0

	for line := range strings.Lines(strings.TrimSpace(lines)) {
		at, head, ok := strings.Cut(strings.TrimSpace(line), " ")
		secs, err := strconv.ParseFloat(at, 64)
		raw, hexErr := hex.DecodeString(head)

		if !ok || err != nil || hexErr != nil {
			r.t.Fatalf("capture line %q", line)
		}

		if last >= 0 {
			time.Sleep(time.Duration((secs - last) * float64(time.Second)))
		}

		last = secs
		frame := make([]byte, lpmFrameLen)
		copy(frame, raw)
		r.remote.Frame(frame)
	}
}

// line is the line of lines that has head, for a replay of that frame alone.
func line(t *testing.T, lines, head string) string {
	t.Helper()

	for l := range strings.Lines(lines) {
		if strings.Contains(l, head) {
			return l
		}
	}

	t.Fatalf("no frame %s", head)

	return ""
}

// span is the lines of lines from the one at first up to the one at stop, or to the end for "".
func span(t *testing.T, lines, first, stop string) string {
	t.Helper()

	start, end := strings.Index(lines, first), len(lines)
	if stop != "" {
		end = strings.Index(lines, stop)
	}

	if start < 0 || end < start {
		t.Fatalf("no lines from %s to %s", first, stop)
	}

	return lines[start:end]
}

func (r *remoteRig) playing() string {
	r.t.Helper()

	now, err := r.spk.NowPlaying(r.t.Context())
	if err != nil || now == nil {
		r.t.Fatalf("now playing: %v", err)
	}

	return now.Location
}

func (r *remoteRig) preset(n int) string {
	r.t.Helper()

	presets, _ := r.spk.Presets(r.t.Context())
	for _, p := range presets {
		if p.Slot == n {
			return p.Location
		}
	}

	return ""
}

func (r *remoteRig) standby() {
	r.t.Helper()

	err := r.spk.EnterStandby(r.t.Context())
	if err != nil || !r.spk.StatusSnapshot().Standby {
		r.t.Fatalf("standby: %v", err)
	}
}

// Awake, the processor's requests decide: the taps play their presets, the hold stores
// preset 3 once and plays nothing, and the transport keys act once each. The keys
// themselves do nothing, power included.
func TestRemoteAwakeFollowsTheRequests(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		lines := remoteAwake

		rig.replay(line(t, lines, "26050000011a9a9d") + line(t, lines, "2685000000000001"))

		if got := rig.playing(); got != station(1) {
			t.Fatalf("after preset 1 tapped: playing %s", got)
		}

		rig.replay(line(t, lines, "26050000011aa614") + line(t, lines, "2685000000000002"))

		before := rig.spk.StatusSnapshot().Selection

		rig.replay(line(t, lines, "2685010000000003") + line(t, lines, "26050000011ab6db"))

		if got := rig.preset(3); got != station(2) {
			t.Fatalf("after preset 3 held: preset 3 is %s, want what played, %s", got, station(2))
		}

		if after := rig.spk.StatusSnapshot().Selection; after != before {
			t.Fatal("the hold of preset 3 changed what plays")
		}

		rig.replay(span(t, lines, "\n9.950 ", "\n20.994 "))

		if got := rig.playing(); got != station(6) {
			t.Fatalf("after presets 4, 5 and 6: playing %s", got)
		}

		rig.replay(span(t, lines, "\n20.994 ", ""))

		if status := rig.spk.StatusSnapshot(); status.Standby || rig.playing() != station(6) {
			t.Fatalf("after the transport keys and power: %+v, playing %s; power is the 0x50's", status, rig.playing())
		}

		for slot := 1; slot <= lpmPresets; slot++ {
			want := station(slot)
			if slot == 3 {
				want = station(2)
			}

			if got := rig.preset(slot); got != want {
				t.Errorf("preset %d is %s, want %s", slot, got, want)
			}
		}
	})
}

// In standby the processor sends only the key: the first preset wakes the speaker and plays,
// once, and nothing is stored. The keys after it find the speaker awake and wait for the
// processor's requests, which the bar sends once SoundTap has woken it.
func TestRemoteInStandbyPlaysThePresetOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		rig.standby()
		rig.replay(remoteInStandby)

		if status := rig.spk.StatusSnapshot(); status.Standby || rig.playing() != station(1) {
			t.Fatalf("after the standby round: standby %v, playing %s, want preset 1", status.Standby, rig.playing())
		}

		for n := 1; n <= lpmPresets; n++ {
			if got := rig.preset(n); got != station(n) {
				t.Errorf("preset %d is %s, something stored", n, got)
			}
		}
	})
}

// Every key of the standby round on its own: a preset wakes into its preset, and the other
// keys do nothing, as on any other model in standby (the 0x50 is power).
func TestRemoteEachKeyInStandby(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		head    string
		wake    bool
		playing string
	}{
		{"2605000001175a3d", true, station(1)},
		{"260500000117785500000002000000000000004300000001", true, station(3)},
		{"2605000001178e6f", true, station(6)},
		{"260500000117c25c", false, ""},
		{"260500000117ccee", false, ""},
		{"260500000117d49a", false, ""},
		{"260500000117f3e2", false, ""},
	} {
		synctest.Test(t, func(t *testing.T) {
			rig := newRemoteRig(t)
			rig.standby()
			rig.replay(line(t, remoteInStandby, test.head))

			status := rig.spk.StatusSnapshot()
			if !status.Standby != test.wake || test.wake && rig.playing() != test.playing {
				t.Fatalf("%s: standby %v, playing %s", test.head, status.Standby, rig.playing())
			}
		})
	}
}

// A request that comes around the wake does not act a second time: a store never, and a play
// of the same preset not within lpmKeyPair. Another preset tapped then plays, as the processor
// is awake by then.
func TestRemoteRequestAroundTheWakeDoesNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		rig.standby()
		rig.replay(line(t, remoteInStandby, "2605000001175a3d"))

		_ = rig.spk.Select(t.Context(), "TUNEIN", "", station(0), "Radio 0", "", "")

		rig.replay("0 268500000000000100\n0.300 268501000000000100")

		if got := rig.playing(); got != station(0) {
			t.Fatalf("preset 1's request after the wake played it again: %s", got)
		}

		if got := rig.preset(1); got != station(1) {
			t.Fatalf("a store after the wake stored preset 1: %s", got)
		}

		rig.replay("0 268500000000000200")

		if got := rig.playing(); got != station(2) {
			t.Fatalf("preset 2 tapped after the wake: playing %s", got)
		}
	})
}

// While a request waits, awake: a tap plays nothing and confirms nothing, and the hold, the
// processor's store, confirms and stores nothing.
func TestRemoteAwakeOnlyTheHoldConfirms(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		rig.keys.waiting = true

		rig.replay(line(t, remoteAwake, "26050000011aa614") + line(t, remoteAwake, "2685000000000002"))

		if rig.playing() != station(0) || len(rig.keys.confirmed) != 0 {
			t.Fatalf("a tap while a request waits: playing %s, confirmed %q", rig.playing(), rig.keys.confirmed)
		}

		rig.replay(line(t, remoteAwake, "2685010000000003") + line(t, remoteAwake, "26050000011ab6db"))

		if len(rig.keys.confirmed) != 1 || rig.keys.confirmed[0] != "PRESET_3" {
			t.Fatalf("the hold confirmed %q, want PRESET_3", rig.keys.confirmed)
		}

		if rig.preset(3) != station(3) || rig.playing() != station(0) {
			t.Fatalf("the confirming hold stored or played: preset 3 %s, playing %s", rig.preset(3), rig.playing())
		}
	})
}

// While a request waits, in standby: no key confirms, as the processor tells no tap from a
// hold there, and none wakes the speaker or plays.
func TestRemoteInStandbyConfirmsNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		rig.standby()
		rig.keys.waiting = true

		rig.replay(remoteInStandby)

		if len(rig.keys.confirmed) != 0 || !rig.keys.waiting {
			t.Fatalf("a key in standby confirmed %q", rig.keys.confirmed)
		}

		if !rig.spk.StatusSnapshot().Standby {
			t.Fatal("a key in standby woke the speaker while a request waits")
		}
	})
}

// A key in standby whose request the processor sent already, as the hold's store comes
// before its key, does not play its preset on top.
func TestRemoteKeyAfterItsRequestInStandbyDoesNothing(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		rig.standby()
		rig.replay(line(t, remoteAwake, "2685010000000003") + line(t, remoteAwake, "26050000011ab6db"))

		if !rig.spk.StatusSnapshot().Standby {
			t.Fatalf("preset 3's key after its store woke the speaker into %s", rig.playing())
		}
	})
}

// The windows: right after a wake a store of any preset stores nothing, and after lpmKeyPair
// a store stores again. A store keeps its key from waking for lpmKeyPair only, and a play
// keeps nothing: a preset tapped awake and again right after power off wakes the speaker.
func TestRemoteWindowsEnd(t *testing.T) {
	t.Parallel()

	const (
		storePreset2 = "0 268501000000000200"
		storePreset3 = "0 268501000000000300"
		playPreset3  = "0 268500000000000300"
		keyPreset3   = "0 260500000000000000000002000000000000004300000001"
	)

	synctest.Test(t, func(t *testing.T) {
		rig := newRemoteRig(t)
		rig.standby()
		rig.replay(line(t, remoteInStandby, "2605000001175a3d"))
		rig.replay(storePreset2)

		if got := rig.preset(2); got != station(2) {
			t.Fatalf("a store of preset 2 right after the wake stored %s", got)
		}

		time.Sleep(lpmKeyPair)
		rig.replay(storePreset2)

		if got := rig.preset(2); got != station(1) {
			t.Fatalf("a store after lpmKeyPair left preset 2 at %s, want %s", got, station(1))
		}

		rig.standby()
		rig.replay(storePreset3)
		time.Sleep(lpmKeyPair)
		rig.replay(keyPreset3)

		if rig.spk.StatusSnapshot().Standby {
			t.Fatal("preset 3's key lpmKeyPair after its store did not wake the speaker")
		}

		time.Sleep(lpmKeyPair)
		rig.replay(playPreset3)
		rig.standby()
		rig.replay(keyPreset3)

		if rig.spk.StatusSnapshot().Standby {
			t.Fatal("preset 3's key right after its play did not wake the speaker")
		}
	})
}
