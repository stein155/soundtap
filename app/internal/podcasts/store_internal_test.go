// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"
)

const (
	feedA = "https://feeds.example.org/a.xml"
	feedB = "https://feeds.example.org/b.xml"
)

// storeAt is a store whose clock says at, and moves on when at does.
func storeAt(t *testing.T, at *time.Time) *Store {
	t.Helper()

	store := Open(filepath.Join(t.TempDir(), "podcasts.json"))
	store.now = func() time.Time { return *at }
	store.synced = func() bool { return true }

	return store
}

func christmas() time.Time { return time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC) }

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func merge(t *testing.T, into, from *Store) bool {
	t.Helper()

	changed, err := into.Merge(from.State(), nil)
	must(t, err)

	return changed
}

func TestStoreKeepsItsStateOverARestart(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)
	must(t, store.Follow(Show{Feed: feedA, Name: "A", Art: "", Gone: false, Updated: 0}))
	must(t, store.Heard(&Progress{Feed: feedA, ID: "1", Title: "One", PositionMs: 60000, DurationMs: 120000}))

	again := Open(store.path)
	if got := again.State(); !reflect.DeepEqual(got, store.State()) || len(got.Shows) != 1 || len(got.Progress) != 1 {
		t.Errorf("after a restart %+v", got)
	}
}

func TestStoreWritesOnlyChanges(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)
	must(t, store.Follow(Show{Feed: feedA, Name: "A"}))

	must(t, os.Remove(store.path))
	must(t, store.Follow(Show{Feed: feedA, Name: "A"}))
	must(t, store.Unfollow(feedB, nil))

	if merge(t, store, store) {
		t.Error("its own state changed it")
	}

	_, err := os.Stat(store.path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("written without a change: %v", err)
	}
}

// Two speakers that each heard and followed something apart end up the same, whichever asks
// first, and the newest change of each thing wins.
func TestMergeNewestWins(t *testing.T) {
	t.Parallel()

	now := christmas()
	kitchen, bedroom := storeAt(t, &now), storeAt(t, &now)
	must(t, kitchen.Follow(Show{Feed: feedA, Name: "A"}))
	must(t, kitchen.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 1000}))
	merge(t, bedroom, kitchen)

	now = now.Add(time.Minute)

	must(t, bedroom.Unfollow(feedA, nil))
	must(t, bedroom.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 5000}))
	must(t, kitchen.Follow(Show{Feed: feedB, Name: "B"}))

	merge(t, kitchen, bedroom)
	merge(t, bedroom, kitchen)

	got := kitchen.State()
	if !reflect.DeepEqual(got, bedroom.State()) {
		t.Fatalf("they differ:\n%+v\n%+v", got, bedroom.State())
	}

	if shows := followed(got.Shows); len(shows) != 1 || shows[0].Feed != feedB {
		t.Errorf("followed %+v", shows)
	}

	if len(got.Progress) != 1 || got.Progress[0].PositionMs != 5000 {
		t.Errorf("progress %+v", got.Progress)
	}
}

func TestMergeSettlesATieAlike(t *testing.T) {
	t.Parallel()

	now := christmas()
	one, two := storeAt(t, &now), storeAt(t, &now)
	must(t, one.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 1000}))
	must(t, two.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 2000}))

	was := one.State()

	merge(t, one, two)

	_, err := two.Merge(was, nil)
	must(t, err)

	if !reflect.DeepEqual(one.State(), two.State()) {
		t.Errorf("they differ: %+v %+v", one.State(), two.State())
	}
}

// A speaker has no clock of its own: before the network gives it one it is 1970.
func TestAChangeBeforeTheClockIsSetStillWins(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)
	must(t, store.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 1000}))

	was := store.State()
	now = time.Unix(60, 0)
	store.synced = func() bool { return false }

	must(t, store.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 2000}))

	_, err := store.Merge(was, nil)
	must(t, err)

	if got := store.State().Progress[0].PositionMs; got != 2000 {
		t.Errorf("position %d", got)
	}
}

// Until NTP sets it, a speaker's clock stands at the time its build was made, months back,
// or where a power cut left it. What the other speakers changed since is not the future.
func TestAClockBehindTakesLaterChanges(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	store := storeAt(t, &now)
	store.synced = func() bool { return false }
	later := christmas().UnixMilli()

	changed, err := store.Merge(State{
		Shows:    []Show{{Feed: feedA, Name: "A", Updated: later}},
		Progress: []Progress{{Feed: feedA, ID: "1", PositionMs: 1000, DurationMs: 2000, Updated: later}},
	}, nil)
	if !changed || err != nil {
		t.Fatalf("changed %v, %v", changed, err)
	}

	// What is heard here after it is the newer change, whatever this clock says.
	must(t, store.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 1500, DurationMs: 2000}))

	if got := store.State().Progress[0]; got.PositionMs != 1500 || got.Updated <= later {
		t.Errorf("heard here after it: %+v, want stamped past %d", got, later)
	}

	// So is an episode this speaker hears first: it must not lose to an older record of it
	// that another speaker stamped by the right clock.
	must(t, store.Heard(&Progress{Feed: feedA, ID: "2", PositionMs: 500, DurationMs: 2000}))

	_, err = store.Merge(State{
		Shows:    nil,
		Progress: []Progress{{Feed: feedA, ID: "2", PositionMs: 100, DurationMs: 2000, Updated: later}},
	}, nil)
	must(t, err)

	at := slices.IndexFunc(store.State().Progress, func(x Progress) bool { return x.ID == "2" })
	if at < 0 || store.State().Progress[at].PositionMs != 500 {
		t.Errorf("episode 2 is not what was heard here last: %+v", store.State().Progress)
	}
}

// A stamp no clock gives is taken from nobody, set clock or not: every change after it
// would count up from it.
func TestMergeLeavesOutWhatNoClockStamps(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	store := storeAt(t, &now)
	store.synced = func() bool { return false }

	changed, err := store.Merge(State{
		Shows: []Show{{Feed: feedA, Name: "A", Updated: 1<<63 - 1}}, Progress: nil,
	}, nil)
	if changed || err != nil {
		t.Errorf("changed %v, %v", changed, err)
	}
}

// What was taken stamped far ahead while the clock was not set goes once it is: it would
// win from every later change for as long as it is ahead.
func TestStampedFarAheadIsDroppedOnceTheClockIsSet(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	store := storeAt(t, &now)
	store.synced = func() bool { return false }
	ahead := christmas().Add(1000 * 24 * time.Hour).UnixMilli()

	_, err := store.Merge(State{
		Shows:    nil,
		Progress: []Progress{{Feed: feedA, ID: "1", PositionMs: 1000, DurationMs: 2000, Updated: ahead}},
	}, nil)
	must(t, err)

	now = christmas()
	store.synced = func() bool { return true }

	changed, err := store.Merge(State{Shows: nil, Progress: nil}, nil)
	if !changed || err != nil {
		t.Fatalf("changed %v, %v", changed, err)
	}

	if got := Open(store.path).State().Progress; len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
}

func TestMergeLeavesOutTheFuture(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)
	ahead := now.Add(48 * time.Hour).UnixMilli()

	changed, err := store.Merge(State{Shows: []Show{{Feed: feedA, Name: "A", Updated: ahead}}, Progress: nil}, nil)
	if changed || err != nil {
		t.Errorf("changed %v, %v", changed, err)
	}
}

func TestStoreLimits(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)

	for n := range MaxShows {
		must(t, store.Follow(Show{Feed: fmt.Sprintf("https://feeds.example.org/%d", n), Name: "x"}))
	}

	err := store.Follow(Show{Feed: feedA, Name: "A"})
	if !errors.Is(err, ErrFull) {
		t.Errorf("one too many: %v", err)
	}

	for n := range MaxProgress + 5 {
		now = now.Add(time.Second)

		must(t, store.Heard(&Progress{Feed: feedA, ID: strconv.Itoa(n), PositionMs: 1}))
	}

	got := store.State()
	if len(got.Progress) != MaxProgress || got.Progress[0].ID != strconv.Itoa(MaxProgress+4) {
		t.Errorf("%d episodes, first %s", len(got.Progress), got.Progress[0].ID)
	}

	must(t, got.Check())
}

func TestStoreClosedAndUnreadable(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)
	must(t, store.Close())

	err := store.Follow(Show{Feed: feedA, Name: "A"})
	if !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: %v", err)
	}

	unreadable := Open(t.TempDir()) // a directory
	if unreadable.LoadErr() == nil || unreadable.Follow(Show{Feed: feedA, Name: "A"}) == nil {
		t.Error("a file that cannot be read was written over")
	}
}

func TestCheckRefusesWhatNoSpeakerMakes(t *testing.T) {
	t.Parallel()

	for name, state := range map[string]State{
		"private feed":  {Shows: []Show{{Feed: "http://192.168.1.2/a.xml", Name: "A"}}},
		"no name":       {Shows: []Show{{Feed: feedA}}},
		"local episode": {Progress: []Progress{{Feed: feedA, ID: "2", URL: "file:///x"}}},
		"no id":         {Progress: []Progress{{Feed: feedA}}},
		"before zero":   {Progress: []Progress{{Feed: feedA, ID: "1", PositionMs: -1}}},
	} {
		if state.Check() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestPick(t *testing.T) {
	t.Parallel()

	episodes := []Episode{{ID: "3"}, {ID: "2"}, {ID: "1"}}
	left := func(id string, done bool, updated int64) Progress {
		return Progress{ID: id, Done: done, Updated: updated}
	}

	for _, test := range []struct {
		kind  string
		heard []Progress
		want  string
	}{
		{PickNew, nil, "3"},
		{PickNew, []Progress{left("3", true, 5)}, "2"},
		{PickNew, []Progress{left("3", false, 5)}, "3"},
		{PickNew, []Progress{left("3", true, 5), left("2", true, 6), left("1", true, 7)}, "3"},
		{PickResume, nil, "3"},
		{PickResume, []Progress{left("1", false, 5), left("2", false, 4)}, "1"},
		{PickResume, []Progress{left("3", true, 9)}, "2"},
		{PickLatest, []Progress{left("3", true, 5), left("2", false, 6)}, "3"},
	} {
		heard := map[string]Progress{}
		for _, at := range test.heard {
			heard[at.ID] = at
		}

		if got := choose(test.kind, episodes, heard); got.ID != test.want {
			t.Errorf("%s with %+v: %s, want %s", test.kind, test.heard, got.ID, test.want)
		}
	}

	for _, location := range []string{"", "new", "old:" + feedA, "new:ftp://x.org/a", "new:http://10.0.0.1/a"} {
		_, err := ParsePick(location)
		if err == nil {
			t.Errorf("%q is a pick", location)
		}
	}

	pick, err := ParsePick("new:" + feedA)
	if err != nil || pick != (Pick{Kind: PickNew, Feed: feedA}) || pick.Location() != "new:"+feedA {
		t.Errorf("%+v %v", pick, err)
	}
}

func TestDone(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		length, at      time.Duration
		ended, brokeOff bool
		want            bool
	}{
		{time.Hour, 59*time.Minute + 30*time.Second, false, false, true}, // the credits
		{time.Hour, 58 * time.Minute, false, false, false},
		{5 * time.Minute, 4 * time.Minute, false, false, false},
		{time.Hour, 55 * time.Minute, true, false, true}, // shorter than its feed says
		{time.Hour, 10 * time.Minute, true, false, true}, // far shorter than its feed says
		{time.Hour, 55 * time.Minute, true, true, true},  // broke off near the feed's length
		{time.Hour, 10 * time.Minute, true, true, false}, // its connection broke off
		{0, 10 * time.Minute, true, false, true},
		{0, 10 * time.Minute, true, true, true},
		{0, 10 * time.Minute, false, false, false},
	} {
		played := Played{
			Track: &Track{Duration: test.length}, Position: test.at, Ended: test.ended, BrokeOff: test.brokeOff,
		}
		if got := played.progress().Done; got != test.want {
			t.Errorf("%+v: done %v", test, got)
		}
	}
}

// An unfollowed show takes what was heard of its episodes along, on every speaker, unless a
// preset still starts it. A place left in it after the unfollow stays.
func TestUnfollowForgetsTheEpisodes(t *testing.T) {
	t.Parallel()

	const feedC = "https://feeds.example.org/c.xml" // never followed

	now := christmas()
	kitchen, bedroom := storeAt(t, &now), storeAt(t, &now)
	must(t, kitchen.Follow(Show{Feed: feedA, Name: "A"}))
	must(t, kitchen.Follow(Show{Feed: feedB, Name: "B"}))
	must(t, kitchen.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 1000, DurationMs: 9000}))
	must(t, kitchen.Heard(&Progress{Feed: feedA, ID: "2", Done: true}))
	must(t, kitchen.Heard(&Progress{Feed: feedB, ID: "1", PositionMs: 1000, DurationMs: 9000}))
	must(t, kitchen.Heard(&Progress{Feed: feedC, ID: "1", PositionMs: 1000, DurationMs: 9000}))
	merge(t, bedroom, kitchen)

	now = now.Add(time.Minute)
	preset := map[string]bool{feedB: true} // the kitchen's

	must(t, kitchen.Unfollow(feedA, map[string]bool{}))
	must(t, kitchen.Unfollow(feedB, preset))

	feeds := func(store *Store) []string {
		progress := store.State().Progress

		out := make([]string, 0, len(progress))
		for _, at := range progress {
			out = append(out, at.Feed+" "+at.ID)
		}

		slices.Sort(out)

		return out
	}

	want := []string{feedB + " 1", feedC + " 1"}
	if got := feeds(kitchen); !slices.Equal(got, want) {
		t.Fatalf("after the unfollow %v, want %v", got, want)
	}

	// The bedroom, which still has the episodes, does not bring them back, and forgets them too.
	changed, err := kitchen.Merge(bedroom.State(), preset)
	if changed || err != nil {
		t.Errorf("took them back: %v %v", changed, err)
	}

	_, err = bedroom.Merge(kitchen.State(), map[string]bool{})
	must(t, err)

	changed, err = kitchen.Merge(bedroom.State(), preset)
	if changed || err != nil {
		t.Errorf("took them back: %v %v", changed, err)
	}

	if got := feeds(bedroom); !slices.Equal(got, []string{feedC + " 1"}) {
		t.Errorf("bedroom %v", got)
	}

	// Heard again after the unfollow, from a search: that place stays.
	now = now.Add(time.Minute)

	must(t, kitchen.Heard(&Progress{Feed: feedA, ID: "1", PositionMs: 3000, DurationMs: 9000}))

	_, err = kitchen.Merge(bedroom.State(), preset)
	must(t, err)

	if got := feeds(kitchen); !slices.Contains(got, feedA+" 1") {
		t.Errorf("the place heard since went: %v", got)
	}
}

// A marker that an episode was heard, stamped after its show was unfollowed, is what earlier
// SoundTaps left behind: it goes at the next trade, and a speaker that does not know its
// presets forgets nothing.
func TestOldMarkersOfAnUnfollowedShowGo(t *testing.T) {
	t.Parallel()

	now := christmas()
	store := storeAt(t, &now)
	unfollowedMs := now.UnixMilli()
	old := State{
		Shows:    []Show{{Feed: feedA, Name: "A", Gone: true, Updated: unfollowedMs}},
		Progress: []Progress{{Feed: feedA, ID: "1", Done: true, Updated: unfollowedMs + 76}},
	}

	_, err := store.Merge(old, nil)
	must(t, err)

	if len(store.State().Progress) != 1 {
		t.Fatalf("forgot without knowing the presets: %+v", store.State())
	}

	changed, err := store.Merge(old, map[string]bool{})
	if !changed || err != nil || len(store.State().Progress) != 0 {
		t.Errorf("kept %+v (%v, %v)", store.State().Progress, changed, err)
	}
}

// A show unfollowed so long ago that its gone record was dropped does not come back from a
// speaker that was away all that time and still follows it; a show followed all along stays.
func TestAForgottenShowDoesNotComeBack(t *testing.T) {
	t.Parallel()

	now := christmas()
	kitchen, bedroom, fresh := storeAt(t, &now), storeAt(t, &now), storeAt(t, &now)
	must(t, kitchen.Follow(Show{Feed: feedA, Name: "A"}))
	must(t, kitchen.Follow(Show{Feed: feedB, Name: "B"}))
	merge(t, bedroom, kitchen) // then the bedroom is away

	now = now.Add(time.Minute)

	must(t, kitchen.Unfollow(feedA, map[string]bool{}))

	for i := range maxGone {
		now = now.Add(time.Minute)
		feed := fmt.Sprintf("https://feeds.example.org/%d.xml", i)
		must(t, kitchen.Follow(Show{Feed: feed, Name: "x"}))
		must(t, kitchen.Unfollow(feed, map[string]bool{}))
	}

	if slices.ContainsFunc(kitchen.State().Shows, func(x Show) bool { return x.Feed == feedA }) {
		t.Fatal("the gone record of A is still kept; the test needs it dropped")
	}

	merge(t, kitchen, bedroom)
	merge(t, bedroom, kitchen)
	merge(t, fresh, kitchen)

	for name, store := range map[string]*Store{"kitchen": kitchen, "bedroom": bedroom, "fresh": fresh} {
		shows := followed(store.State().Shows)
		if len(shows) != 1 || shows[0].Feed != feedB {
			t.Errorf("%s follows %+v, want B alone", name, shows)
		}
	}

	if merge(t, kitchen, bedroom) || merge(t, bedroom, kitchen) {
		t.Error("they still differ")
	}
}

// The revision moves with a follow here and with one heard from another speaker, and stays
// put when nothing changed, so an open page reads the podcasts again only when it should.
func TestTheRevisionMovesWithEveryChange(t *testing.T) {
	t.Parallel()

	now := christmas()
	kitchen, bedroom := storeAt(t, &now), storeAt(t, &now)
	start := bedroom.Revision()

	must(t, kitchen.Follow(Show{Feed: feedA, Name: "A"}))
	merge(t, bedroom, kitchen)

	heard := bedroom.Revision()
	if heard == start {
		t.Fatal("a follow from the kitchen left the revision as it was")
	}

	if merge(t, bedroom, kitchen) || bedroom.Revision() != heard {
		t.Error("a merge that changed nothing moved the revision")
	}

	if reopened := Open(bedroom.path); reopened.Revision() != heard {
		t.Errorf("reopened at %q, want %q", reopened.Revision(), heard)
	}
}

// A follow stamped by a speaker without internet time, its clock at 1970, is kept: the stamp
// says nothing, and a follow lost unseen is worse than an unfollow that comes back.
func TestAFollowFromAnUnsetClockStays(t *testing.T) {
	t.Parallel()

	now, then := christmas(), time.Unix(86400, 0)
	kitchen, bedroom := storeAt(t, &now), storeAt(t, &then)
	bedroom.synced = func() bool { return false }

	for i := range maxGone {
		now = now.Add(time.Minute)
		feed := fmt.Sprintf("https://feeds.example.org/%d.xml", i)
		must(t, kitchen.Follow(Show{Feed: feed, Name: "x"}))
		must(t, kitchen.Unfollow(feed, map[string]bool{}))
	}

	must(t, bedroom.Follow(Show{Feed: feedA, Name: "A"}))

	if stamp := bedroom.State().Shows[0].Updated; stamp >= saneStamp {
		t.Fatalf("stamped %d; the test needs a stamp from before saneStamp", stamp)
	}

	merge(t, kitchen, bedroom)
	merge(t, bedroom, kitchen)

	for name, store := range map[string]*Store{"kitchen": kitchen, "bedroom": bedroom} {
		shows := followed(store.State().Shows)
		if len(shows) != 1 || shows[0].Feed != feedA {
			t.Errorf("%s follows %+v, want A", name, shows)
		}
	}
}
