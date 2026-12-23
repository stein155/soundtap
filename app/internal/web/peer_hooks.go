// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"net"
	"net/netip"
	"strings"

	"github.com/stein155/soundtap/app/internal/mdns"
	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/sysbus"
)

// defaultDownstreamPort is the port every peer speaker serves its API on.
const defaultDownstreamPort = "80"

// peerHooks are a Server's asks of its peer speakers and the port it makes them on. A zero
// field is the real one; a test stands in for one on its own server.
type peerHooks struct {
	port               string
	role               func(ctx context.Context, host string) (string, bool)
	now                func(ctx context.Context, host string) (speaker.NowPlaying, bool)
	reachable          func(ctx context.Context, host string) bool
	allowFollower      func(ctx context.Context, host string)
	listenInBackground func(host string) func(context.Context)
	confirmListen      func(ctx context.Context, host string) (string, error)
	commitListen       func(ctx context.Context, host, token string) error
	lookup             func(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// downstreamPort is the port the peers' APIs listen on.
func (s *Server) downstreamPort() string { return cmp.Or(s.peer.port, defaultDownstreamPort) }

// peerRole asks the speaker at host whom it follows (askPeerRole).
func (s *Server) peerRole(ctx context.Context, host string) (string, bool) {
	if s.peer.role != nil {
		return s.peer.role(ctx, host)
	}

	return s.askPeerRole(ctx, host)
}

// peerNow asks the speaker at host what it plays (askPeerNow).
func (s *Server) peerNow(ctx context.Context, host string) (speaker.NowPlaying, bool) {
	if s.peer.now != nil {
		return s.peer.now(ctx, host)
	}

	return s.askPeerNow(ctx, host)
}

// leaderReachable is multiroom.LeaderReachable, after asking the leader to let this speaker
// reach its stream port: after a leader reboot its follower set is empty.
func (s *Server) leaderReachable(ctx context.Context, host string) bool {
	if s.peer.reachable != nil {
		return s.peer.reachable(ctx, host)
	}

	s.askListen(ctx, host)

	return multiroom.LeaderReachable(ctx, host)
}

// allowFollower is multiroom.AllowFollower.
func (s *Server) allowFollower(ctx context.Context, host string) {
	if s.peer.allowFollower != nil {
		s.peer.allowFollower(ctx, host)

		return
	}

	multiroom.AllowFollower(ctx, host)
}

// listenInBackground is listenAsk; a test keeps the ask from outliving it.
func (s *Server) listenInBackground(host string) func(context.Context) {
	if s.peer.listenInBackground != nil {
		return s.peer.listenInBackground(host)
	}

	return s.listenAsk(host)
}

// confirmListen is reserveListen: a real follow needs the leader's answer.
func (s *Server) confirmListen(ctx context.Context, host string) (string, error) {
	if s.peer.confirmListen != nil {
		return s.peer.confirmListen(ctx, host)
	}

	return s.reserveListen(ctx, host)
}

// commitListen confirms the reservation token to the leader at host.
func (s *Server) commitListen(ctx context.Context, host, token string) error {
	if s.peer.commitListen != nil {
		return s.peer.commitListen(ctx, host, token)
	}

	return s.sendListen(ctx, host, token, true)
}

// inviteLookup resolves an invite's or a follow's host name. A .local name goes to avahi:
// the speaker's own resolver asks the router's DNS, which does not know it (mdns.LookupHost).
func (s *Server) inviteLookup(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if s.peer.lookup != nil {
		return s.peer.lookup(ctx, network, host)
	}

	if mdnsName(host) {
		addr, err := mdns.LookupHost(ctx, sysbus.Address, host)
		if err != nil {
			return nil, err //nolint:wrapcheck // the callers only test for an error
		}

		return []netip.Addr{addr}, nil
	}

	return net.DefaultResolver.LookupNetIP(ctx, network, host) //nolint:wrapcheck // the callers only test for an error
}

// mdnsName reports whether host is a .local name, which only mDNS answers.
func mdnsName(host string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".local")
}
