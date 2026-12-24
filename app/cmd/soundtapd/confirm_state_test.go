// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"testing"
	"testing/synctest"
	"time"
)

// The page follows the wait by its state: waiting, then confirmed the moment the hold
// counts, or expired when the window ends.
func TestConfirmState(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		if got, action := conf.state(); got != "" || action != "" {
			t.Fatalf("before any request: %q %q", got, action)
		}

		done := wait(conf, "POST /api/reboot")

		if got, action := conf.state(); got != "waiting" || action != "POST /api/reboot" {
			t.Fatalf("while a request waits: %q %q", got, action)
		}

		conf.held(conf.waiting())

		if got, action := conf.state(); got != "confirmed" || action != "" {
			t.Fatalf("after the hold: %q %q", got, action)
		}

		err := <-done
		if err != nil {
			t.Fatalf("the held request: %v", err)
		}

		done = wait(conf, "POST /api/reboot")

		time.Sleep(conf.window)
		synctest.Wait()

		if got, _ := conf.state(); got != "expired" {
			t.Fatalf("after the window: %q", got)
		}

		err = <-done
		if err == nil {
			t.Fatal("the expired request was let through")
		}
	})
}
