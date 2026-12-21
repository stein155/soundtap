// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/speaker"
)

const (
	// peerAskTimeout bounds one question to a peer speaker.
	peerAskTimeout = 2 * time.Second
	// nowPlayingLimit bounds a peer's now-playing answer.
	nowPlayingLimit = 64 << 10
)

// peerRole asks the speaker at host whom it follows (askPeerRole). A variable for tests.
//
//nolint:gochecknoglobals // a variable so tests can replace it
var peerRole = askPeerRole

// askPeerRole asks the speaker at host whom it follows: its leader's host, "" for nobody,
// and whether it answered the question at all.
func askPeerRole(ctx context.Context, host string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, peerAskTimeout)
	defer cancel()

	target := "http://" + net.JoinHostPort(host, downstreamPort) + "/api/multiroom/leader"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return "", false
	}

	resp, err := inviteClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()

	// Only a host given as a string is an answer: {} or a null host may be any old or
	// broken speaker, which may still follow this one.
	var body struct {
		Host *string `json:"host"`
	}
	if resp.StatusCode != http.StatusOK ||
		json.NewDecoder(io.LimitReader(resp.Body, tinyBody)).Decode(&body) != nil || body.Host == nil {
		return "", false
	}

	return *body.Host, true
}

// peerLeader asks the speaker at host whom it follows. A speaker that does not answer, or
// is too old to know the question, is taken to follow nobody. A variable for tests.
//
//nolint:gochecknoglobals // a variable so tests can replace it
var peerLeader = func(ctx context.Context, host string) string {
	leader, _ := askPeerRole(ctx, host)

	return leader
}

func (s *Server) getMultiroomLeader(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"host": s.followedHost()})
}

// WatchLeader keeps a follower attached to its leader. The leader's snapserver is
// dialled every tick; when it does not answer, the registry is asked where the leader's
// device id lives now, and a renumbered leader is followed at its new address. A leader
// that stays gone, its API silent too, for LeaderGiveUp ticks is let go: this speaker goes
// to STANDBY instead of sitting on MULTIROOM, silent, retrying forever.
func (s *Server) WatchLeader(ctx context.Context, every time.Duration) {
	// A restart forgets lastListen and the reservations, and after a reboot the firewall
	// keeps the followers' snapclients out until they ask again, so nothing would show this
	// speaker leads and it could follow another, chaining its group. A speaker that led
	// before the restart left the leading marker behind: it counts as leading for one
	// listenHold, and each follower asks again within every (< listenHold).
	if s.followedHost() == "" && s.leadingMarked() {
		s.noteListen(netip.Addr{})
	}

	ticker := time.NewTicker(every)
	defer ticker.Stop()

	fails := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		fails = s.checkLeader(ctx, fails)

		if s.leadMarked.Load() && !s.leads(ctx) {
			s.unmarkIdleLeading()
		}
	}
}

// WatchLeaderPower keeps a follower's power in step with its leader's. A
// follower on MULTIROOM whose leader went to standby goes to standby too, but keeps
// following: "keep groups" keeps the group, not a white LED and an open amp over a silent
// stream. A follower in standby whose leader plays joins in again, which is also how a
// follower that rebooted, and so came up in standby, finds its way back.
func (s *Server) WatchLeaderPower(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		s.syncLeaderPower(ctx)
	}
}

// syncLeaderPower runs one WatchLeaderPower tick; see multiroom.Group.SyncLeaderPower.
func (s *Server) syncLeaderPower(ctx context.Context) { s.group.SyncLeaderPower(ctx, s.groupEnv()) }

// peerNow asks the speaker at host what it plays; STANDBY means it is off. ok is false
// when it does not answer. A variable for tests.
//
//nolint:gochecknoglobals // a variable so tests can replace it
var peerNow = func(ctx context.Context, host string) (speaker.NowPlaying, bool) {
	var none, playing speaker.NowPlaying

	target := "http://" + net.JoinHostPort(host, downstreamPort) + "/api/now"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return none, false
	}

	resp, err := inviteClient.Do(req)
	if err != nil {
		return none, false
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return none, false
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, nowPlayingLimit)).Decode(&playing)
	if err != nil || playing.Source == "" {
		return none, false
	}

	return playing, true
}

// leaderReachable is multiroom.LeaderReachable, after asking the leader to let this speaker
// reach its stream port: after a leader reboot its follower set is empty. A
// variable for tests.
//
//nolint:gochecknoglobals // a variable so tests can replace it
var leaderReachable = func(ctx context.Context, host string) bool {
	askListen(ctx, host)

	return multiroom.LeaderReachable(ctx, host)
}

// allowFollower is multiroom.AllowFollower. A variable for tests.
//
//nolint:gochecknoglobals // a variable so tests can replace it
var allowFollower = multiroom.AllowFollower

// askListen asks the leader at host to accept this speaker on its stream port, best effort.
func askListen(ctx context.Context, host string) { listenAsk(host)(ctx) }

// listenAsk reads the leader's address now and returns the request to make, so a caller
// can run it on the side without touching package state later.
func listenAsk(host string) func(context.Context) {
	return func(ctx context.Context) { _ = requestListen(ctx, host) }
}

var errListenStatus = errors.New("listen request refused")

// listenTimeout leaves room for the firewall operation's two second deadline.
const (
	listenTimeout           = 4 * time.Second
	listenReservationHold   = 15 * time.Second
	listenReservationHeader = "X-Soundtap-Listen-Reservation"
	listenCommitHeader      = "X-Soundtap-Listen-Commit"
	listenTokenSize         = 32
)

// requestListen confirms the leader has recorded the listener.
func requestListen(ctx context.Context, host string) error {
	return sendListen(ctx, host, "", false)
}

// getListenCapabilities lets a new follower avoid creating a stale long hold on an old leader.
func (*Server) getListenCapabilities(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(listenReservationHeader, "1")
	w.WriteHeader(http.StatusNoContent)
}

func reserveListen(ctx context.Context, host string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, listenTimeout)
	defer cancel()

	url := "http://" + net.JoinHostPort(host, downstreamPort) + "/api/multiroom/listen-capabilities"

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("create listen capability request: %w", err)
	}

	resp, err := inviteClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("send listen capability request: %w", err)
	}
	defer resp.Body.Close()

	// A leader from before reservations has no such route: ask it the old way, which it
	// records as a listen at once, and skip the commit it would not understand.
	if resp.StatusCode == http.StatusNotFound {
		return "", requestListen(ctx, host)
	}

	if resp.StatusCode != http.StatusNoContent || resp.Header.Get(listenReservationHeader) != "1" {
		return "", errListenStatus
	}

	var bytes [16]byte

	_, err = rand.Read(bytes[:])
	if err != nil {
		return "", fmt.Errorf("create listen reservation: %w", err)
	}

	token := hex.EncodeToString(bytes[:])

	return token, sendListen(ctx, host, token, false)
}

//nolint:revive // commit selects the second phase of the listen protocol
func sendListen(ctx context.Context, host, token string, commit bool) error {
	ctx, cancel := context.WithTimeout(ctx, listenTimeout)
	defer cancel()

	url := "http://" + net.JoinHostPort(host, downstreamPort) + "/api/multiroom/listen"
	// G704: the leader this speaker follows; inviteClient refuses loopback.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, http.NoBody) //nolint:gosec // G704: see above
	if err != nil {
		return fmt.Errorf("create listen request: %w", err)
	}

	if token != "" {
		if commit {
			req.Header.Set(listenCommitHeader, token)
		} else {
			req.Header.Set(listenReservationHeader, token)
		}
	}

	resp, err := inviteClient.Do(req) //nolint:gosec // G704: as above
	if err != nil {
		return fmt.Errorf("send listen request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent || (token != "" && resp.Header.Get(listenReservationHeader) != token) {
		return fmt.Errorf("%w: %s", errListenStatus, resp.Status)
	}

	return nil
}

// postMultiroomListen lets the caller reach the stream port: a follower that comes back on
// its own (leader reboot, restart) asks before it dials. It is as open as the rest of the
// LAN API, so what it keeps out is passive listeners.
//
//nolint:gocognit,gocritic,nestif // the reservation and commit cases share the role lock
func (s *Server) postMultiroomListen(w http.ResponseWriter, r *http.Request) {
	// Noted before the firewall rule: adding it can take a while, and a follower that has
	// just joined must count from its ask, not from when the rule is in.
	token := r.Header.Get(listenReservationHeader)
	commit := r.Header.Get(listenCommitHeader)
	accepted := false

	from, _ := netip.ParseAddrPort(r.RemoteAddr)

	s.group.WithRoleLock(func() {
		if s.followedHost() != "" {
			return
		}

		s.listenMu.Lock()
		defer s.listenMu.Unlock()

		if commit != "" {
			until, found := s.listenReservations[commit]
			if !found || time.Now().After(until) {
				return
			}

			delete(s.listenReservations, commit)
			s.noteListenLocked(from.Addr().Unmap())
		} else if token != "" {
			if len(token) != listenTokenSize {
				return
			}

			if !s.reserveLocked(token) {
				return
			}
		} else {
			s.noteListenLocked(from.Addr().Unmap())
		}

		accepted = true
	})

	if !accepted {
		apiError(w, http.StatusConflict, "listen reservation refused")

		return
	}

	if token != "" {
		w.Header().Set(listenReservationHeader, token)
	}

	if commit != "" {
		w.Header().Set(listenReservationHeader, commit)
	}

	if commit != "" {
		w.WriteHeader(http.StatusNoContent)

		return
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		allowFollower(r.Context(), host)
	}

	w.WriteHeader(http.StatusNoContent)
}

// listenHold is how long after a follower's last ask this speaker still counts as leading
// without a snapclient of it connected: a follower asks on every join and then on every
// leader watch tick (30 s), and its snapclient may take longer than that to connect, or not
// connect at all while the leader is in standby.
const listenHold = 45 * time.Second

// maxListenReservations bounds the pending reservations; a real group has a few followers.
const maxListenReservations = 16

// leadingFileMode is the leading marker's mode; it is empty, so only who may remove it matters.
const leadingFileMode = 0o600

// reserveLocked holds the leader role for token, or refuses past maxListenReservations.
// Anyone on the LAN may post a reservation, so what expired goes first. The caller holds
// listenMu.
func (s *Server) reserveLocked(token string) bool {
	if s.listenReservations == nil {
		s.listenReservations = make(map[string]time.Time)
	}

	now := time.Now()
	for old, until := range s.listenReservations {
		if now.After(until) {
			delete(s.listenReservations, old)
		}
	}

	if len(s.listenReservations) >= maxListenReservations {
		return false
	}

	s.listenReservations[token] = now.Add(listenReservationHold)

	return true
}

// noteListen records that the follower at from asked to listen now, and marks this speaker
// as leading in the settings directory, so that a restart still knows (see WatchLeader).
func (s *Server) noteListen(from netip.Addr) {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()

	s.noteListenLocked(from)
}

// noteListenLocked is noteListen for a caller that holds listenMu.
func (s *Server) noteListenLocked(from netip.Addr) {
	now := time.Now()
	s.lastListen.Store(now.UnixNano())

	if s.listenFrom == nil {
		s.listenFrom = make(map[netip.Addr]time.Time)
	}

	for addr, asked := range s.listenFrom {
		if now.Sub(asked) >= listenHold {
			delete(s.listenFrom, addr)
		}
	}

	s.listenFrom[from] = now

	if s.leadMarked.Load() {
		return
	}

	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	if s.leadMarked.Load() {
		return
	}

	s.leadMarked.Store(true)

	path := s.leadingPath()
	if path == "" {
		return
	}

	// A boolean, not a time: after a power cut the clock may read 2015 until NTP sets it.
	err := os.WriteFile(path, nil, leadingFileMode)
	if err != nil && s.log != nil {
		s.log.Warn("multiroom: leading marker not written", "err", err)
	}
}

// leadingPath is the marker that this speaker leads a group, "" without a settings dir.
func (s *Server) leadingPath() string {
	if s.homeDir == "" {
		return ""
	}

	return filepath.Join(s.homeDir, "multiroom-leading")
}

// leadingMarked reports whether the marker is there, and remembers that it is.
func (s *Server) leadingMarked() bool {
	path := s.leadingPath()
	if path == "" {
		return false
	}

	_, err := os.Stat(path)
	if err != nil {
		return false
	}

	s.leadMarked.Store(true)

	return true
}

// unmarkIdleLeading removes the leading marker unless a follower asked within listenHold.
// leadMarked drops before that check, so an ask that lands after it takes leadMu in
// noteListen and writes the marker again once this is done.
func (s *Server) unmarkIdleLeading() {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	s.leadMarked.Store(false)

	if time.Since(time.Unix(0, s.lastListen.Load())) < listenHold {
		s.leadMarked.Store(true)

		return
	}

	s.removeLeadingLocked()
}

// unmarkLeading removes the leading marker.
func (s *Server) unmarkLeading() {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	s.removeLeadingLocked()
}

// removeLeadingLocked removes the leading marker. The caller holds leadMu.
func (s *Server) removeLeadingLocked() {
	s.leadMarked.Store(false)

	path := s.leadingPath()
	if path == "" {
		return
	}

	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) && s.log != nil {
		s.log.Warn("multiroom: leading marker not removed", "err", err)
	}
}

// leads reports whether this speaker leads a group: a follower connected to its snapserver,
// or one that asked to listen less than listenHold ago from an address not in except.
func (s *Server) leads(ctx context.Context, except ...netip.Addr) bool {
	s.listenMu.Lock()
	reserved := false
	now := time.Now()

	for token, until := range s.listenReservations {
		if now.Before(until) {
			reserved = true
		} else {
			delete(s.listenReservations, token)
		}
	}

	for addr, asked := range s.listenFrom {
		if now.Sub(asked) >= listenHold {
			delete(s.listenFrom, addr)
		} else if !slices.Contains(except, addr) {
			reserved = true
		}
	}
	s.listenMu.Unlock()

	return reserved || multiroom.Leads(ctx, s.groupEnv())
}

// leadsBesides is leads for a follow of host. It leaves out one ask: that of host itself,
// when host is an address, not a name (a name may also stand for another speaker that
// follows this one), and the speaker there answers that it follows nobody (one that does
// not answer may still follow this one). Its ask is then left over from when it followed
// this one, up to listenHold ago. Counting it refused the invite of a speaker that had just
// stopped following this one with 409 (alpha.36, alpha.40).
func (s *Server) leadsBesides(ctx context.Context, host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return s.leads(ctx)
	}

	addr = addr.WithZone("").Unmap()
	if s.leads(ctx, addr) {
		return true
	}

	if !s.askedWithin(addr) {
		return false
	}

	leader, answered := peerRole(ctx, host)

	return !answered || leader != ""
}

// askedWithin reports whether the speaker at addr asked to listen less than listenHold ago.
func (s *Server) askedWithin(addr netip.Addr) bool {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()

	asked, found := s.listenFrom[addr]

	return found && time.Since(asked) < listenHold
}

// forgetListens drops the asks of this speaker's followers once it follows another: it
// takes no asks while it follows, so what is left would only refuse its next follow. The
// caller holds the role lock (JoinChecked runs it as joined).
func (s *Server) forgetListens() {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()

	clear(s.listenFrom)
	s.lastListen.Store(0)
}

// checkLeader runs one WatchLeader tick and returns the failure count for the next; see
// multiroom.Group.CheckLeader.
func (s *Server) checkLeader(ctx context.Context, fails int) int {
	return s.group.CheckLeader(ctx, s.groupEnv(), fails)
}
