// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package bluez

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/sysbus"
)

const (
	playerIface   = "org.bluez.MediaPlayer1"
	deviceIface   = "org.bluez.Device1"
	statusPlaying = "playing"
	statusStopped = "stopped"
)

// Track is what a connected phone says is playing, over AVRCP. Zero when nothing says so.
// Player: a phone offers an AVRCP player, which play, pause, next and previous need.
type Track struct {
	Title, Artist, Album string
	Player               bool
}

// empty reports whether nothing is known about the track.
func (t Track) empty() bool { return t.Title == "" && t.Artist == "" && t.Album == "" }

// clearDevicePlayerStates lets a returning phone report its first AVRCP status again.
func (a *Agent) clearDevicePlayerStates(device dbus.ObjectPath) {
	a.mu.Lock()
	defer a.mu.Unlock()

	for path := range a.playerStates {
		if strings.HasPrefix(string(path), string(device)+"/") {
			delete(a.playerStates, path)
		}
	}
}

func (a *Agent) playerStatusChanged(sig *dbus.Signal) {
	if !strings.HasPrefix(string(sig.Path), string(adapterPath)+"/") || len(sig.Body) < propertiesChangedArgs {
		return
	}

	changed, ok := sig.Body[1].(map[string]dbus.Variant)

	status, isStatus := changed["Status"].Value().(string)
	if !ok || !isStatus {
		return
	}

	device := deviceOf(sig.Path)
	if device != "" {
		a.notePhone(device)
	}

	previous, seen := a.swapPlayerStatus(sig.Path, device, status)

	if seen && previous == status {
		return
	}

	a.noteStart(sig.Path, previous, status)

	if a.hooks.PlayerStatus != nil && a.hooks.WantTrack != nil && a.hooks.WantTrack() {
		switch status {
		case statusPlaying, "paused", statusStopped:
			a.hooks.PlayerStatus(status)
		default:
		}
	}
}

// swapPlayerStatus records player's status and returns the one before it, and whether the
// player itself said it: else it is what the device's other players said, "" for none.
func (a *Agent) swapPlayerStatus(player, device dbus.ObjectPath, status string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.playerStates == nil {
		a.playerStates = make(map[dbus.ObjectPath]string)
	}

	previous, seen := a.playerStates[player]
	if !seen {
		previous = a.deviceStatusLocked(device)
	}

	// A phone whose link just came up was stopped before it: its first status playing is a
	// start, so a phone that comes back already playing takes the speaker as one started.
	if previous == "" && a.linkedUp[device] {
		previous = statusStopped
	}

	delete(a.linkedUp, device)
	a.playerStates[player] = status

	return previous, seen
}

// deviceStatusLocked is what the device's other players last said, playing first, then paused
// or stopped: a phone that opens another app gets a new player, and starting that app is a
// start of the phone. "" when none of them was heard.
func (a *Agent) deviceStatusLocked(device dbus.ObjectPath) string {
	status := ""

	for path, state := range a.playerStates {
		if device == "" || deviceOf(path) != device {
			continue
		}

		if state == statusPlaying {
			return state
		}

		if halted(state) {
			status = state
		}
	}

	return status
}

// halted is a player status that a play starts from.
func halted(status string) bool { return status == "paused" || status == statusStopped }

// noteStart tells Hooks.PhoneStarted when player's status turns from paused or stopped to
// playing. previous is "" for a player's first status, which is no start, unless its phone's
// link just came up.
func (a *Agent) noteStart(player dbus.ObjectPath, previous, status string) {
	if status == statusPlaying && halted(previous) && a.hooks.PhoneStarted != nil &&
		!a.isOutput(deviceOf(player)) {
		a.hooks.PhoneStarted()
	}
}

func (a *Agent) followTrack(ctx context.Context, conn *sysbus.Conn) {
	if a.hooks.SetTrack == nil || a.hooks.WantTrack == nil || !a.hooks.WantTrack() {
		return
	}

	objs, err := getManagedObjects(ctx, conn)
	if err != nil {
		return // keeps what it has: the next tick tries again
	}

	a.hooks.SetTrack(connectedPhone(objs), playingTrack(objs))
}

// eachOnAdapter calls f, in path order, with the path and properties of every object of
// our adapter in a GetManagedObjects answer that has the interface.
func eachOnAdapter(objs managedObjects, iface string, visit func(path dbus.ObjectPath, props map[string]dbus.Variant)) {
	for _, path := range slices.Sorted(maps.Keys(objs)) {
		if !strings.HasPrefix(string(path), string(adapterPath)+"/") {
			continue
		}

		if props, ok := objs[path][iface]; ok {
			visit(path, props)
		}
	}
}

// connectedPhone names the connected phone, the one that plays when two are connected.
func connectedPhone(objs managedObjects) string {
	var playing dbus.ObjectPath

	eachOnAdapter(objs, playerIface, func(path dbus.ObjectPath, props map[string]dbus.Variant) {
		if props["Status"].Value() == statusPlaying {
			playing = path
		}
	})

	name := ""

	eachOnAdapter(objs, deviceIface, func(path dbus.ObjectPath, props map[string]dbus.Variant) {
		on, _ := props["Connected"].Value().(bool)
		if on && (name == "" || strings.HasPrefix(string(playing), string(path)+"/")) {
			name, _ = props["Alias"].Value().(string)
		}
	})

	return name
}

// playingTrack picks the track of the player that is playing, or else the first with one:
// two phones can be connected, one of them idle. Player is set when there is any player.
func playingTrack(objs managedObjects) Track {
	var first, playing Track

	eachOnAdapter(objs, playerIface, func(_ dbus.ObjectPath, props map[string]dbus.Variant) {
		track := trackOf(props)
		if props["Status"].Value() == statusPlaying && !track.empty() && playing.empty() {
			playing = track
		}

		if first.empty() {
			first = track
		}
	})

	if !playing.empty() {
		return playing
	}

	return first
}

// trackOf is a player's track; a player without one still offers the transport keys.
func trackOf(player map[string]dbus.Variant) Track {
	fields, _ := player["Track"].Value().(map[string]dbus.Variant)
	title, _ := fields["Title"].Value().(string)
	artist, _ := fields["Artist"].Value().(string)
	album, _ := fields["Album"].Value().(string)

	return Track{Title: title, Artist: artist, Album: album, Player: true}
}
