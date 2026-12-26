// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/safehttp"
)

const (
	// feedFresh is how long a feed read before is good enough: shows add an episode a day
	// at most, and a page asks several times.
	feedFresh = 15 * time.Minute
	// maxFeeds is how many feeds stay in memory, about 15 KB each.
	maxFeeds = MaxShows
	// maxFetches is how many feeds are read at once.
	maxFetches = 3
	// checkpointEvery is how often the place in a playing episode is written: often enough
	// for a power cut, seldom enough for the flash. A pause or a stop writes it at once.
	checkpointEvery = 10 * time.Minute
	// askTimeout bounds finding the episode a preset asks for.
	askTimeout = feedTimeout + 5*time.Second
)

// ErrNoEpisode: the show does not list the episode asked for.
var ErrNoEpisode = errors.New("no such episode")

// ErrUnread: the show's server did not give its feed, which is not the speaker failing.
var ErrUnread = errors.New("feed not read")

// How far the next and previous keys move a podcast, as the page's own buttons do.
const (
	Ahead = 30 * time.Second
	Back  = -15 * time.Second
)

// Hooks connect the podcasts to the speaker.
type Hooks struct {
	// Ask finds the episode that location means and answers with StartPodcast or
	// FailPodcast. It runs on its own goroutine: finding it reads the show's feed.
	Ask func(claim uint64, location string)
	// Resume finds an episode again and answers as Ask does, with the episode starting at
	// from: where the speaker itself last had it.
	Resume func(claim uint64, feed, episode string, from time.Duration)
	// Left says that TakePodcasts has something new. It runs on whatever changed the
	// speaker, so it must return at once.
	Left func()
}

// Speaker is what plays the episodes (speakerstate.Speaker).
type Speaker interface {
	SetPodcasts(hooks Hooks)
	StartPodcast(claim uint64, track *Track) bool
	FailPodcast(claim uint64, reason string)
	PlayPodcast(ctx context.Context, track *Track, ask string) error
	Podcast() Played
	TakePodcasts() []Played
	// MovePodcast puts track, while it is paused, at place; nothing once it plays again, has
	// made way, or has a stop not taken yet.
	MovePodcast(track *Track, place time.Duration)
}

// Fresh is the newest episode of a followed show.
type Fresh struct {
	Feed    string  `json:"feed"`
	Show    string  `json:"show"`
	Art     string  `json:"art"`
	Episode Episode `json:"episode"`
}

// Service plays podcasts on a speaker and keeps how far they got.
type Service struct {
	store   *Store
	speaker Speaker // nil without one: only the lists work then
	client  *http.Client
	log     *slog.Logger
	// changed hears a change made here, for the other speakers of the household. One that
	// came from another speaker is not passed on.
	changed func()
	// pinned is the feeds a preset, an alarm or a scene starts: what was heard of them stays
	// after an unfollow.
	pinned func() map[string]bool

	left    chan struct{}
	fetches chan struct{}
	// absorbing keeps what was heard in the order it was heard in.
	absorbing sync.Mutex

	mu    sync.Mutex
	feeds map[string]cachedFeed
}

type cachedFeed struct {
	feed Feed
	at   time.Time
}

// New is the podcasts of store on speaker; changed is called after each change made here,
// and pinned names the feeds that keep what was heard of them when unfollowed.
func New(store *Store, speaker Speaker, changed func(), pinned func() map[string]bool, log *slog.Logger) *Service {
	service := &Service{
		store: store, speaker: speaker, changed: changed, pinned: pinned, log: log,
		client: &http.Client{Transport: safehttp.SafeTransport()},
		left:   make(chan struct{}, 1), fetches: make(chan struct{}, maxFetches),
		feeds: map[string]cachedFeed{},
	}
	if speaker != nil {
		speaker.SetPodcasts(Hooks{Ask: service.ask, Resume: service.resume, Left: service.nudge})
	}

	return service
}

// Run keeps how far the episodes get, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s.speaker == nil {
		return
	}

	checkpoint := time.NewTicker(checkpointEvery)
	defer checkpoint.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.left:
			s.absorb()
		case <-checkpoint.C:
			s.absorb()
			s.checkpoint()
		}
	}
}

// Save keeps, now, the place in the episode that plays and in the ones that stopped. It is for
// a shutdown: Run ends with ctx and writes nothing more, and a restart or a reboot between
// two checkpoints would set the episode back by up to checkpointEvery.
func (s *Service) Save() {
	if s.speaker == nil {
		return
	}

	s.absorb()
	s.checkpoint()
}

// Store is the shows and positions themselves.
func (s *Service) Store() *Store { return s.store }

// State is the shows followed and how far the episodes are, the one that plays included.
func (s *Service) State() State {
	state := s.store.State()
	state.Shows = followed(state.Shows)

	if s.speaker == nil {
		return state
	}

	played := s.speaker.Podcast()
	if played.Track == nil {
		return state
	}

	now := played.progress()
	now.Updated = time.Now().UnixMilli()
	state.Progress = slices.DeleteFunc(state.Progress, func(kept Progress) bool {
		if !same(&kept, &now) {
			return false
		}
		// Not before its own record: a clock NTP has not set stamps behind what the store
		// gave it, and an older episode of another speaker would pass for the last heard.
		now.Updated = max(now.Updated, kept.Updated)

		return true
	})
	// On top of a full list the oldest goes, as the store would drop it: a backup carries this
	// state, and a restore refuses a list longer than a speaker keeps.
	state.Progress = slices.Insert(state.Progress, 0, now)
	state.Progress = state.Progress[:min(len(state.Progress), MaxProgress)]

	return state
}

// ErrRefused is a state no speaker would have made.
var ErrRefused = errors.New("podcasts refused")

// Merge takes in what another speaker knows. It is not passed on: that speaker tells the
// others itself.
func (s *Service) Merge(theirs State) error {
	err := theirs.Check()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}

	s.absorb()
	before := s.store.State()

	changed, err := s.store.Merge(theirs, s.kept())
	if changed {
		s.followPaused(&before)
	}

	return err
}

// Restore takes in the podcasts of a backup, and tells the other speakers. It returns the
// shows it did not follow, the list being full.
func (s *Service) Restore(state State) ([]Show, error) {
	full, err := s.store.Restore(state, s.kept())
	if err == nil {
		s.changed()
	}

	return full, err
}

// Follow follows a show for the household.
func (s *Service) Follow(show Show) error { //nolint:gocritic // hugeParam: the store keeps its own copy
	show.Feed = s.store.MovedTo(show.Feed)

	err := s.store.Follow(show)
	if err == nil {
		s.changed()
	}

	return err
}

// Unfollow stops following a show for the household, and forgets its episodes.
func (s *Service) Unfollow(feed string) error {
	feed = s.store.MovedTo(feed)
	keep := s.kept()

	err := s.store.Unfollow(feed, keep)
	if err != nil {
		return err
	}

	if keep != nil && !keep[feed] {
		s.mu.Lock()
		delete(s.feeds, feed)
		s.mu.Unlock()
	}

	s.changed()

	return nil
}

// Feed is a show with its newest episodes. A feed that does not answer now is given as it
// was read last. A show whose feed moved is read at its new address (Store.Move); At says
// which address that was.
func (s *Service) Feed(ctx context.Context, address string) (Feed, error) {
	address = s.store.MovedTo(address)

	known, found := s.cached(address)
	if found && time.Since(known.at) < feedFresh {
		return known.feed, nil
	}

	select {
	case s.fetches <- struct{}{}:
	case <-ctx.Done():
		return known.feed, orStale(found, ctx.Err())
	}

	defer func() { <-s.fetches }()

	feed, err := fetchFeed(ctx, s.client, address)
	if err != nil {
		s.log.Info("podcast feed not read", "feed", safehttp.LogPrivateURL(address), "err", err)

		return known.feed, orStale(found, fmt.Errorf("%w: %w", ErrUnread, err))
	}

	feed.At = address
	feed = s.goOver(ctx, &feed)
	s.remember(address, &feed)

	return feed, nil
}

// orStale forgets err when there is an older answer to give.
//
//nolint:revive // flag-parameter: whether there is one is what decides.
func orStale(known bool, err error) error {
	if known {
		return nil
	}

	return err
}

// News is the newest episode of every show followed, the newest first. A show whose feed
// does not answer before ctx ends is left out.
func (s *Service) News(ctx context.Context) []Fresh {
	shows := followed(s.store.State().Shows)
	found := make([]*Fresh, len(shows))

	var wait sync.WaitGroup

	for index := range shows {
		show := &shows[index]

		wait.Add(1)
		safego.Go("podcasts.news", func() {
			defer wait.Done()

			feed, err := s.Feed(ctx, show.Feed)
			if err != nil {
				return
			}

			found[index] = &Fresh{
				Feed: feed.At, Show: show.Name, Art: cmp.Or(show.Art, feed.Art), Episode: feed.Episodes[0],
			}
		})
	}

	wait.Wait()

	out := make([]Fresh, 0, len(shows))

	for _, fresh := range found {
		if fresh != nil {
			out = append(out, *fresh)
		}
	}

	slices.SortStableFunc(out, func(a, b Fresh) int {
		return cmp.Compare(b.Episode.Published, a.Episode.Published)
	})

	return out
}

// Play plays an episode, or with an empty one what kind picks, from where it was left.
func (s *Service) Play(ctx context.Context, feed, episode, kind string) error {
	var (
		track *Track
		err   error
	)

	if episode == "" {
		track, err = s.pick(ctx, Pick{Kind: kind, Feed: feed})
	} else {
		track, err = s.episode(ctx, feed, episode)
	}

	if err != nil {
		return err
	}

	goOn := Pick{Kind: PickResume, Feed: feed}

	return s.speaker.PlayPodcast(ctx, track, goOn.Location()) //nolint:wrapcheck // its own words
}

// goOver is the feed at the address feed says it moved to, once that answers with a feed, and
// the household's podcasts go over to it there. A show nothing is kept of, a feed that names
// itself, or a new one that fails or sends back leaves feed as it is.
func (s *Service) goOver(ctx context.Context, feed *Feed) Feed {
	from, there := feed.At, feed.Moved
	if there == "" || there == from || CheckFeed(there) != nil || !s.store.Knows(from) && !s.kept()[from] {
		return *feed
	}

	moved, err := fetchFeed(ctx, s.client, there)
	if err != nil {
		s.log.Info("podcast feed's new address not read", "feed", safehttp.LogPrivateURL(there), "err", err)

		return *feed
	}

	if moved.Moved == from {
		return *feed // two feeds that send to each other: stay, rather than go back and forth
	}

	changed, err := s.store.Move(from, there, feed.Name)
	if err != nil {
		s.log.Warn("podcast feed's move not saved", "err", err)

		return *feed
	}

	if changed {
		s.log.Info("podcast feed moved", "from", safehttp.LogPrivateURL(from), "to", safehttp.LogPrivateURL(there))
		s.changed()
	}

	moved.At = there
	s.remember(there, &moved)

	return moved
}

// kept is the feeds that keep what was heard of them when unfollowed (pinned), at the address
// each moved to.
func (s *Service) kept() map[string]bool {
	pinned := s.pinned()
	if pinned == nil {
		return nil
	}

	out := make(map[string]bool, len(pinned))
	for feed := range pinned {
		out[s.store.MovedTo(feed)] = true
		out[feed] = true
	}

	return out
}

// followPaused moves the episode paused here to where another speaker of the household has
// since left it, when what came in changed its place. Played from its own place, it would repeat
// what was heard there, and its stop would set the household's place back. One heard to its end
// elsewhere stays where it is.
func (s *Service) followPaused(before *State) {
	if s.speaker == nil {
		return
	}

	played := s.speaker.Podcast()
	if played.Track == nil || played.Running || played.Ended {
		return
	}

	at, known := s.heard(played.Track.Feed)[played.Track.Episode]
	if !known || at.Done || slices.Contains(before.Progress, at) {
		return
	}

	place := time.Duration(at.PositionMs) * time.Millisecond
	if place != played.Position.Truncate(time.Millisecond) {
		s.speaker.MovePodcast(played.Track, place)
	}
}

func (s *Service) nudge() {
	select {
	case s.left <- struct{}{}:
	default: // already told
	}
}

// absorb keeps how far the podcasts got that stopped.
func (s *Service) absorb() {
	if s.speaker == nil {
		return
	}

	s.absorbing.Lock()
	defer s.absorbing.Unlock()

	kept := false

	for _, played := range s.speaker.TakePodcasts() {
		kept = s.keep(&played) || kept
	}

	if kept {
		s.changed()
	}
}

// checkpoint keeps the place in the episode that plays, for a power cut. The other speakers
// hear of it once it stops.
func (s *Service) checkpoint() {
	played := s.speaker.Podcast()
	if played.Track != nil && played.Running {
		_ = s.keep(&played)
	}
}

// keep writes how far an episode got; it reports whether there was something to write. One
// left as soon as it began was only tapped, unless it was that short and played to its end: a
// tap keeps nothing of an episode not kept yet, and leaves one heard as heard. An end before
// any of it played is no end.
func (s *Service) keep(played *Played) bool {
	progress := played.progress()
	whole := played.Ended && !played.BrokeOff && played.Position > 0
	kept := s.heard(progress.Feed)[progress.ID]

	if played.Position < nothingHeard && !whole && (kept.Updated == 0 || kept.Done) {
		return false
	}

	err := s.store.Heard(&progress)
	if err != nil {
		if !errors.Is(err, ErrClosed) {
			s.log.Warn("podcast position not saved", "err", err)
		}

		return false
	}

	return true
}

// known is heard with the place of this moment for the episode that plays: asked for again,
// it goes on from there, not from where it was left the time before.
func (s *Service) known(feed string) map[string]Progress {
	played := s.speaker.Podcast()

	s.absorb()

	heard := s.heard(feed)
	if played.Track != nil && played.Track.Feed == feed {
		now := played.progress()
		now.Updated = max(time.Now().UnixMilli(), heard[now.ID].Updated)
		heard[now.ID] = now
	}

	return heard
}

// heard is what is kept of a show's episodes, by their id.
func (s *Service) heard(feed string) map[string]Progress {
	out := map[string]Progress{}

	state := s.store.State()
	for i := range state.Progress {
		if state.Progress[i].Feed == feed {
			out[state.Progress[i].ID] = state.Progress[i]
		}
	}

	return out
}

func (s *Service) cached(address string) (cachedFeed, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	known, ok := s.feeds[address]

	return known, ok
}

func (s *Service) remember(address string, feed *Feed) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, known := s.feeds[address]; !known && len(s.feeds) >= maxFeeds {
		oldest := ""
		for key, entry := range s.feeds {
			if oldest == "" || entry.at.Before(s.feeds[oldest].at) {
				oldest = key
			}
		}

		delete(s.feeds, oldest)
	}

	s.feeds[address] = cachedFeed{feed: *feed, at: time.Now()}
}

// ask answers the speaker's Hooks.Ask.
func (s *Service) ask(claim uint64, location string) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()

	pick, err := ParsePick(location)
	if err != nil {
		s.speaker.FailPodcast(claim, reason(err))

		return
	}

	track, err := s.pick(ctx, pick)
	s.answer(claim, track, err, pick.Feed, pick.Kind)
}

// resume answers the speaker's Hooks.Resume.
func (s *Service) resume(claim uint64, feed, episode string, from time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()

	track, err := s.episode(ctx, feed, episode)
	if err == nil {
		track.Start = from
	}

	s.answer(claim, track, err, feed, "episode")
}

// answer starts the track found for claim, or shows why there is none.
func (s *Service) answer(claim uint64, track *Track, err error, feed, pick string) {
	if err != nil {
		s.log.Warn("podcast did not start", "feed", safehttp.LogPrivateURL(feed), "pick", pick, "err", err)
		s.speaker.FailPodcast(claim, reason(err))

		return
	}

	if s.speaker.StartPodcast(claim, track) {
		s.log.Info("play podcast", "show", track.Show, "episode", track.Title, "from", track.Start)
	}
}

// pick finds the episode a Pick means.
func (s *Service) pick(ctx context.Context, pick Pick) (*Track, error) {
	feed, err := s.Feed(ctx, pick.Feed)
	address := cmp.Or(feed.At, s.store.MovedTo(pick.Feed))
	heard := s.known(address)

	if err == nil {
		episode := choose(pick.Kind, feed.Episodes, heard)

		return s.track(address, &feed, &episode, heard), nil
	}

	if last := lastUnfinished(heard); pick.Kind == PickResume && last != nil {
		return last.track(), nil
	}

	return nil, err
}

// episode finds an episode by its id. One the feed no longer lists is still known while it
// is unfinished.
func (s *Service) episode(ctx context.Context, address, episodeID string) (*Track, error) {
	feed, err := s.Feed(ctx, address)
	address = cmp.Or(feed.At, s.store.MovedTo(address))
	heard := s.known(address)

	if err == nil {
		at := slices.IndexFunc(feed.Episodes, func(x Episode) bool { return x.ID == episodeID })
		if at >= 0 {
			return s.track(address, &feed, &feed.Episodes[at], heard), nil
		}

		err = ErrNoEpisode
	}

	if known := heard[episodeID]; known.URL != "" {
		return known.track(), nil
	}

	return nil, err
}

// track is episode, from where it was left.
func (s *Service) track(address string, feed *Feed, episode *Episode, heard map[string]Progress) *Track {
	track := &Track{
		Feed: address, Episode: episode.ID, URL: episode.URL, Title: episode.Title,
		Show: feed.Name, Art: cmp.Or(episode.Art, feed.Art), Start: 0,
		Duration: time.Duration(episode.DurationMs) * time.Millisecond,
	}

	for _, show := range s.store.State().Shows {
		if show.Feed == address && !show.Gone {
			track.Show = show.Name
		}
	}

	if at := heard[episode.ID]; !at.Done {
		track.Start = time.Duration(at.PositionMs) * time.Millisecond
	}

	return track
}

// track is the episode as its progress remembers it. An unfinished one kept with its place for
// its length, as the speaker did for a feed that gives none, has no known length.
func (p *Progress) track() *Track {
	length := p.DurationMs
	if length <= p.PositionMs {
		length = 0
	}

	return &Track{
		Feed: p.Feed, Episode: p.ID, URL: p.URL, Title: p.Title, Show: p.Show, Art: p.Art,
		Start:    time.Duration(p.PositionMs) * time.Millisecond,
		Duration: time.Duration(length) * time.Millisecond,
	}
}

func lastUnfinished(heard map[string]Progress) *Progress {
	var last *Progress

	for id := range heard {
		left := heard[id]
		if !left.Done && left.URL != "" && (last == nil || left.Updated > last.Updated) {
			last = &left
		}
	}

	return last
}

// reason says in a few words why a podcast did not start, as the player does for a station.
func reason(err error) string {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return "DNS lookup failed"
	}

	if errors.Is(err, ErrNoFeed) || errors.Is(err, ErrNoEpisode) || errors.Is(err, ErrLocation) {
		return "no stream address"
	}

	if _, ok := errors.AsType[safehttp.HTTPStatusError](err); ok {
		return "no stream address"
	}

	return "cannot connect"
}
