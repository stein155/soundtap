// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeCtl stands in for librespot's control API and records what it was asked.
type fakeCtl struct {
	mu       sync.Mutex
	state    string
	user     string
	calls    []string
	spclient map[string]string // path -> JSON body
	search   http.HandlerFunc  // answers a search; without one it is a route not there
	mercury  map[string]string // hm:// URI -> protobuf body
	shows    map[string]string // page token ("" for the first) -> protobuf page of followed shows
}

func (f *fakeCtl) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.URL.Path == "/status" {
		writeJSON(w, map[string]string{"state": f.state, "username": f.user, "country": "NL"})

		return
	}

	if f.state != "connected" {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeJSON(w, map[string]string{"error": "not_connected", "state": f.state})

		return
	}

	switch r.URL.Path {
	case "/spclient":
		body, ok := f.spclient[r.URL.Query().Get("path")]
		if !ok {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"spclient_failed","kind":"NotFound","message":"404"}`))

			return
		}

		_, _ = w.Write([]byte(body))

		return
	case "/mercury":
		body, ok := f.mercury[r.URL.Query().Get("uri")]
		if !ok {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"mercury_failed","status":404}`))

			return
		}

		_, _ = w.Write([]byte(body))

		return
	case "/shows":
		f.calls = append(f.calls, "/shows?"+r.URL.RawQuery)

		body, ok := f.shows[r.URL.Query().Get("token")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))

			return
		}

		_, _ = w.Write([]byte(body))

		return
	case "/search":
		f.calls = append(f.calls, r.URL.Query().Get("path"))

		if f.search == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))

			return
		}

		f.search(w, r)

		return
	}

	f.calls = append(f.calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)

	_, _ = w.Write([]byte("{}"))
}

// writeJSON answers fields as a JSON object.
func writeJSON(w http.ResponseWriter, fields map[string]string) {
	body, err := json.Marshal(fields)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	_, _ = w.Write(body)
}

// newCtl is a control API in state for user, answering spclient paths with their bodies.
func newCtl(state, user string, spclient map[string]string) *fakeCtl {
	return &fakeCtl{
		mu: sync.Mutex{}, state: state, user: user, calls: nil, spclient: spclient, search: nil,
		mercury: nil, shows: nil,
	}
}

func newTest(t *testing.T, ctl *fakeCtl) *Client {
	t.Helper()

	srv := httptest.NewServer(ctl)
	t.Cleanup(srv.Close)

	client := New()
	client.Ctl = srv.URL

	return client
}

// status is a Status as the receiver's state maps to it.
func status(state string, authenticated, connected, reauth bool) Status {
	return Status{
		Available: true, Authenticated: authenticated, Connected: connected, ReauthRequired: reauth,
		State: state, Discovery: "unknown", DiscoveryError: "",
	}
}

func TestDiscoveryStatusSurvivesReceiverExitAndRejectsUntrustedText(t *testing.T) {
	t.Parallel()
	client := newTest(t, newCtl("unpaired", "", nil))
	client.DiscoveryDir = t.TempDir()
	write := func(name, value string) {
		t.Helper()

		err := os.WriteFile(filepath.Join(client.DiscoveryDir, name), []byte(value), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	write("discovery-state", "registered")
	write("discovery-error", "collision")

	if got := client.Status(t.Context()); got.Discovery != "registered" || got.DiscoveryError != "collision" {
		t.Fatalf("registered: %+v", got)
	}

	client.Ctl = "http://127.0.0.1:1"
	if got := client.Status(t.Context()); got.Discovery != "unavailable" || got.DiscoveryError != "collision" {
		t.Fatalf("stopped: %+v", got)
	}

	write("discovery-error", "credential should never be exposed")

	if got := client.Status(t.Context()); got.DiscoveryError != "" {
		t.Fatalf("untrusted discovery text escaped: %+v", got)
	}

	fifo := filepath.Join(client.DiscoveryDir, "discovery-error")

	err := errors.Join(os.Remove(fifo), syscall.Mkfifo(fifo, 0o600))
	if err != nil {
		t.Fatal(err)
	}

	if got := client.Status(t.Context()); got.DiscoveryError != "" {
		t.Fatalf("fifo read as a code: %+v", got)
	}
}

func TestStatusMapsReceiverStates(t *testing.T) {
	t.Parallel()

	cases := map[string]Status{
		"unpaired":      status("unpaired", false, false, false),
		"connecting":    status("connecting", true, false, false),
		"reconnecting":  status("reconnecting", true, false, false),
		"connected":     status("connected", true, true, false),
		"auth_required": status("auth_required", false, false, true),
	}
	for state, want := range cases {
		client := newTest(t, newCtl(state, "", nil))
		if got := client.Status(t.Context()); got != want {
			t.Errorf("%s: got %+v, want %+v", state, got, want)
		}
	}

	client := New()

	client.Ctl = "http://127.0.0.1:1" // nothing listens
	if got := client.Status(t.Context()); got.State != "unavailable" || got.Available {
		t.Errorf("no receiver: got %+v", got)
	}
}

func TestErrorsFollowTheSessionState(t *testing.T) {
	t.Parallel()

	for state, want := range map[string]error{
		"unpaired":      ErrNotAuthenticated,
		"auth_required": ErrNotAuthenticated,
		"reconnecting":  ErrNotConnected,
	} {
		client := newTest(t, newCtl(state, "", nil))

		err := client.Command(t.Context(), "next")
		if !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", state, err, want)
		}

		_, err = client.Search(t.Context(), "x")
		if !errors.Is(err, want) {
			t.Errorf("%s search: got %v, want %v", state, err, want)
		}
	}
}

func TestPlayMapsToLoad(t *testing.T) {
	t.Parallel()

	const (
		track = "spotify:track:4uLU6hMCjMI75M1A2tKUQC"
		album = "spotify:album:2noRn2Aes5aoNVsU6iWThc"
	)

	ctl := newCtl("connected", "listener", nil)
	client := newTest(t, ctl)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}
	}
	must(client.Play(ctx, track, ""))
	must(client.Play(ctx, track, album))
	must(client.Play(ctx, "", LikedContext))
	must(client.Command(ctx, "prev"))
	must(client.Seek(ctx, 30000))

	want := []string{
		"POST /load?uri=spotify%3Atrack%3A4uLU6hMCjMI75M1A2tKUQC",
		"POST /load?context=spotify%3Aalbum%3A2noRn2Aes5aoNVsU6iWThc&uri=spotify%3Atrack%3A4uLU6hMCjMI75M1A2tKUQC",
		"POST /load?context=spotify%3Auser%3Alistener%3Acollection",
		"POST /prev?",
		"POST /seek?ms=30000",
	}
	if strings.Join(ctl.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(ctl.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestLikedOnlyAcceptsTracks(t *testing.T) {
	t.Parallel()

	ctl := newCtl("connected", "", nil)
	client := newTest(t, ctl)
	ctx := t.Context()

	const track = "spotify:track:abc"

	err := client.SetLiked(ctx, track, true)
	if err != nil {
		t.Fatal(err)
	}

	err = client.SetLiked(ctx, track, false)
	if err != nil {
		t.Fatal(err)
	}

	want := "POST /liked?on=1&uri=spotify%3Atrack%3Aabc\nPOST /liked?on=0&uri=spotify%3Atrack%3Aabc"
	if got := strings.Join(ctl.calls, "\n"); got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}

	err = client.SetLiked(ctx, "spotify:episode:abc", true)
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("SetLiked(episode) = %v, want ErrInvalid", err)
	}

	_, err = client.Liked(ctx, "")
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("Liked(empty) = %v, want ErrInvalid", err)
	}
}

func TestShuffleAndRepeatReachTheReceiver(t *testing.T) {
	t.Parallel()

	ctl := newCtl("connected", "", nil)
	client := newTest(t, ctl)

	ctx := t.Context()
	for _, err := range []error{
		client.SetShuffle(ctx, true), client.SetShuffle(ctx, false),
		client.SetRepeat(ctx, "track"), client.SetRepeat(ctx, "off"),
		client.SetDownloadCap(ctx, true), client.SetDownloadCap(ctx, false),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	want := "POST /shuffle?on=1\nPOST /shuffle?on=0\nPOST /repeat?mode=track\nPOST /repeat?mode=off\n" +
		"POST /download-cap?on=1\nPOST /download-cap?on=0"
	if got := strings.Join(ctl.calls, "\n"); got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}

	err := client.SetRepeat(ctx, "album")
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("SetRepeat(album) = %v, want ErrInvalid", err)
	}

	if m := client.PlayModes(ctx); m.Shuffle || m.Repeat != "off" {
		t.Errorf("a receiver without modes reads as %+v, want off", m)
	}
}

func TestPlayRejectsBadInput(t *testing.T) {
	t.Parallel()

	ctl := newCtl("connected", "", nil)
	client := newTest(t, ctl)

	ctx := t.Context()
	for _, test := range [][2]string{
		{"", ""},
		{"spotify:album:2noRn2Aes5aoNVsU6iWThc", ""},                  // not a track
		{"spotify:track:short", ""},                                   // bad id
		{"", "spotify:track:4uLU6hMCjMI75M1A2tKUQC"},                  // a track is no context
		{"", "spotify:user:someone:collection"},                       // someone else's library
		{"https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC", ""}, // not a URI
		{"spotify:track:4uLU6hMCjMI75M1A2tKUQC&x=1", ""},
	} {
		err := client.Play(ctx, test[0], test[1])
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("Play(%q, %q) = %v, want ErrInvalid", test[0], test[1], err)
		}
	}

	err := client.Command(ctx, "shutdown")
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown command: %v", err)
	}

	err = client.Seek(ctx, -1)
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("negative seek: %v", err)
	}

	if len(ctl.calls) != 0 {
		t.Fatalf("invalid input reached the receiver: %v", ctl.calls)
	}
}

func TestIDsAndImages(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", "abc", "2noRn2Aes5aoNVsU6iWThc/../x", "2noRn2Aes5aoNVsU6iWTh!"} {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true", id)
		}
	}

	_, _, err := New().Album(t.Context(), "../me", 0)
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("path traversal id: %v", err)
	}

	if _, ok := ImageURL("ab67616d0000b273" + strings.Repeat("0", 24)); !ok {
		t.Error("real image id refused")
	}

	for _, id := range []string{"x", "../../etc/passwd", strings.Repeat("g", 40)} {
		if _, ok := ImageURL(id); ok {
			t.Errorf("ImageURL(%q) accepted", id)
		}
	}
}

func TestFollowVolumeSendsTheLatestPercent(t *testing.T) {
	t.Parallel()

	ctl := newCtl("connected", "", nil)
	client := newTest(t, ctl)

	ctx := t.Context()

	follow := client.FollowVolume(ctx)
	for level := 10; level <= 30; level++ {
		follow(level)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		ctl.mu.Lock()
		calls := append([]string(nil), ctl.calls...)
		ctl.mu.Unlock()

		if n := len(calls); n > 0 && calls[n-1] == "POST /volume?percent=30" {
			if n > 21 {
				t.Errorf("%d calls for 21 levels", n)
			}

			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("calls = %v, want the last one to set 30", calls)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// A level Spotify reported itself is not sent back; the next button press is.
func TestFollowVolumeSkipsSpotifysOwnLevel(t *testing.T) {
	t.Parallel()

	ctl := newCtl("connected", "", nil)
	client := newTest(t, ctl)

	ctx := t.Context()

	follow := client.FollowVolume(ctx)
	client.NoteVolume(40)
	follow(40)
	follow(41)

	deadline := time.Now().Add(5 * time.Second)

	for {
		ctl.mu.Lock()
		calls := append([]string(nil), ctl.calls...)
		ctl.mu.Unlock()

		if n := len(calls); n > 0 && calls[n-1] == "POST /volume?percent=41" {
			for _, call := range calls {
				if call == "POST /volume?percent=40" {
					t.Fatalf("Spotify's own level was echoed: %v", calls)
				}
			}

			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("calls = %v, want 41 sent", calls)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// A muted speaker hands librespot 0 while another device plays; librespot keeps it without
// an event and reports it when a preset makes it active, long after the echo window. That
// report is SoundTap's own level, not the app's: it must not become the stored volume.
func TestEchoOfTheHeldLevelOutlastsTheWindow(t *testing.T) {
	t.Parallel()

	client := newTest(t, newCtl("connected", "", nil))
	client.sendVolume(t.Context(), 0)

	client.sentMu.Lock()
	client.sent[0] = time.Now().Add(-time.Minute)
	client.sentMu.Unlock()

	for report := range 2 {
		if !client.Echo(0) {
			t.Fatalf("report %d of the muted 0 librespot holds counted as a change in the app", report+1)
		}
	}

	if client.Echo(5) {
		t.Fatal("a raise in the app counted as an echo")
	}

	client.NoteVolume(5)

	if client.Echo(0) {
		t.Fatal("a 0 chosen in the app after the raise counted as an echo")
	}
}

// A level librespot never took is not held: muted at 0, the speaker unmutes while librespot
// restarts and the POST fails, so librespot's later report of the 0 it kept is still an echo.
func TestAFailedSendKeepsTheLevelBefore(t *testing.T) {
	t.Parallel()

	ctl := newCtl("starting", "", nil)
	client := newTest(t, ctl)
	client.StartVolume(0)
	client.sendVolume(t.Context(), 30)

	if !client.Echo(0) {
		t.Fatal("the 0 librespot still holds counted as a change in the app after a failed send")
	}

	ctl.mu.Lock()
	ctl.state = "connected"
	ctl.mu.Unlock()
	client.sendVolume(t.Context(), 30)

	if client.Echo(0) {
		t.Fatal("a 0 chosen in the app after librespot took 30 counted as an echo")
	}
}

// librespot starts at the level heard; its report of that level is SoundTap's own too.
func TestStartVolumeIsHeld(t *testing.T) {
	t.Parallel()

	client := New()
	if got := client.StartVolume(0); got != 0 {
		t.Fatalf("StartVolume(0) = %d", got)
	}

	if !client.Echo(0) {
		t.Fatal("librespot's start level counted as a change in the app")
	}

	client.NoteVolume(3)

	if client.Echo(0) {
		t.Fatal("a 0 chosen in the app counted as an echo")
	}
}

func TestPlayingContextKeepsWhatAPresetCanHold(t *testing.T) {
	t.Parallel()

	cases := []struct {
		context, want string
		known         bool
	}{
		{"spotify:album:4aawyAB9vmqN3uQ7FjRGTy", "spotify:album:4aawyAB9vmqN3uQ7FjRGTy", true},
		{"spotify:user:someone:collection", LikedContext, true},
		{"spotify:station:track:4aawyAB9vmqN3uQ7FjRGTy", "", true},
		{"", "", false},
	}
	for _, test := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{"state": "connected", "context": test.context})
		}))
		client := New()
		client.Ctl, client.HTTP = srv.URL, srv.Client()
		uri, known := client.PlayingContext(t.Context())

		srv.Close()

		if uri != test.want || known != test.known {
			t.Errorf("%q: got %q, %v", test.context, uri, known)
		}
	}
}

// A preset pressed while librespot logs in again after Spotify closed the session waits
// for the new session and plays; it failed at once before (2026-12-11). A rejected
// login is no reconnect: it fails at once, and a reconnect that never ends gives up
// at the caller's deadline.
func TestPlayWaitsForReconnect(t *testing.T) {
	t.Parallel()

	const track = "spotify:track:4uLU6hMCjMI75M1A2tKUQC"

	ctl := newCtl("reconnecting", "listener", nil)
	client := newTest(t, ctl)

	time.AfterFunc(2*reconnectPoll, func() {
		ctl.mu.Lock()
		ctl.state = "connected"
		ctl.mu.Unlock()
	})

	err := client.Play(t.Context(), "", LikedContext)
	if err != nil {
		t.Fatalf("Play across a reconnect = %v", err)
	}

	ctl.mu.Lock()
	calls := strings.Join(ctl.calls, "\n")
	ctl.state = "auth_required"
	ctl.mu.Unlock()

	if calls != "POST /load?context=spotify%3Auser%3Alistener%3Acollection" {
		t.Fatalf("calls = %q", calls)
	}

	began := time.Now()

	err = client.Play(t.Context(), track, "")
	if !errors.Is(err, ErrNotAuthenticated) || time.Since(began) >= reconnectPoll {
		t.Fatalf("Play with a rejected login = %v after %v, want ErrNotAuthenticated at once", err, time.Since(began))
	}

	ctl.mu.Lock()
	ctl.state = "connecting"
	ctl.mu.Unlock()

	ctx, cancel := context.WithTimeout(t.Context(), 3*reconnectPoll)
	defer cancel()

	err = client.Play(ctx, track, "")
	if !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Play with no session by the deadline = %v, want ErrNotConnected", err)
	}
}
