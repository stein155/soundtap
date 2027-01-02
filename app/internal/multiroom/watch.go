// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package multiroom

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/snapcast"
)

// SyncListeners runs one WatchMultiroom tick: it keeps the anchor muted, turns the tap on
// and keeps the anchor running while another speaker listens, and then keeps the
// followers' latencies in step.
//
//nolint:gocritic // exported; web passes Env by value
func SyncListeners(ctx context.Context, env Env) {
	statusCtx, cancel := context.WithTimeout(ctx, tickCallTimeout)
	status, err := env.Snapcast.GetStatus(statusCtx)

	cancel()

	if err != nil {
		// Nobody can listen to a server that does not answer: nothing announced, no control port.
		if env.Serve != nil {
			env.Serve(ctx, false)
		}

		return
	}

	MuteAnchor(ctx, &env, status)
	MuteOutsiders(ctx, &env, &status)

	for _, group := range status.Groups {
		for _, client := range group.Clients {
			if client.Connected && client.ID != env.LocalID {
				AllowFollower(ctx, client.Host.IP)
			}
		}
	}

	listening := HasListener(status, env.LocalID, env.DeviceIP)
	env.Active(listening)

	if env.Serve != nil {
		// A speaker that follows another is found through its leader; its own server only
		// still holds the group it led.
		following, _ := ReadFollow(env.Path)
		env.Serve(ctx, listening || following == "" && KeepsFindable(status, env.LocalID))
	}
	// A leader keeps its anchor while it has listeners, and for AnchorHold after the last.
	if listening && env.WantAnchor != nil {
		env.WantAnchor()
	}

	if listening {
		SyncLatencies(ctx, env, status)
	}

	ForgetOutsiders(ctx, &env, status) // last: the group's own work comes first in a tick
}

// MuteAnchor keeps this speaker's own snapclient muted in its own snapserver. That client
// renders into /dev/null and is only there to give the group an identity (snapclientArgs);
// snapserver sends no audio to a muted client (send_to_muted defaults to false), so a
// leader stops streaming the whole mix to itself over loopback. Measured on an ST20
// leader with two followers: 5 points of CPU (anchor 4.6 % -> 1 %, snapserver -1.6 %).
func MuteAnchor(ctx context.Context, env *Env, status snapcast.Status) {
	for _, group := range status.Groups {
		for _, client := range group.Clients {
			if client.ID != env.LocalID || !client.Connected || client.Config.Volume.Muted {
				continue
			}

			muteCtx, cancel := context.WithTimeout(ctx, tickCallTimeout)
			err := env.Snapcast.SetVolume(muteCtx, client.ID,
				snapcast.Volume{Percent: client.Config.Volume.Percent, Muted: true})

			cancel()

			if err != nil {
				env.Log.Warn("mute multiroom anchor", "err", err)
			}
		}
	}
}

// MuteOutsiders mutes every connected client that is neither a SoundTap speaker nor in this
// speaker's group. Such a client is a Snapcast app or snapclient that found this speaker while
// it is findable (Env.Serve); snapserver puts a newcomer in a group of its own, unmuted at volume 0
// (snapserver.conf initial_volume), playing the one stream. It stays out, and hears nothing,
// until somebody turns it on in the Group page (Group.SetMember), which also unmutes it. The
// watch tick calls it, and MuteNewcomers as soon as a client connects. status is updated to
// match, so the rest of the tick sees the client muted.
func MuteOutsiders(ctx context.Context, env *Env, status *snapcast.Status) {
	localGroup, _ := FindClient(*status, env.LocalID)

	for g := range status.Groups {
		group := &status.Groups[g]
		if localGroup != "" && group.ID == localGroup {
			continue
		}

		for c := range group.Clients {
			client := &group.Clients[c]
			if !client.Connected || client.Config.Volume.Muted || Speaker(client, env.LocalID, env.DeviceIP) {
				continue
			}

			muteCtx, cancel := context.WithTimeout(ctx, tickCallTimeout)
			err := env.Snapcast.SetVolume(muteCtx, client.ID,
				snapcast.Volume{Percent: client.Config.Volume.Percent, Muted: true})

			cancel()

			if err != nil {
				env.Log.Warn("mute device outside the group", "client", client.ID, "err", err)

				continue
			}

			client.Config.Volume.Muted = true
		}
	}
}

// strangerRoom is how many clients snapserver may know before every disconnected one outside
// the group is forgotten at once. A household has a handful; snapserver refuses a new client
// at 64 (os/package/soundtap-snapcast patch 0004), and soundtapd must still read the whole
// status, at most snapcast's 1 MiB.
const strangerRoom = 32

// forgetPerTick is how many clients one tick forgets at most. Each delete makes snapserver
// send the whole status to every control connection, and a speaker can come up with a
// thousand made-up clients in its kept server.json; the rest go in the ticks after.
const forgetPerTick = 32

// ForgetOutsiders deletes from snapserver the disconnected clients outside this speaker's
// group that are gone: those the Group page no longer shows (offline longer than
// forgetAfter), and all of them while snapserver knows more than strangerRoom clients.
// snapserver keeps every client it ever saw, and any host on the network can connect to the
// stream port under any id while this speaker leads. A member stays, connected or not: a
// follower comes back to its membership. Nothing goes while this speaker's own client is
// unknown, as nobody is then a member. Unlike Forget it also drops another SoundTap
// speaker's record outside the group: such a speaker comes back as a newcomer, whose
// latency SyncLatencies sets again.
func ForgetOutsiders(ctx context.Context, env *Env, status snapcast.Status) {
	localGroup, _ := FindClient(status, env.LocalID)
	if localGroup == "" {
		return
	}

	known := 0
	for _, group := range status.Groups {
		known += len(group.Clients)
	}

	nowSec := time.Now().Unix()
	forgotten := 0

	for _, group := range status.Groups {
		for _, client := range group.Clients {
			gone := time.Duration(nowSec-client.LastSeen.Sec)*time.Second > forgetAfter
			if group.ID == localGroup || client.Connected || !gone && known <= strangerRoom {
				continue
			}

			if forgotten == forgetPerTick {
				return
			}

			forgotten++

			deleteCtx, cancel := context.WithTimeout(ctx, tickCallTimeout)
			err := env.Snapcast.DeleteClient(deleteCtx, client.ID)

			cancel()

			if err != nil {
				env.Log.Warn("forget device outside the group", "client", client.ID, "err", err)
			}
		}
	}
}

// MuteNewcomers mutes the clients MuteOutsiders would, at once: soundtapd calls it when
// snapserver reports a client connecting (snapcast.Client.Watch), so a device the owner has
// not added is muted before the next watch tick. snapserver starts a new client at volume 0
// (snapserver.conf initial_volume); this covers one it already knew, unmuted.
func MuteNewcomers(ctx context.Context, env *Env) {
	statusCtx, cancel := context.WithTimeout(ctx, tickCallTimeout)
	status, err := env.Snapcast.GetStatus(statusCtx)

	cancel()

	if err == nil {
		MuteOutsiders(ctx, env, &status)
	}
}

// LatencyStep is the smallest correction sent at once. Each one makes snapclient hard sync:
// it drops or inserts audio, a short dip with snapcast patch 0003.
const LatencyStep = 10

// A smaller offset of latencyWalk ms or more is walked off latencyWalkStep ms per tick
// instead. snapclient takes a change that keeps its 5 s median under 5 ms and its 25 s
// median under 2 ms by resampling, at up to 0.5 ms a second, without a hard sync; 1 ms per
// 3 s tick (watchMultiroomEvery in cmd/soundtapd/wiring.go) stays under that, and a
// shorter tick would bring the hard syncs back (tools/dev/snapclient-resync). A follower's
// DAC drifting against snapclient's clock moved its chain about 3 ms a minute (ST20,
// 2026-12-22): sent in steps of LatencyStep, that was a hard sync every 3 to 8 minutes.
// The follower now holds its queue against that drift (audio's clockTrim); what is left,
// at most 0.35 ms a second while it lifts the queue after a refill, the walk follows.
const (
	latencyWalk     = 3
	latencyWalkStep = 1
)

// NextLatency is the latency, in ms, to set on a follower that has current and should have
// want, and whether it differs from current: want at once when it is LatencyStep or more
// off, otherwise a walk step towards it.
func NextLatency(current, want int) (int, bool) {
	switch diff := want - current; {
	case diff >= LatencyStep || diff <= -LatencyStep:
		return want, true
	case diff >= latencyWalk:
		return current + latencyWalkStep, true
	case diff <= -latencyWalk:
		return current - latencyWalkStep, true
	default:
		return current, false
	}
}

// Bounds of the calls a WatchMultiroom tick makes.
const (
	// tickCallTimeout bounds one call to snapserver, and one probe of a leader's stream port.
	tickCallTimeout = 2 * time.Second
	// leadsTimeout bounds the status read of Leads.
	leadsTimeout = 3 * time.Second
)

// SyncLatencies tells snapserver how far ahead each follower must play. A follower's
// snapclient writes PCM into the source bus at the moment it should be heard, but the bus,
// the Mixer's jitter buffer, aplay's pipe and the DAC ring still lie ahead of it: 300 to
// 450 ms, different per model and per start. Without this the followers trailed the
// leader audibly. The leader's own delay residual (Env.LeaderTrim) goes on top, so the
// followers meet the leader to the ms rather than to its 20 ms delay blocks. A follower
// that does not answer keeps the latency it has, and so does one that answers 0: it has not
// measured its chain yet, which is 300 ms or more once it has. Set to 0, a follower that
// joined from standby jumped about 400 ms and back within 3 s, two hard syncs (2 January
// 2027).
//
//nolint:gocritic // exported; web passes Env by value
func SyncLatencies(ctx context.Context, env Env, status snapcast.Status) {
	var trim time.Duration
	if env.LeaderTrim != nil {
		trim = env.LeaderTrim()
	}

	for _, group := range status.Groups {
		for i := range group.Clients {
			client := &group.Clients[i]
			// Another Snapcast device has no SoundTap API to ask, and its own player
			// accounts for its output chain: it keeps the latency it has.
			if !client.Connected || client.ID == env.LocalID || !Speaker(client, env.LocalID, env.DeviceIP) {
				continue
			}

			downstream, err := env.Downstream(ctx, client.Host.IP)
			if err != nil || downstream <= 0 {
				continue
			}

			latency, change := NextLatency(client.Config.Latency, FollowerLatency(downstream, trim))
			if !change {
				continue
			}

			setCtx, cancel := context.WithTimeout(ctx, tickCallTimeout)
			err = env.Snapcast.SetLatency(setCtx, client.ID, latency)

			cancel()
			// A jump is a hard sync, a short dip, on the follower: log it so a dip the owner
			// hears can be matched to one. Walk steps are only logged when they fail.
			if jump := latency - client.Config.Latency; err != nil || jump >= LatencyStep || jump <= -LatencyStep {
				env.Log.Info("set follower latency", "client", client.ID,
					"from", client.Config.Latency, "to", latency, "err", err)
			}
		}
	}
}

// FollowerLatency is the Snapcast latency, in ms, for a follower that reports a chain of
// downstreamMS while the leader's delay misses its target by trim: positive trim means the
// leader plays early, so the follower must play that much earlier too. Rounded to the
// nearest ms and never negative, which snapclient would take as a longer buffer.
func FollowerLatency(downstreamMS int, trim time.Duration) int {
	return max(downstreamMS+int(trim.Round(time.Millisecond)/time.Millisecond), 0)
}

// Leads reports whether another speaker is connected to this one's snapserver. When that
// cannot be read, nobody is known to listen.
//
//nolint:gocritic // exported; web passes Env by value
func Leads(ctx context.Context, env Env) bool {
	if env.Snapcast == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(ctx, leadsTimeout)
	defer cancel()

	status, err := env.Snapcast.GetStatus(ctx)
	if err != nil {
		env.Log.Info("listeners unknown", "err", err)

		return false
	}

	return HasListener(status, env.LocalID, env.DeviceIP)
}

// LeaderReachable reports whether a leader's snapserver answers.
//
// While this speaker's snapclient holds a stream connection to the leader, that is the
// answer and nothing is sent. Only without one is the stream port dialled: every such
// probe is a stream session that snapserver logs as an error when it closes, which was
// two log lines a minute per follower on the leader (2026-10-09).
func LeaderReachable(ctx context.Context, host string) bool {
	if streamingFrom(procNet, host) {
		return true
	}

	dialer := net.Dialer{Timeout: tickCallTimeout}

	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "1704"))
	if err != nil {
		return false
	}

	_ = conn.Close()

	return true
}

// procNet holds the kernel's connection tables: tcp for IPv4 sockets, tcp6 for IPv6 ones
// (an IPv4 peer of an IPv6 socket shows there as ::ffff:a.b.c.d).
const procNet = "/proc/net"

// streamingFrom reports whether procNet's tables list an established connection to host's
// snapserver stream port. The kernel prints an address as 32-bit words in host byte order,
// which on these little-endian CPUs is each word's bytes reversed.
func streamingFrom(procNet, host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}

	addr = addr.WithZone("").Unmap()
	// As16 of an IPv4 address is its ::ffff: form, the way an IPv6 socket lists it.
	if addr.Is4() && established(filepath.Join(procNet, "tcp"), procNetHex(addr)+":06A8") {
		return true
	}

	return established(filepath.Join(procNet, "tcp6"), procNetHex(netip.AddrFrom16(addr.As16()))+":06A8")
}

// procNetHex is addr as /proc/net/tcp{,6} print it: each 32-bit word in little-endian order.
func procNetHex(addr netip.Addr) string {
	b := addr.AsSlice()

	var out strings.Builder

	for i := 0; i < len(b); i += 4 {
		fmt.Fprintf(&out, "%02X%02X%02X%02X", b[i+3], b[i+2], b[i+1], b[i])
	}

	return out.String()
}

// established reports whether the table at path has an ESTABLISHED (01) row to remote.
func established(path, remote string) bool {
	table, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	for line := range strings.SplitSeq(string(table), "\n") {
		f := strings.Fields(line)
		if len(f) > 3 && f[2] == remote && f[3] == "01" {
			return true
		}
	}

	return false
}
