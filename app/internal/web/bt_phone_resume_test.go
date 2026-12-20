// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"testing"
	"time"
)

func TestBluetoothPhoneStatusAfterWebPause(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		statuses []string
		wait     time.Duration
		want     string
	}{
		{"acknowledged", []string{"paused", "playing"}, 0, "PLAY_STATE"},
		{"stale playing", []string{"playing"}, 0, "PAUSE_STATE"},
		{"no acknowledgement", []string{"playing"}, 2100 * time.Millisecond, "PLAY_STATE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			handler, spk := newServer(t)
			doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH"}`)

			rec := do(t, handler, "POST", "/api/key", `{"key":"PAUSE"}`)
			if rec.Code != 200 {
				t.Fatalf("pause: %d %s", rec.Code, rec.Body)
			}

			time.Sleep(test.wait)

			for _, status := range test.statuses {
				body := `{"source":"BLUETOOTH","event":"status_` + status + `"}`
				rec = doLoopbackCT(t, handler, "POST", "/api/source", "application/json", body)

				if rec.Code != 200 {
					t.Fatalf("status %s: %d %s", status, rec.Code, rec.Body)
				}
			}

			if got := spk.StatusSnapshot().PlayStatus; got != test.want {
				t.Fatalf("status = %s, want %s", got, test.want)
			}
		})
	}
}

func TestBluetoothDisconnectEndsPauseGuard(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH"}`)
	do(t, handler, "POST", "/api/key", `{"key":"PAUSE"}`)
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH","event":"disconnected"}`)

	if got := spk.StatusSnapshot().PlayStatus; got != "PAUSE_STATE" {
		t.Fatalf("disconnect did not leave source paused: %s", got)
	}

	body := `{"source":"BLUETOOTH","event":"status_playing"}`
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", body)

	if got := spk.StatusSnapshot().PlayStatus; got != "PLAY_STATE" {
		t.Fatalf("new session inherited previous pause guard: %s", got)
	}
}
