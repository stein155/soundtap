// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The speaker logs a change through the web API with the client's address, and one that
// bt.sh passes on for the phone as Bluetooth.
func TestVolumeChangeLogNamesTheWebClientAndBluetooth(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)

	var buf bytes.Buffer
	spk.SetLog(slog.New(slog.NewTextHandler(&buf, nil)))

	post := func(target, body, from string) {
		t.Helper()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(body))
		req.Host, req.RemoteAddr = "127.0.0.1:8000", from+":51234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s %s: %d %s", target, body, rec.Code, rec.Body)
		}
	}

	post("/api/volume", `{"volume":44}`, "192.168.1.20")
	post("/api/mute", `{"muted":true}`, "192.168.1.21")
	post("/api/bluetooth/volume", `{"volume":40,"expected":44}`, "127.0.0.1")

	want := []string{
		`from=30 to=44 muted=false origin=web client=192.168.1.20`,
		`from=44 to=44 muted=true origin=web was_muted=false client=192.168.1.21`,
		`from=44 to=40 muted=true origin=bluetooth`,
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), &buf)
	}

	for i, line := range lines {
		if !strings.HasSuffix(line, want[i]) {
			t.Errorf("line %d = %q, want it to end in %q", i, line, want[i])
		}
	}
}
