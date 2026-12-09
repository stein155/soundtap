// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// refusingSources is a speaker that refuses every source claim and standby.
type refusingSources struct{ Backend }

var errRefused = errors.New("refused")

func (refusingSources) SetSource(context.Context, string) error { return errRefused }
func (refusingSources) EnterStandby(context.Context) error      { return errRefused }

// A daemon's claim the speaker refuses is an error, not a 200: a source script told 200
// believes it owns the amp, and an error lets its post retry.
func TestSourceClaimRefusedIsAnError(t *testing.T) {
	t.Parallel()

	srv, _, _ := radioServerWith(t, func(sp *countingBackend) Backend { return refusingSources{sp} })
	handler := srv.Handler()

	for _, body := range []string{`{"source":"AIRPLAY"}`, `{"source":"STANDBY"}`} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/source", strings.NewReader(body))
		req.Host, req.RemoteAddr = "127.0.0.1:8000", "127.0.0.1:54321"
		req.Header.Set("Content-Type", "application/json")

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Errorf("POST /api/source %s = %d %s, want 500", body, rec.Code, rec.Body)
		}
	}
}
