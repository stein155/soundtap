// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stein155/soundtap/app/internal/snapcast"
)

// halfOf makes half the second speaker of a stereo pair whose leader answers at rawURL on
// loopback.
func halfOf(t *testing.T, half *Server, rawURL string) {
	t.Helper()

	half.peer.port = rawURL[strings.LastIndex(rawURL, ":")+1:]

	err := half.setFollow("127.0.0.1", "leader")
	if err == nil {
		err = half.settings.SetChannel(channelRight)
	}

	if err != nil {
		t.Fatal(err)
	}
}

// pairLeader is a speaker whose snapserver has the other half connected from loopback.
func pairLeader(t *testing.T) (*Server, *countingBackend, string) {
	t.Helper()

	leader, lspk := wakeServer(t)

	var half snapcast.ClientInfo

	half.ID, half.Connected, half.Host.IP = "soundtap-SN-HALF", true, "127.0.0.1"
	backend := new(fakeMultiroom)
	backend.statuses = []snapcast.Status{{Groups: []snapcast.Group{{ID: "g1", Clients: []snapcast.ClientInfo{half}}}}}

	leader.ReconfigureForTest(func(o *Options) {
		o.Multiroom.Backend, o.Multiroom.LocalID = backend, "soundtap-SELF"
	})

	ts := httptest.NewServer(leader.Handler())
	t.Cleanup(ts.Close)

	return leader, lspk, ts.URL
}

// ringing is the id of the alarm srv rings, "" for none.
func ringing(srv *Server) string {
	srv.alarmMu.Lock()
	defer srv.alarmMu.Unlock()

	return srv.alarmRinging
}

// An alarm set on the second half of a stereo pair rings on the leader, which the half then
// joins: the pair is one room. A leader that is no half of a pair refuses it, and the half
// rings alone, as before. Deleting the alarm on the half ends it on the leader.
func TestPairAlarmRingsThroughTheLeader(t *testing.T) {
	t.Parallel()

	leader, lspk, leaderURL := pairLeader(t)
	alarm := wake("half", 1)
	alarm.Volume = 12
	half, hspk := wakeServer(t, alarm)
	ctx := context.Background()

	halfOf(t, half, leaderURL)

	if !half.checkAlarm(ctx, december(21)) || len(hspk.plays()) != 1 || len(lspk.plays()) != 0 {
		t.Fatalf("leader outside a pair: half plays %v, leader %v", hspk.plays(), lspk.plays())
	}

	half.dismissAlarm(ctx)

	err := leader.settings.SetChannel(channelLeft)
	if err != nil {
		t.Fatal(err)
	}

	if !half.checkAlarm(ctx, december(28)) {
		t.Fatal("the pair's alarm did not go off")
	}

	if got := lspk.plays(); len(got) != 1 || got[0] != 2 || len(hspk.plays()) != 1 {
		t.Fatalf("leader plays %v, half %v: want the alarm's preset on the leader only", got, hspk.plays())
	}

	if v, _ := lspk.Volume(ctx); v != 12 || !leader.AlarmSounds(ctx) {
		t.Fatalf("leader at %d, ringing %v: want the alarm's 12, ringing", v, leader.AlarmSounds(ctx))
	}

	rec := radioDo(t, half.Handler(), http.MethodDelete, "/api/alarms/half", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE alarm = %d", rec.Code)
	}

	eventually(t, "the leader's alarm ended", func() bool { return ringing(leader) == "" })
}

// Only a follower of this speaker hands it an alarm, and only while this speaker is half of
// a pair that follows nobody.
func TestPairAlarmRefusedFromOtherThanAFollower(t *testing.T) {
	t.Parallel()

	leader, lspk, _ := pairLeader(t)

	err := leader.settings.SetChannel(channelLeft)
	if err != nil {
		t.Fatal(err)
	}

	body := `{"id":"x","enabled":true,"time":"07:00","slot":2}`

	rec := radioDo(t, leader.Handler(), http.MethodPost, "/api/alarms/ring", body)
	if rec.Code == http.StatusOK || len(lspk.plays()) != 0 {
		t.Fatalf("an alarm from a stranger: %d, plays %v", rec.Code, lspk.plays())
	}

	err = leader.setFollow("192.0.2.9", "other")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/alarms/ring", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:40000"
	out := httptest.NewRecorder()
	leader.Handler().ServeHTTP(out, req)

	if out.Code == http.StatusOK || len(lspk.plays()) != 0 {
		t.Fatalf("an alarm while following: %d, plays %v", out.Code, lspk.plays())
	}
}

// A leader that took the alarm but whose answer got lost rings it alone: the half asks what
// the leader plays before it rings too. A leader that does not ring it, or does not listen
// at all, leaves the alarm to the half.
func TestPairAlarmLostAnswer(t *testing.T) {
	t.Parallel()

	for _, tcase := range []struct {
		name     string
		rings    bool
		refused  bool
		halfPlay int
	}{
		{"leader rings", true, false, 0},
		{"leader silent", false, false, 1},
		{"connection refused", false, true, 1},
	} {
		t.Run(tcase.name, func(t *testing.T) {
			t.Parallel()

			leader := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/now" {
					writeJSON(w, http.StatusOK, map[string]any{"source": "TUNEIN", "alarm": tcase.rings})

					return
				}

				conn, _, err := http.NewResponseController(w).Hijack()
				if err == nil {
					_ = conn.Close() // the answer is lost
				}
			}))
			t.Cleanup(leader.Close)

			half, hspk := wakeServer(t, wake("half", 1))
			halfOf(t, half, leader.URL)

			if tcase.refused {
				leader.Close()
			}

			if !half.checkAlarm(context.Background(), december(21)) && tcase.halfPlay == 1 {
				t.Fatal("the alarm did not go off")
			}

			if got := hspk.plays(); len(got) != tcase.halfPlay {
				t.Fatalf("half plays %v, want %d", got, tcase.halfPlay)
			}
		})
	}
}
