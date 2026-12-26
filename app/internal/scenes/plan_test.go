// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package scenes_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/stein155/soundtap/app/internal/scenes"
)

// house is a household of speakers a, b, c..., each at an address of its own name; change
// sets up what they do.
func house(change func(by map[string]*scenes.Speaker)) []scenes.Speaker {
	ids := []string{"a", "b", "c", "d"}
	all := make([]scenes.Speaker, 0, len(ids))

	for _, id := range ids {
		all = append(all, scenes.Speaker{ID: id, Address: "at-" + id})
	}

	byID := map[string]*scenes.Speaker{}
	for i := range all {
		byID[all[i].ID] = &all[i]
	}

	change(byID)

	return all
}

func on(source string, ids ...string) *scenes.Scene {
	scene := &scenes.Scene{}
	scene.Item.Source = source

	for i, id := range ids {
		scene.Rooms = append(scene.Rooms, scenes.Room{ID: id, Volume: 10 + i})
	}

	return scene
}

func alone(map[string]*scenes.Speaker) {}

func pair(leader, follower *scenes.Speaker) {
	leader.Paired, follower.Paired, follower.Follows = true, true, leader.Address
}

func TestWhoLeads(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		change func(map[string]*scenes.Speaker)
		scene  *scenes.Scene
		self   string
		want   string
		join   []string
	}{
		"the speaker asked":           {alone, on("TUNEIN", "a", "b"), "b", "b", []string{"a"}},
		"the first, asked of another": {alone, on("TUNEIN", "a", "b"), "d", "a", []string{"b"}},
		"nobody there":                {alone, on("TUNEIN", "x"), "a", "", nil},
		"who leads them already": {
			func(by map[string]*scenes.Speaker) { by["b"].Follows = "at-c" },
			on("TUNEIN", "a", "b", "c"), "a", "c",
			[]string{"a", "b"},
		},
		"who can play Spotify": {
			func(by map[string]*scenes.Speaker) { by["b"].Spotify = true },
			on("SPOTIFY", "a", "b"), "a", "b",
			[]string{"a"},
		},
		"whose Spotify account opens the playlist": {
			func(by map[string]*scenes.Speaker) {
				by["a"].Spotify, by["b"].Spotify, by["b"].OpensItem = true, true, true
			},
			on("SPOTIFY", "a", "b"), "a", "b",
			[]string{"a"},
		},
		"Spotify is no matter to radio": {
			func(by map[string]*scenes.Speaker) { by["b"].Spotify = true },
			on("TUNEIN", "a", "b"), "a", "a",
			[]string{"b"},
		},
		"a stereo pair": {
			func(by map[string]*scenes.Speaker) { pair(by["c"], by["b"]) },
			on("TUNEIN", "a", "b", "c"), "a", "c",
			[]string{"a", "b"},
		},
		"a stereo pair linked to Spotify": {
			func(by map[string]*scenes.Speaker) {
				pair(by["c"], by["b"])
				by["a"].Spotify, by["c"].Spotify = true, true
			},
			on("SPOTIFY", "a", "b", "c"), "a", "c",
			[]string{"a", "b"},
		},
		"the half of a pair linked to Spotify does not take the pair over": {
			func(by map[string]*scenes.Speaker) { pair(by["c"], by["b"]); by["b"].Spotify = true },
			on("SPOTIFY", "a", "b", "c"), "a", "c",
			[]string{"a", "b"},
		},
		"a speaker linked to Spotify before a pair that is not": {
			func(by map[string]*scenes.Speaker) { pair(by["c"], by["b"]); by["a"].Spotify = true },
			on("SPOTIFY", "a", "b", "c"), "b", "a",
			nil,
		},
	} {
		plan := scenes.Start(test.scene, house(test.change), test.self)
		if plan.Leader != test.want || !slices.Equal(plan.Join, test.join) {
			t.Errorf("%s: %+v", name, plan)
		}
	}
}

func TestHalfAPairBringsTheOther(t *testing.T) {
	t.Parallel()

	speakers := house(func(by map[string]*scenes.Speaker) { pair(by["a"], by["b"]) })

	plan := scenes.Start(on("TUNEIN", "b"), speakers, "b")
	if plan.Leader != "a" || !slices.Equal(plan.Join, []string{"b"}) ||
		!reflect.DeepEqual(plan.Volume, map[string]int{"a": 10, "b": 10}) {
		t.Fatalf("got %+v", plan)
	}
}

func TestASecondPairStaysApart(t *testing.T) {
	t.Parallel()

	speakers := house(func(by map[string]*scenes.Speaker) {
		pair(by["a"], by["b"])
		pair(by["c"], by["d"])
	})

	plan := scenes.Start(on("TUNEIN", "a", "b", "c", "d"), speakers, "a")
	if plan.Leader != "a" || !slices.Equal(plan.Join, []string{"b"}) || !slices.Equal(plan.Apart, []string{"c", "d"}) {
		t.Fatalf("got %+v", plan)
	}

	if len(plan.Freed) != 0 {
		t.Fatalf("the pair that stays apart was freed: %+v", plan)
	}
}

func TestWhoIsMissingAndWhoIsLetGo(t *testing.T) {
	t.Parallel()

	// c listens to a and takes no part; d follows c's leader too but does.
	speakers := house(func(by map[string]*scenes.Speaker) { by["c"].Follows, by["d"].Follows = "at-a", "at-a" })

	plan := scenes.Start(on("TUNEIN", "a", "x", "d"), speakers, "b")
	if plan.Leader != "a" || !slices.Equal(plan.Missing, []string{"x"}) {
		t.Fatalf("got %+v", plan)
	}

	if !reflect.DeepEqual(plan.Freed, map[string][]string{"a": {"c"}}) {
		t.Fatalf("freed %+v", plan.Freed)
	}
}

// A speaker of the scene that listens to one outside it just leaves; that one plays on.
func TestTheLeaderOutsideTheSceneIsLeftAlone(t *testing.T) {
	t.Parallel()

	speakers := house(func(by map[string]*scenes.Speaker) { by["a"].Follows, by["b"].Follows = "at-d", "at-d" })

	plan := scenes.Start(on("TUNEIN", "a"), speakers, "a")
	if plan.Leader != "a" || len(plan.Freed) != 0 || len(plan.Join) != 0 {
		t.Fatalf("got %+v", plan)
	}
}

func TestAKeptListenerIsNotLetGo(t *testing.T) {
	t.Parallel()

	plan := scenes.Plan{Freed: map[string][]string{"a": {"b", "c"}}}

	if !plan.Keep("b") || !reflect.DeepEqual(plan.Freed, map[string][]string{"a": {"c"}}) {
		t.Fatalf("freed %+v", plan.Freed)
	}

	if !plan.Keep("c") || plan.Keep("c") || len(plan.Freed) != 0 {
		t.Fatalf("freed %+v", plan.Freed)
	}
}
