// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/settings"
)

// A stereo pair is one room, and an alarm wakes its own room (ADR 0147). Set on the pair's
// leader it rings there and the other half joins (matchLeader); set on the other half it
// rings on the leader as well, or that half played it alone, on one side.

// alarmRingTimeout bounds handing an alarm to the pair's leader, which starts it as its own
// in up to alarmStartTimeout.
const alarmRingTimeout = alarmStartTimeout + 3*time.Second

// alarmAskTimeout bounds asking the leader whether it rings, after its answer got lost.
const alarmAskTimeout = 3 * time.Second

// pairAlarmID marks an alarm the other half handed over, so that no alarm of this speaker's
// own with the same id ends it.
const pairAlarmID = "pair:"

// errAlarmNotStarted is an alarm that did not start; the speaker logged why.
var errAlarmNotStarted = errors.New("the alarm did not start")

// ringAlarm starts alarm: on the pair's leader when this speaker is the half that follows it,
// which this half then joins as it joins the leader's own alarm. A leader that refuses it, or
// that does not listen, leaves the alarm to this half. When the leader's answer is lost, the
// half asks whether it rings before it rings too: two alarms out of step on one pair is
// worse than one a little late.
func (s *Server) ringAlarm(ctx context.Context, alarm *settings.WakeAlarm) (bool, bool) {
	if !s.Paired() || !s.following() {
		return s.startAlarm(ctx, alarm)
	}

	played, err := s.ringOnLeader(ctx, alarm)

	var refused *peerAnswerError

	switch {
	case err == nil:
		s.log.Info("alarm: rings on the pair's leader", "time", alarm.Time, "slot", alarm.Slot)

		return true, played
	case errors.As(err, &refused) || errors.Is(err, syscall.ECONNREFUSED):
		s.log.Warn("alarm: the pair's leader did not take it; it rings here", "err", err)
	case s.leaderRings(ctx):
		s.log.Info("alarm: the pair's leader rings it; its answer got lost", "err", err)

		return true, true
	default:
		s.log.Warn("alarm: the pair's leader did not answer; it rings here", "err", err)
	}

	return s.startAlarm(ctx, alarm)
}

// leaderURL is the address of path on the leader this speaker follows.
func (s *Server) leaderURL(path string) string {
	return "http://" + net.JoinHostPort(s.followedHost(), s.downstreamPort()) + path
}

// leaderRings reports whether the leader this speaker follows says an alarm rings there.
func (s *Server) leaderRings(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, alarmAskTimeout)
	defer cancel()

	playing, ok := s.peerNow(ctx, s.followedHost())

	return ok && playing.Alarm
}

// ringOnLeader hands alarm to the leader this half follows and says whether it played
// something there, as startAlarm does. A *peerAnswerError is the leader refusing it.
func (s *Server) ringOnLeader(ctx context.Context, alarm *settings.WakeAlarm) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, alarmRingTimeout)
	defer cancel()

	body, err := json.Marshal(alarm)
	if err != nil {
		return false, fmt.Errorf("alarm body: %w", err)
	}

	target := s.leaderURL("/api/alarms/ring")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("alarm request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := s.peerNet.invite.Do(req)
	if err != nil {
		return false, fmt.Errorf("hand the alarm to the leader: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return false, &peerAnswerError{request: "POST " + target, status: resp.Status}
	}

	// The leader took it; an answer that does not read says nothing against that.
	answer := struct {
		Played bool `json:"played"`
	}{Played: true}

	_ = json.NewDecoder(io.LimitReader(resp.Body, smallBody)).Decode(&answer)

	return answer.Played, nil
}

// dismissOnLeader ends, on the pair's leader, the alarm id this half handed it, if it rings
// there: the owner switched it off or deleted it here.
func (s *Server) dismissOnLeader(ctx context.Context, id string) {
	if !s.Paired() || !s.following() {
		return
	}

	target := s.leaderURL("/api/alarms/ring/" + url.PathEscape(id))
	ctx = context.WithoutCancel(ctx)

	safego.Go("alarm.dismissOnLeader", func() {
		askCtx, cancel := context.WithTimeout(ctx, peerTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(askCtx, http.MethodDelete, target, http.NoBody)
		if err != nil {
			return
		}

		resp, err := s.peerNet.invite.Do(req)
		if err != nil {
			s.log.Warn("alarm: could not end it on the pair's leader", "err", err)

			return
		}

		_ = resp.Body.Close()
	})
}

// fromFollower reports whether r comes from a speaker that follows this one: this speaker's
// snapserver has a client connected from r's address.
func (s *Server) fromFollower(r *http.Request) bool {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || s.multiroom == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(r.Context(), followerPeersTimeout)
	defer cancel()

	status, err := s.multiroom.GetStatus(ctx)
	if err != nil {
		return false
	}

	for _, group := range status.Groups {
		for _, client := range group.Clients {
			ip, ipErr := netip.ParseAddr(client.Host.IP)
			if client.Connected && client.ID != s.snapclientID && ipErr == nil &&
				ip.Unmap() == from.Addr().WithZone("").Unmap() {
				return true
			}
		}
	}

	return false
}

// pairAlarmFrom reports whether r is the other half of this stereo pair, which this speaker
// leads.
func (s *Server) pairAlarmFrom(r *http.Request) bool {
	return s.Paired() && !s.following() && s.fromFollower(r)
}

// postAlarmRing rings an alarm the other half of this stereo pair handed over: POST
// /api/alarms/ring with the alarm, as that half stores it. Its preset is this speaker's,
// as the pair's preset keys are. Anyone but that half is refused.
func (s *Server) postAlarmRing(w http.ResponseWriter, r *http.Request) {
	var alarm settings.WakeAlarm

	err := decodeJSON(w, r, favoriteMaxBytes, &alarm)
	if err == nil {
		err = checkWakeAlarm(&alarm)
	}

	if err != nil || !s.pairAlarmFrom(r) {
		refuseBody(w, "an alarm from the other half of this stereo pair required", err)

		return
	}

	alarm.ID = pairAlarmID + alarm.ID

	// The alarm outlives the request; standby or dismissing ends it.
	started, played := s.startAlarm(context.WithoutCancel(r.Context()), &alarm)
	if !started {
		s.fail(w, "alarm from the other half", errAlarmNotStarted)

		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"played": played})
}

// deleteAlarmRing ends the alarm id the other half of this stereo pair handed over, if it
// rings: DELETE /api/alarms/ring/{id}, once the owner switched it off or deleted it there.
func (s *Server) deleteAlarmRing(w http.ResponseWriter, r *http.Request) {
	if !s.pairAlarmFrom(r) {
		refuseBody(w, "only the other half of this stereo pair ends its alarm here", nil)

		return
	}

	s.dismissAlarmID(r.Context(), pairAlarmID+r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}
