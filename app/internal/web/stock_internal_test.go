// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/safego"
)

const stockBoard = "A0F6FD000001"

// A stock API on loopback. Nothing on the LAN is probed.
func TestStockInstall(t *testing.T) {
	t.Parallel()

	const (
		feed  = "https://example.org/soundtouch"
		board = stockBoard
	)

	var (
		starts  atomic.Int32
		changed atomic.Bool
		idle    atomic.Bool
	)

	fake := httptest.NewUnstartedServer(http.HandlerFunc(func(rec http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/info":
			model := "SoundTouch 10"
			if changed.Load() {
				model = "SoundTouch 20"
			}

			_, _ = io.WriteString(rec, `<info deviceID="`+board+`"><name>Study</name><type>`+model+`</type></info>`)
		case "/swUpdateStart":
			data, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || string(data) != `<swUpdateStart indexUrl="`+feed+`"/>` {
				t.Errorf("start %s %s", r.Method, data)
			}

			starts.Add(1)

			_, _ = io.WriteString(rec, "<status>ok</status>")
		case "/swUpdateQuery":
			if idle.Load() {
				_, _ = io.WriteString(rec, "<state>IDLE</state>")

				return
			}

			_, _ = io.WriteString(rec, "<state>DOWNLOADING</state>")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	_ = fake.Listener.Close()

	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:8090")
	if err != nil {
		t.Fatal(err)
	}

	fake.Listener = listener

	fake.Start()
	defer fake.Close()

	peer := stockProbe(t.Context(), "127.0.0.1")
	if peer.ID != board {
		t.Fatal(peer)
	}

	var server Server

	server.log = slog.New(slog.DiscardHandler)
	server.stock.found = map[string]stockSpeaker{board: peer}
	server.stock.scanned = time.Now()

	// The release check takes about a minute on a speaker; here it waits for the test.
	verify := make(chan struct{}, 1)
	verify <- struct{}{}

	hashing := make(chan struct{}, 3)

	server.stock.feed = func(ctx context.Context, _ string, progress func(int)) (string, error) {
		progress(40)

		hashing <- struct{}{}

		select {
		case <-verify:
		case <-ctx.Done():
		}

		return feed, ctx.Err()
	}

	request := func(method, body string) *httptest.ResponseRecorder {
		return stockRequest(t.Context(), &server, method, body)
	}

	stockStartOutlivesRequest(t, &server, &changed, verify, hashing)

	if starts.Load() != 1 {
		t.Fatal("expected one install after the request went away")
	}

	idle.Store(true)

	if !strings.Contains(request("GET", "").Body.String(), `"starting":true`) {
		t.Fatal("expected the idle grace period after acceptance")
	}

	if request("POST", `{"confirm":true}`).Code != http.StatusConflict || starts.Load() != 1 {
		t.Fatal("second start accepted during idle grace")
	}

	previous := server.stock.targets[board]
	previous.accepted = time.Now().Add(-2 * time.Minute)
	server.stock.targets[board] = previous

	idle.Store(false)

	verify <- struct{}{}

	if request("POST", `{"confirm":true}`).Code != 200 ||
		!strings.Contains(stockSettled(t, &server), `"reason":"busy"`) ||
		starts.Load() != 1 {
		t.Fatal("second start accepted while the discovered target was downloading")
	}

	server.stock.found = nil // another search during reboot

	status := request("GET", "").Body.String()
	if !strings.Contains(status, "DOWNLOADING") || !strings.Contains(status, `"retained":true`) {
		t.Fatal("no progress")
	}

	if request("POST", `{"confirm":true}`).Code != http.StatusConflict || starts.Load() != 1 {
		t.Fatal("retained target allowed a second install")
	}

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/stock/"+board+"?restart", nil)
	r.SetPathValue("id", board)

	rec := httptest.NewRecorder()
	server.stockStatus(rec, r)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"answered":false`) {
		t.Fatalf("restart while offline: %d %s", rec.Code, rec.Body)
	}

	restarted := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"deviceId":"`+board+`","id":"070000P00000000AE","name":"Zolder"}`)
	}))
	defer restarted.Close()

	target := server.stock.targets[board]
	target.peer.IP = restarted.Listener.Addr().String()
	server.stock.targets[board] = target

	rec = httptest.NewRecorder()
	server.stockStatus(rec, r)

	// The page names the speaker by what SoundTap kept, not by Bose's default name, and finds
	// it among the speakers by the id SoundTap goes by there, its serial rather than Bose's MAC.
	if !strings.Contains(rec.Body.String(), `"answered":true,"done":true,"id":"070000P00000000AE","name":"Zolder"`) {
		t.Fatalf("restart not verified with the kept name and the household id: %s", rec.Body)
	}

	if request("GET", "").Code != http.StatusNotFound {
		t.Fatal("verified target still retained")
	}

	server.stock.remember(&peer)
	target = server.stock.targets[board]
	target.expires = time.Now().Add(-time.Minute)
	server.stock.targets[board] = target

	if request("GET", "").Code != http.StatusNotFound {
		t.Fatal("expired target still retained")
	}
}

func stockRequest(ctx context.Context, server *Server, method, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, "/api/stock/"+stockBoard, strings.NewReader(body))
	r.SetPathValue("id", stockBoard)

	rec := httptest.NewRecorder()
	if method == http.MethodPost {
		server.stockInstall(rec, r)
	} else {
		server.stockStatus(rec, r)
	}

	return rec
}

// The start goes on after the request that confirmed it is gone, and shows its stage.
func stockStartOutlivesRequest(t *testing.T, server *Server, changed *atomic.Bool, verify, hashing chan struct{}) {
	t.Helper()

	request := func(method, body string) *httptest.ResponseRecorder {
		return stockRequest(t.Context(), server, method, body)
	}

	if request("POST", "{}").Code != 400 {
		t.Fatal("missing confirmation")
	}

	changed.Store(true)

	if request("POST", `{"confirm":true}`).Code != 200 ||
		!strings.Contains(stockSettled(t, server), `"reason":"changed"`) {
		t.Fatal("changed speaker")
	}

	<-hashing
	changed.Store(false)

	// A phone that sleeps drops the request at once; the start goes on regardless.
	gone, leave := context.WithCancel(t.Context())
	answered := make(chan int)

	safego.Go("test install", func() {
		answered <- stockRequest(gone, server, "POST", `{"confirm":true}`).Code
	})

	leave()

	if code := <-answered; code != 200 {
		t.Fatalf("install request: %d", code)
	}

	<-hashing

	status := request("GET", "").Body.String()
	if !strings.Contains(status, `"stage":"verifying"`) || !strings.Contains(status, `"percent":40`) {
		t.Fatalf("verification not shown: %s", status)
	}

	if request("POST", `{"confirm":true}`).Code != http.StatusConflict {
		t.Fatal("second start accepted while verifying")
	}

	verify <- struct{}{}

	if !strings.Contains(stockSettled(t, server), `"stage":"started"`) {
		t.Fatal("the start did not reach Bose")
	}
}

// The status once the start stopped running.
func stockSettled(t *testing.T, server *Server) string {
	t.Helper()

	for range 200 {
		status := stockRequest(t.Context(), server, "GET", "").Body.String()
		if !strings.Contains(status, `"stage":"verifying"`) && !strings.Contains(status, `"stage":"starting"`) {
			return status
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("the start never settled")

	return ""
}
