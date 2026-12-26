// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"fmt"
	"net/http"

	"github.com/stein155/soundtap/app/internal/speaker"
)

// The range a group volume request may ask for: the UI's group slider sends the leader's
// level plus the group's step, which lies in -100..200. A request for one speaker takes
// 0..100. Anything else is refused with 400, not clamped (openapi.json).
const (
	minVolumeAsked = -100
	maxVolumeAsked = 200
)

// POST /api/nowplaying  {"source":sourceSpotify,"track":"…","artist":"…","art":"…"}
// Loopback-only: librespot's onevent hook pushes track metadata so /api/now shows the
// Spotify track/artist/cover, not just the bare SPOTIFY source.
func (s *Server) setNowPlaying(w http.ResponseWriter, r *http.Request) {
	if !s.loopbackOnly(w, r) {
		return
	}

	var body struct {
		Source string `json:"source"`
		Track  string `json:"track"`
		Artist string `json:"artist"`
		Album  string `json:"album"`
		Art    string `json:"art"`
		URI    string `json:"uri"`
	}

	err := decodeJSON(w, r, mediumBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	if body.Source == sourceSpotify {
		s.spotifyTrack.Store(&body.URI)
	}

	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	_ = s.backend.SetTrackMeta(ctx, body.Source, body.Track, body.Artist, body.Art)
	s.setAlbum(body.Source, body.Album)

	if f, ok := s.backend.(SpotifyFollower); ok && s.spotify != nil && body.Source == sourceSpotify {
		if uri, known := s.spotify.PlayingContext(ctx); known {
			f.FollowSpotify(uri)
		}
	}

	s.hub.nudge()
	writeJSON(w, http.StatusOK, map[string]string{"track": body.Track, "artist": body.Artist})
}

// setAlbum passes a track's album on, for a backend that keeps one.
func (s *Server) setAlbum(source, album string) {
	if a, ok := s.backend.(interface{ SetAlbum(source, album string) }); ok {
		a.SetAlbum(source, album)
	}
}

func (s *Server) now(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	playing, err := s.backend.NowPlaying(ctx)
	if err != nil {
		s.fail(w, "now failed", err)

		return
	}

	s.enrichNow(playing) //nolint:contextcheck // the metadata refresh runs on its own, past this request
	playing.Alarm = s.alarmSoundsFor(playing.Source)
	writeJSON(w, http.StatusOK, playing)
}

// enrichNow adds what the page shows beyond the speaker's own report: the station's art and
// whether next and previous have somewhere to go. A phone on Bluetooth with a player says so
// in the speaker's own report.
func (s *Server) enrichNow(np *speaker.NowPlaying) {
	s.np.Enrich(np)
	np.CanSkip = np.CanSkip && np.Source == sourceBluetooth ||
		np.Source == sourceUPnP && s.upnpQueue != nil && s.upnpQueue.Holds(np.Location)
}

func (s *Server) getVolume(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	volume, err := s.backend.Volume(ctx)
	if err != nil {
		s.fail(w, "volume failed", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"volume": volume, "muted": muted(s.backend)})
}

// volumeMaxBody bounds a POST /api/volume body: {"volume":N,"source":"…","group":true}.
const volumeMaxBody = 1 << 10

// setVolume sets this speaker's volume. With "group": true -- the UI's group slider,
// never a per-room one -- and the owner's syncVolume preference on, the followers move
// by the same step (groupprefs.go). On a stereo pair's leader the group slider, and the
// Spotify app's slider too, move the partner whatever syncVolume says. A group level may
// lie past 0..100: the leader stops at the bound, but the step it asks of the followers is
// the full one, so a leader at 100 can still bring a quieter follower up.
func (s *Server) setVolume(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volume *int   `json:"volume"`
		Source string `json:"source"` // sourceSpotify when librespot reports its own slider
		Group  bool   `json:"group"`  // move the followers too; see volumeSyncWanted
	}
	// A body without "volume" used to decode as 0 and mute the speaker.
	err := decodeJSON(w, r, volumeMaxBody, &body)
	if err != nil || body.Volume == nil {
		s.badRequest(w, "volume required", err)

		return
	}

	asked := *body.Volume
	if lowest, highest := volumeRange(body.Group); asked < lowest || asked > highest {
		s.badRequest(w, fmt.Sprintf("volume must be %d..%d", lowest, highest), nil)

		return
	}

	volume := min(max(asked, 0), maxVolume)
	asked = s.stepTo(asked, volume, body.Source)

	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	ctx = sleepStepOrigin(ctx, r)

	if body.Source == sourceSpotify && s.spotify != nil {
		ctx = speaker.WithOrigin(ctx, "spotify", "") // librespot's hook, over loopback

		if s.spotify.Echo(volume) {
			// SoundTap's own level coming back from librespot, not a change in the app.
			writeJSON(w, http.StatusOK, map[string]int{"volume": volume})

			return
		}

		s.spotify.NoteVolume(volume)
	}

	err = s.stepVolume(ctx, asked, s.volumeSyncWanted(r, body.Group, body.Source), func() error {
		// Spotify's slider was shown the level heard, 0 while muted, so its raise is
		// measured from that and unmutes.
		if l, ok := s.backend.(MuteLifter); ok && body.Source == sourceSpotify {
			return l.SetHeardVolume(ctx, volume)
		}

		return s.backend.SetVolume(ctx, volume)
	})
	if err != nil {
		s.fail(w, "set volume failed", err)

		return
	}

	set := s.volumeSet(ctx, volume)
	s.noteSleepFrom(r, set)
	s.hub.nudge() // push the new volume to other browsers at once
	writeJSON(w, http.StatusOK, map[string]int{"volume": set})
}

// volumeSet is the level a request for asked set, which the maximum volume may have held
// down (ADR 0156): the speaker's, or asked held to the setting when it cannot be read.
func (s *Server) volumeSet(ctx context.Context, asked int) int {
	set, err := s.backend.Volume(ctx)
	if err != nil {
		return min(asked, s.volumeTop())
	}

	return set
}

// stepVolume sets this speaker's level with set and, syncing, moves the followers by the
// step from the old level to asked. The read of the old level and the write of the new one
// are one step: two requests of the same drag interleaving between them would both measure
// their step from the same old level, and the followers would move by the wrong total.
//
//nolint:revive // flag-parameter: syncing is the caller's volumeSyncWanted
func (s *Server) stepVolume(ctx context.Context, asked int, syncing bool, set func() error) error {
	s.volumeMu.Lock()
	defer s.volumeMu.Unlock()

	before := 0

	if syncing {
		v, err := s.backend.Volume(ctx)
		before, syncing = s.group.LeaderLevel(v, s.volumeTop()), err == nil
	}

	err := set()
	if err == nil && syncing {
		s.group.NoteAsked(asked)

		if asked != before {
			//nolint:contextcheck // the followers are stepped in the background, past this request
			s.group.SyncFollowerVolume(s.syncEnv(), asked-before)
		}
	}

	return err
}

// SenderVolume sets the level an AirPlay sender asked for, with set, the speaker's own
// setter for that sender. The sender sees a stereo pair's leader as the one speaker, as
// Spotify does, so on the pair's leader the partner moves by the same step (ADR 0107). A
// level past the owner's maximum moves the partner no further than the leader goes.
func (s *Server) SenderVolume(ctx context.Context, level int, set func(context.Context, int) error) error {
	syncing := s.Paired() && s.multiroom != nil

	return s.stepVolume(ctx, min(level, s.volumeTop()), syncing, func() error { return set(ctx, level) })
}

// volumeTop is the loudest level this speaker is set to: 100, or the owner's maximum
// volume (ADR 0156), which the backend holds every level to.
func (s *Server) volumeTop() int {
	if s.settings == nil {
		return maxVolume
	}

	if top := s.settings.Get().Audio.MaxVolume; top > 0 {
		return top
	}

	return maxVolume
}

// volumeRange is the lowest and highest level a POST /api/volume may ask for: 0..100, or
// with "group": true minVolumeAsked..maxVolumeAsked.
//
//nolint:revive // flag-parameter: group is the request's own field and decides the range
func volumeRange(group bool) (int, int) {
	if group {
		return minVolumeAsked, maxVolumeAsked
	}

	return 0, maxVolume
}

// stepTo is the level the followers' step is measured to: the one asked, but Spotify's
// slider runs past the owner's maximum, where this speaker stops, and a pair's partner
// steps no further than it goes (ADR 0156).
func (s *Server) stepTo(asked, volume int, source string) int {
	if source == sourceSpotify {
		return min(volume, s.volumeTop())
	}

	return asked
}

// muteMaxBody bounds a POST /api/mute body: {"muted":true}.
const muteMaxBody = 1 << 8

// setMute mutes or unmutes this speaker the way the remote's mute key does: the level
// stays and GET /api/volume reports it with "muted": true, so an unmute, from here or the
// remote, comes back to it. The key is a toggle, so it is only pressed when the state
// differs. POST /api/mute {"muted":true}.
func (s *Server) setMute(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Muted *bool `json:"muted"`
	}

	err := decodeJSON(w, r, muteMaxBody, &body)
	if err != nil || body.Muted == nil {
		s.badRequest(w, "muted required", err)

		return
	}

	if _, ok := s.backend.(MuteReporter); !ok {
		apiError(w, http.StatusNotImplemented, "mute unavailable")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), backendCallTimeout)
	defer cancel()

	// The read of the state and the press are one step: two requests between them would
	// both press the toggle and cancel each other out.
	s.volumeMu.Lock()
	if muted(s.backend) != *body.Muted {
		err = s.backend.Key(ctx, "MUTE")
	}
	s.volumeMu.Unlock()

	if err != nil {
		s.fail(w, "mute failed", err)

		return
	}

	volume, err := s.backend.Volume(ctx)
	if err != nil {
		s.fail(w, "volume failed", err)

		return
	}

	s.hub.nudge() // push the mute to other browsers at once
	writeJSON(w, http.StatusOK, map[string]any{"volume": volume, "muted": muted(s.backend)})
}

// webOrigin tags each request with the web API as the origin of the changes it makes, and
// its client's address, for the speaker's volume log. A handler for a loopback hook
// (Spotify, Bluetooth) names its own.
func webOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := speaker.WithOrigin(r.Context(), "web", speaker.ClientHost(r.RemoteAddr))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
