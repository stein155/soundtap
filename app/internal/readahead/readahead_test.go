// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package readahead_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/readahead"
)

// gen is the station: byte i of the endless stream, the same for every listener.
func gen(from, to int) []byte {
	out := make([]byte, to-from)
	for i := range out {
		x := uint32(from+i) * 2654435761
		out[i] = byte(x>>13 ^ x>>21)
	}

	return out
}

func testCfg() *readahead.Config {
	return &readahead.Config{
		// A transport of its own: every httptest server's Close drops http.DefaultTransport's
		// idle connections, including those of a parallel test's request.
		Client: &http.Client{Transport: new(http.Transport)}, Trace: nil, Log: nil,
		Limit: 64 << 10, IdleTimeout: 200 * time.Millisecond, MaxOutage: 5 * time.Second,
		BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
		ScanWait: 100 * time.Millisecond, ScanMax: 0, DryAfter: 0, Dry: nil,
		Target: 0, FillWait: time.Millisecond, MinLead: time.Millisecond, MaxLead: 0,
		StallAfter: time.Hour,
	}
}

func send(w http.ResponseWriter, data []byte) {
	for len(data) > 0 {
		n := min(len(data), 4096)
		_, _ = w.Write(data[:n])
		data = data[n:]
	}

	w.(http.Flusher).Flush()
}

// The first connection delivers 100000 bytes and then stalls; the station moves on to
// 150000 and the connection is dropped (idle timeout). The reconnect's burst holds the
// last 80000 bytes, 30000 of them already received. The output must be the station's
// bytes 0..200000 once each, in order.
func TestStallDropReconnectIsContinuous(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		switch conns.Add(1) {
		case 1:
			send(w, gen(0, 100000))
			<-r.Context().Done() // stalls until the client gives up
		case 2:
			send(w, gen(70000, 150000)) // burst on connect
			time.Sleep(50 * time.Millisecond)
			send(w, gen(150000, 200000)) // live
			<-r.Context().Done()
		default:
			<-r.Context().Done()
		}
	}))
	defer srv.Close()

	// The decoder is behind, as it is while it plays the server's opening burst: the
	// stall hits a queue that still holds audio, so the stream rides it out.
	cfg := testCfg()
	cfg.Limit = 1 << 20

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf

	go func() {
		time.Sleep(2 * cfg.IdleTimeout)

		_, _ = stream.WriteTo(&out)
	}()

	want := gen(0, 200000)

	waitFor(t, 10*time.Second, func() bool { return out.Len() >= len(want) })
	time.Sleep(200 * time.Millisecond) // anything extra (a repeat) would show up now

	if got := out.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("output is %d bytes, want the station's %d bytes once each, in order", len(got), len(want))
	}

	if c := conns.Load(); c < 2 {
		t.Fatalf("connections = %d, want a reconnect", c)
	}
}

// A queue that stays empty tells Dry, and tells it again once audio flows: the player
// shows buffering in between instead of playing.
func TestDryQueueIsReported(t *testing.T) {
	t.Parallel()

	resume := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		send(w, gen(0, 1000))
		<-resume
		send(w, gen(1000, 2000))
		<-r.Context().Done()
	}))
	defer srv.Close()

	reports := make(chan bool, 16)
	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.DryAfter = 50 * time.Millisecond
	cfg.Dry = func(dry bool) {
		select {
		case reports <- dry:
		default:
		}
	}

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf
	go func() { _, _ = stream.WriteTo(&out) }()

	for _, want := range []bool{true, false} {
		select {
		case got := <-reports:
			if got != want {
				t.Fatalf("Dry(%v), want Dry(%v)", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no Dry(%v)", want)
		}

		if want {
			close(resume)
		}
	}

	waitFor(t, 5*time.Second, func() bool { return out.Len() == 2000 })
}

// The target is 1 s at icy-br 80: 10000 bytes. A connect burst that holds it plays at
// once. After a stall that ran dry (past the 1.2 s the decoder took), the decoder gets
// nothing more until the queue holds the target again, so the next stall is bridged
// too. Fed the first bytes that came back, the decoder had no read-ahead left for the
// next one (WLA, 2026-11-30).
func TestRebuffersAfterRunningDry(t *testing.T) {
	t.Parallel()

	resume, rest := make(chan struct{}), make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Br", "80")
		// Each wait also ends with the request, so a failing test does not hang in srv.Close.
		until := func(c <-chan struct{}) bool {
			select {
			case <-c:
				return true
			case <-r.Context().Done():
				return false
			}
		}

		send(w, gen(0, 12000))

		if !until(resume) {
			return
		}

		send(w, gen(12000, 14000))

		if !until(rest) {
			return
		}

		send(w, gen(14000, 26000))
		<-r.Context().Done()
	}))
	defer srv.Close()

	dry := make(chan bool, 16)
	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.DryAfter = 50 * time.Millisecond
	cfg.Target = time.Second
	cfg.FillWait = 5 * time.Second
	cfg.Dry = func(d bool) { dry <- d }

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf
	go func() { _, _ = stream.WriteTo(&out) }()

	waitFor(t, time.Second, func() bool { return out.Len() == 12000 }) // the burst, without FillWait

	if !nextDry(t, dry) {
		t.Fatal("want Dry(true) first")
	}

	close(resume)
	time.Sleep(300 * time.Millisecond)

	if got := out.Len(); got != 12000 {
		t.Fatalf("decoder has %d bytes while the queue held less than the target, want 12000", got)
	}

	close(rest)
	waitFor(t, 4*time.Second, func() bool { return out.Len() == 26000 })

	if nextDry(t, dry) {
		t.Fatal("want Dry(false) once the target is queued")
	}
}

// The decoder took 2 s of audio at once, as ffmpeg's pipe and the Mixer's jitter buffer
// do (7 s on the ST20). A stall shorter than that is still playing out downstream: it
// is not reported as dry, and the audio that comes back goes on at once. Held back
// for the target instead, the decoder ran out while it waited (ST20, 2026-12-03).
func TestStallWithinHandedOutAudioIsNotDry(t *testing.T) {
	t.Parallel()

	resume := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Br", "80") // 10000 bytes a second
		send(w, gen(0, 20000))

		select {
		case <-resume:
			send(w, gen(20000, 22000))
		case <-r.Context().Done():
			return
		}

		<-r.Context().Done()
	}))
	defer srv.Close()

	dry := make(chan bool, 16)
	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.DryAfter = 50 * time.Millisecond
	cfg.Target = time.Second
	cfg.FillWait = 5 * time.Second
	cfg.Dry = func(d bool) { dry <- d }

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf
	go func() { _, _ = stream.WriteTo(&out) }()

	waitFor(t, time.Second, func() bool { return out.Len() == 20000 })
	time.Sleep(600 * time.Millisecond) // the stall, well within the 2 s handed out
	close(resume)
	waitFor(t, 500*time.Millisecond, func() bool { return out.Len() == 22000 })

	select {
	case d := <-dry:
		t.Fatalf("Dry(%v) while the decoder still had audio", d)
	default:
	}
}

// A station that sends far more than its icy-br says (8 kbps here, 20 s of it at once)
// must not make the audio handed out count as 20 s still playing: the count stops at
// MaxLead, so a stall is still reported dry. Uncapped, it grew with every second of
// such a station until no stall was ever dry, and none was rebuffered.
func TestDryWhenTheStationSendsMoreThanItsBitrate(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Br", "8") // 1000 bytes a second, as it claims
		send(w, gen(0, 20000))
		<-r.Context().Done()
	}))
	defer srv.Close()

	dry := make(chan bool, 16)
	cfg := testCfg()
	cfg.IdleTimeout = 10 * time.Second
	cfg.MaxOutage = 10 * time.Second
	cfg.DryAfter = 50 * time.Millisecond
	cfg.MaxLead = 300 * time.Millisecond
	cfg.Dry = func(d bool) { dry <- d }

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf
	go func() { _, _ = stream.WriteTo(&out) }()

	waitFor(t, time.Second, func() bool { return out.Len() == 20000 })

	if !nextDry(t, dry) {
		t.Fatal("Dry(false) before the stall was reported")
	}
}

func nextDry(t *testing.T, dry <-chan bool) bool {
	t.Helper()

	select {
	case got := <-dry:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("no Dry report")

		return false
	}
}

// A server that does not repeat anything on reconnect (no burst) loses nothing and
// repeats nothing either: the scan ends on its own and the live bytes are queued.
func TestReconnectWithoutBurst(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/aac")

		if conns.Add(1) == 1 {
			send(w, gen(0, 50000))

			return // clean close
		}

		send(w, gen(60000, 90000)) // 10000 bytes were missed, no overlap
		<-r.Context().Done()
	}))
	defer srv.Close()

	stream, err := readahead.Open(t.Context(), t.Context(), testCfg(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf
	go func() { _, _ = stream.WriteTo(&out) }()

	want := append(gen(0, 50000), gen(60000, 90000)...)

	waitFor(t, 10*time.Second, func() bool { return out.Len() >= len(want) })

	if got := out.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("output is %d bytes, want %d", len(got), len(want))
	}
}

// A live station with no repeat that never goes quiet: the scan must give up after
// ScanMax, not hold the audio until Limit bytes have come in at the stream's own rate.
func TestScanEndsOnAStationThatNeverGoesQuiet(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		if conns.Add(1) == 1 {
			send(w, gen(0, 50000))

			return
		}

		for i := 60000; r.Context().Err() == nil; i += 1000 { // 1000 bytes every 20 ms
			send(w, gen(i, i+1000))
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer srv.Close()

	cfg := testCfg()
	cfg.ScanWait, cfg.ScanMax = time.Second, 300*time.Millisecond

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf
	go func() { _, _ = stream.WriteTo(&out) }()

	waitFor(t, 5*time.Second, func() bool { return conns.Load() >= 2 })

	start := time.Now()

	waitFor(t, 5*time.Second, func() bool { return out.Len() > 50000 })
	// Without ScanMax the 64 KiB Limit takes about 1.3 s at this rate.
	if d := time.Since(start); d > 800*time.Millisecond {
		t.Fatalf("live bytes after the reconnect took %v, want them within ScanMax", d)
	}
}

// With nobody reading, the queue stops at Limit and the server is held back by TCP.
func TestBufferIsBounded(t *testing.T) {
	t.Parallel()

	var sent atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		chunk := gen(0, 16<<10)
		for r.Context().Err() == nil && sent.Load() < 256<<20 {
			_, err := w.Write(chunk)
			if err != nil {
				return
			}

			sent.Add(int64(len(chunk)))
		}
	}))
	defer srv.Close()

	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	waitFor(t, 5*time.Second, func() bool { return stream.Buffered() >= cfg.Limit-(16<<10) })
	time.Sleep(300 * time.Millisecond)

	if n := stream.Buffered(); n > cfg.Limit {
		t.Fatalf("buffered %d bytes, limit %d", n, cfg.Limit)
	}

	if got := sent.Load(); got > 64<<20 {
		t.Fatalf("server sent %d bytes into an unread buffer: no back-pressure", got)
	}
}

func TestNotDirectStreamsAreDeclined(t *testing.T) {
	t.Parallel()

	for name, handler := range map[string]http.HandlerFunc{
		"hls": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n"))
		},
		"m3u": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "audio/mpegurl")
			send(w, []byte("x"))
		},
		"pls": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "audio/x-scpls")
			send(w, []byte("x"))
		},
		"no type": func(w http.ResponseWriter, _ *http.Request) { send(w, []byte("x")) },
		"missing": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"a file": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Header().Set("Content-Length", "1")
			_, _ = w.Write([]byte("x"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(handler)
			defer srv.Close()

			stream, err := readahead.Open(t.Context(), t.Context(), testCfg(), srv.URL)
			if err == nil {
				stream.Close()
				t.Fatal("opened a stream that ffmpeg must open itself")
			}

			if name != "missing" && !errors.Is(err, readahead.ErrNotDirect) {
				t.Fatalf("err = %v, want ErrNotDirect", err)
			}
		})
	}
}

// A stream that stays dead for MaxOutage ends with EOF after the buffered bytes, so the
// decoder exits and the player's supervisor starts over.
func TestGivesUpAfterMaxOutage(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if conns.Add(1) > 1 {
			http.Error(w, "gone", http.StatusServiceUnavailable)

			return
		}

		w.Header().Set("Content-Type", "audio/mpeg")
		send(w, gen(0, 5000))
	}))
	defer srv.Close()

	cfg := testCfg()
	cfg.MaxOutage = 300 * time.Millisecond

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf

	done := make(chan error, 1)

	go func() {
		_, err := stream.WriteTo(&out)
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("WriteTo = %v, want io.ErrUnexpectedEOF after the outage", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WriteTo did not end after the outage limit")
	}

	if !bytes.Equal(out.Bytes(), gen(0, 5000)) {
		t.Fatalf("got %d bytes, want the 5000 received before the outage", out.Len())
	}
}

// A station that takes every connection and ends it without a byte is asked again more and
// more slowly, as one that refuses the connection is: not at BackoffMin for all of MaxOutage.
func TestAStationThatAnswersAndSendsNothingIsAskedLessOften(t *testing.T) {
	t.Parallel()

	const conns = 5

	var (
		mu    sync.Mutex
		times []time.Time
	)

	fifth := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()

		times = append(times, time.Now())
		if len(times) == conns {
			close(fifth)
		}

		mu.Unlock()

		w.Header().Set("Content-Type", "audio/mpeg")
		w.(http.Flusher).Flush() // the headers, and then the end of the body
	}))
	defer srv.Close()

	cfg := testCfg()
	cfg.BackoffMin, cfg.BackoffMax, cfg.MaxOutage = 50*time.Millisecond, time.Minute, time.Minute

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	select {
	case <-fifth:
	case <-time.After(30 * time.Second):
		t.Fatal("the station was not asked five times")
	}

	mu.Lock()
	took := times[conns-1].Sub(times[0])
	mu.Unlock()
	// Four waits that double from twice BackoffMin are 30 of it; four of BackoffMin are 4.
	// Four waits that double from BackoffMin are 15 of it; four of BackoffMin are 4.
	if least := 10 * cfg.BackoffMin; took < least {
		t.Fatalf("five connections in %v: the wait between them did not grow (want at least %v)", took, least)
	}
}

// A stall that finds nothing queued ends the stream at the idle timeout, not after
// MaxOutage: the listener already hears silence, and the player should say so.
func TestStallWithEmptyQueueEndsAtOnce(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conns.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		send(w, gen(0, 5000))
		<-r.Context().Done()
	}))
	defer srv.Close()

	cfg := testCfg() // MaxOutage 5 s, IdleTimeout 200 ms

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var out syncBuf

	done := make(chan struct{})

	go func() { _, _ = stream.WriteTo(&out); close(done) }()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a stall with nothing buffered waited for MaxOutage")
	}

	if c := conns.Load(); c != 1 {
		t.Fatalf("connections = %d, want no reconnect", c)
	}

	if !bytes.Equal(out.Bytes(), gen(0, 5000)) {
		t.Fatalf("got %d bytes, want the 5000 received", out.Len())
	}
}

// Close, and the context, stop both the fetching and a blocked WriteTo at once.
func TestCloseStopsEverything(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/ogg")
		send(w, gen(0, 1000))
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	stream, err := readahead.Open(ctx, t.Context(), testCfg(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	var out syncBuf

	done := make(chan struct{})

	go func() { _, _ = stream.WriteTo(&out); close(done) }()

	waitFor(t, 5*time.Second, func() bool { return out.Len() == 1000 })
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("WriteTo still blocked after the context ended")
	}
}

func TestDialCancelAbortsFirstConnect(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	dial, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()

	_, err := readahead.Open(t.Context(), dial, testCfg(), srv.URL)
	if err == nil {
		t.Fatal("Open succeeded after its dial context ended")
	}

	if time.Since(start) > 3*time.Second {
		t.Fatal("Open ignored its dial context")
	}
}

type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	written, _ := s.buf.Write(p) // a bytes.Buffer write always returns a nil error

	return written, nil
}

func (s *syncBuf) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buf.Len()
}

func (s *syncBuf) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	return bytes.Clone(s.buf.Bytes())
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()

	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}

	t.Fatal("condition not reached in time")
}

// A 320 kbps station whose connect burst is small sends in real time after it. FillWait
// running out must not start the decoder on that burst: it waits on until the queue
// holds MinLead, so a stall shorter than that is bridged. Started on its burst plus
// FillWait, the ST300 held about 3 s and a 5 s stall ran dry (2026-12-06).
func TestStartWaitsForMinLeadAtAHighBitrate(t *testing.T) {
	t.Parallel()

	rest := make(chan struct{})
	srv := station(t, "320", func(w http.ResponseWriter, r *http.Request) {
		send(w, gen(0, 12000)) // 0.3 s, below the 1 s floor

		if until(r, rest) {
			send(w, gen(12000, 60000))
		}
	})

	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.Target = time.Second
	cfg.FillWait = 50 * time.Millisecond
	cfg.MinLead = time.Second // 40000 bytes
	cfg.Limit = 1 << 20

	stream, out := play(t, cfg, srv.URL)

	waitFor(t, time.Second, func() bool { return stream.Buffered() == 12000 })
	time.Sleep(4 * cfg.FillWait) // FillWait is out; MinLead is not

	if got := out.Len(); got != 0 {
		t.Fatalf("decoder has %d bytes before the queue held MinLead", got)
	}

	close(rest)
	waitFor(t, 2*time.Second, func() bool { return out.Len() == 60000 })
}

// A station sending an eighth of the bit rate its icy-br says fills the floor late: it must
// still start once MinLead is out, not wait for audio that does not come.
func TestStartWaitsAtMostMinLead(t *testing.T) {
	t.Parallel()

	srv := station(t, "320", func(w http.ResponseWriter, r *http.Request) {
		for at := 0; ; at += 500 { // 5000 bytes a second
			send(w, gen(at, at+500))

			select {
			case <-time.After(100 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	})

	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.Target = time.Second
	cfg.FillWait = 50 * time.Millisecond
	cfg.MinLead = 500 * time.Millisecond // a floor of 20000 bytes, 4 s of this station
	cfg.Limit = 1 << 20

	start := time.Now()
	_, out := play(t, cfg, srv.URL)

	waitFor(t, 2500*time.Millisecond, func() bool { return out.Len() > 0 })

	if took := time.Since(start); took < cfg.MinLead {
		t.Fatalf("started after %s, before MinLead with less than the floor queued", took)
	}
}

// A stall that ran the queue dry builds the floor up again before playing on, not only
// FillWait's worth: the next stall would run dry just as fast.
func TestDryStallWaitsForMinLead(t *testing.T) {
	t.Parallel()

	more, rest := make(chan struct{}), make(chan struct{})
	srv := station(t, "320", func(w http.ResponseWriter, r *http.Request) {
		send(w, gen(0, 80000)) // the floor: 2 s at 40000 bytes a second

		if !until(r, more) {
			return
		}

		send(w, gen(80000, 84000))

		if until(r, rest) {
			send(w, gen(84000, 164000))
		}
	})

	dry := make(chan bool, 16)
	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.DryAfter = 50 * time.Millisecond
	cfg.MaxLead = 50 * time.Millisecond
	cfg.Target = 3 * time.Second
	cfg.FillWait = 10 * time.Millisecond
	cfg.MinLead = 2 * time.Second
	cfg.Limit = 1 << 20
	cfg.Dry = func(d bool) { dry <- d }

	_, out := play(t, cfg, srv.URL)

	waitFor(t, 3*time.Second, func() bool { return out.Len() == 80000 })

	if !nextDry(t, dry) {
		t.Fatal("want Dry(true) first")
	}

	close(more)

	select {
	case d := <-dry:
		t.Fatalf("Dry(%v) on 0.1 s of audio, below the 2 s floor", d)
	case <-time.After(300 * time.Millisecond):
	}

	close(rest)

	if nextDry(t, dry) {
		t.Fatal("want Dry(false) once the floor is queued")
	}

	waitFor(t, 3*time.Second, func() bool { return out.Len() == 164000 })
}

// Without an icy-br the floor is counted at 320 kbps, not at the 128 kbps the target
// assumes: a 320 kbps station without the header started on 3 s of audio.
func TestFloorWithoutIcyBrAssumes320Kbps(t *testing.T) {
	t.Parallel()

	rest := make(chan struct{})
	srv := station(t, "", func(w http.ResponseWriter, r *http.Request) {
		send(w, gen(0, 30000)) // above 1 s at 128 kbps (16000), below 1 s at 320 (40000)

		if until(r, rest) {
			send(w, gen(30000, 50000))
		}
	})

	cfg := testCfg()
	cfg.IdleTimeout = 5 * time.Second
	cfg.Target = time.Second
	cfg.FillWait = 20 * time.Millisecond
	cfg.MinLead = time.Second
	cfg.Limit = 1 << 20

	stream, out := play(t, cfg, srv.URL)

	waitFor(t, time.Second, func() bool { return stream.Buffered() == 30000 })
	time.Sleep(10 * cfg.FillWait)

	if got := out.Len(); got != 0 {
		t.Fatalf("decoder has %d bytes below a 320 kbps floor", got)
	}

	close(rest)
	waitFor(t, 2*time.Second, func() bool { return out.Len() == 50000 })
}

func TestByteRateClamps(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		icyBr string
		rate  int
		known bool
	}{
		{"128", 16000, true},
		{"320,320", 40000, true},
		{"1", 1000, true},            // 8 kbps at least
		{"2147483647", 250000, true}, // 2000 kbps at most, no overflow on 32 bits
		{"", 16000, false},           // 128 kbps for the target
		{"-5", 16000, false},
		{"abc", 16000, false},
	} {
		if rate, known := readahead.ByteRate(row.icyBr); rate != row.rate || known != row.known {
			t.Errorf("byteRate(%q) = %d, %v, want %d, %v", row.icyBr, rate, known, row.rate, row.known)
		}
	}
}

// After a network drop only the server's retransmit timer restarts a connection, and it
// doubles: a 5 s drop read as up to 10 s without data (ST300, 2026-12-06). A connection
// silent for StallAfter gets a second one, long before IdleTimeout, and the output goes
// on byte-exact through the tail scan.
func TestStallSwitchesToASecondConnection(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		switch conns.Add(1) {
		case 1:
			send(w, gen(0, 100000))
			<-r.Context().Done() // silent until the client closes it
		case 2:
			send(w, gen(70000, 150000)) // burst on connect, 30000 bytes already received
			time.Sleep(50 * time.Millisecond)
			send(w, gen(150000, 200000))
			<-r.Context().Done()
		default:
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close) // after play's stream.Close

	cfg := testCfg()
	cfg.IdleTimeout = time.Minute
	cfg.StallAfter = 200 * time.Millisecond
	cfg.Limit = 1 << 20

	_, out := play(t, cfg, srv.URL)

	waitFor(t, 3*time.Second, func() bool { return out.Len() == 200000 })

	if !bytes.Equal(out.Bytes(), gen(0, 200000)) {
		t.Fatal("output is not the station's stream once each, in order")
	}

	if n := conns.Load(); n != 2 {
		t.Fatalf("%d connections, want 2", n)
	}
}

// A second connection the station refuses leaves the first one in place, and the station
// is not asked again in that session: when the first comes back, its data plays on.
func TestRefusedSecondConnectionKeepsTheFirst(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	back := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conns.Add(1) > 1 {
			http.Error(w, "full", http.StatusServiceUnavailable)

			return
		}

		w.Header().Set("Content-Type", "audio/mpeg")
		send(w, gen(0, 50000))

		if until(r, back) {
			send(w, gen(50000, 80000))
		}

		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close) // after play's stream.Close

	cfg := testCfg()
	cfg.IdleTimeout = time.Minute
	cfg.StallAfter = 100 * time.Millisecond
	cfg.Limit = 1 << 20

	_, out := play(t, cfg, srv.URL)

	waitFor(t, 3*time.Second, func() bool { return conns.Load() == 2 })
	time.Sleep(1500 * time.Millisecond) // longer than a try's interval: room for another

	if n := conns.Load(); n != 2 {
		t.Fatalf("%d connections after a refused second one, want 2", n)
	}

	close(back)
	waitFor(t, 3*time.Second, func() bool { return out.Len() == 80000 })

	if !bytes.Equal(out.Bytes(), gen(0, 80000)) {
		t.Fatal("output is not the first connection's stream")
	}
}

// A stall the queue still covers stays on the first connection: a second one carries only
// the burst, which may not reach back to what was received. It is tried once the queue
// has run empty.
func TestStallCoveredByTheQueueWaitsForItToEmpty(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		if conns.Add(1) == 1 {
			send(w, gen(0, 50000))
		} else {
			send(w, gen(40000, 90000)) // its burst holds the tail
		}

		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close) // after the stream's Close

	cfg := testCfg()
	cfg.IdleTimeout = time.Minute
	cfg.StallAfter = 100 * time.Millisecond
	cfg.Limit = 1 << 20

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(stream.Close)

	waitFor(t, time.Second, func() bool { return stream.Buffered() == 50000 })
	time.Sleep(600 * time.Millisecond) // six times StallAfter, with nothing read from the queue

	if n := conns.Load(); n != 1 {
		t.Fatalf("%d connections while the queue covered the stall, want 1", n)
	}

	out := &syncBuf{mu: sync.Mutex{}, buf: bytes.Buffer{}}

	go func() { _, _ = stream.WriteTo(out) }()

	waitFor(t, 3*time.Second, func() bool { return out.Len() == 90000 })

	if !bytes.Equal(out.Bytes(), gen(0, 90000)) {
		t.Fatal("output is not the station's stream once each, in order")
	}
}

// A second connection whose burst does not reach back to the tail is queued as it comes,
// after at most switchScanMax: the queue is empty and the listener waits. Held for ScanMax
// (2 s here), the audio came back too late for a 5 s stall.
func TestSwitchWithoutTheTailPlaysOnSoon(t *testing.T) {
	t.Parallel()

	var (
		conns    atomic.Int32
		secondAt atomic.Int64
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		if conns.Add(1) == 1 {
			send(w, gen(0, 100000))
			<-r.Context().Done()

			return
		}

		secondAt.Store(time.Now().UnixNano())

		for at := 300000; ; at += 4000 { // a station that never goes quiet
			send(w, gen(at, at+4000))

			select {
			case <-time.After(20 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(srv.Close) // after play's stream.Close

	cfg := testCfg()
	cfg.IdleTimeout = time.Minute
	cfg.StallAfter = 100 * time.Millisecond
	cfg.ScanWait = time.Second
	cfg.ScanMax = 2 * time.Second
	cfg.Limit = 1 << 20

	_, out := play(t, cfg, srv.URL)

	waitFor(t, 3*time.Second, func() bool { return out.Len() > 100000 })

	if took := time.Since(time.Unix(0, secondAt.Load())); took > 1500*time.Millisecond {
		t.Fatalf("the second connection's audio came after %s, want about 500 ms", took)
	}

	got := out.Bytes()
	if !bytes.Equal(got[:100000], gen(0, 100000)) || !bytes.Equal(got[100000:], gen(300000, 300000+len(got)-100000)) {
		t.Fatal("output is not the first connection's stream followed by the second's")
	}
}

// While the network is away a try hangs until probeTimeout. The next starts a second
// later without waiting for it, and the first to answer takes over.
func TestTriesDoNotWaitForAHangingOne(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch conns.Add(1) {
		case 1:
			w.Header().Set("Content-Type", "audio/mpeg")
			send(w, gen(0, 100000))
		case 2: // no answer, as on a network that is away
		default:
			w.Header().Set("Content-Type", "audio/mpeg")
			send(w, gen(70000, 150000))
		}

		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close) // after play's stream.Close

	cfg := testCfg()
	cfg.IdleTimeout = time.Minute
	cfg.StallAfter = 100 * time.Millisecond
	cfg.Limit = 1 << 20

	_, out := play(t, cfg, srv.URL)

	// The hanging try gives up after 3 s; the next one answers about 1 s in.
	waitFor(t, 2500*time.Millisecond, func() bool { return out.Len() == 150000 })

	if !bytes.Equal(out.Bytes(), gen(0, 150000)) {
		t.Fatal("output is not the station's stream once each, in order")
	}
}

// station serves body as an endless audio stream with the given icy-br ("" for none).
func station(t *testing.T, icyBr string, body func(http.ResponseWriter, *http.Request)) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")

		if icyBr != "" {
			w.Header().Set("Icy-Br", icyBr)
		}

		body(w, r)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	return srv
}

// until waits for ch; false when the request ended first.
func until(r *http.Request, ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	case <-r.Context().Done():
		return false
	}
}

// play opens url and copies it to a buffer, as the decoder does.
func play(t *testing.T, cfg *readahead.Config, url string) (*readahead.Stream, *syncBuf) {
	t.Helper()

	stream, err := readahead.Open(t.Context(), t.Context(), cfg, url)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(stream.Close)

	out := &syncBuf{mu: sync.Mutex{}, buf: bytes.Buffer{}}

	go func() { _, _ = stream.WriteTo(out) }()

	return stream, out
}
