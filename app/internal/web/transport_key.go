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
	"slices"
	"strings"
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

// leaderNowAskTimeout bounds asking the leader whether it plays before a wake: half of
// forwardKeyTimeout, which the key itself shares.
const leaderNowAskTimeout = forwardKeyTimeout / 2

// storeKeyTimeout bounds a preset store on the leader: it writes the presets to flash
// before it answers.
const storeKeyTimeout = 5 * time.Second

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

// StoresOnLeader reports whether a preset held on this speaker stores on its leader: half
// of a stereo pair that follows one, whose leader plays what the pair plays.
func (s *Server) StoresOnLeader() bool { return s.Paired() && s.following() }

// keyBody is the body of POST /api/key and POST /api/key/store.
type keyBody struct {
	Key  string `json:"key"`
	Wake bool   `json:"wake,omitempty"`
}

// keyAnswer is the answer of POST /api/key, and of POST /api/key/store with Stored.
type keyAnswer struct {
	Key    string `json:"key"`
	Stored *bool  `json:"stored,omitempty"`
}

// presetStorer is a backend that stores what plays on a preset key, as a held key does
// (speakerstate.Speaker.StoreCurrentAsPreset).
type presetStorer interface {
	StoreCurrentAsPreset(key string) (bool, error)
}

// postKey applies a transport key a follower forwarded. POST /api/key {"key":"NEXT_TRACK"}.
// With wake, POWER only switches on a speaker in standby: half of a pair pressed it in
// standby, and a leader that already plays, which that half has not joined yet, stays on.
func (s *Server) postKey(w http.ResponseWriter, r *http.Request) {
	var body keyBody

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

	writeJSON(w, http.StatusOK, keyAnswer{Key: body.Key})
}

// postKeyStore stores what plays on a preset key held on the other half of this stereo
// pair, and presses nothing. POST /api/key/store {"key":"PRESET_3"}. stored is false when
// nothing that plays can be stored: the partner then plays the preset, as a held key does
// here. A route of its own, so a leader from before it answers 404 instead of pressing.
func (s *Server) postKeyStore(w http.ResponseWriter, r *http.Request) {
	var body keyBody

	err := decodeJSON(w, r, maxRequestBody, &body)
	storer, ok := s.backend.(presetStorer)

	if err != nil || !ok || !strings.HasPrefix(body.Key, "PRESET_") || !s.keyAllowed(body.Key) {
		refuseBody(w, "preset key required, only in a stereo pair", err)

		return
	}

	key := body.Key

	stored, err := storer.StoreCurrentAsPreset(key)
	if err != nil {
		s.fail(w, "store failed", err)

		return
	}

	writeJSON(w, http.StatusOK, keyAnswer{Key: key, Stored: &stored})
}

// ForwardKey sends a transport key to the leader this speaker follows. An error means
// there is no leader or it did not take the key, and the caller acts locally. Power from
// standby goes as a wake (postKey); this half joins the leader at the next WatchLeaderPower
// tick.
func (s *Server) ForwardKey(ctx context.Context, key string, standby bool) error {
	ctx, cancel := context.WithTimeout(ctx, forwardKeyTimeout)
	defer cancel()

	wake := key == keyPower && standby
	// A leader from before the wake (0.1.0-alpha.52 and older) presses power whatever the
	// body says, so one that plays is left alone here as well.
	if wake && s.leaderPlays(ctx) {
		return nil
	}

	return s.leaderKey(ctx, "/api/key", &keyBody{Key: key, Wake: wake}, nil)
}

// leaderPlays reports whether the leader this speaker follows says it is not in standby,
// within leaderNowAskTimeout, so the key itself still has the rest of its time.
func (s *Server) leaderPlays(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, leaderNowAskTimeout)
	defer cancel()

	playing, ok := s.peerNow(ctx, s.followedHost())

	return ok && playing.Source != standbySource
}

// StoreOnLeader has the leader of this half of a stereo pair store what the pair plays on
// the preset key, as a key held there does (StoresOnLeader). stored is false when nothing
// that plays can be stored; an error when the leader did not answer it, a leader from
// before such stores included.
func (s *Server) StoreOnLeader(ctx context.Context, key string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, storeKeyTimeout)
	defer cancel()

	var answer keyAnswer

	err := s.leaderKey(ctx, "/api/key/store", &keyBody{Key: key}, &answer)
	if err != nil {
		return false, err
	}

	stored := answer.Stored != nil && *answer.Stored
	if stored {
		s.forgetLeaderPresets()
	}

	return stored, nil
}

// leaderKey posts payload to path on the leader, and decodes its answer into answer when
// that is not nil.
func (s *Server) leaderKey(ctx context.Context, path string, payload *keyBody, answer *keyAnswer) error {
	host, _ := s.Follow()
	if host == "" {
		return errNotFollowing
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("key body: %w", err)
	}

	u := url.URL{Scheme: "http", Host: host, Path: path}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("key request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := s.peerNet.client.Do(req)
	if err != nil {
		return fmt.Errorf("forward key: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return &peerAnswerError{request: "leader " + host, status: resp.Status}
	}

	if answer == nil {
		return nil
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, tinyBody)).Decode(answer)
	if err != nil {
		return fmt.Errorf("key answer: %w", err)
	}

	return nil
}
