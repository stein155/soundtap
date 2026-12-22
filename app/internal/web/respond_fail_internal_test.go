// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// failCase is one call of fail: its error, whether the request comes through the API's
// writer (jsonRouterErrors) or a bare one, whether its client went away, and whether that
// must log a WARN.
type failCase struct {
	err                 error
	wrapped, gone, warn bool
}

// failLogged runs fail for test and returns what the server logged.
func failLogged(t *testing.T, test failCase) string {
	t.Helper()

	var logged bytes.Buffer

	srv := testServer()
	srv.log = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	if test.gone {
		cancel()
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		srv.fail(w, "status failed", test.err)
	}))
	if test.wrapped {
		handler = jsonRouterErrors(handler)
	}

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/x", nil))

	return logged.String()
}

// A canceled call is a debug line only when the request's own context was canceled (the
// client hung up during boot, or soundtapd is stopping). A call canceled while the client
// still waits, a deadline or any other failure stays a WARN.
func TestFailWarnsUnlessTheClientWentAway(t *testing.T) {
	t.Parallel()

	canceled := fmt.Errorf("snapcast status: %w", context.Canceled)
	deadline := fmt.Errorf("snapcast status: %w", context.DeadlineExceeded)

	for name, test := range map[string]failCase{
		"canceled, client gone":   {canceled, true, true, false},
		"canceled, client waits":  {canceled, true, false, true},
		"canceled, no API writer": {canceled, false, true, true},
		"deadline, client gone":   {deadline, true, true, true},
		"refused, client waits":   {errSnapserverRefused, true, false, true},
	} {
		logged := failLogged(t, test)
		if strings.Contains(logged, "level=WARN") != test.warn || !strings.Contains(logged, "status failed") {
			t.Errorf("%s: log = %q, want WARN %v", name, logged, test.warn)
		}
	}
}
