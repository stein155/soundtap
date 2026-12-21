// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/stein155/soundtap/app/internal/clocksync"
)

// realPeerLeader is the real ask, for the tests that run a peer it can reach.
//
//nolint:gochecknoglobals // saved before TestMain stubs it
var realPeerLeader func(context.Context, string) string

func TestMain(m *testing.M) {
	// An ask left running past its test would race the next test's package state.
	listenInBackground = func(string) func(context.Context) { return func(context.Context) {} }
	confirmListen = func(context.Context, string) (string, error) { return "test", nil }
	commitListen = func(context.Context, string, string) error { return nil }
	// Follow tests name hosts like 10.0.1.126 that nothing answers: a real ask would leave
	// its dial running past the test, reading peerIPAllowed while the next test swaps it.
	realPeerLeader, peerLeader = peerLeader, func(context.Context, string) string { return "" }
	peerRole = func(context.Context, string) (string, bool) { return "", true }
	// Fake peers in these tests are httptest servers on loopback.
	peerIPAllowed = func(ip net.IP) bool { return ip.IsLoopback() || privatePeerIP(ip) }
	// Every httptest server's Close drops the idle connections of http.DefaultTransport, which
	// the tests here share through http.DefaultClient: one test's Close broke another's request
	// in flight. Behind a type without CloseIdleConnections, a Close leaves them alone.
	http.DefaultTransport = struct{ http.RoundTripper }{http.DefaultTransport}
	// Tests run on hosts without an adapter; most of them describe a speaker that has one.
	bluetoothPresent = func() bool { return true }
	// The alarm tests run on a clock NTP has set; one test takes the marker away.
	synced, err := os.CreateTemp("", "clock-synced")
	if err != nil {
		panic(err)
	}

	_ = synced.Close()
	clocksync.Path = synced.Name()

	m.Run()

	_ = os.Remove(synced.Name())
}
