// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// hostName is the host name avahi holds for this speaker, as soundtapd's mDNS responder
// last read it. changed is closed when it takes another value.
type hostName struct {
	mu      sync.Mutex
	host    string
	changed chan struct{}
}

func newHostName() *hostName {
	return &hostName{mu: sync.Mutex{}, host: "", changed: make(chan struct{})}
}

// avahiHost is the speaker's: set by the responder, read by the receivers that publish
// through avahi themselves.
//
//nolint:gochecknoglobals // process-wide state: one avahi, one host name
var avahiHost = newHostName()

func (h *hostName) set(host string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if host == h.host {
		return
	}

	h.host = host
	close(h.changed)
	h.changed = make(chan struct{})
}

func (h *hostName) get() (string, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.host, h.changed
}

// runAfterHostName runs run once avahi has the speaker's host name, or after wait without
// one (no network yet, no responder). librespot registers _spotify-connect._tcp with avahi
// a single time and never looks again: when avahi's host name is set after librespot
// started, or changes later (a conflict), the service keeps pointing at the old name and a
// phone cannot find the speaker. So every change of the name ends run's context and starts
// run again.
func runAfterHostName(ctx context.Context, hosts *hostName, wait time.Duration, log *slog.Logger,
	run func(context.Context),
) {
	hasHost := func() bool {
		host, _ := hosts.get()

		return host != ""
	}

	if !waitUntil(ctx, wait, hasHost) && ctx.Err() == nil {
		log.Info("avahi host name not set yet; starting anyway", "after", wait)
	}

	for {
		host, changed := hosts.get()
		runCtx, cancel := context.WithCancel(ctx)

		var moved atomic.Bool

		go func() {
			select {
			case <-changed:
				moved.Store(true)
				cancel()
			case <-runCtx.Done():
			}
		}()

		run(runCtx)
		cancel()

		if ctx.Err() != nil || !moved.Load() {
			return
		}

		log.Info("avahi host name changed; starting again", "from", host)
	}
}
