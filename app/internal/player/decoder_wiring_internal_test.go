// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package player

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stein155/soundtap/app/internal/audio"
)

func TestCustomDecoderDiagnosticsReachPlayback(t *testing.T) {
	t.Parallel()

	scenarios := []struct {
		name        string
		status      int
		contentType string
		body        string
		diagnostic  string
		want        string
	}{
		{"http 404", 404, "text/plain", "missing", "", reasonNoStream},
		{"html error", 200, "text/html", "error page", "Invalid data found when processing input", reasonNoAudio},
		{"TLS alert", 200, "audio/mpeg", "bytes", "SSL routines::tlsv1 alert protocol version", reasonTLS},
		{"TLS wrong version", 200, "audio/mpeg", "bytes", "SSL routines::wrong version number", reasonTLS},
		{"TLS no cipher", 200, "audio/mpeg", "bytes", "SSL routines::no shared cipher", reasonTLS},
		{"DNS", 200, "audio/mpeg", "bytes", "Temporary failure in name resolution", reasonDNS},
		{"refused", 200, "audio/mpeg", "bytes", "Connection refused", reasonConnect},
		{"timeout", 200, "audio/mpeg", "bytes", "Connection timed out", reasonConnect},
		{"decoder HTTP", 200, "audio/mpeg", "bytes", "HTTP error 503", reasonNoStream},
		{"EOF", 200, "audio/mpeg", "bytes", "End of file", reasonNoAudio},
		{"unknown", 200, "audio/mpeg", "bytes", "unknown problem", reasonDecoderExit},
		{"TLS transport log", 200, "audio/mpeg", "bytes", "TLS connection established", reasonDecoderExit},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()

			cfg := testConfig()
			cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasPrefix(scenario.name, "TLS ") && scenario.name != "TLS transport log" {
					return nil, io.ErrUnexpectedEOF
				}

				return &http.Response{
					StatusCode: scenario.status, Header: http.Header{"Content-Type": {scenario.contentType}},
					Body:          io.NopCloser(strings.NewReader(scenario.body)),
					ContentLength: int64(len(scenario.body)), Request: r,
				}, nil
			})}

			fakeDecoder(t, cfg, fmt.Sprintf("echo '%s' >&2; exit 1", scenario.diagnostic))

			spk := startPlayerWith(t, nil, cfg)

			err := spk.Select(t.Context(), sourceTuneIn, "stationurl",
				"http://192.0.2.10/live", "Own", "", "")
			if err != nil {
				t.Fatal(err)
			}

			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				now, _ := spk.NowPlaying(t.Context())
				if now.Failed {
					if now.FailReason != scenario.want {
						t.Fatalf("got %q, want %q", now.FailReason, scenario.want)
					}

					return
				}

				time.Sleep(10 * time.Millisecond)
			}

			t.Fatal("never failed")
		})
	}
}

func TestCustomCleanExitWithAndWithoutAudio(t *testing.T) {
	t.Parallel()

	for _, hasAudio := range []bool{false, true} {
		t.Run(strconv.FormatBool(hasAudio), func(t *testing.T) {
			t.Parallel()

			cfg := testConfig()
			cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
					Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
				}, nil
			})}

			spawns := fakeDecoder(t, cfg, "sleep 0.15; exit 0")

			var written atomic.Uint64

			marked := make(chan struct{}, 1)
			drained := make(chan struct{})
			cfg.MarkStreamEnd = func() <-chan struct{} {
				marked <- struct{}{}

				return drained
			}
			cfg.Health = func() audio.Health {
				return audio.Health{
					BusBytes: written.Load(), SourceBytes: written.Load(), SourceNonzeroBlocks: 0, MixedBytes: 0,
					MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
				}
			}

			spk := startPlayerWith(t, nil, cfg)

			err := spk.Select(t.Context(), sourceTuneIn, "stationurl",
				"http://192.0.2.10/live", "Own", "", "")
			if err != nil {
				t.Fatal(err)
			}

			nextSpawn(t, spawns, 2*time.Second)

			select {
			case <-marked:
			case <-time.After(2 * time.Second):
				t.Fatal("clean stream never requested a mixer marker")
			}

			if hasAudio {
				written.Store(4096)
			}

			close(drained)
			time.Sleep(500 * time.Millisecond)

			now, _ := spk.NowPlaying(t.Context())
			if hasAudio && (now.Failed || now.PlayStatus != playStopped) {
				t.Fatalf("clean audio: status %s, failed %v, reason %q", now.PlayStatus, now.Failed, now.FailReason)
			}

			if !hasAudio && (!now.Failed || now.FailReason != reasonNoAudio) {
				t.Fatalf("silent clean exit: failed %v, reason %q", now.Failed, now.FailReason)
			}
		})
	}
}

func TestOldDecoderDiagnosticsDoNotFailNewSelection(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	once := filepath.Join(t.TempDir(), "once")
	spawns := fakeDecoder(t, cfg, "if [ ! -e '"+once+"' ]; then touch '"+once+"'; "+
		"echo 'TLS handshake failed' >&2; sleep 1 >&2 & echo $$ > \"$PIDFILE\"; wait; "+
		"else echo $$ > \"$PIDFILE\"; exec sleep 3; fi")

	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl",
		"http://192.0.2.10/first", "First", "", "")
	if err != nil {
		t.Fatal(err)
	}

	first := nextSpawn(t, spawns, 2*time.Second)
	running(t, first.pid)

	err = spk.Select(t.Context(), sourceTuneIn, "stationurl",
		"http://192.0.2.10/second", "Second", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	time.Sleep(1300 * time.Millisecond)

	now, _ := spk.NowPlaying(t.Context())
	if now.Failed {
		t.Fatalf("old decoder failed new selection: %q", now.FailReason)
	}
}

func TestEmptyCustomStreamWithoutMixerHealth(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
		}, nil
	})}

	fakeDecoder(t, cfg, "exit 0")
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		now, _ := spk.NowPlaying(t.Context())
		if now.Failed {
			if now.FailReason != reasonNoAudio {
				t.Fatalf("got %q", now.FailReason)
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("empty stream did not fail")
}

func TestShortAudioAfterFailedRetryClearsFailure(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	once := filepath.Join(t.TempDir(), "once")
	spawns := fakeDecoder(t, cfg, "if [ ! -e '"+once+"' ]; then touch '"+once+"'; exit 1; fi; sleep 0.15; exit 0")

	var written atomic.Uint64

	marked := make(chan struct{}, 1)
	drained := make(chan struct{})
	cfg.MarkStreamEnd = func() <-chan struct{} {
		marked <- struct{}{}

		return drained
	}
	cfg.Health = func() audio.Health {
		return audio.Health{
			BusBytes: written.Load(), SourceBytes: written.Load(), SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		now, _ := spk.NowPlaying(t.Context())
		if now.Failed {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	now, _ := spk.NowPlaying(t.Context())
	if !now.Failed {
		t.Fatal("first attempt did not fail")
	}

	nextSpawn(t, spawns, retryBackoffMin+3*time.Second)
	written.Store(4096)

	select {
	case <-marked:
	case <-time.After(2 * time.Second):
		t.Fatal("no mixer marker")
	}

	close(drained)

	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		now, _ = spk.NowPlaying(t.Context())
		if !now.Failed && now.PlayStatus == playStopped {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("successful retry still failed: status %s, reason %q", now.PlayStatus, now.FailReason)
}

func TestCustomCleanDropAfterPlayingReconnects(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	spawns := fakeDecoder(t, cfg, "sleep 2; exit 0")

	var written atomic.Uint64

	cfg.Health = func() audio.Health {
		n := written.Add(65536)

		return audio.Health{
			BusBytes: n, SourceBytes: n, SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playPlaying)
	nextSpawn(t, spawns, retryBackoffMin+5*time.Second)
}

func TestCustomDryStreamCleanExitReconnects(t *testing.T) {
	t.Parallel()

	cfg := testConfig()

	var requests atomic.Uint64

	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if requests.Add(1) > 1 {
			return &http.Response{
				StatusCode: http.StatusNotFound, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
			}, nil
		}

		reader, writer := io.Pipe()

		t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: reader, ContentLength: -1, Request: r,
		}, nil
	})}

	spawns := fakeDecoder(t, cfg, "cat >/dev/null; exit 0")

	var written atomic.Uint64

	cfg.Health = func() audio.Health {
		n := written.Add(65536)

		return audio.Health{
			BusBytes: n, SourceBytes: n, SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playPlaying)

	deadline := time.Now().Add(14 * time.Second)
	for spk.StatusSnapshot().PlayStatus != playBuffering && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	if spk.StatusSnapshot().PlayStatus != playBuffering {
		t.Fatal("read-ahead did not report buffering after running dry")
	}

	nextSpawn(t, spawns, 15*time.Second)
}

func TestCustomRetryCleanExitBeforeConfirmReconnects(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: io.NopCloser(strings.NewReader("finite")), ContentLength: 6, Request: r,
		}, nil
	})}

	// The first attempt plays and drops; the retry moves audio but exits before
	// confirmPlayback's first poll.
	spawns := fakeDecoder(t, cfg, `case "$PIDFILE" in */1) sleep 2 ;; esac; exit 0`)

	var written atomic.Uint64

	cfg.Health = func() audio.Health {
		n := written.Add(65536)

		return audio.Health{
			BusBytes: n, SourceBytes: n, SourceNonzeroBlocks: 0, MixedBytes: 0,
			MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
		}
	}
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	waitStatus(t, spk, playPlaying)
	nextSpawn(t, spawns, retryBackoffMin+5*time.Second)
	nextSpawn(t, spawns, retryBackoffMax+5*time.Second)
}

func TestConnectedStreamUnknownExitMeansNoAudio(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		reader, writer := io.Pipe()

		t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })

		return &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
			Body: reader, ContentLength: -1, Request: r,
		}, nil
	})}

	fakeDecoder(t, cfg, "echo 'unknown problem' >&2; exit 1")

	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if now, _ := spk.NowPlaying(t.Context()); now.Failed {
			if now.FailReason != reasonNoAudio {
				t.Fatalf("got %q, want %q", now.FailReason, reasonNoAudio)
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("never failed")
}

// silentHealth is the Mixer of a stream that never delivers audio.
func silentHealth() audio.Health {
	return audio.Health{
		BusBytes: 0, SourceBytes: 0, SourceNonzeroBlocks: 0, MixedBytes: 0,
		MixedNonzeroBlocks: 0, SinkBytes: 0, SinkNonzeroBlocks: 0, Underruns: 0, NewSourceStarts: 0,
	}
}

// answerThen answers the read-ahead's first request with first and every later one with rest.
func answerThen(first, rest func(*http.Request) (*http.Response, error)) *http.Client {
	var requests atomic.Uint64

	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if requests.Add(1) == 1 {
			return first(r)
		}

		return rest(r)
	})}
}

func unavailable(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusServiceUnavailable, Header: http.Header{},
		Body: io.NopCloser(strings.NewReader("")), ContentLength: 0, Request: r,
	}, nil
}

// A volume change while a failing stream waits for its next retry is handled by the Mixer:
// the retry still comes, on the backoff it had, not sooner and not never.
func TestVolumeChangeKeepsTheRetryBackoff(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = answerThen(unavailable, unavailable)
	cfg.Health = silentHealth
	spawns := fakeDecoder(t, cfg, "exit 1")
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	nextSpawn(t, spawns, retryBackoffMin+2*time.Second) // the next wait is 2*retryBackoffMin

	time.Sleep(500 * time.Millisecond)

	err = spk.SetVolume(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}

	noSpawn(t, spawns, retryBackoffMin+time.Second)
	nextSpawn(t, spawns, retryBackoffMin+time.Second)
}

// A retry of a stream URL of the user's own that its server refused ends the retries with
// "cannot connect"; the startup watchdog of that attempt, whose decoder already ended,
// does not replace the reason with "station sent no audio" later.
func TestRefusedRetryKeepsItsReason(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.readAhead = answerThen(unavailable, func(*http.Request) (*http.Response, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	})
	cfg.Health = silentHealth
	spawns := fakeDecoder(t, cfg, "exit 1")
	spk := startPlayerWith(t, nil, cfg)

	err := spk.Select(t.Context(), sourceTuneIn, "stationurl", "http://192.0.2.10/live", "Own", "", "")
	if err != nil {
		t.Fatal(err)
	}

	nextSpawn(t, spawns, 2*time.Second)
	nextSpawn(t, spawns, retryBackoffMin+2*time.Second)
	noSpawn(t, spawns, bufferDeadline+3*time.Second)

	now, _ := spk.NowPlaying(t.Context())
	if !now.Failed || now.FailReason != reasonConnect {
		t.Fatalf("failed %v, reason %q, want %q", now.Failed, now.FailReason, reasonConnect)
	}
}
