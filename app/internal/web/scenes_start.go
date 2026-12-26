// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/scenes"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/spotify"
)

const (
	// sceneProbeTimeout is how long a speaker gets to say it is there.
	sceneProbeTimeout = 4 * time.Second
	// sceneRetry is the pause before a speaker is asked again to join. It may refuse for a
	// moment, while the ones that listened to it leave.
	sceneRetry = time.Second
)

// errSceneReplaced ends the start of a scene when a newer one started.
var errSceneReplaced = errors.New("another scene was started")

// sceneSpeaker is one speaker of the household as a scene that starts finds it.
type sceneSpeaker struct {
	scenes.Speaker

	name string
	// base is its API, "" for this speaker itself.
	base string
	// host is where another speaker reaches its API, host:port.
	host string
	now  speaker.NowPlaying
}

// localAnswer keeps the answer of one of this speaker's own routes.
type localAnswer struct {
	bytes.Buffer

	header http.Header
	status int
}

func (a *localAnswer) Header() http.Header    { return a.header }
func (a *localAnswer) WriteHeader(status int) { a.status = status }

// ask sends one request to a speaker's own API, this one's without the network, and reads
// the answer into result unless that is nil. A scene does through it what a page would do to
// each speaker, so it behaves the same with a speaker on an older SoundTap.
func (s *Server) ask(ctx context.Context, one *sceneSpeaker, method, path string, body, result any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("%s %s body: %w", method, path, err)
	}

	address := cmp.Or(one.base, "http://127.0.0.1") + path

	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("%s %s request: %w", method, path, err)
	}

	req.Header.Set("Content-Type", "application/json")

	status, answer, err := s.send(req, one.base == "")

	switch {
	case err != nil:
		return fmt.Errorf("%s %s: %w", method, path, err)
	case status >= http.StatusBadRequest:
		return &peerAnswerError{
			request: method + " " + path, status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		}
	case result == nil:
		return nil
	}

	err = json.Unmarshal(answer, result)
	if err != nil {
		return fmt.Errorf("%s %s answer: %w", method, path, err)
	}

	return nil
}

// send does req, on this speaker when local, and returns the status and the body.
//
//nolint:revive // flag-parameter: the two ways differ only here
func (s *Server) send(req *http.Request, local bool) (int, []byte, error) {
	if local {
		answer := &localAnswer{Buffer: bytes.Buffer{}, header: http.Header{}, status: http.StatusOK}
		s.local.ServeHTTP(answer, req)

		return answer.status, answer.Bytes(), nil
	}

	// The caller's context bounds it: a start of a station or of Spotify outlasts the
	// timeout of the client the follower calls use.
	resp, err := s.peerNet.invite.Do(req)
	if err != nil {
		return 0, nil, err //nolint:wrapcheck // ask says what it was for
	}

	defer func() { _ = resp.Body.Close() }()

	answer, err := io.ReadAll(io.LimitReader(resp.Body, scenesMaxBytes))

	return resp.StatusCode, answer, err //nolint:wrapcheck // as above
}

// sceneHousehold is every speaker that answers now, this one included, by id. Of a scene
// that plays item from Spotify, each is asked too whether it is linked and opens it.
func (s *Server) sceneHousehold(ctx context.Context, item *speaker.Item) map[string]*sceneSpeaker {
	ctx, cancel := context.WithTimeout(ctx, sceneProbeTimeout)
	defer cancel()

	names := map[string]string{}
	for _, dev := range s.knownDevices(new(Device)) {
		names[dev.ID] = dev.Name
	}

	self := &sceneSpeaker{name: s.settings.Get().Name}
	self.ID = s.ownID(ctx)

	if s.selfAddress != nil {
		self.Address = s.selfAddress(ctx)
		self.host = net.JoinHostPort(self.Address, strconv.Itoa(int(s.selfPort())))
	}

	peers := s.peerAddresses(maxDevices)
	asked := append(make([]*sceneSpeaker, 0, len(peers)+1), self)

	for id, base := range peers {
		peer := &sceneSpeaker{name: names[id], base: base, host: strings.TrimPrefix(base, "http://")}
		peer.ID, peer.Address = id, hostOnly(peer.host)
		asked = append(asked, peer)
	}

	var (
		group sync.WaitGroup
		mu    sync.Mutex
	)

	there := map[string]*sceneSpeaker{}

	for _, one := range asked {
		group.Go(func() {
			if s.probeSceneSpeaker(ctx, one, item) {
				mu.Lock()
				defer mu.Unlock()

				there[one.ID] = one
			}
		})
	}

	group.Wait()

	return there
}

// probeSceneSpeaker reads what a scene needs to know of one speaker; false when it does not
// answer. What an older SoundTap has no route for stays at its zero value.
func (s *Server) probeSceneSpeaker(ctx context.Context, one *sceneSpeaker, item *speaker.Item) bool {
	if one.base != "" && s.peerVerified(ctx, one.ID, one.base) != nil {
		return false
	}

	err := s.ask(ctx, one, http.MethodGet, "/api/now", nil, &one.now)
	if err != nil {
		return false
	}

	var role struct {
		Host string `json:"host"`
	}

	var side struct {
		Channel string `json:"channel"`
	}

	_ = s.ask(ctx, one, http.MethodGet, "/api/multiroom/leader", nil, &role)
	_ = s.ask(ctx, one, http.MethodGet, "/api/channel", nil, &side)
	one.Follows, one.Paired = role.Host, side.Channel == channelLeft || side.Channel == channelRight

	if item.Source == sourceSpotify {
		var account spotify.Status

		_ = s.ask(ctx, one, http.MethodGet, "/api/spotify/status", nil, &account)
		one.Spotify = account.Authenticated
		one.OpensItem = one.Spotify && s.opensSpotifyItem(ctx, one, item.Location)
	}

	return true
}

// opensSpotifyItem reports whether one's Spotify account opens location. A playlist it may
// not, such as a private one another account keeps; an album, a song or an artist every
// account does.
func (s *Server) opensSpotifyItem(ctx context.Context, one *sceneSpeaker, location string) bool {
	kind, id, ok := spotify.ParseURI(location)
	if !ok || kind != "playlist" {
		return true
	}

	return s.ask(ctx, one, http.MethodGet, "/api/spotify/playlists/"+id, nil, nil) == nil
}

// runScene starts scene and reports what became of each of its speakers. A newer start ends
// one still running: the last tap counts.
func (s *Server) runScene(parent context.Context, scene *scenes.Scene) ([]sceneStart, error) {
	ctx, cancel := context.WithTimeout(parent, sceneDeadline)
	defer cancel()

	ctx, replace := context.WithCancelCause(ctx)
	defer replace(nil)

	s.sceneMu.Lock()
	if s.sceneStop != nil {
		s.sceneStop(errSceneReplaced)
	}

	s.sceneStop = replace
	s.sceneMu.Unlock()

	// One at a time: the older one has let go before this one looks who does what.
	s.sceneTurn.Lock()
	defer s.sceneTurn.Unlock()

	if errors.Is(context.Cause(ctx), errSceneReplaced) {
		return nil, errSceneReplaced
	}

	run := &sceneRun{
		Server: s, scene: scene, there: nil, plan: scenes.Plan{}, taken: nil,
		mu: sync.Mutex{}, playing: map[string]bool{},
	}
	run.look(ctx)
	run.start(ctx)
	s.hub.nudge()

	if errors.Is(context.Cause(ctx), errSceneReplaced) {
		return nil, errSceneReplaced
	}

	return run.states(), nil
}

// sceneRun is one start of a scene.
type sceneRun struct {
	*Server

	scene *scenes.Scene
	there map[string]*sceneSpeaker
	plan  scenes.Plan
	// taken are the restarts of an older scene this one ended, for a speaker it takes.
	taken []*sceneRestart

	mu sync.Mutex
	// playing is who plays the scene so far.
	playing map[string]bool
}

// look finds out who is there and plans who does what.
func (r *sceneRun) look(ctx context.Context) {
	r.sceneRestarts = slices.DeleteFunc(r.sceneRestarts, (*sceneRestart).finished)

	for {
		r.there = r.sceneHousehold(ctx, &r.scene.Item)

		speakers := make([]scenes.Speaker, 0, len(r.there))
		for _, one := range r.there {
			speakers = append(speakers, one.Speaker)
		}

		slices.SortFunc(speakers, func(a, b scenes.Speaker) int { return strings.Compare(a.ID, b.ID) })

		r.plan = scenes.Start(r.scene, speakers, r.ownID(ctx))

		if !r.takeOver() {
			return
		}
	}
}

// states is what became of each speaker the scene names.
func (r *sceneRun) states() []sceneStart {
	out := make([]sceneStart, 0, len(r.scene.Rooms))
	// A speaker linked to Spotify leads a Spotify scene (scenes.Start): one that is not
	// means none of them is.
	reason := ""
	if leader := r.there[r.plan.Leader]; leader != nil && r.scene.Item.Source == sourceSpotify && !leader.Spotify {
		reason = sceneNoSpotify
	}

	for _, room := range r.scene.Rooms {
		one := sceneStart{ID: room.ID, Name: cmp.Or(room.Name, room.ID), State: sceneFailed, Reason: reason}

		if found := r.there[room.ID]; found != nil {
			one.Name = cmp.Or(found.name, one.Name)
		} else {
			one.State, one.Reason = sceneOffline, ""
		}

		if r.playing[room.ID] {
			one.State, one.Reason = statusPlaying, ""
		}

		out = append(out, one)
	}

	return out
}

func (r *sceneRun) start(ctx context.Context) {
	leaving := r.letGo(ctx)

	defer func() {
		for _, restart := range leaving {
			await(ctx, restart.done)
		}
	}()

	for _, restart := range leaving {
		await(ctx, restart.left)
	}

	if r.plan.Leader == "" || ctx.Err() != nil {
		return
	}

	var group sync.WaitGroup
	defer group.Wait()

	leader := r.there[r.plan.Leader]

	err := r.lead(ctx, leader)
	if err != nil {
		r.log.Warn("scene: does not play", "scene", r.scene.Name, "speaker", leader.name, "err", err)

		return
	}

	r.plays(leader.ID)

	for _, joining := range r.plan.Join {
		group.Go(func() {
			one := r.there[joining]

			joinErr := r.join(ctx, leader, one)
			if joinErr != nil {
				r.log.Warn("scene: speaker did not join", "scene", r.scene.Name, "speaker", one.name, "err", joinErr)

				return
			}

			r.plays(joining)
		})
	}
}

// await waits for done, or until ctx ends.
func await(ctx context.Context, done <-chan struct{}) {
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (r *sceneRun) plays(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.playing[id] = true
}

// lead has the leader play the scene's music at its volume.
func (r *sceneRun) lead(ctx context.Context, leader *sceneSpeaker) error {
	if leader.Follows != "" {
		err := r.leave(ctx, leader)
		if err != nil {
			return err
		}
	}

	// Before the music, so it does not start loud, and after it: a speaker that wakes bounds
	// the volume it had.
	level := r.plan.Volume[leader.ID]
	_ = r.setLevel(ctx, leader, level)

	err := r.playItem(ctx, leader, &r.scene.Item)
	if err != nil {
		return err
	}

	return r.setLevel(ctx, leader, level)
}

// join brings one speaker into the leader's group at its volume.
func (r *sceneRun) join(ctx context.Context, leader, one *sceneSpeaker) error {
	level := r.plan.Volume[one.ID]
	_ = r.setLevel(ctx, one, level)

	if one.Follows == "" || one.Follows != leader.Address || one.now.Source != sourceMultiroom {
		err := r.invite(ctx, leader, one)
		if err != nil {
			return err
		}
	}

	return r.setLevel(ctx, one, level)
}

// invite asks the leader to bring one in, until it is or the time is up.
func (r *sceneRun) invite(ctx context.Context, leader, one *sceneSpeaker) error {
	for {
		err := r.ask(ctx, leader, http.MethodPost, "/api/multiroom/invite", map[string]string{"ip": one.host}, nil)
		if err == nil {
			return nil
		}

		select {
		case <-ctx.Done():
			return err
		case <-time.After(sceneRetry):
		}
	}
}

// leave takes one out of the group it is in.
func (r *sceneRun) leave(ctx context.Context, one *sceneSpeaker) error {
	return r.ask(ctx, one, http.MethodPost, "/api/multiroom/follow", map[string]string{"host": ""}, nil)
}

// setLevel sets a volume that is heard: a level alone leaves a muted speaker muted.
func (r *sceneRun) setLevel(ctx context.Context, one *sceneSpeaker, level int) error {
	err := r.ask(ctx, one, http.MethodPost, "/api/volume", map[string]int{"volume": level}, nil)
	if err != nil {
		return err
	}

	// A speaker that cannot mute refuses this, and needs nothing.
	unmute := struct {
		Muted bool `json:"muted"`
	}{Muted: false}
	_ = r.ask(ctx, one, http.MethodPost, "/api/mute", unmute, nil)

	return nil
}

// playItem starts item on one speaker, with the call a page makes for it.
func (r *sceneRun) playItem(ctx context.Context, one *sceneSpeaker, item *speaker.Item) error {
	if item.Source == podcasts.Source {
		pick, err := podcasts.ParsePick(item.Location)
		if err != nil {
			return err //nolint:wrapcheck // names the location itself
		}

		return r.ask(ctx, one, http.MethodPost, "/api/podcasts/play",
			map[string]string{"feed": pick.Feed, "pick": pick.Kind}, nil)
	}

	if item.Source != sourceSpotify {
		return r.ask(ctx, one, http.MethodPost, "/api/play",
			map[string]string{"stationId": item.Location, "name": item.Name}, nil)
	}

	body := struct {
		URI     string          `json:"uri,omitempty"`
		Context string          `json:"context,omitempty"`
		Item    spotifyPlayItem `json:"item"`
	}{URI: "", Context: item.Location, Item: spotifyPlayItem{URI: item.Location, Name: item.Name, Art: item.Art}}

	if kind, _, _ := spotify.ParseURI(item.Location); kind == "track" {
		body.URI, body.Context = item.Location, ""
	}

	return r.ask(ctx, one, http.MethodPost, "/api/spotify/play", body, nil)
}
