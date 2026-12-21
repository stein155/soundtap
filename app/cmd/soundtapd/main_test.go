// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package main

import (
	"net/http"
	"testing"
)

func TestMain(m *testing.M) {
	// Every httptest server's Close drops the idle connections of http.DefaultTransport, which
	// the probes here (watchdog, boot confirm, DACP) and their tests share through
	// http.DefaultClient: one test's Close broke another's request in flight. Behind a type
	// without CloseIdleConnections, a Close leaves them alone.
	http.DefaultTransport = struct{ http.RoundTripper }{http.DefaultTransport}

	m.Run()
}
