// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"errors"
	"testing"
	"time"
)

// errRead is a step's failed read.
var errRead = errors.New("read")

// A failure that a success interrupts starts the count again; the limit-th failure in a row
// ends the poll with its error, and only the ones before it reach failed.
func TestPollEveryCountsFailuresInARow(t *testing.T) {
	t.Parallel()

	// Two failures, a success, then three failures: the third in a row ends it.
	script := []bool{false, false, true, false, false, false, true}
	steps, failed := 0, 0

	err := pollEvery(t.Context(), time.Millisecond, 3, func() (bool, error) {
		ok := script[steps]
		steps++

		if !ok {
			return false, errRead
		}

		return false, nil
	}, func(error) { failed++ })

	if !errors.Is(err, errRead) || steps != 6 || failed != 4 {
		t.Fatalf("err %v after %d steps, %d reported; want errRead after 6, 4 reported", err, steps, failed)
	}
}

// A step that reports done ends the poll without an error.
func TestPollEveryStopsWhenDone(t *testing.T) {
	t.Parallel()

	steps := 0

	err := pollEvery(t.Context(), time.Millisecond, 3, func() (bool, error) {
		steps++

		return steps == 2, nil
	}, func(error) { t.Error("no step failed") })
	if err != nil || steps != 2 {
		t.Fatalf("err %v after %d steps, want nil after 2", err, steps)
	}
}
