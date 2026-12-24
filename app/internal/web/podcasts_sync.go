// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/stein155/soundtap/app/internal/podcasts"
)

// Every speaker of a household keeps all its podcasts (ADR 0148) and tells the others what
// changed here. One that was off or out of reach catches up when it is seen again; there is
// no speaker the others depend on.

const (
	// podcastSettle gathers changes that come together, such as a stop and the follow after.
	podcastSettle = time.Second
	// podcastLook is how often the speakers in the house are looked at for a new one.
	podcastLook = 30 * time.Second
	// podcastAll is how often every speaker is asked again, for one that was updated since,
	// or restored from a backup.
	podcastAll = time.Hour
)

// ask reads an answer up to scenesMaxBytes; this does not compile once a household's podcasts
// may be larger than that.
const _ = uint(scenesMaxBytes - podcastStateMax)

// podcastSync tells the other speakers what changed.
type podcastSync struct {
	changed chan struct{}
	// settle and look are podcastSettle and podcastLook; tests shorten them.
	settle, look time.Duration
}

func newPodcastSync() *podcastSync {
	return &podcastSync{changed: make(chan struct{}, 1), settle: podcastSettle, look: podcastLook}
}

func (p *podcastSync) nudge() {
	select {
	case p.changed <- struct{}{}:
	default: // already on its way
	}
}

// syncPodcasts keeps the podcasts of the household's speakers the same, until ctx ends.
func (s *Server) syncPodcasts(ctx context.Context) {
	look, all := time.NewTicker(s.podcastSync.look), time.NewTicker(podcastAll)
	defer look.Stop()
	defer all.Stop()

	upToDate := map[string]bool{} // the speakers that have what this one knows

	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		case <-all.C:
			clear(upToDate)
		case <-s.podcastSync.changed:
			clear(upToDate)

			select {
			case <-ctx.Done():
				return
			case <-time.After(s.podcastSync.settle):
			}
		}

		s.exchangePodcasts(ctx, upToDate)
	}
}

// exchangePodcasts trades with every speaker in the house not in upToDate, and keeps
// upToDate to those that are there.
func (s *Server) exchangePodcasts(ctx context.Context, upToDate map[string]bool) {
	eachPeerOnce(ctx, s, "podcasts", upToDate, func() bool { return true }, s.tradePodcasts)
}

// tradePodcasts gives the speaker at base all this one knows and takes in its answer.
func (s *Server) tradePodcasts(ctx context.Context, base string) error {
	var theirs podcasts.State

	ours := withLists(s.podcasts.Store().State())

	err := s.ask(ctx, &sceneSpeaker{base: base}, http.MethodPost, podcastMergePath, ours, &theirs)
	if err != nil {
		return err
	}

	err = s.podcasts.Merge(theirs)
	if err != nil {
		return fmt.Errorf("podcasts: %w", err)
	}

	return nil
}
