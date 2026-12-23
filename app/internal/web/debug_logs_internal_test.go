// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// The logs live in /tmp, where any process can put a FIFO under a log's name before the
// log exists. Reading the bundle must not hang on it: a plain open blocks until a writer
// comes, which on GET /api/debug or a crash report is never.
func TestLogReadersSkipAFIFO(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "soundtap-start.log")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Skip("no FIFO here:", err)
	}

	done := make(chan string, 1)

	go func() {
		_, ok := readCapped(path, supportFileMax)
		if ok {
			done <- "readCapped read it"

			return
		}

		done <- tailFile(path, debugLogTail)
	}()

	select {
	case got := <-done:
		if got != unreadable {
			t.Errorf("FIFO log = %q, want %q", got, unreadable)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO log blocked")
	}
}
