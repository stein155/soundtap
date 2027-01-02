// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"regexp"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/snapcast"
	"github.com/stein155/soundtap/app/internal/snapcontrol"
)

// multiroomStatusTimeout bounds the reads behind GET /api/multiroom.
const multiroomStatusTimeout = 5 * time.Second

var snapcastIDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:#-]{0,127}$`)

func (s *Server) getMultiroom(w http.ResponseWriter, r *http.Request) {
	status, ok := s.multiroomStatus(w, r)
	if !ok {
		return
	}

	if s.multiroomActive != nil {
		s.multiroomActive(multiroom.HasListener(status, s.snapclientID, s.deviceIP))
	}

	rows := s.multiroomRows(status)
	if s.outputs != nil {
		rows = append(rows, s.outputs.Rows()...)
	}

	writeJSON(w, http.StatusOK, rows)
}

// multiroomRows is the list GET /api/multiroom gives for status.
func (s *Server) multiroomRows(status snapcast.Status) []multiroom.Client {
	names := map[string]string{}
	for _, dev := range s.knownDevices(new(Device)) {
		names[dev.ID] = dev.Name
	}

	name, volume := "", 0

	if s.settings != nil {
		current := s.settings.Get()
		name, volume = current.Name, current.Audio.Volume
	}

	rows := multiroom.Clients(status, s.snapclientID, names, name, volume, s.deviceIP)
	// The list is this speaker's own group; a follower names the leader whose list is
	// the group it plays in.
	leader, leaderID := s.Follow()
	multiroom.MarkLeader(rows, leader, leaderID)

	return rows
}

// snapcastRows is what the Snapcast control stand-in answers from: the same list.
func (s *Server) snapcastRows(ctx context.Context) ([]multiroom.Client, error) {
	status, err := s.multiroom.GetStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("multiroom status: %w", err)
	}

	return s.multiroomRows(status), nil
}

func (s *Server) putMultiroomVolume(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !snapcastIDRE.MatchString(deviceID) {
		s.badRequest(w, "invalid client id", nil)

		return
	}

	var body struct {
		Percent *int  `json:"percent"`
		Muted   *bool `json:"muted"`
	}

	err := decodeJSON(w, r, maxRequestBody, &body)
	if err != nil || body.Percent == nil || body.Muted == nil {
		s.badRequest(w, "percent and muted required", err)

		return
	}

	if *body.Percent < 0 || *body.Percent > 100 {
		s.badRequest(w, "percent must be 0..100", nil)

		return
	}

	level := snapcast.Volume{Percent: *body.Percent, Muted: *body.Muted}
	if s.isOutput(deviceID) {
		s.outputVolume(w, r, deviceID, level)

		return
	}

	if !s.multiroomWired(w) {
		return
	}

	volume, err := multiroom.SetVolume(r.Context(), s.groupEnv(), deviceID, level)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	writeJSON(w, http.StatusOK, volume)
}

func (s *Server) putMultiroomMembership(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !snapcastIDRE.MatchString(deviceID) {
		s.badRequest(w, "invalid client id", nil)

		return
	}

	var body struct {
		Member *bool `json:"member"`
	}

	err := decodeJSON(w, r, maxRequestBody, &body)
	if err != nil || body.Member == nil {
		s.badRequest(w, "member required", err)

		return
	}

	if s.isOutput(deviceID) {
		s.outputMember(w, r, deviceID, *body.Member)

		return
	}

	if !s.multiroomWired(w) {
		return
	}

	// A speaker taken out is gone for good: without the hold kept for a reconnect, SetMember's
	// own look switches the leader's delay and the tap off at once, as in 1.0.0.
	if !*body.Member {
		s.listenerLeft()
	}

	// A change the leader has received finishes even if the follower stops waiting: a half
	// written group would keep a follower that left.
	err = s.group.SetMember(context.WithoutCancel(r.Context()), s.groupEnv(), deviceID, *body.Member)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	if !*body.Member {
		s.forgetListen(r)
		s.releaseTakenOut(r, deviceID)
	}

	writeJSON(w, http.StatusOK, map[string]bool{memberKey: *body.Member})
}

// releaseTakenOut tells a SoundTap speaker that was just taken out of this speaker's group
// to stop following (the call to it runs in the background): it then leaves the group and goes to standby, as
// a follower that leaves by itself does. Taken out of the Snapcast group alone, it stayed on
// MULTIROOM, muted in a Snapcast group of its own and naming this speaker as its leader,
// until it left by itself (every model, 0.1.0-alpha.54, 2026-12-27). A follower's own leave
// (leaveLeaderGroup) comes from that follower and is not sent back; the release names this
// speaker as well (releasePeer), so a follower that already follows another leader keeps
// that follow either way. A Snapcast device of another kind has nothing to leave. A stereo
// pair's partner taken out this way leaves too: that take-out is explicit, unlike standby's.
//
// ponytail: "its own leave" is the request's address, so a take-out sent through the
// follower's own device proxy is not passed on; a header on leaveLeaderGroup would tell them
// apart if that route is ever used for it.
func (s *Server) releaseTakenOut(r *http.Request, name string) {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return
	}

	// As the take-out itself, the release does not end with a caller that stopped waiting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), followerPeersTimeout)
	defer cancel()

	status, err := s.multiroom.GetStatus(ctx)
	if err != nil {
		return
	}

	clientID, _ := multiroom.ClientIDFor(status, name)
	if base := s.takenOutPeer(status, clientID, from.Addr()); base != "" {
		env := s.groupEnv()
		env.FollowerPeers = func(context.Context) []string { return []string{base} }
		//nolint:contextcheck // the release runs on past this request, as standby's does
		s.group.ReleaseFollowers(env)
	}
}

// takenOutPeer is where the SoundTap speaker of clientID answers, "" for a client that is not
// one or that took itself out (its address is from's). Which clients count, and where they
// answer, as standby's release has it (followerPeersKnown).
func (s *Server) takenOutPeer(status snapcast.Status, clientID string, from netip.Addr) string {
	for _, group := range status.Groups {
		for _, client := range group.Clients {
			if client.ID != clientID || !client.Connected || client.ID == s.snapclientID {
				continue
			}

			ip, err := netip.ParseAddr(client.Host.IP)
			if err == nil && ip.WithZone("").Unmap() == from.WithZone("").Unmap() {
				return "" // its own leave
			}

			id := multiroom.DeviceIDFor(client.ID)
			if id == "" || (s.serial != "" && id == s.serial) {
				return ""
			}

			return s.followerAddress(id, client.Host.IP)
		}
	}

	return ""
}

// deleteMultiroomClient forgets another device that is gone: a Snapcast device
// (multiroom.Forget) or an output.
func (s *Server) deleteMultiroomClient(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	if !snapcastIDRE.MatchString(clientID) {
		s.badRequest(w, "invalid client id", nil)

		return
	}

	if s.isOutput(clientID) {
		s.forgetOutput(w, r, clientID)

		return
	}

	if !s.multiroomWired(w) {
		return
	}

	err := multiroom.Forget(r.Context(), s.groupEnv(), clientID)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	s.listenerLeft()
	w.WriteHeader(http.StatusNoContent)
}

// listenerLeft ends the hold on a gone listener (AudioHooks.MultiroomLeft): one taken out of
// the group, forgotten, or that left by itself (leaveLeaderGroup, standby's too) is gone for
// good, so the leader's delay and the tap need not wait for it.
func (s *Server) listenerLeft() {
	if s.multiroomLeft != nil {
		s.multiroomLeft()
	}
}

// serveOthers makes this speaker findable and reachable for other Snapcast devices while it
// plays along with any other device, a listener or an output of another kind, or keeps a
// device the owner added (multiroom.Env.Serve, every watch tick): its _snapcast._tcp
// announcement, and the stream port opened to the LAN. When that ends the announcement goes
// at once and the port closes when its firewall entry runs out.
//
//nolint:revive // flag-parameter: leads is the group's state, passed through as data
func (s *Server) serveOthers(ctx context.Context, leads bool) {
	leads = leads || s.outputsActive()

	s.mdnsMu.Lock()
	announcer, _ := s.mdns.(interface{ SetSnapcast(on bool) })
	s.mdnsMu.Unlock()

	if announcer != nil {
		announcer.SetSnapcast(leads)
	}

	if leads {
		multiroom.OpenStream(ctx)
	}

	s.serveControl(ctx, leads)
}

// serveControl runs the read-only Snapcast control stand-in on this speaker's IPv4 address
// while it leads, for the Snapcast app, which shows its play button only while it holds a
// control connection (package snapcontrol). The address is read when it starts; a new one
// stops it (AddressChanged), and the next tick starts it there.
//
//nolint:revive // flag-parameter: leads is the group's state, passed through as data
func (s *Server) serveControl(ctx context.Context, leads bool) {
	if s.snapControl == nil {
		return
	}

	if !leads {
		s.snapControl.Stop()

		return
	}

	if s.snapControl.Listening() || s.selfAddress == nil {
		return
	}

	addr, err := netip.ParseAddr(s.selfAddress(ctx))
	if err != nil || !addr.Is4() {
		return
	}

	// Tried again every tick; logged once until it works.
	//nolint:contextcheck // the stand-in answers on its own until Stop, past this tick
	err = s.snapControl.Start(net.JoinHostPort(addr.String(), snapcontrol.Port))
	if err != nil && err.Error() != s.snapControlErr {
		s.log.Warn("snapcast control stand-in", "err", err)
	}

	s.snapControlErr = ""
	if err != nil {
		s.snapControlErr = err.Error()
	}
}

// AddressChanged tells the server this speaker has a new address (a new DHCP lease). The
// Snapcast control stand-in listened on the old one, where nobody reaches it any more, while
// the app finds the speaker at the new one: it stops, and the next watch tick starts it again
// at the new address if the speaker still leads.
func (s *Server) AddressChanged() {
	if s.snapControl != nil {
		s.snapControl.Stop()
	}
}

// failMultiroom answers a failed multiroom.SetVolume, Group.SetMember or multiroom.Forget.
func (s *Server) failMultiroom(w http.ResponseWriter, r *http.Request, err error) {
	var failed *multiroom.JoinError
	switch {
	case s.clientGone(w, r, "multiroom failed", err):
		// Answered and logged there.
	case errors.Is(err, multiroom.ErrNoLocal):
		apiError(w, http.StatusConflict, multiroom.ErrNoLocal.Error())
	case errors.Is(err, multiroom.ErrNoClient):
		apiError(w, http.StatusNotFound, multiroom.ErrNoClient.Error())
	case errors.Is(err, multiroom.ErrRemoveLocal):
		s.badRequest(w, multiroom.ErrRemoveLocal.Error(), nil)
	case errors.Is(err, multiroom.ErrClientConnected):
		apiError(w, http.StatusConflict, multiroom.ErrClientConnected.Error())
	case errors.Is(err, multiroom.ErrForgetSpeaker):
		apiError(w, http.StatusConflict, multiroom.ErrForgetSpeaker.Error())
	case errors.As(err, &failed):
		s.fail(w, failed.Step.Error(), failed.Err)
	default:
		if status, own := outputError(err); own {
			apiError(w, status, err.Error())

			return
		}

		s.fail(w, "multiroom failed", err)
	}
}

// multiroomActivePath is the marker that keeps the multiroom tap on across a restart.
func (s *Server) multiroomActivePath() string {
	if s.homeDir == "" {
		return ""
	}

	return filepath.Join(s.homeDir, "multiroom-enabled")
}

// clientGone reports whether err is r's own cancellation, its client having hung up (a page
// reloaded, a peer's or a probe's own timeout), and then logs it at debug level only: the
// speaker did not fail, and a WARN per boot for it hid the ones that count. Its own
// timeouts end in DeadlineExceeded and still go to fail.
func (s *Server) clientGone(w http.ResponseWriter, r *http.Request, msg string, err error) bool {
	if !errors.Is(err, context.Canceled) || r.Context().Err() == nil {
		return false
	}

	s.log.Debug(msg+": the client went away", "err", err.Error())
	apiError(w, http.StatusServiceUnavailable, msg) // nobody reads it

	return true
}

// multiroomWired answers 503 when this speaker has no snapserver.
func (s *Server) multiroomWired(w http.ResponseWriter) bool {
	if s.multiroom == nil {
		apiError(w, http.StatusServiceUnavailable, "multiroom unavailable")

		return false
	}

	return true
}

func (s *Server) multiroomStatus(w http.ResponseWriter, r *http.Request) (snapcast.Status, bool) {
	if !s.multiroomWired(w) {
		return snapcast.Status{}, false
	}

	ctx, cancel := context.WithTimeout(r.Context(), multiroomStatusTimeout)
	defer cancel()

	status, err := s.multiroom.GetStatus(ctx)
	if err != nil {
		if !s.clientGone(w, r, "multiroom status failed", err) {
			s.fail(w, "multiroom status failed", err)
		}

		return snapcast.Status{}, false
	}

	return status, true
}

// multiroomStandbyEvery thins WatchMultiroom out in standby: every 15 s at the 3 s tick.
const multiroomStandbyEvery = 5

// WatchMultiroom keeps the tap and the DAC delay in step with Snapcast. A follower can join
// from its own page, which this speaker never hears about through its API, and with the tap
// off while nobody listens a solo speaker no longer pays snapserver to encode its audio.
func (s *Server) WatchMultiroom(ctx context.Context, every time.Duration) {
	if s.multiroom == nil || s.multiroomActive == nil {
		return
	}

	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for tick := 0; ; tick++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		// In standby nothing plays to share: snapserver is asked on every
		// multiroomStandbyEvery-th tick only, and again on the first tick after waking.
		if tick%multiroomStandbyEvery != 0 && s.inStandby(ctx) {
			continue
		}

		multiroom.SyncListeners(ctx, s.groupEnv())
	}
}

// WatchNewcomers mutes, at once, every Snapcast device that connects and that nobody added
// (multiroom.MuteNewcomers), on snapserver's own notice (snapcast.Client.Watch) rather than a
// WatchMultiroom tick later. It returns when ctx ends, or at once without a snapserver.
func (s *Server) WatchNewcomers(ctx context.Context) {
	watcher, ok := s.multiroom.(interface {
		Watch(ctx context.Context, onJoin func())
	})
	if !ok {
		return
	}

	watcher.Watch(ctx, func() {
		env := s.groupEnv()
		multiroom.MuteNewcomers(ctx, &env)
	})
}

// standbySource is the source name of a speaker that is off.
const standbySource = "STANDBY"
