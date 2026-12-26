// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/store"
	"github.com/stein155/soundtap/app/internal/web/apierror"
)

const (
	// podcastMergePath takes a whole household's podcasts, and podcastStateMax bounds them:
	// every show and episode a speaker remembers, at the size feeds really have.
	podcastMergePath = "/api/podcasts/merge"
	podcastStateMax  = 1 << 20
	// podcastBody is a request that names a show: three addresses and a title.
	podcastBody = 8 << 10
)

// newPodcasts is the podcasts of the state directory's store. Only a backend that can play
// them gets the hooks for it.
func newPodcasts(s *Server, path string) *podcasts.Service {
	player, _ := s.backend.(podcasts.Speaker)

	return podcasts.New(
		podcasts.Open(path), player, s.podcastSync.nudge, s.pinnedPodcasts, s.log.With("comp", "podcasts"),
	)
}

// pinnedPodcasts is the feeds this speaker's presets, alarms and scenes start; nil when the
// presets or the alarms are not known for sure, which forgets nothing.
func (s *Server) pinnedPodcasts() map[string]bool {
	if s.backend == nil || s.settings.LoadErr() != nil || s.presetsLoadErr != nil && s.presetsLoadErr() != nil {
		return nil
	}

	presets, err := s.backend.Presets(context.Background())
	if err != nil {
		return nil
	}

	items := []speaker.Item{}

	for _, preset := range presets {
		items = append(items, speaker.Item{Source: preset.Source, Location: preset.Location})
	}

	alarms := s.settings.Get().WakeAlarms()
	for i := range alarms {
		if alarms[i].Item != nil {
			items = append(items, *alarms[i].Item)
		}
	}

	if s.scenes != nil {
		for _, record := range s.scenes.Records() {
			if record.Scene != nil {
				items = append(items, record.Scene.Item)
			}
		}
	}

	pinned := map[string]bool{}

	for _, item := range items {
		if item.Source != podcasts.Source {
			continue
		}

		pick, err := podcasts.ParsePick(item.Location)
		if err == nil {
			pinned[pick.Feed] = true
		}
	}

	return pinned
}

// SavePodcasts keeps how far the podcast that plays got, before a shutdown.
func (s *Server) SavePodcasts() {
	if s != nil && s.podcasts != nil {
		s.podcasts.Save()
	}
}

func (s *Server) getPodcasts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, withLists(s.podcasts.State()))
}

// withLists gives empty lists as [], not null.
func withLists(state podcasts.State) podcasts.State {
	if state.Shows == nil {
		state.Shows = []podcasts.Show{}
	}

	if state.Progress == nil {
		state.Progress = []podcasts.Progress{}
	}

	return state
}

func (s *Server) followPodcast(w http.ResponseWriter, r *http.Request) {
	var show podcasts.Show

	err := decodeJSON(w, r, podcastBody, &show)
	if err != nil {
		s.badRequest(w, "valid podcast required", err)

		return
	}

	err = podcasts.CheckShow(&show)
	if err != nil {
		s.badRequest(w, err.Error(), nil)

		return
	}

	err = s.podcasts.Follow(show)
	if errors.Is(err, podcasts.ErrFull) {
		apiError(w, http.StatusConflict, err.Error())

		return
	}

	if err != nil {
		s.fail(w, "podcasts not saved", err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) unfollowPodcast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Feed string `json:"feed"`
	}

	err := decodeJSON(w, r, podcastBody, &body)
	if err != nil || body.Feed == "" {
		s.badRequest(w, "feed required", err)

		return
	}

	err = s.podcasts.Unfollow(body.Feed)
	if err != nil {
		s.fail(w, "podcasts not saved", err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) newPodcastEpisodes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), slowReadDeadline)
	defer cancel()

	writeJSON(w, http.StatusOK, s.podcasts.News(ctx))
}

func (s *Server) podcastEpisodes(w http.ResponseWriter, r *http.Request) {
	address := r.URL.Query().Get("feed")

	err := podcasts.CheckFeed(address)
	if err != nil {
		s.badRequest(w, "feed must be a public http(s) address", nil)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), slowReadDeadline)
	defer cancel()

	feed, err := s.podcasts.Feed(ctx, address)
	if err != nil {
		s.podcastFailed(w, "podcast not read", err)

		return
	}

	writeJSON(w, http.StatusOK, feed)
}

// playPodcast plays one episode, or the one a pick means, from where it was left.
func (s *Server) playPodcast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Feed    string `json:"feed"`
		Episode string `json:"episode"`
		Pick    string `json:"pick"`
	}

	err := decodeJSON(w, r, podcastBody, &body)
	if err != nil {
		s.badRequest(w, "bad body", err)

		return
	}

	pick := podcasts.Pick{Kind: body.Pick, Feed: body.Feed}
	if pick.Kind == "" {
		pick.Kind = podcasts.PickResume
	}

	_, err = podcasts.ParsePick(pick.Location())
	if err != nil {
		s.badRequest(w, "feed must be a public http(s) address, pick new, resume or latest", nil)

		return
	}

	if _, ok := s.backend.(podcasts.Speaker); !ok {
		apiError(w, http.StatusConflict, "no podcasts on this speaker")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), writeDeadline)
	defer cancel()

	err = s.podcasts.Play(ctx, pick.Feed, body.Episode, pick.Kind)
	if err != nil {
		s.podcastFailed(w, "play failed", err)

		return
	}

	s.endUPnPQueue()
	s.hub.nudge()
	writeJSON(w, http.StatusOK, map[string]string{"status": statusPlaying})
}

// endUPnPQueue drops a media server's folder, and the one a browse still on its way brings:
// a file of another kind plays now.
func (s *Server) endUPnPQueue() {
	s.upnpMu.Lock()
	defer s.upnpMu.Unlock()

	s.upnpGen++

	if s.upnpQueue != nil {
		s.upnpQueue.Clear()
	}
}

// podcastFailed answers for a feed: one that is no podcast, or an episode that is gone, is
// not the speaker failing.
func (s *Server) podcastFailed(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, podcasts.ErrNoFeed) || errors.Is(err, podcasts.ErrNoEpisode) {
		apiError(w, http.StatusNotFound, msg)

		return
	}

	if errors.Is(err, podcasts.ErrUnread) {
		apiErrorCode(w, http.StatusBadGateway, apierror.FeedFailed, msg+": the podcast's server did not answer")

		return
	}

	s.fail(w, msg, err)
}

// podcastSkipper is a backend that moves the podcast that plays; false says none does.
type podcastSkipper interface {
	SkipPodcast(ctx context.Context, step time.Duration) (bool, error)
}

// skipPodcast is the next or previous key while a podcast plays. It goes past the key's own
// queue, which forgets an error, so the page hears of a skip that failed.
func (s *Server) skipPodcast(ctx context.Context, key string) (bool, error) {
	step := map[string]time.Duration{"NEXT_TRACK": podcasts.Ahead, "PREV_TRACK": podcasts.Back}[key]

	skipper, ok := s.backend.(podcastSkipper)
	if step == 0 || !ok {
		return false, nil
	}

	return skipper.SkipPodcast(ctx, step) //nolint:wrapcheck // the caller logs it with the key
}

// mergePodcasts is the household's side: another speaker brings all it knows and gets all
// this one knows.
func (s *Server) mergePodcasts(w http.ResponseWriter, r *http.Request) {
	var theirs podcasts.State

	err := decodeJSON(w, r, podcastStateMax, &theirs)
	if err != nil {
		s.badRequest(w, "valid podcasts required", err)

		return
	}

	err = s.podcasts.Merge(theirs)
	if err != nil {
		if errors.Is(err, podcasts.ErrRefused) {
			s.badRequest(w, err.Error(), nil)

			return
		}

		s.fail(w, "podcasts not saved", err)

		return
	}

	writeJSON(w, http.StatusOK, withLists(s.podcasts.Store().State()))
}

// fitShowName is a show's name as a preset, an alarm or a scene keeps it. It comes from the
// show's feed or the podcast search, not from the owner, and some run past the 64 characters
// a preset name may have: refused, the show could go on none of them.
func fitShowName(name string) string {
	fit, _ := speaker.FitPreset("", name)

	return fit
}

// podcastEntry checks a podcast on a preset, an alarm or a backup's preset.
func podcastEntry(name, art, location string) error {
	err := speaker.CheckPreset(name, art)
	if err != nil {
		return err //nolint:wrapcheck // its text is the 400's message
	}

	_, err = podcasts.ParsePick(location)

	return err //nolint:wrapcheck // its text is the 400's message
}

// podcastOn reports whether a podcast plays: any place in it can be asked for, also when its
// feed does not say how long it is.
func (s *Server) podcastOn() bool {
	player, ok := s.backend.(podcasts.Speaker)

	return ok && player.Podcast().Track != nil
}

// setPodcastPreset puts a show on a preset, with what a press starts of it.
func (s *Server) setPodcastPreset(ctx context.Context, w http.ResponseWriter, preset *store.Preset) {
	err := podcastEntry(preset.Name, preset.Logo, preset.Location)
	if err != nil {
		s.badRequest(w, err.Error(), nil)

		return
	}

	preset.StationID, preset.Type = "", ""

	err = s.backend.StorePreset(ctx, preset.Slot, podcasts.Source, "", preset.Location, preset.Name, preset.Logo)
	if err != nil {
		s.fail(w, "save failed", err)

		return
	}

	s.log.Info("store preset", "slot", preset.Slot, "podcast", preset.Name)
	s.hub.nudge()
	writeJSON(w, http.StatusOK, preset)
}
