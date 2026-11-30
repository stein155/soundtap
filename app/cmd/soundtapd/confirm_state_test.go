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
//
//nolint:paralleltest // swaps the package variable confirmTokenPath
func TestConfirmState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conf := testConfirmer(t)

		if got := conf.state(); got != "" {
			t.Fatalf("before any request: %q", got)
		}

		done := wait(conf, "POST /api/reboot")

		if got := conf.state(); got != "waiting" {
			t.Fatalf("while a request waits: %q", got)
		}

		conf.held(conf.waiting())

		if got := conf.state(); got != "confirmed" {
			t.Fatalf("after the hold: %q", got)
		}

		err := <-done
		if err != nil {
			t.Fatalf("the held request: %v", err)
		}

		done = wait(conf, "POST /api/reboot")

		time.Sleep(conf.window)
		synctest.Wait()

		if got := conf.state(); got != "expired" {
			t.Fatalf("after the window: %q", got)
		}

		err = <-done
		if err == nil {
			t.Fatal("the expired request was let through")
		}
	})
}
