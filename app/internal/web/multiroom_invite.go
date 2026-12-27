// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

// inviteTimeout bounds asking a peer to join this speaker's group.
const inviteTimeout = 20 * time.Second

// inviteHostOK is followHostOK plus an optional port.
var inviteHostOK = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,253}(:\d{1,5})?$`)

// inviteAddrs is every address an invite's target stands for: the literal, or each address
// its name resolves to. Each must be a peer's (peerNet.allowed): the invite is a POST made by
// this process, so this speaker's own loopback would pass every loopbackOnly check here,
// and once the invite is answered the stream port opens to these addresses. nil refuses
// the invite: localhost, a name that does not resolve, or any address outside the LAN.
func (s *Server) inviteAddrs(ctx context.Context, target string) []netip.Addr {
	host := target

	h, _, err := net.SplitHostPort(target)
	if err == nil {
		host = h
	}

	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return nil
	}

	addrs := []netip.Addr{}

	literal, err := netip.ParseAddr(host)
	if err == nil {
		addrs = append(addrs, literal)
	} else {
		addrs, err = s.inviteLookup(ctx, "ip", host)
		if err != nil {
			return nil
		}
	}

	if len(addrs) == 0 {
		return nil
	}

	for idx, addr := range addrs {
		addr = addr.WithZone("").Unmap()
		if !s.peerNet.allowed(net.IP(addr.AsSlice())) {
			return nil
		}

		addrs[idx] = addr
	}

	return addrs
}

// hostAllowed refuses this speaker's own loopback and every literal address that is not
// a peer's; a name passes, and the dial checks what it resolves to (dialControl).
func (pn *peerNet) hostAllowed(target string) bool {
	host := target

	h, _, err := net.SplitHostPort(target)
	if err == nil {
		host = h
	}

	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return false
	}

	ip := literalIP(host)

	return ip == nil || pn.allowed(ip)
}

// ownAddress reports whether ip is one of this host's non-loopback interface addresses.
// Loopback is peerNet.allowed's to refuse, so tests whose fake peers listen there can allow it.
func ownAddress(addr net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}

	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.Equal(addr) {
			return true
		}
	}

	return false
}

// postMultiroomInvite tells another speaker to follow this one.
//
// The browser cannot do this itself: a page served by this speaker asking another speaker's
// API is cross-origin, and both ends refuse that on purpose (see sameSpeakerOrigin). So the
// speaker the user is looking at makes the call, which is also the speaker whose address the
// other one needs.
// inviteLeader is the leader an invite names, its address and id; "" when this speaker
// does not know its own address. A speaker that follows another passes on its own leader,
// so the group stays one hop deep instead of chaining through this speaker. An unknown
// leader id is left out rather than filled with this speaker's. leads says the leader is
// this speaker.
func (s *Server) inviteLeader(ctx context.Context) (string, string, bool) {
	self := ""
	if s.selfAddress != nil {
		self = s.selfAddress(ctx)
	}

	leader, leaderID := s.Follow()
	if leader != "" {
		return leader, leaderID, false
	}

	if self == "" {
		return "", "", false
	}

	if s.backend != nil {
		info, err := s.backend.Info(ctx)
		if err == nil {
			leaderID = s.Identity(info.DeviceID)
		}
	}
	// This speaker is about to lead: its anchor starts now, while the invited speaker
	// switches over, so the membership call that follows rarely has to wait for it.
	if s.wantAnchor != nil {
		s.wantAnchor()
	}

	return self, leaderID, true
}

// inviteDial is the host[:port] to send an invite to: a .local name as the address it
// resolved to (inviteAddrs, through avahi), as the dial's own resolver asks the router's
// DNS, which does not know it; any other target as it is.
func inviteDial(target string, addr netip.Addr) string {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		host, port = target, ""
	}

	if !mdnsName(host) {
		return target
	}

	if port == "" {
		return addr.String()
	}

	return net.JoinHostPort(addr.String(), port)
}

func (s *Server) postMultiroomInvite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP string `json:"ip"`
	}

	err := decodeJSON(w, r, smallBody, &body)
	if err != nil {
		refuseBody(w, "invalid JSON body", err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), inviteTimeout)
	defer cancel()

	target := strings.TrimSpace(body.IP)
	// A port is allowed here and nowhere else: this address is dialled over HTTP by this
	// process, not pasted onto a command line, and a test speaker does not listen on 80.
	if !inviteHostOK.MatchString(target) {
		apiError(w, http.StatusBadRequest, "invalid ip")

		return
	}

	addrs := s.inviteAddrs(ctx, target)
	if addrs == nil {
		apiError(w, http.StatusBadRequest, "invalid ip")

		return
	}

	self, leaderID, leads := s.inviteLeader(ctx)
	if self == "" {
		apiError(w, http.StatusServiceUnavailable, "this speaker does not know its own address")

		return
	}

	invite := map[string]string{"host": self}
	if leaderID != "" {
		invite["id"] = leaderID
	}

	payload, _ := json.Marshal(invite) //nolint:errchkjson // a map of strings always marshals

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+inviteDial(target, addrs[0])+"/api/multiroom/follow", strings.NewReader(string(payload)))
	if err != nil {
		s.fail(w, "invite speaker failed", err)

		return
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := s.peerNet.invite.Do(req)
	if err != nil {
		s.fail(w, "invite speaker failed", err)

		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		apiError(w, http.StatusBadGateway, fmt.Sprintf("%s answered %s", target, resp.Status))

		return
	}
	// A follower sent the speaker to its own leader, which took its ask: this one leads
	// nobody, and counting the speaker as its listener made it refuse a follow of its own
	// with "leads a group" for listenHold.
	if leads {
		s.leadInvited(r.Context(), addrs)
	}

	writeJSON(w, http.StatusOK, map[string]string{"invited": target, followingKey: self})
}

// leadInvited counts the speaker that took this leader's invite as following from now on,
// not from when the firewall rules are in, and opens the stream port to it at the
// addresses checked before the invite: the name is not looked up again. It dials after its
// answer, and snapclient retries until the address is in.
func (s *Server) leadInvited(ctx context.Context, addrs []netip.Addr) {
	for _, addr := range addrs {
		s.noteListen(addr)
	}

	for _, addr := range addrs {
		s.allowFollower(ctx, addr.String())
	}
}
