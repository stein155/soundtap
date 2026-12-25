// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

// Backend is this speaker's snapserver.
type Backend interface {
	GetStatus(ctx context.Context) (snapcast.Status, error)
	SetVolume(ctx context.Context, id string, volume snapcast.Volume) error
	SetClients(ctx context.Context, groupID string, clients []string) error
	SetLatency(ctx context.Context, id string, ms int) error
	DeleteClient(ctx context.Context, id string) error
}

// The kinds of device in the /api/multiroom list. A SoundTap speaker plays along as a
// speaker; every other kind is listed on the Group page under other devices, with the same
// switch, volume and forget for each. An AirPlay speaker of another maker, a Cast device
// and a Bluetooth speaker are outputs of this speaker (package outputs, ADRs 0152 to 0154);
// later kinds of output add a kind here.
const (
	KindSoundTap  = "soundtap"
	KindSnapcast  = "snapcast"
	KindAirPlay   = "airplay"
	KindCast      = "cast"
	KindBluetooth = "bluetooth"
)

// kindOf is the kind of the snapcast client clientID by its host id: a speaker, or another
// Snapcast device (a phone or TV app, snapclient on a computer). Clients lists a connected
// client named as a speaker that is not one (Speaker) as another device.
func kindOf(clientID string) string {
	if Foreign(clientID) {
		return KindSnapcast
	}

	return KindSoundTap
}

// NameMax is the longest name a row shows, in characters.
const NameMax = 64

// CleanName is name as a row shows it: without control characters or the directional
// characters a speaker name may not hold either, and of a row's length. Every name a
// device on the network sends itself goes through it.
func CleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || settings.IsBidiControl(r) {
			return -1
		}

		return r
	}, name))

	if runes := []rune(name); len(runes) > NameMax {
		name = string(runes[:NameMax])
	}

	return strings.TrimSpace(name) // a cut can end in a space
}

// Client is one device in the /api/multiroom list.
type Client struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	IP      string `json:"ip"`
	Percent int    `json:"percent"`
	Muted   bool   `json:"muted"`
	GroupID string `json:"groupId"`
	// DeviceID is the same speaker as /api/devices calls it, or "" for a snapcast
	// client that is not a SoundTap speaker. Without it a controller holding a device
	// list has to know how the audio layer spells the same box to act on it.
	DeviceID string `json:"deviceId,omitempty"`
	Current  bool   `json:"current"`
	Member   bool   `json:"member"`
	// Diagnostics. A client that dropped out stays in the list as connected:false
	// rather than disappearing: a speaker that silently vanishes from the group looks
	// like a bug in the app, while "offline, last seen 2 minutes ago" is a fact the
	// user can act on. lastSeenAgo is seconds and only meaningful when offline. After
	// forgetAfter offline the row goes (dropForgotten).
	Connected   bool `json:"connected"`
	Latency     int  `json:"latency"`
	LastSeenAgo int  `json:"lastSeenAgo,omitempty"`
	// Leader and LeaderDeviceID are set on this speaker's own row (current) while it
	// follows another speaker: the address it follows and that speaker's device id. The
	// list is this speaker's own snapserver, the group it leads; a follower's group is
	// the list its leader answers. A follower that showed its leader's rows would read, to
	// every controller that takes a speaker's connected rows as its followers, as the
	// leader of its own leader.
	Leader         string `json:"leader,omitempty"`
	LeaderDeviceID string `json:"leaderDeviceId,omitempty"`
	// State and DelayMS are set on an output of another kind only (package outputs): what
	// its connection does, and how much later than the group its owner has it play.
	State   string `json:"state,omitempty"`
	DelayMS int    `json:"delayMs,omitempty"`
}

// MarkLeader sets Leader and LeaderDeviceID on the current row of rows; an empty host
// leaves rows as they are.
func MarkLeader(rows []Client, host, deviceID string) {
	if host == "" {
		return
	}

	for i := range rows {
		if rows[i].Current {
			rows[i].Leader, rows[i].LeaderDeviceID = host, deviceID
		}
	}
}

// Clients lists every client of status, with this speaker (localID) first when snapserver
// has not seen its client yet. names is what discovery calls each speaker, by device id;
// localName is this speaker's own name ("" when not set) and localVolume its volume; speakers
// is where discovery sees each speaker (Speaker).
func Clients(
	status snapcast.Status, localID string, names map[string]string, localName string, localVolume int,
	speakers Speakers,
) []Client {
	localGroup, _ := FindClient(status, localID)
	rows := make([]Client, 0)
	localSeen := false

	for _, group := range status.Groups {
		for i := range group.Clients {
			client := &group.Clients[i]
			localSeen = localSeen || client.ID == localID

			row := clientRow(client, group.ID, localID, localGroup, names, localName)
			if client.Connected && !Speaker(client, localID, speakers) {
				row.Kind = KindSnapcast
			}

			rows = append(rows, row)
		}
	}
	// One speaker, one row. Changing a speaker's snapclient host id -- which is what
	// deriving it from the identity rather than a MAC did -- leaves the old id behind in
	// snapcast's own client list, disconnected and never coming back. Keeping
	// disconnected clients is deliberate ("offline, last seen 2 minutes ago" is a fact
	// somebody can act on), but a ghost of a speaker that is sitting right there,
	// connected, under its new name is not: it is one box claiming to be two. Measured on
	// the board after the upgrade, where soundtap-<mac> and soundtap-<serial> both appeared.
	rows = dropGhosts(dropForgotten(rows))

	if !localSeen && localID != "" {
		name := "SoundTap"
		if localName != "" {
			name = localName
		}

		rows = append([]Client{{
			ID: localID, Kind: KindSoundTap, DeviceID: DeviceIDFor(localID),
			Name: name, Percent: localVolume,
			GroupID: localGroup, Current: true, Member: true, Connected: true,
		}}, rows...)
	}

	return rows
}

// clientRow is the row of one snapcast client in group groupID.
func clientRow(
	client *snapcast.ClientInfo, groupID, localID, localGroup string, names map[string]string, localName string,
) Client {
	// Discovery knows each speaker by the name its owner gave it; snapcast only knows
	// what snapclient sent at start, which on the ST20 is the hostname "(none)".
	name := names[DeviceIDFor(client.ID)]
	if name == "" {
		name = CleanName(client.Config.Name)
	}

	if client.ID == localID && localName != "" {
		name = localName
	}

	// The name, the host name and the id are whatever the device sent: any host on the
	// network can connect to the stream port while this speaker leads.
	if name == "" && client.Host.Name != "(none)" {
		name = CleanName(client.Host.Name)
	}

	if name == "" {
		name = CleanName(client.ID)
	}
	// This speaker's own row is the speaker answering, whether its anchor runs or is
	// parked in standby (anchor.go): offline it would read as gone, and after a week of
	// standby dropForgotten would drop the speaker from its own list.
	connected := client.Connected || client.ID == localID
	ago := 0

	if !connected && client.LastSeen.Sec > 0 {
		if d := int(time.Now().Unix() - client.LastSeen.Sec); d > 0 {
			ago = d
		}
	}

	return Client{
		ID: client.ID, Kind: kindOf(client.ID), DeviceID: DeviceIDFor(client.ID),
		Name: name, Host: client.Host.Name, IP: client.Host.IP,
		Percent: client.Config.Volume.Percent, Muted: client.Config.Volume.Muted && client.ID != localID,
		GroupID: groupID, Current: client.ID == localID,
		Member:    localGroup != "" && groupID == localGroup,
		Connected: connected, Latency: client.Config.Latency, LastSeenAgo: ago,
	}
}

// dropGhosts removes a disconnected client when the same speaker is also present and
// connected. Identity is the device id, so this only ever collapses two spellings of one
// box; a client with no device id is not ours and is left exactly as it is.
func dropGhosts(rows []Client) []Client {
	live := make(map[string]bool, len(rows))

	liveHost := make(map[string]bool, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.DeviceID != "" && row.Connected {
			live[row.DeviceID] = true
			// The old MAC-based id and the serial-based one are different device ids for
			// the same box, but the box kept its hostname (the WLA, 2026-10-01).
			if row.Host != "" && row.Host != "(none)" {
				liveHost[row.Host] = true
			}
		}
	}

	if len(live) == 0 {
		return rows
	}

	kept := rows[:0]
	for i := range rows {
		if !rows[i].Connected && rows[i].DeviceID != "" && (live[rows[i].DeviceID] || liveHost[rows[i].Host]) {
			continue
		}

		kept = append(kept, rows[i])
	}

	return kept
}

// forgetAfter is how long a speaker may stay offline before its row is dropped as gone.
// An hour keeps a speaker that is being power-cycled or moved in the list, offline with its
// last-seen time; one gone for days (the bench on 2026-11-28 showed rows last seen 29 h and
// 3.8 days ago as members) has left the group, or follows another speaker by now.
const forgetAfter = time.Hour

// dropForgotten removes offline clients that are gone for good: ones offline longer than
// forgetAfter. snapserver keeps every client it ever saw in server.json, so without this
// the list grows with each replaced speaker. Only the row goes: snapserver keeps the
// client's record, so a follower that comes back after a group standby returns with the
// membership, mute and latency it had.
func dropForgotten(rows []Client) []Client {
	kept := rows[:0]
	for i := range rows {
		if !rows[i].Connected && time.Duration(rows[i].LastSeenAgo)*time.Second > forgetAfter {
			continue
		}

		kept = append(kept, rows[i])
	}

	return kept
}
