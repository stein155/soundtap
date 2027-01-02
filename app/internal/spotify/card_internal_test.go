// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2027 SoundTap contributors

package spotify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var (
	errRefused = errors.New("powering off")
	errTimeout = errors.New("timeout")
)

// newCard is a card held from the start, whose claims are counted.
func newCard(t *testing.T) (*Card, *int) {
	t.Helper()

	claims := 0
	card := &Card{Path: filepath.Join(t.TempDir(), "release-card"), Claim: func(context.Context) error {
		claims++

		return nil
	}}

	err := card.Hold()
	if err != nil {
		t.Fatal(err)
	}

	return card, &claims
}

func held(card *Card) bool {
	_, err := os.Stat(card.Path)

	return err == nil
}

func report(t *testing.T, card *Card, statuses ...string) {
	t.Helper()

	for _, status := range statuses {
		err := card.Status(t.Context(), status)
		if err != nil {
			t.Fatalf("%s: %v", status, err)
		}
	}
}

// The card goes to Soloist only after the claim, comes back before a pause or stop, and every
// start after one claims again. Zolder froze when Soloist got the card with nothing reading
// the bus.
func TestCardGoesOnlyAfterTheClaim(t *testing.T) {
	t.Parallel()

	card, claims := newCard(t)
	card.Claim = func(context.Context) error {
		*claims++

		if !held(card) {
			t.Error("card given before the claim")
		}

		return nil
	}

	report(t, card, StatusBuffering)

	if *claims != 1 || held(card) || !card.Claimed() {
		t.Fatalf("after buffering: claims %d, held %v", *claims, held(card))
	}

	report(t, card, StatusPlaying, "loading", StatusPlaying)

	if *claims != 1 || held(card) {
		t.Fatalf("while playing: claims %d, held %v", *claims, held(card))
	}

	report(t, card, StatusPaused)

	if !held(card) || card.Claimed() {
		t.Fatal("card not held after the pause")
	}

	report(t, card, StatusPlaying)

	if *claims != 2 || held(card) {
		t.Fatalf("resume: claims %d, held %v", *claims, held(card))
	}

	report(t, card, StatusStopped)

	if !held(card) {
		t.Fatal("card not held after the stop")
	}
}

// A refused claim leaves the card held: Soloist waits at buffering instead of blocking.
func TestCardStaysHeldWhenTheClaimFails(t *testing.T) {
	t.Parallel()

	card, _ := newCard(t)
	card.Claim = func(context.Context) error { return errRefused }

	err := card.Status(t.Context(), StatusBuffering)
	if !errors.Is(err, errRefused) || !held(card) || card.Claimed() {
		t.Fatalf("err %v, held %v", err, held(card))
	}
}

// Another source takes the speaker while Soloist plays: the card is held before the pause,
// Soloist's late "playing" does not claim it back, and the next start from the phone does.
func TestCardYieldsToAnotherSource(t *testing.T) {
	t.Parallel()

	card, claims := newCard(t)
	report(t, card, StatusBuffering, StatusPlaying)

	var order []string

	pause := func(context.Context) error {
		if !held(card) {
			t.Error("paused before the card was held")
		}

		order = append(order, "pause")

		return nil
	}

	if !card.Yield(t.Context(), pause, func() { order = append(order, "quiet") }) {
		t.Fatal("yield refused")
	}

	if !held(card) || len(order) != 2 || order[0] != "pause" {
		t.Fatalf("held %v, order %v", held(card), order)
	}

	report(t, card, StatusPlaying)

	if *claims != 1 || !held(card) {
		t.Fatalf("late playing: claims %d, held %v", *claims, held(card))
	}

	report(t, card, StatusPaused, StatusBuffering)

	if *claims != 2 || held(card) {
		t.Fatalf("start again: claims %d, held %v", *claims, held(card))
	}
}

// Another source that takes the speaker while Soloist's own claim runs wins: the card stays
// held. The arbiter runs the yield from inside the claim's handoff.
func TestCardHeldWhenAnotherSourceWinsTheClaim(t *testing.T) {
	t.Parallel()

	card, _ := newCard(t)
	card.Claim = func(ctx context.Context) error {
		card.Yield(ctx, func(context.Context) error { return nil }, nil)

		return nil
	}

	report(t, card, StatusBuffering)

	if !held(card) || card.Claimed() {
		t.Fatal("card given to Soloist after another source took over")
	}
}

// A pause that fails still leaves the card held; Soloist not running counts as given up.
func TestCardYieldWhenThePauseFails(t *testing.T) {
	t.Parallel()

	card, _ := newCard(t)
	report(t, card, StatusBuffering)

	if card.Yield(t.Context(), func(context.Context) error { return errTimeout }, nil) {
		t.Error("a failed pause counted as given up")
	}

	if !held(card) {
		t.Error("card not held after a failed pause")
	}

	if !card.Yield(t.Context(), func(context.Context) error { return ErrNotConnected }, nil) {
		t.Error("Soloist not running did not count as given up")
	}
}
