// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import "time"

// Track is an episode chosen to play, from where it was left.
type Track struct {
	Feed, Episode    string
	URL              string
	Title, Show, Art string
	Start, Duration  time.Duration
}

// Played is how far a Track got.
type Played struct {
	Track    *Track
	Position time.Duration
	Ended    bool // the file ran to its end
	Running  bool // playing, or buffering on the way to it
}

const (
	// nothingHeard: an episode left this soon was tapped, not listened to.
	nothingHeard = 10 * time.Second
	// endCredits is how much may be left of an episode that counts as heard, and
	// creditShare the largest part of a short one.
	endCredits  = time.Minute
	creditShare = 10
	// cutShort: a file that ended before this many tenths of its length was cut off by its
	// server, and goes on from there the next time.
	cutShort = 8
)

// progress is what is remembered of an episode played this far.
func (p *Played) progress() Progress {
	track := p.Track

	return Progress{
		Feed: track.Feed, ID: track.Episode, Title: track.Title, Show: track.Show, Art: track.Art, URL: track.URL,
		PositionMs: p.Position.Milliseconds(), DurationMs: max(track.Duration, p.Position).Milliseconds(),
		Done: p.done(),
	}
}

func (p *Played) done() bool {
	length := p.Track.Duration
	if length <= 0 {
		return p.Ended
	}

	if p.Ended {
		return p.Position*creditShare >= length*cutShort
	}

	return length-p.Position <= min(endCredits, length/creditShare)
}
