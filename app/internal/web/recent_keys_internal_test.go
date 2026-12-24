// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"net/http"
	"testing"
)

// A station left by a key goes on the recent list however the key came: the speaker's
// preset button, POWER, AUX, a preset played through the API or Bluetooth picked in the
// app, which records the station alone, not an AUX passed on the way. Before, only the web
// API's own changes recorded it, so a station changed on the speaker never showed up.
func TestKeysPutTheStationTheyLeaveOnTheRecentList(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		press func(*testing.T, *Server, *countingBackend)
	}{
		{"preset button", func(_ *testing.T, _ *Server, spk *countingBackend) { spk.ApplyKey("PRESET_2") }},
		{"power button", func(_ *testing.T, _ *Server, spk *countingBackend) { spk.ApplyKey("POWER") }},
		{"aux button", func(_ *testing.T, _ *Server, spk *countingBackend) { spk.ApplyKey("AUX_INPUT") }},
		{"preset through the API", func(t *testing.T, srv *Server, _ *countingBackend) {
			t.Helper()

			if rec := radioDo(t, srv.Handler(), http.MethodPost, "/api/play/2", ""); rec.Code != http.StatusOK {
				t.Fatalf("play = %d %s", rec.Code, rec.Body)
			}
		}},
		{"bluetooth picked in the app", func(t *testing.T, srv *Server, _ *countingBackend) {
			t.Helper()

			srv.userSources, srv.btPresent = []string{"AUX", "BLUETOOTH"}, func() bool { return true }

			rec := radioDo(t, srv.Handler(), http.MethodPost, "/api/user-source", `{"source":"BLUETOOTH"}`,
				"Content-Type", "application/json")
			if rec.Code != http.StatusOK {
				t.Fatalf("pick = %d %s", rec.Code, rec.Body)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			srv, spk, _ := radioServer(t)

			err := spk.StorePreset(t.Context(), 2, "TUNEIN", "stationurl", "/v1/playback/station/s2", "Two", "")
			if err != nil {
				t.Fatal(err)
			}

			playStation(t, spk)
			test.press(t, srv, spk)

			got := srv.recentStore.All()
			if len(got) != 1 || got[0].Name != "Radio 1" || got[0].Location != "/v1/playback/station/s1" {
				t.Fatalf("recent = %+v, want only the station that was playing", got)
			}
		})
	}
}

// A key that stays on what plays records nothing: a pause, a volume step, the same
// preset again. Each record is a write to flash.
func TestKeysThatStayRecordNothing(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)

	err := spk.StorePreset(t.Context(), 1, "TUNEIN", "stationurl", "/v1/playback/station/s1", "Radio 1", "")
	if err != nil {
		t.Fatal(err)
	}

	spk.ApplyKey("PRESET_1")
	spk.ConfirmPlaying(spk.BeginBuffering("TUNEIN"))

	for _, key := range []string{"VOLUME_UP", "MUTE", "PAUSE", "PLAY", "PRESET_1"} {
		spk.ApplyKey(key)
	}

	if got := srv.recentStore.All(); len(got) != 0 {
		t.Fatalf("recent = %+v, want nothing while the station stays", got)
	}
}
