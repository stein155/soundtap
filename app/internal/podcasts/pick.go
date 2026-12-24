// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"errors"
	"strings"
)

// Source is the source a preset, an alarm or the recent list names a podcast by. What plays
// is a media file like any other; only the choice of the episode is the podcast's.
const Source = "PODCAST"

// What a preset or an alarm starts of a show.
const (
	// PickNew is the newest episode not heard yet.
	PickNew = "new"
	// PickResume goes on with the episode listened to last.
	PickResume = "resume"
	// PickLatest is always the newest, heard or not.
	PickLatest = "latest"
)

// maxFeedURL leaves a location (the pick and the feed) within what a preset holds.
const maxFeedURL = 1000

// ErrLocation: a location that is no pick of a show.
var ErrLocation = errors.New("podcast location must be new:, resume: or latest: and the feed's public http(s) address")

// Pick is what to start: a kind of episode of the show at Feed.
type Pick struct{ Kind, Feed string }

// Location is the pick as a preset, an alarm or a backup keeps it.
func (p Pick) Location() string { return p.Kind + ":" + p.Feed }

// ParsePick reads a Location.
func ParsePick(location string) (Pick, error) {
	kind, feed, _ := strings.Cut(location, ":")

	switch kind {
	case PickNew, PickResume, PickLatest:
	default:
		return Pick{}, ErrLocation
	}

	err := CheckFeed(feed)
	if err != nil {
		return Pick{}, ErrLocation
	}

	return Pick{Kind: kind, Feed: feed}, nil
}

// CheckFeed accepts the address of a show's feed.
func CheckFeed(feed string) error {
	if len(feed) > maxFeedURL {
		return errAddress
	}

	return CheckURL(feed)
}

// choose is the episode a pick means, given what was heard. The episodes come newest first
// and there is at least one.
func choose(kind string, episodes []Episode, heard map[string]Progress) Episode {
	switch kind {
	case PickLatest:
		return episodes[0]
	case PickResume:
		var last Progress

		found := -1

		for i := range episodes {
			at, ok := heard[episodes[i].ID]
			if ok && !at.Done && at.Updated > last.Updated {
				last, found = at, i
			}
		}

		if found >= 0 {
			return episodes[found]
		}
	default: // PickNew
	}

	for i := range episodes {
		if !heard[episodes[i].ID].Done {
			return episodes[i]
		}
	}

	// All of them heard: the newest again, over a key that does nothing.
	return episodes[0]
}
