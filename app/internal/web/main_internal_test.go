// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net"
	"net/http"
	"testing"
)

func TestMain(m *testing.M) {
	// Every httptest server's Close drops the idle connections of http.DefaultTransport, which
	// the tests here share through http.DefaultClient: one test's Close broke another's request
	// in flight. Behind a type without CloseIdleConnections, a Close leaves them alone.
	http.DefaultTransport = struct{ http.RoundTripper }{http.DefaultTransport}
	// No test here looks a name up on the network: one a body names (FuzzBodies) fails as it
	// would without network. Set once, before any test runs: set in a test, it raced with the
	// dials that earlier tests left running.
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, net.UnknownNetworkError("none in this test")
	}}

	m.Run()
}

// testPeers are the peer asks a test server starts with. An ask left running would outlive
// its test, and follow tests name hosts like 10.0.1.126 that nothing answers: a real ask
// would leave its dial running past the test.
func testPeers() peerHooks {
	return peerHooks{
		port:               "",
		role:               func(context.Context, string) (string, bool) { return "", true },
		now:                nil,
		reachable:          nil,
		allowFollower:      nil,
		listenInBackground: func(string) func(context.Context) { return func(context.Context) {} },
		confirmListen:      func(context.Context, string) (string, error) { return "test", nil },
		commitListen:       func(context.Context, string, string) error { return nil },
		lookup:             nil,
	}
}

// testServer is a bare Server set up as UseTestPeers sets one up.
func testServer() *Server {
	srv := new(Server)
	srv.UseTestPeers()

	return srv
}
