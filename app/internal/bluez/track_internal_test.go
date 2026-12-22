// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"log/slog"
	"maps"
	"testing"

	"github.com/godbus/dbus/v5"
)

type object struct {
	path   dbus.ObjectPath
	ifaces map[string]map[string]dbus.Variant
}

func objects(objs ...object) managedObjects {
	out := managedObjects{}
	for _, o := range objs {
		if out[o.path] == nil {
			out[o.path] = map[string]map[string]dbus.Variant{}
		}

		maps.Copy(out[o.path], o.ifaces)
	}

	return out
}

func player(path, status, title string) object {
	track := map[string]dbus.Variant{
		"Title":    dbus.MakeVariant(title),
		"Artist":   dbus.MakeVariant("Artist of " + title),
		"Album":    dbus.MakeVariant("Album of " + title),
		"Duration": dbus.MakeVariant(uint32(1000)),
	}

	return object{adapterPath + dbus.ObjectPath(path), map[string]map[string]dbus.Variant{playerIface: {
		"Status": dbus.MakeVariant(status),
		"Track":  dbus.MakeVariant(track),
	}}}
}

func TestPlayingTrackPrefersThePlayerThatPlays(t *testing.T) {
	t.Parallel()

	want := Track{Title: "B", Artist: "Artist of B", Album: "Album of B", Player: true}

	got := playingTrack(objects(player("/dev_1/player0", "paused", "A"), player("/dev_2/player0", "playing", "B")))
	if got != want {
		t.Errorf("got %+v", got)
	}
}

func TestPlayingTrackFallsBackToAnIdlePlayer(t *testing.T) {
	t.Parallel()

	if got := playingTrack(objects(player("/dev_1/player0", "paused", "A"))); got.Title != "A" {
		t.Errorf("got %+v", got)
	}
}

func TestPlayingTrackIsEmptyWithoutAPlayer(t *testing.T) {
	t.Parallel()

	device := object{adapterPath + "/dev_1", map[string]map[string]dbus.Variant{deviceIface: {}}}

	other := object{"/somewhere/else", map[string]map[string]dbus.Variant{playerIface: {}}}
	if got := playingTrack(objects(device, other)); !got.empty() || got.Player {
		t.Errorf("got %+v", got)
	}
}

// A phone's player offers the transport keys before it names a track: a paused app, or one
// that sends no metadata.
func TestPlayingTrackHasAPlayerWithoutATitle(t *testing.T) {
	t.Parallel()

	got := playingTrack(objects(object{adapterPath + "/dev_1/player0", map[string]map[string]dbus.Variant{
		playerIface: {"Status": dbus.MakeVariant("paused")},
	}}))
	if !got.empty() || !got.Player {
		t.Errorf("got %+v", got)
	}
}

func phone(path, alias string, connected bool) object {
	return object{adapterPath + dbus.ObjectPath(path), map[string]map[string]dbus.Variant{deviceIface: {
		"Alias":     dbus.MakeVariant(alias),
		"Connected": dbus.MakeVariant(connected),
	}}}
}

func TestConnectedPhone(t *testing.T) {
	t.Parallel()

	for _, check := range []struct {
		name string
		objs []object
		want string
	}{
		{"nothing connected", []object{phone("/dev_1", "Paired only", false)}, ""},
		{"one connected", []object{phone("/dev_1", "Paired only", false), phone("/dev_2", "Anna", true)}, "Anna"},
		{"the one that plays", []object{
			phone("/dev_1", "Idle", true), phone("/dev_2", "Anna", true),
			player("/dev_1/player0", "paused", "A"), player("/dev_2/player0", "playing", "B"),
		}, "Anna"},
		{"two connected, none playing: the first by path", []object{
			phone("/dev_2", "Bert", true), phone("/dev_1", "Anna", true),
		}, "Anna"},
	} {
		for range 20 { // map order must not decide
			if got := connectedPhone(objects(check.objs...)); got != check.want {
				t.Fatalf("%s: got %q, want %q", check.name, got, check.want)
			}
		}
	}
}

// Hooks are in place before Run starts, so they hear setup's own track read: a phone that
// already plays when soundtapd starts shows at once, not from the next tick on.
func TestHooksHearSetup(t *testing.T) {
	t.Parallel()

	read := make(chan struct{}, 1)
	hooks := noHooks()
	hooks.WantTrack = func() bool { return true }
	hooks.SetTrack = func(string, Track) {
		select {
		case read <- struct{}{}:
		default:
		}
	}
	startWith(t, newFake(t), hooks) // returns once registered, which is after setup

	select {
	case <-read:
	default:
		t.Fatal("setup's track read did not reach Hooks.SetTrack")
	}
}

// Any hook may be nil: SetTrack without WantTrack does not read the track, and does not
// panic. Before the Hooks struct, one setter set both, so this pair could not happen.
func TestFollowTrackWithoutWantTrack(t *testing.T) {
	t.Parallel()

	hooks := noHooks()
	hooks.SetTrack = func(string, Track) { t.Error("SetTrack called without WantTrack") }
	agent := New(slog.New(slog.DiscardHandler), func() string { return "x" }, hooks)

	agent.followTrack(t.Context(), nil) // nil conn: a read would fail, the guard returns first
}
