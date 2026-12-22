// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapserverStateKeptOnlyWhenMoreThanLastSeenChanges(t *testing.T) {
	t.Parallel()

	run, keep := t.TempDir(), filepath.Join(t.TempDir(), "keep")
	write := func(s string) {
		t.Helper()

		err := os.WriteFile(filepath.Join(run, snapserverState), []byte(s), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	kept := func() string {
		data, _ := os.ReadFile(filepath.Join(keep, snapserverState))

		return string(data)
	}
	first := `{"id":"x","lastSeen":{"sec":1,"usec":2},"latency":380,"volume":{"percent":100}}`
	seenAgain := `{"id":"x","lastSeen":{"sec":31,"usec":7},"latency":380,"volume":{"percent":100}}`
	newLatency := `{"id":"x","lastSeen":{"sec":46,"usec":7},"latency":381,"volume":{"percent":100}}`
	newVolume := `{"id":"x","lastSeen":{"sec":61,"usec":7},"latency":381,"volume":{"percent":40}}`

	var (
		last []byte
		err  error
	)

	write(first)

	last, err = keepSnapserverOnce(run, keep, last)
	if err != nil || kept() != first {
		t.Fatalf("first state not kept: %v %q", err, kept())
	}

	write(seenAgain)

	last, err = keepSnapserverOnce(run, keep, last)
	if err != nil || kept() != first {
		t.Fatalf("a lastSeen-only change reached flash: %v %q", err, kept())
	}

	write(newLatency)

	last, err = keepSnapserverOnce(run, keep, last)
	if err != nil || kept() != first {
		t.Fatalf("a latency-only change reached flash: %v %q", err, kept())
	}

	write(newVolume)

	_, err = keepSnapserverOnce(run, keep, last)
	if err != nil || kept() != newVolume {
		t.Fatalf("a volume change was not kept: %v %q", err, kept())
	}

	// A boot seeds tmpfs from flash; a soundtapd restart keeps the newer tmpfs copy.
	fresh := filepath.Join(t.TempDir(), "run")
	log := slog.New(slog.DiscardHandler)
	seedSnapserverState(fresh, keep, log)

	if data, _ := os.ReadFile(filepath.Join(fresh, snapserverState)); string(data) != newVolume {
		t.Fatalf("boot did not seed from flash: %q", data)
	}

	write(seenAgain)
	seedSnapserverState(run, keep, log)

	if data, _ := os.ReadFile(filepath.Join(run, snapserverState)); string(data) != seenAgain {
		t.Fatalf("restart overwrote the live copy: %q", data)
	}

	// A factory reset removes the kept copy and restarts soundtapd: tmpfs must not
	// bring the old clients back.
	removeErr := os.Remove(filepath.Join(keep, snapserverState))
	if removeErr != nil {
		t.Fatal(removeErr)
	}

	seedSnapserverState(run, keep, log)

	_, statErr := os.Stat(filepath.Join(run, snapserverState))
	if !os.IsNotExist(statErr) {
		t.Fatalf("live copy survived a reset: %v", statErr)
	}
}

// snapserver rewrites server.json in place. A copy read half way through that rewrite
// must not replace the good one on flash: the next boot would seed snapserver with it,
// and the groups and clients would be gone.
func TestSnapserverStateHalfWrittenIsNotKept(t *testing.T) {
	t.Parallel()

	run, keep := t.TempDir(), t.TempDir()
	good := []byte(`{"ConfigVersion":2,"Groups":[{"id":"g1","clients":[]}]}`)

	err := os.WriteFile(filepath.Join(keep, snapserverState), good, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	for _, partial := range []string{``, `{"ConfigVersion":2,"Groups":[{"id"`} {
		err = os.WriteFile(filepath.Join(run, snapserverState), []byte(partial), 0o600)
		if err != nil {
			t.Fatal(err)
		}

		last, err := keepSnapserverOnce(run, keep, good)
		if err == nil {
			t.Errorf("%q kept without a word", partial)
		}

		if !bytes.Equal(last, good) {
			t.Errorf("%q: last = %q, want the good copy's", partial, last)
		}

		kept, err := os.ReadFile(filepath.Join(keep, snapserverState))
		if err != nil || !bytes.Equal(kept, good) {
			t.Errorf("%q replaced the kept copy: %q %v", partial, kept, err)
		}
	}
}
