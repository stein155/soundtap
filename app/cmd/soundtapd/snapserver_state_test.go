// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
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

// snapserver's user owns the folder server.json lives in, and it parses what any follower
// sends. A link it puts there in place of the file must not have soundtapd copy another
// file to flash, from where the next boot would hand it back to snapserver.
func TestSnapserverStateLinkIsNotKept(t *testing.T) {
	t.Parallel()

	run, keep := t.TempDir(), t.TempDir()
	secret := filepath.Join(t.TempDir(), "settings.json")

	err := os.WriteFile(secret, []byte(`{"mqtt":{"password":"hunter2"}}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(secret, filepath.Join(run, snapserverState))
	if err != nil {
		t.Fatal(err)
	}

	_, err = keepSnapserverOnce(run, keep, nil)
	if err == nil {
		t.Error("a link in place of server.json was read without a word")
	}

	kept, readErr := os.ReadFile(filepath.Join(keep, snapserverState))
	if readErr == nil {
		t.Errorf("the link's target was kept on flash: %q", kept)
	}
}

// After a soundtapd restart the folder may hold a link to a file that is not there. Seeding
// through it would write that file as soundtapd, with what snapserver had kept, and open
// it to everyone.
func TestSnapserverStateIsNotSeededThroughALink(t *testing.T) {
	t.Parallel()

	run, keep := t.TempDir(), t.TempDir()
	planted := filepath.Join(t.TempDir(), "paired-clients.json")
	kept := []byte(`[{"id":"00000000","sha256":"00"}]`)

	err := os.WriteFile(filepath.Join(keep, snapserverState), kept, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(planted, filepath.Join(run, snapserverState))
	if err != nil {
		t.Fatal(err)
	}

	seedSnapserverState(run, keep, slog.New(slog.DiscardHandler))

	_, statErr := os.Lstat(planted)
	if statErr == nil {
		t.Error("seeding wrote the file the link named")
	}

	info, err := os.Lstat(filepath.Join(run, snapserverState))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("server.json is not a seeded regular file: %v %v", info, err)
	}

	if data, _ := os.ReadFile(filepath.Join(run, snapserverState)); !bytes.Equal(data, kept) {
		t.Errorf("seeded %q, want the kept copy", data)
	}
}

// A FIFO under the name must not hold the keeper: it is refused, not read.
func TestSnapserverStateFIFOIsNotRead(t *testing.T) {
	t.Parallel()

	run, keep := t.TempDir(), t.TempDir()

	err := syscall.Mkfifo(filepath.Join(run, snapserverState), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, err = keepSnapserverOnce(run, keep, nil)
	if !errors.Is(err, errSnapserverStateNotAFile) {
		t.Fatalf("keepSnapserverOnce = %v, want errSnapserverStateNotAFile", err)
	}
}
