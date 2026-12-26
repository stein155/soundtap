// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package multiroom is the speaker's side of a multiroom group: who is in it, whom this
// speaker follows, and the calls between leader and followers. See ADR 0122.
package multiroom

import (
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/snapcast"
)

// snapcastHostPrefix is where the two namespaces meet. init.d/soundtap builds the
// snapclient --hostID as this prefix followed by the speaker identity, so a snapcast
// client id and a SoundTap device id are the same string with and without it. Keeping that
// in one named place is the difference between a mapping and a convention nobody wrote
// down; see internal/identity/identity.go.
const snapcastHostPrefix = "soundtap-"

// DeviceIDFor returns the SoundTap device id behind a snapcast client id, or "" when the
// client is not one of ours -- somebody else's snapclient on the same server is a member
// of the group like any other, and has no device id to report.
func DeviceIDFor(clientID string) string {
	rest, ok := strings.CutPrefix(clientID, snapcastHostPrefix)
	if !ok || rest == "" {
		return ""
	}

	return rest
}

// ClientIDFor resolves what a caller named -- a snapcast client id or a SoundTap device
// id -- to the snapcast client id, and reports whether the server knows it. Accepting
// both is what lets a controller work from /api/devices without learning the prefix.
func ClientIDFor(status snapcast.Status, name string) (string, bool) {
	if _, ok := FindClient(status, name); ok {
		return name, true
	}

	prefixed := snapcastHostPrefix + name
	if _, ok := FindClient(status, prefixed); ok {
		return prefixed, true
	}

	return name, false
}

// FindClient returns the id of the group that client id is in.
func FindClient(status snapcast.Status, id string) (string, bool) {
	for _, group := range status.Groups {
		for _, client := range group.Clients {
			if client.ID == id {
				return group.ID, true
			}
		}
	}

	return "", false
}

// FindClientVolume returns client id's volume.
func FindClientVolume(status snapcast.Status, id string) (snapcast.Volume, bool) {
	for _, group := range status.Groups {
		for _, client := range group.Clients {
			if client.ID == id {
				return client.Config.Volume, true
			}
		}
	}

	return snapcast.Volume{}, false
}

// HasListener reports whether any other connected client listens to this speaker's
// server, which is when the tap has to feed Snapcast and the DAC has to wait for it. Any
// group counts: the server has one stream, and a speaker that follows lands in a group of
// its own, so asking only about this speaker's group missed every follower and left the
// leader's DAC undelayed -- the lag between the WLA and the ST10 (2026-09-29). A muted
// client that is not a SoundTap speaker and is outside this speaker's group does not count:
// a phone left connected but never turned on in the Group page must not keep a speaker
// leading by itself. One the owner added and then muted is still in the group, and counts.
// Nor does another device that has been silent for staleAfter (silent).
func HasListener(status snapcast.Status, localID string, speakers Speakers) bool {
	localGroup, _ := FindClient(status, localID)
	nowSec := time.Now().Unix()

	for _, group := range status.Groups {
		for i := range group.Clients {
			client := &group.Clients[i]
			mutedOutside := client.Config.Volume.Muted && (localGroup == "" || group.ID != localGroup)
			outsider := !Speaker(client, localID, speakers) && (mutedOutside || silent(client, nowSec))

			if client.Connected && client.ID != localID && !outsider {
				return true
			}
		}
	}

	return false
}

// KeepsFindable reports whether this speaker's group holds a device the owner added that
// is not a SoundTap speaker (Foreign) and was seen within forgetAfter: connected, even when
// silent, or gone at most that long. Such a speaker stays findable and reachable (Env.Serve)
// though it leads nobody, so a TV or phone that dozed, or the Snapcast app closed, finds it
// again and plays along when it comes back; before, it lost the speaker for good once it
// was its only listener. It does not count as a listener (HasListener).
func KeepsFindable(status snapcast.Status, localID string) bool {
	localGroup, _ := FindClient(status, localID)
	nowSec := time.Now().Unix()

	for _, group := range status.Groups {
		if localGroup == "" || group.ID != localGroup {
			continue
		}

		for i := range group.Clients {
			client := &group.Clients[i]
			if client.ID == localID || !Foreign(client.ID) {
				continue
			}

			seenSec := client.LastSeen.Sec
			if client.Connected || seenSec > 0 && time.Duration(nowSec-seenSec)*time.Second <= forgetAfter {
				return true
			}
		}
	}

	return false
}

// Foreign reports whether snapcast client id is not named as a SoundTap speaker: a Snapcast app
// on a phone or TV, or snapclient on a computer, that connected to this speaker's server. The
// name alone proves nothing (any snapclient can start with --hostID soundtap-x); what decides
// whether a connected client is muted or keeps the speaker leading is Speaker.
func Foreign(clientID string) bool { return DeviceIDFor(clientID) == "" }

// Speakers gives the address discovery last saw SoundTap speaker deviceID at, "" when it
// knows none (web's deviceIP).
type Speakers func(deviceID string) string

// Speaker reports whether client is a SoundTap speaker: this speaker's own client (localID),
// or a client named soundtap-<id> that connected from the address discovery knows speaker
// <id> at. A LAN host that only names itself that way is not one, and is muted like any
// other device until it is added.
func Speaker(client *snapcast.ClientInfo, localID string, speakers Speakers) bool {
	if client.ID == localID {
		return true
	}

	deviceID := DeviceIDFor(client.ID)
	if deviceID == "" || speakers == nil {
		return false
	}

	ip := speakers(deviceID)

	return ip != "" && ip == client.Host.IP
}

// staleAfter is how long a connected client may be silent before it counts as gone. Each
// snapclient sends its time sync once a second, and snapserver notes when (lastSeen); a
// device switched off at the wall stays connected until TCP gives up, about 15 minutes.
const staleAfter = 10 * time.Second

// silent reports whether client, connected, has said nothing for staleAfter at nowSec: the
// speaker's own sound then no longer waits for it (owner, 2026-12-26). A time ahead of now,
// after the clock stepped back, is not silence; nor is none at all.
func silent(client *snapcast.ClientInfo, nowSec int64) bool {
	seenSec := client.LastSeen.Sec

	return seenSec > 0 && time.Duration(nowSec-seenSec)*time.Second > staleAfter
}
