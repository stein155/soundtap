// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// sceneLeaveTimeout is how long a speaker gets to leave its group, each of the two times it
// is asked. The scene starts after that.
const sceneLeaveTimeout = 6 * time.Second

// sceneRestart has the speakers a scene let go play on by themselves. A newer scene does not
// end it, or they would stay silent; only one that takes one of these speakers does, and it
// restarts the others.
type sceneRestart struct {
	// now is what they heard.
	now      speaker.NowPlaying
	speakers []*sceneSpeaker
	stop     context.CancelFunc
	// left is closed when they are out of their group, done when nothing more happens.
	left, done chan struct{}
}

func (p *sceneRestart) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// takeOver ends the restarts that have a speaker the scene takes, and reports whether there
// were any: what those speakers do has changed then.
func (r *sceneRun) takeOver() bool {
	if r.plan.Leader == "" {
		return false
	}

	var kept, taken []*sceneRestart

	for _, restart := range r.sceneRestarts {
		if slices.ContainsFunc(restart.speakers, r.takesPart) {
			restart.stop()

			taken = append(taken, restart)
		} else {
			kept = append(kept, restart)
		}
	}

	for _, restart := range taken {
		<-restart.done
	}

	r.sceneRestarts = kept
	r.taken = append(r.taken, taken...)

	return len(taken) > 0
}

// takesPart reports whether the scene takes this speaker.
func (r *sceneRun) takesPart(one *sceneSpeaker) bool {
	_, named := r.plan.Volume[one.ID]

	return named
}

// letGo has whoever listens along and takes no part leave and play on. It returns the
// restarts to wait for: those must have left before the music changes under them.
func (r *sceneRun) letGo(ctx context.Context) []*sceneRestart {
	var leaving []*sceneRestart

	// Each speaker is in one restart: what an older one is busy with stays there.
	for _, restart := range r.sceneRestarts {
		for _, one := range restart.speakers {
			if r.plan.Keep(one.ID) && !slices.Contains(leaving, restart) {
				leaving = append(leaving, restart)
			}
		}
	}

	for _, old := range r.taken {
		var others []*sceneSpeaker

		for _, one := range old.speakers {
			r.plan.Keep(one.ID)

			if !r.takesPart(one) {
				others = append(others, cmp.Or(r.there[one.ID], one))
			}
		}

		leaving = append(leaving, r.restart(ctx, &old.now, others))
	}

	for leaderID, listeners := range r.plan.Freed {
		speakers := make([]*sceneSpeaker, 0, len(listeners))
		for _, listener := range listeners {
			speakers = append(speakers, r.there[listener])
		}

		leaving = append(leaving, r.restart(ctx, &r.there[leaderID].now, speakers))
	}

	return leaving
}

// restart has speakers leave their group and play on what they heard, now, until the time
// of this start is up. A newer scene that ends this start does not end it.
func (r *sceneRun) restart(ctx context.Context, now *speaker.NowPlaying, speakers []*sceneSpeaker) *sceneRestart {
	deadline, _ := ctx.Deadline()
	ctx, stop := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	restart := &sceneRestart{
		now: *now, speakers: speakers, stop: stop, left: make(chan struct{}), done: make(chan struct{}),
	}
	r.sceneRestarts = append(r.sceneRestarts, restart)

	safego.Go("scenes.playOn", func() {
		defer close(restart.done)
		defer stop()

		freed := r.free(ctx, speakers)

		close(restart.left)
		r.playOn(ctx, &restart.now, freed)
	})

	return restart
}

// free lets speakers go from their leader, and returns the ones that left.
func (r *sceneRun) free(ctx context.Context, listeners []*sceneSpeaker) []*sceneSpeaker {
	var group sync.WaitGroup

	stayed := make([]bool, len(listeners))

	for i, one := range listeners {
		group.Go(func() {
			err := r.leaveSoon(ctx, one)
			if err != nil {
				stayed[i] = true

				r.log.Warn("scene: speaker did not leave the group", "speaker", one.name, "err", err)
			}
		})
	}

	group.Wait()

	freed := make([]*sceneSpeaker, 0, len(listeners))

	for i, one := range listeners {
		if !stayed[i] {
			freed = append(freed, one)
		}
	}

	return freed
}

// leaveSoon takes one out of its group, and asks a second time when that fails: another
// change of the group may have been under way.
func (r *sceneRun) leaveSoon(ctx context.Context, one *sceneSpeaker) error {
	if one.Follows == "" {
		return nil
	}

	try := func() error {
		once, cancel := context.WithTimeout(ctx, sceneLeaveTimeout)
		defer cancel()

		return r.leave(once, one)
	}

	err := try()
	if err == nil {
		return nil
	}

	select {
	case <-ctx.Done():
		return err
	case <-time.After(sceneRetry):
		return try()
	}
}

// playOn has the speakers that were let go play on what they heard, now, together: a radio
// station any speaker can play by itself. Anything else stopped with its leader; of a media
// server's folder a speaker reports only the track.
func (r *sceneRun) playOn(ctx context.Context, now *speaker.NowPlaying, freed []*sceneSpeaker) {
	station := now.StationID
	if speaker.OwnStream(now.Location) {
		station = now.Location
	}

	if now.Source != sourceTuneIn || station == "" || now.PlayStatus == playPaused {
		return
	}

	item := speaker.Item{Source: sourceTuneIn, Name: now.Station, Location: station, Art: ""}

	first := r.firstToPlay(ctx, freed, &item)
	if first == nil {
		return
	}

	var group sync.WaitGroup
	defer group.Wait()

	// Each by itself, so one that does not come holds up nobody.
	for _, one := range freed {
		if one == first {
			continue
		}

		group.Go(func() {
			err := r.atOwnLevel(ctx, one, func() error { return r.invite(ctx, first, one) })
			if err != nil {
				r.log.Warn("scene: speaker does not play on", "speaker", one.name, "err", err)
			}
		})
	}
}

// firstToPlay starts item on the first of the speakers that can, and returns it; nil when
// none can.
func (r *sceneRun) firstToPlay(ctx context.Context, freed []*sceneSpeaker, item *speaker.Item) *sceneSpeaker {
	for _, one := range freed {
		if ctx.Err() != nil {
			return nil
		}

		// One that does not answer leaves time for the next.
		once, cancel := context.WithTimeout(ctx, writeDeadline)
		err := r.atOwnLevel(once, one, func() error { return r.playItem(once, one, item) })

		cancel()

		if err == nil {
			return one
		}

		r.log.Warn("scene: speaker does not play on by itself", "speaker", one.name, "err", err)
	}

	return nil
}

// atOwnLevel starts something on one speaker and gives it back the volume it had: leaving
// the group put it in standby, and a speaker that wakes bounds its volume. The error is
// start's: a speaker at another volume does play.
func (r *sceneRun) atOwnLevel(ctx context.Context, one *sceneSpeaker, start func() error) error {
	var had struct {
		Volume *int `json:"volume"`
	}

	_ = r.ask(ctx, one, http.MethodGet, "/api/volume", nil, &had)

	err := start()
	if err != nil || had.Volume == nil {
		return err
	}

	_ = r.ask(ctx, one, http.MethodPost, "/api/volume", map[string]int{"volume": *had.Volume}, nil)

	return nil
}
