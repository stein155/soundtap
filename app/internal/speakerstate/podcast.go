// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package speakerstate

import (
	"cmp"
	"context"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/upnp"
)

// A podcast plays as a media file, on the UPNP source (ADR 0148): pause, seek and the
// position come with it. This file adds what a file from a media server does not have: the
// choice of the episode when a preset asks for a show, and where it was left.

// SetPodcasts registers the hooks. Without them a podcast on a preset does nothing.
func (s *Speaker) SetPodcasts(hooks podcasts.Hooks) {
	s.lock()
	s.podcastHooks = hooks
	s.unlock()
}

// askPodcastLocked takes the amp for a show at once, as a Spotify preset does, and returns
// the func that has its episode looked up. The caller holds the lock.
func (s *Speaker) askPodcastLocked(preset *Preset, slot int) func() {
	ask := s.podcastHooks.Ask
	if ask == nil {
		return nil
	}

	location := preset.Location

	return s.awaitPodcastLocked(preset, slot, func(claim uint64) { ask(claim, location) })
}

// awaitPodcastLocked takes the amp for the show of preset, and returns the func that has find
// look its episode up. The caller holds the lock.
func (s *Speaker) awaitPodcastLocked(preset *Preset, slot int, find func(claim uint64)) func() {
	// Without a location the player waits.
	s.applySourceLocked(sourceUPnP, "", preset.Name, preset.Art)
	s.selectedSlot = slot
	s.upnp.ask = preset.Location
	claim, changed := s.selectionGen, s.onPlayChange

	return func() {
		if changed != nil {
			changed()
		}

		safego.Go("speakerstate.podcast", func() { find(claim) })
	}
}

// resumePodcast is ResumeIf for a podcast: the episode that played is looked up again and
// goes on from what.Position, followed as a podcast. Its key stays the one selected while it
// still holds the show; otherwise the show goes on as one started from the page does. An
// episode that was still being looked up is asked for again as it was.
func (s *Speaker) resumePodcast(origin speaker.Origin, what *Resume, approve func(*StatusSnapshot) bool) bool {
	// change holds the lock for both.
	return s.change(origin, func(status *StatusSnapshot) bool {
		return s.podcastHooks.Resume != nil && approve(status)
	}, func() func() {
		feed, episode, from, slot := what.Podcast.Feed, what.Podcast.Episode, what.Position, what.Slot
		show, resume := s.presets[slot], s.podcastHooks.Resume

		// A location that is no pick has no feed, and so is not the show's either.
		pick, _ := podcasts.ParsePick(show.Location)
		if show.Source != podcasts.Source || pick.Feed != feed {
			goOn := podcasts.Pick{Kind: podcasts.PickResume, Feed: feed}
			show, slot = Preset{Location: goOn.Location(), Name: what.Name, Art: what.Art}, 0
		}

		if episode == "" {
			return s.askPodcastLocked(&show, slot)
		}

		return s.awaitPodcastLocked(&show, slot, func(claim uint64) { resume(claim, feed, episode, from) })
	})
}

// podcastAgainLocked is PLAY on a podcast that did not start or that ended: what was asked
// for is asked for again. Nil for anything else. The caller holds the lock.
func (s *Speaker) podcastAgainLocked(key string) func() {
	if key != keyPlay && key != keyPlayPause {
		return nil
	}

	if s.source != sourceUPnP || s.upnp.ask == "" || s.playStatus != stateStop {
		return nil
	}

	return s.askPodcastLocked(&Preset{Location: s.upnp.ask, Name: s.station, Art: s.art}, s.selectedSlot)
}

// StartPodcast plays track for the claim an Ask came with. It reports false when the
// speaker has moved on to something else since.
func (s *Speaker) StartPodcast(claim uint64, track *podcasts.Track) bool {
	s.lock()

	if !s.claimedLocked(claim) {
		s.unlock()

		return false
	}

	s.playPodcastLocked(track)

	notify := s.onPlayChange
	s.unlock()

	if notify != nil {
		notify()
	}

	return true
}

// FailPodcast shows the podcast of claim as failed, with why in a few words.
func (s *Speaker) FailPodcast(claim uint64, reason string) {
	s.lock()

	if !s.claimedLocked(claim) {
		s.unlock()

		return
	}

	s.playStatus, s.failedGen, s.failReason = stateStop, s.playGen, reason
	notify := s.onPlayChange
	s.unlock()

	if notify != nil {
		notify()
	}
}

// claimedLocked: the speaker still waits for the episode of claim.
func (s *Speaker) claimedLocked(claim uint64) bool {
	return s.source == sourceUPnP && s.upnp.ask != "" && s.location == "" && s.selectionGen == claim
}

// PlayPodcast wakes the speaker and plays track. ask is what the show starts with when it
// is asked for again.
func (s *Speaker) PlayPodcast(ctx context.Context, track *podcasts.Track, ask string) error {
	err := live(ctx)
	if err != nil {
		return err
	}

	s.Wake(ctx)
	s.change(speaker.OriginOf(ctx), nil, func() func() {
		s.applySourceLocked(sourceUPnP, "", track.Show, track.Art)
		s.upnp.ask = ask
		s.playPodcastLocked(track)

		return s.onPlayChange
	})

	return nil
}

func (s *Speaker) playPodcastLocked(track *podcasts.Track) {
	s.location = track.URL
	s.track, s.artist, s.station = track.Title, track.Show, track.Show
	s.art = cmp.Or(track.Art, s.art)
	s.startAt = track.Start
	s.upnp = localUPnPPlayback{active: true, duration: track.Duration, podcast: track, ask: s.upnp.ask}
	s.podcastSaved = track.Start
	s.playGen++
	s.selectionGen++

	if s.playStatus != statePause {
		s.playStatus = stateBuffering
	}
}

// MovePodcast puts track at place while it is paused, as a seek does: another speaker went on
// with it. Once it plays again, or something else took its place, it stays as it is. So does
// one whose stop TakePodcasts has not handed over yet: what the household keeps is older.
func (s *Speaker) MovePodcast(track *podcasts.Track, place time.Duration) {
	s.lock()
	defer s.unlock()

	if s.source != sourceUPnP || s.upnp.podcast != track || s.playStatus != statePause || s.upnp.ended ||
		len(s.podcastsLeft) > 0 {
		return
	}

	// Kept by the speaker that left it there: standby has nothing new to keep.
	s.startAt, s.podcastSaved = place, place
	s.playGen++
	s.selectionGen++
}

// lastBit is what a skip ahead leaves of an episode.
const lastBit = 2 * time.Second

// SkipPodcast moves the podcast that plays by step, back or ahead. It reports false when
// no podcast plays.
func (s *Speaker) SkipPodcast(ctx context.Context, step time.Duration) (bool, error) {
	s.lock()

	if s.source != sourceUPnP || s.upnp.podcast == nil {
		s.unlock()

		return false, nil
	}

	s.transportAckUntil = time.Now().Add(TransportAckWindow)
	position := s.localUPnPPositionLocked()
	target := max(0, position+step)
	// Ahead stops just before the end: past it there is nothing to play.
	last := max(s.upnp.duration, position) - lastBit
	stay := s.upnp.duration > 0 && step > 0 && position >= last

	if s.upnp.duration > 0 && step > 0 {
		target = min(target, last)
	}

	s.unlock()

	if stay {
		return true, nil
	}

	_, err := s.SeekLocalUPnP(ctx, target)

	return true, err
}

// checkPodcastSeekLocked: a feed can leave out an episode's length, and then any place in
// it can be asked for.
func (s *Speaker) checkPodcastSeekLocked(target time.Duration) error {
	// With its advertisements an episode can be past the length its feed gave.
	length := max(s.upnp.duration, s.localUPnPPositionLocked())
	if target < 0 || (s.upnp.duration > 0 && target >= length) {
		return upnp.ErrSeekTarget
	}

	return nil
}

// holdPodcastLocked keeps how far a podcast got before its status changes, so a stream that
// drops or stalls goes on from there.
func (s *Speaker) holdPodcastLocked() {
	if s.source == sourceUPnP && s.upnp.podcast != nil && s.playStatus == statePlay {
		s.startAt = s.localUPnPPositionLocked()
	}
}

// Podcast is the podcast that plays or is paused, and how far it is; its Track is nil when
// something else is on.
func (s *Speaker) Podcast() podcasts.Played {
	s.lock()
	defer s.unlock()

	return s.podcastLocked()
}

func (s *Speaker) podcastLocked() podcasts.Played {
	if s.source != sourceUPnP || s.upnp.podcast == nil {
		return podcasts.Played{}
	}

	return podcasts.Played{
		Track: s.upnp.podcast, Position: s.localUPnPPositionLocked(), Ended: s.upnp.ended,
		BrokeOff: s.upnp.brokeOff, Running: s.playStatus == statePlay || s.playStatus == stateBuffering,
	}
}

// leftPodcastLocked is unlock's part: was is the podcast as lock found it. When it stopped,
// or made way, how far it got is kept for TakePodcasts, and it returns the hook to call.
func (s *Speaker) leftPodcastLocked(was *podcasts.Played) func() {
	if was.Track == nil {
		return nil
	}

	now := s.podcastLocked()

	still := now.Track == was.Track
	if still && (now.Running || !was.Running) {
		return nil
	}

	left := *was
	if still {
		left = now
	}

	if left.Position == s.podcastSaved && !left.Ended {
		return nil // nothing of it was heard since it was last kept
	}

	s.podcastsLeft = append(s.podcastsLeft, left)

	if still {
		s.podcastSaved = left.Position
	}

	return s.podcastHooks.Left
}

// TakePodcasts hands over, in order, how far the podcasts got that stopped since the last
// call.
func (s *Speaker) TakePodcasts() []podcasts.Played {
	s.lock()
	defer s.unlock()

	left := s.podcastsLeft
	s.podcastsLeft = nil

	return left
}

// podcastRefLocked names the episode in now playing; empty for anything else. While the
// episode is looked up, or when that failed, only the show is known.
func (s *Speaker) podcastRefLocked() speaker.Podcast {
	if s.source != sourceUPnP {
		return speaker.Podcast{}
	}

	if s.upnp.podcast == nil {
		pick, err := podcasts.ParsePick(s.upnp.ask)
		if err != nil {
			return speaker.Podcast{}
		}

		return speaker.Podcast{Feed: pick.Feed}
	}

	return speaker.Podcast{Feed: s.upnp.podcast.Feed, Episode: s.upnp.podcast.Episode}
}
