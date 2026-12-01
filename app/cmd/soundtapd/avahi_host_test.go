// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestRunAfterHostNameRestartsOnEveryChange(t *testing.T) {
	t.Parallel()

	hosts := newHostName()
	started := make(chan context.Context, 4)
	log := slog.New(slog.DiscardHandler)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	done := make(chan struct{})

	go func() {
		defer close(done)

		runAfterHostName(ctx, hosts, time.Minute, log, func(c context.Context) {
			started <- c

			<-c.Done()
		})
	}()

	select {
	case <-started:
		t.Fatal("started before avahi had the host name")
	case <-time.After(300 * time.Millisecond):
	}

	hosts.set("soundtap-a.local")

	first := waitStart(t, started)

	// The name avahi settled on changes (a conflict): a restart.
	hosts.set("soundtap-a-2.local")

	select {
	case <-first.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("run kept going after the host name changed")
	}

	second := waitStart(t, started)

	// Every later change restarts: a conflict can come hours after the boot.
	hosts.set("soundtap-a-3.local")

	select {
	case <-second.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("run kept going after a second host name change")
	}

	waitStart(t, started)

	stop()
	<-done
}

func TestRunAfterHostNameStartsAnywayAfterTheWait(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 1)
	log := slog.New(slog.DiscardHandler)

	runAfterHostName(t.Context(), newHostName(), 50*time.Millisecond, log, func(context.Context) {
		started <- struct{}{}
	})

	select {
	case <-started:
	default:
		t.Fatal("never started without a host name")
	}
}

func waitStart(t *testing.T, started <-chan context.Context) context.Context {
	t.Helper()

	select {
	case c := <-started:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("run did not start")

		return nil
	}
}

func TestRunAfterHostNameRestartsWhenTheNameComesAfterTheWait(t *testing.T) {
	t.Parallel()

	hosts := newHostName()
	started := make(chan context.Context, 4)
	log := slog.New(slog.DiscardHandler)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	done := make(chan struct{})

	go func() {
		defer close(done)

		runAfterHostName(ctx, hosts, 50*time.Millisecond, log, func(c context.Context) {
			started <- c

			<-c.Done()
		})
	}()

	first := waitStart(t, started)

	// avahi was slow: its name arrives after librespot started anyway.
	hosts.set("soundtap-a.local")

	select {
	case <-first.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("run kept going after the host name arrived")
	}

	waitStart(t, started)
	stop()
	<-done
}
