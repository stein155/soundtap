// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	// podcastPeers is more speakers than a house has.
	podcastPeers = 16
)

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
	peers := s.peerAddresses(podcastPeers)

	for id := range upToDate {
		if _, here := peers[id]; !here {
			delete(upToDate, id) // back later, it may have missed something
		}
	}

	for peerID, base := range peers {
		if upToDate[peerID] {
			continue
		}

		// Only a speaker hears what the household listens to.
		err := s.peerVerified(ctx, peerID, base)
		if err == nil {
			err = s.tradePodcasts(ctx, base)
		}

		var answer *peerAnswerError
		if err != nil && !errors.As(err, &answer) {
			s.log.Debug("podcasts not traded", "peer", peerID, "err", err)

			continue // tried again at the next look
		}

		// A speaker that answers something else runs a build from before podcasts.
		upToDate[peerID] = true
	}
}

// tradePodcasts gives the speaker at base all this one knows and takes in its answer.
func (s *Server) tradePodcasts(ctx context.Context, base string) error {
	payload, err := json.Marshal(withLists(s.podcasts.Store().State()))
	if err != nil {
		return fmt.Errorf("podcasts: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+podcastMergePath, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("podcasts: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := s.peerNet.client.Do(req)
	if err != nil {
		return fmt.Errorf("podcasts: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return &peerAnswerError{request: "POST " + podcastMergePath, status: resp.Status}
	}

	var theirs podcasts.State

	err = json.NewDecoder(io.LimitReader(resp.Body, podcastStateMax)).Decode(&theirs)
	if err != nil {
		return fmt.Errorf("podcasts: %w", err)
	}

	err = s.podcasts.Merge(theirs)
	if err != nil {
		return fmt.Errorf("podcasts: %w", err)
	}

	return nil
}
