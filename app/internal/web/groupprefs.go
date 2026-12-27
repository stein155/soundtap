// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/settings"
)

// followerPeersTimeout bounds asking the group for its followers.
const followerPeersTimeout = 3 * time.Second

// What a leader does for the speakers following it lives in multiroom (followers.go);
// here are the calls to the followers' own APIs that it makes through Env.

// volumeSyncHeader marks a volume change that a leader forwarded. The follower applies
// it and goes no further. Without it, two speakers that both believe they lead -- a
// moment that exists during every regrouping -- would bounce one knob turn between
// them for as long as both stay up.
const volumeSyncHeader = "X-SoundTap-Volume-Sync"

// peerAnswerError is a peer speaker that answered a request with an error status.
type peerAnswerError struct {
	request, status string
}

func (e *peerAnswerError) Error() string { return e.request + " answered " + e.status }

// multiroomPrefsView is the API shape of the group preferences. The stored field is the
// inverse of keepGroups (see settings.Multiroom); the UI never sees that.
func multiroomPrefsView(m settings.Multiroom) map[string]bool {
	return map[string]bool{"keepGroups": m.KeepGroups(), "syncVolume": m.SyncVolume}
}

// volumeSyncWanted reports whether a volume request on this speaker should be passed on
// to its followers: the request is the group control (its body says "group": true; a
// per-room slider never does), the user asked for volume sync (or this speaker is half of a
// stereo pair, and then only its partner moves: syncEnv), the request is not itself a
// forwarded one, and this speaker has a snapserver to have followers on at all. Spotify sees
// a stereo pair's leader as the one speaker, so the Spotify app's slider (source) is the
// pair's group control. Whether anyone actually follows is asked later, off the request path.
func (s *Server) volumeSyncWanted(r *http.Request, group bool, source string) bool {
	group = group || source == sourceSpotify && s.Paired()

	return group && s.settings != nil && (s.settings.Get().Multiroom.SyncVolume || s.Paired()) &&
		r.Header.Get(volumeSyncHeader) == "" && s.multiroom != nil
}

// syncEnv is the group's Env for a group volume step: every follower with volume sync on,
// else all but the ones known to play both channels, so a stereo pair's partner moves
// (volumeSyncWanted).
func (s *Server) syncEnv() multiroom.Env {
	env := s.groupEnv()
	if !s.settings.Get().Multiroom.SyncVolume {
		env.FollowerPeers = s.followersOfSide(false)
	}

	return env
}

// following reports whether this speaker plays another speaker's stream. A follower has
// no followers of its own worth acting for: its own snapserver is idle.
func (s *Server) following() bool { return s.followedHost() != "" }

// followedHost is the address of the speaker this one follows, or "".
func (s *Server) followedHost() string {
	host, _ := s.Follow()

	return host
}

// followerPeers returns the API base URL of every speaker connected to this speaker's
// snapserver. A client that is not a SoundTap speaker (no device id) and this speaker's own
// client are left out. A speaker that itself follows another reports none.
func (s *Server) followerPeers(ctx context.Context) []string {
	peers, _ := s.followerPeersKnown(ctx)

	return peers
}

// followerPeersKnown is followerPeers, and false when snapserver could not say who follows.
func (s *Server) followerPeersKnown(ctx context.Context) ([]string, bool) {
	if s.multiroom == nil || s.following() {
		return nil, true
	}

	ctx, cancel := context.WithTimeout(ctx, followerPeersTimeout)
	defer cancel()

	status, err := s.multiroom.GetStatus(ctx)
	if err != nil {
		s.log.Info("followers unknown", "err", err)

		return nil, false
	}

	var peers []string

	seen := map[string]bool{}

	for _, group := range status.Groups {
		for _, client := range group.Clients {
			if !client.Connected || client.ID == s.snapclientID {
				continue
			}

			id := multiroom.DeviceIDFor(client.ID)
			if id == "" || (s.serial != "" && id == s.serial) {
				continue
			}

			if base := s.followerAddress(id, client.Host.IP); base != "" && !seen[base] {
				seen[base] = true
				peers = append(peers, base)
			}
		}
	}

	return peers, true
}

// sideFor is how long a follower's answer about its channel is kept. This speaker's own
// channel changing, as pairing and unpairing do, forgets them all (forgetSides).
const sideFor = 10 * time.Minute

// sideAskTimeout bounds asking a follower its channel, so a dead one holds up nobody's step.
const sideAskTimeout = time.Second

// peerSide is a follower's answer: whether it plays one channel of a stereo pair, and when
// it said so.
type peerSide struct {
	paired bool
	at     time.Time
}

// followersOfSide is followerPeers narrowed to the followers known to play both channels
// (plain), or to every other one: the stereo pair's partner, and any that does not say,
// which so stays with the pair whatever its answer.
func (s *Server) followersOfSide(plain bool) func(context.Context) []string {
	return func(ctx context.Context) []string {
		peers := s.followerPeers(ctx)
		sides := s.peerSides(ctx, peers)

		return slices.DeleteFunc(peers, func(base string) bool {
			paired, known := sides[base]

			return (known && !paired) != plain
		})
	}
}

// peerSides is what each of peers said about playing one channel of a stereo pair, asked
// again after sideFor; one that did not answer is missing.
func (s *Server) peerSides(ctx context.Context, peers []string) map[string]bool {
	now := time.Now()

	var (
		ask []string
		wg  sync.WaitGroup
	)

	s.sidesMu.Lock()
	for _, base := range peers {
		if side, ok := s.sides[base]; !ok || now.Sub(side.at) >= sideFor {
			ask = append(ask, base)
		}
	}
	s.sidesMu.Unlock()

	for _, base := range ask {
		wg.Add(1)
		safego.Go("multiroom.peerSide", func() {
			defer wg.Done()

			askCtx, cancel := context.WithTimeout(ctx, sideAskTimeout)
			defer cancel()

			paired, err := s.peerNet.paired(askCtx, base)
			if err != nil {
				return
			}

			s.sidesMu.Lock()
			if s.sides == nil {
				s.sides = map[string]peerSide{}
			}

			s.sides[base] = peerSide{paired: paired, at: now}
			s.sidesMu.Unlock()
		})
	}

	wg.Wait()

	sides := map[string]bool{}

	s.sidesMu.Lock()
	defer s.sidesMu.Unlock()

	for _, base := range peers {
		if side, ok := s.sides[base]; ok {
			sides[base] = side.paired
		}
	}

	return sides
}

// forgetSides drops every follower's answer about its channel: this speaker's own changed.
func (s *Server) forgetSides() {
	s.sidesMu.Lock()
	clear(s.sides)
	s.sidesMu.Unlock()
}

// paired reports whether the speaker at base plays one channel of a stereo pair.
func (pn *peerNet) paired(ctx context.Context, base string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/channel", http.NoBody)
	if err != nil {
		return false, fmt.Errorf("GET channel request: %w", err)
	}

	resp, err := pn.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("GET channel: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return false, nil // a SoundTap from before stereo pairs
	}

	var side struct {
		Channel string `json:"channel"`
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, smallBody)).Decode(&side)
	if resp.StatusCode != http.StatusOK || err != nil {
		return false, &peerAnswerError{request: "GET channel", status: resp.Status}
	}

	return side.Channel == channelLeft || side.Channel == channelRight, nil
}

// followerAddress is the API base URL of follower id, whose snapclient connected from ip:
// discovery's address when it has one, else ip on the port every speaker answers on. A
// follower missing from discovery (a stale or departed entry) used to be skipped without
// a word, so a leader's standby left it following.
func (s *Server) followerAddress(id, ip string) string {
	if base := s.peerAddress(id); base != "" {
		return base
	}

	addr := literalIP(ip)
	if addr == nil || !s.peerNet.allowed(addr) {
		return ""
	}

	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(addr.String(), s.downstreamPort())}).String()
}

// stepVolume sets one follower delta further than from, clamped 0..100, and returns
// the unclamped level. Without a known from it reads the follower's volume first.
//
//nolint:revive // flag-parameter: the signature is multiroom.Env's StepPeerVolume
func (pn *peerNet) stepVolume(ctx context.Context, base string, delta, from int, known bool) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()

	if !known {
		cur, _, err := pn.volume(ctx, base)
		if err != nil {
			return 0, err
		}

		from = cur
	}

	want := from + delta

	next := min(max(want, 0), maxVolume)
	if next == min(max(from, 0), maxVolume) {
		return want, nil
	}

	return want, pn.post(ctx, base, "/api/volume", map[string]int{"volume": next}, forwardedVolume())
}

// volume reads one follower's volume and whether it is muted.
func (pn *peerNet) volume(ctx context.Context, base string) (int, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/volume", http.NoBody)
	if err != nil {
		return 0, false, fmt.Errorf("GET volume request: %w", err)
	}

	resp, err := pn.client.Do(req)
	if err != nil {
		return 0, false, fmt.Errorf("GET volume: %w", err)
	}

	var cur struct {
		Volume *int `json:"volume"`
		Muted  bool `json:"muted"`
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, smallBody)).Decode(&cur)
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, false, &peerAnswerError{request: "GET volume", status: resp.Status}
	}

	if err != nil || cur.Volume == nil {
		return 0, false, fmt.Errorf("GET volume: unreadable answer: %w", err)
	}

	return *cur.Volume, cur.Muted, nil
}

// releasePeer tells one follower to stop following: it goes back to its own snapserver
// and to standby (postMultiroomFollow with an empty host). The leave names this speaker,
// so a follower that has gone on to follow another leader meanwhile keeps that follow.
func (s *Server) releasePeer(ctx context.Context, base string) error {
	body := map[string]string{"host": ""}
	if id := s.ownID(ctx); id != "" {
		body["id"] = id
	}

	return s.peerNet.post(ctx, base, "/api/multiroom/follow", body, nil)
}

// forwardedVolume marks a volume step the group sends on, so the follower does not send it
// back.
func forwardedVolume() http.Header {
	header := make(http.Header)
	header.Set(volumeSyncHeader, "1")

	return header
}

// post POSTs a small JSON body to one follower and wants a 200 back.
// header is added to the request; nil adds nothing.
func (pn *peerNet) post(ctx context.Context, base, path string, body any, header http.Header) error {
	code, err := pn.send(ctx, http.MethodPost, base, path, body, header)
	if err == nil && code != http.StatusOK {
		return &peerAnswerError{request: "POST " + path, status: fmt.Sprintf("%d %s", code, http.StatusText(code))}
	}

	return err
}

// send sends a small JSON body to another speaker and returns the status it answered.
// header is added to the request; nil adds nothing.
func (pn *peerNet) send(ctx context.Context, method, base, path string, body any, header http.Header) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()

	payload, err := json.Marshal(body)
	if err != nil {
		return 0, fmt.Errorf("%s %s body: %w", method, path, err)
	}

	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(payload))
	if err != nil {
		return 0, fmt.Errorf("%s %s request: %w", method, path, err)
	}

	req.Header.Set("Content-Type", "application/json")

	maps.Copy(req.Header, header)

	resp, err := pn.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s %s: %w", method, path, err)
	}

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, smallBody))
	_ = resp.Body.Close()

	return resp.StatusCode, nil
}
