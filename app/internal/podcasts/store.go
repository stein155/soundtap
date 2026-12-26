// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package podcasts keeps the shows the household follows and how far it got in their
// episodes, reads the shows' feeds, and picks the episode a preset or an alarm means
// (ADR 0148).
package podcasts

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/atomicjson"
	"github.com/stein155/soundtap/app/internal/clocksync"
)

const (
	// MaxShows is how many shows a household follows at most.
	MaxShows = 50
	// maxGone is how many unfollowed shows are remembered, so a speaker that was off does
	// not bring one back.
	maxGone = 50
	// MaxProgress is how many episodes are remembered, the last listened to first.
	MaxProgress = 200
	// aheadLimit is how far past this speaker's clock, once NTP has set it, a change from
	// another speaker may be stamped. One further ahead came from a wrong clock and would
	// win for as long.
	aheadLimit = 24 * time.Hour
	// maxUpdated is the highest stamp there is, whatever the clock says: far past any clock.
	// A change after one stamped that high gets the same stamp, not one this store drops.
	maxUpdated = 1 << 52
	// saneStamp (2026-12-01 UTC, before shows were forgotten at all) is the oldest stamp a set
	// clock gives. One older came from a clock not set yet: a speaker without internet time
	// stands at 1970 or at its last save, so when it was made says nothing.
	saneStamp = 1_796_083_200_000

	// fileMode matches the favorites': what the user listens to is theirs.
	fileMode = 0o600
)

// ErrFull: MaxShows are followed already.
var ErrFull = errors.New("too many podcasts followed")

// ErrClosed is returned by writes after Close.
var ErrClosed = errors.New("podcasts store closed")

// Show is a podcast the household follows, or followed until Updated.
type Show struct {
	// Moved, on a show no longer followed, is the address its feed moved to (Store.Move). It
	// comes first: a speaker from before it drops it, and of two records of one change the one
	// that says it is the larger, which every speaker keeps (newest).
	Moved string `json:"moved,omitempty"`
	Feed  string `json:"feed"`
	Name  string `json:"name"`
	Art   string `json:"art,omitempty"`
	Gone  bool   `json:"gone,omitempty"`
	// Updated is when it was followed or unfollowed, in milliseconds since 1970: the newest
	// change wins between speakers.
	Updated int64 `json:"updated"`
}

// Progress is how far the household got in one episode.
type Progress struct {
	Feed string `json:"feed"`
	ID   string `json:"id"`
	// The rest is only kept while the episode is unfinished: it says what to go on with,
	// also after the feed dropped the episode.
	Title      string `json:"title,omitempty"`
	Show       string `json:"show,omitempty"`
	Art        string `json:"art,omitempty"`
	URL        string `json:"url,omitempty"`
	PositionMs int64  `json:"positionMs,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Done       bool   `json:"done,omitempty"`
	Updated    int64  `json:"updated"`
}

// State is everything a household knows about its podcasts. Every speaker keeps all of it.
type State struct {
	Shows    []Show     `json:"shows"`
	Progress []Progress `json:"progress"`
}

// Store holds the state and its backing file.
type Store struct {
	mu     sync.Mutex
	state  State
	path   string
	closed bool
	now    func() time.Time
	// synced reports whether NTP has set the clock. Until then it can stand months back, at
	// the time the build was made, or hours back, at the last save before a power cut.
	synced func() bool
	// loadErr is what Open found wrong with the file. When it wraps atomicjson.ErrUnreadable
	// every write is refused with it.
	loadErr error
	// revision says which state this is (Revision).
	revision string
}

// Open loads the state from path, as favorites.Open does its list.
func Open(path string) *Store {
	store := &Store{path: path, now: time.Now, synced: clocksync.Synced}
	store.loadErr = atomicjson.Load(path, &store.state)
	atomicjson.LogLoad(slog.Default(), "podcasts", path, store.loadErr)
	store.revision = revisionOf(&store.state)

	return store
}

// LoadErr is what Open found wrong with the file, nil when it loaded or was absent.
func (s *Store) LoadErr() error { return s.loadErr }

// Close stops all later writes, so a factory reset that deletes the file cannot have it
// written back by a position still on its way.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = true

	return nil
}

// Revision is a short mark of the state: it changes with every change kept, here or from
// another speaker, so an open page knows to read the podcasts again.
func (s *Store) Revision() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.revision
}

func revisionOf(state *State) string {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(encoded(state))) // a hash.Hash never fails a write

	return strconv.FormatUint(hash.Sum64(), 36)
}

// State returns a copy of everything, the unfollowed shows included.
func (s *Store) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state.clone()
}

// Follow adds a show, or renews the name and picture of one already followed.
func (s *Store) Follow(show Show) error { //nolint:gocritic // hugeParam: the state keeps its own copy
	return s.change(func(next *State, stamp func(int64) int64) error {
		index := slices.IndexFunc(next.Shows, func(x Show) bool { return x.Feed == show.Feed })
		if index >= 0 && !next.Shows[index].Gone {
			if next.Shows[index].Name == show.Name && next.Shows[index].Art == show.Art {
				return errUnchanged
			}
		} else {
			if len(followed(next.Shows)) >= MaxShows {
				return ErrFull
			}
		}

		show.Gone = false
		if index < 0 {
			show.Updated = stamp(0)
			next.Shows = append(next.Shows, show)

			return nil
		}

		show.Updated = stamp(next.Shows[index].Updated)
		next.Shows[index] = show

		return nil
	})
}

// Unfollow drops a show, and what is kept of its episodes unless keep names its feed (see
// State.forget).
func (s *Store) Unfollow(feed string, keep map[string]bool) error {
	return s.change(func(next *State, stamp func(int64) int64) error {
		index := slices.IndexFunc(next.Shows, func(x Show) bool { return x.Feed == feed })
		if index < 0 || next.Shows[index].Gone {
			return errUnchanged
		}

		was := &next.Shows[index]
		next.Shows[index] = Show{Feed: feed, Name: was.Name, Gone: true, Updated: stamp(was.Updated)}
		next.forget(keep)

		return nil
	})
}

// Move goes over from the feed at from to the one at to, which the show's feed says it moved
// to: the show is followed there if it was here, and what was heard of its episodes goes along
// (State.move). From stays as gone, with where it went, so every speaker goes over too. name
// names a show that is not followed. It reports whether anything changed.
func (s *Store) Move(from, dest, name string) (bool, error) {
	changed := false

	err := s.change(func(next *State, stamp func(int64) int64) error {
		index := slices.IndexFunc(next.Shows, func(x Show) bool { return x.Feed == from })

		var was Show
		if index >= 0 {
			was = next.Shows[index]
		}

		if was.Gone && was.Moved == dest {
			return errUnchanged
		}

		gone := Show{Moved: dest, Feed: from, Name: cmp.Or(was.Name, name), Gone: true, Updated: stamp(was.Updated)}
		if index < 0 {
			next.Shows = append(next.Shows, gone)
		} else {
			next.Shows[index] = gone
		}

		there := slices.IndexFunc(next.Shows, func(x Show) bool { return x.Feed == dest })
		if index >= 0 && !was.Gone && (there < 0 || next.Shows[there].Gone) {
			show := Show{Feed: dest, Name: was.Name, Art: was.Art}
			if there < 0 {
				show.Updated = stamp(0)
				next.Shows = append(next.Shows, show)
			} else {
				show.Updated = stamp(next.Shows[there].Updated)
				next.Shows[there] = show
			}
		}

		changed = true

		return nil
	})

	return changed, err
}

// MovedTo is where the feed at address went (Move), or address itself.
func (s *Store) MovedTo(address string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state.movedTo()(address)
}

// Knows says whether anything is kept of the show at address: a follow, an unfollow or an
// episode.
func (s *Store) Knows(address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.ContainsFunc(s.state.Shows, func(x Show) bool { return x.Feed == address }) ||
		slices.ContainsFunc(s.state.Progress, func(x Progress) bool { return x.Feed == address })
}

// Heard keeps how far an episode was played.
func (s *Store) Heard(progress *Progress) error {
	return s.change(func(next *State, stamp func(int64) int64) error {
		record := *progress
		if record.Done {
			record = Progress{Feed: record.Feed, ID: record.ID, Done: true}
		}

		index := slices.IndexFunc(next.Progress, func(x Progress) bool { return same(&x, &record) })
		if index < 0 {
			record.Updated = stamp(0)
			next.Progress = append(next.Progress, record)

			return nil
		}

		record.Updated = stamp(next.Progress[index].Updated)
		next.Progress[index] = record

		return nil
	})
}

// Merge takes in what another speaker knows: of each show and episode the newest change
// stays, and of a show no longer followed only what keep asks for (see State.forget). It
// says whether anything here changed.
func (s *Store) Merge(other State, keep map[string]bool) (bool, error) {
	changed := false

	err := s.change(func(next *State, _ func(int64) int64) error {
		latest := s.latest()
		before := s.state
		theirs := slices.DeleteFunc(slices.Clone(other.Shows), func(x Show) bool { return x.Updated > latest })
		next.Shows, theirs = unforgotten(next.Shows, theirs)
		next.Shows = newest(next.Shows, theirs, latest,
			func(x *Show) string { return x.Feed }, func(x *Show) int64 { return x.Updated })
		next.Progress = newest(next.Progress, other.Progress, latest, progressKey, progressStamp)
		next.move()
		next.forget(keep)
		next.trim()

		if slices.Equal(before.Shows, next.Shows) && slices.Equal(before.Progress, next.Progress) {
			return errUnchanged
		}

		changed = true

		return nil
	})

	return changed && err == nil, err
}

// Restore adds the shows of a backup, as if they were followed now, and what it knows of
// episodes not heard since. It takes away only what Merge forgets: another speaker would bring
// back the rest. It returns the shows it did not follow, the list being full (MaxShows).
func (s *Store) Restore(state State, keep map[string]bool) ([]Show, error) {
	var full []Show

	for _, show := range followed(state.Shows) {
		err := s.Follow(show)
		if errors.Is(err, ErrFull) {
			full = append(full, show)
		} else if err != nil {
			return full, err
		}
	}

	_, err := s.Merge(State{Shows: nil, Progress: state.Progress}, keep)

	return full, err
}

// unforgotten leaves out a followed show that one side holds and the other does not, when
// the other has dropped gone records younger than it (see goneSince): it is one the household
// unfollowed and has forgotten, held by a speaker that was away all that time. Without this a
// speaker that comes back would follow it again everywhere. Every speaker settles it alike: the
// side that holds it drops it once it hears from the side that does not.
//
// A show stamped before saneStamp is kept: a clock not set yet gave it its time, and losing a
// follow unseen is worse than an unfollow that comes back. A known limit: a show followed on a
// speaker while it was away, with 50 unfollows elsewhere after it, looks the same and goes too.
// A per-show "seen by" record would tell them apart.
func unforgotten(ours, theirs []Show) ([]Show, []Show) {
	held := func(shows []Show) map[string]bool {
		feeds := make(map[string]bool, len(shows))
		for i := range shows {
			feeds[shows[i].Feed] = true
		}

		return feeds
	}

	stale := func(shows []Show, since int64, other map[string]bool) []Show {
		return slices.DeleteFunc(shows, func(x Show) bool {
			return !x.Gone && !other[x.Feed] && x.Updated >= saneStamp && x.Updated < since
		})
	}

	ourFeeds, theirFeeds := held(ours), held(theirs)

	return stale(ours, goneSince(theirs), theirFeeds), stale(theirs, goneSince(ours), ourFeeds)
}

// goneSince is the oldest gone record kept once there are maxGone of them: older ones may have
// been dropped. 0 while fewer are kept, as then none was.
func goneSince(shows []Show) int64 {
	gone, oldest := 0, int64(maxUpdated)

	for i := range shows {
		if shows[i].Gone {
			gone++
			oldest = min(oldest, shows[i].Updated)
		}
	}

	if gone < maxGone {
		return 0
	}

	return oldest
}

// newest merges two lists by key; the entry changed last stays. Two changes in the same
// millisecond are settled by what they say, so every speaker settles them alike.
func newest[T any](ours, theirs []T, latest int64, key func(*T) string, updated func(*T) int64) []T {
	out := slices.Clone(ours)

	known := make(map[string]int, len(out))
	for i := range out {
		known[key(&out[i])] = i
	}

	for i := range theirs {
		their := &theirs[i]
		if updated(their) > latest {
			continue
		}

		index, both := known[key(their)]
		if !both {
			known[key(their)] = len(out)
			out = append(out, *their)

			continue
		}

		order := cmp.Compare(updated(their), updated(&out[index]))
		if order == 0 {
			order = cmp.Compare(encoded(their), encoded(&out[index]))
		}

		if order > 0 {
			out[index] = *their
		}
	}

	return out
}

// encoded is an entry as it is written down, the same on every speaker.
func encoded[T any](entry *T) string {
	text, _ := json.Marshal(entry) //nolint:errchkjson // strings and numbers always encode

	return string(text)
}

// errUnchanged ends a change that leaves the state as it is, without a write.
var errUnchanged = errors.New("unchanged")

// latest is the highest stamp taken from another speaker and kept of what was taken:
// aheadLimit past the clock once NTP has set it. Until then the clock can stand months
// back, at the time the build was made, and the year it reads says nothing: only
// maxUpdated bounds a stamp.
func (s *Store) latest() int64 {
	if !s.synced() {
		return maxUpdated
	}

	return min(s.now().Add(aheadLimit).UnixMilli(), maxUpdated)
}

// change applies apply to a copy and keeps it once it is on disk. The copy is without what
// is stamped past latest, which a speaker may have taken before NTP set its clock. stamp
// gives a change its time: later than the one it replaces, and on a speaker whose clock is
// not set yet later than everything it knows.
func (s *Store) change(apply func(next *State, stamp func(int64) int64) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrClosed
	}

	if errors.Is(s.loadErr, atomicjson.ErrUnreadable) {
		return s.loadErr
	}

	next, latest := s.state.clone(), s.latest()
	next.Shows = slices.DeleteFunc(next.Shows, func(x Show) bool { return x.Updated > latest })
	next.Progress = slices.DeleteFunc(next.Progress, func(x Progress) bool { return x.Updated > latest })

	err := apply(&next, func(old int64) int64 {
		if !s.synced() {
			old = next.lastChange()
		}

		return min(max(s.now().UnixMilli(), old+1), maxUpdated)
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}

	if err != nil {
		return err
	}

	next.move()
	next.trim()

	err = atomicjson.Write(s.path, next, fileMode)
	if err != nil {
		return fmt.Errorf("podcasts: save: %w", err)
	}

	s.state = next
	s.revision = revisionOf(&next)

	return nil
}

// followed is the shows still followed.
func followed(shows []Show) []Show {
	return slices.DeleteFunc(slices.Clone(shows), func(x Show) bool { return x.Gone })
}

func same(a, b *Progress) bool { return a.Feed == b.Feed && a.ID == b.ID }

// Check says whether state is one a speaker could have made: what comes in from another
// speaker or a backup is held to the same limits as what the page sends.
func (s *State) Check() error {
	if len(s.Shows) > MaxShows+maxGone || len(s.Progress) > MaxProgress {
		return ErrFull
	}

	for i := range s.Shows {
		show := &s.Shows[i]

		err := CheckShow(show)
		if err != nil {
			return err
		}
	}

	for i := range s.Progress {
		at := &s.Progress[i]

		err := errors.Join(CheckFeed(at.Feed), checkEpisode(at))
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *State) clone() State {
	return State{Shows: slices.Clone(s.Shows), Progress: slices.Clone(s.Progress)}
}

// forget drops what is kept of the episodes of a show no longer followed: the place left
// before it was unfollowed, and every marker that an episode was heard. A place left in it
// since, from a search, stays. keep names the feeds a preset, an alarm or a scene of this
// speaker still starts: a pick goes by what was heard. A nil keep, when that is not known,
// forgets nothing. A speaker that keeps something brings it to one that forgot it, which
// forgets it again without a write.
func (s *State) forget(keep map[string]bool) {
	if keep == nil {
		return
	}

	gone := map[string]int64{}

	for _, show := range s.Shows {
		if show.Gone && !keep[show.Feed] {
			gone[show.Feed] = show.Updated
		}
	}

	s.Progress = slices.DeleteFunc(s.Progress, func(x Progress) bool {
		unfollowed, found := gone[x.Feed]

		return found && (x.Done || x.Updated <= unfollowed)
	})
}

// maxMoves is how many moves after each other are followed: more is a loop.
const maxMoves = 5

// movedTo gives where a feed went, through the moves the gone shows hold.
func (s *State) movedTo() func(string) string {
	moves := map[string]string{}

	for i := range s.Shows {
		if s.Shows[i].Gone && s.Shows[i].Moved != "" {
			moves[s.Shows[i].Feed] = s.Shows[i].Moved
		}
	}

	return func(address string) string {
		for range maxMoves {
			to, found := moves[address]
			if !found {
				break
			}

			address = to
		}

		return address
	}
}

// move takes what was heard of the episodes of a feed that moved to its new address. Where the
// new address has the episode too, the newer of the two stays, as in a merge.
func (s *State) move() {
	where := s.movedTo()

	var kept, moved []Progress

	for i := range s.Progress {
		at := s.Progress[i]
		if there := where(at.Feed); there != at.Feed {
			at.Feed = there
			moved = append(moved, at)
		} else {
			kept = append(kept, at)
		}
	}

	if len(moved) > 0 {
		s.Progress = newest(kept, moved, maxUpdated, progressKey, progressStamp)
	}
}

func progressKey(x *Progress) string { return x.Feed + "\n" + x.ID }

func progressStamp(x *Progress) int64 { return x.Updated }

func (s *State) lastChange() int64 {
	last := int64(0)

	for i := range s.Shows {
		last = max(last, s.Shows[i].Updated)
	}

	for i := range s.Progress {
		last = max(last, s.Progress[i].Updated)
	}

	return last
}

// trim keeps the state within its limits, dropping what changed longest ago. The order is by
// time, then by name, so speakers that know the same hold the same.
func (s *State) trim() {
	slices.SortFunc(s.Shows, func(a, b Show) int {
		return cmp.Or(cmp.Compare(b.Updated, a.Updated), cmp.Compare(a.Feed, b.Feed))
	})
	slices.SortFunc(s.Progress, func(a, b Progress) int {
		return cmp.Or(cmp.Compare(b.Updated, a.Updated), cmp.Compare(a.Feed, b.Feed), cmp.Compare(a.ID, b.ID))
	})

	live, gone := 0, 0
	s.Shows = slices.DeleteFunc(s.Shows, func(x Show) bool {
		if x.Gone {
			gone++

			return gone > maxGone
		}

		live++

		return live > MaxShows
	})

	s.Progress = s.Progress[:min(len(s.Progress), MaxProgress)]
}

// errText: a name, title or id that is missing or longer than any feed's.
var errText = errors.New("a name or id is missing or too long")

// CheckShow accepts a show to follow.
func CheckShow(show *Show) error {
	if show.Name == "" || !shortText(show.Name) || show.Updated < 0 {
		return errText
	}

	if show.Art != "" {
		err := CheckURL(show.Art)
		if err != nil {
			return err
		}
	}

	if show.Moved != "" {
		err := CheckFeed(show.Moved)
		if err != nil {
			return err
		}
	}

	return CheckFeed(show.Feed)
}

func checkEpisode(episode *Progress) error {
	if episode.ID == "" || len(episode.ID) > maxID || !shortText(episode.Title) || !shortText(episode.Show) {
		return errText
	}

	if episode.Updated < 0 || episode.PositionMs < 0 || episode.DurationMs < 0 {
		return errText
	}

	for _, address := range []string{episode.Art, episode.URL} {
		if address == "" {
			continue
		}

		err := CheckURL(address)
		if err != nil {
			return err
		}
	}

	return nil
}

func shortText(text string) bool { return clip(text) == text }
