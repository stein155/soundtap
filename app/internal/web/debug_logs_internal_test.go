// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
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

// A link planted under a log's name must not carry the file it points to into the bundle.
func TestLogReadersSkipALink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	path := filepath.Join(dir, "soundtap-install.log")

	err := os.WriteFile(secret, []byte("not for the bundle\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(secret, path)
	if err != nil {
		t.Skip("no symbolic link here:", err)
	}

	if _, ok := readCapped(path, supportFileMax); ok {
		t.Error("readCapped followed the link")
	}

	if got := tailFile(path, debugLogTail); got != unreadable {
		t.Errorf("linked log = %q, want %q", got, unreadable)
	}
}

// wpa_supplicant's configuration is in /tmp too, and the redactor reads it before any log.
func TestRedactorSkipsAFIFOConfiguration(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "wpa_supplicant.conf")

	err := syscall.Mkfifo(path, 0o600)
	if err != nil {
		t.Skip("no FIFO here:", err)
	}

	done := make(chan struct{})

	go func() {
		defer close(done)

		new(secretCollector).wpaConf(path)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO configuration blocked")
	}
}

// A support bundle is made one at a time: a request that comes while one of its kind is
// being made gets that one, and the other kind waits. A log follower asking every 15 s for a
// bundle that took 20 s on an ST10 had two made at once.
func TestBundleFlightMakesOneAtATime(t *testing.T) {
	t.Parallel()

	var (
		flight          bundleFlight
		made, busy, top atomic.Int32
	)

	release, started := make(chan struct{}), make(chan bundleKind, 3)
	makeIt := func(kind bundleKind) func(context.Context) bundleMade {
		return func(context.Context) bundleMade {
			made.Add(1)

			now := busy.Add(1)
			if now > top.Load() {
				top.Store(now)
			}

			started <- kind

			<-release

			busy.Add(-1)

			return bundleMade{body: []byte(strconv.Itoa(int(kind)))}
		}
	}

	ctx := t.Context()
	results := make(chan string, 3)
	get := func(kind bundleKind) {
		got, err := flight.get(ctx, kind, makeIt(kind))
		if err != nil {
			t.Error(err)
		}

		results <- string(got.body)
	}

	go get(bundleText)

	if <-started != bundleText {
		t.Fatal("the archive was made first")
	}

	go get(bundleText)    // joins the plain text being made
	go get(bundleArchive) // waits for it, then is made

	time.Sleep(100 * time.Millisecond)

	if made.Load() != 1 {
		t.Fatalf("%d bundles made while the first was, want 1", made.Load())
	}

	close(release)

	got := []string{<-results, <-results, <-results}
	slices.Sort(got)

	if !slices.Equal(got, []string{"0", "0", "1"}) || made.Load() != 2 || top.Load() != 1 {
		t.Errorf("bodies %q, %d made, %d at once; want 0, 0, 1, 2 made, one at a time",
			got, made.Load(), top.Load())
	}
}

// A request whose client goes away while another request's bundle is made stops waiting.
func TestBundleFlightWaiterLeaves(t *testing.T) {
	t.Parallel()

	var flight bundleFlight

	release, started := make(chan struct{}), make(chan struct{})

	go func() {
		_, _ = flight.get(context.Background(), bundleText, func(ctx context.Context) bundleMade {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("a bundle is made without a time limit, so a hung step holds every later one")
			}

			close(started)
			<-release

			return bundleMade{}
		})
	}()

	defer close(release)

	<-started

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := flight.get(ctx, bundleText, func(context.Context) bundleMade {
		t.Error("made a second bundle")

		return bundleMade{}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("get = %v, want context.Canceled", err)
	}
}
