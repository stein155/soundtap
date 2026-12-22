// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package hw

import (
	"context"
	"time"
)

// pollEvery calls step every interval until ctx ends or step reports done. A failed step
// goes to failed, unless it is the limit-th failure in a row: then pollEvery returns its
// error, so a watch on a line the board does not have gives up instead of warning forever
// into a RAM-backed log. A step that succeeds starts the count again.
func pollEvery(
	ctx context.Context, every time.Duration, limit int, step func() (bool, error), failed func(error),
) error {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	fails := 0

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}

		done, err := step()
		if err != nil {
			fails++
			if fails >= limit {
				return err
			}

			failed(err)

			continue
		}

		fails = 0

		if done {
			return nil
		}
	}
}
