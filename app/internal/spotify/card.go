// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package spotify

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
)

// Soloist's playback statuses, as its WebSocket API reports them.
const (
	StatusBuffering = "buffering"
	StatusPlaying   = "playing"
	StatusPaused    = "paused"
	StatusStopped   = "stopped"
	StatusIdle      = "idle"
)

// cardMode is the hand-over file's mode: Soloist's audio library only looks whether it exists.
const cardMode = 0o644

// Card is the hand-over of the sound card to Soloist. Soloist's audio library writes to ALSA
// while it holds its own lock, and ALSA writes into the bus FIFO: when nothing reads the bus
// (the Mixer rests in standby, or another source owns the speaker) that write blocks for good
// and every Soloist thread waits behind it. While the hand-over file at Path exists the
// library keeps the card closed and writes nothing, so the file goes only after the SPOTIFY
// source was claimed, and comes back before a pause, a stop or another source.
type Card struct {
	// Path is the hand-over file, the library's APULSE_YIELD_PATH.
	Path string
	// Claim makes SPOTIFY own the speaker, as the arbiter does for any source; it wakes the
	// speaker and the Mixer that reads the bus.
	Claim func(ctx context.Context) error

	mu      sync.Mutex
	active  bool   // the last status was buffering or playing
	claimed bool   // the card is Soloist's
	gen     uint64 // counts Hold calls, so a hold during a claim wins
}

// Hold keeps the card from Soloist: it creates the hand-over file. The library closes the
// card within 50 ms.
func (c *Card) Hold() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.holdLocked()
}

// Status takes a playback status Soloist reported. A start (buffering or playing after
// anything else) claims the source and then gives Soloist the card; a pause or a stop holds
// the card again. A status that stays buffering or playing changes nothing, so after another
// source took over, Soloist's own late "playing" does not take the speaker back. An unknown
// status changes nothing either.
func (c *Card) Status(ctx context.Context, status string) error {
	c.mu.Lock()

	switch status {
	case StatusBuffering, StatusPlaying:
		start := !c.active
		c.active = true

		if !start {
			c.mu.Unlock()

			return nil
		}
	case StatusPaused, StatusStopped, StatusIdle:
		c.active = false
		err := c.holdLocked()
		c.mu.Unlock()

		return err
	default:
		c.mu.Unlock()

		return nil
	}

	gen := c.gen
	c.mu.Unlock()

	// Not under the lock: the claim runs the arbiter's handoff, which may ask this card to
	// yield for the source it replaces.
	err := c.Claim(ctx)
	if err != nil {
		return fmt.Errorf("claim the speaker for Soloist: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if gen != c.gen || !c.active {
		return nil // held again while the claim ran: another source or a pause came first
	}

	c.claimed = true

	err = os.Remove(c.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("give Soloist the card: %w", err)
	}

	return nil
}

// Claimed reports whether Soloist has the card.
func (c *Card) Claimed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.claimed
}

// Yield is the arbiter's yield for SPOTIFY when another source takes the speaker: hold the
// card first, so Soloist stops writing whatever the bus does next, then pause Soloist, then
// wait until the bus is quiet. It reports whether Spotify gave the speaker up without being
// stopped; a failed pause still leaves the card held, so nothing blocks.
func (c *Card) Yield(ctx context.Context, pause func(context.Context) error, busQuiet func()) bool {
	if c.Hold() != nil {
		return false // the file could not be made: let the arbiter stop Soloist
	}

	err := pause(ctx)

	if busQuiet != nil {
		busQuiet()
	}

	return err == nil || errors.Is(err, ErrNotConnected)
}

func (c *Card) holdLocked() error {
	c.claimed = false
	c.gen++

	f, err := os.OpenFile(c.Path, os.O_CREATE|os.O_WRONLY, cardMode)
	if err != nil {
		return fmt.Errorf("hold the card: %w", err)
	}

	return f.Close() //nolint:wrapcheck // closing an empty file just created
}
