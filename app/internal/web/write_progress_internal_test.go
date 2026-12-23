// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testWriteIdle = 500 * time.Millisecond

// A client that stops reading must not hold its connection: a write to it blocked for good
// and the connection limit never evicts a connection that serves a request.
func TestUnreadResponseDoesNotHoldTheConnection(t *testing.T) {
	t.Parallel()

	wrote := make(chan error, 1)

	srv := httptest.NewServer(progressWrites(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write(make([]byte, 16<<20)) // more than both ends' socket buffers
		wrote <- err
	}), testWriteIdle))
	defer srv.Close()

	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	_, _ = io.WriteString(conn, "GET /big HTTP/1.1\r\nHost: x\r\n\r\n") // and never read

	select {
	case err := <-wrote:
		if err == nil {
			t.Error("the whole body went to a client that reads nothing")
		}
	case <-time.After(30 * testWriteIdle):
		t.Fatal("the write to a client that reads nothing never ended")
	}
}

// A kept-alive connection serves a later request in full, even one whose handler waits
// past the last request's deadline before it writes (a press), and a client that reads
// gets every piece.
func TestKeptAliveConnectionServesALateWriter(t *testing.T) {
	t.Parallel()

	const size = 1 << 20

	srv := httptest.NewServer(progressWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/late" {
			time.Sleep(3 * testWriteIdle)
		}

		_, _ = w.Write(make([]byte, size))
	}), testWriteIdle))
	defer srv.Close()

	client := srv.Client()

	for _, path := range []string{"/first", "/late"} {
		reused := false
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused }}
		ctx := httptrace.WithClientTrace(t.Context(), trace)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}

		got, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if err != nil || len(got) != size {
			t.Fatalf("%s: got %d bytes, %v", path, len(got), err)
		}

		if path == "/late" && !reused {
			t.Errorf("%s came on a new connection, not the kept-alive one", path)
		}
	}
}

// streamIdle is a write deadline short against the quiet spells the stream tests leave.
const streamIdle = 100 * time.Millisecond

// The event stream lives as long as its client listens: quiet spells longer than the
// write deadline do not cut it, since the deadline is set again before every write.
func TestEventStreamOutlivesTheWriteDeadline(t *testing.T) {
	t.Parallel()

	srv := testServer()
	srv.hub = newHub(func(context.Context) (snapshot, bool) {
		return noSnapshot(), false
	}, slog.New(slog.DiscardHandler))

	api := httptest.NewServer(progressWrites(jsonRouterErrors(http.HandlerFunc(srv.events)), streamIdle))
	t.Cleanup(api.Close) // after streamLines' Cleanup has closed the stream: Close waits for it

	lines := streamLines(t, api, api.URL+"/api/events")

	eventually(t, "the stream to subscribe", func() bool { return srv.hub.subCount() == 1 })

	for n := range 4 {
		time.Sleep(3 * streamIdle) // quiet for longer than the write deadline

		frame := fmt.Sprintf(`{"volume":%d}`, n)
		srv.hub.broadcast([]byte(frame))
		awaitLine(t, lines, "data: "+frame)
	}
}

// A peer's event stream through the device proxy (httputil.ReverseProxy, which flushes
// each event) survives the same quiet spells.
func TestProxiedEventStreamOutlivesTheWriteDeadline(t *testing.T) {
	t.Parallel()

	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")

		for n := range 4 {
			time.Sleep(3 * streamIdle)
			fmt.Fprintf(w, "data: %d\n\n", n)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(peer.Close)

	target, err := url.Parse(peer.URL)
	if err != nil {
		t.Fatal(err)
	}

	proxy := &httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) { pr.SetURL(target) }}

	api := httptest.NewServer(progressWrites(jsonRouterErrors(proxy), streamIdle))
	t.Cleanup(api.Close) // after streamLines' Cleanup has closed the stream: Close waits for it

	lines := streamLines(t, api, api.URL+"/api/devices/peer/api/events")

	for n := range 4 {
		awaitLine(t, lines, fmt.Sprintf("data: %d", n))
	}
}

// streamLines opens an event stream and hands on its lines until it ends.
func streamLines(t *testing.T, api *httptest.Server, target string) <-chan string {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := api.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = resp.Body.Close() })

	lines := make(chan string, 64)

	go func() {
		defer close(lines)

		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-req.Context().Done(): // the test is over: nobody reads the heartbeats now
				return
			}
		}
	}()

	return lines
}

// awaitLine reads lines until want comes; the stream ending first fails the test.
func awaitLine(t *testing.T, lines <-chan string, want string) {
	t.Helper()

	timeout := time.After(5 * time.Second)

	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("the stream ended before %q", want)
			}

			if strings.TrimSpace(line) == want {
				return
			}
		case <-timeout:
			t.Fatalf("no %q within 5 s", want)
		}
	}
}
