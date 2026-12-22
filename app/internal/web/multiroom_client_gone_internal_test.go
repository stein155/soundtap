// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/snapcast"
)

// errSnapserverRefused is snapserver not answering while the client still waits.
var errSnapserverRefused = errors.New("snapcast dial: connection refused")

// blockingMultiroom answers GetStatus with err at once, or, with err nil, only when its
// context ends.
type blockingMultiroom struct {
	fakeMultiroom

	err     error
	started chan struct{}
}

func (b *blockingMultiroom) GetStatus(ctx context.Context) (snapcast.Status, error) {
	if b.err != nil {
		return snapcast.Status{Groups: nil}, b.err
	}

	close(b.started)
	<-ctx.Done()

	return snapcast.Status{Groups: nil}, fmt.Errorf("snapcast status: %w", ctx.Err())
}

func newBlockingMultiroom(err error) *blockingMultiroom {
	return &blockingMultiroom{
		fakeMultiroom: fakeMultiroom{
			statuses: nil, volumeID: "", volume: snapcast.Volume{Percent: 0, Muted: false},
			groupID: "", clients: nil, latency: nil,
		},
		err:     err,
		started: make(chan struct{}),
	}
}

// multiroomLogged asks GET /api/multiroom and returns what the server logged. With a
// backend that blocks, the client hangs up once snapserver is being asked.
func multiroomLogged(t *testing.T, backend *blockingMultiroom) string {
	t.Helper()

	var logged bytes.Buffer

	srv := testServer()
	srv.log = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv.ReconfigureForTest(func(o *Options) { o.Multiroom.Backend, o.Multiroom.LocalID = backend, "local" })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	if backend.err == nil {
		go func() {
			<-backend.started
			cancel()
		}()
	}

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/multiroom", nil)
	req.Host = "127.0.0.1:8080"
	srv.Handler().ServeHTTP(httptest.NewRecorder(), req)

	return logged.String()
}

// A client that hangs up while snapserver is asked (a page reloaded, a probe that gave up
// during boot) is not the speaker failing: no WARN, a debug line instead.
func TestMultiroomStatusClientGoneIsNoWarning(t *testing.T) {
	t.Parallel()

	logged := multiroomLogged(t, newBlockingMultiroom(nil))
	if strings.Contains(logged, "level=WARN") || !strings.Contains(logged, "the client went away") {
		t.Fatalf("log = %q, want one debug line and no WARN", logged)
	}
}

// snapserver failing while the client still waits is a WARN, as before.
func TestMultiroomStatusFailureStillWarns(t *testing.T) {
	t.Parallel()

	logged := multiroomLogged(t, newBlockingMultiroom(errSnapserverRefused))
	if !strings.Contains(logged, "level=WARN") || !strings.Contains(logged, "multiroom status failed") {
		t.Fatalf("log = %q, want the WARN", logged)
	}
}

// A canceled backend call while the client still waits (the call's own context ended, not
// the request's) is the speaker failing a live request: still a WARN, not the client gone.
func TestMultiroomStatusCanceledWhileClientWaitsStillWarns(t *testing.T) {
	t.Parallel()

	logged := multiroomLogged(t, newBlockingMultiroom(fmt.Errorf("snapcast status: %w", context.Canceled)))
	if !strings.Contains(logged, "level=WARN") || strings.Contains(logged, "the client went away") {
		t.Fatalf("log = %q, want the WARN", logged)
	}
}
