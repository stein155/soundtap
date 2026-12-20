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
)

// Track is what a connected phone says is playing, over AVRCP. Zero when nothing says so.
// Player: a phone offers an AVRCP player, which play, pause, next and previous need.
type Track struct {
	Title, Artist, Album string
	Player               bool
}

// empty reports whether nothing is known about the track.
func (t Track) empty() bool { return t.Title == "" && t.Artist == "" && t.Album == "" }

// OnTrack hands the connected phone's name and its track to set whenever they are read: on
// each change BlueZ signals and on the agent's tick, so a phone that was already playing shows
// too. want keeps the bus quiet while Bluetooth is not the source.
func (a *Agent) OnTrack(want func() bool, set func(phone string, t Track)) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.wantTrack, a.setTrack = want, set
}

// OnPlayerStatus registers a callback for an AVRCP Status change, not a snapshot.
func (a *Agent) OnPlayerStatus(fn func(status string)) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.playerStatus = fn
}

// OnPhoneChanged registers what runs when an AVRCP status comes from another phone than the
// last one, before OnPlayerStatus hears that status.
func (a *Agent) OnPhoneChanged(fn func()) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.phoneChanged = fn
}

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

	if dev := deviceOf(sig.Path); dev != "" {
		a.notePhone(dev)
	}

	a.mu.Lock()
	if a.playerStates == nil {
		a.playerStates = make(map[dbus.ObjectPath]string)
	}

	previous, seen := a.playerStates[sig.Path]
	a.playerStates[sig.Path] = status
	want, callback := a.wantTrack, a.playerStatus
	a.mu.Unlock()

	if seen && previous == status {
		return
	}

	if callback != nil && want != nil && want() {
		switch status {
		case "playing", "paused", "stopped":
			callback(status)
		default:
		}
	}
}

func (a *Agent) followTrack(ctx context.Context, conn *sysbus.Conn) {
	a.mu.Lock()
	want, set := a.wantTrack, a.setTrack
	a.mu.Unlock()

	if set == nil || !want() {
		return
	}

	objs, err := getManagedObjects(ctx, conn)
	if err != nil {
		return // keeps what it has: the next tick tries again
	}

	set(connectedPhone(objs), playingTrack(objs))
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
