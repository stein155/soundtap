// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package scenes

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/speaker"
)

func scene(name string) Scene {
	return Scene{
		ID: "", Name: name,
		Item:  speaker.Item{Source: "TUNEIN", Name: "Radio 538", Location: "s6712", Art: ""},
		Rooms: []Room{{ID: "KITCHEN", Name: "Kitchen", Volume: 10}},
	}
}

// opened is a store on a speaker whose clock NTP set to noon plus offset.
func opened(t *testing.T, offset time.Duration) *Store {
	t.Helper()

	store := Open(filepath.Join(t.TempDir(), "scenes.json"))
	store.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).Add(offset) }
	store.synced = func() bool { return true }

	return store
}

func added(t *testing.T, store *Store, name string) Scene {
	t.Helper()

	made, err := store.Add(new(scene(name)))
	if err != nil {
		t.Fatal(err)
	}

	return made
}

// exchange is one exchange between two speakers, as the sync route does it.
func exchange(t *testing.T, one, other *Store) {
	t.Helper()

	_, err := other.Merge(one.Records())
	if err != nil {
		t.Fatal(err)
	}

	_, err = one.Merge(other.Records())
	if err != nil {
		t.Fatal(err)
	}

	if Digest(one.Records()) != Digest(other.Records()) {
		t.Fatalf("not the same after an exchange:\n%+v\n%+v", one.Records(), other.Records())
	}
}

func names(store *Store) []string {
	all := store.All()
	out := make([]string, 0, len(all))

	for _, s := range all {
		out = append(out, s.Name)
	}

	return out
}

func TestScenesSurviveReopenInTheOrderTheyWereMade(t *testing.T) {
	t.Parallel()

	store := opened(t, 0)
	for _, name := range []string{"b", "a", "c"} {
		added(t, store, name)
	}

	if got := names(Open(store.path)); !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Fatalf("got %v", got)
	}
}

func TestTheNewestChangeWinsOnEverySpeaker(t *testing.T) {
	t.Parallel()

	kitchen, attic := opened(t, 0), opened(t, -time.Hour)
	made := added(t, kitchen, "Radio")
	exchange(t, kitchen, attic)

	// This speaker's clock is an hour behind, and its change is still the newest.
	made.Name = "Radio, softly"

	err := attic.Put(&made)
	if err != nil {
		t.Fatal(err)
	}

	exchange(t, kitchen, attic)

	if got := names(kitchen); !slices.Equal(got, []string{"Radio, softly"}) {
		t.Fatalf("got %v", got)
	}
}

// A speaker that was off while a scene was deleted still has it, and must not bring it back.
func TestADeletedSceneStaysDeleted(t *testing.T) {
	t.Parallel()

	kitchen, attic := opened(t, 0), opened(t, 0)
	made := added(t, kitchen, "Radio")
	exchange(t, kitchen, attic)

	err := kitchen.Remove(made.ID)
	if err != nil {
		t.Fatal(err)
	}

	exchange(t, attic, kitchen)

	if len(kitchen.All()) != 0 || len(attic.All()) != 0 {
		t.Fatalf("came back: %v %v", names(kitchen), names(attic))
	}
}

func TestMergeReturnsWhatChangedAndWritesNothingForNothing(t *testing.T) {
	t.Parallel()

	kitchen, attic := opened(t, 0), opened(t, 0)
	made := added(t, kitchen, "Radio")

	changed, err := attic.Merge(kitchen.Records())
	if err != nil || len(changed) != 1 || changed[0].ID != made.ID {
		t.Fatalf("changed %+v, err %v", changed, err)
	}

	err = os.Remove(attic.path)
	if err != nil {
		t.Fatal(err)
	}

	changed, err = attic.Merge(kitchen.Records())
	if err != nil || len(changed) != 0 {
		t.Fatalf("changed %+v, err %v", changed, err)
	}

	_, err = os.Stat(attic.path)
	if !os.IsNotExist(err) {
		t.Fatal("a merge without news wrote the file")
	}
}

func TestMergeSkipsWhatNoSpeakerOfOursWrites(t *testing.T) {
	t.Parallel()

	good := scene("Radio")
	good.ID = "a1"
	loud := good
	loud.Rooms = []Room{{ID: "KITCHEN", Name: "", Volume: 101}}

	store := opened(t, 0)

	changed, err := store.Merge([]Record{
		{ID: "a1", Rev: 0, Scene: &good},
		{ID: "a1", Rev: maxRev + 1, Scene: &good},
		{ID: "../x", Rev: 1, Scene: nil},
		{ID: "other", Rev: 1, Scene: &good},
		{ID: "a1", Rev: 1, Scene: &loud},
	})
	if err != nil || len(changed) != 0 || len(store.Records()) != 0 {
		t.Fatalf("changed %+v, err %v", changed, err)
	}
}

// A record stamped further ahead than any clock is not taken: every change after it would
// count up past what the speakers take, and be lost, on every speaker that took it.
func TestMergeSkipsWhatIsStampedFarAhead(t *testing.T) {
	t.Parallel()

	store := opened(t, 0)

	_, err := store.Merge([]Record{{ID: "gone", Rev: maxRev, Scene: nil}})
	if err != nil {
		t.Fatal(err)
	}

	added(t, store, "Morning")

	if got := names(store); !slices.Equal(got, []string{"Morning"}) {
		t.Fatalf("scenes = %v, want the one just made", got)
	}

	reopened := Open(store.path)
	if got := names(reopened); !slices.Equal(got, []string{"Morning"}) {
		t.Fatalf("after a restart scenes = %v", got)
	}
}

// A speaker that took such a record while its clock was not set, or before it knew better,
// drops it once its clock is set, and the scenes made after it are kept.
func TestStampedFarAheadIsDroppedOnceTheClockIsSet(t *testing.T) {
	t.Parallel()

	store := opened(t, -100*24*time.Hour)
	store.synced = func() bool { return false }

	_, err := store.Merge([]Record{{ID: "gone", Rev: maxRev, Scene: nil}})
	if err != nil {
		t.Fatal(err)
	}

	store.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	store.synced = func() bool { return true }

	added(t, store, "Morning")

	if got := names(Open(store.path)); !slices.Equal(got, []string{"Morning"}) {
		t.Fatalf("scenes = %v, want the one just made", got)
	}

	if records := store.Records(); len(records) != 1 {
		t.Fatalf("records %+v, want only the scene just made", records)
	}
}

// A scene taken with such a stamp is out of the list once the clock is set, as it is out of
// what the other speakers are sent. A backup that has it brings it back to stay.
func TestASceneStampedFarAheadIsGoneUntilABackupRestoresIt(t *testing.T) {
	t.Parallel()

	ahead := scene("Ahead")
	ahead.ID = "ahead"

	store := opened(t, -100*24*time.Hour)
	store.synced = func() bool { return false }

	_, err := store.Merge([]Record{{ID: ahead.ID, Rev: maxRev, Scene: &ahead}})
	if err != nil {
		t.Fatal(err)
	}

	if got := names(store); !slices.Equal(got, []string{"Ahead"}) {
		t.Fatalf("before the clock is set scenes = %v, want the one taken", got)
	}

	store.now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	store.synced = func() bool { return true }

	if got := names(store); len(got) != 0 {
		t.Fatalf("scenes = %v, want none: the record is not sent either", got)
	}

	if _, found := store.Get(ahead.ID); found {
		t.Fatal("the scene stamped far ahead is still found")
	}

	err = store.Put(&ahead)
	if !errors.Is(err, ErrNoScene) {
		t.Fatalf("changing it: %v, want ErrNoScene", err)
	}

	err = store.Restore([]Scene{ahead})
	if err != nil {
		t.Fatal(err)
	}

	added(t, store, "Morning")

	if got := names(Open(store.path)); !slices.Equal(got, []string{"Morning", "Ahead"}) {
		t.Fatalf("after the restore and a write scenes = %v, want both", got)
	}

	if records := store.Records(); len(records) != 2 {
		t.Fatalf("records %+v, want the restored scene and the new one", records)
	}
}

// Until NTP sets it, a speaker's clock stands at the time its build was made, months back.
// Scenes made since, here and on the other speakers, stay all the same.
func TestAClockBehindKeepsLaterScenes(t *testing.T) {
	t.Parallel()

	later := scene("Later")
	later.ID = "later"
	rev := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).UnixMilli()

	store := opened(t, 0)
	added(t, store, "Mine")

	store.now = func() time.Time { return time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC) }
	store.synced = func() bool { return false }

	_, err := store.Merge([]Record{{ID: later.ID, Rev: rev, Scene: &later}})
	if err != nil {
		t.Fatal(err)
	}

	if got := names(Open(store.path)); !slices.Equal(got, []string{"Mine", "Later"}) {
		t.Fatalf("scenes = %v, want both", got)
	}
}

func TestTwoChangesAtOnceSettleTheSameWayEverywhere(t *testing.T) {
	t.Parallel()

	one, other := scene("a"), scene("b")
	one.ID, other.ID = "s1", "s1"
	first, second := Record{ID: "s1", Rev: 7, Scene: &one}, Record{ID: "s1", Rev: 7, Scene: &other}
	gone := Record{ID: "s1", Rev: 7, Scene: nil}

	for _, pair := range [][2]Record{{first, second}, {first, gone}, {second, gone}} {
		here, _ := merged([]Record{pair[0]}, []Record{pair[1]})
		there, _ := merged([]Record{pair[1]}, []Record{pair[0]})

		if encoded(&here[0]) != encoded(&there[0]) {
			t.Errorf("order decides: %s and %s", encoded(&here[0]), encoded(&there[0]))
		}
	}
}

func TestTheListIsBounded(t *testing.T) {
	t.Parallel()

	store := opened(t, 0)

	for range Limit {
		added(t, store, "Radio")
	}

	_, err := store.Add(new(scene("Radio")))
	if !errors.Is(err, ErrTooMany) {
		t.Fatalf("got %v", err)
	}

	for range maxDeleted + 1 {
		err = store.Remove(store.All()[0].ID)
		if err != nil {
			t.Fatal(err)
		}

		added(t, store, "Radio")
	}

	if got := len(store.Records()); got != Limit+maxDeleted {
		t.Fatalf("%d records", got)
	}
}

func TestRestoreBringsBackWhatIsGoneAndKeepsWhatIsHere(t *testing.T) {
	t.Parallel()

	store := opened(t, 0)
	stays, goes := added(t, store, "stays"), added(t, store, "goes")
	backup := store.All()

	stays.Name = "changed since"

	err := errors.Join(store.Put(&stays), store.Remove(goes.ID))
	if err != nil {
		t.Fatal(err)
	}

	added(t, store, "made since")

	err = store.Restore(backup)
	if err != nil {
		t.Fatal(err)
	}

	if got := names(store); !slices.Equal(got, []string{"changed since", "goes", "made since"}) {
		t.Fatalf("got %v", got)
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	room := Room{ID: "KITCHEN", Name: "Kitchen", Volume: 10}

	for name, test := range map[string]struct {
		change func(*Scene)
		want   error
	}{
		"fine":     {func(*Scene) {}, nil},
		"no name":  {func(s *Scene) { s.Name = " " }, speaker.ErrPresetNameEmpty},
		"no rooms": {func(s *Scene) { s.Rooms = nil }, ErrNoRooms},
		"many":     {func(s *Scene) { s.Rooms = make([]Room, MaxRooms+1) }, ErrTooManyRoom},
		"twice":    {func(s *Scene) { s.Rooms = []Room{room, room} }, ErrRoom},
		"loud":     {func(s *Scene) { s.Rooms[0].Volume = -1 }, ErrVolume},
		"control":  {func(s *Scene) { s.Rooms[0].Name = "a\x00b" }, speaker.ErrPresetControlChar},
	} {
		checked := scene("Radio")
		test.change(&checked)

		got := Check(&checked)
		if !errors.Is(got, test.want) {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestClosedAndUnknown(t *testing.T) {
	t.Parallel()

	store := opened(t, 0)
	made := added(t, store, "Radio")

	got := store.Put(new(scene("x")))
	if !errors.Is(got, ErrNoScene) {
		t.Errorf("put: %v", got)
	}

	got = store.Remove("x")
	if !errors.Is(got, ErrNoScene) {
		t.Errorf("remove: %v", got)
	}

	_ = store.Close()

	got = store.Remove(made.ID)
	if !errors.Is(got, ErrClosed) {
		t.Errorf("after close: %v", got)
	}

	if _, held := store.Get(made.ID); !held || store.LoadErr() != nil {
		t.Error("the scene is gone")
	}
}
