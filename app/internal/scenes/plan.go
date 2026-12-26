// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package scenes

import (
	"maps"
	"slices"
)

// Speaker is one that answered, as a scene that starts finds it.
type Speaker struct {
	ID string
	// Address is where the others reach it, and Follows the address of the speaker whose
	// stream it plays, "" when it plays its own.
	Address, Follows string
	// Paired: it plays one channel of a stereo pair (ADR 0107).
	Paired bool
	// Spotify: it can play from Spotify by itself.
	Spotify bool
	// OpensItem: its Spotify account opens the scene's Spotify item. Of two accounts, only
	// the one a private playlist is shared with may.
	OpensItem bool
}

// Plan is who does what in a scene that starts. Every speaker is named by its id.
type Plan struct {
	// Leader plays the music, and Join is who joins it. "" when none can play.
	Leader string
	Join   []string
	// Volume is how loud each of them plays: the scene's speakers, and the other half of a
	// stereo pair the scene names one half of.
	Volume map[string]int
	// Missing did not answer. Apart answered but cannot join: a stereo pair is a group of
	// its own, so a second one, or one beside a leader linked to Spotify, would have to be
	// broken up.
	Missing, Apart []string
	// Freed is, per speaker of the scene that has other speakers listening to it, who those
	// are. They take no part, so they are let go before it plays something else.
	Freed map[string][]string
}

// Keep leaves a listener that would be let go where it is, and reports whether there was one.
func (p *Plan) Keep(listener string) bool {
	for speakerID, listeners := range p.Freed {
		i := slices.Index(listeners, listener)
		if i < 0 {
			continue
		}

		p.Freed[speakerID] = slices.Delete(listeners, i, i+1)
		if len(p.Freed[speakerID]) == 0 {
			delete(p.Freed, speakerID)
		}

		return true
	}

	return false
}

// household answers questions about the speakers there are.
type household struct {
	byID map[string]*Speaker
	all  []Speaker
}

func householdOf(speakers []Speaker) household {
	byID := map[string]*Speaker{}
	for i := range speakers {
		byID[speakers[i].ID] = &speakers[i]
	}

	return household{byID: byID, all: speakers}
}

// followers are who listens to a speaker.
func (h *household) followers(speakerID string) []string {
	var out []string

	leader := h.byID[speakerID]

	for i := range h.all {
		if h.all[i].ID != speakerID && h.all[i].Follows != "" && h.all[i].Follows == leader.Address {
			out = append(out, h.all[i].ID)
		}
	}

	return out
}

// partner is the other half of the stereo pair a speaker is in, "" when it is in none.
func (h *household) partner(speakerID string) string {
	one := h.byID[speakerID]
	if !one.Paired {
		return ""
	}

	for i := range h.all {
		other := &h.all[i]
		if other.ID == speakerID || !other.Paired {
			continue
		}

		if one.Follows != "" && one.Follows == other.Address || other.Follows != "" && other.Follows == one.Address {
			return other.ID
		}
	}

	return ""
}

// Start plans scene for the speakers that answered. self is the speaker that starts it.
func Start(scene *Scene, speakers []Speaker, self string) Plan {
	house := householdOf(speakers)
	plan := Plan{
		Leader: "", Join: nil, Volume: map[string]int{}, Missing: nil, Apart: nil, Freed: map[string][]string{},
	}

	var order []string // who takes part, as the scene names them

	for _, room := range scene.Rooms {
		if house.byID[room.ID] == nil {
			plan.Missing = append(plan.Missing, room.ID)

			continue
		}

		order = append(order, room.ID)
		plan.Volume[room.ID] = room.Volume
	}

	// A pair plays as one, so half of one brings the other half along.
	for _, speakerID := range slices.Clone(order) {
		other := house.partner(speakerID)
		if _, named := plan.Volume[other]; other != "" && !named {
			order = append(order, other)
			plan.Volume[other] = plan.Volume[speakerID]
		}
	}

	plan.Leader = house.leader(order, self, scene.Item.Source == sourceSpotify)
	if plan.Leader == "" {
		return plan
	}

	for _, speakerID := range order {
		other := house.partner(speakerID)

		switch {
		case speakerID == plan.Leader:
		case other != "" && other != plan.Leader:
			plan.Apart = append(plan.Apart, speakerID)
			delete(plan.Volume, speakerID)
		default:
			plan.Join = append(plan.Join, speakerID)
		}
	}

	for speakerID := range maps.Keys(plan.Volume) {
		gone := slices.DeleteFunc(house.followers(speakerID), func(follower string) bool {
			_, takesPart := plan.Volume[follower]

			return takesPart
		})
		if len(gone) > 0 {
			plan.Freed[speakerID] = gone
		}
	}

	return plan
}

// sourceSpotify is the source of an item only a speaker linked to Spotify can start.
const sourceSpotify = "SPOTIFY"

// leader picks who plays the music, of the speakers in order. When the music comes from
// Spotify, one linked to it, as no other can start it. Then a stereo pair, which cannot join
// another speaker; one leading most of the others already, so they play on without a gap;
// the speaker that was asked; or else the first the scene names. A pair's follower never
// leads: the pair's presets and alarms are its leader's.
//
//nolint:revive // flag-parameter: spotify is part of the question
func (h *household) leader(order []string, self string, spotify bool) string {
	best, most := "", -1

	for _, speakerID := range order {
		one, other := h.byID[speakerID], h.partner(speakerID)
		if other != "" && one.Follows == h.byID[other].Address {
			continue // the pair's follower
		}

		score := 0

		for _, follower := range h.followers(speakerID) {
			if slices.Contains(order, follower) {
				score += scoreFollower
			}
		}

		if speakerID == self {
			score += scoreSelf
		}

		if spotify {
			score += spotifyScore(one)
		}

		if other != "" {
			score += scorePair
		}

		if score > most {
			best, most = speakerID, score
		}
	}

	return best
}

// How much each reason to lead counts: each more than all the ones below it together.
const (
	scoreSelf     = 1
	scoreFollower = 2
	scorePair     = 1000
	scoreSpotify  = 10000
)

// spotifyScore is what one gets towards leading music from Spotify: linked to it, and more
// when its account opens the scene's item.
func spotifyScore(one *Speaker) int {
	switch {
	case one.Spotify && one.OpensItem:
		return scoreSpotify + scoreOpensItem
	case one.Spotify:
		return scoreSpotify
	default:
		return 0
	}
}

// scoreOpensItem is what a linked speaker whose account opens the scene's Spotify item gets
// on top of scoreSpotify: with two accounts, the one that has the playlist plays it. Half of
// scoreSpotify, it outweighs every reason that counts less than scoreSpotify, together.
const scoreOpensItem = scoreSpotify / 2
