// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/nowplaying"
	"github.com/stein155/soundtap/app/internal/settings"
	"github.com/stein155/soundtap/app/internal/speaker"
	"github.com/stein155/soundtap/app/internal/speakerstate"
	"github.com/stein155/soundtap/app/internal/store"
	"github.com/stein155/soundtap/app/internal/tunein"
	"github.com/stein155/soundtap/app/internal/update"
	"github.com/stein155/soundtap/app/internal/web"
)

// newServer wires a web.Server to a fresh in-memory SoundTouch simulator and
// returns the server's HTTP handler plus the simulator (for assertions on its
// state). Everything (sim REST server) is torn down via t.Cleanup.
//
// Only handlers backed by the simulator / local state are exercised here; the
// TuneIn client is constructed but never driven (no /api/search etc.), so the
// tests make no outbound network calls.
func newServer(t *testing.T) (http.Handler, *speakerstate.Speaker) {
	t.Helper()
	srv, spk, _ := newServerSrv(t)

	return srv.Handler(), spk
}

// newServerSrv is newServer but hands back the *web.Server itself (for tests
// that need to drive its background loop, Run) plus its home/state dir.
func newServerSrv(t *testing.T) (*web.Server, *speakerstate.Speaker, string) {
	t.Helper()

	return newServerAt(t, t.TempDir())
}

// newServerAt is newServerSrv over a caller-owned state dir, so a test can
// build a second server over the same dir to simulate a restart.
func newServerAt(t *testing.T, dir string) (*web.Server, *speakerstate.Speaker, string) {
	t.Helper()

	return newServerWith(t, dir, func(*web.Options) {})
}

// newServerWith is newServerAt with the options changed by tweak before the server is made.
func newServerWith(t *testing.T, dir string, tweak func(*web.Options)) (*web.Server, *speakerstate.Speaker, string) {
	t.Helper()

	spk := speakerstate.New()
	spk.DeviceID, spk.IP = "000000000000", "192.168.1.42" // set by soundtapd before serving
	control := spk

	presets, err := store.Open(filepath.Join(dir, "presets.json"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}

	for _, preset := range presets.All() {
		source, itemType, location := "TUNEIN", "stationurl", "/v1/playback/station/"+preset.StationID
		if preset.Source == "UPNP" {
			source, itemType, location = preset.Source, preset.Type, preset.Location
		}

		err := spk.StorePreset(context.Background(), preset.Slot, source, itemType, location, preset.Name, preset.Logo)
		if err != nil {
			t.Fatalf("hydrate preset: %v", err)
		}
	}

	spk.OnPresetChange(func(slot int, changed *speaker.Preset) error {
		if changed == nil {
			return presets.Remove(slot)
		}

		return presets.Set(store.Preset{
			Slot: slot, StationID: changed.StationID, Source: changed.Source, Type: changed.Type,
			Location: changed.Location, Name: changed.Name, Logo: changed.Logo,
		})
	})
	spk.OnPresetSwap(presets.Swap)

	set := settings.Open(filepath.Join(dir, "settings.json"))
	log := slog.New(slog.DiscardHandler)

	// homeDir is a temp dir with no "soundtap" binary, so updatable() is false:
	// /api/version reports updatable:false and /api/core-update returns 409 without
	// ever reaching GitHub.
	var opts web.Options

	opts.TuneIn, opts.Backend, opts.Settings = tunein.New().WithTransport(noNetwork{}), control, set
	opts.Update, opts.NowPlaying = update.New("test", log), nowplaying.New(control, tunein.New())
	opts.Home, opts.Log = dir, log
	opts.Setup.SetupMode = func() error { return nil }
	tweak(&opts)
	srv := web.New(opts)
	srv.UseTestPeers()
	// tests never run iptables.
	return srv, spk, dir
}

// do runs a request against the handler and returns the recorder.
func do(t *testing.T, handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()

	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}

	req := httptest.NewRequestWithContext(t.Context(), method, target, r)
	// The API guard requires a Host that names the speaker (blocks DNS rebinding);
	// httptest defaults to "example.com", so present a loopback host here.
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

// decodeBody decodes the JSON response body into v.
func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()

	err := json.Unmarshal(rec.Body.Bytes(), v)
	if err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
}

func TestCaptivePortalRedirect(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	for _, path := range []string{
		"/hotspot-detect.html", "/generate_204", "/gen_204", "/connecttest.txt", "/ncsi.txt", "/canonical.html",
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
		req.Host = "connectivity-check.example"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "http://192.168.42.1/?setup=wifi" {
			t.Errorf("GET %s = %d Location %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestSetupMarkerRedirectsBareRoot(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "setup-ap")

	err := os.WriteFile(marker, nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("SOUNDTAP_SETUP_AP_MARKER", marker)

	handler, _ := newServer(t)

	rec := do(t, handler, http.MethodGet, "/", "")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?setup=wifi" {
		t.Fatalf("bare setup root = %d Location %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = do(t, handler, http.MethodGet, "/?lang=nl", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("root with query = %d, want 200", rec.Code)
	}
	// Reached over Ethernet or another LAN address: the normal UI, not the setup page.
	for _, local := range []string{"192.0.2.20:80", "[fd00::20]:80"} {
		addr, err := net.ResolveTCPAddr("tcp", local)
		if err != nil {
			t.Fatal(err)
		}

		ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, net.Addr(addr))
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)
		lan := httptest.NewRecorder()
		handler.ServeHTTP(lan, req)

		if lan.Code == http.StatusFound {
			t.Errorf("root reached on %s redirected to %q, want the UI", local, lan.Header().Get("Location"))
		}
	}
	// On the access point's own address, or an IPv6 link-local one that may be the access
	// point's, the setup page still comes first.
	for _, local := range []string{speakerstate.SetupAPAddress + ":80", "[fe80::1]:80"} {
		addr, _ := net.ResolveTCPAddr("tcp", local)
		ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, net.Addr(addr))
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)
		req.Host = speakerstate.SetupAPAddress
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusFound {
			t.Errorf("root on %s = %d, want the setup redirect", local, rec.Code)
		}
	}
}

func TestVolume(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	// Fresh sim seeds the spotty default volume 30.
	rec := do(t, handler, "GET", "/api/volume", "")
	if rec.Code != 200 {
		t.Fatalf("GET volume: %d", rec.Code)
	}

	var got struct {
		Volume int `json:"volume"`
	}
	decodeBody(t, rec, &got)

	if got.Volume != 30 {
		t.Errorf("initial volume = %d, want 30", got.Volume)
	}

	rec = do(t, handler, "POST", "/api/volume", `{"volume":42}`)
	if rec.Code != 200 {
		t.Fatalf("POST volume: %d (%s)", rec.Code, rec.Body)
	}

	decodeBody(t, rec, &got)

	if got.Volume != 42 {
		t.Errorf("POST volume echoed %d, want 42", got.Volume)
	}

	rec = do(t, handler, "GET", "/api/volume", "")
	decodeBody(t, rec, &got)

	if got.Volume != 42 {
		t.Errorf("readback volume = %d, want 42", got.Volume)
	}

	// The ends of the scale are taken as they are.
	for _, level := range []int{100, 0, 42} {
		rec = do(t, handler, "POST", "/api/volume", fmt.Sprintf(`{"volume":%d}`, level))
		decodeBody(t, rec, &got)

		if rec.Code != 200 || got.Volume != level {
			t.Errorf("POST volume %d: %d, echoed %d", level, rec.Code, got.Volume)
		}
	}

	// A body without "volume" must not mute the speaker, and a level off the 0..100 scale
	// is refused, not clamped: only a group's level may lie past it (openapi.json).
	refused := []string{
		`{}`, `{"volume":101}`, `{"volume":-1}`, `{"volume":250}`,
		`{"volume":201,"group":true}`, `{"volume":-101,"group":true}`,
	}
	for _, body := range refused {
		rec = do(t, handler, "POST", "/api/volume", body)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"invalid_request"`) {
			t.Errorf("POST %s: %d %s, want 400 invalid_request", body, rec.Code, rec.Body)
		}
	}

	rec = do(t, handler, "GET", "/api/volume", "")
	decodeBody(t, rec, &got)

	if got.Volume != 42 {
		t.Errorf("volume after refused requests = %d, want 42", got.Volume)
	}

	// A group level past the scale is taken; this speaker stops at the bound.
	for body, want := range map[string]int{`{"volume":150,"group":true}`: 100, `{"volume":-50,"group":true}`: 0} {
		rec = do(t, handler, "POST", "/api/volume", body)
		decodeBody(t, rec, &got)

		if rec.Code != 200 || got.Volume != want {
			t.Errorf("POST %s: %d, echoed %d, want %d", body, rec.Code, got.Volume, want)
		}
	}
}

// A speaker without Bluetooth lists its paired devices as [], not null: the settings
// page reads the list's length.
func TestBluetoothWithoutARadioListsNoDevices(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "GET", "/api/bluetooth", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"devices":[]`) {
		t.Fatalf("GET bluetooth: %d %s, want \"devices\":[]", rec.Code, rec.Body)
	}
}

// POST /api/mute is the remote's mute: the level stays, GET /api/volume reports it with
// "muted": true, and an unmute comes back to it, also after the page was reloaded.
func TestMuteKeepsTheLevel(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	do(t, handler, "POST", "/api/volume", `{"volume":42}`)

	type volumeState struct {
		Volume int  `json:"volume"`
		Muted  bool `json:"muted"`
	}

	for _, step := range []struct {
		body string
		want volumeState
	}{
		{`{"muted":true}`, volumeState{Volume: 42, Muted: true}},
		{`{"muted":true}`, volumeState{Volume: 42, Muted: true}}, // a second mute is no toggle
		{`{"muted":false}`, volumeState{Volume: 42, Muted: false}},
		{`{"muted":false}`, volumeState{Volume: 42, Muted: false}},
	} {
		rec := do(t, handler, "POST", "/api/mute", step.body)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST mute %s: %d (%s)", step.body, rec.Code, rec.Body)
		}

		var echoed, read volumeState
		decodeBody(t, rec, &echoed)
		decodeBody(t, do(t, handler, "GET", "/api/volume", ""), &read)

		if echoed != step.want || read != step.want {
			t.Errorf("after %s: echoed %+v, read %+v, want %+v", step.body, echoed, read, step.want)
		}
	}

	if rec := do(t, handler, "POST", "/api/mute", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST {} mute: %d, want 400", rec.Code)
	}
}

func TestPresetsLifecycle(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	srv, _, _ := newServerAt(t, dir)
	handler := srv.Handler()

	// Fresh speaker: no presets.
	rec := do(t, handler, "GET", "/api/presets", "")
	if rec.Code != 200 {
		t.Fatalf("GET presets: %d", rec.Code)
	}

	var list []store.Preset
	decodeBody(t, rec, &list)

	if len(list) != 0 {
		t.Fatalf("fresh presets = %+v, want none", list)
	}

	// Store a native preset in slot 3.
	rec = do(t, handler, "PUT", "/api/presets/3", `{"stationId":"s99","name":"Radio 538","logo":"http://logo"}`)
	if rec.Code != 200 {
		t.Fatalf("PUT preset: %d (%s)", rec.Code, rec.Body)
	}

	rec = do(t, handler, "GET", "/api/presets", "")

	var sps []speaker.Preset
	decodeBody(t, rec, &sps)

	if len(sps) != 1 || sps[0].Slot != 3 || sps[0].Name != "Radio 538" || sps[0].StationID != "s99" ||
		sps[0].Logo != "http://logo" {
		t.Fatalf("stored preset = %+v", sps)
	}

	// A fresh speaker process hydrates the preset from disk.
	reopened, _, _ := newServerAt(t, dir)
	rec = do(t, reopened.Handler(), "GET", "/api/presets", "")
	decodeBody(t, rec, &sps)

	if len(sps) != 1 || sps[0].Slot != 3 || sps[0].StationID != "s99" || sps[0].Logo != "http://logo" {
		t.Fatalf("reopened preset = %+v", sps)
	}

	// Delete it.
	rec = do(t, handler, "DELETE", "/api/presets/3", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE preset: %d", rec.Code)
	}

	rec = do(t, handler, "GET", "/api/presets", "")
	decodeBody(t, rec, &sps)

	if len(sps) != 0 {
		t.Errorf("after delete presets = %+v, want none", sps)
	}

	afterDelete, _, _ := newServerAt(t, dir)
	rec = do(t, afterDelete.Handler(), "GET", "/api/presets", "")
	decodeBody(t, rec, &sps)

	if len(sps) != 0 {
		t.Errorf("reopened after delete = %+v, want none", sps)
	}
}

func TestPresetBadSlot(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	for _, slot := range []string{"0", "7", "x"} {
		rec := do(t, handler, "PUT", "/api/presets/"+slot, `{"stationId":"s1"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PUT slot %q: code %d, want 400", slot, rec.Code)
		}
	}
}

func TestPresetMissingStationID(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "PUT", "/api/presets/1", `{"name":"no id"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("PUT without stationId: code %d, want 400", rec.Code)
	}
}

func TestPlayAndNow(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)

	// playStation selects a native TUNEIN ContentItem on the speakerstate. Use a station
	// id that does NOT start with "s" so the now handler skips TuneIn enrichment
	// (no outbound network).
	rec := do(t, handler, "POST", "/api/play", `{"stationId":"p100","name":"Local FM"}`)
	if rec.Code != 200 {
		t.Fatalf("POST play: %d (%s)", rec.Code, rec.Body)
	}

	var played struct {
		Status  string `json:"status"`
		Station string `json:"station"`
	}
	decodeBody(t, rec, &played)

	if played.Status != "playing" || played.Station != "p100" {
		t.Errorf("play response = %+v", played)
	}

	rec = do(t, handler, "GET", "/api/now", "")
	if rec.Code != 200 {
		t.Fatalf("GET now: %d (%s)", rec.Code, rec.Body)
	}

	var now speaker.NowPlaying
	decodeBody(t, rec, &now)

	if now.Source != "TUNEIN" || now.Station != "Local FM" || now.PlayStatus != "BUFFERING_STATE" {
		t.Errorf("now playing = %+v", now)
	}

	if now.StationID != "p100" {
		t.Errorf("stationId = %q, want p100", now.StationID)
	}

	// Stop pauses playback on the speakerstate.
	rec = do(t, handler, "POST", "/api/stop", "")
	if rec.Code != 200 {
		t.Fatalf("POST stop: %d", rec.Code)
	}

	rec = do(t, handler, "GET", "/api/now", "")
	decodeBody(t, rec, &now)

	if now.Source != "STANDBY" {
		t.Errorf("after stop = source %q status %q, want standby", now.Source, now.PlayStatus)
	}

	_ = spk
}

func TestPlayPreset(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	// playPreset presses PRESET_n; it calls Wake (CLI port, not served here) which
	// is best-effort, then Key over the REST API which the sim accepts.
	if rec := do(t, handler, "PUT", "/api/presets/2", `{"stationId":"s99","name":"Radio 538"}`); rec.Code != 200 {
		t.Fatalf("seed preset 2: %d (%s)", rec.Code, rec.Body)
	}

	rec := do(t, handler, "POST", "/api/play/2", "")
	if rec.Code != 200 {
		t.Fatalf("POST play/2: %d (%s)", rec.Code, rec.Body)
	}

	var got struct {
		Playing int `json:"playing"`
	}
	decodeBody(t, rec, &got)

	if got.Playing != 2 {
		t.Errorf("playing = %d, want 2", got.Playing)
	}

	do(t, handler, "DELETE", "/api/presets/5", "")

	if rec = do(t, handler, "POST", "/api/play/5", ""); rec.Code != 404 {
		t.Errorf("POST play/5 on an empty slot: %d (%s), want 404", rec.Code, rec.Body)
	}
}

func TestSetSource(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)

	var (
		changing string
		flushes  int
	)

	srv.AttachForTest(func(h *web.Attached) { h.Audio.SourceChanging = func(source string) { changing = source } })
	srv.AttachForTest(func(h *web.Attached) { h.Audio.Flush = func() { flushes++ } })
	handler := srv.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		return doLoopbackCT(t, handler, "POST", "/api/source", "application/json", body)
	}

	rec := post(`{"source":"AIRPLAY"}`)
	if rec.Code != 200 {
		t.Fatalf("POST source AIRPLAY: %d (%s)", rec.Code, rec.Body)
	}

	var now speaker.NowPlaying
	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.Source != "AIRPLAY" || now.PlayStatus != "PLAY_STATE" {
		t.Fatalf("after AIRPLAY source = %+v", now)
	}

	if changing != "AIRPLAY" {
		t.Fatalf("source-changing callback = %q", changing)
	}

	// A flush drops queued audio only. It must not run the source-change handoff,
	// which stops the daemons owning the other sources.
	rec = post(`{"source":"AIRPLAY","event":"flush"}`)
	if rec.Code != 200 || flushes != 1 {
		t.Fatalf("source flush = %d, flushes %d", rec.Code, flushes)
	}
	// A source that does not own the amp (librespot pausing in the background) must not
	// drop the owner's audio.
	rec = post(`{"source":"SPOTIFY","event":"flush"}`)
	if rec.Code != 200 || flushes != 1 {
		t.Fatalf("background flush = %d, flushes %d", rec.Code, flushes)
	}

	if changing != "AIRPLAY" {
		t.Fatalf("flush ran the source-change handoff for %q", changing)
	}

	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.Source != "AIRPLAY" {
		t.Fatalf("flush changed source to %q", now.Source)
	}

	// An unknown source must not be stored: it would take the amp with no daemon
	// behind it and nothing to release it.
	if rec = post(`{"source":"NOT_A_SOURCE"}`); rec.Code != 400 {
		t.Fatalf("unknown source = %d, want 400", rec.Code)
	}

	// A refused claim (a Spotify preset that starts after the user left it) keeps the
	// owner and runs no handoff.
	srv.AttachForTest(func(h *web.Attached) {
		h.Spotify.Claim = func(source, _ string) bool { return source != "SPOTIFY" }
	})

	rec = post(`{"source":"SPOTIFY"}`)

	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if rec.Code != 200 || now.Source != "AIRPLAY" || changing != "AIRPLAY" {
		t.Fatalf("refused claim: code %d, source %q, handoff %q", rec.Code, now.Source, changing)
	}

	// The filter hears whether a claim is a pairing or a plain start.
	var events []string

	srv.AttachForTest(func(h *web.Attached) {
		h.Spotify.Claim = func(_, event string) bool {
			events = append(events, event)

			return false
		}
	})

	post(`{"source":"BLUETOOTH"}`)
	post(`{"source":"BLUETOOTH","event":"paired"}`)

	if strings.Join(events, ",") != ",paired" {
		t.Fatalf("claim events %q, want a plain start and a pairing", events)
	}

	srv.AttachForTest(func(h *web.Attached) { h.Spotify.Claim = nil })

	// A stop the filter keeps (librespot stopping a preset it is asked to load again)
	// leaves the owner in place.
	srv.AttachForTest(func(h *web.Attached) { h.Spotify.Stop = func(string) bool { return false } })

	rec = post(`{"source":"AIRPLAY","event":"stop"}`)

	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if rec.Code != 200 || now.Source != "AIRPLAY" {
		t.Fatalf("kept stop: code %d, source %q", rec.Code, now.Source)
	}

	srv.AttachForTest(func(h *web.Attached) { h.Spotify.Stop = nil })

	rec = post(`{"source":"STANDBY"}`)
	if rec.Code != 200 {
		t.Fatalf("POST source STANDBY: %d (%s)", rec.Code, rec.Body)
	}

	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.Source != "STANDBY" {
		t.Fatalf("after STANDBY source = %+v", now)
	}
}

// An AirPlay 2 sender tears its stream down on pause, and the stop that follows must keep
// the session: releasing stops shairport-sync and drops the sender's connection. A stop
// while playing still releases after its short hold, and a pause nobody resumes releases
// after the pause hold.
func TestAirPlayStopWhilePausedKeepsSession(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	srv.SetAirPlayPauseHoldForTest(50 * time.Millisecond)
	srv.SetAirPlayStopHoldForTest(50 * time.Millisecond)
	handler := srv.Handler()
	post := func(body string) {
		t.Helper()

		if rec := doLoopbackCT(t, handler, "POST", "/api/source", "application/json", body); rec.Code != 200 {
			t.Fatalf("POST source %s: %d (%s)", body, rec.Code, rec.Body)
		}
	}
	now := func() speaker.NowPlaying {
		var np speaker.NowPlaying
		decodeBody(t, do(t, handler, "GET", "/api/now", ""), &np)

		return np
	}

	post(`{"source":"AIRPLAY"}`)
	post(`{"source":"AIRPLAY","event":"pause"}`)
	post(`{"source":"AIRPLAY","event":"stop"}`)

	if np := now(); np.Source != "AIRPLAY" || np.PlayStatus != "PAUSE_STATE" {
		t.Fatalf("stop while paused: source %q, status %q, want AIRPLAY paused", np.Source, np.PlayStatus)
	}

	// The sender resumed: its stream setup claims the source again and plays.
	post(`{"source":"AIRPLAY"}`)
	post(`{"source":"AIRPLAY","event":"play"}`)
	time.Sleep(150 * time.Millisecond)

	if np := now(); np.Source != "AIRPLAY" || np.PlayStatus == "PAUSE_STATE" {
		t.Fatalf("after resume: source %q, status %q, want AIRPLAY playing", np.Source, np.PlayStatus)
	}

	post(`{"source":"AIRPLAY","event":"stop"}`)
	eventually(t, "stop while playing released", func() bool { return now().Source == "STANDBY" })

	// Paused and never resumed: the hold ends and the amp is released.
	post(`{"source":"AIRPLAY"}`)
	post(`{"source":"AIRPLAY","event":"pause"}`)
	post(`{"source":"AIRPLAY","event":"stop"}`)

	deadline := time.Now().Add(3 * time.Second)
	for now().Source != "STANDBY" {
		if time.Now().After(deadline) {
			t.Fatal("paused AirPlay was never released")
		}

		time.Sleep(20 * time.Millisecond)
	}
}

// A pause that follows a resume gets its own full hold: the first pause's timer must not
// release it early.
func TestAirPlaySecondPauseGetsItsOwnHold(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	srv.SetAirPlayPauseHoldForTest(time.Second)
	handler := srv.Handler()
	post := func(body string) {
		t.Helper()

		if rec := doLoopbackCT(t, handler, "POST", "/api/source", "application/json", body); rec.Code != 200 {
			t.Fatalf("POST source %s: %d (%s)", body, rec.Code, rec.Body)
		}
	}

	post(`{"source":"AIRPLAY"}`)
	post(`{"source":"AIRPLAY","event":"pause"}`)
	post(`{"source":"AIRPLAY","event":"stop"}`) // first hold, due at 1 s
	time.Sleep(500 * time.Millisecond)
	post(`{"source":"AIRPLAY"}`) // resumed
	post(`{"source":"AIRPLAY","event":"play"}`)
	post(`{"source":"AIRPLAY","event":"pause"}`)
	post(`{"source":"AIRPLAY","event":"stop"}`) // second hold, due at about 1.5 s
	// About 1.2 s: past the first timer, and wide of both under a loaded parallel run.
	time.Sleep(700 * time.Millisecond)

	var np speaker.NowPlaying
	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &np)

	if np.Source != "AIRPLAY" || np.PlayStatus != "PAUSE_STATE" {
		t.Fatalf("second pause released by the first timer: source %q, status %q", np.Source, np.PlayStatus)
	}
}

// An ST20 without a Bluetooth adapter must not offer Bluetooth, though its model lists it.
func TestUserSourcesHideMissingBluetooth(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	srv.SetBluetoothPresentForTest(false)
	srv.ReconfigureForTest(func(o *web.Options) { o.Speaker.UserSources = []string{"AUX", "BLUETOOTH"} })
	handler := srv.Handler()

	var sources []string
	decodeBody(t, do(t, handler, "GET", "/api/user-sources", ""), &sources)

	if len(sources) != 1 || sources[0] != "AUX" {
		t.Fatalf("sources = %v", sources)
	}

	if rec := do(t, handler, "POST", "/api/user-source", `{"source":"BLUETOOTH"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("Bluetooth without adapter: %d", rec.Code)
	}
}

func TestUserSourcePicker(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	srv.ReconfigureForTest(func(o *web.Options) { o.Speaker.UserSources = []string{"AUX", "BLUETOOTH"} })
	handler := srv.Handler()

	rec := do(t, handler, "GET", "/api/user-sources", "")

	var sources []string
	decodeBody(t, rec, &sources)

	if len(sources) != 2 || sources[0] != "AUX" || sources[1] != "BLUETOOTH" {
		t.Fatalf("sources = %v", sources)
	}

	rec = do(t, handler, "POST", "/api/user-source", `{"source":"BLUETOOTH"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Bluetooth: %d %s", rec.Code, rec.Body)
	}

	rec = do(t, handler, "GET", "/api/now", "")

	var np speaker.NowPlaying
	decodeBody(t, rec, &np)

	if np.Source != "BLUETOOTH" {
		t.Fatalf("source = %q", np.Source)
	}

	for _, source := range []string{"SPOTIFY", "AIRPLAY", "NOPE"} {
		rec = do(t, handler, "POST", "/api/user-source", `{"source":"`+source+`"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code %d", source, rec.Code)
		}
	}
}

// Two quick picks must not interleave their key sequences: the second waits for the
// first, so the speaker ends on the source picked last.
func TestUserSourcePicksDoNotOverlap(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	srv.ReconfigureForTest(func(o *web.Options) { o.Speaker.UserSources = []string{"AUX", "BLUETOOTH"} })

	var busy, overlapped atomic.Bool

	srv.AttachForTest(func(h *web.Attached) {
		h.Soundbar.PickInput = func(string) error {
			if busy.Swap(true) {
				overlapped.Store(true)
			}

			time.Sleep(20 * time.Millisecond)
			busy.Store(false)

			return nil
		}
	})
	h := srv.Handler()

	var wg sync.WaitGroup
	for _, source := range []string{"AUX", "BLUETOOTH", "AUX"} {
		wg.Go(func() {
			do(t, h, "POST", "/api/user-source", `{"source":"`+source+`"}`)
		})
	}

	wg.Wait()

	if overlapped.Load() {
		t.Fatal("two source picks ran at once")
	}
}

// The source hook is a local-daemon API. Off-box callers could otherwise claim the
// amp, force standby by spoofing a stop, or kill the receivers through flush.
func TestSetSourceRejectsRemoteCallers(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)

	h := srv.Handler()
	if rec := do(t, h, "POST", "/api/source", `{"source":"AIRPLAY"}`); rec.Code != 403 {
		t.Fatalf("remote POST /api/source = %d, want 403", rec.Code)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	t.Parallel()

	srv, spk, dir := newServerSrv(t)
	handler := srv.Handler()

	rec := do(t, handler, "GET", "/api/settings", "")
	if rec.Code != 200 {
		t.Fatalf("GET settings: %d", rec.Code)
	}

	var got map[string]any
	decodeBody(t, rec, &got)

	if got["name"] != "SoundTouch" {
		t.Errorf("name = %v, want SoundTouch", got["name"])
	}

	if got["model"] != "SoundTouch 10" {
		t.Errorf("model = %v, want SoundTouch 10", got["model"])
	}

	if got["language"] != "en" {
		t.Errorf("language = %v, want en", got["language"])
	}
	// bass comes back as an object (target/actual/min/max).
	if _, ok := got["bass"]; !ok {
		t.Errorf("settings missing bass: %+v", got)
	}

	// Update name, bass and language in one call.
	rec = do(t, handler, "PUT", "/api/settings", `{"name":"Kantoor","bass":-4,"language":"nl"}`)
	if rec.Code != 200 {
		t.Fatalf("PUT settings: %d (%s)", rec.Code, rec.Body)
	}

	if spk.Name != "Kantoor" {
		t.Errorf("sim name = %q, want Kantoor", spk.Name)
	}

	if got := settings.Open(filepath.Join(dir, "settings.json")).Get().Name; got != "Kantoor" {
		t.Errorf("persisted name = %q, want Kantoor", got)
	}

	rec = do(t, handler, "GET", "/api/settings", "")
	decodeBody(t, rec, &got)

	if got["name"] != "Kantoor" {
		t.Errorf("readback name = %v, want Kantoor", got["name"])
	}

	if got["language"] != "nl" {
		t.Errorf("readback language = %v, want nl", got["language"])
	}

	bass, ok := got["bass"].(map[string]any)
	if !ok {
		t.Fatalf("bass not an object: %v", got["bass"])
	}

	if bass["target"].(float64) != -4 || bass["actual"].(float64) != -4 {
		t.Errorf("bass after set = %+v, want target/actual -4", bass)
	}
}

func TestSettingsRejectsUnsafeName(t *testing.T) {
	t.Parallel()

	handler, spk := newServer(t)

	rec := do(t, handler, "PUT", "/api/settings", `{"name":"bad\nname"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT unsafe name: %d (%s)", rec.Code, rec.Body)
	}

	if spk.Name != "SoundTouch" {
		t.Fatalf("name mutated to %q", spk.Name)
	}
}

// A refused name or zone says what was wrong in reason, a code the page translates (ADR
// 0091 keeps the English message off the page); a refusal with no reason of its own has none.
func TestSettingsRefusalCarriesAReason(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	seen := map[string]bool{}

	for body, want := range map[string]string{
		`{"name":"   "}`: "name_empty",
		`{"name":"` + strings.Repeat("Ж", 32) + `"}`:           "name_too_long",
		`{"name":"bad\nname"}`:                                 "name_invalid",
		`{"display":{"timezone":"Mars/Olympus"}}`:              "timezone_unknown",
		`{"alarm":{"time":"07:00","timezone":"Mars/Olympus"}}`: "timezone_unknown",
		`{"maxVolume":101}`:                                    "",
	} {
		rec := do(t, handler, "PUT", "/api/settings", body)

		var got struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		}

		err := json.Unmarshal(rec.Body.Bytes(), &got)
		if err != nil || rec.Code != http.StatusBadRequest || got.Code != "invalid_request" || got.Reason != want {
			t.Errorf("PUT %s = %d %s, want 400 invalid_request with reason %q", body, rec.Code, rec.Body, want)
		}

		seen[got.Reason] = true
	}

	for _, reason := range settingsRefusalReasons() {
		if !seen[reason] {
			t.Errorf("no refusal carried reason %q, which openapi.json lists", reason)
		}
	}
}

func TestSetupMode(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	called := false

	srv.ReconfigureForTest(func(o *web.Options) {
		o.Setup.SetupMode = func() error {
			called = true

			return nil
		}
	})
	h := srv.Handler()

	rec := do(t, h, "POST", "/api/setup", `{"confirm":true}`)
	if rec.Code != 200 {
		t.Fatalf("POST setup: %d (%s)", rec.Code, rec.Body)
	}

	if !called {
		t.Fatal("setup callback not called")
	}
}

func TestSetupModeNeedsConfirmation(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	called := false

	srv.ReconfigureForTest(func(o *web.Options) {
		o.Setup.SetupMode = func() error {
			called = true

			return nil
		}
	})

	for _, body := range []string{"{}", `{"confirm":false}`, "not json"} {
		if rec := do(t, srv.Handler(), "POST", "/api/setup", body); rec.Code != http.StatusBadRequest {
			t.Errorf("POST setup body %q = %d, want 400", body, rec.Code)
		}
	}

	if called {
		t.Fatal("unconfirmed setup request called hook")
	}
}

// A preview model says so on /api/info and /api/settings; a tested model sends no such key.
func TestPreviewModelSaysSo(t *testing.T) {
	t.Parallel()

	preview, _, _ := newServerWith(t, t.TempDir(), func(opts *web.Options) { opts.Speaker.Preview = true })
	tested, _ := newServer(t)

	for _, path := range []string{"/api/info", "/api/settings"} {
		for handler, want := range map[http.Handler]bool{preview.Handler(): true, tested: false} {
			rec := do(t, handler, "GET", path, "")

			var got map[string]any

			decodeBody(t, rec, &got)

			value, sent := got["preview"]
			if on, _ := value.(bool); sent != want || on != want {
				t.Errorf("GET %s: preview = %v (sent %v), want sent %v", path, value, sent, want)
			}
		}
	}
}

func TestDeviceSettingsRoundTrip(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "GET", "/api/settings", "")
	if rec.Code != 200 {
		t.Fatalf("GET settings: %d", rec.Code)
	}

	var got map[string]any
	decodeBody(t, rec, &got)

	if _, ok := got["treble"]; ok {
		t.Fatalf("settings exposes unsupported treble control: %+v", got)
	}

	network, ok := got["network"].(map[string]any)
	if !ok {
		t.Fatalf("settings missing network: %+v", got)
	}

	if network["ssid"] != "HomeWiFi" || network["type"] != "wifi" {
		t.Errorf("network = %+v", network)
	}
}

func TestSettingsBadBody(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "PUT", "/api/settings", `not json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT bad body: %d, want 400", rec.Code)
	}

	var got struct {
		Error string `json:"error"`
	}
	decodeBody(t, rec, &got)

	if got.Error == "" {
		t.Errorf("expected error message, got %q", rec.Body.String())
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	osFile := filepath.Join(t.TempDir(), "os-version")

	err := os.WriteFile(osFile, []byte("0.1.0\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(filepath.Dir(osFile), "os-commit"), []byte("8f980c2b\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	srv.SetOSVersionFileForTest(osFile)

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://192.168.1.42/api/version", nil)
	r.Header.Set("Origin", "https://external.example")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, r)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("GET version Allow-Origin for a foreign origin = %q, want it unset", got)
	}

	if rec.Code != 200 {
		t.Fatalf("GET version: %d", rec.Code)
	}

	var got struct {
		Version   string `json:"version"`
		OS        string `json:"os"`
		App       string `json:"app"`
		Commit    string `json:"commit"`
		Updatable bool   `json:"updatable"`
		Progress  *int   `json:"updateProgress"`
	}
	decodeBody(t, rec, &got)

	if got.Progress != nil {
		t.Errorf("updateProgress = %d with no update running, want it absent", *got.Progress)
	}

	if got.Version != "test" || got.App != "test" || got.OS != "0.1.0" || got.Commit != "8f980c2b" {
		t.Errorf("version = %q app %q os %q commit %q, want test, test, 0.1.0, 8f980c2b",
			got.Version, got.App, got.OS, got.Commit)
	}
	// homeDir (a t.TempDir) has no "soundtap" binary, so updates are unavailable.
	if got.Updatable {
		t.Error("updatable = true, want false (no installed binary)")
	}
}

// The bench scripts read the boot from /api/health on a production image, which has no
// shell (tools/hil/, ADR 0119): which boot, which slot, confirmed or not, how the last ended.
func TestHealthReportsTheBoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	for path, body := range map[string]string{
		"proc/sys/kernel/random/boot_id": "6f1c2a4e-1b7d-4a55-9a0e-3c2d1e0f9b8a\n",
		"proc/cmdline": "console=ttyS3,115200 root=ubi0:rootfs ubi.mtd=9,2048 " +
			"ubi.mtd=NAND.Persistent-Storage,2048\n",
	} {
		err := os.MkdirAll(filepath.Join(root, filepath.Dir(path)), 0o755)
		if err != nil {
			t.Fatal(err)
		}

		err = os.WriteFile(filepath.Join(root, path), []byte(body), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}

	srv, _, home := newServerSrv(t)
	srv.SetSystemRootForTest(root)
	srv.UncachedHealthForTest()

	err := os.MkdirAll(filepath.Join(home, web.LastBootDir), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(home, web.LastBootDir, "how"), []byte("power loss\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	type boot struct {
		ID        string `json:"id"`
		Slot      string `json:"slot"`
		Confirmed bool   `json:"confirmed"`
		Previous  string `json:"previous"`
	}

	var got struct {
		Boot boot `json:"boot"`
	}

	rec := do(t, srv.Handler(), "GET", "/api/health", "")
	if rec.Code != 200 {
		t.Fatalf("GET health: %d", rec.Code)
	}

	decodeBody(t, rec, &got)

	want := boot{ID: "6f1c2a4e-1b7d-4a55-9a0e-3c2d1e0f9b8a", Slot: "PONG", Confirmed: false, Previous: "power loss"}
	if got.Boot != want {
		t.Errorf("boot = %+v, want %+v", got.Boot, want)
	}
	// A confirm that fails (no NAND here) leaves the boot unconfirmed.
	err = srv.ConfirmBoot()
	if err == nil {
		t.Fatal("ConfirmBoot succeeded without NAND")
	}

	decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &got)

	if got.Boot.Confirmed {
		t.Error("a failed boot confirm reports the boot confirmed")
	}

	// Off NAND (a dev box, a RAM recovery boot) there is no slot to name.
	err = os.WriteFile(filepath.Join(root, "proc", "cmdline"), []byte("root=/dev/ram0 soundtap.ram=1\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	decodeBody(t, do(t, srv.Handler(), "GET", "/api/health", ""), &got)

	if got.Boot.Slot != "" {
		t.Errorf("slot = %q off NAND, want empty", got.Boot.Slot)
	}
}

func TestInfo(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "GET", "/api/info", "")
	if rec.Code != 200 {
		t.Fatalf("GET info: %d (%s)", rec.Code, rec.Body)
	}

	var got struct {
		DeviceID string `json:"deviceId"`
		Name     string `json:"name"`
		Model    string `json:"model"`
		IP       string `json:"ip"`
		Preview  *bool  `json:"preview"`
	}
	decodeBody(t, rec, &got)

	if got.Preview != nil {
		t.Errorf("preview = %v, want the key absent on a tested model", *got.Preview)
	}

	if got.DeviceID != "000000000000" || got.Name != "SoundTouch" || got.Model != "SoundTouch 10" ||
		got.IP != "192.168.1.42" {
		t.Errorf("info = %+v", got)
	}
}

// TestEventsStream drives the SSE endpoint end to end: it runs the server's
// background hub, puts the sim into a known playing state, connects to
// /api/events and verifies a live "state" push carrying the now-playing +
// volume the browser would otherwise have to poll for.
func TestEventsStream(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go srv.Run(ctx) // the hub's poll loop; without it nothing is pushed

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	// A known playing state so the push has content to assert on.
	if rec := do(t, handler, "POST", "/api/play", `{"stationId":"p100","name":"Local FM"}`); rec.Code != 200 {
		t.Fatalf("play: %d (%s)", rec.Code, rec.Body)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events", http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events status %d", resp.StatusCode)
	}

	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content-type = %q, want text/event-stream", ct)
	}

	var snap struct {
		Now *speaker.NowPlaying `json:"now"`
		Vol *int                `json:"volume"`
	}

	err = readStateEvent(cancel, resp.Body, 5*time.Second, &snap)
	if err != nil {
		t.Fatalf("read state event: %v", err)
	}

	if snap.Now == nil {
		t.Fatal("state push carried no now-playing")
	}

	if snap.Now.Source != "TUNEIN" || snap.Now.Station != "Local FM" {
		t.Errorf("pushed now-playing = %+v", snap.Now)
	}

	if snap.Vol == nil || *snap.Vol != 30 {
		t.Errorf("pushed volume = %v, want 30", snap.Vol)
	}
}

// The ways the events stream can fail to carry a state event.
var (
	errNoStateEvent      = errors.New("stream ended before a state event")
	errStateEventTimeout = errors.New("timed out waiting for state event")
)

// readStateEvent reads the SSE stream until the first "state" event and decodes
// its data into out. It cancels the request and fails if none arrives in time,
// so a broken stream can't hang the test.
func readStateEvent(cancel context.CancelFunc, body io.Reader, timeout time.Duration, out any) error {
	type result struct {
		data string
		err  error
	}

	results := make(chan result, 1)

	go func() {
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)

		event := ""

		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				if event == "state" {
					results <- result{data: strings.TrimPrefix(line, "data: "), err: nil}

					return
				}
			case line == "":
				event = ""
			default:
				// Comments and other fields of the stream say nothing about the state.
			}
		}

		results <- result{data: "", err: scanner.Err()}
	}()

	select {
	case res := <-results:
		if res.err != nil {
			return res.err
		}

		if res.data == "" {
			return errNoStateEvent
		}

		err := json.Unmarshal([]byte(res.data), out)
		if err != nil {
			return fmt.Errorf("decode state event: %w", err)
		}

		return nil
	case <-time.After(timeout):
		cancel()

		return errStateEventTimeout
	}
}

// errAnnounce is a renderer announce that failed.
var errAnnounce = errors.New("announce failed")

// The name set in SoundTap settings is the name AirPlay, Spotify Connect and the UPnP
// renderer advertise. The rename has to reach the receiver supervisor, which restarts
// shairport-sync and librespot with the new -a / --name argument, and the renderer; without
// these hooks a rename only shows up after a reboot.
func TestRenameNotifiesReceivers(t *testing.T) {
	t.Parallel()

	srv, spk, _ := newServerSrv(t)

	var renamed, upnpRenamed []string

	srv.ReconfigureForTest(func(o *web.Options) {
		o.Changed.Name = func(name string) { renamed = append(renamed, name) }
	})
	srv.AttachForTest(func(a *web.Attached) {
		a.UPnP.Rename = func(_ context.Context, name string) error {
			upnpRenamed = append(upnpRenamed, name)

			return errAnnounce // logged; the rename itself still succeeds
		}
	})
	handler := srv.Handler()

	if rec := do(t, handler, "PUT", "/api/settings", `{"name":"Keuken"}`); rec.Code != 200 {
		t.Fatalf("rename: %d (%s)", rec.Code, rec.Body)
	}

	if len(renamed) != 1 || renamed[0] != "Keuken" {
		t.Fatalf("receiver rename hook got %v, want [Keuken]", renamed)
	}

	if len(upnpRenamed) != 1 || upnpRenamed[0] != "Keuken" {
		t.Fatalf("UPnP rename hook got %v, want [Keuken]", upnpRenamed)
	}
	// And the speaker's own identity follows, so /api/info and mDNS agree with it.
	if spk.Name != "Keuken" {
		t.Fatalf("speaker name = %q, want Keuken", spk.Name)
	}
	// A rejected name must not reach the receivers at all.
	if rec := do(t, handler, "PUT", "/api/settings", `{"name":"bad\nname"}`); rec.Code != 400 {
		t.Fatalf("invalid rename = %d, want 400", rec.Code)
	}

	if len(renamed) != 1 || len(upnpRenamed) != 1 {
		t.Fatalf("invalid name reached the receivers: %v %v", renamed, upnpRenamed)
	}
}

// An unreachable release list is an expected state, not a 500.
func TestReleasesUnreachableIsNotAnError(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the lookup fails at once, without touching the network

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/releases", http.NoBody)
	req.Host = "127.0.0.1:8000"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != 200 {
		t.Fatalf("GET releases: %d %s", rec.Code, rec.Body)
	}

	var got struct {
		Stable      any              `json:"stable"`
		Unavailable string           `json:"unavailable"`
		Core        *coreReleaseView `json:"core"`
	}
	decodeBody(t, rec, &got)

	if got.Stable != nil || got.Unavailable == "" {
		t.Errorf("releases = %+v, want stable null and a reason", got)
	}

	if got.Core == nil || got.Core.Latest != nil {
		t.Errorf("core = %+v, want present with no latest", got.Core)
	}
}

// Off a speaker there is no Core to replace: the route says so before any download.
func TestCoreUpdateOffASpeaker(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)

	rec := do(t, handler, "POST", "/api/core-update", `{"confirm":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("core update off a speaker = %d %s, want 409", rec.Code, rec.Body)
	}

	if rec := do(t, handler, "POST", "/api/core-update", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("core update without confirm = %d, want 400", rec.Code)
	}
}

// coreReleaseView is the Core part of GET /api/releases.
type coreReleaseView struct {
	Latest any `json:"latest"`
}

// errNoNetwork is every TuneIn lookup's answer in the tests.
var errNoNetwork = errors.New("no network in tests")

// noNetwork keeps TuneIn lookups in the tests from reaching the real service.
type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errNoNetwork
}

// Clearing the pairings drops a streaming phone; the speaker must not stay BLUETOOTH and
// playing with nothing behind it.
func TestBluetoothClearEndsStream(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	srv.ReconfigureForTest(func(o *web.Options) {
		o.Bluetooth.Pair, o.Bluetooth.Clear = nil, func(context.Context) error { return nil }
	})
	handler := srv.Handler()
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH"}`)
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH","event":"play"}`)

	var now speaker.NowPlaying
	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.Source != "BLUETOOTH" || now.PlayStatus != "PLAY_STATE" {
		t.Fatalf("before clear = %+v", now)
	}

	if rec := do(t, handler, "POST", "/api/bluetooth/clear", ""); rec.Code != 200 {
		t.Fatalf("clear: %d (%s)", rec.Code, rec.Body)
	}

	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.Source != "BLUETOOTH" || now.PlayStatus == "PLAY_STATE" {
		t.Fatalf("after clear = %+v, want BLUETOOTH and not playing", now)
	}
}

// A phone that has just paired takes the speaker out of standby and waits paused; one that
// pairs while Bluetooth plays leaves it playing.
func TestBluetoothPairedClaimsAndWaitsPaused(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()

	var now speaker.NowPlaying

	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH","event":"paired"}`)
	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.Source != "BLUETOOTH" || now.PlayStatus != "PAUSE_STATE" {
		t.Fatalf("after pairing = %+v, want BLUETOOTH paused", now)
	}

	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH","event":"play"}`)
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"BLUETOOTH","event":"paired"}`)
	decodeBody(t, do(t, handler, "GET", "/api/now", ""), &now)

	if now.PlayStatus != "PLAY_STATE" {
		t.Fatalf("a second pairing paused the stream: %+v", now)
	}
}

func TestSourceFlushWaitAcknowledgesOnlyAfterReaderAndDoesNotRepeatOnClaim(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	h := srv.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		return doLoopbackCT(t, h, "POST", "/api/source", "application/json", body)
	}
	post(`{"source":"SPOTIFY"}`)

	entered, release := make(chan struct{}), make(chan struct{})

	srv.AttachForTest(func(h *web.Attached) {
		h.Audio.FlushWait = func(ctx context.Context) error {
			close(entered)

			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- post(`{"source":"SPOTIFY","event":"flush_wait"}`) }()

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("flush not entered")
	}

	select {
	case <-done:
		t.Fatal("acknowledged before reader")
	default:
	}

	close(release)

	if rec := <-done; rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body)
	}

	changes := 0

	srv.AttachForTest(func(h *web.Attached) { h.Audio.SourceChanging = func(string) { changes++ } })
	post(`{"source":"SPOTIFY"}`)

	if changes != 0 {
		t.Fatal("same-source claim flushed the new opening")
	}

	post(`{"source":"AIRPLAY"}`)

	if changes != 1 {
		t.Fatal("actual source change was not flushed")
	}
	// A stale Spotify hook must not touch another source's bus.
	if rec := post(`{"source":"SPOTIFY","event":"flush_wait"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
}

func TestSourceFlushWaitReportsFailure(t *testing.T) {
	t.Parallel()

	srv, _, _ := newServerSrv(t)
	handler := srv.Handler()
	doLoopbackCT(t, handler, "POST", "/api/source", "application/json", `{"source":"SPOTIFY"}`)
	srv.AttachForTest(func(h *web.Attached) {
		h.Audio.FlushWait = func(context.Context) error { return context.DeadlineExceeded }
	})

	const flushWait = `{"source":"SPOTIFY","event":"flush_wait"}`

	rec := doLoopbackCT(t, handler, "POST", "/api/source", "application/json", flushWait)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("flush failure acknowledged: %d", rec.Code)
	}
}

// A body past a route's limit is 413 too_large, not 400: the handler's own limit and the
// guard's alike (decodeJSON, apierror.RefuseBody).
func TestOversizeBodyIs413(t *testing.T) {
	t.Parallel()

	handler, _ := newServer(t)
	huge := `{"x":"` + strings.Repeat("a", 2<<20) + `"}`

	for _, route := range []string{
		"POST /api/volume", "POST /api/mute", "PUT /api/settings", "POST /api/sleep",
		"PUT /api/channel", "POST /api/favorites", "DELETE /api/favorites", "POST /api/alarms", "POST /api/scenes",
		"POST /api/play", "POST /api/podcasts", "DELETE /api/podcasts", "POST /api/podcasts/play",
		"POST /api/podcasts/merge",
		"PUT /api/presets/1", "DELETE /api/recent",
	} {
		method, target, _ := strings.Cut(route, " ")

		rec := do(t, handler, method, target, huge)
		if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), `"code":"too_large"`) {
			t.Errorf("%s with a 2 MiB body: %d %s, want 413 too_large", route, rec.Code, rec.Body)
		}
	}
	// The loopback hooks read through the same helper.
	for _, target := range []string{"/api/nowplaying", "/api/position", "/api/source"} {
		rec := doLoopbackCT(t, handler, "POST", target, "application/json", huge)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("POST %s with a 2 MiB body: %d %s, want 413", target, rec.Code, rec.Body)
		}
	}
}

// The manifest is named "SoundTap" whatever the speaker is called: a phone offers its name
// as the home-screen label.
func TestManifestIsNamedSoundTap(t *testing.T) {
	t.Parallel()

	h, spk := newServer(t)
	_ = spk.SetName(context.Background(), "Keuken")

	rec := do(t, h, http.MethodGet, "/manifest.webmanifest", "")

	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	var doc map[string]any

	err := json.Unmarshal(rec.Body.Bytes(), &doc)
	if err != nil {
		t.Fatal(err)
	}

	icons, _ := doc["icons"].([]any)

	named := doc["name"] == "SoundTap" && doc["short_name"] == "SoundTap"
	if !named || doc["display"] != "standalone" || len(icons) < 2 {
		t.Fatalf("manifest = %v", doc)
	}
}
