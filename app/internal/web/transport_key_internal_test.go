// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
)

// A follower's transport key reaches the leader through POST /api/key; anything
// else is refused there, and with no leader ForwardKey fails so the key acts locally.
func TestFollowerForwardsTransportToLeader(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)

	ctx := context.Background()

	err := lsp.Select(ctx, "TUNEIN", "stationurl", "/station/s1", "Een", "", "")
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(leader.postKey))
	t.Cleanup(srv.Close)
	follower, _, _ := radioServer(t)

	follower.homeDir = t.TempDir()

	err = follower.ForwardKey(ctx, "PLAY_PAUSE", false)
	if err == nil {
		t.Fatal("forwarded with no leader")
	}

	u, _ := url.Parse(srv.URL)

	err = follower.setFollow(u.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	err = follower.ForwardKey(ctx, "PLAY_PAUSE", false)
	if err != nil {
		t.Fatal(err)
	}

	if st := lsp.StatusSnapshot(); st.PlayStatus != "PAUSE_STATE" {
		t.Fatalf("leader is %s, want PAUSE_STATE", st.PlayStatus)
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, strings.NewReader(`{"key":"POWER"}`))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || lsp.StatusSnapshot().Standby {
		t.Fatalf("POWER through /api/key: %s", resp.Status)
	}
}

// Stock's zone slave hands only the transport to its master; volume, mute, power,
// presets and the source keys act on the speaker that was pressed, leader or follower.
func TestVolumeKeysStayOnThePressedSpeaker(t *testing.T) {
	t.Parallel()

	srv, _, _ := radioServer(t)
	for _, k := range []string{"PLAY", "PAUSE", "PLAY_PAUSE", "STOP", "NEXT_TRACK", "PREV_TRACK"} {
		if !srv.ForwardsKey(k, false) {
			t.Errorf("%s not forwarded to the leader", k)
		}
	}

	for _, k := range []string{"VOLUME_UP", "VOLUME_DOWN", "MUTE", "POWER", "PRESET_1", "AUX_INPUT", "BLUETOOTH"} {
		if srv.ForwardsKey(k, false) {
			t.Errorf("%s forwarded to the leader, want local", k)
		}
	}
}

// Half of a stereo pair also hands power and presets to the leader, and the leader
// takes them; volume and mute stay local.
func TestPairForwardsPowerAndPresets(t *testing.T) {
	t.Parallel()

	srv, _, _ := radioServer(t)

	err := srv.settings.SetChannel("left")
	if err != nil {
		t.Fatal(err)
	}

	for _, k := range []string{"POWER", "PRESET_1", "PRESET_6", "PLAY_PAUSE"} {
		if !srv.ForwardsKey(k, false) {
			t.Errorf("%s not forwarded in a pair", k)
		}
	}

	for _, k := range []string{"VOLUME_UP", "MUTE", "PRESET_7"} {
		if srv.ForwardsKey(k, false) {
			t.Errorf("%s forwarded in a pair, want local", k)
		}
	}
}

// A pair stays together when its leader goes to standby and moves both halves with
// the group slider, whatever the owner's group preferences say.
func TestPairKeepsGroupAndSyncsVolume(t *testing.T) {
	t.Parallel()

	fixture := groupServer(t, settings.Multiroom{DissolveGroups: true, SyncVolume: false})
	srv, spk, followerA := fixture.srv, fixture.spk, fixture.followerA
	followerA.channel = channelRight

	err := srv.settings.SetChannel("left")
	if err != nil {
		t.Fatal(err)
	}

	playStation(t, spk)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/volume", `{"volume":40,"group":true}`)
	radioDo(t, srv.Handler(), http.MethodPost, "/api/stop", "")
	srv.group.WaitPeers()

	if v, posts, following := followerA.snapshot(); following != "leader" || v != 60 {
		t.Fatalf("follower: volume %d, following %q, posts %v", v, following, posts)
	}
}

// Half of a pair in standby hands power and presets to its leader, power as a wake: a
// leader in standby wakes, and one already playing, which this half has not joined yet,
// stays on. A leader that is no half of a pair refuses it, and a plain follower's keys act
// on itself in standby.
func TestPairWakesThroughItsLeaderFromStandby(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)
	srv := httptest.NewServer(leader.Handler())
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	follower, _, _ := radioServer(t)

	err := follower.setFollow(u.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	for _, k := range []string{"POWER", "PRESET_1", "PLAY_PAUSE"} {
		if follower.ForwardsKey(k, true) {
			t.Errorf("plain follower forwards %s from standby", k)
		}
	}

	err = follower.settings.SetChannel("right")
	if err != nil {
		t.Fatal(err)
	}

	if !follower.ForwardsKey("POWER", true) || !follower.ForwardsKey("PRESET_2", true) ||
		follower.ForwardsKey("PLAY_PAUSE", true) {
		t.Fatal("half of a pair in standby: want power and presets forwarded, the transport not")
	}

	ctx := t.Context()

	err = follower.ForwardKey(ctx, "POWER", true)
	if err == nil || !lsp.StatusSnapshot().Standby {
		t.Fatalf("a leader outside a pair took the power key: %v", err)
	}

	err = leader.settings.SetChannel("left")
	if err != nil {
		t.Fatal(err)
	}

	err = follower.ForwardKey(ctx, "POWER", true)
	if err != nil || lsp.StatusSnapshot().Standby {
		t.Fatalf("leader in standby not woken: %v", err)
	}

	err = follower.ForwardKey(ctx, "POWER", true)
	if err != nil || lsp.StatusSnapshot().Standby {
		t.Fatalf("playing leader switched off by a wake from standby: %v", err)
	}
}

// A leader from before the wake (0.1.0-alpha.52 and older) read only the key of POST
// /api/key and pressed it: power from the other half's standby switched a pair that
// already played off. The half does not send a wake to a leader that plays.
func TestPairWakeLeavesAnOlderPlayingLeaderOn(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)
	own := leader.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/key" {
			// What alpha.52's postKey did: the key, pressed, whatever else came along.
			var body struct {
				Key string `json:"key"`
			}

			err := json.NewDecoder(r.Body).Decode(&body)
			if err == nil {
				err = lsp.Key(r.Context(), body.Key)
			}

			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)

				return
			}

			writeJSON(w, http.StatusOK, map[string]string{"key": body.Key})

			return
		}

		own.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	leaderURL, _ := url.Parse(srv.URL)
	follower, _, _ := radioServer(t)

	// The test speakers listen on a port of their own, which the follow carries, and
	// askPeerNow adds the speakers' port 80 to it: the leader's /api/now is read here as
	// SyncLeaderPower reads it on a speaker.
	follower.peer.now = func(ctx context.Context, _ string) (speaker.NowPlaying, bool) {
		playing, nowErr := lsp.NowPlaying(ctx)
		if nowErr != nil || playing == nil {
			return speaker.NowPlaying{}, false
		}

		return *playing, true
	}

	err := follower.setFollow(leaderURL.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()

	for _, set := range []*Server{leader, follower} {
		err = set.settings.SetChannel(channelLeft)
		if err != nil {
			t.Fatal(err)
		}
	}

	err = follower.ForwardKey(ctx, "POWER", true)
	if err != nil || lsp.StatusSnapshot().Standby {
		t.Fatalf("leader in standby not woken: %v", err)
	}

	err = follower.ForwardKey(ctx, "POWER", true)
	if err != nil || lsp.StatusSnapshot().Standby {
		t.Fatalf("playing leader switched off by a wake from standby: %v", err)
	}
}

// Half of a pair that follows has its leader store what the pair plays on a held preset
// key, as the leader's own key does; nothing to store there says so, and a leader that is
// no half of a pair refuses.
func TestPairHalfStoresOnItsLeader(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)
	srv := httptest.NewServer(leader.Handler())
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	follower, _, _ := radioServer(t)

	err := follower.setFollow(u.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	if follower.StoresOnLeader() {
		t.Fatal("a plain follower stores on its leader")
	}

	err = follower.settings.SetChannel("right")
	if err != nil {
		t.Fatal(err)
	}

	if !follower.StoresOnLeader() {
		t.Fatal("half of a pair does not store on its leader")
	}

	ctx := t.Context()

	_, err = follower.StoreOnLeader(ctx, "PRESET_3")
	if err == nil {
		t.Fatal("a leader outside a pair stored the preset")
	}

	err = leader.settings.SetChannel("left")
	if err != nil {
		t.Fatal(err)
	}

	stored, err := follower.StoreOnLeader(ctx, "PRESET_3")
	if stored || err != nil {
		t.Fatalf("leader in standby: stored %v, err %v", stored, err)
	}

	err = lsp.StorePreset(ctx, 3, "TUNEIN", "stationurl", "/station/s2", "Twee", "")
	if err != nil {
		t.Fatal(err)
	}

	err = lsp.Select(ctx, "TUNEIN", "stationurl", "/station/s1", "Een", "", "")
	if err != nil {
		t.Fatal(err)
	}

	stored, err = follower.StoreOnLeader(ctx, "PRESET_3")
	if !stored || err != nil {
		t.Fatalf("playing leader: stored %v, err %v", stored, err)
	}

	presets, _ := lsp.Presets(ctx)
	if len(presets) != 1 || presets[0].Slot != 3 || presets[0].Location != "/station/s1" {
		t.Fatalf("leader's presets: %+v", presets)
	}

	if np, _ := lsp.NowPlaying(ctx); np == nil || np.Location != "/station/s1" {
		t.Fatalf("the store also pressed the key on the leader: %+v", np)
	}
}

// The leader of a pair stores what it plays on a preset its partner's key held asks for,
// and presses nothing: the pair goes on with what it played.
func TestLeaderStoresAPresetItsPartnerHeld(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)
	ctx := t.Context()

	err := leader.settings.SetChannel("left")
	if err != nil {
		t.Fatal(err)
	}

	err = lsp.StorePreset(ctx, 3, "TUNEIN", "stationurl", "/station/s2", "Twee", "")
	if err != nil {
		t.Fatal(err)
	}

	err = lsp.Select(ctx, "TUNEIN", "stationurl", "/station/s1", "Een", "", "")
	if err != nil {
		t.Fatal(err)
	}

	rec := radioDo(t, leader.Handler(), http.MethodPost, "/api/key/store", `{"key":"PRESET_3"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stored":true`) {
		t.Fatalf("store: %d %s", rec.Code, rec.Body)
	}

	if np, _ := lsp.NowPlaying(ctx); np == nil || np.Location != "/station/s1" {
		t.Fatalf("the leader switched to the preset: %+v", np)
	}

	presets, _ := lsp.Presets(ctx)
	if len(presets) != 1 || presets[0].Location != "/station/s1" {
		t.Fatalf("leader's presets: %+v", presets)
	}
}

// A leader from before stores went to it has no route for them: it presses nothing, and
// the partner hears it did not store.
func TestOldLeaderPressesNoStore(t *testing.T) {
	t.Parallel()

	var paths []string

	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		http.NotFound(w, r)
	}))
	t.Cleanup(old.Close)

	u, _ := url.Parse(old.URL)
	follower, _, _ := radioServer(t)

	err := follower.setFollow(u.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	stored, err := follower.StoreOnLeader(t.Context(), "PRESET_3")
	if stored || err == nil || len(paths) != 1 || paths[0] != "/api/key/store" {
		t.Fatalf("stored %v, err %v, asked %v", stored, err, paths)
	}
}

// Half of a stereo pair names its leader's presets, which its preset keys play; any other
// speaker has none to name. The read never waits on the leader.
func TestPairHalfReadsItsLeadersPresets(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)
	srv := httptest.NewServer(leader.Handler())
	t.Cleanup(srv.Close)

	leaderURL, _ := url.Parse(srv.URL)
	follower, _, _ := radioServer(t)
	ctx := t.Context()

	err := lsp.StorePreset(ctx, 3, "TUNEIN", "stationurl", "/station/s2", "Twee", "")
	if err != nil {
		t.Fatal(err)
	}

	err = follower.setFollow(leaderURL.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := follower.LeaderPresets(ctx); ok {
		t.Fatal("a plain follower names its leader's presets")
	}

	err = follower.settings.SetChannel("right")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		presets, ok := follower.LeaderPresets(ctx)
		if ok {
			if len(presets) != 1 || presets[0].Slot != 3 || presets[0].Name != "Twee" {
				t.Fatalf("leader's presets: %+v", presets)
			}

			break
		}

		if time.Now().After(deadline) {
			t.Fatal("the leader's presets never came")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// Half of a pair in standby hands a preset started through the API to its leader, as its
// preset key does: woken first, it played the preset alone on its one side. The phone's
// widget of that speaker starts its presets this way. The key plays the leader's preset, so
// the leader's list says which slots are empty.
func TestPairPresetFromTheAPIGoesToItsLeader(t *testing.T) {
	t.Parallel()

	leader, lsp, _ := radioServer(t)
	srv := httptest.NewServer(leader.Handler())
	t.Cleanup(srv.Close)

	leaderURL, _ := url.Parse(srv.URL)
	follower, spk, _ := radioServer(t)
	ctx := t.Context()

	err := lsp.StorePreset(ctx, 2, "TUNEIN", "stationurl", "/v1/playback/station/s2", "Two", "")
	if err != nil {
		t.Fatal(err)
	}

	err = spk.StorePreset(ctx, 5, "TUNEIN", "stationurl", "/v1/playback/station/s5", "Five", "")
	if err != nil {
		t.Fatal(err)
	}

	err = follower.setFollow(leaderURL.Host, "leader")
	if err != nil {
		t.Fatal(err)
	}

	err = follower.settings.SetChannel("right")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for _, ok := follower.LeaderPresets(ctx); !ok; _, ok = follower.LeaderPresets(ctx) {
		if time.Now().After(deadline) {
			t.Fatal("the leader's presets never came")
		}

		time.Sleep(10 * time.Millisecond)
	}

	forwarded := make(chan string, 1)

	spk.OnForwardKey(func(key string, standby bool) bool {
		if !follower.ForwardsKey(key, standby) {
			return false
		}

		forwarded <- key

		return true
	})

	if rec := radioDo(t, follower.Handler(), http.MethodPost, "/api/play/5", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("play of a slot empty on the leader = %d %s", rec.Code, rec.Body)
	}

	if rec := radioDo(t, follower.Handler(), http.MethodPost, "/api/play/2", ""); rec.Code != http.StatusOK {
		t.Fatalf("play of the leader's preset = %d %s", rec.Code, rec.Body)
	}

	select {
	case key := <-forwarded:
		if key != "PRESET_2" || !spk.StatusSnapshot().Standby {
			t.Fatalf("forwarded %s, standby %v; want PRESET_2 with this half still in standby",
				key, spk.StatusSnapshot().Standby)
		}
	default:
		t.Fatalf("not handed to the leader; this half plays %+v", spk.StatusSnapshot())
	}
}
