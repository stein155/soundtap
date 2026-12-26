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
	"net/http"
	"net/url"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
)

// A stereo pair is one room, and an alarm wakes its own room (ADR 0147). Set on the pair's
// leader it rings there and the other half joins (matchLeader); set on the other half it
// rings on the leader as well, or that half played it alone, on one side.

// alarmRingTimeout bounds handing an alarm to the pair's leader, which starts it as its own
// in up to alarmStartTimeout.
const alarmRingTimeout = alarmStartTimeout + 3*time.Second

// pairAlarmID marks an alarm the other half handed over, so that no alarm of this speaker's
// own with the same id ends it.
const pairAlarmID = "pair:"

// errAlarmNotStarted is an alarm that did not start; the speaker logged why.
var errAlarmNotStarted = errors.New("the alarm did not start")

// ringAlarm starts alarm: on the pair's leader when this speaker is the half that follows it,
// which this half then joins as it joins the leader's own alarm. A leader that does not take
// it leaves the alarm to this half.
func (s *Server) ringAlarm(ctx context.Context, alarm *settings.WakeAlarm) (bool, bool) {
	if s.Paired() && s.following() {
		played, err := s.ringOnLeader(ctx, alarm)
		if err == nil {
			s.log.Info("alarm: rings on the pair's leader", "time", alarm.Time, "slot", alarm.Slot)

			return true, played
		}

		s.log.Warn("alarm: the pair's leader did not take it; it rings here", "err", err)
	}

	return s.startAlarm(ctx, alarm)
}

// ringOnLeader hands alarm to the leader this half follows and says whether it played
// something there, as startAlarm does.
func (s *Server) ringOnLeader(ctx context.Context, alarm *settings.WakeAlarm) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, alarmRingTimeout)
	defer cancel()

	body, err := json.Marshal(alarm)
	if err != nil {
		return false, fmt.Errorf("alarm body: %w", err)
	}

	leader := url.URL{Scheme: "http", Host: s.followedHost(), Path: "/api/alarms/ring"}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, leader.String(), bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("alarm request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := s.peerNet.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("hand the alarm to the leader: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, &peerAnswerError{request: "leader " + leader.Host, status: resp.Status}
	}

	var answer struct {
		Played bool `json:"played"`
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, smallBody)).Decode(&answer)
	if err != nil {
		return false, fmt.Errorf("the leader's answer: %w", err)
	}

	return answer.Played, nil
}

// postAlarmRing rings an alarm the other half of this stereo pair handed over: POST
// /api/alarms/ring with the alarm, as that half stores it. Its preset is this speaker's,
// as the pair's preset keys are. A speaker that is no half of a pair refuses it.
func (s *Server) postAlarmRing(w http.ResponseWriter, r *http.Request) {
	var alarm settings.WakeAlarm

	err := decodeJSON(w, r, favoriteMaxBytes, &alarm)
	if err == nil {
		err = checkWakeAlarm(&alarm)
	}

	if err != nil || !s.Paired() {
		refuseBody(w, "an alarm from the other half of a stereo pair required", err)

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
