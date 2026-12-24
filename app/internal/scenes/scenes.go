// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package scenes keeps the household's scenes: what plays, on which speakers and how loud,
// started together. There is no household master (ADR 0029): every speaker holds the whole
// list and merges what the others send it, so a preset key starts a scene with no phone
// around. Per scene the newest change wins, a deletion included, so a deleted scene leaves
// a record behind for the speaker that was off at the time (ADR 0149).
package scenes

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/clocksync"
	"github.com/stein155/soundtap/app/internal/speaker"
)

const (
	// Limit is how many scenes a household can make.
	Limit = 32
	// MaxStored is how many a merge keeps: two speakers that were apart can each bring Limit.
	MaxStored = 2 * Limit
	// maxDeleted is how many deletions are remembered. A speaker off for longer than that
	// many brings the oldest of them back.
	maxDeleted = 100
	// MaxRecords is the most a speaker sends another.
	MaxRecords = MaxStored + maxDeleted
	// MaxRooms is how many speakers a scene names at most.
	MaxRooms = 32
	// maxVolume is a speaker's loudest.
	maxVolume = 100
	// maxRev is the highest revision taken from another speaker: far past any clock, and low
	// enough that the next change still counts up from it.
	maxRev = 1 << 52
	// aheadLimit is how far past this speaker's clock another one's change may be stamped. One
	// further ahead came from a wrong clock or no speaker at all, and every change after it
	// would count up from it, past maxRev, where the speakers drop it.
	aheadLimit = 24 * time.Hour
	// fileMode matches the favorites': what the user listens to is theirs.
	fileMode = 0o600
	// idRandom is how many random bytes end an id, against two speakers making one in the
	// same millisecond.
	idRandom = 3
)

// What Add, Put and Remove refuse; the messages reach the client as they are.
var (
	ErrClosed      = errors.New("scenes store closed")
	ErrNoScene     = errors.New("no such scene")
	ErrTooMany     = fmt.Errorf("at most %d scenes", Limit)
	ErrNoRooms     = errors.New("a scene needs a speaker")
	ErrTooManyRoom = fmt.Errorf("a scene takes at most %d speakers", MaxRooms)
	ErrRoom        = errors.New("invalid or repeated speaker id")
	ErrVolume      = fmt.Errorf("volume must be 0..%d", maxVolume)
)

// Room is one speaker in a scene and how loud it plays. Name is what it was called when the
// scene was saved, to name one that is not there.
type Room struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Volume int    `json:"volume"`
}

// Scene is what plays, and where.
type Scene struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Item  speaker.Item `json:"item"`
	Rooms []Room       `json:"rooms"`
}

// Record is a scene as the speakers keep and exchange it: with the revision that decides
// which of two is newer, and without a scene once it was deleted.
type Record struct {
	ID    string `json:"id"`
	Rev   int64  `json:"rev"`
	Scene *Scene `json:"scene,omitempty"`
}

// idOK is what an id may look like, a scene's or a speaker's.
var idOK = regexp.MustCompile(`^[0-9A-Za-z._-]{1,64}$`)

// Check says why scene cannot be kept. What it plays is the caller's to check.
func Check(scene *Scene) error {
	err := speaker.CheckPreset(scene.Name, scene.Item.Art)

	switch {
	case err != nil:
		return err //nolint:wrapcheck // CheckPreset words it for the client
	case len(scene.Rooms) == 0:
		return ErrNoRooms
	case len(scene.Rooms) > MaxRooms:
		return ErrTooManyRoom
	}

	seen := map[string]bool{}

	for _, room := range scene.Rooms {
		if !idOK.MatchString(room.ID) || seen[room.ID] {
			return ErrRoom
		}

		seen[room.ID] = true

		if room.Volume < 0 || room.Volume > maxVolume {
			return ErrVolume
		}

		err = speaker.CheckPreset(cmp.Or(room.Name, room.ID), "")
		if err != nil {
			return err //nolint:wrapcheck // as above
		}
	}

	return nil
}

// usable reports whether record is one a speaker of ours can have written.
func usable(record *Record) bool {
	if !idOK.MatchString(record.ID) || record.Rev <= 0 || record.Rev > maxRev {
		return false
	}

	return record.Scene == nil || record.Scene.ID == record.ID && Check(record.Scene) == nil
}

// Store holds the list and its backing file.
type Store struct {
	mu      sync.Mutex
	records []Record // by id, which is the order they were made in
	path    string
	closed  bool
	now     func() time.Time
	// synced reports whether NTP has set the clock. Until then it can stand months back, at
	// the time the build was made.
	synced func() bool
	// loadErr is what Open found wrong with the file. When it wraps
	// atomicjson.ErrUnreadable every write is refused with it.
	loadErr error
}

// Open loads the list from path, as favorites.Open does: a malformed file is moved aside and
// one that cannot be read makes the store read-only.
func Open(path string) *Store {
	store := &Store{path: path, now: time.Now, synced: clocksync.Synced}

	var records []Record

	store.loadErr = atomicjson.Load(path, &records)
	atomicjson.LogLoad(slog.Default(), "scenes", path, store.loadErr)
	store.records, _ = merged(nil, records)

	return store
}

// LoadErr is what Open found wrong with the file, nil when it loaded or was absent.
func (s *Store) LoadErr() error { return s.loadErr }

// Close stops all later writes, so a factory reset that deletes the file cannot have it
// written back.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = true

	return nil
}

// All returns the scenes, in the order they were made.
func (s *Store) All() []Scene {
	s.mu.Lock()
	defer s.mu.Unlock()

	return live(s.keptLocked())
}

// Get returns the scene with this id.
func (s *Store) Get(sceneID string) (Scene, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	kept := s.keptLocked()

	i := index(kept, sceneID)
	if i < 0 {
		return Scene{}, false
	}

	return *kept[i].Scene, true
}

// Records returns the whole list for another speaker, deletions included.
func (s *Store) Records() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.keptLocked()
}

// Digest tells two states of the list apart.
func Digest(records []Record) uint64 {
	sum := fnv.New64a()
	_ = json.NewEncoder(sum).Encode(records) //nolint:errchkjson // strings and numbers always encode

	return sum.Sum64()
}

// Add keeps a new scene and returns it with the id it got.
func (s *Store) Add(made *Scene) (Scene, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(live(s.keptLocked())) >= Limit {
		return Scene{}, ErrTooMany
	}

	rev := s.nextRevLocked()

	var random [idRandom]byte

	_, _ = rand.Read(random[:]) // crypto/rand.Read never returns an error

	// The revision leads, so sorting by id is the order they were made in.
	scene := *made
	scene.ID = fmt.Sprintf("%012x", rev) + hex.EncodeToString(random[:])

	err := s.putLocked(Record{ID: scene.ID, Rev: rev, Scene: &scene})

	return scene, err
}

// Put replaces the scene with scene's id.
func (s *Store) Put(changed *Scene) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	scene := *changed
	if index(s.keptLocked(), scene.ID) < 0 {
		return ErrNoScene
	}

	return s.putLocked(Record{ID: scene.ID, Rev: s.nextRevLocked(), Scene: &scene})
}

// Remove deletes the scene with this id.
func (s *Store) Remove(sceneID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if index(s.keptLocked(), sceneID) < 0 {
		return ErrNoScene
	}

	return s.putLocked(Record{ID: sceneID, Rev: s.nextRevLocked(), Scene: nil})
}

// Merge takes over what another speaker has newer, and returns those records. Nothing newer
// writes nothing.
func (s *Store) Merge(theirs []Record) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	kept, dropped := s.viewLocked()

	next, changed := merged(kept, slices.DeleteFunc(slices.Clone(theirs), s.ahead()))
	if len(changed) == 0 && !dropped {
		return nil, nil
	}

	return changed, s.saveLocked(next)
}

// Restore puts a backup's scenes back: one that is gone or was deleted returns as of now, one
// that is still here stays as it is, since it can only be newer.
func (s *Store) Restore(list []Scene) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	kept, rev, back := s.keptLocked(), s.nextRevLocked(), []Record{}

	for i := range list {
		if index(kept, list[i].ID) < 0 {
			back = append(back, Record{ID: list[i].ID, Rev: rev, Scene: &list[i]})
		}
	}

	next, changed := merged(kept, back)
	if len(changed) == 0 {
		return nil
	}

	return s.saveLocked(next)
}

// index is where the scene with this id is in records, -1 when there is none or it was
// deleted.
func index(records []Record, id string) int {
	return slices.IndexFunc(records, func(r Record) bool { return r.ID == id && r.Scene != nil })
}

// nextRevLocked is the revision of a change made now: the time, or one past the highest this
// speaker knows when its clock is behind, so its change still wins.
func (s *Store) nextRevLocked() int64 {
	rev := s.now().UnixMilli()

	for _, record := range s.keptLocked() {
		rev = max(rev, record.Rev+1)
	}

	return max(rev, 1)
}

func (s *Store) putLocked(record Record) error {
	next, _ := merged(s.keptLocked(), []Record{record})

	return s.saveLocked(next)
}

// ahead is the test for a record stamped more than aheadLimit past this speaker's clock: no
// speaker of ours wrote it, and every change after it would count up past maxRev. Until NTP
// has set the clock nothing is. The clock and its marker are read once, not per record.
func (s *Store) ahead() func(Record) bool {
	if !s.synced() {
		return func(Record) bool { return false }
	}

	limit := s.now().Add(aheadLimit).UnixMilli()

	return func(record Record) bool { return record.Rev > limit }
}

// keptLocked is the list without what is stamped too far ahead, which a speaker may have
// taken before NTP set its clock. It is the one view of the list: what it leaves out is not
// shown, counted, sent or found, and goes at the next write.
func (s *Store) keptLocked() []Record {
	kept, _ := s.viewLocked()

	return kept
}

// viewLocked is keptLocked, and whether it left anything out.
func (s *Store) viewLocked() ([]Record, bool) {
	kept := slices.DeleteFunc(slices.Clone(s.records), s.ahead())

	return kept, len(kept) != len(s.records)
}

// saveLocked persists next, then makes it the list.
func (s *Store) saveLocked(next []Record) error {
	if s.closed {
		return ErrClosed
	}

	if errors.Is(s.loadErr, atomicjson.ErrUnreadable) {
		return s.loadErr
	}

	err := atomicjson.Write(s.path, next, fileMode)
	if err != nil {
		return fmt.Errorf("scenes: save: %w", err)
	}

	s.records = next

	return nil
}

// live is the scenes among records.
func live(records []Record) []Scene {
	out := []Scene{}

	for i := range records {
		if records[i].Scene != nil {
			out = append(out, *records[i].Scene)
		}
	}

	return out
}

// merged is ours with everything newer of theirs, and which of theirs that was. What cannot
// be a record of ours is skipped. Every speaker gets the same list from the same records,
// in whatever order they reach it.
func merged(ours, theirs []Record) ([]Record, []Record) {
	byID := map[string]Record{}
	for i := range ours {
		byID[ours[i].ID] = ours[i]
	}

	taken := map[string]bool{}

	for i := range theirs {
		held, known := byID[theirs[i].ID]
		if usable(&theirs[i]) && (!known || newer(&theirs[i], &held)) {
			byID[theirs[i].ID] = theirs[i]
			taken[theirs[i].ID] = true
		}
	}

	all := make([]Record, 0, len(byID))
	for _, record := range byID {
		all = append(all, record)
	}

	all = trimmed(all)

	changed := slices.DeleteFunc(slices.Clone(all), func(r Record) bool { return !taken[r.ID] })

	return all, changed
}

// newer reports whether one is the newer of two records of a scene. Two changes in the same
// millisecond on two speakers are settled by what they say, the same way everywhere.
func newer(one, other *Record) bool {
	if one.Rev != other.Rev {
		return one.Rev > other.Rev
	}

	if (one.Scene == nil) != (other.Scene == nil) {
		return one.Scene == nil
	}

	return encoded(one) > encoded(other)
}

func encoded(record *Record) string {
	text, _ := json.Marshal(record) //nolint:errchkjson // strings and numbers always encode

	return string(text)
}

// trimmed keeps the newest scenes and the newest deletions, sorted by id.
func trimmed(all []Record) []Record {
	slices.SortFunc(all, func(a, b Record) int {
		return cmp.Or(cmp.Compare(b.Rev, a.Rev), strings.Compare(a.ID, b.ID))
	})

	scenes, deleted := 0, 0

	all = slices.DeleteFunc(all, func(record Record) bool {
		if record.Scene == nil {
			deleted++

			return deleted > maxDeleted
		}

		scenes++

		return scenes > MaxStored
	})

	slices.SortFunc(all, func(a, b Record) int { return strings.Compare(a.ID, b.ID) })

	return all
}
