// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBluetoothVolumeLetsTheSpeakerWin(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t) // 30
	post := func(from, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/bluetooth/volume",
			strings.NewReader(body))
		req.Host, req.RemoteAddr = "127.0.0.1:8000", from+":1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		return rec
	}

	rec := post("127.0.0.1", `{"volume":100,"expected":30}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"volume":40`) {
		t.Fatalf("capped raise: %d %s", rec.Code, rec.Body)
	}

	// A speaker key moves the level; the phone's event from before it loses.
	err := spk.SetVolume(t.Context(), 35)
	if err != nil {
		t.Fatal(err)
	}

	if rec := post("127.0.0.1", `{"volume":45,"expected":40}`); rec.Code != http.StatusConflict {
		t.Fatalf("stale: %d", rec.Code)
	}

	if rec := post("192.0.2.1", `{"volume":10,"expected":35}`); rec.Code != http.StatusForbidden {
		t.Fatalf("remote: %d", rec.Code)
	}

	if rec := post("127.0.0.1", `{"volume":10}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no expected: %d", rec.Code)
	}

	if v, _ := spk.Volume(t.Context()); v != 35 {
		t.Fatalf("volume %d, want the key's 35", v)
	}
}
