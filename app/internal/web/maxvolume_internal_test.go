// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
)

// The maximum volume (ADR 0156) is a setting, live at once, and POST /api/volume answers
// the level it set, also for Spotify's slider and the group slider.
func TestMaxVolumeSettingHoldsTheVolume(t *testing.T) {
	t.Parallel()

	srv, spk, _ := radioServer(t)
	handler := srv.Handler()

	for _, bad := range []string{`{"maxVolume":-1}`, `{"maxVolume":101}`} {
		if rec := radioDo(t, handler, http.MethodPut, "/api/settings", bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s = %d, want 400", bad, rec.Code)
		}
	}

	radioDo(t, handler, http.MethodPost, "/api/volume", `{"volume":80}`)

	if rec := radioDo(t, handler, http.MethodPut, "/api/settings", `{"maxVolume":40}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT maxVolume=40 = %d %s", rec.Code, rec.Body)
	}

	if v, _ := spk.Volume(t.Context()); v != 40 {
		t.Fatalf("volume %d after the maximum went to 40, want 40", v)
	}

	var got struct {
		MaxVolume int `json:"maxVolume"`
	}

	err := json.Unmarshal(radioDo(t, handler, http.MethodGet, "/api/settings", "").Body.Bytes(), &got)
	if err != nil || got.MaxVolume != 40 {
		t.Fatalf("GET maxVolume = %d (%v), want 40", got.MaxVolume, err)
	}

	for _, body := range []string{
		`{"volume":90}`,
		`{"volume":90,"source":"SPOTIFY"}`,
		`{"volume":150,"group":true}`,
	} {
		rec := radioDo(t, handler, http.MethodPost, "/api/volume", body)

		var answer struct {
			Volume int `json:"volume"`
		}

		err := json.Unmarshal(rec.Body.Bytes(), &answer)
		if err != nil || answer.Volume != 40 {
			t.Fatalf("POST %s answered %s, want volume 40", body, rec.Body)
		}

		if v, _ := spk.Volume(t.Context()); v != 40 {
			t.Fatalf("POST %s: volume %d, want 40", body, v)
		}
	}

	radioDo(t, handler, http.MethodPut, "/api/settings", `{"maxVolume":0}`)
	radioDo(t, handler, http.MethodPost, "/api/volume", `{"volume":90}`)

	if v, _ := spk.Volume(t.Context()); v != 90 {
		t.Fatalf("volume %d with the maximum off, want 90", v)
	}
}

// An alarm that would wake louder than the maximum rings at the maximum, and dismissing it
// still gives back the volume from before.
func TestMaxVolumeAlarmGivesTheVolumeBack(t *testing.T) {
	t.Parallel()

	srv, spk := alarmServer(t, settings.Alarm{Enabled: true, Time: "07:00", Slot: 2, Timezone: ""}, "")
	srv.waits.alarmFallback = time.Hour
	handler := srv.Handler()
	ctx := context.Background()

	err := spk.SetVolume(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}

	if rec := radioDo(t, handler, http.MethodPut, "/api/settings", `{"maxVolume":10}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT maxVolume=10 = %d %s", rec.Code, rec.Body)
	}

	if !srv.checkAlarm(ctx, time.Date(2026, 10, 4, 7, 0, 0, 0, time.Local)) {
		t.Fatal("alarm did not fire")
	}

	if v, _ := spk.Volume(ctx); v != 10 {
		t.Fatalf("alarm rang at %d, want the maximum 10", v)
	}

	err = srv.enterStandby(ctx)
	if err != nil {
		t.Fatal(err)
	}

	eventually(t, "volume after standby", func() bool {
		v, _ := spk.Volume(ctx)

		return v == 3
	})
}
