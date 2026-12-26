// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// leaderKeys are what a grouped follower forwards to its leader: the transport.
// Volume stays per room and a preset leaves the group, as stock's slave does.
func leaderKeys() []string {
	return []string{"PLAY", "PAUSE", "PLAY_PAUSE", "STOP", "NEXT_TRACK", "PREV_TRACK"}
}

// keyPower is the power key, which a pair's half forwards from standby as a wake.
const keyPower = "POWER"

// errNotFollowing is a key forwarded while this speaker follows no leader.
var errNotFollowing = errors.New("not following a leader")

// forwardKeyTimeout bounds a forwarded key: the button loop waits for it, and an
// unreachable leader must fall back to the local key quickly.
const forwardKeyTimeout = 1500 * time.Millisecond

// pairKeys are forwarded as well when the speaker is half of a stereo pair: the
// pair is one speaker, so power and presets act on both halves through the leader.
func pairKeys() []string {
	return []string{"POWER", "PRESET_1", "PRESET_2", "PRESET_3", "PRESET_4", "PRESET_5", "PRESET_6"}
}

// Paired reports whether this speaker plays one channel of a stereo pair. The channel
// setting is the pair's only per-speaker state (ADR 0107); the group is multiroom's.
func (s *Server) Paired() bool {
	if s.settings == nil {
		return false
	}

	c := s.settings.Get().Channel

	return c == channelLeft || c == channelRight
}

// keyAllowed reports whether key may travel between the halves of this group.
func (s *Server) keyAllowed(key string) bool {
	return slices.Contains(leaderKeys(), key) || slices.Contains(pairKeys(), key) && s.Paired()
}

// ForwardsKey reports whether a follower forwards key, pressed in standby or not, to its
// leader. In standby only half of a pair does, its power and presets, while it follows:
// woken alone, it played a source of its own on one side, out of step with the pair, and
// stayed so when the leader came on.
//
//nolint:revive // flag-parameter: standby is the state the key was pressed in
func (s *Server) ForwardsKey(key string, standby bool) bool {
	if !standby {
		return s.keyAllowed(key)
	}

	return s.Paired() && slices.Contains(pairKeys(), key) && s.following()
}

// postKey applies a transport key a follower forwarded. POST /api/key {"key":"NEXT_TRACK"}.
// With wake, POWER only switches on a speaker in standby: half of a pair pressed it in
// standby, and a leader that already plays, which that half has not joined yet, stays on.
func (s *Server) postKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key  string `json:"key"`
		Wake bool   `json:"wake"`
	}

	err := decodeJSON(w, r, maxRequestBody, &body)
	if err != nil || !s.keyAllowed(body.Key) {
		refuseBody(w, "transport key required (power and presets only in a stereo pair)", err)

		return
	}

	// A wake for a speaker that already plays presses nothing.
	awake := body.Wake && body.Key == keyPower && !s.inStandby(r.Context())

	skipped, err := s.skipPodcast(r.Context(), body.Key)
	if !skipped && !awake {
		err = s.backend.Key(r.Context(), body.Key)
	}

	if err != nil {
		s.fail(w, "key failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"key": body.Key})
}

// ForwardKey sends a transport key to the leader this speaker follows. An error means
// there is no leader or it did not take the key, and the caller acts locally. Power from
// standby goes as a wake (postKey); this half joins the leader at the next WatchLeaderPower
// tick.
//
//nolint:revive // flag-parameter: standby is the state the key was pressed in
func (s *Server) ForwardKey(ctx context.Context, key string, standby bool) error {
	host, _ := s.Follow()
	if host == "" {
		return errNotFollowing
	}

	ctx, cancel := context.WithTimeout(ctx, forwardKeyTimeout)
	defer cancel()

	payload := map[string]any{"key": key}
	if key == keyPower && standby {
		payload["wake"] = true
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("key body: %w", err)
	}

	u := url.URL{Scheme: "http", Host: host, Path: "/api/key"}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("key request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := s.peerNet.client.Do(req)
	if err != nil {
		return fmt.Errorf("forward key: %w", err)
	}

	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &peerAnswerError{request: "leader " + host, status: resp.Status}
	}

	return nil
}
