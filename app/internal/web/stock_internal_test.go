// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A stock API on loopback. Nothing on the LAN is probed.
func TestStockInstall(t *testing.T) {
	t.Parallel()

	const (
		feed  = "https://example.org/soundtouch"
		board = "A0F6FD000001"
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

	server.stock.found = map[string]stockSpeaker{board: peer}
	server.stock.scanned = time.Now()
	server.stock.feed = func(context.Context) (string, error) { return feed, nil }

	request := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, "/api/stock/"+board, strings.NewReader(body))
		r.SetPathValue("id", board)

		rec := httptest.NewRecorder()
		if method == "POST" {
			server.stockInstall(rec, r)
		} else {
			server.stockStatus(rec, r)
		}

		return rec
	}
	if request("POST", "{}").Code != 400 {
		t.Fatal("missing confirmation")
	}

	changed.Store(true)

	if request("POST", `{"confirm":true}`).Code != 409 {
		t.Fatal("changed speaker")
	}

	changed.Store(false)

	if request("POST", `{"confirm":true}`).Code != 200 || starts.Load() != 1 {
		t.Fatal("expected one install")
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

	if request("POST", `{"confirm":true}`).Code != http.StatusConflict || starts.Load() != 1 {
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
		_, _ = io.WriteString(w, `{"deviceId":"`+board+`","name":"Zolder"}`)
	}))
	defer restarted.Close()

	target := server.stock.targets[board]
	target.peer.IP = restarted.Listener.Addr().String()
	server.stock.targets[board] = target

	rec = httptest.NewRecorder()
	server.stockStatus(rec, r)

	// The page names the speaker by what SoundTap kept, not by Bose's default name.
	if !strings.Contains(rec.Body.String(), `"answered":true,"done":true,"name":"Zolder"`) {
		t.Fatalf("restart not verified with the kept name: %s", rec.Body)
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
