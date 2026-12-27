// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/safego"
)

// joinRetryDelay is the pause between tries to join the leader's group.
const joinRetryDelay = time.Second / 2

const followJoinTimeout = 10 * time.Second

const memberKey = "member"

// followHostOK is what may reach a command line and a tcp:// URL: an IPv4 address or a
// host name, nothing that could be read as a second argument or a shell word. The wrapper
// script filters the same set again, because a file on a writable partition is not a trust
// boundary this side owns.
var followHostOK = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,253}$`)

// multiroomServerPath is the speaker this one follows: empty or missing means its own
// snapserver, which is the silent-anchor shape every speaker boots with.
func (s *Server) multiroomServerPath() string {
	if s.homeDir == "" {
		return ""
	}

	return filepath.Join(s.homeDir, "multiroom-server")
}

// leaderIDOK is what a device id looks like: a serial or a MAC-derived id.
var leaderIDOK = regexp.MustCompile(`^[0-9A-Za-z._-]{1,64}$`)

// Follow is whom this speaker follows: the leader's address and device id, "" when
// unknown, in the form LeaveFollow takes.
func (s *Server) Follow() (string, string) { return multiroom.ReadFollow(s.multiroomServerPath()) }

// restartFollowing kicks snapclient and asks the leader it is about to connect to to
// accept this speaker; every way into a follow ends here. The ask runs on the
// side: an unreachable leader would hold the group lock for its 2 s timeout, and snapclient
// retries its connection anyway.
func (s *Server) restartFollowing() {
	if host := s.followedHost(); host != "" {
		listen := s.listenInBackground(host)

		safego.Go("multiroom.listen", func() { listen(context.Background()) })
	}

	if s.restartSnapclient != nil {
		s.restartSnapclient()
	}
}

// groupEnv wires the multiroom Group to this speaker as it is set up at this moment.
func (s *Server) groupEnv() multiroom.Env {
	env := multiroom.Env{
		Log: s.log, Path: s.multiroomServerPath(),
		SelectSource: s.selectSource, SourceChanging: s.sourceChanging, RestartSnapclient: s.restartFollowing,
		LeaderLive: s.leaderLive, LeaderNow: s.leaderNow, DeviceIP: s.deviceIP, AnswersAsAnother: s.answersAsAnother,
		PeerLeader: s.peerLeader, PeerNow: s.peerNow, LeaderReachable: s.leaderReachable,
		FollowerPeers: s.followerPeers, StepPeerVolume: s.peerNet.stepVolume, ReleasePeer: s.releasePeer,
		PeerTimeout: peerTimeout,
		Snapcast:    s.multiroom, LocalID: s.snapclientID,
		Active: s.multiroomActive, ActivePath: s.multiroomActivePath(),
		Downstream: s.fetchDownstream, LeaderTrim: s.leaderTrim, WantAnchor: s.wantAnchor,
		Serve: s.serveOthers, Paired: s.Paired,
		// Absent until set below, each only with a backend, an event hub or a snapclient id.
		NowPlaying: nil, Offline: nil, Nudge: nil,
		JoinLeaderGroup: nil, LeaveLeaderGroup: nil,
	}
	if s.backend != nil {
		env.NowPlaying = s.backend.NowPlaying
		env.Offline = s.offline
	}

	if s.hub != nil {
		env.Nudge = s.hub.nudge
	}

	if s.snapclientID != "" {
		env.JoinLeaderGroup = s.joinLeaderGroup
		env.LeaveLeaderGroup = s.leaveLeaderGroup
	}

	return env
}

// offline reports a speaker that has no LAN address of its own (maintainIP clears it when
// the network is gone).
func (s *Server) offline(ctx context.Context) bool {
	info, err := s.backend.Info(ctx)

	return err == nil && info != nil && info.IP == ""
}

// joinLeaderTries bounds joinLeaderGroup: a client the leader has never seen is only
// known to it once the restarted snapclient has connected, a second or two.
const joinLeaderTries = 10

// joinLeaderGroup asks the leader at host to make this speaker's snapclient a member of
// its group, as its membership switch does, which also unmutes it.
func (s *Server) joinLeaderGroup(ctx context.Context, host string) {
	base := (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, s.downstreamPort())}).String()

	path := "/api/multiroom/clients/" + url.PathEscape(s.snapclientID) + "/membership"

	for try := 1; ; try++ {
		if ctx.Err() != nil {
			return
		}

		code, err := s.peerNet.send(
			context.WithoutCancel(ctx), http.MethodPut, base, path, map[string]bool{memberKey: true}, nil,
		)
		if err == nil && code == http.StatusOK {
			return
		}

		if code != http.StatusNotFound || try == joinLeaderTries {
			s.log.Info("multiroom: leader's group not joined", "leader", host, "status", code, "err", err)

			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(joinRetryDelay):
		}
	}
}

// leaveLeaderGroup removes this client after any earlier join request has finished.
func (s *Server) leaveLeaderGroup(ctx context.Context, host string) {
	base := (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, s.downstreamPort())}).String()
	path := "/api/multiroom/clients/" + url.PathEscape(s.snapclientID) + "/membership"

	code, err := s.peerNet.send(ctx, http.MethodPut, base, path, map[string]bool{memberKey: false}, nil)
	if err != nil || (code != http.StatusOK && code != http.StatusNotFound) {
		s.log.Info("multiroom: leader group leave failed", "leader", host, "status", code, "err", err)
	}
}

// postMultiroomFollow points this speaker's snapclient at another speaker's snapserver, or
// with an empty host puts it back on its own.
//
// Every speaker runs a server and a client, and until this existed the client was nailed to
// tcp://127.0.0.1:1704 -- so two SoundTap speakers could be grouped in the interface and
// still never share a stream.
func (s *Server) postMultiroomFollow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Host string `json:"host"`
		// ID is the leader's device id, so a follower can find the leader again after
		// it was renumbered. Optional: an older leader does not send it.
		ID string `json:"id"`
	}
	// A mistyped key would read as an empty host, which means leave the group.
	err := decodeJSONStrict(w, r, smallBody, &body)
	if err != nil {
		refuseBody(w, "invalid JSON body", err)

		return
	}

	// Bound the entire pending join so its leader reservation cannot expire while
	// this request waits behind another group operation.
	ctx, cancel := context.WithTimeout(r.Context(), followJoinTimeout)
	defer cancel()

	host, leaderID := strings.TrimSpace(body.Host), strings.TrimSpace(body.ID)

	if host == "" && leaderID != "" && leaderIDOK.MatchString(leaderID) {
		s.releasedBy(ctx, w, r, leaderID)

		return
	}

	intent := s.group.BeginFollow()

	host, code, msg := s.followRefusal(ctx, host, leaderID)
	if code != 0 {
		apiError(w, code, msg)

		return
	}

	if host == "" {
		leaderID = ""
	}

	// Reserve the leader role before changing the follow.
	var reservation string
	if host != "" {
		reservation, err = s.confirmListen(ctx, host)
		if err != nil {
			apiError(w, http.StatusBadGateway, "leader did not confirm listen")

			return
		}
	}

	prevHost, err := s.group.JoinChecked(ctx, s.groupEnv(), host, leaderID, intent,
		func() bool { return s.leadsBesides(ctx, host) }, func() {
			if host != "" {
				// A follower leads nobody, so it must not come back from a restart as a
				// leader, and the asks it took while it led would only refuse its next
				// follow. Under the role lock: a listener that comes after a later leave
				// is not this follow's to clear.
				s.unmarkLeading()
				s.forgetListens()
			}
		})

	var failed *multiroom.JoinError
	switch {
	case errors.Is(err, multiroom.ErrChained), errors.Is(err, multiroom.ErrSuperseded),
		errors.Is(err, multiroom.ErrLeading):
		apiError(w, http.StatusConflict, err.Error())

		return
	case errors.As(err, &failed):
		s.fail(w, failed.Step.Error(), failed.Err)

		return
	case err != nil:
		s.fail(w, "follow failed", err)

		return
	}

	committed := s.commitFollow(ctx, host, reservation)

	if host != "" && host != prevHost {
		s.chimeEvent("grouped.wav")
	}

	writeJSON(w, http.StatusOK, map[string]any{followingKey: host, "committed": committed})
}

// followingKey names the leader a follow answer says this speaker follows.
const followingKey = "following"

// releasedBy is a leave that names a leader, leaderID: a leader releasing this speaker (its
// standby, or a take-out through it). It is for that leader's group only, and may come late:
// a speaker that follows nobody, or follows another leader by then, keeps what it does. A
// leave from its leader's own address counts whatever id it names, so a follow stored with a
// wrong id still ends; a follow kept without an id cannot tell, and leaves. A follow still
// under way is not superseded (multiroom.Group.Release).
func (s *Server) releasedBy(ctx context.Context, w http.ResponseWriter, r *http.Request, leaderID string) {
	from, _ := netip.ParseAddrPort(r.RemoteAddr)

	// A leader that stopped waiting has still sent it: half done, the follow is gone and the
	// speaker stays on MULTIROOM. The source switch has its own bound.
	following, err := s.group.Release(context.WithoutCancel(ctx), s.groupEnv(), func(host, deviceID string) bool {
		if host == "" {
			return true
		}

		if deviceID == "" || deviceID == leaderID {
			return false
		}

		leader, err := netip.ParseAddr(host)

		return err != nil || !from.IsValid() || from.Addr().WithZone("").Unmap() != leader.WithZone("").Unmap()
	})

	var failed *multiroom.JoinError
	switch {
	case errors.As(err, &failed):
		s.fail(w, failed.Step.Error(), failed.Err)
	case err != nil:
		s.fail(w, "leave failed", err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{followingKey: following, "committed": true})
	}
}

// followResolveTimeout bounds the lookup of a follow target's name.
const followResolveTimeout = 2 * time.Second

// followRefusal says why this speaker may not follow host. It returns the host to follow,
// a .local name as its address (followHost), then a status and a message; status 0
// means no refusal.
func (s *Server) followRefusal(ctx context.Context, host, leaderID string) (string, int, string) {
	host, code, msg := s.followHost(ctx, host)
	if code != 0 {
		return host, code, msg
	}

	if leaderID != "" && !leaderIDOK.MatchString(leaderID) {
		return host, http.StatusBadRequest, "invalid id"
	}

	if s.multiroomServerPath() == "" {
		return host, http.StatusServiceUnavailable, "no settings directory"
	}
	// A speaker others are listening to cannot follow in turn: A following B while B
	// follows A is a loop that plays nothing, and each extra hop adds a snapserver buffer.
	if host != "" && s.leadsBesides(ctx, host) {
		return host, http.StatusConflict, "this speaker leads a group; ungroup it first"
	}
	// Nor may it follow a speaker that follows in turn: that is a chain, and with this
	// speaker as the far end of it a loop.
	if host != "" && s.peerLeader(ctx, host) != "" {
		return host, http.StatusConflict, "that speaker follows another; group with its leader"
	}

	return host, 0, ""
}

// invalidHost refuses a follow target that is no peer of this speaker.
const invalidHost = "invalid host"

// followHost checks the host to follow and returns it, a .local name as its address
// (followAddress), with a status and a message as followRefusal does.
func (s *Server) followHost(ctx context.Context, host string) (string, int, string) {
	if host == "" {
		return host, 0, ""
	}

	// A .local name is not looked up here: followAddress does that once, and the check of
	// the address it gives refuses this speaker's own addresses and loopback as well.
	if !followHostOK.MatchString(host) || !s.peerNet.followTargetAllowed(host) || s.ownName(ctx, host) ||
		(!mdnsName(host) && s.resolvesToSelf(ctx, host)) {
		return host, http.StatusBadRequest, invalidHost
	}

	addr, ok := s.followAddress(ctx, host)
	if !ok {
		return host, http.StatusBadGateway, "leader name did not resolve"
	}

	if !s.peerNet.followTargetAllowed(addr) {
		return addr, http.StatusBadRequest, invalidHost
	}

	return addr, 0, ""
}

// followAddress is a .local host as its address, and any other host as it is. Only avahi
// resolves a .local name on a speaker, and snapclient, the listen asks to the leader and
// the leader watch all dial the host they are given: followed by its .local name, the
// leader's listen ask failed with 502 'leader did not confirm listen' (ST10, 0.1.0-alpha.44).
// ok is false when the name does not resolve.
func (s *Server) followAddress(ctx context.Context, host string) (string, bool) {
	if !mdnsName(host) {
		return host, true
	}

	ctx, cancel := context.WithTimeout(ctx, followResolveTimeout)
	defer cancel()

	addrs, err := s.inviteLookup(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return host, false
	}

	return addrs[0].WithZone("").Unmap().String(), true
}

// followTargetAllowed reports whether host may be the leader this speaker follows: a peer
// address and not one of this speaker's own. Following itself, the speaker would probe
// its own snapserver, which always answers, so the leader-gone watchdog never fires and
// it sits on a silent MULTIROOM source.
func (pn *peerNet) followTargetAllowed(host string) bool {
	if !pn.hostAllowed(host) {
		return false
	}

	ip := literalIP(host)

	return ip == nil || !ownAddress(ip)
}

// resolvesToSelf reports whether host is a name that resolves to one of this speaker's own
// addresses, loopback included: a DNS alias for the speaker is the speaker. A name that
// does not resolve is left to the join to fail on.
func (s *Server) resolvesToSelf(ctx context.Context, host string) bool {
	host = hostOnly(host)
	if literalIP(host) != nil {
		return false
	}

	ctx, cancel := context.WithTimeout(ctx, followResolveTimeout)
	defer cancel()

	addrs, err := s.inviteLookup(ctx, "ip", host)
	if err != nil {
		return false
	}

	for _, addr := range addrs {
		ip := net.IP(addr.WithZone("").Unmap().AsSlice())
		if ip.IsLoopback() || ownAddress(ip) {
			return true
		}
	}

	return false
}

// ownName reports whether host is one of the names that are this speaker: its .local name,
// the shared one, its name at the router (localNames), the kernel host name with its router
// forms, its room name as a host name (and that in the lease's domains), and its device id.
// The room name matters most: the router gives the speaker that name whatever avahi calls
// it, and a bare "woonkamer" would otherwise pass as another speaker. Following one, the
// speaker would follow itself the way followTargetAllowed refuses for its own address.
// Names are compared as written, so "Woon Kamer" (woon-kamer) does not hold back a
// speaker called "Woonkamer".
func (s *Server) ownName(ctx context.Context, host string) bool {
	host = hostOnly(host)
	names := s.localNames()

	if kernel := s.hostName(); kernel != "" {
		// localNames is empty until mDNS is up; the router's names for the speaker are not.
		names = append(names, routerNames(kernel+".local", resolvConf)...)
	}

	names = append(names, s.snapclientID)

	if s.backend != nil {
		info, infoErr := s.backend.Info(ctx)
		if infoErr == nil && info != nil {
			room := roomHost(info.Name)
			names = append(names, info.DeviceID, s.Identity(info.DeviceID), "soundtap-"+info.DeviceID)

			if room != "" {
				names = append(names, room+".local")
				names = append(names, routerNames(room+".local", resolvConf)...)
			}
		}
	}

	for _, name := range names {
		if name != "" && strings.EqualFold(host, strings.TrimSuffix(name, ".")) {
			return true
		}
	}

	return false
}

// roomHost is a room name as the host name the speaker gives its router: lower case letters
// and digits, runs of space, hyphen and underscore as one hyphen, the rest dropped.
func roomHost(name string) string {
	var label strings.Builder

	dash := false

	for _, char := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			label.WriteRune(char)

			dash = false
		case char == ' ' || char == '-' || char == '_':
			if !dash && label.Len() > 0 {
				label.WriteByte('-')

				dash = true
			}
		default:
		}
	}

	return strings.Trim(label.String(), "-")
}

// KeepFollow reports, once, whether the leave from MULTIROOM now happening is the
// group's own standby; see multiroom.Group.KeepFollow.
func (s *Server) KeepFollow() bool { return s.group.KeepFollow(s.groupEnv()) }

// LeaveFollow ends the follow of host and id after the source left MULTIROOM; see
// multiroom.Group.LeaveFollow.
func (s *Server) LeaveFollow(host, id string) { s.group.LeaveFollow(s.groupEnv(), host, id) }

// commitFollow confirms a follow that has taken effect to the leader that reserved it. The
// follow stands either way: a failed commit leaves the leader held by the reservation until
// this speaker's next watch tick asks to listen again. The commit gets its own deadline, not
// what the join left of the request's.
func (s *Server) commitFollow(ctx context.Context, host, reservation string) bool {
	if reservation == "" {
		return true
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenTimeout)
	defer cancel()

	err := s.commitListen(ctx, host, reservation)
	if err != nil {
		s.log.Warn("multiroom: leader did not confirm the follow", "host", host, "err", err)

		return false
	}

	return true
}
