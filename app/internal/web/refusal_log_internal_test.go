// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/web/firmware"
)

// An update, a restore or a factory reset refused because another speaker operation runs answers 409, and
// the support bundle's log says so: the page's message is gone once it is closed.
func TestABusyUpdateOrRestoreSaysSoInTheLog(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.fw = firmware.New(nil, t.TempDir())

	var logged bytes.Buffer

	srv.log = slog.New(slog.NewTextHandler(&logged, nil))

	if !srv.fw.TryLock() {
		t.Fatal("install lock taken")
	}
	defer srv.fw.Unlock()

	for _, call := range []struct {
		handler http.HandlerFunc
		path    string
		logged  string
	}{
		{srv.updateCore, "/api/core-update", "core update refused"},
		{srv.importBackup, "/api/backup", "backup restore refused"},
		{srv.factoryReset, "/api/factory-reset", "factory reset refused"},
	} {
		rec := httptest.NewRecorder()
		body := strings.NewReader(`{"confirm":true}`)
		call.handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, call.path, body))

		if rec.Code != http.StatusConflict || !strings.Contains(logged.String(), call.logged) {
			t.Errorf("POST %s: %d %s, log:\n%s", call.path, rec.Code, rec.Body, logged.String())
		}
	}
}
