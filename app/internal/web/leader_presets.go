// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
)

const (
	// leaderPresetsFor is how long half of a stereo pair goes by the leader's presets
	// before it asks for them again.
	leaderPresetsFor = 10 * time.Second
	// leaderPresetsTimeout bounds one ask; it runs on the side.
	leaderPresetsTimeout = 2 * time.Second
	// leaderPresetsLimit is the most of the leader's answer read: six presets.
	leaderPresetsLimit = 64 << 10
)

// leaderPresetCache is the presets of the leader this half of a pair follows.
type leaderPresetCache struct {
	mu      sync.Mutex
	host    string // the leader they are from
	at      time.Time
	presets []speaker.Preset
	got     bool // presets is the leader's answer
	asking  bool
}

// LeaderPresets is the presets of the leader this half of a stereo pair follows
// (StoresOnLeader): a preset key here plays the leader's preset, so the ST20's panel names
// that one. ok is false for any other speaker, and until the leader first answered. It
// never waits on the network: presets older than leaderPresetsFor are asked again on the
// side.
func (s *Server) LeaderPresets(ctx context.Context) ([]speaker.Preset, bool) {
	if !s.StoresOnLeader() {
		return nil, false
	}

	host, _ := s.Follow()
	cache := &s.leaderPresets

	cache.mu.Lock()
	defer cache.mu.Unlock()

	if cache.host != host {
		cache.host, cache.presets, cache.got, cache.at = host, nil, false, time.Time{}
	}

	if !cache.asking && time.Since(cache.at) >= leaderPresetsFor {
		cache.asking = true

		safego.Go("pair.leaderPresets", func() { s.askLeaderPresets(context.WithoutCancel(ctx), host) })
	}

	return cache.presets, cache.got
}

// askLeaderPresets reads the presets of the leader at host into the cache. A leader that
// does not answer keeps the presets read before, until the next ask.
func (s *Server) askLeaderPresets(ctx context.Context, host string) {
	ctx, cancel := context.WithTimeout(ctx, leaderPresetsTimeout)
	defer cancel()

	presets, answered := s.getLeaderPresets(ctx, host)
	cache := &s.leaderPresets

	cache.mu.Lock()
	defer cache.mu.Unlock()

	cache.asking, cache.at = false, time.Now()
	if answered && cache.host == host {
		cache.presets, cache.got = presets, true
	}
}

func (s *Server) getLeaderPresets(ctx context.Context, host string) ([]speaker.Preset, bool) {
	u := url.URL{Scheme: "http", Host: host, Path: "/api/presets"}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), http.NoBody)
	if err != nil {
		return nil, false
	}

	resp, err := s.peerNet.client.Do(req)
	if err != nil {
		return nil, false
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, false
	}

	var presets []speaker.Preset

	err = json.NewDecoder(io.LimitReader(resp.Body, leaderPresetsLimit)).Decode(&presets)
	if err != nil {
		return nil, false
	}

	return presets, true
}

// forgetLeaderPresets has the next LeaderPresets ask the leader again: its presets changed.
func (s *Server) forgetLeaderPresets() {
	s.leaderPresets.mu.Lock()
	s.leaderPresets.at = time.Time{}
	s.leaderPresets.mu.Unlock()
}
