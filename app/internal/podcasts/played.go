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
	// BrokeOff: its connection gave out before the length its server gave, or the server gave
	// none, so Ended may be short of the file's own end.
	BrokeOff bool
	Running  bool // playing, or buffering on the way to it
}

const (
	// nothingHeard: an episode left this soon was tapped, not listened to.
	nothingHeard = 10 * time.Second
	// endCredits is how much may be left of an episode that counts as heard, and
	// creditShare the largest part of a short one.
	endCredits  = time.Minute
	creditShare = 10
	// cutShort: a file whose connection broke off before this many tenths of its length was
	// cut off, and goes on from there the next time.
	cutShort = 8
)

// progress is what is remembered of an episode played this far. With its advertisements it
// can run past the length its feed gives; one whose feed gives none keeps none.
func (p *Played) progress() Progress {
	track := p.Track

	length := track.Duration
	if length > 0 {
		length = max(length, p.Position)
	}

	return Progress{
		Feed: track.Feed, ID: track.Episode, Title: track.Title, Show: track.Show, Art: track.Art, URL: track.URL,
		PositionMs: p.Position.Milliseconds(), DurationMs: length.Milliseconds(),
		Done: p.done(),
	}
}

// done: the file ran to its own end, whatever length its feed gave, or it was left in its
// end credits. One whose connection broke off counts once it got near the feed's length.
func (p *Played) done() bool {
	if p.Ended && !p.BrokeOff {
		return true
	}

	length := p.Track.Duration
	if length <= 0 {
		return p.Ended
	}

	if p.Ended {
		return p.Position*creditShare >= length*cutShort
	}

	return length-p.Position <= min(endCredits, length/creditShare)
}
